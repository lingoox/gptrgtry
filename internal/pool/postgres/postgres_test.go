package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/pooltest"

	"github.com/jackc/pgx/v5/pgconn"
)

// TestStoreSuite —— pool.Store 的契约套件跑在 Postgres 实现上。
//
// ⚠️ **没有 DSN 就跳过** —— 本机(以及大多数开发机)没有 Postgres ⇒
// 套件在 Postgres 上一次都没跑过 ⇒ 这是**本轮最重要的已知缺口**,
// 详见 reports/P5-3-task3-report.md 的「哪些代码行在真实 Postgres 上从未运行过」一节。
//
// ⚠️ **DSN 只走环境变量** —— 绝不写进代码或提交。
func TestStoreSuite(t *testing.T) {
	dsn := os.Getenv("GOPTRGTRY_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("GOPTRGTRY_TEST_PG_DSN 没设 ⇒ 跳过 Postgres 契约套件")
	}
	pooltest.RunStoreSuite(t, func(t *testing.T) (pool.Store, pooltest.Clock) {
		now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		st, err := Open(dsn, WithClock(func() time.Time { return now }))
		if err != nil {
			t.Fatalf("开库: %v", err)
		}
		t.Cleanup(func() { _ = st.Close() })
		// ⚠️ **每个用例必须看到干净的表** —— 套件会反复插入/认领/归还,
		//   残留的行会让后面的用例撞 email/device_id 的唯一约束(假红),
		//   或者让「只该回收一条」这类断言变成假绿。
		//   ⇒ 用 **TRUNCATE**(而不是 DELETE):TRUNCATE 不逐行写日志、更快,
		//   `RESTART IDENTITY` 还把 id 序列复位 ⇒ 每个用例的 id 从 1 开始,
		//   与 SQLite 侧「每个用例一个全新库」的行为一致。
		if _, err := st.db.Exec(`TRUNCATE TABLE accounts RESTART IDENTITY`); err != nil {
			t.Fatalf("清空 accounts 表: %v", err)
		}
		return st, pooltest.Clock{
			Now:     func() time.Time { return now },
			Advance: func(d time.Duration) { now = now.Add(d) },
		}
	})
}

// TestPlaceholders 占位符生成 —— **本轮唯一不需要 Postgres 就能跑**的用例。
//
// ⚠️ **为什么这条必须有牙** —— 占位符是「SQLite 侧 `?`」与「Postgres 侧 `$n`」
//
//	之间**唯一的方言翻译点**(见 placeholders 的注释)。
//	写错的后果不是「编译不过」,而是**每一条带参数的 SQL 都在运行时炸**
//	⇒ 而本机没有 Postgres ⇒ 那些 SQL 一条都没跑过 ⇒
//	**离线能验的只有这一个函数** ⇒ 它必须被钉死。
//
// ⚠️ **编号必须从 1 开始、严格递增** —— Postgres 不允许复用同一个编号。
func TestPlaceholders(t *testing.T) {
	cases := []struct {
		n    int
		want string
	}{
		{1, "$1"},
		{2, "$1, $2"},
		{3, "$1, $2, $3"},
		{18, "$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18"},
		{0, ""},
		{-1, ""},
	}
	for _, c := range cases {
		got := placeholders(c.n)
		if got != c.want {
			t.Errorf("placeholders(%d) = %q,想要 %q", c.n, got, c.want)
		}
	}
}

// TestPlaceholders_AreDollarNumbered 占位符**不许**出现 SQLite 风格的 `?`。
//
// ⚠️ 这条是 TestPlaceholders 的「反向牙」—— 只断言「$1, $2, $3」的话,
// 一个把 `?` 混在中间的输出也能过。
func TestPlaceholders_AreDollarNumbered(t *testing.T) {
	got := placeholders(5)
	if strings.Contains(got, "?") {
		t.Errorf("占位符里出现了 SQLite 风格的 `?`:%q", got)
	}
	if !strings.HasPrefix(got, "$1") {
		t.Errorf("占位符没有从 $1 开始:%q", got)
	}
}

