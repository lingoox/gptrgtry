package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"gptrgtry/internal/proxy"
)

// 代理池在 CLI 这一侧的接线。
//
// 用法:
//
//	regtest -list-proxies -proxy-file proxies.txt          # 看池子里每条代理的出口 IP
//	regtest -register -email a@b.com -proxy-file proxies.txt # 跑一次注册,自动挑一个没用过的出口
//	regtest -register -email a@b.com -proxy-api https://pool/api -proxy-api-path data.list
//
// 「一个账号一个出口 IP」是这套东西存在的唯一理由:
// 实测同一个出口 IP 上连续注册的账号会被批量回溯停用(存活 2 分钟 ~ 6 小时)。

// buildProxyProvider 按命令行参数构造代理池来源。
func buildProxyProvider(o options) (proxy.Provider, error) {
	switch {
	case o.proxyFile != "":
		fp, err := proxy.NewFileProvider(o.proxyFile)
		if err != nil {
			return nil, err
		}
		return fp, nil

	case o.proxyAPI != "":
		fields, err := parseProxyFields(o.proxyAPIFields)
		if err != nil {
			return nil, err
		}
		header, err := parseProxyHeaders(o.proxyAPIHeaders)
		if err != nil {
			return nil, err
		}
		return proxy.NewAPIProvider(proxy.APIConfig{
			Endpoint: o.proxyAPI,
			Token:    o.proxyAPIToken,
			Header:   header,
			Format:   o.proxyAPIFormat,
			JSONPath: o.proxyAPIPath,
			Fields:   fields,
			Template: o.proxyAPITemplate,
		})

	default:
		return nil, errors.New("没有配置代理池(-proxy-file / -proxy-api)")
	}
}

// buildStickyProvider 构造粘性会话网关的来源。
//
// 身份来自 -proxy-identity 模板,默认 "{account}";
// -proxy-account 留空时按邮箱派生 —— 同一个邮箱永远得到同一个身份,
// 于是「重试同一个账号」会落回同一个出口(账号就是在那个出口上建的),
// 而不同账号拿到不同身份,也就拿到不同出口。
func buildStickyProvider(o options) (proxy.Provider, error) {
	token := o.proxyToken
	if token == "" {
		token = o.proxyPass
	}
	return proxy.NewStickyProvider(proxy.StickyConfig{
		Endpoint: o.proxySticky,
		Identity: o.proxyIdentity,
		Platform: o.proxyPlatform,
		Account:  o.proxyAccount,
		Email:    o.email,
		Token:    token,
	})
}

// reportProxyProblems 把来源里「有问题的条目」打出来。
//
// 池子明明写了 50 条却只取到 30 条,或者字段名配错了 ——
// 不报错就成灵异事件了。
func reportProxyProblems(provider proxy.Provider) {
	switch p := provider.(type) {
	case *proxy.FileProvider:
		for _, msg := range p.Problems() {
			fmt.Fprintf(os.Stderr, "warning: 代理池文件 %s %s\n", p.Path(), msg)
		}
	case *proxy.APIProvider:
		for _, msg := range p.Problems() {
			fmt.Fprintf(os.Stderr, "warning: 代理池 API %s\n", msg)
		}
	}
}

// parseProxyFields 解析 -proxy-api-fields。
//
// 格式是 "host,port,user,pass",按位置对应。留空用内置的默认字段名。
func parseProxyFields(s string) (proxy.Fields, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return proxy.Fields{}, nil
	}
	parts := strings.Split(s, ",")
	if len(parts) != 4 {
		return proxy.Fields{}, fmt.Errorf("-proxy-api-fields 需要 4 段(host,port,user,pass),got %d 段", len(parts))
	}
	return proxy.Fields{
		Host: strings.TrimSpace(parts[0]),
		Port: strings.TrimSpace(parts[1]),
		User: strings.TrimSpace(parts[2]),
		Pass: strings.TrimSpace(parts[3]),
	}, nil
}

