// Package sqlite 是 pool.Store 的 SQLite 实现。
//
// ⚠️ 为什么用 modernc.org/sqlite 而不是 mattn/go-sqlite3:
// 前者是**纯 Go**实现,不需要 cgo —— 交叉编译、静态链接、CI 镜像都不受限,
// 也符合规格「纯 go 版本的 sqlite」的要求。
package sqlite

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"

	"gptrgtry/internal/pool"
	"gptrgtry/internal/util"

	msqlite "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

//go:embed schema_index.sql
var schemaIndexSQL string

// driverName 是 modernc 驱动注册的名字。
const driverName = "sqlite"

// DefaultDSN 是单机场景推荐的 DSN。
//
// ⚠️ 三个参数缺一不可:
//   - journal_mode(WAL):读写不互相阻塞;
//   - busy_timeout(5000):并发写时等锁而不是立刻报 "database is locked";
//   - _txlock=immediate:所有事务都是**写事务**,避免 SQLite 从事务升级到写锁时
//     的 BUSY 死锁(两个事务同时读、然后都想写 ⇒ 必炸)。
const DefaultDSN = "file:accounts.db?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"

// sqliteConstraint 是 SQLite 的 SQLITE_CONSTRAINT 主错误码。
//
// ⚠️ 驱动返回的是**扩展码**(如 UNIQUE 冲突是 2067),
// 低 8 位才是主码 —— 只比主码,扩展码一律归到约束冲突。
const sqliteConstraint = 19

// Store 是 pool.Store 的 SQLite 实现。
type Store struct {
	db *sql.DB
	// q 是真正发 SQL 的地方:顶层是 db,事务内是 tx。
	// ⚠️ 抽出来是为了让「顶层方法自己开事务 → 调私有实现 → 私有实现吃 querier」
	//   这条路径只有一份实现,不会出现「顶层走 db、事务内走 tx」的语义漂移。
	q   querier
	now func() time.Time
	// inTx 标记这个 Store 是否绑定在事务上。
	// ⚠️ 它存在只为挡住「事务里再开事务」:连接池上限是 1,
	//   外层事务占着唯一那条连接,内层 BeginTx 会**死等**到测试超时。
	inTx bool
}

// ⚠️ 编译期断言:这个实现必须真的满足 pool.Store ——
// 少一个方法会在换 Postgres 的时候才暴露,那时改动面已经很大了。
var _ pool.Store = (*Store)(nil)

// querier 是 *sql.DB 与 *sql.Tx 的公共部分。
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Option 是 Open 的选项。
type Option func(*Store)

// WithClock 换掉「现在」的来源,供测试确定性地控制租约到期。
func WithClock(f func() time.Time) Option {
	return func(s *Store) { s.now = f }
}

// Open 打开(或创建)一个 SQLite 库,并把 schema 建好。
//
// dsn 为空时用 DefaultDSN;传 ":memory:" 或 "file:xxx?params" 都可以。
func Open(dsn string, opts ...Option) (*Store, error) {
	if dsn == "" {
		dsn = DefaultDSN
	}
	db, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("打开 sqlite 库: %w", err)
	}
	// ⚠️ 单机场景下把连接数压到 1:SQLite 的写是整库串行的,
	// 多连接只会换来更多的 "database is locked" 与更复杂的竞态。
	// 分布式阶段换 Postgres 时这条自然消失。
	db.SetMaxOpenConns(1)
	// ⚠️ 两条 DDL **分开执行** —— 一次 Exec 能不能吃多语句取决于驱动的实现细节,
	// 分开最省心,也不必赌。
	if _, err := db.Exec(schemaSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("建表: %w", err)
	}
	if _, err := db.Exec(schemaIndexSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("建索引: %w", err)
	}
	s := &Store{db: db, q: db, now: time.Now}
	for _, o := range opts {
		o(s)
	}
	return s, nil
}

// Close 关闭底层连接。
//
// ⚠️ 事务内的 Store **不关** db —— 关了会把外层事务的连接一起废掉。
func (s *Store) Close() error {
	if s.inTx {
		return nil
	}
	return s.db.Close()
}

// ---- 时间与空值的转换 ----

// toDBTime 把时间转成要存的整数秒;零值时间存成 SQL NULL。
//
// ⚠️ 一定要**截断到秒**:SQLite 存的是整数秒,
// 不截断的话写进去是取整、读出来是另一个值,来回一趟就漂了。
func toDBTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.Truncate(time.Second).Unix()
}

// fromDBTime 把整数秒还原成时间;NULL 还原成零值时间。
func fromDBTime(v sql.NullInt64) time.Time {
	if !v.Valid {
		return time.Time{}
	}
	return time.Unix(v.Int64, 0).UTC()
}

// now 返回秒精度的「现在」。
func (s *Store) nowSec() time.Time {
	return s.now().Truncate(time.Second)
}

// normalizeEmail 把邮箱归一化(小写 + 去空格)。
//
// ⚠️ ChatGPT 的邮箱不区分大小写,归一化才能避免「同一个号被存成两条」,
// 也让 email 的 UNIQUE 约束真的起到去重作用。
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// ---- 行扫描 ----

// accountColumns 是账号表的可读列(不含租约列 —— 租约不进领域模型)。
const accountColumns = `id, email, access_token, refresh_token, status, status_until,
	fingerprint_id, device_id, session_id, image_remaining, image_reset_at, quota_checked_at,
	forbidden_count, used_count, last_error, proxy_url, proxy_identity,
	created_at, updated_at`

// scanner 是 *sql.Row 与 *sql.Rows 的公共部分。
type scanner interface {
	Scan(dest ...any) error
}