// TestSchemaStatements schema.sql 必须能被拆成**一条条单命令**。
//
// ⚠️ **为什么这条重要** —— 拆开是为了**不依赖 pgx 的执行模式细节**
// (0 参数时 pgx 走简单协议、一次能跑多条命令 —— 那是实现细节,不是契约),
// 而拆开之后:每条 DDL 单独执行 ⇒ 错误能定位到**是哪一条**。
// 而本机没有 Postgres ⇒ 这条**离线**用例是它唯一的护栏。
func TestSchemaStatements(t *testing.T) {
	stmts := schemaStatements()
	// 1 条建表 + 4 条建索引。
	if len(stmts) != 5 {
		t.Fatalf("拆出的语句数 = %d,想要 5(1 建表 + 4 建索引)", len(stmts))
	}
	for i, s := range stmts {
		if strings.Contains(s, ";") {
			t.Errorf("第 %d 条语句里还有分号(会变成多命令):%q", i, s)
		}
	}
	if !strings.Contains(stmts[0], "CREATE TABLE IF NOT EXISTS accounts") {
		t.Errorf("第一条不是建表语句:%q", stmts[0])
	}
	for _, want := range []string{
		"idx_accounts_status",
		"idx_accounts_status_used",
		"idx_accounts_status_until",
		"idx_accounts_lease",
	} {
		found := false
		for _, s := range stmts {
			if strings.Contains(s, want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("没有建索引 %s", want)
		}
	}
}

// TestSchema_NoExitIPColumn accounts 表**不许**有 exit_ip 列(与 SQLite 侧同口径)。
//
// ⚠️ 出口 IP 是代理层按 proxy_identity 解析出来的**结果**,不是账号的属性;
// 存一份会过期的值只会漂。
func TestSchema_NoExitIPColumn(t *testing.T) {
	for _, s := range schemaStatements() {
		if strings.Contains(s, "exit_ip") {
			t.Errorf("schema 里出现了 exit_ip 列:%q", s)
		}
	}
}

// TestScrubDSN DSN(尤其是口令)不许出现在错误文本里。
//
// ⚠️ **方言差异第 10 条** —— DSN 里有口令 ⇒ 它进了错误文本就等于进了日志/工单。
func TestScrubDSN(t *testing.T) {
	const dsn = "postgres://gptrgtry:s3cr3t-pass@db.internal:5432/gptrgtry?sslmode=disable"
	err := scrubDSN(dsn, errorText("连接失败: "+dsn))
	got := err.Error()
	if strings.Contains(got, "s3cr3t-pass") {
		t.Errorf("错误文本里出现了口令:%q", got)
	}
	if strings.Contains(got, dsn) {
		t.Errorf("错误文本里出现了 DSN:%q", got)
	}
	if !strings.Contains(got, "连接失败") {
		t.Errorf("错误文本把原始信息也抹掉了:%q", got)
	}
}

// TestScrubDSN_LeavesUnrelatedError 不含 DSN 的错误**原样返回**(别误伤)。
func TestScrubDSN_LeavesUnrelatedError(t *testing.T) {
	err := scrubDSN("postgres://u:p@h/db", errorText("语法错误"))
	if err.Error() != "语法错误" {
		t.Errorf("错误文本 = %q,想要原样返回", err.Error())
	}
}

// errorText 造一个普通错误(避免为了测试引入 errors.New 的噪音)。
func errorText(s string) error { return &textError{s} }

// textError 是一个只带文本的错误。
type textError struct{ s string }

// Error 返回文本。
func (e *textError) Error() string { return e.s }

// ---- T53.31:占位符编号审计(离线) ----

// recordedSQL 是一条被抓到的 SQL 与它的参数。
type recordedSQL struct {
	query string
	args  []any
}

// fakeQuerier 是审计用的**假 querier**:把发出去的 SQL 与参数**原样**记下来。
//
// ⚠️ **为什么必须有它** —— 占位符编号错位(F-1 那类 bug)是**静默**的:
// SQL 跑得通、参数也传了,只是**绑错了列** ⇒ 结果恒为空
// ⇒ 「不报错」「返回 0 条」这种断言永远抓不住它。
// ⇒ 必须把**真实的 SQL 文本与参数**抓出来,核对编号。
//
// ⚠️ **为什么还要一个假驱动** —— `*sql.Rows` 与 `*sql.Row` 的内部字段都导不出来:
//   - `&sql.Rows{}` 用不了(它的方法会解引用 nil 的内部指针);
//   - `&sql.Row{}` 更糟:Scan 会对 nil 的 rows 调 Close ⇒ **panic**。
//
// ⇒ 用一个「只会回空结果集」的假驱动(database/sql/driver,标准库)造出**合法**的对象。
type fakeQuerier struct {
	sent []recordedSQL
	// rowsAffected 是 ExecContext 返回的影响行数(默认 1 ⇒ 流程能继续往下走)。
	rowsAffected int64
}

// ExecContext 记下这条 SQL,并返回一个假的 sql.Result。
func (f *fakeQuerier) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	f.sent = append(f.sent, recordedSQL{query: query, args: args})
	return fakeResult{n: f.rowsAffected}, nil
}

