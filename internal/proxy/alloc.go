package proxy

import (
	"context"
	"errors"
)

// proxyAllocator 是「按账号分配代理」的契约镜像。
//
// ⚠️ **为什么在这里再写一份而不是 import internal/pool**:
// 账号池那边会定义一个同形状的接口 —— **`pool.ProxyAllocator`**
// (internal/pool 包里那个**导出**接口;不是本文件里这个**小写**的镜像)。
// 而 Go 的接口是**结构化**的 —— 只要方法签名一样,谁都不必 import 谁。
// 这条 import 边界是硬护栏:internal/pool 不许拖着 internal/proxy 的
// TLS 客户端跑,反过来也一样。
//
// ⚠️ 签名的三个返回值**只用基本类型**(string, string, error),
// 正是为了让它能被结构化地满足。
//
// ⚠️⚠️ **契约(订正后的 L4,账本 M147/M158)**:
// ProxyAllocator 是**一次性分配器** —— 导入时每个账号调**一次**,
// 绑定随账号落库,**之后由数据库保证稳定**。
//   - EmailAllocator **额外**保证「同一 email 多次调用给出同一身份」
//     (身份由邮箱哈希派生 —— 粘性网关的性质);
//   - PoolAllocator **不**保证跨调用稳定(它是顺序发牌:
//     「一号一未用出口」靠 Pool.Next 在**分配那一刻**的出口去重)。
//
// ⚠️ 「稳定」的载体是**数据库里那一行**,不是分配器的内存状态 ——
// 别照着旧措辞给 PoolAllocator 写 email→代理 的映射表。
//
// ⚠️ 这条镜像接口**只锁住 proxy 侧**的签名漂移(断言的是 proxy 侧自己的类型)。
// 真正的**跨包**断言留给 Task 2:internal/pool/import_test.go(package pool_test)
// 可以 import internal/proxy 而不产生循环(internal/proxy 不 import internal/pool),
// 在那里写 `var _ pool.ProxyAllocator = (*proxy.EmailAllocator)(nil)` 才是有效的跨包断言。
type proxyAllocator interface {
	// Allocate 为 email 分配一条代理绑定。
	//
	// ⚠️ 返回的 error **不得含任何凭据** ——
	// 口令、token、邮箱一律不许出现。
	// ⚠️ **代理 URL 也不许以「带口令的形态」出现** —— 但**已脱敏**的 URL 是允许的：
	// `internal/proxy` 的 `Redact()` 会把口令抹成 `xxxxx`（保留 host 与端口），
	// 那样的文本不含凭据 ⇒ 不违反本契约。
	// ⚠️ **拿不准就什么都别放**：错误文本里只留一句「为什么失败」就够了。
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
//
// ⚠️ **不保证跨调用稳定**:它是顺序发牌,同一 email 第二次调会拿到下一条。
// 「一号一未用出口」靠的是 Pool.Next 在**分配那一刻**的出口去重;
// 分配完之后绑定随账号落库,之后由数据库保证稳定(L4)。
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
