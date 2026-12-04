package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/control"
	"gptrgtry/internal/control/agent"
	"gptrgtry/internal/control/master"
	"gptrgtry/internal/gateway"
	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/pool"
	poolpostgres "gptrgtry/internal/pool/postgres"
	poolsqlite "gptrgtry/internal/pool/sqlite"
	"gptrgtry/internal/token"
	"gptrgtry/internal/usage"
)

// ─── 测试替身 ─────────────────────────────────────────────────────

// fakeImageClient 是假的生图客户端 —— **不碰真上游**。
//
// ⚠️ 生产走 clientFactory → gateway.NewImgapiClient → 真去 chatgpt.com;
//
//	测试必须换成它,否则会烧真额度(也违反「测试全部离线」)。
type fakeImageClient struct {
	// result 是成功时返回的结果。
	result *imgapi.Result
	// err 非空时返回错误。
	err error
	// calls 是被调用的次数。
	calls int
}

// Generate 实现 gateway.ImageClient。
func (c *fakeImageClient) Generate(ctx context.Context, opts imgapi.GenerateOptions) (*imgapi.Result, error) {
	c.calls++
	if c.err != nil {
		return nil, c.err
	}
	return c.result, nil
}

// useFakeClient 把 clientFactory 换成假实现,测试结束自动还原。
func useFakeClient(t *testing.T) *fakeImageClient {
	t.Helper()
	client := &fakeImageClient{result: &imgapi.Result{
		ConversationID: "test-conversation",
		Images: []imgapi.Image{
			{FileID: "file_test", MIME: "image/png", Data: []byte("fake-png-bytes")},
		},
	}}
	old := clientFactory
	clientFactory = func(pool.Account) (gateway.ImageClient, error) { return client, nil }
	t.Cleanup(func() { clientFactory = old })
	return client
}

// useFakeWorkerDeps 把 workerDepsFactory 换成**永不联网**的假依赖,测试结束自动还原。
//
// ⚠️ **为什么要有它**:runServe 无条件用真的 workerDepsFactory
// ⇒ 网关一起来,三个 worker 就立刻开跑,扫的是**真账号库**
// ⇒ 测试一旦往那条用例的库里插一个号,就会真的打到 auth.openai.com / chatgpt.com
// ⇒ 续期是**轮换操作** ⇒ 运营的号会被轮换掉(不可逆)。
//
// ⚠️ **假实现复用 worker_test.go 里已有的那两个** —— 同一个 package main。
func useFakeWorkerDeps(t *testing.T) {
	t.Helper()
	old := workerDepsFactory
	workerDepsFactory = func(store pool.Store) workerDeps {
		return workerDeps{
			store:     store,
			refresher: &fakeRefresher{err: errors.New("占位续期失败:测试不许联网")},
			prober:    &fakeProber{err: errors.New("占位额度失败:测试不许联网")},
		}
	}
	t.Cleanup(func() { workerDepsFactory = old })
}

// syncBuffer 是**并发安全**的缓冲区 —— runServe 会一边写日志一边被测试读。
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write 实现 io.Writer。
func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// String 返回当前内容。
func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// ─── 测试用的真库辅助 ─────────────────────────────────────────────

// testStores 是三个库的路径。
type testStores struct {
	accounts string
	tokens   string
	usage    string
}

// newTestStores 在临时目录里给三个库各留一个路径。
//
// ⚠️ **必须是临时目录里的真文件** —— internal/pool 没有内存实现。
func newTestStores(t *testing.T) testStores {
	t.Helper()
	dir := t.TempDir()
	return testStores{
		accounts: filepath.Join(dir, "accounts.db"),
		tokens:   filepath.Join(dir, "tokens.db"),
		usage:    filepath.Join(dir, "usage.db"),
	}
}

// testOptions 造一份「全用临时库」的开关。
func testOptions(ts testStores) options {
	return options{
		accountsDB:         ts.accounts,
		tokensDB:           ts.tokens,
		usageDB:            ts.usage,
		addr:               "127.0.0.1:0",
		requireToken:       true,
		whitelistBy:        whitelistByAuto,
		concurrency:        defaultConcurrency,
		forbiddenThreshold: pool.DefaultForbiddenThreshold,
		suspectWindow:      pool.DefaultSuspectWindow,
	}
}

// parseOptions 用**真的命令行解析**造一份开关。
//
// ⚠️ **必须走 parseCommand** —— 手写 options{requireToken: true} 的话,
//
//	「默认值」那条用例就绕过了 registerFlags ⇒ 默认值改错了也没人红。
func parseOptions(t *testing.T, ts testStores, extra ...string) options {
	t.Helper()
	args := []string{
		"serve",
		"-accounts-db=" + ts.accounts,
		"-tokens-db=" + ts.tokens,
		"-usage-db=" + ts.usage,
	}
	args = append(args, extra...)
	cmd, err := parseCommand(args, io.Discard)
	if err != nil {
		t.Fatalf("解析命令行 %v: %v", args, err)
	}
	return cmd.opts
}

// insertAccount 往账号库里插一个**占位**账号,返回它的 id。
//
// ⚠️ **FingerprintID 必须是模板库里真有的那个** —— pool.Account.Identity()
// 要去查指纹模板,模板不存在 ⇒ 取号那一步就失败(失败表现很含糊,看不出是模板的问题)。
// 所以这里从 browserfp 的模板库里取,**不写死 id** —— 模板库改了 id,这条也不会失效。
func insertAccount(t *testing.T, path, email string, status pool.Status) int64 {
	t.Helper()
	dsn, err := dsnWithPath(poolsqlite.DefaultDSN, path)
	if err != nil {
		t.Fatalf("拼账号库 DSN: %v", err)
	}
	st, err := poolsqlite.Open(dsn)
	if err != nil {
		t.Fatalf("打开账号库: %v", err)
	}
	defer func() { _ = st.Close() }()
	id, err := st.InsertAccount(context.Background(), pool.Account{
		Email:         email,
		AccessToken:   "test-access-token",
		RefreshToken:  "test-refresh-token",
		Status:        status,
		FingerprintID: browserfp.Templates()[0].ID,
		DeviceID:      "test-device-id-" + email,
	})
	if err != nil {
		t.Fatalf("插入账号: %v", err)
	}
	return id
}

// createToken 造一个令牌,返回 (令牌, 明文 secret)。
func createToken(t *testing.T, path, name string) (token.Token, string) {
	t.Helper()
	dsn, err := dsnWithPath(token.DefaultDSN, path)
	if err != nil {
		t.Fatalf("拼令牌库 DSN: %v", err)
	}
	st, err := token.OpenSQLite(dsn)
	if err != nil {
		t.Fatalf("打开令牌库: %v", err)
	}
	defer func() { _ = st.Close() }()
	svc, err := token.NewService(st, time.Now)
	if err != nil {
		t.Fatalf("造令牌服务: %v", err)
	}
	tok, secret, err := svc.Create(context.Background(), name)
	if err != nil {
		t.Fatalf("创建令牌: %v", err)
	}
	return tok, secret
}

// revokeToken 吊销一个令牌。
func revokeToken(t *testing.T, path, id string) {
	t.Helper()
	dsn, err := dsnWithPath(token.DefaultDSN, path)
	if err != nil {
		t.Fatalf("拼令牌库 DSN: %v", err)
	}
	st, err := token.OpenSQLite(dsn)
	if err != nil {
		t.Fatalf("打开令牌库: %v", err)
	}
	defer func() { _ = st.Close() }()
	svc, err := token.NewService(st, time.Now)
	if err != nil {
		t.Fatalf("造令牌服务: %v", err)
	}
	if err := svc.Revoke(context.Background(), id); err != nil {
		t.Fatalf("吊销令牌: %v", err)
	}
}

// buildTestServer 装配一个网关,返回 handler 与「关掉三个库」的函数。
func buildTestServer(t *testing.T, o options) (http.Handler, func()) {
	t.Helper()
	parts, err := buildServer(o, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("装配网关: %v", err)
	}
	return parts.Handler, parts.Close
}

// postImage 发一次生图请求,返回状态码、响应头与正文。
func postImage(t *testing.T, srv *httptest.Server, authHeader, body string) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, srv.URL+gateway.ImagesPath, strings.NewReader(body))
	if err != nil {
		t.Fatalf("造请求: %v", err)
	}
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("发请求: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读响应: %v", err)
	}
	return resp.StatusCode, resp.Header, string(raw)
}

// ─── T48.7 —— 子命令分发 ──────────────────────────────────────────

// TestParseCommandRecognizesSubcommands —— T48.7:三个子命令名都要被认出来。
//
// ⚠️ `token` 的二级动作也**必须先摘掉** —— flag 包遇到第一个非开关参数就停,
//
//	动作不摘的话 `-name` 之类的开关会被当成位置参数。
func TestParseCommandRecognizesSubcommands(t *testing.T) {
	cases := []struct {
		args   []string
		name   string
		action string
	}{
		{[]string{"serve"}, "serve", ""},
		{[]string{"token", "create"}, "token", "create"},
		{[]string{"token", "list"}, "token", "list"},
		{[]string{"token", "revoke"}, "token", "revoke"},
		{[]string{"import"}, "import", ""},
	}
	for _, c := range cases {
		cmd, err := parseCommand(c.args, io.Discard)
		if err != nil {
			t.Fatalf("parseCommand(%v): %v", c.args, err)
		}
		if cmd.name != c.name || cmd.action != c.action {
			t.Fatalf("parseCommand(%v) = (%q, %q),想要 (%q, %q)",
				c.args, cmd.name, cmd.action, c.name, c.action)
		}
	}
}