// scanAccount 把一行扫描成 pool.Account。
func scanAccount(sc scanner) (pool.Account, error) {
	var (
		a                                         pool.Account
		accessToken, refreshToken                 sql.NullString
		lastError, proxyURL, proxyIdentity        sql.NullString
		sessionID                                 sql.NullString
		statusUntil, imageRemaining, imageResetAt sql.NullInt64
		quotaCheckedAt, createdAt, updatedAt      sql.NullInt64
	)
	err := sc.Scan(
		&a.ID, &a.Email, &accessToken, &refreshToken, &a.Status, &statusUntil,
		&a.FingerprintID, &a.DeviceID, &sessionID, &imageRemaining, &imageResetAt, &quotaCheckedAt,
		&a.ForbiddenCount, &a.UsedCount, &lastError, &proxyURL, &proxyIdentity,
		&createdAt, &updatedAt,
	)
	if err != nil {
		return a, err
	}
	a.AccessToken = accessToken.String
	a.RefreshToken = refreshToken.String
	a.LastError = lastError.String
	a.ProxyURL = proxyURL.String
	a.ProxyIdentity = proxyIdentity.String
	a.SessionID = sessionID.String
	a.StatusUntil = fromDBTime(statusUntil)
	a.ImageResetAt = fromDBTime(imageResetAt)
	a.QuotaCheckedAt = fromDBTime(quotaCheckedAt)
	a.CreatedAt = fromDBTime(createdAt)
	a.UpdatedAt = fromDBTime(updatedAt)
	// ⚠️ ImageRemaining 用指针:SQL NULL = 「额度未知」,
	//   0 = 「额度用完了」—— 两者必须能分开,否则好号会被当成用完下架。
	if imageRemaining.Valid {
		v := int(imageRemaining.Int64)
		a.ImageRemaining = &v
	}
	return a, nil
}

// ---- 事务 ----

// errNestedTx 是「事务里再开事务」的报错。
var errNestedTx = errors.New("不能在事务里再开事务")

// runInTx 在一个事务里跑 fn;fn 返回错误 ⇒ 回滚,nil ⇒ 提交。
//
// ⚠️ inTx 时直接报错而不是 BeginTx:连接池上限是 1,
// 外层事务占着唯一那条连接,内层 BeginTx 会一直等下去(死等,不是报错)。
//
// ⚠️ 这个早退**只拦「事务里再开事务」**(嵌套 WithTx),
//
//	不拦事务内调用 AcquireLease / RenewLease / IncrementForbidden ——
//	那三个方法在事务内会**复用外层事务**(见各自拆出来的私有函数),
//	所以它们在 WithTx 回调里是可用的。
func (s *Store) runInTx(ctx context.Context, fn func(q querier) error) error {
	if s.inTx {
		return errNestedTx
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开事务: %w", err)
	}
	// 回滚在提交之后调用会返回 sql.ErrTxDone,这里忽略它。
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交事务: %w", err)
	}
	return nil
}

// WithTx 在一个事务里跑 fn;fn 返回错误 ⇒ 回滚,nil ⇒ 提交。
//
// ⚠️ fn 拿到的是**绑定在事务上的** Store(不是外层那个),
// 所以 fn 里对它的写都在同一事务里,fn 返回 nil 才提交。
//
// ⚠️⚠️ **fn 里必须只用 fn 给的那个 Store** —— 用外层那个会**死等**:
// 连接池上限是 1,唯一那条连接正被这个事务占着,外层 Store 的 SQL 会一直等下去。
//
// ✅ fn 给的那个 Store 是**绑定在事务上的**:它在事务里调
// AcquireLease / RenewLease / ReleaseLease / ClaimForMaintenance / ReleaseMaintenance /
// IncrementForbidden / IncrementUsed /
// SetStatus / SetQuota / UpdateAccount 全部可用 —— 这些方法在事务内会**复用外层事务**,
// 不会再去开一个(所以不会嵌套、不会死等)。
// 唯独 fn 里**再调 WithTx** 会报错(不能在事务里再开事务)。
func (s *Store) WithTx(ctx context.Context, fn func(pool.Store) error) error {
	return s.runInTx(ctx, func(tx querier) error {
		txStore := &Store{db: s.db, q: tx, now: s.now, inTx: true}
		return fn(txStore)
	})
}

// ---- 账号 CRUD ----