// QueryContext 记下这条 SQL,并返回一个**空**结果集。
func (f *fakeQuerier) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	f.sent = append(f.sent, recordedSQL{query: query, args: args})
	return auditDB.QueryContext(ctx, "SELECT 1")
}

// QueryRowContext 记下这条 SQL,并返回一个**合法的** Row(空结果集 ⇒ Scan 返回 ErrNoRows)。
func (f *fakeQuerier) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	f.sent = append(f.sent, recordedSQL{query: query, args: args})
	return auditDB.QueryRowContext(ctx, "SELECT 1")
}

// fakeResult 是假 querier 返回的 sql.Result。
type fakeResult struct{ n int64 }

// LastInsertId 返回假的主键。
func (r fakeResult) LastInsertId() (int64, error) { return 0, nil }

// RowsAffected 返回假的影响行数。
func (r fakeResult) RowsAffected() (int64, error) { return r.n, nil }

// auditDriver 是一个「只会回空结果集」的假驱动。
type auditDriver struct{}

// Open 造一条假连接。
func (auditDriver) Open(string) (driver.Conn, error) { return auditConn{}, nil }

// auditConn 是假驱动的一条连接。
type auditConn struct{}

// Prepare 不支持预编译(审计走 QueryContext/ExecContext)。
func (auditConn) Prepare(string) (driver.Stmt, error) { return nil, errAuditNoRows }

// Close 关闭连接。
func (auditConn) Close() error { return nil }

// Begin 不支持事务(审计用不着)。
func (auditConn) Begin() (driver.Tx, error) { return nil, errAuditNoRows }

// QueryContext 回一个**空**结果集。
func (auditConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return auditRows{}, nil
}

// ExecContext 回一个假的执行结果。
func (auditConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	return auditDriverResult{}, nil
}

// auditRows 是一个**空**的结果集(0 行、1 列)。
type auditRows struct{}

// Columns 回列名。
func (auditRows) Columns() []string { return []string{"c"} }

// Close 关掉结果集。
func (auditRows) Close() error { return nil }

// Next 没有下一行。
func (auditRows) Next([]driver.Value) error { return io.EOF }

// auditDriverResult 是假驱动的执行结果(恒 1 行)。
type auditDriverResult struct{}

// LastInsertId 返回假的主键。
func (auditDriverResult) LastInsertId() (int64, error) { return 0, nil }

// RowsAffected 返回假的影响行数。
func (auditDriverResult) RowsAffected() (int64, error) { return 1, nil }

// errAuditNoRows 是假驱动的通用错误。
var errAuditNoRows = errors.New("假驱动:不支持该操作")

// auditDB 是那个「只会回空结果集」的假库。
//
// ⚠️ 只用来**造合法的 *sql.Rows / *sql.Row** —— 它不记录任何东西
// (记录由 fakeQuerier 做,因为那里拿到的是实现**原样**传出来的参数)。
var auditDB = func() *sql.DB {
	const name = "gptrgtry_postgres_audit"
	sql.Register(name, auditDriver{})
	db, err := sql.Open(name, "")
	if err != nil {
		panic("开假库失败: " + err.Error())
	}
	return db
}()

// placeholderPattern 匹配 SQL 里的 `$n`。
var placeholderPattern = regexp.MustCompile(`\$(\d+)`)

// placeholderRefs 抽出 SQL 里被引用的全部 `$n` 编号(按出现顺序)。
func placeholderRefs(query string) []int {
	var out []int
	for _, m := range placeholderPattern.FindAllStringSubmatch(query, -1) {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		out = append(out, n)
	}
	return out
}

