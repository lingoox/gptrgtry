package proxy

import "context"

// credentialProvider 给来源返回的每条代理套上账号密码。
type credentialProvider struct {
	inner Provider
	user  string
	pass  string
}

// credentialLister 是「既能列举、又能套账号密码」的来源。
//
// 要单独一个类型:如果把 Entries 直接写在 credentialProvider 上,
// 那不管内层支不支持列举,外层**永远**满足 Lister 接口 ——
// 调用方拿到空列表还以为池子真是空的(实测:加了账号密码就变成 0 条)。
type credentialLister struct {
	*credentialProvider
}

// WithCredentials 给代理来源套一层账号密码。
//
// 为什么要套在**来源**这一层而不是取用之后再套:探活要走代理,
// 带认证的代理不带上账号密码是连不上的 ——
// 先探后套会把「代理能用」误判成「代理不通」。
func WithCredentials(inner Provider, user, pass string) Provider {
	if user == "" && pass == "" {
		return inner
	}
	c := &credentialProvider{inner: inner, user: user, pass: pass}
	if _, ok := inner.(Lister); ok {
		return &credentialLister{credentialProvider: c}
	}
	return c
}

// Next 取下一个代理并套上账号密码。
func (c *credentialProvider) Next(ctx context.Context) (*Proxy, error) {
	p, err := c.inner.Next(ctx)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, nil
	}
	url, err := ApplyCredentials(p.URL, c.user, c.pass)
	if err != nil {
		return nil, err
	}
	p.URL = url
	return p, nil
}

// Len 透传。
func (c *credentialProvider) Len() int { return c.inner.Len() }

// Close 透传。
func (c *credentialProvider) Close() error { return c.inner.Close() }

// Entries 透传(只有内层支持列举时,外层才满足 Lister)。
func (c *credentialLister) Entries(ctx context.Context) ([]Proxy, error) {
	entries, err := c.inner.(Lister).Entries(ctx)
	if err != nil {
		return nil, err
	}
	for i := range entries {
		url, err := ApplyCredentials(entries[i].URL, c.user, c.pass)
		if err != nil {
			return nil, err
		}
		entries[i].URL = url
	}
	return entries, nil
}

// 编译期断言:套完凭据之后仍然是 Provider。
var _ Provider = (*credentialProvider)(nil)
