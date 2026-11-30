package httpclient

import (
	"io"
	"net/http"
)

type AuroraHttpClient interface {
	Request(method HttpMethod, url string, headers AuroraHeaders, cookies []*http.Cookie, body io.Reader) (*http.Response, error)
	SetProxy(url string) error
	SetCookies(rawUrl string, cookies []*http.Cookie)
	GetCookies(rawUrl string) []*http.Cookie
	// SetFollowRedirect 控制是否自动跟随 3xx。auth.openai.com 的 authorize
	// 端点必须读到 302 的 Location(里面是 auth_page),所以要能关掉。
	SetFollowRedirect(follow bool)
}

type HttpMethod string

const (
	GET     HttpMethod = "GET"
	POST    HttpMethod = "POST"
	PUT     HttpMethod = "PUT"
	HEAD    HttpMethod = "HEAD"
	DELETE  HttpMethod = "DELETE"
	OPTIONS HttpMethod = "OPTIONS"
)

type AuroraHeaders map[string]string

func (a AuroraHeaders) Set(key, value string) {
	a[key] = value
}
