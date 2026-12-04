package util

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// ─── 代理错误的拼装与脱敏 ─────────────────────────────────────
//
// # 为什么放在 internal/util
//
// 「代理错误怎么拼、错误链怎么脱敏」这套逻辑以前在
// internal/imgapi / internal/auth / internal/proxy **各抄了一份**
// (账本 **M727**)—— 三份迟早漂,而漂的是**凭据面**上的东西
// (三份里只要有一份漏改,就是一个洞)。
// internal/util 是 **stdlib-only 的叶子包**(不 import 任何 internal/* 包),
// 三个包都能引它 ⇒ 既不引入新的依赖边,也不会成环
// (internal/imgapi 是纯协议库,不许 import internal/proxy 那个代理池子系统)。
//
// # 形状知识只有一份
//
// 地址脱敏一律走 RedactProxy(本包里 analyzeProxy 那份)
// ⇒ 三个包的脱敏**形状**统一(账本 **M725**):
// **保留用户名、只抹口令** —— 诊断价值更高,口令一样不漏。
//
// # 不做什么
//
// ⚠️ 「口令被拆成碎片 / 换种编码回显」这一层**不做**(无限战线)
// —— 见账本 **M728**。本文件只挡住「原文 / 逐字 / 常见的凭据词」这三类。
var (
	// urlInTextRe 认出错误文本里夹带的 URL。
	//
	// ⚠️ 上游(tls-client v1.15.1)的报错是**原样回显**代理地址的
	// (newConnectDialer:`invalid url `<地址>`, …`;url.Parse 的 *url.Error:
	// `parse "<地址>": <理由>`)⇒ 文本里常带着一整条 URL。
	urlInTextRe = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.\-]*://[^\s"'<>]+`)
)

// ProxyError 是「代理相关」的错误:文本里只有脱敏后的地址与抹过的理由。
//
// ⚠️ **Unwrap 交回的是「脱敏副本」,不是原错误** ——
// 顶层文本干净**不代表错误链干净**:调用方若写
// `var ue *url.Error; errors.As(err, &ue)`,再打印 ue.Error() 或 ue.URL,
// **代理口令就又出来了**(同包先例:internal/imgapi 的 safeErr.Unwrap)。
type ProxyError struct {
	// Prefix 是错误文本的前缀(如 "imgapi: set proxy"、"auth: set proxy"、"set proxy")。
	//
	// ⚠️ **各包自己定,util 不统一** —— 下游文案与既有用例都依赖它。
	Prefix string
	// Addr 是**脱敏后**的代理地址(只以脱敏形态出现)。
	Addr string
	// Text 是**脱敏后**的理由文本。
	Text string

	// raw 是**原始**代理地址 —— 只用于「逐字替换」时命中,
	// **绝不**进任何文本。
	raw []string
	// err 是内层错误 —— 只在 Unwrap 里以**脱敏副本**的形式交回。
	err error
}

// NewProxyError 组装一条「代理相关」的错误。
//
// # 参数
//
//   - prefix:错误文本的前缀。各包自己定(imgapi 是 "imgapi: set proxy"、
//     auth 是 "auth: set proxy"、proxy 是 "set proxy")⇒ **不许**由 util 统一,
//     否则下游文案与既有用例会变。
//   - addr:**展示用**的代理地址(原始形态,脱敏由 util 做)。
//     internal/auth 展示的是 proxy.Normalize 的**规范形态** ——
//     那才是它真正发出去的地址。
//   - rawAddrs:逐字替换时命中的**原始**地址(可含 addr 本身)。
//     ⚠️ **顺序有意义**:上游回显的地址可能同时包含两种形态
//     (规范形态 `http://user:pass@host:port` 里**含有**裸形态
//     `user:pass@host:port`)⇒ 先替换哪一个,占位符的形状不一样。
//     空串会被跳过(空串进 ReplaceAll 会把每个字符之间都插上占位符)。
//   - err:内层错误。
//
// # 错误文本的形状
//
//	<prefix>: <脱敏后的地址>[: <脱敏后的理由>]
func NewProxyError(prefix string, addr string, rawAddrs []string, err error) error {
	p := &ProxyError{Prefix: prefix, err: err}
	if addr == "" && len(rawAddrs) > 0 {
		addr = rawAddrs[0]
	}
	p.Addr = RedactProxy(addr)
	p.raw = append(p.raw, rawAddrs...)
	p.Text = proxyErrText(p.raw, err)
	return p
}

// Error 给出脱敏后的文本。
func (e *ProxyError) Error() string {
	if e.Text == "" {
		return fmt.Sprintf("%s: %s", e.Prefix, e.Addr)
	}
	return fmt.Sprintf("%s: %s: %s", e.Prefix, e.Addr, e.Text)
}