// sortedKeys 把编号集合排好序,便于报错时阅读。
func sortedKeys(m map[int]bool) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// sortedCounts 把「编号 → 引用次数」按编号排好序。
func sortedCounts(m map[int]int) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// auditSQL 断言一条 SQL 的占位符编号是**连续的、没有复用**的。
//
// ⚠️ **两条断言**(都写死,不许只断言「没报错」):
//  1. 被引用的编号集合 == {1, 2, …, len(args)}(**不多、不少、不缺**);
//  2. **没有同一个编号被引用两次**(参数复用)。
//
// ⚠️ **第 1 条能抓住 F-1** —— 编号撞车时(如 `status IN ($1)` 与 SET 里的 `$1`)
// 参数表里就**多了一个没被引用的值、少了一个被引用的值** ⇒ 集合对不上。
// ⚠️ **第 2 条是同一件事的另一面** —— 同一个编号被引用两次 ⇒ Postgres 会拒绝
// 或者把同一个参数绑到两处。
func auditSQL(t *testing.T, label string, r recordedSQL) {
	t.Helper()
	refs := placeholderRefs(r.query)
	counts := map[int]int{}
	for _, n := range refs {
		counts[n]++
	}
	// ① 编号集合 == {1..len(args)}
	want := map[int]bool{}
	for i := 1; i <= len(r.args); i++ {
		want[i] = true
	}
	got := map[int]bool{}
	for n := range counts {
		got[n] = true
	}
	if !maps.Equal(want, got) {
		t.Errorf("%s: 占位符编号集合 = %v,想要 %v(参数个数 = %d)\nSQL: %s",
			label, sortedKeys(got), sortedKeys(want), len(r.args), r.query)
	}
	// ② 没有编号被引用两次
	for _, n := range sortedCounts(counts) {
		if counts[n] > 1 {
			t.Errorf("%s: 占位符 $%d 被引用了 %d 次(参数复用)\nSQL: %s",
				label, n, counts[n], r.query)
		}
	}
}

// auditStore 造一个**审计用**的 Store:它的 querier 是假 querier,
// 并且**绑定在事务上**(inTx = true)⇒ 各个原语走「复用外层事务」那条路径,
// 直接打到假 querier 上(不开真事务)。
func auditStore(q querier, now time.Time) *Store {
	return &Store{q: q, now: func() time.Time { return now }, inTx: true}
}