// TestExitCodeForUsageAndUnknownSubcommand —— T48.7:
// 没给子命令 ⇒ 打印用法 + 退出码 2;未知子命令 ⇒ 退出码 1。
func TestExitCodeForUsageAndUnknownSubcommand(t *testing.T) {
	var buf bytes.Buffer

	// 没给子命令。
	if got := exitCode(nil, &buf); got != 2 {
		t.Fatalf("没给子命令的退出码 = %d,想要 2;stderr: %s", got, buf.String())
	}
	if !strings.Contains(buf.String(), "用法:") {
		t.Fatalf("没给子命令时该打印用法;stderr: %s", buf.String())
	}

	// token 子命令没给动作 —— 同样是「用法不对」。
	buf.Reset()
	if got := exitCode([]string{"token"}, &buf); got != 2 {
		t.Fatalf("token 没给动作的退出码 = %d,想要 2;stderr: %s", got, buf.String())
	}

	// 未知子命令 —— 不是用法错误 ⇒ 退出码 1。
	buf.Reset()
	if got := exitCode([]string{"fly"}, &buf); got != 1 {
		t.Fatalf("未知子命令的退出码 = %d,想要 1;stderr: %s", got, buf.String())
	}
	if !strings.Contains(buf.String(), "未知子命令") {
		t.Fatalf("未知子命令时该说明原因;stderr: %s", buf.String())
	}
}

// ─── T48.8 —— dsnWithPath ────────────────────────────────────────

// TestDsnWithPathKeepsQuery —— T48.8:只换库文件名,查询参数**原样保留**。
//
// ⚠️ 查询参数(journal_mode / busy_timeout / _txlock=immediate)写在各包的
//
//	DefaultDSN 里 ⇒ 在这里重写一份迟早漂 ⇒ 掉了就出「database is locked」。
func TestDsnWithPathKeepsQuery(t *testing.T) {
	defs := map[string]string{
		"pool":  poolsqlite.DefaultDSN,
		"token": token.DefaultDSN,
		"usage": usage.DefaultDSN,
	}
	for name, def := range defs {
		path := filepath.Join("D:", "tmp", "case-"+name+".db")
		got, err := dsnWithPath(def, path)
		if err != nil {
			t.Fatalf("%s: dsnWithPath: %v", name, err)
		}
		want := "file:" + path + def[strings.Index(def, "?"):]
		if got != want {
			t.Fatalf("%s: DSN = %q,想要 %q", name, got, want)
		}
		// ⚠️ **字面量断言** —— 上面的期望值是**从被测常量自己推导**的,
		//   哪天 DefaultDSN 自己掉了 journal_mode / _txlock,那条断言**不会红**。
		//   所以再钉两个**字面量**:它们缺了,SQLite 就会出「database is locked」
		//   或事务升级死锁(照抄 internal/pool/sqlite.DefaultDSN 里的原文写法)。
		for _, literal := range []string{"_txlock=immediate", "journal_mode(WAL)"} {
			if !strings.Contains(got, literal) {
				t.Fatalf("%s: DSN = %q,里面必须有字面量 %q", name, got, literal)
			}
		}
	}
}

// TestDsnWithPathEmptyPathKeepsDefault —— T48.8:路径为空 ⇒ 原样返回默认 DSN。
func TestDsnWithPathEmptyPathKeepsDefault(t *testing.T) {
	for _, path := range []string{"", "   "} {
		got, err := dsnWithPath(poolsqlite.DefaultDSN, path)
		if err != nil {
			t.Fatalf("路径 %q: %v", path, err)
		}
		if got != poolsqlite.DefaultDSN {
			t.Fatalf("路径 %q 时 DSN = %q,想要原样 %q", path, got, poolsqlite.DefaultDSN)
		}
	}
}

// TestDsnWithPathRejectsSeparatorChars —— T48.8:路径带 ? 或 # ⇒ 报错。
//
// ⚠️ 这两个字符是 DSN 的分隔符 —— 放进去会把 DSN 拆坏(文件名被截断)。
func TestDsnWithPathRejectsSeparatorChars(t *testing.T) {
	for _, path := range []string{"a?b.db", "a#b.db"} {
		if _, err := dsnWithPath(poolsqlite.DefaultDSN, path); err == nil {
			t.Fatalf("路径 %q 应该报错(里面有 DSN 分隔符)", path)
		}
	}
}

// ─── T48.9 —— -require-token 的默认值 ────────────────────────────

// TestRequireTokenDefaultsToTrue —— T48.9:默认**要**令牌(fail-closed)。
//
// ⚠️ 默认 false = 网关对所有能连上的人开放 —— 这是最危险的一个默认值。
func TestRequireTokenDefaultsToTrue(t *testing.T) {
	cmd, err := parseCommand([]string{"serve"}, io.Discard)
	if err != nil {
		t.Fatalf("解析 serve: %v", err)
	}
	if !cmd.opts.requireToken {
		t.Fatal("默认应当要求令牌(fail-closed)")
	}

	cmd, err = parseCommand([]string{"serve", "-require-token=false"}, io.Discard)
	if err != nil {
		t.Fatalf("解析 serve -require-token=false: %v", err)
	}
	if cmd.opts.requireToken {
		t.Fatal("-require-token=false 应当把要求令牌关掉")
	}
}

// ─── T48.10 —— -whitelist-by ─────────────────────────────────────

// TestResolveWhitelistBy —— T48.10:auto 跟着鉴权方式走;别的值报错。
func TestResolveWhitelistBy(t *testing.T) {
	cases := []struct {
		by           string
		requireToken bool
		want         string
	}{
		{whitelistByAuto, true, whitelistByToken},
		{whitelistByAuto, false, whitelistByIP},
		{whitelistByIP, true, whitelistByIP},
		{whitelistByIP, false, whitelistByIP},
		{whitelistByToken, true, whitelistByToken},
		{whitelistByToken, false, whitelistByToken},
	}
	for _, c := range cases {
		got, err := resolveWhitelistBy(c.by, c.requireToken)
		if err != nil {
			t.Fatalf("resolveWhitelistBy(%q, %v): %v", c.by, c.requireToken, err)
		}
		if got != c.want {
			t.Fatalf("resolveWhitelistBy(%q, %v) = %q,想要 %q", c.by, c.requireToken, got, c.want)
		}
	}
	if _, err := resolveWhitelistBy("nope", true); err == nil {
		t.Fatal("不认识的白名单判定主体应当报错")
	}
}

// TestBuildServerRejectsTokenWhitelistWithoutAuth —— T48.10:
// `-whitelist-by=token` + `-require-token=false` ⇒ **启动即报错**。
//
// ⚠️ 没开令牌鉴权 ⇒ context 里没有令牌 ⇒ 白名单 fail-closed ⇒ 全员 403。
//
//	与其起来之后才发现,不如启动就报错。
func TestBuildServerRejectsTokenWhitelistWithoutAuth(t *testing.T) {
	ts := newTestStores(t)
	o := parseOptions(t, ts, "-require-token=false", "-whitelist=tok_0123456789abcdef", "-whitelist-by=token")

	if _, err := buildServer(o, log.New(io.Discard, "", 0)); err == nil {
		t.Fatal("按令牌判白名单但没开令牌鉴权时应当报错")
	}
}

// TestBuildServerRejectsUnknownWhitelistBy —— T48.10:给了别的判定主体 ⇒ 启动即报错。
func TestBuildServerRejectsUnknownWhitelistBy(t *testing.T) {
	ts := newTestStores(t)
	o := parseOptions(t, ts, "-whitelist=tok_0123456789abcdef", "-whitelist-by=by_vibes")

	if _, err := buildServer(o, log.New(io.Discard, "", 0)); err == nil {
		t.Fatal("不认识的白名单判定主体应当报错")
	}
}

// ─── T48.11 —— 网关要求令牌 ──────────────────────────────────────

// TestServerRequiresValidToken —— T48.11:
// 不带 Authorization ⇒ 401;带已吊销的令牌 ⇒ 401;带有效令牌 ⇒ 200。
func TestServerRequiresValidToken(t *testing.T) {
	useFakeClient(t)
	ts := newTestStores(t)
	insertAccount(t, ts.accounts, "ops@example.invalid", pool.StatusFresh)
	_, validSecret := createToken(t, ts.tokens, "有效令牌")
	revokedTok, revokedSecret := createToken(t, ts.tokens, "已吊销的令牌")
	revokeToken(t, ts.tokens, revokedTok.ID)

	// ⚠️ **不显式写 -require-token** —— 这一条要验的就是「默认要令牌」。
	o := parseOptions(t, ts)
	h, closeAll := buildTestServer(t, o)
	defer closeAll()
	srv := httptest.NewServer(h)
	defer srv.Close()

	cases := []struct {
		name   string
		header string
		want   int
	}{
		{"没有 Authorization 头", "", http.StatusUnauthorized},
		{"已吊销的令牌", "Bearer " + revokedSecret, http.StatusUnauthorized},
		{"有效的令牌", "Bearer " + validSecret, http.StatusOK},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, _, body := postImage(t, srv, c.header, `{"prompt":"一只戴帽子的猫"}`)
			if code != c.want {
				t.Fatalf("状态码 = %d,想要 %d;正文: %s", code, c.want, body)
			}
		})
	}
}

// ─── T48.12 —— 白名单按令牌 id ───────────────────────────────────

