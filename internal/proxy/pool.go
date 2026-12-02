package proxy

import (
	"context"
	"fmt"
	"time"
)

// PoolConfig 是代理池取用器的配置。
type PoolConfig struct {
	// Probe 为 true 时,取用前先探活:探不通的条目直接跳过,
	// 并把出口 IP 记下来做去重。
	//
	// 默认应该开着 —— 池子里混着失效代理时,注册流程会在中途因为连不上
	// 而失败,而那时候账号已经建了一半。
	Probe bool
	// ProbeURLs 是探活用的回显地址,留空用 DefaultProbeURLs。
	ProbeURLs []string
	// ProbeTimeout 是单次探活的超时,默认 15 秒。
	ProbeTimeout time.Duration
	// Prober 是自定义的出口探测器,留空用默认的(真的走网络)。
	// 测试用替身注入。
	//
	// ⚠️ **自定义探活器的错误文本也受 ExitProber 的契约约束**:
	// 不得含任何凭据,要带代理地址必须先 Redact()
	// (Pool.Next 会把探活器的错误原样带出去,再被下游用 %w 透传)。
	Prober ExitProber
	// UsedIPs 是已经用过的出口 IP(从磁盘上的历史记录读进来的)。
	//
	// 为什么要跨进程记:代理池文件是循环使用的,而「一个账号一个出口 IP」
	// 这条规矩必须跨进程成立 —— 否则每跑一次 CLI 都从池子第一条开始,
	// 等于所有账号都挤在同一个出口 IP 上,批量回溯停用是必然的。
	UsedIPs map[string]bool
}

// Pool 是代理池的取用器:保证「一个账号一个出口 IP」。
//
// 用法:
//
//	pool := proxy.NewPool(provider, proxy.PoolConfig{Probe: true})
//	p, err := pool.Next(ctx)     // 拿到一个没被用过的出口 IP
//	// ……用 p.URL 建客户端跑完这个账号……
type Pool struct {
	provider Provider
	prober   ExitProber
	// used 是已经用过的**出口 IP**(从磁盘上的历史记录读进来的)。
	used map[string]bool
	// usedURLs 是已经用过的**代理 URL**。
	//
	// 只在关闭探活时用:探不通的时候拿不到出口 IP,
	// 只能退化成按代理地址去重(同一个地址算同一个出口)。
	// 两张表分开,不然错误信息里的「已用数量」会把两种混在一起数。
	usedURLs map[string]bool
}

// NewPool 按配置构造取用器。
func NewPool(provider Provider, cfg PoolConfig) *Pool {
	p := &Pool{
		provider: provider,
		used:     map[string]bool{},
		usedURLs: map[string]bool{},
	}
	switch {
	case cfg.Prober != nil:
		p.prober = cfg.Prober
	case cfg.Probe:
		p.prober = &Prober{URLs: cfg.ProbeURLs, Timeout: cfg.ProbeTimeout}
	}
	for ip := range cfg.UsedIPs {
		if ip != "" {
			p.used[ip] = true
		}
	}
	return p
}

// Next 取一个可用的代理。
//
// 开了探活时:探不通的跳过、出口 IP 用过的跳过,
// 直到取到一个**没被用过的出口 IP**为止。
// 池子里所有出口 IP 都用过了,返回 ErrNoProxy(附带已用数量)。
func (p *Pool) Next(ctx context.Context) (*Proxy, error) {
	// 本次调用里已经试过的条目:再遇到就说明池子转了一圈,
	// 后面都是重复的,继续试也取不到新东西。
	seen := map[string]bool{}
	var lastErr error
	// probeFails 是探不通的条数,usedSkips 是出口撞了已用出口的条数。
	// 这两个数字用来区分「池子里的代理全挂了」和「出口都跑过号了」——
	// 这两件事的处置完全不同,不能都报成「没有可用出口」。
	probeFails := 0
	usedSkips := 0

	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		cand, err := p.provider.Next(ctx)
		if err != nil {
			if lastErr != nil {
				return nil, fmt.Errorf("%w (last probe error: %v)", err, lastErr)
			}
			return nil, err
		}
		if cand == nil || cand.URL == "" {
			continue
		}
		if seen[cand.URL] {
			// 池子转回来了,没有新的可试。
			return nil, p.exhaustedErr(len(seen), probeFails, usedSkips, lastErr)
		}
		seen[cand.URL] = true

		if p.prober == nil {
			// 不探活时只能按代理 URL 去重(同一个代理 URL 算同一个出口)。
			if p.usedURLs[cand.URL] {
				continue
			}
			p.usedURLs[cand.URL] = true
			return cand, nil
		}

		exit, err := p.prober.Probe(ctx, cand.URL)
		if err != nil {
			// 探不通的代理跳过:留着它只会让后面的注册流程在半路失败。
			lastErr = err
			probeFails++
			continue
		}
		if p.used[exit.IP] {
			// 出口 IP 用过了 —— 这是核心约束:同一出口 IP 上连着注册的号会被批量停用。
			usedSkips++
			continue
		}
		p.used[exit.IP] = true
		cand.ExitIP = exit.IP
		cand.Country = exit.Country
		return cand, nil
	}
}

// exhaustedErr 构造「池子里没有可用代理」的报错。
//
// 分三种结局,别混成一句话:
//   - 全部探不通:该修代理(或者换个池子);
//   - 出口都跑过号了:该换出口(代理服务商轮换新 IP,或者加池子);
//   - 其它:池子转了一圈还没取到。
func (p *Pool) exhaustedErr(total, probeFails, usedSkips int, lastErr error) error {
	switch {
	case probeFails > 0 && probeFails >= total:
		msg := fmt.Sprintf("池子里 %d 条代理全部探不通", total)
		if lastErr != nil {
			msg += fmt.Sprintf("(最后一次探测失败: %v)", lastErr)
		}
		return fmt.Errorf("%w: %s", ErrNoProxy, msg)
	case usedSkips > 0:
		msg := fmt.Sprintf("池子里 %d 条代理的出口 IP 都跑过号了(%d 个已用出口)", total, usedSkips)
		if lastErr != nil {
			msg += fmt.Sprintf("(最后一次探测失败: %v)", lastErr)
		}
		return fmt.Errorf("%w: %s", ErrNoProxy, msg)
	default:
		return fmt.Errorf("%w: pool of %d entries has no unused exit ip (%d already used)",
			ErrNoProxy, total, len(p.used))
	}
}

// UsedIPs 返回已经用掉的出口 IP 集合(拷贝一份)。
func (p *Pool) UsedIPs() map[string]bool {
	out := make(map[string]bool, len(p.used))
	for k, v := range p.used {
		out[k] = v
	}
	return out
}

// Close 关闭底层来源。
func (p *Pool) Close() error { return p.provider.Close() }