// TestPlaceholderNumberingIsContiguousAndUnique 每一条 SQL 的占位符编号审计。
//
// ⚠️ **这是 F-1(C-1)的牙** —— 上一轮的离线用例只钉住了 `placeholders` 这个**纯函数**,
// **看不见调用点的编号** ⇒ 编号撞车(状态值被绑成租约令牌)一个都抓不住。
// ⇒ 本用例用**假 querier**把**每一条** SQL 构造点的真实 SQL + 参数抓出来,
// 断言「编号集合 == {1..len(args)}」且「没有编号被引用两次」。
//
// ⚠️ **必须覆盖 N=1 与 N=3 两种状态个数** ——
//
//	N=1 是生产与契约套件的常态(单状态维护认领);
//	N≥2 会让 pgx 直接报「无编码计划」⇒ 两种坏法不一样,都要钉。
func TestPlaceholderNumberingIsContiguousAndUnique(t *testing.T) {
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	exp := base.Add(time.Minute)
	ctx := context.Background()
	acct := pool.Account{
		Email:         "audit@example.invalid",
		AccessToken:   "test-access-token",
		RefreshToken:  "test-refresh-token",
		Status:        pool.StatusFresh,
		FingerprintID: 1,
		DeviceID:      "audit-device",
	}
	acctFull := acct
	acctFull.ImageRemaining = new(int)
	*acctFull.ImageRemaining = 7
	acctFull.ProxyURL = "http://127.0.0.1:1080"
	one := []pool.Status{pool.StatusNeedRefresh}
	three := []pool.Status{pool.StatusCooldown, pool.StatusQuotaExhausted, pool.StatusSuspect}
	remaining := 7

	cases := []struct {
		name string
		run  func(t *testing.T, q *fakeQuerier)
	}{
		{"InsertAccount", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_, _ = s.InsertAccount(ctx, acct)
		}},
		{"InsertAccount 带额度与代理", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_, _ = s.InsertAccount(ctx, acctFull)
		}},
		{"GetAccount", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_, _ = s.GetAccount(ctx, 42)
		}},
		{"GetAccountByEmail", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_, _ = s.GetAccountByEmail(ctx, "audit@example.invalid")
		}},
		{"UpdateAccount", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_ = s.UpdateAccount(ctx, acct)
		}},
		{"ListAccounts", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_, _ = s.ListAccounts(ctx)
		}},
		{"ListCandidates 不限", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_, _ = s.ListCandidates(ctx, 0)
		}},
		{"ListCandidates 有界", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_, _ = s.ListCandidates(ctx, 5)
		}},
		{"ListExpired 不限", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_, _ = s.ListExpired(ctx, base, 0)
		}},
		{"ListExpired 有界", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_, _ = s.ListExpired(ctx, base, 5)
		}},
		{"ListByStatus 单状态", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_, _ = s.ListByStatus(ctx, one, 5)
		}},
		{"ListByStatus 三状态", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_, _ = s.ListByStatus(ctx, three, 5)
		}},
		{"SetTokens", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_ = s.SetTokens(ctx, 42, "test-access-token", "test-refresh-token")
		}},
		{"AcquireLease", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_, _ = s.AcquireLease(ctx, pool.AcquireRequest{Candidates: []int64{42}, TTL: time.Minute})
		}},
		{"RenewLease", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_, _ = s.RenewLease(ctx, "test-lease-token", time.Minute)
		}},
		{"ReleaseLease", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_ = s.ReleaseLease(ctx, "test-lease-token", pool.StatusFresh, time.Time{})
		}},
		{"ReclaimExpiredLeases", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_, _ = s.ReclaimExpiredLeases(ctx, base)
		}},
		{"ClaimForMaintenance 单状态", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_, _ = s.ClaimForMaintenance(ctx, one, 10, time.Minute)
		}},
		{"ClaimForMaintenance 三状态", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_, _ = s.ClaimForMaintenance(ctx, three, 10, time.Minute)
		}},
		{"ClaimForMaintenanceIDs", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_, _ = s.ClaimForMaintenanceIDs(ctx, []int64{42, 43}, time.Minute)
		}},
		{"ReleaseMaintenance", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_ = s.ReleaseMaintenance(ctx, "test-lease-token")
		}},
		{"SetStatusGuarded", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_ = s.SetStatusGuarded(ctx, 42, pool.StatusFresh, time.Time{}, "续期完成", "test-lease-token")
		}},
		{"SetStatus", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_ = s.SetStatus(ctx, 42, pool.StatusCooldown, base, "冷却")
		}},
		{"IncrementForbidden", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_, _ = s.IncrementForbidden(ctx, 42)
		}},
		{"IncrementUsed", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_ = s.IncrementUsed(ctx, 42)
		}},
		{"SetQuota", func(t *testing.T, q *fakeQuerier) {
			s := auditStore(q, base)
			_ = s.SetQuota(ctx, 42, &remaining, base)
		}},
		{"claimAccount", func(t *testing.T, q *fakeQuerier) {
			_, _ = claimAccount(ctx, q, 42, "test-lease-token", exp, base)
		}},
		{"candidateIDs 不限", func(t *testing.T, q *fakeQuerier) {
			_, _ = candidateIDs(ctx, q, nil)
		}},
		{"candidateIDs 三个", func(t *testing.T, q *fakeQuerier) {
			_, _ = candidateIDs(ctx, q, []int64{42, 43, 44})
		}},
		{"maintenanceCandidateIDs 单状态不限", func(t *testing.T, q *fakeQuerier) {
			_, _ = maintenanceCandidateIDs(ctx, q, one, base, 0)
		}},
		{"maintenanceCandidateIDs 三状态有界", func(t *testing.T, q *fakeQuerier) {
			_, _ = maintenanceCandidateIDs(ctx, q, three, base, 5)
		}},
		{"claimMaintenance 单状态", func(t *testing.T, q *fakeQuerier) {
			_, _ = claimMaintenance(ctx, q, 42, one, "test-lease-token", exp, base)
		}},
		{"claimMaintenance 三状态", func(t *testing.T, q *fakeQuerier) {
			_, _ = claimMaintenance(ctx, q, 42, three, "test-lease-token", exp, base)
		}},
		{"claimMaintenanceByID", func(t *testing.T, q *fakeQuerier) {
			_, _ = claimMaintenanceByID(ctx, q, 42, "test-lease-token", exp, base)
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q := &fakeQuerier{rowsAffected: 1}
			c.run(t, q)
			if len(q.sent) == 0 {
				t.Fatalf("没有抓到任何 SQL(用例本身没跑到 SQL 构造点)")
			}
			for i, r := range q.sent {
				auditSQL(t, c.name+"#"+strconv.Itoa(i), r)
			}
		})
	}
}