// InsertAccount 插入一个账号,返回 id。
// 邮箱重复返回 pool.ErrEmailExists。
func (s *Store) InsertAccount(ctx context.Context, a pool.Account) (int64, error) {
	if !a.Status.Valid() {
		return 0, fmt.Errorf("状态 %q 不在词表里", a.Status)
	}
	now := s.nowSec()
	created := a.CreatedAt
	if created.IsZero() {
		created = now
	}
	email := normalizeEmail(a.Email)
	if email == "" {
		return 0, errors.New("邮箱不能为空")
	}
	// ⚠️ device_id 挡空:NOT NULL 挡不住空串 ——
	// 一批账号都塞空串 = 全批账号共用「同一台设备」,比共用指纹严重得多。
	// 错误文本里**只有 id 与模板 id 这类非凭据信息**,绝不带邮箱。
	if strings.TrimSpace(a.DeviceID) == "" {
		return 0, errors.New("设备 id 不能为空")
	}
	res, err := s.q.ExecContext(ctx, `
INSERT INTO accounts (
  email, access_token, refresh_token, status, status_until,
  fingerprint_id, device_id, session_id, image_remaining, image_reset_at, quota_checked_at,
  forbidden_count, used_count, last_error, proxy_url, proxy_identity,
  created_at, updated_at
) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		email, nullString(a.AccessToken), nullString(a.RefreshToken), string(a.Status), toDBTime(a.StatusUntil),
		a.FingerprintID, a.DeviceID, nullString(a.SessionID), nullInt(a.ImageRemaining), toDBTime(a.ImageResetAt), toDBTime(a.QuotaCheckedAt),
		a.ForbiddenCount, a.UsedCount, nullString(a.LastError), nullString(a.ProxyURL), nullString(a.ProxyIdentity),
		toDBTime(created), toDBTime(now),
	)
	if err != nil {
		return 0, mapWriteError(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("取自增 id: %w", err)
	}
	return id, nil
}

// GetAccount 按 id 取账号;不存在返回 pool.ErrNotFound。
func (s *Store) GetAccount(ctx context.Context, id int64) (pool.Account, error) {
	row := s.q.QueryRowContext(ctx, `SELECT `+accountColumns+` FROM accounts WHERE id = ?`, id)
	a, err := scanAccount(row)
	if errors.Is(err, sql.ErrNoRows) {
		return pool.Account{}, fmt.Errorf("%w: id=%d", pool.ErrNotFound, id)
	}
	if err != nil {
		return pool.Account{}, fmt.Errorf("读账号 id=%d: %w", id, err)
	}
	return a, nil
}

// GetAccountByEmail 按邮箱取账号;不存在返回 pool.ErrNotFound。
//
// ⚠️ 错误文本里**绝不带邮箱** —— 邮箱是凭据的一半。
func (s *Store) GetAccountByEmail(ctx context.Context, email string) (pool.Account, error) {
	row := s.q.QueryRowContext(ctx, `SELECT `+accountColumns+` FROM accounts WHERE email = ?`, normalizeEmail(email))
	a, err := scanAccount(row)
	if errors.Is(err, sql.ErrNoRows) {
		return pool.Account{}, fmt.Errorf("%w: 按邮箱查询无结果", pool.ErrNotFound)
	}
	if err != nil {
		return pool.Account{}, fmt.Errorf("按邮箱读账号: %w", err)
	}
	return a, nil
}

// UpdateAccount 更新资料字段(不含 status 与租约字段)。
//
// ⚠️ **不改 status、status_until**:状态只能经 SetStatus 或租约操作改,
//
//	否则会绕开「in_use 的号不能被别人领走」这条不变量。
//
// ⚠️ **不改 lease_token / lease_expires_at**:同理,租约只归租约原语管。
// ⚠️ **不改 forbidden_count / used_count**:计数只归 IncrementForbidden / IncrementUsed 管
//
//	(那两个是原子读-改-写,这里原样写回去会把并发累加的结果抹掉)。
//
// ⚠️ **不改 email**:邮箱是身份键,改它会让 GetAccountByEmail 的指向漂移;
//
//	真要换邮箱应该走删除+插入,而不是原地改。
//
// ⚠️ **不改 created_at**:那是入库时间,不可变。
//
// ⚠️ **不改额度字段**(image_remaining / image_reset_at / quota_checked_at):
// 额度**只归 SetQuota 管**。原因:「读-改-写」天然带回**过期快照** ——
// 调用方读到账号之后,额度巡检可能刚好把额度写成 0;
// 调用方再 UpdateAccount 就把额度**盖回旧值** ⇒ 额度事实丢失
// ⇒ 好号被当成额度未知。
//
// ⚠️ **调用方必须带上非空 device_id**:空的(或全是空格的)device_id
// 会被守卫挡下,报「设备 id 不能为空」——
// 「只想改 token」的调用方也得把 device_id 原样带回来。
func (s *Store) UpdateAccount(ctx context.Context, a pool.Account) error {
	// ⚠️ device_id 挡空:与 InsertAccount 同一条规则 ——
	// 能把某个号的 device_id 改成空串,它的 EffectiveSessionID() 就会返回空串,
	// 发出空的 oai-session-id 头(等于「没有会话」)。
	// ⚠️ 守卫必须**在 UPDATE 之前**:先改坏再报错就晚了。
	if strings.TrimSpace(a.DeviceID) == "" {
		return errors.New("设备 id 不能为空")
	}
	now := s.nowSec()
	res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET
  access_token = ?, refresh_token = ?,
  fingerprint_id = ?, device_id = ?, session_id = ?,
  last_error = ?, proxy_url = ?, proxy_identity = ?,
  updated_at = ?
WHERE id = ?`,
		nullString(a.AccessToken), nullString(a.RefreshToken),
		a.FingerprintID, a.DeviceID, nullString(a.SessionID),
		nullString(a.LastError), nullString(a.ProxyURL), nullString(a.ProxyIdentity),
		toDBTime(now),
		a.ID,
	)
	if err != nil {
		return mapWriteError(err)
	}
	return checkAffected(res, a.ID)
}

// scanAccountRows 把查询结果扫成账号切片。
//
// ⚠️ **ListAccounts 与 ListCandidates 共用它** —— 两段扫描代码逐字相同,
// 抄两份的话,将来加列/换扫描策略容易只改一处。
//
// ⚠️ errPrefix 只进**错误文本**(「账号」/「候选账号」),
// **不带邮箱/token/任何行内容**。
func scanAccountRows(rows *sql.Rows, errPrefix string) ([]pool.Account, error) {
	out := make([]pool.Account, 0, 8)
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, fmt.Errorf("扫描%s行: %w", errPrefix, err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历%s行: %w", errPrefix, err)
	}
	return out, nil
}

// ListAccounts 列出全部账号,按 id 升序。
func (s *Store) ListAccounts(ctx context.Context) ([]pool.Account, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT `+accountColumns+` FROM accounts ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("列账号: %w", err)
	}
	defer rows.Close()
	return scanAccountRows(rows, "账号")
}

// ListCandidates 列出 fresh 的候选账号,按 (used_count, id) 升序,最多 limit 条。
//
// ⚠️ **有界**:limit > 0 时 SQL 里带 LIMIT ⇒ **Go 侧**只有 limit 行进内存,
// 与账号总数无关。
//
// ⚠️ **DB 侧要靠索引**:只有 `idx_accounts_status(status)` 的话,SQLite 会把
// **所有 fresh 行**取出来做**临时 B 树排序**再截 LIMIT ⇒ DB 侧仍是 O(账号数)。
// 所以 schema_index.sql 里必须有复合索引 **(status, used_count, id)** ——
// 有了它,ORDER BY 直接走索引,不用临时 B 树,读取量也只到 limit 行。
// (实测证据:EXPLAIN QUERY PLAN 里 **不该再出现** `USE TEMP B-TREE FOR ORDER BY`)
//
// ⚠️ 排序与 Scheduler.pickCandidates 的轮换规则一致(被用得最少的先出去),
// 只不过这里把它**下推到 SQL**,不必把整表读进内存再排。
func (s *Store) ListCandidates(ctx context.Context, limit int) ([]pool.Account, error) {
	query := `SELECT ` + accountColumns + ` FROM accounts WHERE status = 'fresh' ORDER BY used_count ASC, id ASC`
	args := make([]any, 0, 1)
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("列候选账号: %w", err)
	}
	defer rows.Close()
	return scanAccountRows(rows, "候选账号")
}

// ListExpired 列出「状态自带到期时间且已经到期」的账号。
//
// ⚠️ **候选集只有三种状态**(pool.ExpiringStatuses)——
// ⚠️ **in_use 不在其中**:in_use 的 status_until 是**租约到期时间**,
// 把它算进来 ⇒ 正在干活的号会被当成到期号。
//
// ⚠️ **有界**:limit > 0 时 SQL 里带 LIMIT ⇒ Go 侧只有 limit 行进内存。
//
// ⚠️ **DB 侧要靠索引**:schema_index.sql 里有复合索引 **(status, status_until)** ——
// 没有它,SQLite 要把符合 status 的全部行取出来再过滤 status_until。
//
// ⚠️ **排序按 (status_until, id)**:先到期的先回池,避免有一批号永远排在后面。
func (s *Store) ListExpired(ctx context.Context, cutoff time.Time, limit int) ([]pool.Account, error) {
	statuses := pool.ExpiringStatuses
	holders := make([]string, len(statuses))
	args := make([]any, 0, len(statuses)+2)
	for i, st := range statuses {
		holders[i] = "?"
		args = append(args, string(st))
	}
	query := `SELECT ` + accountColumns + ` FROM accounts WHERE status IN (` +
		strings.Join(holders, ",") + `) AND status_until IS NOT NULL AND status_until <= ?`
	args = append(args, cutoff.Unix())
	query += ` ORDER BY status_until ASC, id ASC`
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("列到期账号: %w", err)
	}
	defer rows.Close()
	return scanAccountRows(rows, "到期账号")
}