// TestWhitelistByTokenID —— T48.12:
// 名单里的令牌 ⇒ 200;名单外的令牌 ⇒ 403。
func TestWhitelistByTokenID(t *testing.T) {
	useFakeClient(t)
	ts := newTestStores(t)
	insertAccount(t, ts.accounts, "ops@example.invalid", pool.StatusFresh)
	allowed, allowedSecret := createToken(t, ts.tokens, "在名单里")
	_, otherSecret := createToken(t, ts.tokens, "不在名单里")

	o := parseOptions(t, ts, "-whitelist="+allowed.ID)
	h, closeAll := buildTestServer(t, o)
	defer closeAll()
	srv := httptest.NewServer(h)
	defer srv.Close()

	code, _, body := postImage(t, srv, "Bearer "+allowedSecret, `{"prompt":"一只猫"}`)
	if code != http.StatusOK {
		t.Fatalf("名单内的令牌状态码 = %d,想要 200;正文: %s", code, body)
	}
	code, _, body = postImage(t, srv, "Bearer "+otherSecret, `{"prompt":"一只猫"}`)
	if code != http.StatusForbidden {
		t.Fatalf("名单外的令牌状态码 = %d,想要 403;正文: %s", code, body)
	}
}

// ─── T48.13 —— 白名单按 IP ───────────────────────────────────────

// TestWhitelistByIP —— T48.13:名单里的来源 IP ⇒ 200;别的 IP ⇒ 403。
//
// ⚠️ 假服务器的来源地址就是 127.0.0.1 ⇒ 名单写 127.0.0.1 时放行,
//
//	写一个别的地址(203.0.113.7)时就该 403。
func TestWhitelistByIP(t *testing.T) {
	useFakeClient(t)

	t.Run("名单里的 IP", func(t *testing.T) {
		ts := newTestStores(t)
		insertAccount(t, ts.accounts, "ops@example.invalid", pool.StatusFresh)
		o := parseOptions(t, ts, "-require-token=false", "-whitelist=127.0.0.1")
		h, closeAll := buildTestServer(t, o)
		defer closeAll()
		srv := httptest.NewServer(h)
		defer srv.Close()

		code, _, body := postImage(t, srv, "", `{"prompt":"一只猫"}`)
		if code != http.StatusOK {
			t.Fatalf("状态码 = %d,想要 200;正文: %s", code, body)
		}
	})

	t.Run("名单外的 IP", func(t *testing.T) {
		ts := newTestStores(t)
		insertAccount(t, ts.accounts, "ops@example.invalid", pool.StatusFresh)
		o := parseOptions(t, ts, "-require-token=false", "-whitelist=203.0.113.7")
		h, closeAll := buildTestServer(t, o)
		defer closeAll()
		srv := httptest.NewServer(h)
		defer srv.Close()

		code, _, body := postImage(t, srv, "", `{"prompt":"一只猫"}`)
		if code != http.StatusForbidden {
			t.Fatalf("状态码 = %d,想要 403;正文: %s", code, body)
		}
	})
}

// ─── T48.14 —— 限流 ─────────────────────────────────────────────

// TestRateLimitRejectsSecondRequest —— T48.14:限流 ⇒ 429 且带 Retry-After。
//
// ⚠️ **桶容量必须 >= MaxImages(10)** —— 限流器自己会拒绝更小的容量;
//
//	所以「一个请求把桶用光」的办法是 n=10(按张数收费)。
func TestRateLimitRejectsSecondRequest(t *testing.T) {
	useFakeClient(t)
	ts := newTestStores(t)
	insertAccount(t, ts.accounts, "ops@example.invalid", pool.StatusFresh)

	o := parseOptions(t, ts, "-require-token=false", "-rate=0.001", "-burst=10")
	h, closeAll := buildTestServer(t, o)
	defer closeAll()
	srv := httptest.NewServer(h)
	defer srv.Close()

	body := `{"prompt":"一只猫","n":10}`
	code, _, respBody := postImage(t, srv, "", body)
	if code != http.StatusOK {
		t.Fatalf("第一个请求的状态码 = %d,想要 200;正文: %s", code, respBody)
	}
	code, header, respBody := postImage(t, srv, "", body)
	if code != http.StatusTooManyRequests {
		t.Fatalf("第二个请求的状态码 = %d,想要 429;正文: %s", code, respBody)
	}
	if header.Get("Retry-After") == "" {
		t.Fatal("429 应当带 Retry-After 头")
	}
}

// ─── T48.15 —— 用量落库 ──────────────────────────────────────────

// TestUsageRecordedForTokenID —— T48.15:一次 200 之后,用量库里有一条该主体的记录。
//
// ⚠️ **主体 = 令牌 id**(不是 secret,也不是 IP)—— 开了令牌鉴权就按令牌归集。
func TestUsageRecordedForTokenID(t *testing.T) {
	useFakeClient(t)
	ts := newTestStores(t)
	insertAccount(t, ts.accounts, "ops@example.invalid", pool.StatusFresh)
	tok, secret := createToken(t, ts.tokens, "用量主体")

	o := parseOptions(t, ts)
	h, closeAll := buildTestServer(t, o)
	srv := httptest.NewServer(h)
	defer srv.Close()

	code, _, body := postImage(t, srv, "Bearer "+secret, `{"prompt":"一只猫"}`)
	if code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200;正文: %s", code, body)
	}

	// ⚠️ 先把网关的库关掉再读 —— 免得两个连接抢同一个 SQLite 文件。
	closeAll()

	dsn, err := dsnWithPath(usage.DefaultDSN, ts.usage)
	if err != nil {
		t.Fatalf("拼用量库 DSN: %v", err)
	}
	st, err := usage.OpenSQLite(dsn)
	if err != nil {
		t.Fatalf("打开用量库: %v", err)
	}
	defer func() { _ = st.Close() }()

	sum, err := st.Summary(context.Background(), tok.ID)
	if err != nil {
		t.Fatalf("汇总用量: %v", err)
	}
	if sum.Requests != 1 || sum.Successes != 1 || sum.Images != 1 {
		t.Fatalf("用量汇总 = %+v,想要 requests=1 successes=1 images=1", sum)
	}
	if sum.Failures != 0 {
		t.Fatalf("用量汇总的 failures = %d,想要 0", sum.Failures)
	}
}

// ─── T48.16 —— 池里没号 ──────────────────────────────────────────

// TestNoAccountReturns503WithoutLeakingSecrets —— T48.16:
// 池里没号 ⇒ 503,且响应体里**没有邮箱、没有 token**。
func TestNoAccountReturns503WithoutLeakingSecrets(t *testing.T) {
	useFakeClient(t)

	const secretEmail = "ops@example.invalid"

	t.Run("账号库是空的", func(t *testing.T) {
		ts := newTestStores(t)
		tok, secret := createToken(t, ts.tokens, "有令牌但没号")

		o := parseOptions(t, ts)
		h, closeAll := buildTestServer(t, o)
		defer closeAll()
		srv := httptest.NewServer(h)
		defer srv.Close()

		code, _, body := postImage(t, srv, "Bearer "+secret, `{"prompt":"一只猫"}`)
		if code != http.StatusServiceUnavailable {
			t.Fatalf("状态码 = %d,想要 503;正文: %s", code, body)
		}
		for _, leak := range []string{secretEmail, secret, tok.ID} {
			if strings.Contains(body, leak) {
				t.Fatalf("响应体里不该出现 %q;正文: %s", leak, body)
			}
		}
	})

	t.Run("有号但领不到(已封禁)", func(t *testing.T) {
		ts := newTestStores(t)
		// ⚠️ **封禁的号不是候选** ⇒ 同样取不到号 ——
		//   这一档才能证明「池里有邮箱也不会漏出去」。
		insertAccount(t, ts.accounts, secretEmail, pool.StatusBanned)
		tok, secret := createToken(t, ts.tokens, "有令牌但没号")

		o := parseOptions(t, ts)
		h, closeAll := buildTestServer(t, o)
		defer closeAll()
		srv := httptest.NewServer(h)
		defer srv.Close()

		code, _, body := postImage(t, srv, "Bearer "+secret, `{"prompt":"一只猫"}`)
		if code != http.StatusServiceUnavailable {
			t.Fatalf("状态码 = %d,想要 503;正文: %s", code, body)
		}
		for _, leak := range []string{secretEmail, secret, tok.ID} {
			if strings.Contains(body, leak) {
				t.Fatalf("响应体里不该出现 %q;正文: %s", leak, body)
			}
		}
	})
}

// ─── T48.17 —— 优雅退出 ──────────────────────────────────────────

// TestRunServeShutsDownGracefully —— T48.17:
// ctx 取消 ⇒ 优雅退出、监听端口释放、三个库都关掉。
func TestRunServeShutsDownGracefully(t *testing.T) {
	useFakeClient(t)
	// ⚠️ **后台 worker 也得换假的** —— 否则 worker 一起来就扫真账号库
	// ⇒ 一旦那条用例的库里插了号,测试就会真的打到上游(续期是轮换操作,不可逆)。
	useFakeWorkerDeps(t)
	ts := newTestStores(t)

	o := testOptions(ts)
	o.requireToken = false
	// ⚠️ **端口 0** —— 让系统挑一个空闲端口,免得撞上别的进程。
	o.addr = "127.0.0.1:0"

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var out syncBuffer
	done := make(chan error, 1)
	go func() { done <- runServe(ctx, o, io.Discard, &out) }()

	addr := waitForAddr(t, &out)

	// 取消 ⇒ 应当优雅退出。
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("退出出错: %v;stderr: %s", err, out.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("没在超时内退出;stderr: %s", out.String())
	}

	// 监听端口已释放。
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("端口 %s 没释放: %v", addr, err)
	}
	_ = ln.Close()

	// ⚠️ **三个库都关了** —— Windows 上还开着的文件删不掉 ⇒ 删得掉就是关了。
	for _, p := range []string{ts.accounts, ts.tokens, ts.usage} {
		if err := os.Remove(p); err != nil {
			t.Fatalf("库文件 %s 还开着(删不掉): %v", p, err)
		}
	}
}