// TestClaimMaintenance_PlaceholderNumberingIsFiveBased `claimMaintenance` 的
// IN 列表**必须从 $5 起编** —— 这是 F-1(C-1)的**定点**用例。
//
// ⚠️ **为什么要单独一条** —— 上面那条审计是「集合对不上就红」;
// 这条把「$5」**写死**:语句里必须出现 `status IN ($5)`
// (N=1)与 `status IN ($5, $6, $7)`(N=3)⇒ 编号起点错了立刻红。
func TestClaimMaintenance_PlaceholderNumberingIsFiveBased(t *testing.T) {
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	exp := base.Add(time.Minute)
	ctx := context.Background()

	cases := []struct {
		name     string
		statuses []pool.Status
		wantIN   string
	}{
		{"单状态", []pool.Status{pool.StatusNeedRefresh}, "status IN ($5)"},
		{"三状态", []pool.Status{pool.StatusCooldown, pool.StatusQuotaExhausted, pool.StatusSuspect},
			"status IN ($5, $6, $7)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q := &fakeQuerier{rowsAffected: 1}
			_, _ = claimMaintenance(ctx, q, 42, c.statuses, "test-lease-token", exp, base)
			if len(q.sent) != 1 {
				t.Fatalf("抓到的 SQL 条数 = %d,想要 1", len(q.sent))
			}
			got := q.sent[0].query
			if !strings.Contains(got, c.wantIN) {
				t.Errorf("SQL 里没有 %q:\n%s", c.wantIN, got)
			}
			// ⚠️ 参数表里第 5 个及以后的**必须是状态值**。
			want := []any{"test-lease-token", exp.Unix(), base.Unix(), int64(42)}
			for _, st := range c.statuses {
				want = append(want, string(st))
			}
			want = append(want, base.Unix())
			if len(q.sent[0].args) != len(want) {
				t.Fatalf("参数个数 = %d,想要 %d", len(q.sent[0].args), len(want))
			}
			for i := range want {
				if q.sent[0].args[i] != want[i] {
					t.Errorf("第 %d 个参数 = %v,想要 %v", i+1, q.sent[0].args[i], want[i])
				}
			}
		})
	}
}

// TestScrubDSN_HidesPasswordInAllDSNShapes DSN 的口令在**三种形态**下都不许进错误文本。
//
// ⚠️ **三种形态** ——
//  1. URL 形态:`postgres://u:pw@h/db`
//  2. keyword/value 形态:`host=h user=u password=pw dbname=db`(PG 官方支持的另一种写法)
//  3. percent 编码形态:`postgres://u:p%40ss@h/db`(解码后的 `p@ss` 才是真身)
//
// ⚠️ **断言要写死** —— 不许断言「包含 [口令已隐藏]」这种依赖具体措辞的话;
// 只断言「口令**一个字都不许出现**」与「DSN 原文一个字都不许出现」。
func TestScrubDSN_HidesPasswordInAllDSNShapes(t *testing.T) {
	const (
		longPW = "s3cr3t-pass"
		encPW  = "p%40ssw0rd" // DSN 里的形态
		decPW  = "p@ssw0rd"   // 解码后的真身
	)
	cases := []struct {
		name     string
		dsn      string
		password string // 真身(解码后)
		encoded  string // DSN 里出现的形态
	}{
		{"URL 形态", "postgres://u:" + longPW + "@h/db", longPW, longPW},
		{"keyword/value 形态", "host=h user=u password=" + longPW + " dbname=db", longPW, longPW},
		{"percent 编码形态", "postgres://u:" + encPW + "@h/db", decPW, encPW},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// ① 错误文本里带**整个 DSN**。
			msg := scrubDSN(c.dsn, errorText("连接失败: "+c.dsn)).Error()
			if strings.Contains(msg, c.dsn) {
				t.Errorf("错误文本里出现了 DSN 原文:%q", msg)
			}
			if strings.Contains(msg, c.password) {
				t.Errorf("错误文本里出现了口令:%q", msg)
			}
			if strings.Contains(msg, c.encoded) {
				t.Errorf("错误文本里出现了 DSN 里的口令形态:%q", msg)
			}
			// ② 错误文本里**只有口令**(没有整个 DSN)——
			//    ⚠️ 这一条才是 keyword/value 形态与 percent 解码形态的**判别力**所在:
			//    DSN 原文的整体替换在这里帮不上忙,只能靠口令本身被脱敏。
			msg2 := scrubDSN(c.dsn, errorText("认证失败: "+c.password)).Error()
			if strings.Contains(msg2, c.password) {
				t.Errorf("错误文本里出现了口令(只带口令的错误):%q", msg2)
			}
			// ③ 别的内容不许被误伤。
			if !strings.Contains(msg2, "认证失败") {
				t.Errorf("错误文本把原始信息也抹掉了:%q", msg2)
			}
		})
	}

	// ⚠️ **短口令**:不参与逐字替换(否则整条消息会被打成碎片),
	// 但 **DSN 原文仍然一个字都不许进错误文本**。
	t.Run("短口令形态", func(t *testing.T) {
		const dsn = "postgres://u:a@h/db"
		msg := scrubDSN(dsn, errorText("连接失败: "+dsn+" (syntax error)")).Error()
		if strings.Contains(msg, dsn) {
			t.Errorf("错误文本里出现了 DSN 原文:%q", msg)
		}
		if !strings.Contains(msg, "syntax error") {
			t.Errorf("短口令把错误消息打成碎片了:%q", msg)
		}
	})
}

