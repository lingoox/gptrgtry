package imgapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"gptrgtry/internal/httpclient"
)

// ─── 凭据纪律的用例 ───────────────────────────────────────────
//
// 这一组用例守的是**包级规则**(见 imgapi.go 的包注释):
//  1. 凡是把 transport 错误拼进文本的地方,一律走 safeTransportError;
//  2. 凡是把上游响应体拼进文本的地方,一律走 redactSecrets。
//
// ⚠️ 断言查的是**凭据的实际值**,不是「"***" 出现没出现」
// (后者对「整条文本被抹掉」也是恒真的)。

// M23 · HTTP 错误链路也必须过 redactSecrets。
//
// 上游 4xx 的 body 是**上游可控**的 —— 它若回显了 token / 邮箱,
// 原样进 Error.Message 就等于抄进了账号池日志。
//
// ⚠️ 这条用例守的是「链路」,不是某条正则:body 的形状再变,
// 只要它进了 Message,凭据就必须已经不在了。
func TestHTTPError_MessageGoesThroughRedactSecrets(t *testing.T) {
	c := &Client{}
	body := `{"detail":"token=SUPERSECRET","email":"user@example.com"}`
	err := c.httpError("/backend-api/f/conversation", http.StatusBadRequest, nil, []byte(body))
	out := err.Error()

	for _, secret := range []string{"SUPERSECRET", "user@example.com"} {
		if strings.Contains(out, secret) {
			t.Errorf("错误文本里带出了凭据 %q:%s", secret, out)
		}
	}
	// 顺便确认正文还在(别把整个 body 抹空了 —— 那样就查不出问题)。
	if !strings.Contains(out, "detail") {
		t.Errorf("上游正文被整条抹掉了:%s", out)
	}
	// 路径必须留着(排查时要看得见是哪个端点)。
	if !strings.Contains(out, "/backend-api/f/conversation") {
		t.Errorf("路径不该被抹掉:%s", out)
	}
}

// F2 · transport 错误文本也必须过 redactSecrets。
//
// `redactSecrets` 原来只在「构造上游错误消息」时被调用(errors.go 的三处),
// transport 文本**一条都没过** ⇒ `token: SECRET`(冒号形态)、
// JSON 形态 `{"token":"SECRET"}`、`Authorization: Bearer SECRET` 与**邮箱**
// 在 transport 错误文本里原样留着 ——
// 与全局硬约束「上游返回的 token / cookie / 邮箱一律不进错误文本」擦边。
//
// ⚠️ 断言查的是**真实值不出现**,不是「"***" 出现没出现」。
func TestTransportErrText_GoesThroughRedactSecrets(t *testing.T) {
	const secret = "SUPERSECRET"
	const email = "user@example.com"

	err := errors.New(`Get "http://127.0.0.1:1/backend-api/estuary/content": ` +
		`upstream said {"token":"` + secret + `"} for ` + email)
	got := transportErrText("http://127.0.0.1:1/backend-api/estuary/content", err)

	if strings.Contains(got, secret) {
		t.Errorf("错误文本里还留着凭据 %q:%s", secret, got)
	}
	if strings.Contains(got, email) {
		t.Errorf("错误文本里还留着邮箱 %q:%s", email, got)
	}
	// 诊断信息必须留着 —— 抹成 "***" 等于把排查线索也毁掉。
	if !strings.Contains(got, "upstream said") {
		t.Errorf("诊断信息没了:%s", got)
	}
}