// waitForAddr 等 runServe 报出监听地址。
func waitForAddr(t *testing.T, buf *syncBuffer) string {
	t.Helper()
	const marker = "网关已启动: "
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		text := buf.String()
		i := strings.Index(text, marker)
		if i >= 0 {
			rest := text[i+len(marker):]
			if j := strings.IndexAny(rest, "\r\n"); j >= 0 {
				rest = rest[:j]
			}
			rest = strings.TrimSpace(rest)
			if rest != "" {
				return rest
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("没等到网关启动;stderr: %s", buf.String())
	return ""
}

// ─── T48.29 —— 覆盖方向(文件参数在前 ⇒ 命令行覆盖文件)────────────

// TestCommandLineOverridesConfigFile —— T48.29:
// 同一份配置文件给 `-addr`,命令行**再给一次** `-addr` ⇒ **命令行的那个生效**;
// 只给文件不给命令行 ⇒ 用**文件里**的值。
//
// ⚠️ **顺序写反 ⇒ 覆盖方向反过来** ⇒ 运维在命令行临时改 `-addr` 却不生效,
//
//	**不报错、不进日志、不留痕迹** ⇒ 运维级的静默错误,极难发现。
//	这条用例就是钉那个「文件参数在前」的顺序。
//
// ⚠️ **不碰数据库、不起服务器、不发网络请求** —— parseCommand 只做解析。
func TestCommandLineOverridesConfigFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gateway.conf")
	// ⚠️ 配置文件**只认 `-开关=值`** —— 这是**一整个**参数,不拆成两个。
	if err := os.WriteFile(path, []byte("-addr=127.0.0.1:1111\n"), 0o600); err != nil {
		t.Fatalf("写配置文件: %v", err)
	}

	// ① 文件与命令行**都**给 `-addr` ⇒ **命令行的赢**。
	cmd, err := parseCommand([]string{"-config", path, "serve", "-addr=127.0.0.1:2222"}, io.Discard)
	if err != nil {
		t.Fatalf("解析命令行: %v", err)
	}
	if cmd.opts.addr != "127.0.0.1:2222" {
		t.Fatalf("文件与命令行都给 -addr 时生效的 = %q,想要命令行的 %q",
			cmd.opts.addr, "127.0.0.1:2222")
	}

	// ② **只**给文件 ⇒ 用**文件里**的值。
	cmd, err = parseCommand([]string{"-config", path, "serve"}, io.Discard)
	if err != nil {
		t.Fatalf("解析命令行: %v", err)
	}
	if cmd.opts.addr != "127.0.0.1:1111" {
		t.Fatalf("只给文件时生效的 = %q,想要文件里的 %q",
			cmd.opts.addr, "127.0.0.1:1111")
	}
}

// ─── T52.17~T52.22 —— 控制面(配置下发)热生效 ────────────────────
//
// ⚠️ **这一整段都是离线的** —— 主控、节点都用 `net/http/httptest` 起在本地,
// 一律不访问真实域名。

// 控制面测试用的**占位**凭据。
//
// ⚠️ **只是占位串** —— 任何地方都不许把它当真凭据用。
const (
	controlSecretPlaceholder = "test-control-secret"
	controlNodeIDPlaceholder = "node-test-1"
)

// writeControlRules 写一份主控的规则文件。
//
// ⚠️ **字段名必须是 json tag** —— 主控用 `DisallowUnknownFields` 解析,
// 拼错一个字段名整份配置就读不进去。
func writeControlRules(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content+"\n"), 0o600); err != nil {
		t.Fatalf("写规则文件 %s: %v", path, err)
	}
}

// waitUntil 轮询到条件成立为止(带 deadline)。
//
// ⚠️ **不许裸 time.Sleep** —— 这里用 ticker + 超时通道,两个都是**有界**的。
func waitUntil(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	timeoutCh := time.After(timeout)
	for {
		if cond() {
			return
		}
		select {
		case <-timeoutCh:
			t.Fatalf("等「%s」超时(%s)", what, timeout)
		case <-ticker.C:
		}
	}
}

// observeQuiet 在一个**有界**窗口里盯着条件 —— 条件一旦成立就立刻失败。
//
// ⚠️ **这是给「不该发生的事」用的** —— 比如「没接主控时主控一次都不该被访问」。
func observeQuiet(t *testing.T, window time.Duration, what string, cond func() bool) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.After(window)
	for {
		if cond() {
			t.Fatalf("「%s」不该发生,却发生了", what)
		}
		select {
		case <-deadline:
			return
		case <-ticker.C:
		}
	}
}

// assertBurst 断言限流器「连放行 n 次之后,第 n+1 次被拒」。
//
// ⚠️ **用新 key** —— 同一个 key 的桶是接着上次算的(桶不会自动清零)。
func assertBurst(t *testing.T, lim *gateway.Limiter, key string, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if ok, _ := lim.Allow(key, 1); !ok {
			t.Fatalf("第 %d 次应该放行(桶容量 %d)", i+1, n)
		}
	}
	if ok, _ := lim.Allow(key, 1); ok {
		t.Fatalf("桶抽干之后(容量 %d)还放行 ⇒ 限流规则没生效", n)
	}
}

// limiterAllowsCost 探测限流器当前**放行**一个 cost 这么大的请求吗。
//
// ⚠️ **被拒不扣令牌** ⇒ 这个探测是「无副作用」的,可以反复轮询。
func limiterAllowsCost(lim *gateway.Limiter, key string, cost int) bool {
	ok, _ := lim.Allow(key, cost)
	return ok
}

// postImageAt 发一次生图请求到**正在跑的**网关(地址形如 127.0.0.1:1234)。
func postImageAt(t *testing.T, addr, authHeader, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+gateway.ImagesPath, strings.NewReader(body))
	if err != nil {
		t.Fatalf("造请求: %v", err)
	}
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("发请求: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读响应: %v", err)
	}
	return resp.StatusCode, string(raw)
}

// T52.18 —— 主控下发 `rate=0` ⇒ 节点翻译成 **Unlimited**(不是限流 1 张/秒)。
//
// ⚠️ **LimiterConfig 的零值会被 withDefaults 填成默认值**(1.0 张/秒)
// ⇒ 不显式翻译成 Unlimited,「下发一条不限流」就变成了「限流 1 张/秒」。
func TestControlZeroRateBecomesUnlimited(t *testing.T) {
	cfg := limiterConfigFrom(control.NodeConfig{Concurrency: 4, Rate: 0, GlobalRate: 0})
	if !cfg.Unlimited {
		t.Fatalf("速率 0 应当翻译成 Unlimited,得到 %#v", cfg)
	}
	// ⚠️ **这里只断言到 MaxImages 次** —— 再多就变成在测「Unlimited 的短路」
	// (那是 T52.17 的职责)⇒ 两条用例各钉各的,不会互相污染。
	now := time.Now()
	l, err := gateway.NewLimiter(cfg, func() time.Time { return now })
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	for i := 0; i < gateway.MaxImages; i++ {
		if ok, _ := l.Allow("k", 1); !ok {
			t.Fatalf("Unlimited 的限流器第 %d 次就拒了", i+1)
		}
	}
}