// ListByStatus 列出「状态在这几个值里」的账号,最多 limit 条。
//
// ⚠️ **有界**:limit > 0 时 SQL 里带 LIMIT ⇒ Go 侧只有 limit 行进内存。
//
// ⚠️ **DB 侧要靠索引**:schema_index.sql 里有 idx_accounts_status。
func (s *Store) ListByStatus(ctx context.Context, statuses []pool.Status, limit int) ([]pool.Account, error) {
	if len(statuses) == 0 {
		return []pool.Account{}, nil
	}
	holders := make([]string, len(statuses))
	args := make([]any, 0, len(statuses)+1)
	for i, st := range statuses {
		holders[i] = "?"
		args = append(args, string(st))
	}
	query := `SELECT ` + accountColumns + ` FROM accounts WHERE status IN (` +
		strings.Join(holders, ",") + `) ORDER BY id ASC`
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("列指定状态的账号: %w", err)
	}
	defer rows.Close()
	return scanAccountRows(rows, "指定状态的账号")
}

// SetTokens 覆盖账号的 access_token 与 refresh_token。
//
// ⚠️ **窄写**:只动这两个字段 + updated_at。
//
// ⚠️ **空 token 一律拒绝**:窄写方法从此**不能用来「清空」token**。
// 理由:空串会落成 SQL NULL ⇒ 库里那个号就变成「压根没带 refresh_token」
// ⇒ 下一轮续期时按「没带凭据」判死 ⇒ **把好号打死**。
// (池侧的 refreshOne 也有一道同样的守卫,这里是**根因**上的第二道防线:
// 任何调用方都写不进空 token。)
func (s *Store) SetTokens(ctx context.Context, id int64, accessToken, refreshToken string) error {
	if accessToken == "" || refreshToken == "" {
		// ⚠️ 错误文本里只有账号 id,**不带任何 token 值**。
		return fmt.Errorf("账号 id=%d: 新 token 不能为空", id)
	}
	now := s.nowSec()
	res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET access_token = ?, refresh_token = ?, updated_at = ? WHERE id = ?`,
		nullString(accessToken), nullString(refreshToken), toDBTime(now), id)
	if err != nil {
		return mapWriteError(err)
	}
	return checkAffected(res, id)
}

// ---- 租约原语 ----

// AcquireLease 从候选里原子地领用一个账号。
//
// ⚠️ **原子性靠两步**:先 SELECT 出候选(fresh),再对**每一个**候选跑
// `UPDATE ... WHERE id=? AND status='fresh'` —— 只有 RowsAffected==1 的那次算领到。
// 并发时两个事务抢同一个号,只有一个能改成功。
// ⚠️ 整个过程必须在一个事务里,否则 SELECT 与 UPDATE 之间有窗口。
//
// ⚠️ 候选的 SELECT 已经带了 status='fresh'(取号只需在 fresh 里挑),
// 但那只是**筛选**;真正决定「能不能领走」的是 UPDATE 里的同一句 ——
// 它是原子的,是两个事务抢同一个号时的最后一道闸。
func (s *Store) AcquireLease(ctx context.Context, req pool.AcquireRequest) (pool.Lease, error) {
	// ⚠️ 已经在事务里 ⇒ 复用外层事务,不要再开一个(连接池上限 1,会死等)。
	if s.inTx {
		return s.acquireLease(ctx, req, s.q)
	}
	var lease pool.Lease
	err := s.runInTx(ctx, func(q querier) error {
		l, err := s.acquireLease(ctx, req, q)
		if err != nil {
			return err
		}
		lease = l
		return nil
	})
	if err != nil {
		return pool.Lease{}, err
	}
	return lease, nil
}

// acquireLease 是真正干活的版本,接受 querier ——
// 顶层方法开事务后调它,事务内的 Store 也直接调它(同一个 q),**同一条路径**。
//
// ⚠️ 这就是「事务内的 Store 走同一条路径」的落地:领号逻辑只有一份,
//
//	顶层与事务内跑的是同一段代码,不存在「事务内的 Store 走另一套语义」的问题。
func (s *Store) acquireLease(ctx context.Context, req pool.AcquireRequest, q querier) (pool.Lease, error) {
	now := req.Now
	if now.IsZero() {
		now = s.now()
	}
	now = now.Truncate(time.Second)
	ttl := req.TTL
	if ttl <= 0 {
		ttl = pool.DefaultLeaseTTL
	}
	expires := now.Add(ttl).Truncate(time.Second)

	ids, err := candidateIDs(ctx, q, req.Candidates)
	if err != nil {
		return pool.Lease{}, err
	}
	for _, id := range ids {
		token := util.NewUUID()
		claimed, err := claimAccount(ctx, q, id, token, expires, now)
		if err != nil {
			return pool.Lease{}, err
		}
		if !claimed {
			// 候选已经过时(被别人领走了)⇒ 试下一个候选。
			continue
		}
		a, err := getAccountBy(ctx, q, id)
		if err != nil {
			return pool.Lease{}, err
		}
		return pool.Lease{Account: a, Token: token, ExpiresAt: expires}, nil
	}
	return pool.Lease{}, pool.ErrNoAvailableAccount
}

// claimAccount 尝试把某个候选账号领下来(盖上租约令牌)。
//
// ⚠️ **「这个号是不是 fresh」只在这里判一次** —— UPDATE 的 WHERE 里带着 status='fresh'。
// 候选列表是 SELECT 出来的,可能已经过时(两个事务抢同一个号),
// 这道守卫就是最后一道闸:号已经不是 fresh,就改不动它。
// 返回 true = 领到了(影响 1 行);false = 没领到(影响 0 行)。
func claimAccount(ctx context.Context, q querier, id int64, token string, expires, now time.Time) (bool, error) {
	res, err := q.ExecContext(ctx, `
UPDATE accounts SET
  status = 'in_use', status_until = ?, lease_token = ?, lease_expires_at = ?, updated_at = ?
WHERE id = ? AND status = 'fresh'`,
		toDBTime(expires), token, toDBTime(expires), toDBTime(now), id,
	)
	if err != nil {
		return false, fmt.Errorf("领用账号 id=%d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("看领用影响行数: %w", err)
	}
	return n == 1, nil
}

// candidateIDs 列出候选账号 id(只取 fresh 的)。
//
// ⚠️ 候选非空时在 **Go 里**拼 `id IN (?,?,…)` —— 不要用 json_each
//
//	(那是 SQLite 的 JSON1 扩展,给它添依赖不划算)。
func candidateIDs(ctx context.Context, q querier, candidates []int64) ([]int64, error) {
	query := `SELECT id FROM accounts WHERE status = 'fresh'`
	args := make([]any, 0, len(candidates))
	if len(candidates) > 0 {
		query += ` AND id IN (` + placeholders(len(candidates)) + `)`
		for _, id := range candidates {
			args = append(args, id)
		}
	}
	query += ` ORDER BY id`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("查候选账号: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("扫描候选 id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历候选 id: %w", err)
	}
	return ids, nil
}

// maintenanceCandidateIDs 列出「可以被认领做维护」的候选账号 id。
//
// ⚠️ **条件与 claimMaintenance 的守卫一致** —— 少一个条件就会白跑一趟。
// ⚠️ **排序按 id 升序** —— 先来的先服务,免得一个节点一直抢不到。
// ⚠️ **LIMIT 用占位符** —— 不拼整数字面量(那要额外 import strconv);
// Postgres 侧也支持 `LIMIT $n` ⇒ 两套实现同一个写法。
func maintenanceCandidateIDs(ctx context.Context, q querier, statuses []pool.Status, now time.Time, limit int) ([]int64, error) {
	if len(statuses) == 0 {
		return nil, nil
	}
	query := `SELECT id FROM accounts WHERE status IN (` + placeholders(len(statuses)) +
		`) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= ?)`
	args := make([]any, 0, len(statuses)+2)
	for _, st := range statuses {
		args = append(args, string(st))
	}
	args = append(args, toDBTime(now))
	query += ` ORDER BY id`
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("查维护候选账号: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("扫描维护候选 id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历维护候选 id: %w", err)
	}
	return ids, nil
}

// placeholders 生成 n 个 ?,?,… 的占位串。
func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

// RenewLease 续租:把 lease_expires_at 往后推,并同步 status_until。
// 令牌对不上(已被顶掉/已归还)⇒ pool.ErrLeaseLost。
func (s *Store) RenewLease(ctx context.Context, token string, ttl time.Duration) (pool.Lease, error) {
	// ⚠️ 已经在事务里 ⇒ 复用外层事务,不要再开一个(连接池上限 1,会死等)。
	if s.inTx {
		return s.renewLease(ctx, token, ttl, s.q)
	}
	var lease pool.Lease
	err := s.runInTx(ctx, func(q querier) error {
		l, err := s.renewLease(ctx, token, ttl, q)
		if err != nil {
			return err
		}
		lease = l
		return nil
	})
	if err != nil {
		return pool.Lease{}, err
	}
	return lease, nil
}

// renewLease 是真正干活的版本,接受 querier ——
// 顶层方法开事务后调它,事务内的 Store 也直接调它(同一个 q),**同一条路径**。
func (s *Store) renewLease(ctx context.Context, token string, ttl time.Duration, q querier) (pool.Lease, error) {
	if ttl <= 0 {
		ttl = pool.DefaultLeaseTTL
	}
	now := s.nowSec()
	expires := now.Add(ttl).Truncate(time.Second)

	// ⚠️ 条件里带 lease_expires_at > now:已过期的租约不许续 ——
	//   否则一个卡了很久的节点醒来能把别人的新租约抢走。
	res, err := q.ExecContext(ctx, `
