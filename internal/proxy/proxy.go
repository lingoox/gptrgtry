// Package proxy 统一管理代理池:从代理池文件或 HTTP API 取代理,
// 并保证「一个账号一个出口 IP」。
//
// 为什么需要它:OpenAI 有出口 IP 风控 —— 实测同一个出口 IP 上连续注册的账号
// 会被批量回溯停用(存活 2 分钟 ~ 6 小时,抓包报告 §12.5)。
// 所以每建一个账号,都必须从池子里拿一个**没用过**的出口 IP。
//
// 三种来源:
//
//   - FileProvider:代理池文件,每行一个代理(见 file.go)
//   - APIProvider:HTTP API 拉取的代理池(见 api.go)。格式是通用的
//     JSON / 纯文本,**不绑定任何一家服务** —— 「resin」这类自建或第三方
//     代理池服务,只要能按 HTTP 拉列表,用配置项就能对上,不用改代码。
//   - StaticProvider:单个固定代理(见 static.go)
//
// 出口 IP 探测见 probe.go;「一个账号一个出口 IP」的取用逻辑见 pool.go。
package proxy

import (
	"context"
	"errors"
)

// ErrPoolExhausted 表示池子里已经取不出新的条目了。
//
// 调用方(Done 之类的)要靠它区分「池子空了」和「取代理这个动作本身出错」:
// 前者是正常结局(该换池子了),后者要报错。
var ErrPoolExhausted = errors.New("proxy: pool exhausted")

// ErrNoProxy 表示池子里没有可用的代理(探不通、或者出口都用过了)。
//
// 它和 ErrPoolExhausted 是同一个哨兵的两个说法:
// 一个说「来源取空了」,一个说「取到了但没有能用的」。
// 做成同一个值,调用方 errors.Is 判哪个都行。
var ErrNoProxy = ErrPoolExhausted

// Proxy 是一个代理条目。
type Proxy struct {
	// URL 是规范化后的代理地址,直接交给 HTTP 客户端用。
	URL string
	// Source 标明这条代理的来源(文件行号 / API 里的编号),排查时用。
	Source string
	// ExitIP 是探测到的出口 IP,没探测过就是空串。
	ExitIP string
	// Country 是出口 IP 所在国家(尽力而为,探到才有)。
	Country string
}

// String 返回脱敏后的地址。
//
// 有了它,`fmt.Printf("%v", p)` 就不会把代理的账号密码打到日志里 ——
// 结构体默认的打印会把所有字段都摊开。
func (p *Proxy) String() string {
	if p == nil {
		return "<nil proxy>"
	}
	return Redact(p.URL)
}

// Provider 是代理池的来源。
type Provider interface {
	// Next 取下一个代理。池子空了返回 ErrPoolExhausted。
	Next(ctx context.Context) (*Proxy, error)
	// Len 返回池子里的条目数。
	//
	// 注意:文件来源是**循环使用**的(取完一遍从头再来),
	// 所以 Len 返回的是池子大小而不是「还剩几条」。
	Len() int
	// Close 释放资源(文件来源是空操作)。
	Close() error
}

// Lister 是能一次列出全部条目的来源。
//
// 用来做「列出池子 + 逐个探活」这种事(-list-proxies):
// 一次一个地取会把池子转一圈,拿不到完整清单。
type Lister interface {
	// Entries 返回池子里的全部条目。
	Entries(ctx context.Context) ([]Proxy, error)
}

// 编译期断言:三个来源都满足 Provider 接口。
var (
	_ Provider = (*FileProvider)(nil)
	_ Provider = (*APIProvider)(nil)
	_ Provider = (*StaticProvider)(nil)
)
