package main

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gptrgtry/internal/token"
	"gptrgtry/internal/usage"
)

// ─── T50.1~T50.10 —— usage 子命令(按对外访问令牌查历史用量)───────────
//
// ⚠️ **全部离线** —— 只碰 t.TempDir() 里的**真 SQLite 令牌库与用量库**,
// 一个网络请求都没有,更不会去 chatgpt.com。
// ⚠️ **凭据一律占位** —— 用例里出现的 secret 都是本地临时库里造的假令牌。

// usageDBPath 在临时目录里给用量库留一个路径。
//
// ⚠️ **必须是临时目录里的真文件** —— 用量库没有内存实现,
// 用真的 SQLite 才测得出「汇总口径」这条。
func usageDBPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "usage.db")
}

// runUsageCmd 走**真的命令行解析**跑一条 usage 子命令。
//
// ⚠️ **必须过 parseCommand + run** —— 手搓 options{} 的话,
// 「开关改名 / 子命令没接进 run」这两条用例就绕过了接线点 ⇒ 改了没人红。
func runUsageCmd(t *testing.T, tokensDB, usageDB string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	full := append([]string{"usage"}, args...)
	full = append(full, "-tokens-db="+tokensDB, "-usage-db="+usageDB)
	cmd, err := parseCommand(full, io.Discard)
	if err != nil {
		t.Fatalf("解析命令行 %v: %v", full, err)
	}
	var outBuf, errBuf bytes.Buffer
	err = run(context.Background(), cmd, &outBuf, &errBuf)
	return outBuf.String(), errBuf.String(), err
}