UPDATE accounts SET lease_expires_at = ?, status_until = ?, updated_at = ?
WHERE lease_token = ? AND lease_expires_at IS NOT NULL AND lease_expires_at > ?`,
		toDBTime(expires), toDBTime(expires), toDBTime(now), token, toDBTime(now),
	)
	if err != nil {
		return pool.Lease{}, fmt.Errorf("续租: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return pool.Lease{}, fmt.Errorf("看续租影响行数: %w", err)
	}
	if n != 1 {
		return pool.Lease{}, pool.ErrLeaseLost
	}
	a, err := getAccountByToken(ctx, q, token)
	if err != nil {
		return pool.Lease{}, err
	}
	return pool.Lease{Account: a, Token: token, ExpiresAt: expires}, nil
}

// ReleaseLease 归还租约:清租约字段 + 把状态落到 next。
//
// ⚠️ **令牌校验就是 WHERE 里的 lease_token**:对不上(或已归还)⇒ pool.ErrLeaseLost。
//
//	这条是 ABA 防护 —— A 的租约超时被 B 领走后,A 迟到的归还不能把 B 的租约释放掉。
//
// ⚠️ **只允许从 in_use 迁出**(M94):状态不是 in_use 的号(比如被别的路径改成了 suspect),
// 这次归还必须失败,否则会把撕裂写「洗」回 fresh。
//
// 令牌对不上与状态不对,**都**返回 pool.ErrLeaseLost。
func (s *Store) ReleaseLease(ctx context.Context, token string, next pool.Status, until time.Time) error {
	if !next.Valid() {
		return fmt.Errorf("状态 %q 不在词表里", next)
	}
	now := s.nowSec()
	res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET
  status = ?, status_until = ?, lease_token = NULL, lease_expires_at = NULL, updated_at = ?
WHERE lease_token = ? AND status = 'in_use'`,
		string(next), toDBTime(until), toDBTime(now), token,
	)
	if err != nil {
		return fmt.Errorf("归还租约: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("看归还影响行数: %w", err)
	}
	if n != 1 {
		return pool.ErrLeaseLost
	}
	return nil
}