// T52.19(端到端)—— 真主控 + 真 agent + 真 buildServer:
// 改规则文件 ⇒ **节点的并发数与限流规则真的变了**(不用重启)。
//
// ⚠️ **不许 mock 掉回调** —— ApplyConfig 里调的是真的 `applyControlConfig`,
// 整条链路(主控 → agent → 回调 → 限流器/加载器)都是真的。
func TestControlPlaneAppliesConfigHot(t *testing.T) {
	ts := newTestStores(t)
	o := testOptions(ts)

	parts, err := buildServer(o, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("装配网关: %v", err)
	}
	defer parts.Close()
	// ⚠️ **倍数不是导出常量** ⇒ 只用**比例**断言,不要写死倍数。
	baseTarget := parts.Loader.Target()

	// ① 第一份规则文件:并发 4、每调用方桶容量 10。
	rules := filepath.Join(t.TempDir(), "rules.json")
	writeControlRules(t, rules, `{"concurrency":4,"rate":0.001,"burst":10,"global_rate":0.001,"global_burst":50}`)

	cs := master.NewConfigStore(rules)
	if _, err := cs.Reload(); err != nil {
		t.Fatalf("主控读规则文件: %v", err)
	}
	reg, err := master.New(master.Options{HeartbeatInterval: 10 * time.Millisecond})
	if err != nil {
		t.Fatalf("造节点目录: %v", err)
	}
	// ⚠️ **心跳间隔给 10ms** ⇒ 主控回的 `heartbeat_interval_seconds` 是 0
	// ⇒ agent 沿用它自己的本地间隔(毫秒级)⇒ 用例不用干等一个心跳周期。
	msrv := httptest.NewServer(master.NewServer(reg,
		map[string]string{controlNodeIDPlaceholder: controlSecretPlaceholder},
		master.WithConfigStore(cs)).Handler())
	defer msrv.Close()

	// ⚠️ **错误不许丢掉** —— agent 的错误走这个通道,用例失败时能看到原因。
	agentErrs := make(chan error, 64)
	a, err := agent.New(agent.Config{
		MasterURL:         msrv.URL,
		NodeID:            controlNodeIDPlaceholder,
		Secret:            controlSecretPlaceholder,
		Addr:              "127.0.0.1:0",
		HeartbeatInterval: 10 * time.Millisecond,
		ApplyConfig: func(c control.NodeConfig) error {
			// ⚠️ **走真的 applyControlConfig** —— 不许绕过它自己改字段。
			return applyControlConfig(parts, c)
		},
		OnError: func(err error) {
			select {
			case agentErrs <- err:
			default:
			}
		},
	})
	if err != nil {
		t.Fatalf("造 agent: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = a.Run(ctx) }()

	// ⚠️ **每次探测都用新 key** —— 同一个 key 的桶是接着上次算的。
	probeSeq := 0
	probeKey := func() string {
		probeSeq++
		return fmt.Sprintf("probe-%d", probeSeq)
	}

	// ② **有界等待**第一份配置的**限流规则**生效:桶容量 10 ⇒ 代价 15 的请求被拒。
	//
	// ⚠️ **先等限流、再等并发** —— 这样两条断言与「先改并发还是先改限流」的顺序无关
	// (顺序反了也只是观察到的先后不同,不会误红)。
	waitUntil(t, 30*time.Second, "第一份配置的限流规则生效", func() bool {
		return !limiterAllowsCost(parts.Limiter, probeKey(), 15)
	})
	// ③ 并发数从 8 变成 4 ⇒ Target() 减半。
	waitUntil(t, 30*time.Second, "第一份配置的并发数生效(减半)", func() bool {
		return parts.Loader.Target()*2 == baseTarget
	})
	// ④ 限流规则也生效了:桶容量 10 ⇒ 抽干之后第 11 次被拒。
	assertBurst(t, parts.Limiter, "k1", 10)

	// ⑤ 改规则文件 ⇒ 主控**直接重读**(不等定时器)⇒ 版本 +1。
	writeControlRules(t, rules, `{"concurrency":16,"rate":0.001,"burst":20,"global_rate":0.001,"global_burst":50}`)
	changed, err := cs.Reload()
	if err != nil {
		t.Fatalf("主控重读规则文件: %v", err)
	}
	if !changed {
		t.Fatal("规则文件改了却没变更")
	}

	// ⑥ **有界等待**第二份配置的**限流规则**生效:桶容量 20 ⇒ 代价 15 的请求放行。
	waitUntil(t, 30*time.Second, "第二份配置的限流规则生效", func() bool {
		return limiterAllowsCost(parts.Limiter, probeKey(), 15)
	})
	// ⑦ 并发数从 4 变成 16 ⇒ Target() 相对基准翻倍。
	waitUntil(t, 30*time.Second, "第二份配置的并发数生效(翻倍)", func() bool {
		return parts.Loader.Target() == baseTarget*2
	})
	// ⑧ 限流规则也变了:桶容量从 10 变成 20 ⇒ 换个 key 能连放行 20 次。
	assertBurst(t, parts.Limiter, "k2", 20)

	// ⑨ agent 不该报过错。
	select {
	case e := <-agentErrs:
		t.Fatalf("agent 报了错: %v", e)
	default:
	}
}

// T52.20 —— 不给 `-control-master` ⇒ 行为与从前完全一致(不注册、限流规则不变)。
//
// ⚠️ **这条钉的是「控制面是可选的」** —— 没接主控时网关不许偷偷去联系谁,
// 也不许有任何配置下发。
func TestGatewayWithoutControlMasterBehavesAsBefore(t *testing.T) {
	useFakeClient(t)
	useFakeWorkerDeps(t)
	ts := newTestStores(t)

	// ⚠️ **主控侧记访问次数** —— 一次都不该有。
	var hits atomic.Int64
	msrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer msrv.Close()

	// ① 开关本身:给了就有,不给就没有。
	withMaster := parseOptions(t, ts, "-control-master="+msrv.URL)
	if withMaster.controlMaster != msrv.URL {
		t.Fatalf("给了 -control-master 却没读到,得到 %q", withMaster.controlMaster)
	}
	o := parseOptions(t, ts,
		"-addr=127.0.0.1:0",
		"-control-secret="+controlSecretPlaceholder,
		"-control-node-id="+controlNodeIDPlaceholder)
	if o.controlMaster != "" {
		t.Fatalf("没给 -control-master 时 controlMaster = %q,想要空", o.controlMaster)
	}

	// ② 网关照常起来(带一个号与一个令牌,好发真请求)。
	insertAccount(t, ts.accounts, "ops@example.invalid", pool.StatusFresh)
	_, validSecret := createToken(t, ts.tokens, "有效令牌")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out syncBuffer
	done := make(chan error, 1)
	go func() { done <- runServe(ctx, o, io.Discard, &out) }()
	addr := waitForAddr(t, &out)

	// ③ **行为与从前一致** —— 请求照常成功。
	code, body := postImageAt(t, addr, "Bearer "+validSecret, `{"prompt":"一只猫"}`)
	if code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200;正文: %s", code, body)
	}

	// ④ **主控一次都不该被访问**(有界观察窗口)。
	observeQuiet(t, 500*time.Millisecond, "没接主控时却联系了主控", func() bool {
		return hits.Load() > 0
	})

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("退出出错: %v;stderr: %s", err, out.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("没在超时内退出;stderr: %s", out.String())
	}
}

// T52.21 —— 节点注册密钥**一个字都不许**进错误文本、日志、metrics。
func TestControlSecretNeverLeaks(t *testing.T) {
	useFakeWorkerDeps(t)
	ts := newTestStores(t)

	var mu sync.Mutex
	var bodies []string
	// ⚠️ **主控一律拒绝** —— 逼节点走错误路径(错误文本最容易漏密钥)。
	msrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(raw))
		mu.Unlock()
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer msrv.Close()

	// ① agent 的**错误文本**里不许有密钥。
	a, err := agent.New(agent.Config{
		MasterURL:         msrv.URL,
		NodeID:            controlNodeIDPlaceholder,
		Secret:            controlSecretPlaceholder,
		HeartbeatInterval: 10 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("造 agent: %v", err)
	}
	if err := a.Register(context.Background()); err == nil {
		t.Fatal("主控拒了却没报错")
	} else if strings.Contains(err.Error(), controlSecretPlaceholder) {
		t.Fatalf("错误文本里漏了注册密钥: %v", err)
	}

	// ② **请求体(metrics 在里头)**里不许有密钥 —— 密钥只该在请求头里。
	mu.Lock()
	got := strings.Join(bodies, "\n")
	mu.Unlock()
	if strings.Contains(got, controlSecretPlaceholder) {
		t.Fatalf("请求体里漏了注册密钥: %s", got)
	}

	// ③ 网关的**日志**里不许有密钥。
	o := parseOptions(t, ts,
		"-addr=127.0.0.1:0",
		"-control-master="+msrv.URL,
		"-control-secret="+controlSecretPlaceholder,
		"-control-node-id="+controlNodeIDPlaceholder)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out syncBuffer
	done := make(chan error, 1)
	go func() { done <- runServe(ctx, o, io.Discard, &out) }()
	waitForAddr(t, &out)

	// 等 agent 报出第一次错误(主控拒了它)。
	waitUntil(t, 30*time.Second, "控制面报错", func() bool {
		return strings.Contains(out.String(), "控制面:")
	})
	if strings.Contains(out.String(), controlSecretPlaceholder) {
		t.Fatalf("日志里漏了注册密钥: %s", out.String())
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("退出出错: %v;stderr: %s", err, out.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("没在超时内退出;stderr: %s", out.String())
	}
	if strings.Contains(out.String(), controlSecretPlaceholder) {
		t.Fatalf("日志里漏了注册密钥: %s", out.String())
	}
}

// T52.22 —— 下发的限流规则被拒(桶容量 < MaxImages)⇒ **整份配置不生效**
// ⇒ **并发数也不许变**(不许半改半留)。
func TestRejectedLimitRuleLeavesWholeConfigUnapplied(t *testing.T) {
	ts := newTestStores(t)
	o := testOptions(ts)
	parts, err := buildServer(o, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("装配网关: %v", err)
	}
	defer parts.Close()

	// ① 先应用一份**合法**的配置(限流 + 并发都改)。
	if err := applyControlConfig(parts, control.NodeConfig{
		Concurrency: 16,
		Rate:        0.001,
		Burst:       10,
	}); err != nil {
		t.Fatalf("应用合法配置: %v", err)
	}
	before := parts.Loader.Target()

	// ② 再应用一份**非法**的:桶容量 1 < MaxImages ⇒ 限流规则被拒。
	err = applyControlConfig(parts, control.NodeConfig{
		Concurrency: 32,
		Rate:        0.001,
		Burst:       1,
	})
	if err == nil {
		t.Fatalf("桶容量 < MaxImages 的限流规则应当被拒")
	}
	// ③ **并发数一个字节都不许改** —— 不许半改半留。
	if got := parts.Loader.Target(); got != before {
		t.Fatalf("限流规则被拒时并发数也变了(%d -> %d)⇒ 半改半留", before, got)
	}
	// ④ 限流规则也还是上一份(桶容量 10 ⇒ 第 11 次被拒)。
	assertBurst(t, parts.Limiter, "k", 10)
}

// T52.26 —— **生产接线**真的改了并发数**和**限流规则。
//
// ⚠️ **必须用 controlAgentConfig 造出来的那个 agent.Config** ——
// 那才是生产接线真正会用的回调(回调体不许在 runServe 里另写一份)。
//
// ⚠️ **上一轮的 T52.19 测的是自建 agent** ⇒ 把生产回调体改成 `return nil`
// (网关再也不应用下发的配置)它照样全绿 ⇒ **这个洞由本条堵上**。
func TestControlAgentConfigAppliesConcurrencyAndLimits(t *testing.T) {
	ts := newTestStores(t)
	o := testOptions(ts)
	logger := log.New(io.Discard, "", 0)

	parts, err := buildServer(o, logger)
	if err != nil {
		t.Fatalf("装配网关: %v", err)
	}
	defer parts.Close()
	// ⚠️ **倍数不是导出常量** ⇒ 只用**比例**断言,不要写死倍数。
	baseTarget := parts.Loader.Target()

	cfg := controlAgentConfig(parts, logger, o)
	if cfg.ApplyConfig == nil {
		t.Fatal("生产接线必须带 ApplyConfig 回调")
	}
	// ⚠️ **GlobalBurst 必须 >= gateway.MaxImages(10)** —— 否则 SetConfig 会被拒
	// (validate() 的要求)⇒ 用例会红在错误的地方。
	if err := cfg.ApplyConfig(control.NodeConfig{
		Concurrency: 4, Rate: 2, Burst: 10, GlobalRate: 5, GlobalBurst: 50,
	}); err != nil {
		t.Fatalf("应用配置: %v", err)
	}

	// ① **并发数真的变了** —— 并发 8 → 4 ⇒ Target() 减半。
	if got := parts.Loader.Target(); got*2 != baseTarget {
		t.Fatalf("并发数没变: Target() = %d,想要 %d(基准 %d 的一半)", got, baseTarget/2, baseTarget)
	}
	// ② **限流规则真的变了** —— 现在会限流了:桶容量 10 ⇒ 抽干之后第 11 次被拒。
	assertBurst(t, parts.Limiter, "k", 10)
}

// T52.27 —— 启动时(不给任何速率)**不限流**。
//
// ⚠️ **这条钉的是 buildServer 里那一行** ——
// `Unlimited: o.rate <= 0 && o.globalRate <= 0` 是「没给速率 ⇒ 行为与从前完全一致」
// 这条承诺的**唯一实现点** ⇒ 判定写反 ⇒ 启动时装一个有限流限流器(每调用方 1.0 张/秒)
// ⇒ 产品行为从「不限流」变成「默默限速」。
//
// ⚠️ **为什么是 11 次**:每调用方的桶容量是 `DefaultPerKeyBurst` = `gateway.MaxImages` = 10
// ⇒ 有限流时第 11 次必被拒 ⇒ 「Unlimited 判定恒 false」这个变异必定打红本条。
func TestGatewayStartsUnlimited(t *testing.T) {
	ts := newTestStores(t)
	// ⚠️ **testOptions 不给任何速率**(rate=0、global_rate=0)⇒ 装的是 Unlimited 的限流器。
	o := testOptions(ts)

	parts, err := buildServer(o, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("装配网关: %v", err)
	}
	defer parts.Close()
	// ⚠️ **限流器必须「已装」** —— 「已装、但不限流」才谈得上「主控后来下发一条也能热装上」。
	if parts.Limiter == nil {
		t.Fatal("buildServer 必须装限流器")
	}

	// ⚠️ **同一个 key 连发 11 次** —— 全都该放行。
	// (这里要的是「全部放行」,**不是** assertBurst 那种「第 N+1 次被拒」。)
	for i := 0; i < 11; i++ {
		if ok, _ := parts.Limiter.Allow("k", 1); !ok {
			t.Fatalf("启动时不限流 ⇒ 第 %d 次应当放行", i+1)
		}
	}
}

// ─── P5-3 Task 5:三个 DSN 开关的接线(T53.22 ~ T53.25)───────────────
//
// ⚠️ **本组用例全部离线** —— 一个真实域名都不碰:
//
//	唯一的网络目标是 127.0.0.1:1(连不上)⇒ 用来证明「不许悄悄退回 SQLite」。
//
// ⚠️ **凭据一律占位** —— DSN 里的口令是 `placeholder-secret-pw`(假值),
//
//	邮箱是 `xxx@example.invalid`,token 是 `test-access-token`。

// badDSN 是一个**指向不可达地址**的 DSN。
//
// ⚠️ **端口 1 保证连不上** ⇒ 三个 open*Store 都必须报错。
// ⚠️ **口令是占位值** —— `placeholder-secret-pw` 一个字都不是真口令。
const badDSN = "postgres://u:placeholder-secret-pw@127.0.0.1:1/nonexistent?sslmode=disable"

// pgDSNOrSkip 取测试用 Postgres 的 DSN;没设就跳过。
//
// ⚠️ **判据照抄 Task 3 / Task 4 的套件** —— 环境变量 `GOPTRGTRY_TEST_PG_DSN`。
func pgDSNOrSkip(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("GOPTRGTRY_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("GOPTRGTRY_TEST_PG_DSN 没设 ⇒ 跳过需要 Postgres 的用例")
	}
	return dsn
}

// TestOpenStoresUseSQLiteWhenDSNEmpty —— T53.22:
//
//	三个 DSN 开关都不给 ⇒ open*Store 走 SQLite。
//
// ⚠️ **不许只断言类型** —— 「行为与今天一字不差」还得**真的能用**:
//
//	账号库插一个号再读回来 / 令牌库造一个令牌再按哈希读回来 / 用量库落一条再汇总。
func TestOpenStoresUseSQLiteWhenDSNEmpty(t *testing.T) {
	ts := newTestStores(t)
	ctx := context.Background()

	// ① 账号库
	poolSt, err := openPoolStore(ts.accounts, "")
	if err != nil {
		t.Fatalf("打开账号库: %v", err)
	}
	defer func() { _ = poolSt.Close() }()
	if _, ok := poolSt.(*poolsqlite.Store); !ok {
		t.Fatalf("账号库实现 = %T,想要 *poolsqlite.Store(DSN 留空 ⇒ 必须走 SQLite)", poolSt)
	}
	accID := insertAccount(t, ts.accounts, "t5322@example.invalid", pool.StatusFresh)
	acc, err := poolSt.GetAccount(ctx, accID)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Email != "t5322@example.invalid" {
		t.Errorf("账号邮箱 = %q,想要 %q", acc.Email, "t5322@example.invalid")
	}
	if acc.Status != pool.StatusFresh {
		t.Errorf("账号 status = %q,想要 %q", acc.Status, pool.StatusFresh)
	}

	// ② 令牌库
	tokenSt, err := openTokenStore(ts.tokens, "")
	if err != nil {
		t.Fatalf("打开令牌库: %v", err)
	}
	defer func() { _ = tokenSt.Close() }()
	if _, ok := tokenSt.(*token.SQLiteStore); !ok {
		t.Fatalf("令牌库实现 = %T,想要 *token.SQLiteStore(DSN 留空 ⇒ 必须走 SQLite)", tokenSt)
	}
	svc, err := token.NewService(tokenSt, time.Now)
	if err != nil {
		t.Fatalf("造令牌服务: %v", err)
	}
	tok, secret, err := svc.Create(ctx, "t5322")
	if err != nil {
		t.Fatalf("创建令牌: %v", err)
	}
	got, err := tokenSt.GetByHash(ctx, token.HashSecret(secret))
	if err != nil {
		t.Fatalf("GetByHash: %v", err)
	}
	if got.ID != tok.ID {
		t.Errorf("读回的令牌 id = %q,想要 %q", got.ID, tok.ID)
	}

	// ③ 用量库
	usageSt, err := openUsageStore(ts.usage, "")
	if err != nil {
		t.Fatalf("打开用量库: %v", err)
	}
	defer func() { _ = usageSt.Close() }()
	if _, ok := usageSt.(*usage.SQLiteStore); !ok {
		t.Fatalf("用量库实现 = %T,想要 *usage.SQLiteStore(DSN 留空 ⇒ 必须走 SQLite)", usageSt)
	}
	if err := usageSt.Record(ctx, usage.Event{
		At:      time.Now(),
		Subject: "t5322",
		Images:  2,
		OK:      true,
	}); err != nil {
		t.Fatalf("落用量: %v", err)
	}
	sum, err := usageSt.Summary(ctx, "t5322")
	if err != nil {
		t.Fatalf("汇总用量: %v", err)
	}
	if sum.Requests != 1 {
		t.Errorf("requests = %d,想要 1", sum.Requests)
	}
	if sum.Images != 2 {
		t.Errorf("images = %d,想要 2", sum.Images)
	}
}

// TestOpenStoresFailWhenDSNNonEmpty —— T53.23 ①:
//
//	DSN 非空 ⇒ **必须报错,不许悄悄退回 SQLite**。
//
// ⚠️ **这是本轮最有牙的一半** —— 「悄悄退回 SQLite」意味着两个节点
//
//	以为自己在共用一个库、其实各写各的 ⇒ 跨节点保证整个失效,而**没有任何报错**。
//
// ⚠️ **不许依赖「连不上」的具体错误文案** —— 不同驱动的文案不一样 ⇒ 只断言「有错」。
func TestOpenStoresFailWhenDSNNonEmpty(t *testing.T) {
	ts := newTestStores(t)

	poolSt, err := openPoolStore(ts.accounts, badDSN)
	if err == nil {
		if poolSt != nil {
			_ = poolSt.Close()
		}
		t.Fatal("账号库: DSN 非空却没报错 —— 不许悄悄退回 SQLite")
	}
	if poolSt != nil {
		t.Fatalf("账号库: DSN 非空却返回了实现 %T —— 不许悄悄退回 SQLite", poolSt)
	}

	tokenSt, err := openTokenStore(ts.tokens, badDSN)
	if err == nil {
		if tokenSt != nil {
			_ = tokenSt.Close()
		}
		t.Fatal("令牌库: DSN 非空却没报错 —— 不许悄悄退回 SQLite")
	}
	if tokenSt != nil {
		t.Fatalf("令牌库: DSN 非空却返回了实现 %T —— 不许悄悄退回 SQLite", tokenSt)
	}

	usageSt, err := openUsageStore(ts.usage, badDSN)
	if err == nil {
		if usageSt != nil {
			_ = usageSt.Close()
		}
		t.Fatal("用量库: DSN 非空却没报错 —— 不许悄悄退回 SQLite")
	}
	if usageSt != nil {
		t.Fatalf("用量库: DSN 非空却返回了实现 %T —— 不许悄悄退回 SQLite", usageSt)
	}
}

// TestOpenStoresUsePostgresWhenDSNSet —— T53.23 ②:
//
//	DSN 非空 ⇒ 返回的**真的是** Postgres 实现,且**真的能用**。
//
// ⚠️ **没有 Postgres 就跳过** —— 判据照抄 Task 3 / Task 4 的套件。
func TestOpenStoresUsePostgresWhenDSNSet(t *testing.T) {
	dsn := pgDSNOrSkip(t)
	ts := newTestStores(t)
	ctx := context.Background()

	poolSt, err := openPoolStore(ts.accounts, dsn)
	if err != nil {
		t.Fatalf("打开账号库(Postgres): %v", err)
	}
	defer func() { _ = poolSt.Close() }()
	if _, ok := poolSt.(*poolpostgres.Store); !ok {
		t.Fatalf("账号库实现 = %T,想要 *poolpostgres.Store(DSN 非空 ⇒ 必须走 Postgres)", poolSt)
	}
	// ⚠️ **邮箱与设备 id 每次运行都必须唯一** ——
	//   Postgres 是**持久**的 ⇒ 固定邮箱第二次跑就撞 `accounts.email` 的 UNIQUE 约束
	//   ⇒ 直接 fatal ⇒ **假红**(账号表的 `email` 与 `device_id` 都是 UNIQUE)。
	uniq := fmt.Sprintf("%d", time.Now().UnixNano())
	email := "t5323-" + uniq + "@example.invalid"
	deviceID := "test-device-id-t5323-" + uniq
	// ⚠️ **真的插一个账号再读回来** —— 只断言类型是「有牙不足」。
	accID, err := poolSt.InsertAccount(ctx, pool.Account{
		Email:         email,
		AccessToken:   "test-access-token",
		RefreshToken:  "test-refresh-token",
		Status:        pool.StatusFresh,
		FingerprintID: browserfp.Templates()[0].ID,
		DeviceID:      deviceID,
	})
	if err != nil {
		t.Fatalf("插入账号(Postgres): %v", err)
	}
	acc, err := poolSt.GetAccount(ctx, accID)
	if err != nil {
		t.Fatalf("GetAccount(Postgres): %v", err)
	}
	if acc.Email != email {
		t.Errorf("账号邮箱 = %q,想要 %q", acc.Email, email)
	}

	tokenSt, err := openTokenStore(ts.tokens, dsn)
	if err != nil {
		t.Fatalf("打开令牌库(Postgres): %v", err)
	}
	defer func() { _ = tokenSt.Close() }()
	if _, ok := tokenSt.(*token.PostgresStore); !ok {
		t.Fatalf("令牌库实现 = %T,想要 *token.PostgresStore(DSN 非空 ⇒ 必须走 Postgres)", tokenSt)
	}

	usageSt, err := openUsageStore(ts.usage, dsn)
	if err != nil {
		t.Fatalf("打开用量库(Postgres): %v", err)
	}
	defer func() { _ = usageSt.Close() }()
	if _, ok := usageSt.(*usage.PostgresStore); !ok {
		t.Fatalf("用量库实现 = %T,想要 *usage.PostgresStore(DSN 非空 ⇒ 必须走 Postgres)", usageSt)
	}
}

// TestOpenStoreErrorsNeverLeakDSNOrPassword —— T53.24:
//
//	DSN / 口令**一个字都不许**进错误文本与日志。
//
// ⚠️ **这是本轮最有价值的一条** —— 它**离线**就能跑,且**真的**能抓住泄漏:
//
//	DSN 里带着口令 ⇒ 一旦原文进了错误文本,这条错误就会顺着日志、告警、工单流出去。
//
// ⚠️ **但原始信息不许被抹光** —— 错误文本里**要**还看得出是「哪个库」出了事。
func TestOpenStoreErrorsNeverLeakDSNOrPassword(t *testing.T) {
	ts := newTestStores(t)

	cases := []struct {
		name   string
		marker string
		open   func() error
	}{
		{
			name:   "账号库",
			marker: "账号库",
			open:   func() error { _, err := openPoolStore(ts.accounts, badDSN); return err },
		},
		{
			name:   "令牌库",
			marker: "令牌库",
			open:   func() error { _, err := openTokenStore(ts.tokens, badDSN); return err },
		},
		{
			name:   "用量库",
			marker: "用量库",
			open:   func() error { _, err := openUsageStore(ts.usage, badDSN); return err },
		},
	}
	for _, tc := range cases {
		err := tc.open()
		if err == nil {
			t.Fatalf("%s: DSN 非空却没报错", tc.name)
		}
		msg := err.Error()
		// ① 口令一个字都不许出现。
		if strings.Contains(msg, "placeholder-secret-pw") {
			t.Errorf("%s: 错误文本里有口令: %q", tc.name, msg)
		}
		// ② DSN 原文一个字都不许出现。
		if strings.Contains(msg, badDSN) {
			t.Errorf("%s: 错误文本里有 DSN 原文: %q", tc.name, msg)
		}
		// ③ 原始信息不许被抹光 —— 要看得出是「哪个库」出了事。
		if !strings.Contains(msg, tc.marker) {
			t.Errorf("%s: 错误文本里看不出是哪个库(想要含 %q): %q", tc.name, tc.marker, msg)
		}
	}

	// ⚠️ **日志也要过一遍** —— 走**真的进程入口**(exitCode)起一次 serve,
	//
	//	把 stderr 收进 buffer ⇒ 断言里面**没有**口令、**没有** DSN 原文。
	//
	// ⚠️ **必须走 exitCode 而不是 run()** —— exitCode 会把启动失败的错误**打到 stderr**
	//
	//	(`error: …`)⇒ 那才是 DSN 真正会漏出去的地方;
	//	run() 只是把错误**返回**给调用方,一个字都不写进 stderr ⇒ 查不出泄漏。
	useFakeWorkerDeps(t)
	logCases := []struct {
		name string
		flag string
	}{
		{"账号库", "-accounts-dsn="},
		{"令牌库", "-tokens-dsn="},
		{"用量库", "-usage-dsn="},
	}
	for _, tc := range logCases {
		dir := t.TempDir()
		args := []string{"serve",
			"-addr=127.0.0.1:0",
			"-accounts-db=" + filepath.Join(dir, "accounts.db"),
			"-tokens-db=" + filepath.Join(dir, "tokens.db"),
			"-usage-db=" + filepath.Join(dir, "usage.db"),
			tc.flag + badDSN,
		}
		var buf syncBuffer
		done := make(chan int, 1)
		go func() { done <- exitCode(args, &buf) }()
		select {
		case code := <-done:
			if code == 0 {
				t.Fatalf("%s: DSN 非空却启动成功(日志检查)", tc.name)
			}
		case <-time.After(20 * time.Second):
			// ⚠️ **兜底** —— 万一 DSN 居然连上了,serve 会真的监听 ⇒ 20 秒后自己收工。
			t.Fatalf("%s: 启动没在超时内返回(DSN 居然连上了?)", tc.name)
		}
		out := buf.String()
		if strings.Contains(out, "placeholder-secret-pw") {
			t.Errorf("%s: 日志里有口令: %q", tc.name, out)
		}
		if strings.Contains(out, badDSN) {
			t.Errorf("%s: 日志里有 DSN 原文: %q", tc.name, out)
		}
	}
}

// TestConfigFileWithoutDashNeverLeaksDSNPassword —— T53.37:
//
//	配置文件里写一行**不带 `-`** 的 DSN 开关(运维最常犯的错)
//
// ⇒ 这一行被回显进错误文本 ⇒ **口令一路走到 stderr** ⇒ 进日志/告警/工单。
//
// ⚠️ **为什么这条是端到端的** —— 单元层(cliconf)证明的是「解析器不吐口令」;
//
//	这一条证明的是**整条链**:配置文件 → 解析报错 → `exitCode` 打到 stderr。
//
// ⚠️ **探针只断言「真实值不出现」** —— 不去断言「`[口令已隐藏]` 出现没出现」
// (那种断言恒真,测不出东西)。
func TestConfigFileWithoutDashNeverLeaksDSNPassword(t *testing.T) {
	const secret = "placeholder-secret-pw"
	conf := filepath.Join(t.TempDir(), "gateway.conf")
	content := "accounts-dsn=postgres://u:" + secret + "@127.0.0.1:1/db?sslmode=disable\n"
	if err := os.WriteFile(conf, []byte(content), 0o600); err != nil {
		t.Fatalf("写配置文件: %v", err)
	}
	var buf syncBuffer
	code := exitCode([]string{"-config", conf, "serve"}, &buf)
	// ⚠️ **非 0 退出码** —— 证明「确实走到了报错那条路」(不是「配置文件被忽略了」)。
	if code == 0 {
		t.Fatal("配置文件里有非法行却启动成功")
	}
	out := buf.String()
	if strings.Contains(out, secret) {
		t.Errorf("stderr 里有口令: %q", out)
	}
}

// acquireOnly 领用「**就这一个号**」。
//
// ⚠️ **为什么单独抽出来** —— T53.25(Postgres)与它的**离线镜像**
// (TestSchedulerRestrictPicksOnlyTheNamedAccount,SQLite)必须**用同一处**「点名」逻辑
// ⇒ 「点名这一步是不是有牙」可以用**一条离线用例**证明
// ⇒ 不必等到有 Postgres 的机器上才知道这一步被拿掉了。
//
// ⚠️ **点名 = `Acquire` 的第二个参数** —— `internal/pool/lease.go` 的 pickCandidates
// 与 `internal/pool/loader.go` 的 restricted 分支都认它(allow 列表)。
func acquireOnly(ctx context.Context, sch *pool.Scheduler, accID int64) (pool.Lease, error) {
	return sch.Acquire(ctx, []int64{accID})
}

// TestSchedulerRestrictPicksOnlyTheNamedAccount —— T53.38(**离线镜像**):
//
//	「点名要哪个号 ⇒ 就只领那一个号」—— 这正是 T53.25 依赖的语义。
//
// ⚠️ **为什么要有这条离线镜像** —— T53.25 需要 Postgres ⇒ 本机是 SKIP
// ⇒ 它的「有牙」在离线环境里**验不了** ⇒ 用这条 SQLite 版的把同一件事钉住。
//
// ⚠️ **探针怎么设计才有牙** —— 号 B 的 used_count 更少
// ⇒ **不点名**时调度器会挑「最少使用」的 B
// ⇒ 点名 A 就必须拿到 A ⇒ **去掉「点名」这一步 ⇒ 本条变红**。
//
// ⚠️ **本条不碰 Postgres** —— 用的是 t.TempDir() 里的真 SQLite ⇒ 离线、全绿。
func TestSchedulerRestrictPicksOnlyTheNamedAccount(t *testing.T) {
	ts := newTestStores(t)
	ctx := context.Background()
	st, err := openPoolStore(ts.accounts, "")
	if err != nil {
		t.Fatalf("打开账号库: %v", err)
	}
	defer func() { _ = st.Close() }()

	// 两个 fresh 号。
	aID := insertAccount(t, ts.accounts, "t5338-a@example.invalid", pool.StatusFresh)
	bID := insertAccount(t, ts.accounts, "t5338-b@example.invalid", pool.StatusFresh)
	// ⚠️ **让 A 比 B 更「被用过」** —— 排序规则是「最少使用优先」
	// ⇒ 不点名时调度器会挑 B ⇒ 点名才是有意义的。
	if err := st.IncrementUsed(ctx, aID); err != nil {
		t.Fatalf("记一次使用: %v", err)
	}

	sched := pool.NewScheduler(st, pool.SchedulerOptions{})
	lease, err := acquireOnly(ctx, sched, aID)
	if err != nil {
		t.Fatalf("点名取号: %v", err)
	}
	if lease.Account.ID != aID {
		t.Errorf("领到的账号 id = %d,想要 %d(点名了就只许领那一个;不点名会挑最少使用的 %d)", lease.Account.ID, aID, bID)
	}
}

// TestTwoSchedulersShareOnePostgresAccount —— T53.25:
//
//	两个调度器共用一个 Postgres ⇒ 同一个号不会被两个节点同时领走。
//
// ⚠️ **没有 Postgres 就跳过** —— 判据照抄 Task 3 / Task 4 的套件。
// ⚠️ **两个独立的 Store** —— 两个连接,不许共用一个 Store(那就不是「两个节点」了)。
// ⚠️ **用 channel 做同步点** —— 不许用 time.Sleep 撞运气。
func TestTwoSchedulersShareOnePostgresAccount(t *testing.T) {
	dsn := pgDSNOrSkip(t)
	ctx := context.Background()

	st1, err := poolpostgres.Open(dsn)
	if err != nil {
		t.Fatalf("打开账号库(节点一): %v", err)
	}
	defer func() { _ = st1.Close() }()
	st2, err := poolpostgres.Open(dsn)
	if err != nil {
		t.Fatalf("打开账号库(节点二): %v", err)
	}
	defer func() { _ = st2.Close() }()

	// ⚠️ **邮箱与设备 id 每次运行都必须唯一** ——
	//   Postgres 是**持久**的 ⇒ 固定邮箱第二次跑就撞 UNIQUE 约束 ⇒ **假红**。
	uniq := fmt.Sprintf("%d", time.Now().UnixNano())
	email := "t5325-" + uniq + "@example.invalid"
	deviceID := "test-device-id-t5325-" + uniq
	accID, err := st1.InsertAccount(ctx, pool.Account{
		Email:         email,
		AccessToken:   "test-access-token",
		RefreshToken:  "test-refresh-token",
		Status:        pool.StatusFresh,
		FingerprintID: browserfp.Templates()[0].ID,
		DeviceID:      deviceID,
	})
	if err != nil {
		t.Fatalf("插入账号: %v", err)
	}
	if accID <= 0 {
		t.Fatalf("插入账号返回的 id = %d,想要 > 0", accID)
	}

	// ⚠️ **两个节点各有自己的加载器** —— 模拟两个进程,别共用一个。
	//   （生产接线里 `buildServer` 给每个进程装一个 `pool.Loader`。）
	s1 := pool.NewScheduler(st1, pool.SchedulerOptions{
		Candidates: pool.NewLoader(pool.LoaderOptions{Concurrency: 1}),
	})
	s2 := pool.NewScheduler(st2, pool.SchedulerOptions{
		Candidates: pool.NewLoader(pool.LoaderOptions{Concurrency: 1}),
	})

	// ⚠️ **给两个调度器都点名「就这一个号」** ——
	//   `Acquire(ctx, candidates)` 的第二个参数就是**候选 id 列表**(restrict),
	//   `internal/pool/lease.go` 的 pickCandidates 与 `internal/pool/loader.go`
	//   的 restricted 分支都认它。
	//
	//   ⚠️ **为什么必须点名** —— 不点名(= 传 nil)时,`pickCandidates` 会列出
	//   **全库**的 fresh 号 ⇒ 「全库只有一个 fresh 号」这个前提在
	//   **持久库 / 共享库**上**不成立**(本轮之前跑过的用例留下的 fresh 号还在)
	//   ⇒ 两个调度器各领走**不同的**号 ⇒ 「恰好一个」变成「两个」⇒ **确定性假红**。
	//   ⇒ 点名之后,断言**只考这一个号**,与库里有多少残留号无关。
	//
	// ⚠️ **点名那一步走 `acquireOnly`** —— 与它的离线镜像共用同一处逻辑
	// ⇒ 「点名有没有牙」在离线环境里就验得了(见 TestSchedulerRestrictPicksOnlyTheNamedAccount)。

	type outcome struct {
		lease pool.Lease
		err   error
	}
	start := make(chan struct{})
	out := make(chan outcome, 2)
	var wg sync.WaitGroup
	for _, sch := range []*pool.Scheduler{s1, s2} {
		wg.Add(1)
		go func(sch *pool.Scheduler) {
			defer wg.Done()
			<-start
			l, err := acquireOnly(context.Background(), sch, accID)
			out <- outcome{lease: l, err: err}
		}(sch)
	}
	close(start)
	wg.Wait()
	close(out)

	acquired := 0
	noAccount := 0
	for r := range out {
		switch {
		case r.err == nil:
			acquired++
			// ⚠️ **领到的必须是「我们点名的那一个号」** ——
			//   断言收紧:不只是「恰好一个」,还要「就是那个号」。
			if r.lease.Account.ID != accID {
				t.Errorf("领到的账号 id = %d,想要 %d(两个调度器点名的是同一个号)", r.lease.Account.ID, accID)
			}
		case errors.Is(r.err, pool.ErrNoAvailableAccount):
			noAccount++
		default:
			t.Fatalf("Acquire 的错误 = %v,想要 nil 或 ErrNoAvailableAccount", r.err)
		}
	}
	// ⚠️ **断言「恰好一个」** —— 两个都拿到才是跨节点保证破了。
	if acquired != 1 {
		t.Errorf("拿到租约的调度器数 = %d,想要 1(两个节点不许同时领走同一个号)", acquired)
	}
	if noAccount != 1 {
		t.Errorf("拿到 ErrNoAvailableAccount 的调度器数 = %d,想要 1", noAccount)
	}
}

// TestWorkerReportsClaimedNotCandidate —— T53.36:
//
//	巡检日志的口径是「**认领**」不是「候选」(M676)。
//
// ⚠️ **不许把整行格式逐字断言** —— 只断这两个词。
func TestWorkerReportsClaimedNotCandidate(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New(&buf, "", 0)

	refreshReport(logger)(pool.RefreshSweepReport{Candidates: 3}, nil)
	out := buf.String()
	if !strings.Contains(out, "认领") {
		t.Errorf("续期巡检日志里没有「认领」: %q", out)
	}
	if strings.Contains(out, "候选") {
		t.Errorf("续期巡检日志里还有「候选」: %q", out)
	}

	buf.Reset()
	expiryReport(logger)(pool.ExpirySweepReport{Candidates: 3}, nil)
	out = buf.String()
	if !strings.Contains(out, "认领") {
		t.Errorf("到期扫描日志里没有「认领」: %q", out)
	}
	if strings.Contains(out, "候选") {
		t.Errorf("到期扫描日志里还有「候选」: %q", out)
	}
}
