// Package postgres 是 pool.Store 的 Postgres 实现。
//
// ⚠️ **为什么它是「照抄 SQLite 版」而不是重新设计** ——
// 账号池的语义(租约、维护认领、窄写口径)在两套实现里必须**逐字一致**:
// 同一套契约套件(internal/pool/pooltest)要跑两个实现,
// 任何一处语义漂移都会让套件失真 —— 而失真比「跑不起来」更危险。
// ⇒ 本文件 = internal/pool/sqlite/sqlite.go + 一张方言差异表(见各处 ⚠️ 标注)。
//
// ⚠️ **真正要紧的方言差异只有三处**:
//  1. 占位符:`?` → `$1, $2, …`(见 placeholders);
//  2. 取 id:Postgres 的 LastInsertId 不支持 ⇒ INSERT … RETURNING id;
//  3. 唯一性冲突:msqlite.Error → pgconn.PgError(见 mapWriteError)。
//
// ⚠️ **时间口径与 SQLite 侧完全相同** —— 「现在」来自 **Go 的时钟**(WithClock 可注入),
// 不是数据库的 now()。两套实现的时间口径一旦漂移,契约套件就失真(见 pooltest.Clock 的注释)。
package postgres

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"gptrgtry/internal/pool"
	"gptrgtry/internal/util"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
)

//go:embed schema.sql
var schemaSQL string

// driverName 是 pgx 的 stdlib 适配器注册的名字。
//
// ⚠️ **为什么用 stdlib 适配器而不是原生 pgx** ——
// 现有的 querier 接缝(见下)是 `*sql.DB` / `*sql.Tx` 的公共部分;
// pgx 的 stdlib 适配器让这两个类型**照常满足**它 ⇒ 存储层的代码结构
// 与 SQLite 侧**逐字相同** ⇒ 两套实现的差异被压到「方言」这一个维度里。
const driverName = "pgx"

// DefaultDSN 是单机/开发场景推荐的 DSN。
//
// ⚠️ **这里不带口令** —— DSN 是配置,不是凭据。
// 生产环境的口令走环境变量(PGPASSWORD)或运维注入的配置文件,绝不许写进代码。
const DefaultDSN = "postgres://postgres@127.0.0.1:5432/gptrgtry?sslmode=disable"

// pgUniqueViolation 是 Postgres 的 unique_violation SQLSTATE。
//
// ⚠️ **方言差异第 5 条** —— SQLite 侧比的是 `msqlite.Error.Code()&0xff == 19`,
// 这里比的是 SQLSTATE 字符串 "23505"。
const pgUniqueViolation = "23505"

// Store 是 pool.Store 的 Postgres 实现。
type Store struct {
	db *sql.DB
	// q 是真正发 SQL 的地方:顶层是 db,事务内是 tx。
	// ⚠️ 抽出来是为了让「顶层方法自己开事务 → 调私有实现 → 私有实现吃 querier」
	//   这条路径只有一份实现,不会出现「顶层走 db、事务内走 tx」的语义漂移。
	q   querier
	now func() time.Time
	// inTx 标记这个 Store 是否绑定在事务上。
	// ⚠️ 它存在只为挡住「事务里再开事务」(契约:withTx 的回调里不许再开外层事务)。
	inTx bool
}

// ⚠️ 编译期断言:这个实现必须真的满足 pool.Store ——
// 少一个方法会在接线的时候才暴露,那时改动面已经很大了。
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
//
// ⚠️ **必须与 SQLite 侧同名同形状** —— 契约套件要能推时钟
// (internal/pool/pooltest 的 open 第二个返回值就是它)。
func WithClock(f func() time.Time) Option {
	return func(s *Store) { s.now = f }
}