// M36 · transport 错误文本里的**裸键值对**必须被抹掉。
//
// 兜底正则只认**完整 URL**(scheme://…)—— 上游自己在错误文本里回显
// 裸 `sig=xxx` 时,那段文本匹配不到任何 URL 规则 ⇒ 原样留在错误文本里。
// P2-4 的复审实测出**两条**这样的漏网路径,两条都要被按键名的兜底挡住。
func TestTransportErrText_BareKeyValueIsRedacted(t *testing.T) {
	const secret = "SUPERSECRET"

	cases := []struct {
		name string
		err  error
		// keep 是**必须留下**的诊断信息(不许被一起抹掉)。
		keep string
	}{
		{
			name: "不走 url.Error 的路径",
			err:  errors.New("upstream said: sig=" + secret + " is invalid"),
			keep: "upstream said",
		},
		{
			name: "url.Error 内层错误里的裸键值对",
			err: &url.Error{
				Op:  "Get",
				URL: "http://127.0.0.1:1/backend-api/estuary/content",
				Err: errors.New("Get sig=" + secret + " expired"),
			},
			keep: "expired",
		},
		{
			name: "裸 token=",
			err:  errors.New("upstream said: token=" + secret),
			keep: "upstream said",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := transportErrText("", tc.err)
			if strings.Contains(got, secret) {
				t.Errorf("错误文本里还留着凭据 %q:%s", secret, got)
			}
			if !strings.Contains(got, tc.keep) {
				t.Errorf("诊断信息被一起抹掉了(想要 %q):%s", tc.keep, got)
			}
		})
	}
}

// M35 · safeErr.Unwrap() 交回的 *url.Error 里不许再有 sig=。
//
// Unwrap 交回的是**原始的** *url.Error —— 那个结构体的 URL 字段里
// `sig=` 还在。调用方若写 `var ue *url.Error; errors.As(err, &ue)`,
// 再打印 ue.Error() 或 ue.URL,**签名又出来了**。
func TestSafeErrUnwrap_URLHasNoSignature(t *testing.T) {
	const sig = "SUPERSECRET"
	rawURL := "http://127.0.0.1:1/backend-api/estuary/content?id=file_x&sig=" + sig

	err := safeTransportError(rawURL, &url.Error{
		Op:  "Get",
		URL: rawURL,
		Err: errors.New("dial tcp 127.0.0.1:1: connect: connection refused"),
	})

	var ue *url.Error
	if !errors.As(err, &ue) {
		t.Fatalf("errors.As 认不出 *url.Error(%T)", err)
	}
	if strings.Contains(ue.URL, sig) || strings.Contains(ue.URL, "sig=") {
		t.Errorf("Unwrap 交回的 *url.Error 的 URL 里还有签名:%q", ue.URL)
	}
	// 整个 Error() 文本也不许带出签名(内层错误的文本也要脱敏)。
	if strings.Contains(ue.Error(), sig) {
		t.Errorf("Unwrap 交回的 *url.Error 的 Error() 里还有签名:%q", ue.Error())
	}
	// 诊断信息必须留着 —— 抹成 "***" 等于把排查线索也毁掉。
	if !strings.Contains(err.Error(), "dial tcp") {
		t.Errorf("诊断信息没了:%s", err.Error())
	}
}

// M35 · 脱敏副本不许改掉错误语义。
//
// errors.Is(context.Canceled) 必须仍然成立 —— 包一层不能把取消语义丢掉。
func TestSafeErrUnwrap_KeepsErrorsIs(t *testing.T) {
	err := safeTransportError("http://127.0.0.1:1/x", &url.Error{
		Op:  "Get",
		URL: "http://127.0.0.1:1/x",
		Err: context.Canceled,
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("errors.Is(err, context.Canceled) 不成立了:%v", err)
	}

	// 不是 *url.Error 的错误(比如直接就是 context.Canceled)也得照样成立。
	err = safeTransportError("", context.Canceled)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("errors.Is(err, context.Canceled) 不成立了:%v", err)
	}
}

// M37 · postJSON 的 transport 错误必须走 safeTransportError。
//
// 这一条现在是**规则缺口**而不是正在漏(URL 里没有凭据)——
// 但规则不统一,下一个改 postJSON 的人就不知道该守哪条。
func TestPostJSON_TransportErrorGoesThroughSafeTransportError(t *testing.T) {
	const secret = "SUPERSECRET-TOKEN"

	c := &Client{BaseURL: "http://127.0.0.1:1"}
	c.HTTP = &fakeHTTPClient{err: &url.Error{
		Op:  "Post",
		URL: "http://127.0.0.1:1/backend-api/sentinel/prepare?token=" + secret,
		Err: errors.New("dial tcp 127.0.0.1:1: connect: connection refused"),
	}}

	_, _, _, err := c.postJSON(context.Background(), "/backend-api/sentinel/prepare", nil, map[string]any{})
	if err == nil {
		t.Fatal("transport 失败应该报错")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("错误文本里带出了 token:%s", err.Error())
	}
	// 规则落地:错误链里必须经过 safeTransportError。
	var se *safeErr
	if !errors.As(err, &se) {
		t.Errorf("postJSON 的 transport 错误没走 safeTransportError(%T)", err)
	}
}

