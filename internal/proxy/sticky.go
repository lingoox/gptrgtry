package proxy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// StickyConfig 是「粘性会话」代理网关的配置。
//
// 为什么需要它:Resin 这类网关**不是**「拉一个代理列表」的服务 ——
// 它是一个统一入口,出口 IP 由**身份**(代理认证里的用户名)决定:
// 同一个身份一直落在同一个出口节点上,换个身份就换节点。
// 于是「一个账号一个出口 IP」这个约束,在这里就变成
// 「一个账号一个身份」。
//
// 两种现成的用法(见 docs/proxy-pool.md):
//
//   - Resin:身份格式是 `Platform.Account`,口令是网关的 proxy token。
//     例:`http://Default.acct-1f2e3d4c5b6a:my-token@127.0.0.1:2260`
//   - v6-proxy 之类「动态用户名 + 固定口令」的服务:
//     身份直接用动态用户名,口令固定。
//     例:`socks5://acct-1f2e3d4c5b6a:my-token@127.0.0.1:33300`
type StickyConfig struct {
	// Endpoint 是网关地址,例如 http://127.0.0.1:2260、socks5://1.2.3.4:1080。
	//
	// 端口必须给出;没有协议时按 http 补。
	Endpoint string
	// Identity 是身份模板,占位符:
	//
	//	{account}  —— 账号身份(Account 留空时由邮箱派生)
	//	{platform} —— Resin 的 Platform
	//	{email}    —— 原始邮箱
	//
	// 默认 "{account}"。模板里没被替换的占位符会在构造时报错
	// (拼错的名字会变成一个谁也认不出的用户名)。
	Identity string
	// Platform 是 Resin 的 Platform 名(只有模板里写了 {platform} 才有意义)。
	Platform string
	// Account 是账号身份。留空则由 Email 派生(每个账号一个固定身份)。
	Account string
	// Email 是账号邮箱:Account 留空时用它派生身份。
	Email string
	// Token 是网关口令(代理密码)。留空表示不需要口令。
	Token string
}

// StickyProvider 是「粘性会话」网关的来源。
//
// 它永远只给出一条代理:网关只有一个,出口由身份决定。
// 真正变化的是身份 —— 每个账号一个身份,就有一个固定出口。
type StickyProvider struct {
	url      string
	identity string
}

// NewStickyProvider 按配置构造粘性会话来源。
func NewStickyProvider(cfg StickyConfig) (*StickyProvider, error) {
	norm, err := Normalize(cfg.Endpoint)
	if err != nil {
		return nil, fmt.Errorf("proxy: sticky endpoint: %w", err)
	}
	identity, err := renderIdentity(cfg)
	if err != nil {
		return nil, err
	}
	url, err := ApplyCredentials(norm, identity, cfg.Token)
	if err != nil {
		return nil, err
	}
	return &StickyProvider{url: url, identity: identity}, nil
}

// Next 返回这条粘性代理(永远同一条:网关只有一个,出口由身份定)。
func (p *StickyProvider) Next(ctx context.Context) (*Proxy, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &Proxy{URL: p.url, Source: "sticky:" + p.identity}, nil
}

// Len 恒为 1。
func (p *StickyProvider) Len() int { return 1 }

// Close 是空操作。
func (p *StickyProvider) Close() error { return nil }

// Entries 返回这一条(网关只有一个入口)。
func (p *StickyProvider) Entries(ctx context.Context) ([]Proxy, error) {
	p2, err := p.Next(ctx)
	if err != nil {
		return nil, err
	}
	return []Proxy{*p2}, nil
}

// Identity 返回渲染出来的身份串(日志与文档里用)。
func (p *StickyProvider) Identity() string { return p.identity }

// AccountForEmail 从邮箱派生一个稳定的账号身份。
//
// 为什么用哈希而不是邮箱本身:
//   - 身份串会出现在代理认证里,邮箱里有 @ 和 . ,容易和别的东西混在一起;
//   - 哈希稳定、可预期,同一个邮箱永远得到同一个身份 ——
//     这正是「重试同一个账号时落回同一个出口」需要的性质。
func AccountForEmail(email string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return "acct-" + hex.EncodeToString(sum[:])[:12]
}

// renderIdentity 按模板渲染身份串。
func renderIdentity(cfg StickyConfig) (string, error) {
	tmpl := strings.TrimSpace(cfg.Identity)
	if tmpl == "" {
		tmpl = "{account}"
	}
	account := strings.TrimSpace(cfg.Account)
	if account == "" {
		account = AccountForEmail(cfg.Email)
	}
	out := strings.NewReplacer(
		"{account}", account,
		"{platform}", cfg.Platform,
		"{email}", strings.TrimSpace(cfg.Email),
	).Replace(tmpl)
	if out == "" {
		return "", errors.New("proxy: 身份模板渲染出来是空的")
	}
	// 模板里有没被替换掉的占位符 —— 拼错的名字会变成一个谁也认不出的用户名。
	//
	// ⚠️ 错误文本里**只说模板与占位符名**,**不许带渲染结果**:
	// 渲染结果里混着账号身份 / 邮箱 —— 模板写成 "{email}{acc" 这种
	// (占位符拼错)时,渲染结果里就有**原始邮箱** ⇒ 违反全局硬约束
	// 「邮箱一律不进错误文本」。
	//
	// 模板本身可以带:它是**配置里的模板**(默认 "{account}"),
	// 邮箱是 cfg.Email 的**值**、不是模板的一部分 ⇒ 模板文本里不含真实邮箱。
	if strings.Contains(out, "{") || strings.Contains(out, "}") {
		return "", fmt.Errorf("proxy: 身份模板 %q 里有没被替换的占位符:%s", tmpl, unknownPlaceholders(tmpl))
	}
	return out, nil
}

// unknownPlaceholders 列出模板里**没被替换掉**的占位符(给人看的名字)。
//
// ⚠️ 为什么从**模板**里取,而不是从渲染结果里取:
// 渲染结果里混着账号身份 / 邮箱,把它带进错误文本就违反全局硬约束
// 「邮箱一律不进错误文本」。模板是配置文本,不含真实邮箱 ⇒ 可以带。
func unknownPlaceholders(tmpl string) string {
	known := map[string]bool{"{account}": true, "{platform}": true, "{email}": true}
	var names []string
	for _, seg := range placeholderSegments(tmpl) {
		if !known[seg] {
			names = append(names, seg)
		}
	}
	if len(names) == 0 {
		// 花括号来自**替换值**而不是模板(例如账号身份里带 "{")——
		// 这种情况连占位符名都看不出来 ⇒ 宁可少说,也不能带出渲染结果。
		return "(占位符名未知)"
	}
	return strings.Join(names, " ")
}

// placeholderSegments 把模板里的大括号片段切出来。
//
// 「{account}」与「{acc」两种形态都算 ——
// 占位符拼错时,闭合的那半个括号往往也一起丢了。
func placeholderSegments(tmpl string) []string {
	var segs []string
	for i := 0; i < len(tmpl); i++ {
		if tmpl[i] != '{' {
			continue
		}
		rest := tmpl[i:]
		if j := strings.IndexByte(rest, '}'); j >= 0 {
			segs = append(segs, rest[:j+1])
			i += j
			continue
		}
		segs = append(segs, rest)
		break
	}
	return segs
}