// TestMapWriteError_UniqueViolationColumnDetection 唯一性冲突要能认出撞的是**哪一列**。
//
// ⚠️ **两道判据** ——
//  1. **约束名**:PG 对内联 UNIQUE 的默认命名是 `accounts_email_key` 等;
//  2. **Detail 兜底**:PG 对 unique_violation 会填 `Key (email)=…`,
//     ⚠️ **`ColumnName` 是不填的** ⇒ 别指望它。
//
// ⇒ 判据一失效时(改了约束名 / 加了 schema 前缀 / 换了驱动),判据二仍能认出列
// ⇒ **不会静默降级**成通用文案。
func TestMapWriteError_UniqueViolationColumnDetection(t *testing.T) {
	// ① 约束名判据。
	err := mapWriteError(&pgconn.PgError{Code: "23505", ConstraintName: "accounts_email_key"})
	if !errors.Is(err, pool.ErrEmailExists) {
		t.Errorf("邮箱冲突的错误 = %v,想要 ErrEmailExists", err)
	}
	// ② Detail 兜底(**没有** ConstraintName)。
	err2 := mapWriteError(&pgconn.PgError{
		Code:   "23505",
		Detail: "Key (email)=(audit@example.invalid) already exists.",
	})
	if !errors.Is(err2, pool.ErrEmailExists) {
		t.Errorf("Detail 兜底没认出邮箱列:错误 = %v,想要 ErrEmailExists", err2)
	}
	// ③ 设备 id 的冲突**不许**被报成邮箱冲突。
	err3 := mapWriteError(&pgconn.PgError{Code: "23505", ConstraintName: "accounts_device_id_key"})
	if errors.Is(err3, pool.ErrEmailExists) {
		t.Errorf("设备 id 冲突被误报成 ErrEmailExists:%v", err3)
	}
	if !strings.Contains(err3.Error(), "设备 id 已被占用") {
		t.Errorf("设备 id 冲突的文案 = %q,想要含 %q", err3.Error(), "设备 id 已被占用")
	}
	// ④ Detail 里的设备 id 也不许被误报成邮箱冲突。
	err4 := mapWriteError(&pgconn.PgError{
		Code:   "23505",
		Detail: "Key (device_id)=(audit-device) already exists.",
	})
	if errors.Is(err4, pool.ErrEmailExists) {
		t.Errorf("Detail 里的 device_id 被误报成邮箱冲突:%v", err4)
	}
	// ⑤ **子串匹配的回归护栏** —— `accounts_email_norm_key` 不是邮箱冲突。
	//    ⚠️ 用子串匹配的实现会把它误判成 ErrEmailExists。
	err5 := mapWriteError(&pgconn.PgError{Code: "23505", ConstraintName: "accounts_email_norm_key"})
	if errors.Is(err5, pool.ErrEmailExists) {
		t.Errorf("子串匹配把 accounts_email_norm_key 误判成邮箱冲突:%v", err5)
	}
	// ⑥ 不是唯一性冲突的错误**原样返回**。
	plain := errorText("普通错误")
	if got := mapWriteError(plain); got != plain {
		t.Errorf("普通错误的返回值 = %v,想要原样返回", got)
	}
}
