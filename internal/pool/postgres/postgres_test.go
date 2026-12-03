package postgres

import (
	"os"
	"strings"
	"testing"
	"time"

	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/pooltest"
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
// ⚠️ **为什么这条重要** —— pgx 的默认执行模式会先 Prepare 查询串,
// 而 Postgres 的「准备语句」**一次只能带一条命令**
// ⇒ 整段 Exec(schema.sql)必然报 "cannot insert multiple commands into a prepared statement"
// ⇒ schema 建不出来 ⇒ **整个实现一条 SQL 都跑不了**。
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