// ReclaimExpiredLeases 把 in_use 且租约已过期的账号改回 fresh,返回改了几条。
//
// ⚠️ 这是**机械动作**,不判断「该不该回收」—— 什么时候回收由上层(P3-4)决定。
func (s *Store) ReclaimExpiredLeases(ctx context.Context, now time.Time) (int64, error) {
	if now.IsZero() {
		now = s.now()
	}
	now = now.Truncate(time.Second)
	res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET
  status = 'fresh', status_until = NULL,
  lease_token = NULL, lease_expires_at = NULL, updated_at = ?
WHERE status = 'in_use' AND lease_expires_at IS NOT NULL AND lease_expires_at <= ?`,
		toDBTime(now), toDBTime(now),
	)
	if err != nil {
		return 0, fmt.Errorf("回收过期租约: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("看回收影响行数: %w", err)
	}
	return n, nil
}

// ClaimForMaintenance 认领一批账号(盖上维护租约)。
//
// ⚠️ **形状照抄 acquireLease** —— 先 SELECT 候选,再对每个候选跑一条
// 带守卫的 UPDATE,影响 1 行才算领到。
// ⚠️ **守卫是「状态对得上 且 租约空着或已过期」** —— 原子性就靠它。
//
// ⚠️ **事务里也要能用** —— 与 AcquireLease / RenewLease / ReleaseLease 同一个口径:
// inTx 时**复用外层事务**,不去开新事务(连接池上限 1,开新事务会死等)。
func (s *Store) ClaimForMaintenance(ctx context.Context, statuses []pool.Status, limit int, ttl time.Duration) ([]pool.Lease, error) {
	// ⚠️ 已经在事务里 ⇒ 复用外层事务,不要再开一个(连接池上限 1,会死等)。
	if s.inTx {
		return s.claimForMaintenance(ctx, statuses, limit, ttl, s.q)
	}
	var claims []pool.Lease
	err := s.runInTx(ctx, func(q querier) error {
		cs, err := s.claimForMaintenance(ctx, statuses, limit, ttl, q)
		if err != nil {
			return err
		}
		claims = cs
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claims, nil
}

// claimForMaintenance 是真正干活的版本,接受 querier ——
// 顶层方法开事务后调它,事务内的 Store 也直接调它(同一个 q),**同一条路径**。
//
// ⚠️ 与 acquireLease 的拆法一样:**领号逻辑只有一份**,
// 顶层与事务内跑的是同一段代码,不存在「事务内的 Store 走另一套语义」的问题。
func (s *Store) claimForMaintenance(ctx context.Context, statuses []pool.Status, limit int, ttl time.Duration, q querier) ([]pool.Lease, error) {
	// ⚠️ **维护认领永远不碰 fresh 的号** —— 请求路径(AcquireLease)只领 fresh 的号;
	//   两者共用同一对租约列 ⇒ 撞上就是两个 worker 同时动一个号。
	//   ⇒ 由**代码**保证(而不是靠注释提醒调用方)。
	statuses = withoutFresh(statuses)
	if len(statuses) == 0 {
		return nil, nil
	}
	if ttl <= 0 {
		ttl = pool.DefaultLeaseTTL
	}
	now := s.nowSec()
	expires := now.Add(ttl).Truncate(time.Second)

	ids, err := maintenanceCandidateIDs(ctx, q, statuses, now, limit)
	if err != nil {
		return nil, err
	}
	claims := make([]pool.Lease, 0, len(ids))
	for _, id := range ids {
		token := util.NewUUID()
		ok, err := claimMaintenance(ctx, q, id, statuses, token, expires, now)
		if err != nil {
			return nil, err
		}
		if !ok {
			// 候选已经过时(被别人认领了)⇒ 试下一个候选。
			continue
		}
		a, err := getAccountBy(ctx, q, id)
		if err != nil {
			return nil, err
		}
		claims = append(claims, pool.Lease{Account: a, Token: token, ExpiresAt: expires})
	}
	return claims, nil
}

// ClaimForMaintenanceIDs 认领**指定的几个**账号(盖上维护租约)。
//
// ⚠️ **形状照抄 claimForMaintenance** —— 逐个 id 跑一条带守卫的 UPDATE,影响 1 行才算领到。
// ⚠️ **守卫是「不是 fresh、不是 in_use 且 租约空着或已过期」** —— 原子性就靠它。
// ⚠️ **事务里也要能用** —— inTx 时复用外层事务,不去开新事务(连接池上限 1,开新事务会死等)。
func (s *Store) ClaimForMaintenanceIDs(ctx context.Context, ids []int64, ttl time.Duration) ([]pool.Lease, error) {
	if s.inTx {
		return s.claimForMaintenanceIDs(ctx, ids, ttl, s.q)
	}
	var claims []pool.Lease
	err := s.runInTx(ctx, func(q querier) error {
		cs, err := s.claimForMaintenanceIDs(ctx, ids, ttl, q)
		if err != nil {
			return err
		}
		claims = cs
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claims, nil
}

// claimForMaintenanceIDs 是真正干活的版本,接受 querier ——
// 顶层方法开事务后调它,事务内的 Store 也直接调它(同一个 q),**同一条路径**。
func (s *Store) claimForMaintenanceIDs(ctx context.Context, ids []int64, ttl time.Duration, q querier) ([]pool.Lease, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if ttl <= 0 {
		ttl = pool.DefaultLeaseTTL
	}
	now := s.nowSec()
	expires := now.Add(ttl).Truncate(time.Second)
	claims := make([]pool.Lease, 0, len(ids))
	for _, id := range ids {
		token := util.NewUUID()
		ok, err := claimMaintenanceByID(ctx, q, id, token, expires, now)
		if err != nil {
			return nil, err
		}
		if !ok {
			// 候选已经过时(被别人认领了 / 已经变成 fresh 了)⇒ 跳过。
			continue
		}
		a, err := getAccountBy(ctx, q, id)
		if err != nil {
			return nil, err
		}
		claims = append(claims, pool.Lease{Account: a, Token: token, ExpiresAt: expires})
	}
	return claims, nil
}

// claimMaintenanceByID 尝试把某个账号领下来做维护(**按 id 认领**)。
//
// ⚠️ **守卫是「不是 fresh、不是 in_use 且 租约空着或已过期」** —— 与 claimMaintenance 同口径。
// ⚠️ **「永不碰 in_use」是第八轮补的**(任务评审发现)—— 理由见 §3.1 的接口注释。
// ⚠️ **只更新租约两列,不动 status** —— 状态机只归 SetStatus / SetStatusGuarded 管。
// ⚠️ **「已过期」用 `<=`** —— 与 ReclaimExpiredLeases 的口径一致。
func claimMaintenanceByID(ctx context.Context, q querier, id int64, token string, expires, now time.Time) (bool, error) {
	query := `UPDATE accounts SET lease_token = ?, lease_expires_at = ?, updated_at = ?
WHERE id = ? AND status NOT IN (?, ?) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= ?)`
	res, err := q.ExecContext(ctx, query, token, toDBTime(expires), toDBTime(now), id, string(pool.StatusFresh), string(pool.StatusInUse), toDBTime(now))
	if err != nil {
		return false, fmt.Errorf("按 id 认领维护账号 id=%d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("看按 id 认领影响行数: %w", err)
	}
	return n == 1, nil
}

// withoutFresh 把「fresh」从状态列表里去掉。
//
// ⚠️ **维护认领永远不碰 fresh 的号** —— 请求路径(AcquireLease)只领 fresh 的号;
//
//	两者共用同一对租约列 ⇒ 同一个号被两边同时动 ⇒ 正是本卡要防的那个窗口。
//	⇒ 就算调用方把 fresh 传进来,实现层也**去掉它**(由代码保证,不由注释保证)。
func withoutFresh(statuses []pool.Status) []pool.Status {
	out := make([]pool.Status, 0, len(statuses))
	for _, st := range statuses {
		if st == pool.StatusFresh {
			continue
		}
		out = append(out, st)
	}
	return out
}

// claimMaintenance 尝试把某个账号领下来做维护。
//
// ⚠️ **守卫有两段** —— 状态对得上 **且** 租约空着或已过期。
// ⚠️ **只更新租约两列,不动 status** —— 状态机只归 SetStatus 管。
// ⚠️ **「已过期」用 `<=`** —— 与 ReclaimExpiredLeases 的口径一致。
func claimMaintenance(ctx context.Context, q querier, id int64, statuses []pool.Status, token string, expires, now time.Time) (bool, error) {
	if len(statuses) == 0 {
		return false, nil
	}
	query := `UPDATE accounts SET lease_token = ?, lease_expires_at = ?, updated_at = ? WHERE id = ? AND status IN (` +
		placeholders(len(statuses)) + `) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= ?)`
	args := make([]any, 0, len(statuses)+4)
	args = append(args, token, toDBTime(expires), toDBTime(now), id)
	for _, st := range statuses {
		args = append(args, string(st))
	}
	args = append(args, toDBTime(now))
	res, err := q.ExecContext(ctx, query, args...)
	if err != nil {
		return false, fmt.Errorf("认领维护账号 id=%d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("看认领影响行数: %w", err)
	}
	return n == 1, nil
}

// ReleaseMaintenance 归还维护租约。
//
// ⚠️ **令牌对不上 ⇒ pool.ErrLeaseLost** —— 与 RenewLease / ReleaseLease 同一个口径。
// ⚠️ **只核对 `lease_token`,不核对租约是否过期** ——
//
//	⇒ 「已过期但**还没被别人接管**」的租约**仍然可以归还**(返回 nil);
//	⇒ 「已过期**且已被接管**」⇒ 令牌对不上 ⇒ `pool.ErrLeaseLost`(ABA 防护)。
//
// ⚠️ **不改 status** —— 维护租约不是请求租约。
//
// ⚠️ **用 s.q 而不是新开事务** —— 与 ReleaseLease 同一个口径:
// s.q 在事务里就是那条事务的 querier ⇒ 事务内调用也安全。
func (s *Store) ReleaseMaintenance(ctx context.Context, token string) error {
	now := s.nowSec()
	res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET lease_token = NULL, lease_expires_at = NULL, updated_at = ?
WHERE lease_token = ?`, toDBTime(now), token)
	if err != nil {
		return fmt.Errorf("归还维护租约: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("看归还影响行数: %w", err)
	}
	if n != 1 {
		return pool.ErrLeaseLost
	}
	return nil
}