// Unwrap 交回内层错误的**脱敏副本** —— 绝不交回原错误。
//
// 两条分支:
//  1. 内层是 *url.Error ⇒ 交回**副本**:URL 走脱敏(RedactProxy ——
//     全仓唯一的代理形状知识),内层理由走 proxyErrText;
//  2. 内层不是 *url.Error(上游 newConnectDialer 的 `invalid url …` 是 errors.New,
//     **复制不了**)⇒ 原文本本来就干净(e.Text == 原文本)就交回原错误
//     (保住 errors.Is / errors.As 的语义);
//     不干净就交回一份「文本已脱敏、**不再往下 Unwrap**」的包装
//     —— 宁可丢语义,也不能把口令留在错误链里。
func (e *ProxyError) Unwrap() error {
	if e.err == nil {
		return nil
	}
	var ue *url.Error
	if errors.As(e.err, &ue) && ue != nil {
		ue2 := *ue
		ue2.URL = RedactProxy(ue.URL)
		if ue2.Err != nil {
			ue2.Err = &proxyInnerErr{err: ue2.Err, text: proxyErrText(e.raw, ue2.Err)}
		}
		return &ue2
	}
	if e.Text == strings.TrimSpace(e.err.Error()) {
		return e.err
	}
	return &proxyInnerErr{err: e.err, text: e.Text}
}

// proxyInnerErr 是「文本已脱敏、**不再往下 Unwrap**」的内层错误。
//
// 为什么要有它:内层错误有时**不可复制**(上游的 errors.New),
// 而它的文本又**带凭据** ⇒ 交回原错误就等于把口令留在错误链里。
// ⇒ 交回它:文本是脱敏后的,Unwrap 返 nil(链到此为止)。
type proxyInnerErr struct {
	err  error
	text string
}

// Error 给出脱敏后的文本。
func (e *proxyInnerErr) Error() string { return e.text }

// Unwrap 返 nil —— 链到此为止(原错误不许再进链)。
func (e *proxyInnerErr) Unwrap() error { return nil }

// proxyErrText 把代理相关的底层错误文本抹成「不带凭据」的形状。
//
// 三步(从严):
//  1. **原始地址逐字**换成占位符 —— 上游是**原样回显**的,逐字替换就命中;
//     ⚠️ 这一步**兜得住「无协议写法」**(user:pass@host:port / host:port:user:pass)
//     —— 那种形态**不是 URL**,第 2 步的 URL 规则认不出来 ⇒ 只有逐字替换能挡住。
//  2. 文本里夹带的 **URL** 走 RedactProxy(全仓唯一的代理形状知识)
//     —— 兜住「换种写法」(地址被转义后逐字替换落空的那种);
//  3. 长得像凭据的东西(token= / password= / 邮箱 / JWT / cookie)
//     走 RedactSecrets —— 三个包**一律**过这一层。
//
// ⚠️ 第 2、3 步**合并成 RedactText** —— 「自由文本脱敏」全仓只有那一份
// (口径见 internal/util/text.go)⇒ 不许在这里另抄一份正则
// (两份手工对齐的实现迟早漂,漂的是**凭据面**上的东西)。
//
// ⚠️ 代价:地址在**理由**里被抹成占位符(诊断价值少一点)——
// 但消息里另外带着**脱敏后的地址**(host / 端口 / 用户名的形状都还在)
// ⇒ 排查时该看得到的信息一条没丢。
func proxyErrText(rawAddrs []string, err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	for _, addr := range rawAddrs {
		// ⚠️ 空串不能进 ReplaceAll —— 那会把每个字符之间都插上占位符。
		if addr == "" {
			continue
		}
		text = strings.ReplaceAll(text, addr, "<proxy>")
	}
	// ⚠️ 第 2、3 步**复用 RedactText** —— 「自由文本脱敏」全仓只有那一份。
	text = RedactText(text)
	return strings.TrimSpace(text)
}

// ProxyNotAppliedError 拼「代理没生效」那条错误 —— want 与 got **都**脱敏。
//
// ⚠️ 口径必须一致:want 脱敏,got 也必须脱敏 ——
// got 是上游 GetProxy() 给回来的值(回滚后可能是空串,也可能是别的地址),
// 它同样可能带 `user:pass@` 的**代理口令** ⇒ 原样拼进去就漏了。
//
// # 参数
//
//   - scope:包前缀("imgapi: " / "auth: " / "")—— 各包的文案**不许**统一,
//     下游文案与既有用例都依赖它。
//   - want / got:代理地址的**原始**形态(脱敏由 util 做)。
func ProxyNotAppliedError(scope, want, got string) error {
	return fmt.Errorf("%sproxy not applied (want %s, got %q)", scope, RedactProxy(want), RedactProxy(got))
}