// openUsageStoreForTest 打开用量库(测试结束时关库)。
//
// ⚠️ **返回 `usageStore` 而不是 `*usage.SQLiteStore`** —— openUsageStore 改返回接口后
// (DSN 非空 ⇒ Postgres / 为空 ⇒ SQLite),写死具体实现就编译不过。
// 那几个用例只用了 Record / Summary / Events / Close ⇒ **都在接口里**。
func openUsageStoreForTest(t *testing.T, path string) usageStore {
	t.Helper()
	st, err := openUsageStore(path, "")
	if err != nil {
		t.Fatalf("打开用量库: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// createTestToken 造一个令牌,返回令牌记录与**明文** secret。
//
// ⚠️ **明文只在创建那一刻拿得到** —— 库里只剩哈希 ⇒ 这就是查询键的由来。
func createTestToken(t *testing.T, svc *token.Service) (token.Token, string) {
	t.Helper()
	tok, secret, err := svc.Create(context.Background(), "ops")
	if err != nil {
		t.Fatalf("造令牌: %v", err)
	}
	return tok, secret
}

// recordUsage 落一条用量记录。
//
// ⚠️ **主体是令牌 id** —— 网关记账时的主体就是令牌 id(见 internal/gateway/usage.go)。
func recordUsage(t *testing.T, st usageStore, subject string, images int, ok bool) {
	t.Helper()
	err := st.Record(context.Background(), usage.Event{
		At:      time.Now(),
		Subject: subject,
		Images:  images,
		OK:      ok,
	})
	if err != nil {
		t.Fatalf("落用量: %v", err)
	}
}

// ─── T50.1 —— 查得到用量 ───────────────────────────────────────────

// TestUsageSummaryMatchesRecordedEvents —— T50.1:
// 一个令牌 + 三条用量(两条成功 Images=2 / Images=3,一条失败 Images=0、OK=false)
// ⇒ requests=3 / successes=2 / failures=1 / images=5。
func TestUsageSummaryMatchesRecordedEvents(t *testing.T) {
	tokensDB := tokenDBPath(t)
	usageDB := usageDBPath(t)

	svc := openTokenSvc(t, tokensDB)
	tok, secret := createTestToken(t, svc)
	ust := openUsageStoreForTest(t, usageDB)
	recordUsage(t, ust, tok.ID, 2, true)
	recordUsage(t, ust, tok.ID, 3, true)
	recordUsage(t, ust, tok.ID, 0, false)

	stdout, stderr, err := runUsageCmd(t, tokensDB, usageDB, "-apikey="+secret)
	if err != nil {
		t.Fatalf("查用量: %v", err)
	}
	if stderr != "" {
		t.Fatalf("stderr 不该有内容: %q", stderr)
	}

	for _, c := range []struct {
		field string
		want  string
	}{
		{"requests", "3"},
		{"successes", "2"},
		{"failures", "1"},
		{"images", "5"},
	} {
		if got := fieldOf(t, stdout, c.field); got != c.want {
			t.Fatalf("%s = %q,想要 %q;stdout: %q", c.field, got, c.want, stdout)
		}
	}
}

// ─── T50.2 —— 吊销的令牌也查得到 ───────────────────────────────────

// TestUsageFindsRevokedToken —— T50.2:
// 令牌被吊销之后**照样**查得到它那四条统计数字(不是错误)——
// 这正是 token.Service.Resolve 做不到的那一条。
func TestUsageFindsRevokedToken(t *testing.T) {
	tokensDB := tokenDBPath(t)
	usageDB := usageDBPath(t)

	svc := openTokenSvc(t, tokensDB)
	tok, secret := createTestToken(t, svc)
	ust := openUsageStoreForTest(t, usageDB)
	recordUsage(t, ust, tok.ID, 2, true)

	if err := svc.Revoke(context.Background(), tok.ID); err != nil {
		t.Fatalf("吊销令牌: %v", err)
	}

	stdout, stderr, err := runUsageCmd(t, tokensDB, usageDB, "-apikey="+secret)
	if err != nil {
		t.Fatalf("吊销的令牌也该查得到: %v", err)
	}
	if stderr != "" {
		t.Fatalf("stderr 不该有内容: %q", stderr)
	}
	if got := fieldOf(t, stdout, "requests"); got != "1" {
		t.Fatalf("requests = %q,想要 %q;stdout: %q", got, "1", stdout)
	}
	if got := fieldOf(t, stdout, "images"); got != "2" {
		t.Fatalf("images = %q,想要 %q;stdout: %q", got, "2", stdout)
	}
}

// ─── T50.3 —— 输出里没有 secret、也没有哈希 ─────────────────────────

// TestUsageOutputLeaksNoCredential —— T50.3:
// stdout 里既不含明文 secret,也不含它的哈希。
func TestUsageOutputLeaksNoCredential(t *testing.T) {
	tokensDB := tokenDBPath(t)
	usageDB := usageDBPath(t)

	svc := openTokenSvc(t, tokensDB)
	tok, secret := createTestToken(t, svc)
	ust := openUsageStoreForTest(t, usageDB)
	recordUsage(t, ust, tok.ID, 1, true)

	stdout, _, err := runUsageCmd(t, tokensDB, usageDB, "-apikey="+secret)
	if err != nil {
		t.Fatalf("查用量: %v", err)
	}
	if strings.Contains(stdout, secret) {
		t.Fatalf("stdout 里含明文 secret: %q", stdout)
	}
	if strings.Contains(stdout, token.HashSecret(secret)) {
		t.Fatalf("stdout 里含哈希: %q", stdout)
	}
}

// ─── T50.4 —— 查不到令牌 ───────────────────────────────────────────

// TestUsageUnknownTokenFailsWithoutEchoingSecret —— T50.4:
// 库里没有的 secret ⇒ 报错;错误文本**固定**且**不含**那个 secret;
// 走一遍 exitCode ⇒ 退出码 1。
func TestUsageUnknownTokenFailsWithoutEchoingSecret(t *testing.T) {
	tokensDB := tokenDBPath(t)
	usageDB := usageDBPath(t)

	const bogus = "placeholder-access-token"

	_, _, err := runUsageCmd(t, tokensDB, usageDB, "-apikey="+bogus)
	if err == nil {
		t.Fatal("查不到令牌该报错")
	}
	if !strings.Contains(err.Error(), "查不到这个令牌") {
		t.Fatalf("错误文案 = %q,想要含 %q", err.Error(), "查不到这个令牌")
	}
	if strings.Contains(err.Error(), bogus) {
		t.Fatalf("错误里回显了 secret: %q", err.Error())
	}

	// 走一遍 exitCode ⇒ 退出码 1,stderr 里同样不许有 secret。
	var buf bytes.Buffer
	code := exitCode([]string{"usage", "-apikey=" + bogus,
		"-tokens-db=" + tokensDB, "-usage-db=" + usageDB}, &buf)
	if code != 1 {
		t.Fatalf("查不到令牌的退出码 = %d,想要 1;stderr: %s", code, buf.String())
	}
	if strings.Contains(buf.String(), bogus) {
		t.Fatalf("stderr 里回显了 secret: %s", buf.String())
	}
}

// ─── T50.5 —— 没给 -apikey ─────────────────────────────────────────

// TestUsageRequiresAPIKey —— T50.5:
// 不给 -apikey ⇒ 报错,文案含「需要 -apikey」。
func TestUsageRequiresAPIKey(t *testing.T) {
	tokensDB := tokenDBPath(t)
	usageDB := usageDBPath(t)

	_, _, err := runUsageCmd(t, tokensDB, usageDB)
	if err == nil {
		t.Fatal("没给 -apikey 该报错")
	}
	if !strings.Contains(err.Error(), "需要 -apikey") {
		t.Fatalf("错误文案 = %q,想要含 %q", err.Error(), "需要 -apikey")
	}
}

// ─── T50.6 —— 一条用量都没有 ───────────────────────────────────────

// TestUsageWithoutEventsReturnsZero —— T50.6:
// 令牌存在但一条用量都没有 ⇒ **不报错**,四个数字全 0。
func TestUsageWithoutEventsReturnsZero(t *testing.T) {
	tokensDB := tokenDBPath(t)
	usageDB := usageDBPath(t)

	svc := openTokenSvc(t, tokensDB)
	_, secret := createTestToken(t, svc)

	stdout, _, err := runUsageCmd(t, tokensDB, usageDB, "-apikey="+secret)
	if err != nil {
		t.Fatalf("一条用量都没有不是错误: %v", err)
	}
	for _, field := range []string{"requests", "successes", "failures", "images"} {
		if got := fieldOf(t, stdout, field); got != "0" {
			t.Fatalf("%s = %q,想要 %q;stdout: %q", field, got, "0", stdout)
		}
	}
}

// ─── T50.7 —— 用量库打不开 ─────────────────────────────────────────

// TestUsageFailsWhenUsageDBUnopenable —— T50.7:
// -usage-db 指到一个**不存在的目录**下的文件 ⇒ 报错
// (不是 panic、不是静默 0),且错误里不含 secret。
func TestUsageFailsWhenUsageDBUnopenable(t *testing.T) {
	tokensDB := tokenDBPath(t)
	badDB := filepath.Join(t.TempDir(), "no-such-dir", "usage.db")

	const secret = "placeholder-access-token"
	_, _, err := runUsageCmd(t, tokensDB, badDB, "-apikey="+secret)
	if err == nil {
		t.Fatal("用量库打不开该报错")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("错误里回显了 secret: %q", err.Error())
	}
}

// ─── T50.8 —— 走真的命令行解析 ─────────────────────────────────────

// TestUsageSubcommandIsWiredIntoRun —— T50.8:
// 过 parseCommand + run:usage 得被认下、-apikey 得接进 options、
// 子命令得接进 run(否则 run 落到「未知子命令」)。
func TestUsageSubcommandIsWiredIntoRun(t *testing.T) {
	tokensDB := tokenDBPath(t)
	usageDB := usageDBPath(t)

	// ⚠️ **用真的令牌** —— 子命令接进 run 之后,这条命令该跑通(而不是报「查不到令牌」)。
	svc := openTokenSvc(t, tokensDB)
	_, secret := createTestToken(t, svc)

	full := []string{"usage", "-apikey=" + secret,
		"-tokens-db=" + tokensDB, "-usage-db=" + usageDB}

	cmd, err := parseCommand(full, io.Discard)
	if err != nil {
		t.Fatalf("usage 子命令该被 parseCommand 认下: %v", err)
	}
	if cmd.name != cmdUsage {
		t.Fatalf("子命令名 = %q,想要 %q", cmd.name, cmdUsage)
	}
	// ⚠️ **开关改名 ⇒ 这里就该红** —— 所以必须真的过一遍 flag 解析。
	if cmd.opts.apiKey != secret {
		t.Fatalf("解析出来的 apiKey = %q,想要 %q", cmd.opts.apiKey, secret)
	}
	if cmd.opts.tokensDB != tokensDB {
		t.Fatalf("解析出来的 tokensDB = %q,想要 %q", cmd.opts.tokensDB, tokensDB)
	}
	if cmd.opts.usageDB != usageDB {
		t.Fatalf("解析出来的 usageDB = %q,想要 %q", cmd.opts.usageDB, usageDB)
	}
	// ⚠️ **子命令没接进 run ⇒ 这里就该红**。
	var outBuf, errBuf bytes.Buffer
	if err := run(context.Background(), cmd, &outBuf, &errBuf); err != nil {
		t.Fatalf("usage 子命令没接进 run: %v", err)
	}
}

// ─── T50.9 —— 输出恰好四行 ─────────────────────────────────────────

// TestUsageOutputHasExactlyFourLines —— T50.9:
// stdout 恰好四行,行首依次是 requests: / successes: / failures: / images: 。
func TestUsageOutputHasExactlyFourLines(t *testing.T) {
	tokensDB := tokenDBPath(t)
	usageDB := usageDBPath(t)

	svc := openTokenSvc(t, tokensDB)
	tok, secret := createTestToken(t, svc)
	ust := openUsageStoreForTest(t, usageDB)
	recordUsage(t, ust, tok.ID, 2, true)

	stdout, _, err := runUsageCmd(t, tokensDB, usageDB, "-apikey="+secret)
	if err != nil {
		t.Fatalf("查用量: %v", err)
	}

	lines := strings.Split(strings.TrimRight(stdout, "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("输出 %d 行,想要 4 行;stdout: %q", len(lines), stdout)
	}
	wantPrefixes := []string{"requests: ", "successes: ", "failures: ", "images: "}
	for i, want := range wantPrefixes {
		if !strings.HasPrefix(lines[i], want) {
			t.Fatalf("第 %d 行 = %q,想要前缀 %q", i+1, lines[i], want)
		}
	}
}

// ─── T50.10 —— 消耗额按张数记 ──────────────────────────────────────

// TestUsageCountsImagesNotRequests —— T50.10:
// 落**一条** Images=3 的成功记录 ⇒ images=3、requests=1
// (消耗额是张数,不是请求数)。
func TestUsageCountsImagesNotRequests(t *testing.T) {
	tokensDB := tokenDBPath(t)
	usageDB := usageDBPath(t)

	svc := openTokenSvc(t, tokensDB)
	tok, secret := createTestToken(t, svc)
	ust := openUsageStoreForTest(t, usageDB)
	recordUsage(t, ust, tok.ID, 3, true)

	stdout, _, err := runUsageCmd(t, tokensDB, usageDB, "-apikey="+secret)
	if err != nil {
		t.Fatalf("查用量: %v", err)
	}
	if got := fieldOf(t, stdout, "images"); got != "3" {
		t.Fatalf("images = %q,想要 %q;stdout: %q", got, "3", stdout)
	}
	if got := fieldOf(t, stdout, "requests"); got != "1" {
		t.Fatalf("requests = %q,想要 %q;stdout: %q", got, "1", stdout)
	}
}
