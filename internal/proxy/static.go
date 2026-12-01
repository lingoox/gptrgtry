package proxy

import "context"

// StaticProvider 是单个固定代理。
//
// 什么时候用:只有一个节点、或者只是想给某次运行指定一个出口
// (命令行 -proxy 直接给就行)。要轮换就用 FileProvider / APIProvider。
type StaticProvider struct {
	url string
}

// NewStatic 构造单个代理的 provider。
func NewStatic(proxyURL string) *StaticProvider {
	return &StaticProvider{url: proxyURL}
}

// Next 每次都返回同一个代理。
func (p *StaticProvider) Next(ctx context.Context) (*Proxy, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p.url == "" {
		return nil, ErrPoolExhausted
	}
	return &Proxy{URL: p.url, Source: "static"}, nil
}

// Len 恒为 1。
func (p *StaticProvider) Len() int { return 1 }

// Close 是空操作。
func (p *StaticProvider) Close() error { return nil }
