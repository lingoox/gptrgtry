package imgquota

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/pool"
)

// ⚠️ 本包的测试夹具有两个坑(不钉死就拿不到该有的红):
//
//  1. **账号的 session_id 必须与 device_id 不同** —— imgapi 在 SessionID 为空时
//     回落成 DeviceID(imgapi.go:108-111)。两者相同 ⇒ 「imgquota 不带 SessionID」
//     那条变异变不红。
//  2. **账号的 proxy_url 必须留空** —— imgapi.New 会把非空 Proxy 设成真代理,
//     请求发不到 httptest 假服务器 ⇒ 测试会以「连不上」失败,而不是断言失败。
//
// ⚠️ 全部离线:HTTP 一律走 httptest 假服务器,绝不访问 chatgpt.com。
// 凭据一律用占位值(test-access-token),测试里绝不出现真实邮箱/token。

// testAccount 造一个夹具账号。
func testAccount() pool.Account {
	return pool.Account{
		ID:            7,
		Email:         "quota-fixture@example.com",
		AccessToken:   "test-access-token",
		RefreshToken:  "test-refresh-token",
		Status:        pool.StatusFresh,
		FingerprintID: 1,
		DeviceID:      "device-under-test",
		// ⚠️ 必须与 DeviceID 不同(见文件头的说明)。
		SessionID: "session-under-test",
		// ⚠️ 必须留空(见文件头的说明)。
		ProxyURL: "",
	}
}

// newFixtureServer 起一个假服务器,把请求头收进返回的 channel。
func newFixtureServer(t *testing.T, body string) (*httptest.Server, <-chan http.Header) {
	t.Helper()
	hdrs := make(chan http.Header, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case hdrs <- r.Header.Clone():
		default:
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, hdrs
}

// ---- T2.16 ~ T2.19:ProbeQuota ----

// T2.16:读到 image_gen 的限额;ResetAt **带小数,原样保留**。
func TestProber_ReadsImageGenLimit(t *testing.T) {
	srv, _ := newFixtureServer(t, `{
  "limits_progress": [
    {"feature_name": "deep_research", "remaining": 5, "reset_after": "2026-12-31T05:42:33.504535+00:00"},
    {"feature_name": "image_gen", "remaining": 5, "reset_after": "2026-12-02T05:42:33.504559+00:00"}
  ]
}`)

	p := &Prober{BaseURL: srv.URL}
	q, err := p.ProbeQuota(context.Background(), testAccount())
	if err != nil {
		t.Fatalf("ProbeQuota: %v", err)
	}
	if q.Remaining == nil {
		t.Fatal("Remaining 是 nil,想要 5")
	}
	if *q.Remaining != 5 {
		t.Errorf("Remaining=%d,想要 5", *q.Remaining)
	}
	// ⚠️ fixture 里带小数(.504559 秒)—— 断言必须把它算进去,
	// 而且上游给的重置时刻**不能截断**(截到整秒会让调度侧提前放开额度)。
	want := time.Date(2026, 12, 2, 5, 42, 33, 504559000, time.UTC)
	if !q.ResetAt.Equal(want) {
		t.Errorf("ResetAt=%v,想要 %v(不能截断到整秒)", q.ResetAt, want)
	}
}

// T2.17:上游没报 image_gen 限额 ⇒ Remaining 是 nil(**不是 0**)。
//
// 0 的含义是「额度用完了」——把「没限额」写成 0 会把好号当成用完的号下架。
func TestProber_NoImageGenLimitYieldsUnknown(t *testing.T) {
	srv, _ := newFixtureServer(t, `{"limits_progress":[{"feature_name":"reason","remaining":20}]}`)

	p := &Prober{BaseURL: srv.URL}
	q, err := p.ProbeQuota(context.Background(), testAccount())
	if err != nil {
		t.Fatalf("ProbeQuota: %v", err)
	}
	if q.Remaining != nil {
		t.Fatalf("Remaining=%d,想要 nil(未知不是 0)", *q.Remaining)
	}
}

// T2.18:额度真的用完了 ⇒ Remaining 是 0(**不是 nil**)。
func TestProber_ZeroRemainingIsZeroNotNil(t *testing.T) {
	srv, _ := newFixtureServer(t, `{
  "limits_progress": [
    {"feature_name": "image_gen", "remaining": 0, "reset_after": "2026-12-02T05:42:33.504559+00:00"}
  ]
}`)

	p := &Prober{BaseURL: srv.URL}
	q, err := p.ProbeQuota(context.Background(), testAccount())
	if err != nil {
		t.Fatalf("ProbeQuota: %v", err)
	}
	if q.Remaining == nil {
		t.Fatal("Remaining 是 nil,想要 0(用完 ≠ 未知)")
	}
	if *q.Remaining != 0 {
		t.Errorf("Remaining=%d,想要 0", *q.Remaining)
	}
}

// ⚠️ **本卡的核心用例**:上游给了 image_gen 这一项,但 remaining 是 null
// (上游没报这个数)⇒ 池侧额度字段必须是 nil(未知),**不是 &0**。
//
// 为什么最贵:池侧的 applyQuota 是
// 「Remaining == nil ⇒ 不下架;Remaining == 0 ⇒ 下架成 quota_exhausted」。
// 把「上游没报数」落成 &0 ⇒ **健康号被当成额度用完给下架**
// (规格 §4.1 要求这种号停小时～天)。
func TestProber_NullRemainingYieldsUnknown(t *testing.T) {
	srv, _ := newFixtureServer(t, `{
  "limits_progress": [
    {"feature_name": "image_gen", "remaining": null, "reset_after": "2026-12-02T05:42:33.504559+00:00"}
  ]
}`)

	p := &Prober{BaseURL: srv.URL}
	q, err := p.ProbeQuota(context.Background(), testAccount())
	if err != nil {
		t.Fatalf("ProbeQuota: %v", err)
	}
	if q.Remaining != nil {
		t.Fatalf("Remaining=%d,想要 nil(上游没报数 ≠ 额度用完)", *q.Remaining)
	}
}

// T2.19:上游 401 ⇒ 报错,且错误文本**不含** access token。
//
// ⚠️ **假服务器要回显 Authorization 头的值** —— 否则这条断言是**恒真**的:
// 响应体里本来就没有 token,「错误文本不含 token」当然成立,测不出任何东西。
// 回显之后,「错误文本不含 token」才真的在断言 `imgapi` 的脱敏规则生效。
func TestProber_HTTPErrorReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		// ⚠️ 把请求头里的凭据原样回显进响应体(脱敏要靠 imgapi 那一侧做)。
		_, _ = w.Write([]byte(`{"detail":"` + r.Header.Get("Authorization") + `"}`))
	}))
	defer srv.Close()

	p := &Prober{BaseURL: srv.URL}
	_, err := p.ProbeQuota(context.Background(), testAccount())
	if err == nil {
		t.Fatal("401 应该报错")
	}
	if strings.Contains(err.Error(), "test-access-token") {
		t.Fatalf("错误文本回显了 access token:%q", err.Error())
	}
}