// parseProxyHeaders 解析 -proxy-api-header("K: V" 形式,可以给多次)。
func parseProxyHeaders(list stringList) (http.Header, error) {
	if len(list) == 0 {
		return nil, nil
	}
	h := http.Header{}
	for _, raw := range list {
		key, value, ok := strings.Cut(raw, ":")
		if !ok {
			return nil, fmt.Errorf("-proxy-api-header %q 不是 \"K: V\" 的形式", raw)
		}
		h.Add(strings.TrimSpace(key), strings.TrimSpace(value))
	}
	return h, nil
}

// splitCSV 把逗号分隔的字符串拆成列表(去掉空项)。
func splitCSV(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// resolveProxy 决定这次运行走哪个代理。
//
// fresh 为 true(建号)时,出口 IP 必须是没用过的 ——
// 「一个账号一个出口 IP」只对**建号**有意义。
// 为 false(登录/巡检/refresh)时,只要代理能用就行:
// 巡检不该被「出口都用完了」卡死,登录也不该白消耗池子的出口。
//
// 返回 nil 表示直连(既没给 -proxy,也没给池子)。
func resolveProxy(ctx context.Context, o options, fresh bool) (*proxy.Proxy, error) {
	if o.proxyFile == "" && o.proxyAPI == "" && o.proxySticky == "" {
		if o.proxy == "" {
			return nil, nil
		}
		// 命令行直接给的代理:原样用,不探活 ——
		// 用户明确指定了就别自作主张(而且探活要额外的一次网络往返)。
		p := &proxy.Proxy{URL: o.proxy, Source: "cli"}
		// 账号密码照样套上:用户给了凭据却被丢掉,
		// 表现是代理回 407,而注册流程是在半路失败的。
		if o.proxyUser != "" || o.proxyPass != "" {
			url, err := proxy.ApplyCredentials(p.URL, o.proxyUser, o.proxyPass)
			if err != nil {
				return nil, err
			}
			p.URL = url
		}
		return p, nil
	}

	var provider proxy.Provider
	var err error
	if o.proxySticky != "" {
		// 粘性网关:身份与口令在 URL 里,不能再套 -proxy-user/-proxy-pass
		// (套上去会把身份盖掉,出口就不再粘在同一个账号上了)。
		provider, err = buildStickyProvider(o)
		if err != nil {
			return nil, err
		}
		if o.proxyUser != "" || o.proxyPass != "" {
			fmt.Fprintln(os.Stderr, "notice: 粘性网关模式下 -proxy-user/-proxy-pass 被忽略(身份用 -proxy-identity/-proxy-account,口令用 -proxy-token)")
		}
	} else {
		provider, err = buildProxyProvider(o)
		if err != nil {
			return nil, err
		}
		// 账号密码套在来源这一层:探活要走代理,带认证的代理不带上账号密码连不上。
		provider = proxy.WithCredentials(provider, o.proxyUser, o.proxyPass)
	}
	defer provider.Close()
	used, err := proxy.LoadUsedIPs(o.proxyState)
	if err != nil {
		// 读不到使用记录不该让整次运行挂掉(比如工作目录不可写)。
		// 但必须说一声:这时候「一号一出口」的跨进程保证是弱的。
		fmt.Fprintf(os.Stderr, "warning: 读出口 IP 使用记录失败(%s),本次可能重复用出口: %v\n", o.proxyState, err)
		used = map[string]bool{}
	}
	if !fresh {
		// 不是建号:出口用没用过无所谓,清掉去重条件。
		used = map[string]bool{}
	}

	pool := proxy.NewPool(provider, proxy.PoolConfig{
		Probe:     o.proxyCheck,
		ProbeURLs: splitCSV(o.proxyProbe),
		UsedIPs:   used,
	})
	p, err := pool.Next(ctx)
	// 条目问题在这里才拿得到(拉列表/读文件都发生在取用的时候)。
	reportProxyProblems(provider)
	if err != nil {
		return nil, err
	}
	return p, nil
}

// recordProxyUse 把这次用掉的出口 IP 记进使用记录。
//
// 只在**注册**跑完之后记:登录/巡检用的出口跟「新号不能撞出口」没关系,
// 记进去只会白白消耗池子。
func recordProxyUse(o options, p *proxy.Proxy) error {
	if p == nil {
		return nil
	}
	if p.ExitIP == "" {
		// 没探活就拿不到出口 IP —— 那就**没法**记。
		// 这时候「一号一出口」的跨进程保证是失效的,必须说出来,
		// 否则用户以为它在生效。
		fmt.Fprintln(os.Stderr, "warning: 没有探活(-proxy-check=false),拿不到出口 IP:这个出口的占用不会被记下来,下一个号可能落在同一个出口上")
		return nil
	}
	if o.proxyState == "" {
		return nil
	}
	return proxy.SaveUsedIPs(o.proxyState, []string{p.ExitIP})
}

// listProxyPool 打印代理池与每条代理的出口 IP,不跑账号。
//
// 这是验收代理池的主要手段:代理通了没有、出口在哪个国家、
// 哪些出口已经跑过号 —— 一屏看完,不用拿真实账号去试。
func listProxyPool(ctx context.Context, o options) error {
	var provider proxy.Provider
	sticky := o.proxySticky != ""
	switch {
	case sticky:
		p, err := buildStickyProvider(o)
		if err != nil {
			return err
		}
		provider = p
	case o.proxyFile == "" && o.proxyAPI == "":
		// 没给池子,只有 -proxy:那就看这一个。
		if o.proxy == "" {
			return errors.New("没有配置代理(-proxy-file / -proxy-api / -proxy-sticky / -proxy)")
		}
		provider = proxy.NewStatic(o.proxy)
	default:
		p, err := buildProxyProvider(o)
		if err != nil {
			return err
		}
		provider = p
	}
	defer provider.Close()
	if !sticky {
		provider = proxy.WithCredentials(provider, o.proxyUser, o.proxyPass)
	}

	entries, err := listProxyEntries(ctx, provider)
	// 条目问题在这里才拿得到(拉列表/读文件都发生在列举的时候)。
	reportProxyProblems(provider)
	if err != nil {
		return err
	}
	used, err := proxy.LoadUsedIPs(o.proxyState)
	if err != nil {
		// 读不到使用记录不该让整次运行挂掉,和 resolveProxy 一样按 warning 处理。
		fmt.Fprintf(os.Stderr, "warning: 读出口 IP 使用记录失败(%s): %v\n", o.proxyState, err)
		used = map[string]bool{}
	}

	if sticky {
		// 粘性网关没有「池子」可言:入口只有一个,出口由身份决定。
		fmt.Printf("粘性网关: %s\n", o.proxySticky)
		if sp, ok := provider.(*proxy.StickyProvider); ok {
			fmt.Printf("身份: %s\n", sp.Identity())
		}
	} else {
		fmt.Printf("代理池: %d 条\n", len(entries))
	}
	var prober *proxy.Prober
	if o.proxyCheck {
		prober = &proxy.Prober{URLs: splitCSV(o.proxyProbe)}
	}
	for i, e := range entries {
		fmt.Printf("%3d  %s", i+1, proxy.Redact(e.URL))
		if prober == nil {
			fmt.Println()
			continue
		}
		exit, err := prober.Probe(ctx, e.URL)
		if err != nil {
			fmt.Printf("   出口: 探测失败(%v)\n", err)
			continue
		}
		mark := ""
		if used[exit.IP] {
			mark = "  [已经跑过号]"
		}
		fmt.Printf("   出口: %s  %s%s\n", exit.IP, exit.Country, mark)
	}
	return nil
}

// listProxyEntries 列出池子里的全部条目。
func listProxyEntries(ctx context.Context, provider proxy.Provider) ([]proxy.Proxy, error) {
	if l, ok := provider.(proxy.Lister); ok {
		return l.Entries(ctx)
	}
	// 不支持列举的来源:按 Len() 取一遍(取用是循环的,取 Len() 次正好一轮)。
	out := make([]proxy.Proxy, 0, provider.Len())
	for i := 0; i < provider.Len(); i++ {
		p, err := provider.Next(ctx)
		if err != nil {
			return out, err
		}
		out = append(out, *p)
	}
	return out, nil
}