// Open 打开一个 Postgres 库,并把 schema 建好。
//
// ⚠️ **dsn 里有口令 ⇒ DSN 一个字都不许进错误文本**(见 scrubDSN)。
func Open(dsn string, opts ...Option) (*Store, error) {
	if dsn == "" {
		dsn = DefaultDSN
	}
	db, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("打开 postgres 库: %w", scrubDSN(dsn, err))
	}
	// ⚠️ **不设连接数上限** —— 与 SQLite 侧相反:
	//   SQLite 的写是整库串行的(压到 1 条连接才能压住 "database is locked"),
	//   Postgres 天生多连接并发 ⇒ 压到 1 反而把并发能力废掉了。
	//   ⚠️ 但**事务仍然绑定单条连接**(*sql.Tx 天生如此)——
	//   「事务内再开事务」那条守卫(inTx)与连接数无关,继续保留。
	//
	// ⚠️ **DDL 一条一条执行** —— 不是因为「整段 Exec 会失败」
	//   (pgx 在**没有参数**时走简单协议,一次能跑多条命令),
	//   而是为了**不依赖 pgx 的执行模式细节**:
	//   ① 每条 DDL 的错误能定位到**是哪一条**;
	//   ② 将来执行模式或驱动变了,行为不变。
	if err := applySchema(db, dsn); err != nil {
		_ = db.Close()
		return nil, err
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

// applySchema 把 schema.sql 里的建表/建索引语句执行掉。
//
// ⚠️ **一条一条 Exec** —— 见 Open 里的注释:
// 为了**不依赖 pgx 的执行模式细节**(0 参数时 pgx 走简单协议、一次能跑多条,
// 但那是实现细节),而且拆开后错误能定位到**是哪一条 DDL**。
func applySchema(db *sql.DB, dsn string) error {
	for _, stmt := range schemaStatements() {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("建表/建索引: %w", scrubDSN(dsn, err))
		}
	}
	return nil
}

// schemaStatements 把 schema.sql 拆成一条条单独的语句。
//
// ⚠️ **为什么要拆** —— 不是因为「整段 Exec 会失败」
// (pgx 在**没有参数**时走简单协议,一次能跑多条命令 —— 那是 pgx 的实现细节,
//
//	不该被当成契约),而是为了**不依赖驱动细节**:
//
// 每条 DDL 单独执行 ⇒ 错误能定位到**是哪一条**,且将来执行模式变了也不受影响。
//
// ⚠️ **拆法是「去掉行注释,再按分号拆」** ——
// schema.sql 是本包自己的文件(没有字符串字面量里带分号或 -- 的情况),
// 所以这个拆法是确定性的。
func schemaStatements() []string {
	lines := strings.Split(schemaSQL, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, ln := range lines {
		if i := strings.Index(ln, "--"); i >= 0 {
			ln = ln[:i]
		}
		cleaned = append(cleaned, ln)
	}
	var out []string
	for _, stmt := range strings.Split(strings.Join(cleaned, "\n"), ";") {
		s := strings.TrimSpace(stmt)
		if s == "" {
			continue
		}
		out = append(out, s)
	}
	return out
}

// scrubDSN 把 DSN(以及 DSN 里的口令)从错误文本里抹掉。
//
// ⚠️ **为什么必须有它** —— DSN 里通常带口令 ⇒ 它一旦进了错误文本,
// 就等于进了日志、进了监控、进了工单 ⇒ 凭据泄漏。
// ⚠️ 驱动本身一般不把口令写进错误文本(pgx 的连接错误只报 host/user/database),
// 但**不能靠驱动守规矩** —— 这道防线在**我们自己**这一侧。
func scrubDSN(dsn string, err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	changed := false
	// ⚠️ **DSN 原文的整体替换不受长度门槛限制** ——
	//   它是一整段,不会误伤 ⇒ 短口令的 DSN 也照样不进错误文本。
	if dsn != "" && strings.Contains(msg, dsn) {
		msg = strings.ReplaceAll(msg, dsn, "[DSN 已隐藏]")
		changed = true
	}
	// ⚠️ **口令逐字替换要过长度门槛** —— 见 minScrubPasswordLen。
	for _, secret := range dsnSecrets(dsn) {
		if len(secret) < minScrubPasswordLen {
			continue
		}
		if strings.Contains(msg, secret) {
			msg = strings.ReplaceAll(msg, secret, "[口令已隐藏]")
			changed = true
		}
	}
	if !changed {
		return err
	}
	// ⚠️ 这里**故意不再用 %w 包裹** —— 包裹会把原始文本(可能含 DSN)又拼回去。
	return errors.New(msg)
}

// minScrubPasswordLen 是「口令太短 ⇒ 不做逐字替换」的门槛。
//
// ⚠️ **为什么要有门槛** —— 口令短到一两个字符时,`strings.ReplaceAll` 会把
// 整条消息打成碎片(例如 "syntax error" 里的 "a" 被替换掉 ⇒ 错误信息全毁,
// 没法排查)。⇒ 短口令**不参与逐字替换**;
// ⚠️ 但**DSN 原文的整体替换照旧** ⇒ DSN 仍然一个字都不许进错误文本。
const minScrubPasswordLen = 4

// dsnSecrets 返回**所有**要脱敏的口令形态:DSN 里的原样形态 + percent 解码形态。
//
// ⚠️ **percent 编码的口令两种形态都要脱敏** ——
// 解码形态(`p@ss`)才是真正的口令;编码形态(`p%40ss`)是它在 DSN 里的样子,
// 同样可能出现在错误文本里(驱动回显原始 DSN 时)。
func dsnSecrets(dsn string) []string {
	pw := dsnPassword(dsn)
	if pw == "" {
		return nil
	}
	out := []string{pw}
	if dec, err := url.QueryUnescape(pw); err == nil && dec != pw {
		out = append(out, dec)
	}
	return out
}

// dsnPassword 从 DSN 里抠出口令部分(没有就返回空串)。
//
// ⚠️ **认两种形态** ——
//   - URL 形态:`postgres://user:password@host/db`
//   - keyword/value 形态:`host=h user=u password=xxx dbname=db`
//     (PG 的另一种连接串写法;运维给的 DSN 可能是这种)
//
// ⚠️ 返回的是**原样**的口令(percent 编码的不解码)——
// 解码形态由 dsnSecrets 负责。
func dsnPassword(dsn string) string {
	// 形态一:URL —— postgres://user:password@host/db
	if i := strings.Index(dsn, "://"); i >= 0 {
		rest := dsn[i+3:]
		if at := strings.Index(rest, "@"); at >= 0 {
			userinfo := rest[:at]
			if colon := strings.Index(userinfo, ":"); colon >= 0 {
				return userinfo[colon+1:]
			}
		}
	}
	// 形态二:keyword/value —— host=h user=u password=xxx dbname=db
	return keywordValuePassword(dsn)
}

// keywordValuePassword 从 keyword/value 形态的 DSN 里抠出 `password=` 的值。
//
// ⚠️ **为什么不能只靠 URL 形态** —— keyword/value 是 PG 官方支持的另一种写法
// (`psql "host=... password=..."`),运维给的 DSN 可能是这种
// ⇒ 只认 `://` 就会让口令**原样泄漏**进错误文本。
func keywordValuePassword(dsn string) string {
	for _, field := range splitDSNFields(dsn) {
		v, ok := strings.CutPrefix(field, "password=")
		if !ok {
			continue
		}
		// ⚠️ PG 的 keyword/value 允许单引号包裹的值 ⇒ 去掉外层引号。
		if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
			v = v[1 : len(v)-1]
		}
		return v
	}
	return ""
}