// ---- T2.20 ~ T2.21:客户端映射 ----

// T2.20:账号身份进了请求头(device_id / session_id / 指纹 UA)。
func TestNewClient_UsesAccountIdentity(t *testing.T) {
	srv, hdrs := newFixtureServer(t, `{"limits_progress":[]}`)

	acc := testAccount()
	tpl, ok := browserfp.TemplateByID(acc.FingerprintID)
	if !ok {
		t.Fatalf("夹具的指纹模板 %d 不存在", acc.FingerprintID)
	}

	c, err := NewClient(acc)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	c.BaseURL = srv.URL
	if _, err := c.Quota(context.Background()); err != nil {
		t.Fatalf("Quota: %v", err)
	}

	var h http.Header
	select {
	case h = <-hdrs:
	default:
		t.Fatal("假服务器没收到请求")
	}

	if got := h.Get("Oai-Device-Id"); got != acc.DeviceID {
		t.Errorf("oai-device-id=%q,想要 %q", got, acc.DeviceID)
	}
	if got := h.Get("Oai-Session-Id"); got != acc.SessionID {
		t.Errorf("oai-session-id=%q,想要 %q", got, acc.SessionID)
	}
	if got := h.Get("User-Agent"); got != tpl.UA {
		t.Errorf("User-Agent=%q,想要 %q", got, tpl.UA)
	}
}

// T2.21:账号绑的指纹模板不存在 ⇒ 报错(Account.Identity() 那条)。
func TestProber_UnknownTemplateErrors(t *testing.T) {
	srv, _ := newFixtureServer(t, `{"limits_progress":[]}`)

	acc := testAccount()
	acc.FingerprintID = 999999

	p := &Prober{BaseURL: srv.URL}
	_, err := p.ProbeQuota(context.Background(), acc)
	if err == nil {
		t.Fatal("指纹模板不存在应该报错")
	}
	if strings.Contains(err.Error(), acc.Email) {
		t.Fatalf("错误文本回显了邮箱:%q", err.Error())
	}
}

// Prober 必须满足 pool.QuotaProber ——
// 桥接包存在的全部意义就是把这个接口填上。
var _ pool.QuotaProber = (*Prober)(nil)