// SetStatusGuarded 在持有维护租约的前提下改状态,并消费掉这个租约。
//
// ⚠️ **守卫是 `lease_token = ?`** —— 令牌对不上 ⇒ 影响 0 行 ⇒ pool.ErrLeaseLost ⇒ 一个字都不写。
// ⚠️ **租约被消费** —— 状态与租约两列在**同一条 UPDATE** 里改,
//
//	所以不存在「状态改了、租约还在」的中间态。
//
// ⚠️ **不改额度字段**(与 SetStatus 同一个口径)。
//
// ⚠️ **用 s.q 而不是新开事务** —— 与 ReleaseLease / ReleaseMaintenance 同一个口径:
//
//	s.q 在事务里就是那条事务的 querier ⇒ 事务内调用也安全。
func (s *Store) SetStatusGuarded(ctx context.Context, id int64, st pool.Status, until time.Time, reason string, leaseToken string) error {
	if !st.Valid() {
		return fmt.Errorf("状态 %q 不在词表里", st)
	}
	now := s.nowSec()
	res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET
  status = ?, status_until = ?, last_error = ?, updated_at = ?,
  lease_token = NULL, lease_expires_at = NULL
WHERE id = ? AND lease_token = ?`,
		string(st), toDBTime(until), nullString(reason), toDBTime(now), id, leaseToken,
	)
	if err != nil {
		return fmt.Errorf("带租约改状态 id=%d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("看带租约改状态影响行数: %w", err)
	}
	if n != 1 {
		return pool.ErrLeaseLost
	}
	return nil
}

// ---- 状态与计数 ----

// SetStatus 设置状态与解除时间,并把 reason 存进 last_error。
//
// ⚠️ 状态**不在词表里就直接报错** —— 存储层也要挡一道,
//
//	不能把垃圾状态写进库(否则取号永远取不到,而且事后没人知道是哪写错的)。
//
// ⚠️ **离开 in_use 时清掉租约字段**(M82):租约字段残留会让过期令牌还能改状态。
//
//	判据是**新状态** —— 改成 in_use 时**保留**原租约字段
//	(领用走 AcquireLease,SetStatus 不该用来置 in_use)。
func (s *Store) SetStatus(ctx context.Context, id int64, st pool.Status, until time.Time, reason string) error {
	if !st.Valid() {
		return fmt.Errorf("状态 %q 不在词表里", st)
	}
	now := s.nowSec()
	res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET
  status = ?, status_until = ?, last_error = ?, updated_at = ?,
  lease_token      = CASE WHEN ? <> 'in_use' THEN NULL ELSE lease_token      END,
  lease_expires_at = CASE WHEN ? <> 'in_use' THEN NULL ELSE lease_expires_at END
WHERE id = ?`,
		string(st), toDBTime(until), nullString(reason), toDBTime(now),
		string(st), string(st), id,
	)
	if err != nil {
		return fmt.Errorf("设置状态 id=%d: %w", id, err)
	}
	return checkAffected(res, id)
}