// splitDSNFields 按空格切开 keyword/value 形态的 DSN。
//
// ⚠️ **单引号里的空格不算分隔符** —— PG 允许 `password='a b'`。
func splitDSNFields(dsn string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	for _, r := range dsn {
		switch {
		case r == '\'':
			inQuote = !inQuote
			cur.WriteRune(r)
		case (r == ' ' || r == '\t') && !inQuote:
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// ---- 时间与空值的转换 ----

// toDBTime 把时间转成要存的整数秒;零值时间存成 SQL NULL。
//
// ⚠️ 一定要**截断到秒**:库里存的是整数秒,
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
// ⚠️ inTx 时直接报错而不是 BeginTx —— 契约:withTx 的回调里不许再开外层事务。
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
// ✅ fn 给的那个 Store 是**绑定在事务上的**:它在事务里调
// AcquireLease / RenewLease / ReleaseLease / ClaimForMaintenance / ReleaseMaintenance /
// IncrementForbidden / IncrementUsed /
// SetStatus / SetQuota / UpdateAccount 全部可用 —— 这些方法在事务内会**复用外层事务**。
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
	// ⚠️ **方言差异第 4 条**:Postgres 的 LastInsertId 不支持 ⇒
	//   插入语句自带 `RETURNING id`,再把 id 扫出来。
	var id int64
	err := s.q.QueryRowContext(ctx, `
INSERT INTO accounts (
  email, access_token, refresh_token, status, status_until,
  fingerprint_id, device_id, session_id, image_remaining, image_reset_at, quota_checked_at,
  forbidden_count, used_count, last_error, proxy_url, proxy_identity,
  created_at, updated_at
) VALUES (`+placeholders(18)+`) RETURNING id`,
		email, nullString(a.AccessToken), nullString(a.RefreshToken), string(a.Status), toDBTime(a.StatusUntil),
		a.FingerprintID, a.DeviceID, nullString(a.SessionID), nullInt(a.ImageRemaining), toDBTime(a.ImageResetAt), toDBTime(a.QuotaCheckedAt),
		a.ForbiddenCount, a.UsedCount, nullString(a.LastError), nullString(a.ProxyURL), nullString(a.ProxyIdentity),
		toDBTime(created), toDBTime(now),
	).Scan(&id)
	if err != nil {
		return 0, mapWriteError(err)
	}
	return id, nil
}

// GetAccount 按 id 取账号;不存在返回 pool.ErrNotFound。
func (s *Store) GetAccount(ctx context.Context, id int64) (pool.Account, error) {
	row := s.q.QueryRowContext(ctx, `SELECT `+accountColumns+` FROM accounts WHERE id = $1`, id)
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
	row := s.q.QueryRowContext(ctx, `SELECT `+accountColumns+` FROM accounts WHERE email = $1`, normalizeEmail(email))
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
// 会被守卫挡下,报「设备 id 不能为空」。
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
  access_token = $1, refresh_token = $2,
  fingerprint_id = $3, device_id = $4, session_id = $5,
  last_error = $6, proxy_url = $7, proxy_identity = $8,
  updated_at = $9
WHERE id = $10`,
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
// ⚠️ **DB 侧要靠索引**:schema.sql 里有复合索引 **(status, used_count, id)** ——
// 有了它,ORDER BY 直接走索引,不用额外排序,读取量也只到 limit 行。
//
// ⚠️ 排序与 Scheduler.pickCandidates 的轮换规则一致(被用得最少的先出去),
// 只不过这里把它**下推到 SQL**,不必把整表读进内存再排。
func (s *Store) ListCandidates(ctx context.Context, limit int) ([]pool.Account, error) {
	query := `SELECT ` + accountColumns + ` FROM accounts WHERE status = 'fresh' ORDER BY used_count ASC, id ASC`
	args := make([]any, 0, 1)
	if limit > 0 {
		query += ` LIMIT $1`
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
// ⚠️ **DB 侧要靠索引**:schema.sql 里有复合索引 **(status, status_until)**。
//
// ⚠️ **排序按 (status_until, id)**:先到期的先回池,避免有一批号永远排在后面。
func (s *Store) ListExpired(ctx context.Context, cutoff time.Time, limit int) ([]pool.Account, error) {
	statuses := pool.ExpiringStatuses
	args := make([]any, 0, len(statuses)+2)
	for _, st := range statuses {
		args = append(args, string(st))
	}
	// ⚠️ **IN 列表是查询串里的第一段占位符** ⇒ 它占 $1..$N,
	//   后面的 cutoff 是 $(N+1)、limit 是 $(N+2)。
	query := `SELECT ` + accountColumns + ` FROM accounts WHERE status IN (` +
		placeholders(len(statuses)) + `) AND status_until IS NOT NULL AND status_until <= $` +
		fmt.Sprint(len(statuses)+1)
	args = append(args, cutoff.Unix())
	query += ` ORDER BY status_until ASC, id ASC`
	if limit > 0 {
		query += ` LIMIT $` + fmt.Sprint(len(statuses)+2)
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
// ⚠️ **DB 侧要靠索引**:schema.sql 里有 idx_accounts_status。
func (s *Store) ListByStatus(ctx context.Context, statuses []pool.Status, limit int) ([]pool.Account, error) {
	if len(statuses) == 0 {
		return []pool.Account{}, nil
	}
	args := make([]any, 0, len(statuses)+1)
	for _, st := range statuses {
		args = append(args, string(st))
	}
	// ⚠️ **IN 列表是查询串里的第一段占位符** ⇒ 它占 $1..$N,limit 是 $(N+1)。
	query := `SELECT ` + accountColumns + ` FROM accounts WHERE status IN (` +
		placeholders(len(statuses)) + `) ORDER BY id ASC`
	if limit > 0 {
		query += ` LIMIT $` + fmt.Sprint(len(statuses)+1)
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
func (s *Store) SetTokens(ctx context.Context, id int64, accessToken, refreshToken string) error {
	if accessToken == "" || refreshToken == "" {
		// ⚠️ 错误文本里只有账号 id,**不带任何 token 值**。
		return fmt.Errorf("账号 id=%d: 新 token 不能为空", id)
	}
	now := s.nowSec()
	res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET access_token = $1, refresh_token = $2, updated_at = $3 WHERE id = $4`,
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
// `UPDATE ... WHERE id=$n AND status='fresh'` —— 只有 RowsAffected==1 的那次算领到。
// 并发时两个事务抢同一个号,只有一个能改成功。
// ⚠️ 整个过程必须在一个事务里,否则 SELECT 与 UPDATE 之间有窗口。
//
// ⚠️ **Postgres 的默认隔离级别是 READ COMMITTED** ⇒
// UPDATE 在被别的事务锁住时会**阻塞**,等对方提交后**重新求值 WHERE**
// ⇒ 守卫(status='fresh')在阻塞之后仍然有效 ⇒ 这正是 D3 要的语义。
func (s *Store) AcquireLease(ctx context.Context, req pool.AcquireRequest) (pool.Lease, error) {
	// ⚠️ 已经在事务里 ⇒ 复用外层事务,不要再开一个。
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
  status = 'in_use', status_until = $1, lease_token = $2, lease_expires_at = $3, updated_at = $4
WHERE id = $5 AND status = 'fresh'`,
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
// ⚠️ 候选非空时在 **Go 里**拼 `id IN ($1,$2,…)` —— 不把 id 拼成字面量
//
//	(那是拼 SQL 注入面)。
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
// Postgres 侧支持 `LIMIT $n` ⇒ 两套实现同一个写法。
func maintenanceCandidateIDs(ctx context.Context, q querier, statuses []pool.Status, now time.Time, limit int) ([]int64, error) {
	if len(statuses) == 0 {
		return nil, nil
	}
	query := `SELECT id FROM accounts WHERE status IN (` + placeholders(len(statuses)) +
		`) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= $` +
		fmt.Sprint(len(statuses)+1) + `)`
	args := make([]any, 0, len(statuses)+2)
	for _, st := range statuses {
		args = append(args, string(st))
	}
	args = append(args, toDBTime(now))
	query += ` ORDER BY id`
	if limit > 0 {
		query += ` LIMIT $` + fmt.Sprint(len(statuses)+2)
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

// placeholders 生成从 $1 起编号的 n 个占位串。
//
// ⚠️ **这是方言差异第 2 条的唯一落点** ——
// SQLite 版生成 `?,?,?`,Postgres 版生成 `$1, $2, $3`。
// ⇒ 其余 SQL 语句**只改占位符**、语句本身照抄。
//
// ⚠️ **编号必须从 1 开始、严格递增** —— Postgres 不允许复用同一个编号。
func placeholders(n int) string {
	return placeholdersFrom(1, n)
}

// placeholdersFrom 生成**从 start 起编号**的 n 个占位串($start, $start+1, …)。
//
// ⚠️ **为什么要有「起始编号」** —— Postgres 的占位符编号是**整条语句里连续的**,
// 不是「每个 IN 列表各自从 1 开始」。
// ⇒ 一条语句里若前面已经用掉了 $1..$4(比如 SET/WHERE 的固定参数),
// 后面的 IN 列表**必须从 $5 起编**。
// ⚠️ **写错的后果极其隐蔽** ——
//
//	编号撞车时 Postgres 会把**别的参数**绑上去(比如把租约令牌绑成状态值)
//	⇒ 语句**跑得通但永远匹配不到行** ⇒ 静默返回 0 条
//	⇒ 上层以为「没活干」而报告「成功」。
//
// ⇒ 所以有**离线的编号审计用例**(T53.31)把每一条 SQL 的编号集合钉死。
func placeholdersFrom(start, n int) string {
	if n <= 0 {
		return ""
	}
	parts := make([]string, 0, n)
	for i := 0; i < n; i++ {
		parts = append(parts, "$"+fmt.Sprint(start+i))
	}
	return strings.Join(parts, ", ")
}

// RenewLease 续租:把 lease_expires_at 往后推,并同步 status_until。
// 令牌对不上(已被顶掉/已归还)⇒ pool.ErrLeaseLost。
func (s *Store) RenewLease(ctx context.Context, token string, ttl time.Duration) (pool.Lease, error) {
	// ⚠️ 已经在事务里 ⇒ 复用外层事务,不要再开一个。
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
UPDATE accounts SET lease_expires_at = $1, status_until = $2, updated_at = $3
WHERE lease_token = $4 AND lease_expires_at IS NOT NULL AND lease_expires_at > $5`,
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
  status = $1, status_until = $2, lease_token = NULL, lease_expires_at = NULL, updated_at = $3
WHERE lease_token = $4 AND status = 'in_use'`,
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
  lease_token = NULL, lease_expires_at = NULL, updated_at = $1
WHERE status = 'in_use' AND lease_expires_at IS NOT NULL AND lease_expires_at <= $2`,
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
// inTx 时**复用外层事务**,不去开新事务。
func (s *Store) ClaimForMaintenance(ctx context.Context, statuses []pool.Status, limit int, ttl time.Duration) ([]pool.Lease, error) {
	// ⚠️ 已经在事务里 ⇒ 复用外层事务,不要再开一个。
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
// ⚠️ **事务里也要能用** —— inTx 时复用外层事务,不去开新事务。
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
	query := `UPDATE accounts SET lease_token = $1, lease_expires_at = $2, updated_at = $3
WHERE id = $4 AND status NOT IN ($5, $6) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= $7)`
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
//
// ⚠️⚠️ **IN 列表的编号从 $5 起** —— 这条语句前面已经用掉了
// $1(lease_token)、$2(lease_expires_at)、$3(updated_at)、$4(id),
// 状态值在参数表里的位置是 **$5 … $(4+N)** ⇒ IN 列表必须用
// `placeholdersFrom(5, N)`。
// ⚠️ **写成 `placeholders(N)`(从 $1 起编)的后果是静默的** ——
// $1 会被重复引用(状态值那一处绑的是**租约令牌**)
// ⇒ 语句跑得通但**永远匹配不到行** ⇒ 静默认领 0 条
// ⇒ 续期 worker 每轮「Candidates=0 且 err==nil」而报告说「成功」。
// ⇒ 离线的编号审计用例(T53.31)把这条钉死。
func claimMaintenance(ctx context.Context, q querier, id int64, statuses []pool.Status, token string, expires, now time.Time) (bool, error) {
	if len(statuses) == 0 {
		return false, nil
	}
	query := `UPDATE accounts SET lease_token = $1, lease_expires_at = $2, updated_at = $3 WHERE id = $4 AND status IN (` +
		placeholdersFrom(5, len(statuses)) + `) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= $` +
		fmt.Sprint(len(statuses)+5) + `)`
	args := make([]any, 0, len(statuses)+5)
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
UPDATE accounts SET lease_token = NULL, lease_expires_at = NULL, updated_at = $1
WHERE lease_token = $2`, toDBTime(now), token)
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
// ⚠️ **守卫是 `lease_token = $n`** —— 令牌对不上 ⇒ 影响 0 行 ⇒ pool.ErrLeaseLost ⇒ 一个字都不写。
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
  status = $1, status_until = $2, last_error = $3, updated_at = $4,
  lease_token = NULL, lease_expires_at = NULL
WHERE id = $5 AND lease_token = $6`,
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
  status = $1, status_until = $2, last_error = $3, updated_at = $4,
  lease_token      = CASE WHEN $5 <> 'in_use' THEN NULL ELSE lease_token      END,
  lease_expires_at = CASE WHEN $6 <> 'in_use' THEN NULL ELSE lease_expires_at END
WHERE id = $7`,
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
	// ⚠️ 已经在事务里 ⇒ 复用外层事务,不要再开一个。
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
UPDATE accounts SET forbidden_count = forbidden_count + 1, updated_at = $1 WHERE id = $2`,
		toDBTime(now), id,
	)
	if err != nil {
		return 0, fmt.Errorf("累加 403 计数 id=%d: %w", id, err)
	}
	if err := checkAffected(res, id); err != nil {
		return 0, err
	}
	var count int
	row := q.QueryRowContext(ctx, `SELECT forbidden_count FROM accounts WHERE id = $1`, id)
	if err := row.Scan(&count); err != nil {
		return 0, fmt.Errorf("读 403 计数 id=%d: %w", id, err)
	}
	return count, nil
}

// IncrementUsed 把使用次数 +1。
func (s *Store) IncrementUsed(ctx context.Context, id int64) error {
	now := s.nowSec()
	res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET used_count = used_count + 1, updated_at = $1 WHERE id = $2`,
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
UPDATE accounts SET image_remaining = $1, image_reset_at = $2, quota_checked_at = $3, updated_at = $4
WHERE id = $5`,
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
	row := q.QueryRowContext(ctx, `SELECT `+accountColumns+` FROM accounts WHERE id = $1`, id)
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
	row := q.QueryRowContext(ctx, `SELECT `+accountColumns+` FROM accounts WHERE lease_token = $1`, token)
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

// mapWriteError 把 Postgres 的唯一性冲突翻译成领域错误。
//
// ⚠️ **方言差异第 5 条** —— SQLite 侧比 `msqlite.Error.Code()&0xff == 19`,
// 这里比 SQLSTATE `23505`(unique_violation)。
//
// ⚠️ 邮箱重复 ⇒ pool.ErrEmailExists;
//
//	设备 id 重复 ⇒ 另一个错误(设备 id 不是凭据,但也别说它是邮箱)。
//
// ⚠️ 会话 id 重复也要**专属文案**(M99):批量导入最容易撞它,
// 通用兜底只说「违反唯一性约束」,看不出是哪一列撞的。
//
// ⚠️ **判列有两道判据**(见 uniqueViolationColumn)——
// ① 约束名(全等/前缀匹配);② `pe.Detail` 里的 `Key (列名)=`(兜底)。
func mapWriteError(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == pgUniqueViolation {
		switch uniqueViolationColumn(pe) {
		case "email":
			return pool.ErrEmailExists
		case "device_id":
			return errors.New("设备 id 已被占用")
		case "session_id":
			return errors.New("会话 id 已被占用")
		}
		return fmt.Errorf("写入账号违反唯一性约束: %w", err)
	}
	return err
}

// uniqueViolationColumn 判断一个 unique_violation 撞的是**哪一列**。
//
// ⚠️ **判据一:约束名** —— 内联 UNIQUE 在 PG 里的默认命名是
// `accounts_email_key` / `accounts_device_id_key` / `accounts_session_id_key`。
// ⚠️ **判据一是「全等 / 带 schema 前缀的后缀匹配」,不是子串匹配** ——
//
//	子串匹配会让将来出现的 `accounts_email_norm_key` **误判**成邮箱冲突
//	⇒ 邮箱冲突被报成「设备 id 已被占用」,调用方拿不到 `pool.ErrEmailExists`。
//
// ⚠️ **判据二(兜底):`pe.Detail`** —— PG 对 unique_violation 会填
// `Key (email)=(…) already exists.`;⚠️ **`ColumnName` 是不填的** ⇒ 别指望它。
//
//	⇒ 判据一失效时(改了约束名 / 加了 schema 前缀 / 换了驱动),
//	这一半仍能认出撞的是哪一列 ⇒ **不会静默降级**成通用文案。
func uniqueViolationColumn(pe *pgconn.PgError) string {
	for _, cand := range []struct{ constraint, column string }{
		{"accounts_email_key", "email"},
		{"accounts_device_id_key", "device_id"},
		{"accounts_session_id_key", "session_id"},
	} {
		if constraintMatches(pe.ConstraintName, cand.constraint) {
			return cand.column
		}
	}
	if col, ok := columnFromDetail(pe.Detail); ok {
		return col
	}
	return ""
}

// constraintMatches 判断约束名**是不是**某个约定的名字。
//
// ⚠️ **只认全等与「带 schema 前缀」的后缀匹配** ——
// `myschema.accounts_email_key` 算命中;`accounts_email_norm_key` **不算**。
func constraintMatches(name, want string) bool {
	if name == "" {
		return false
	}
	return name == want || strings.HasSuffix(name, "."+want)
}

// columnFromDetail 从 PG 的 Detail 文本里认出撞的列。
//
// ⚠️ Detail 的形状是 `Key (email)=(a@b.c) already exists.` ⇒ 取括号里的列名。
func columnFromDetail(detail string) (string, bool) {
	const marker = "Key ("
	i := strings.Index(detail, marker)
	if i < 0 {
		return "", false
	}
	rest := detail[i+len(marker):]
	j := strings.Index(rest, ")")
	if j < 0 {
		return "", false
	}
	return rest[:j], true
}
