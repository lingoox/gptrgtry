package proxy

import (
	"context"
	"errors"
)

// proxyAllocator 是「按账号分配代理」的契约镜像。
//
// ⚠️ **为什么在这里再写一份而不是 import internal/pool**:
// 账号池那边会定义一个同形状的接口(ProxyAllocator),
// 而 Go 的接口是**结构化**的 —— 只要方法签名一样,谁都不必 import 谁。
// 这条 import 边界是硬护栏:internal/pool 不许拖着 internal/proxy 的
// TLS 客户端跑,反过来也一样。
//
// ⚠️ 签名的三个返回值**只用基本类型**(string, string, error),
// 正是为了让它能被结构化地满足。
type proxyAllocator interface {
	// Allocate 为 email 分配一条代理绑定。
	//
	// ⚠️ **同一 email 重复调用必须给出同一个绑定** ——
	// 身份稳定 ⇒ 出口稳定(这是「每账号一个固定出口」的基础)。
	Allocate(ctx context.Context, email string) (proxyURL string, proxyIdentity string, err error)
}

// EmailAllocator 是「粘性会话网关」的账号级分配器。
//
// ⚠️ 为什么单独一个类型:StickyProvider 是**一条**代理,
// 身份在构造时就烤进了 URL;而批量导入要给**每个账号**一条 ——
// 身份不同 ⇒ 出口不同。
type EmailAllocator struct {
	cfg StickyConfig
}

// 编译期断言:两个分配器都满足「按账号分配代理」的契约。
var (
	_ proxyAllocator = (*EmailAllocator)(nil)
	_ proxyAllocator = (*PoolAllocator)(nil)
)

// NewEmailAllocator 构造按账号分配的粘性代理分配器。
//
// ⚠️ cfg.Account 会被忽略:每号一个身份,身份由邮箱派生
// (见 AccountForEmail)。
func NewEmailAllocator(cfg StickyConfig) *EmailAllocator {
	return &EmailAllocator{cfg: cfg}
}

// Allocate 为 email 分配一条粘性代理。
//
// ⚠️ 同一 email 重复调用 ⇒ 同一个身份 ⇒ 同一个出口。
func (a *EmailAllocator) Allocate(ctx context.Context, email string) (string, string, error) {
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	cfg := a.cfg
	cfg.Email = email
	cfg.Account = ""
	p, err := NewStickyProvider(cfg)
	if err != nil {
		return "", "", err
	}
	return p.url, p.identity, nil
}

// PoolAllocator 是「代理池」的账号级分配器:一个账号一条代理。
//
// ⚠️ 出口 IP 不重复这件事由 Pool 保证(P0-4:探活 + 去重);
// 这里只是把它的一次取用包装成「按账号分配」。
type PoolAllocator struct {
	pool *Pool
}

// NewPoolAllocator 构造代理池分配器。
func NewPoolAllocator(p *Pool) *PoolAllocator {
	return &PoolAllocator{pool: p}
}

// Allocate 从池子里取一条代理。
//
// ⚠️ 粘性身份留空:文件/API 源没有「身份决定出口」这回事,
// 绑定关系由**代理 URL 本身**承担。
func (a *PoolAllocator) Allocate(ctx context.Context, email string) (string, string, error) {
	if a.pool == nil {
		return "", "", errors.New("proxy: 代理池是空的")
	}
	px, err := a.pool.Next(ctx)
	if err != nil {
		return "", "", err
	}
	return px.URL, "", nil
}
