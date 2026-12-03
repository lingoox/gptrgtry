package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/gateway"
	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/pool"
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
	h, _, closeAll, err := buildServer(o, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("装配网关: %v", err)
	}
	return h, closeAll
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

	if _, _, _, err := buildServer(o, log.New(io.Discard, "", 0)); err == nil {
		t.Fatal("按令牌判白名单但没开令牌鉴权时应当报错")
	}
}

// TestBuildServerRejectsUnknownWhitelistBy —— T48.10:给了别的判定主体 ⇒ 启动即报错。
func TestBuildServerRejectsUnknownWhitelistBy(t *testing.T) {
	ts := newTestStores(t)
	o := parseOptions(t, ts, "-whitelist=tok_0123456789abcdef", "-whitelist-by=by_vibes")

	if _, _, _, err := buildServer(o, log.New(io.Discard, "", 0)); err == nil {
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
