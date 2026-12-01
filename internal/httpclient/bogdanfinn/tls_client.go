package bogdanfinn

import (
	"fmt"
	"gptrgtry/internal/httpclient"
	"io"
	"net/http"
	"net/url"

	fhttp "github.com/bogdanfinn/fhttp"
	tls_client "github.com/bogdanfinn/tls-client"
	"github.com/bogdanfinn/tls-client/profiles"
)

type TlsClient struct {
	Client    tls_client.HttpClient
	ReqBefore handler
	// initErr 是构造时的错误。
	//
	// 构造失败时 Client 是 nil,直接用会空指针 panic ——
	// 所以这里把错误存下来,所有方法都返回它,
	// 并由 Err() 暴露给调用方(auth.NewClient 会据此直接报错)。
	initErr error
}

type handler func(r *fhttp.Request) error

func NewStdClient() *TlsClient {
	client, err := tls_client.NewHttpClient(tls_client.NewNoopLogger(), []tls_client.HttpClientOption{
		tls_client.WithCookieJar(tls_client.NewCookieJar()),
		tls_client.WithTimeoutSeconds(600),
		tls_client.WithClientProfile(profiles.Chrome_146),
	}...)
	if err != nil {
		// 别把错误吞掉(以前是 client, _ := ...):
		// 吞掉的后果是第一次请求时空指针 panic,
		// 而真正的原因(比如 profile 名字写错)被埋在栈里。
		return &TlsClient{initErr: fmt.Errorf("bogdanfinn: new http client: %w", err)}
	}
	return &TlsClient{Client: client}
}

// Err 返回构造时的错误(正常情况是 nil)。
func (t *TlsClient) Err() error { return t.initErr }

func convertResponse(resp *fhttp.Response) *http.Response {
	response := &http.Response{
		Status:           resp.Status,
		StatusCode:       resp.StatusCode,
		Proto:            resp.Proto,
		ProtoMajor:       resp.ProtoMajor,
		ProtoMinor:       resp.ProtoMinor,
		Header:           http.Header(resp.Header),
		Body:             resp.Body,
		ContentLength:    resp.ContentLength,
		TransferEncoding: resp.TransferEncoding,
		Close:            resp.Close,
		Uncompressed:     resp.Uncompressed,
		Trailer:          http.Header(resp.Trailer),
	}
	return response
}

func (t *TlsClient) handleHeaders(req *fhttp.Request, headers httpclient.AuroraHeaders) {
	if headers == nil {
		return
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
}

func (t *TlsClient) handleCookies(req *fhttp.Request, cookies []*http.Cookie) {
	if cookies == nil {
		return
	}
	for _, c := range cookies {
		req.AddCookie(&fhttp.Cookie{
			Name:       c.Name,
			Value:      c.Value,
			Path:       c.Path,
			Domain:     c.Domain,
			Expires:    c.Expires,
			RawExpires: c.RawExpires,
			MaxAge:     c.MaxAge,
			Secure:     c.Secure,
			HttpOnly:   c.HttpOnly,
			SameSite:   fhttp.SameSite(c.SameSite),
			Raw:        c.Raw,
			Unparsed:   c.Unparsed,
		})
	}
}

func (t *TlsClient) Request(method httpclient.HttpMethod, url string, headers httpclient.AuroraHeaders, cookies []*http.Cookie, body io.Reader) (*http.Response, error) {
	if t.initErr != nil {
		return nil, t.initErr
	}
	req, err := fhttp.NewRequest(string(method), url, body)
	if err != nil {
		return nil, err
	}
	t.handleHeaders(req, headers)
	t.handleCookies(req, cookies)
	if t.ReqBefore != nil {
		if err := t.ReqBefore(req); err != nil {
			return nil, err
		}
	}
	do, err := t.Client.Do(req)
	if err != nil {
		return nil, err
	}
	return convertResponse(do), nil
}

func (t *TlsClient) SetProxy(url string) error {
	if t.initErr != nil {
		return t.initErr
	}
	return t.Client.SetProxy(url)
}

// GetProxy 返回当前生效的代理地址(没设代理时是空串)。
//
// 存在的理由:上游的 SetProxy 在**解析失败时会静默回退到上一个代理**
// (上一个是空串,也就是直连)并且返回 nil ——
// 调用方以为在走代理,实际流量从真实 IP 出去。
// 所以设完代理必须拿这个值核对一遍(见 auth.NewClient)。
func (t *TlsClient) GetProxy() string {
	if t.initErr != nil {
		return ""
	}
	return t.Client.GetProxy()
}

func (t *TlsClient) SetCookies(rawUrl string, cookies []*http.Cookie) {
	if cookies == nil || t.initErr != nil {
		return
	}
	u, err := url.Parse(rawUrl)
	if err != nil {
		return
	}
	var fcookies []*fhttp.Cookie
	for _, c := range cookies {
		fcookies = append(fcookies, &fhttp.Cookie{
			Name:       c.Name,
			Value:      c.Value,
			Path:       c.Path,
			Domain:     c.Domain,
			Expires:    c.Expires,
			RawExpires: c.RawExpires,
			MaxAge:     c.MaxAge,
			Secure:     c.Secure,
			HttpOnly:   c.HttpOnly,
			SameSite:   fhttp.SameSite(c.SameSite),
			Raw:        c.Raw,
			Unparsed:   c.Unparsed,
		})
	}
	t.Client.GetCookieJar().SetCookies(u, fcookies)
}

// SetFollowRedirect 控制是否自动跟随 3xx。
func (t *TlsClient) SetFollowRedirect(follow bool) {
	if t.initErr != nil {
		return
	}
	t.Client.SetFollowRedirect(follow)
}

func (t *TlsClient) GetCookies(rawUrl string) []*http.Cookie {
	if t.initErr != nil {
		return nil
	}
	currUrl, err := url.Parse(rawUrl)
	if err != nil {
		return nil
	}

	var cookies []*http.Cookie
	for _, c := range t.Client.GetCookies(currUrl) {
		cookies = append(cookies, &http.Cookie{
			Name:       c.Name,
			Value:      c.Value,
			Path:       c.Path,
			Domain:     c.Domain,
			Expires:    c.Expires,
			RawExpires: c.RawExpires,
			MaxAge:     c.MaxAge,
			Secure:     c.Secure,
			HttpOnly:   c.HttpOnly,
			SameSite:   http.SameSite(c.SameSite),
		})
	}
	return cookies
}