// IncrementForbidden 把 403 计数 +1 并返回**新的**计数。
//
// ⚠️ 「+1」与「读回新值」在同一个事务里,否则并发下读到的是别人的值。
func (s *Store) IncrementForbidden(ctx context.Context, id int64) (int, error) {
	// ⚠️ 已经在事务里 ⇒ 复用外层事务,不要再开一个(连接池上限 1,会死等)。
	//   P3-9 要把「403 计数 +1」与「状态改 suspect」放进同一个事务,靠的就是这条路。
	if s.inTx {
		return s.incrementForbidden(ctx, id, s.q)
	}
	var count int
	err := s.runInTx(ctx, func(q querier) error {
		c, err := s.incrementForbidden(ctx, id, q)
		if err != nil {
			return err
		}
		count = c
		return nil
	})
	if err != nil {
		return 0, err
	}
	return count, nil
}

// incrementForbidden 是真正干活的版本,接受 querier ——
// 顶层方法开事务后调它,事务内的 Store 也直接调它(同一个 q),**同一条路径**。
//
// ⚠️ 「+1」与「读回新值」必须在同一个事务里,否则并发下读到的是别人的值。
func (s *Store) incrementForbidden(ctx context.Context, id int64, q querier) (int, error) {
	now := s.nowSec()
	res, err := q.ExecContext(ctx, `
UPDATE accounts SET forbidden_count = forbidden_count + 1, updated_at = ? WHERE id = ?`,
		toDBTime(now), id,
	)
	if err != nil {
		return 0, fmt.Errorf("累加 403 计数 id=%d: %w", id, err)
	}
	if err := checkAffected(res, id); err != nil {
		return 0, err
	}
	var count int
	row := q.QueryRowContext(ctx, `SELECT forbidden_count FROM accounts WHERE id = ?`, id)
	if err := row.Scan(&count); err != nil {
		return 0, fmt.Errorf("读 403 计数 id=%d: %w", id, err)
	}
	return count, nil
}

// IncrementUsed 把使用次数 +1。
func (s *Store) IncrementUsed(ctx context.Context, id int64) error {
	now := s.nowSec()
	res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET used_count = used_count + 1, updated_at = ? WHERE id = ?`,
		toDBTime(now), id,
	)
	if err != nil {
		return fmt.Errorf("累加使用次数 id=%d: %w", id, err)
	}
	return checkAffected(res, id)
}

// SetQuota 记一次额度查询:remaining / reset_at / quota_checked_at。
//
// ⚠️ remaining 是 *int,两个值必须能分开:
//
//	传 nil        = 「额度未知」(还没查过,或上游没报限额)⇒ 落成 SQL NULL;
//	传非 nil 的 0 = 「额度用完了」                      ⇒ 落成 0。
//
//	把 nil 落成 0 就等于把好号当成用完的号下架了。
func (s *Store) SetQuota(ctx context.Context, id int64, remaining *int, resetAt time.Time) error {
	now := s.nowSec()
	res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET image_remaining = ?, image_reset_at = ?, quota_checked_at = ?, updated_at = ?
WHERE id = ?`,
		nullInt(remaining), toDBTime(resetAt), toDBTime(now), toDBTime(now), id,
	)
	if err != nil {
		return fmt.Errorf("写额度 id=%d: %w", id, err)
	}
	return checkAffected(res, id)
}

// ---- 小工具 ----

// getAccountBy 在给定 querier 上按 id 读账号。
func getAccountBy(ctx context.Context, q querier, id int64) (pool.Account, error) {
	row := q.QueryRowContext(ctx, `SELECT `+accountColumns+` FROM accounts WHERE id = ?`, id)
	a, err := scanAccount(row)
	if errors.Is(err, sql.ErrNoRows) {
		return pool.Account{}, fmt.Errorf("%w: id=%d", pool.ErrNotFound, id)
	}
	if err != nil {
		return pool.Account{}, fmt.Errorf("读账号 id=%d: %w", id, err)
	}
	return a, nil
}

// getAccountByToken 在给定 querier 上按租约令牌读账号。
func getAccountByToken(ctx context.Context, q querier, token string) (pool.Account, error) {
	row := q.QueryRowContext(ctx, `SELECT `+accountColumns+` FROM accounts WHERE lease_token = ?`, token)
	a, err := scanAccount(row)
	if errors.Is(err, sql.ErrNoRows) {
		return pool.Account{}, pool.ErrLeaseLost
	}
	if err != nil {
		return pool.Account{}, fmt.Errorf("按令牌读账号: %w", err)
	}
	return a, nil
}

// checkAffected 把「没改到行」翻译成 ErrNotFound。
func checkAffected(res sql.Result, id int64) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("看影响行数: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("%w: id=%d", pool.ErrNotFound, id)
	}
	return nil
}

// nullString 把空串变成 SQL NULL。
//
// ⚠️ 空串与 NULL 在这里等价(读回来都是零值),但存 NULL 更干净 ——
//
//	免得「这个号没有 refresh_token」和「这个号的 refresh_token 是空串」混成两件事。
func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// nullInt 把 nil 指针变成 SQL NULL。
func nullInt(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

// mapWriteError 把 SQLite 的唯一性冲突翻译成领域错误。
//
// ⚠️ 邮箱重复 ⇒ pool.ErrEmailExists;
//
//	设备 id 重复 ⇒ 另一个错误(设备 id 不是凭据,但也别说它是邮箱)。
//
// ⚠️ 会话 id 重复也要**专属文案**(M99):批量导入最容易撞它,
// 通用兜底只说「违反唯一性约束」,看不出是哪一列撞的。
func mapWriteError(err error) error {
	var se *msqlite.Error
	if errors.As(err, &se) && se.Code()&0xff == sqliteConstraint {
		msg := se.Error()
		switch {
		case strings.Contains(msg, "accounts.email"):
			return pool.ErrEmailExists
		case strings.Contains(msg, "accounts.device_id"):
			return errors.New("设备 id 已被占用")
		case strings.Contains(msg, "accounts.session_id"):
			return errors.New("会话 id 已被占用")
		}
		return fmt.Errorf("写入账号违反唯一性约束: %w", err)
	}
	return err
}