// M37 · 不是 *url.Error 的 transport 错误同样不许带出地址。
func TestPostJSON_PlainTransportErrorHasNoURL(t *testing.T) {
	const secret = "SUPERSECRET-TOKEN"

	c := &Client{BaseURL: "http://127.0.0.1:1"}
	c.HTTP = &fakeHTTPClient{err: errors.New(
		"Get \"http://127.0.0.1:1/backend-api/sentinel/prepare?token=" + secret + "\": dial tcp: connection refused")}

	_, _, _, err := c.postJSON(context.Background(), "/backend-api/sentinel/prepare", nil, map[string]any{})
	if err == nil {
		t.Fatal("transport 失败应该报错")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("错误文本里带出了 token:%s", err.Error())
	}
}

// M43 · estuary 的 io.ReadAll 错误也必须走 safeTransportError。
//
// 与 M37 同源 ——「凡是把 transport 错误拼进文本的地方一律走
// safeTransportError」这条规则,在本卡之前只落实了一半。
func TestDownloadAsset_EstuaryReadErrorGoesThroughSafeTransportError(t *testing.T) {
	const sig = "SUPERSECRET"
	const downloadURL = "http://127.0.0.1:1/backend-api/estuary/content?id=file_x&sig=" + sig

	c := &Client{BaseURL: "http://127.0.0.1:1"}
	c.HTTP = &fakeHTTPClient{responses: []*http.Response{
		{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"download_url":"` + downloadURL + `"}`)),
		},
		{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"image/png"}},
			// 读 body 失败 —— 错误文本里还提着这条带签名的地址。
			Body: &errBody{err: errors.New("read " + downloadURL + ": connection reset by peer")},
		},
	}}

	_, err := c.downloadAsset(context.Background(), "conv-1", assetPointer{Scheme: "file-service", ID: "file_x"})
	if err == nil {
		t.Fatal("读 estuary 失败应该报错")
	}
	if strings.Contains(err.Error(), sig) {
		t.Errorf("错误文本里带出了签名:%s", err.Error())
	}
	var se *safeErr
	if !errors.As(err, &se) {
		t.Errorf("estuary 的读错误没走 safeTransportError(%T)", err)
	}
}

// ─── 测试用的假 HTTP 客户端 ───────────────────────────────────

// fakeHTTPClient 是「按脚本回话」的假客户端。
//
// 它只实现 httpclient.AuroraHttpClient —— 用它替代真客户端,
// 用例就**一个网络包都不发**(也不会继承任何环境变量)。
type fakeHTTPClient struct {
	// err 是 Request 阶段的错误(给了它就不回响应)。
	err error
	// responses 是依次返回的响应。
	responses []*http.Response
	// i 是 responses 的游标。
	i int
}

func (f *fakeHTTPClient) Request(method httpclient.HttpMethod, u string, headers httpclient.AuroraHeaders,
	cookies []*http.Cookie, body io.Reader) (*http.Response, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.i < len(f.responses) {
		resp := f.responses[f.i]
		f.i++
		return resp, nil
	}
	return nil, fmt.Errorf("fakeHTTPClient: 没有可返回的响应(%s %s)", method, u)
}

func (f *fakeHTTPClient) SetProxy(u string) error               { return nil }
func (f *fakeHTTPClient) SetCookies(u string, c []*http.Cookie) {}
func (f *fakeHTTPClient) GetCookies(u string) []*http.Cookie    { return nil }
func (f *fakeHTTPClient) SetFollowRedirect(follow bool)         {}

// errBody 是「一读就失败」的响应体。
type errBody struct{ err error }

func (b *errBody) Read(p []byte) (int, error) { return 0, b.err }
func (b *errBody) Close() error               { return nil }
