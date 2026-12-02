package proxy

import (
	"context"
	"strings"
	"testing"
)

// allocFakeProvider 是给分配器测试用的假代理来源。
//
// ⚠️ 为什么要自己写一个而不是复用 pool_test.go 里的 fakeProvider:
// 那个的 Source 是空的,而本文件要验「分配器返回的身份是空串」
// —— 假来源必须带**非空** Source,否则「把 Source 当身份返回」这种改坏
// 在测试里是**测不出来的**。
type allocFakeProvider struct {
	urls []string
	idx  int
}

func (f *allocFakeProvider) Next(ctx context.Context) (*Proxy, error) {
	if len(f.urls) == 0 {
		return nil, ErrPoolExhausted
	}
	u := f.urls[f.idx%len(f.urls)]
	f.idx++
	return &Proxy{URL: u, Source: "file:" + u}, nil
}

func (f *allocFakeProvider) Len() int { return len(f.urls) }

func (f *allocFakeProvider) Close() error { return nil }

// stickyCfg 是测试用的粘性网关配置(端点只是拼 URL 用,测试不连网)。
func stickyCfg() StickyConfig {
	return StickyConfig{
		Endpoint: "http://127.0.0.1:2260",
		Token:    "test-proxy-token",
	}
}

// T1.8 同一 email 重复分配 ⇒ 身份与 URL 都必须一样。
//
// ⚠️ 这是「每账号一个固定出口」的基础:身份变了,出口就变了。
func TestEmailAllocator_SameEmailSameIdentity(t *testing.T) {
	a := NewEmailAllocator(stickyCfg())
	ctx := context.Background()

	url1, id1, err := a.Allocate(ctx, "same@example.com")
	if err != nil {
		t.Fatalf("第一次 Allocate: %v", err)
	}
	url2, id2, err := a.Allocate(ctx, "same@example.com")
	if err != nil {
		t.Fatalf("第二次 Allocate: %v", err)
	}
	if id1 == "" {
		t.Fatal("身份是空的")
	}
	if id1 != id2 {
		t.Errorf("同一 email 两次的身份不同: %q / %q", id1, id2)
	}
	if url1 != url2 {
		t.Errorf("同一 email 两次的 URL 不同: %q / %q", url1, url2)
	}
}

// T1.9 不同 email ⇒ 身份必须不同(否则两个号挤在同一个出口上)。
func TestEmailAllocator_DifferentEmailDifferentIdentity(t *testing.T) {
	a := NewEmailAllocator(stickyCfg())
	ctx := context.Background()

	_, id1, err := a.Allocate(ctx, "one@example.com")
	if err != nil {
		t.Fatalf("第一个 Allocate: %v", err)
	}
	_, id2, err := a.Allocate(ctx, "two@example.com")
	if err != nil {
		t.Fatalf("第二个 Allocate: %v", err)
	}
	if id1 == id2 {
		t.Errorf("两个不同 email 的身份相同: %q", id1)
	}
}

// T1.10 默认身份模板下,身份是哈希派生的 —— 不能把原始邮箱塞进代理认证里。
//
// ⚠️ 邮箱出现在身份里 = 代理网关的日志里就有邮箱;而且带 @ 和 .
// 的串在代理认证里容易被别的东西混在一起。
func TestEmailAllocator_DefaultIdentityIsHashed(t *testing.T) {
	a := NewEmailAllocator(stickyCfg())
	ctx := context.Background()

	const email = "hash-me@example.com"
	url, id, err := a.Allocate(ctx, email)
	if err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	if !strings.HasPrefix(id, "acct-") {
		t.Errorf("身份 = %q,想要以 %q 开头", id, "acct-")
	}
	if strings.Contains(id, email) {
		t.Errorf("身份里出现了原始邮箱: %q", id)
	}
	if strings.Contains(url, email) {
		t.Errorf("URL 里出现了原始邮箱: %q", url)
	}
}

// T1.11 端点写错时报错,错误文本**不许**带出口令。
//
// ⚠️ 代理 URL 里通常带口令 ⇒ 错误文本里出现口令 = 凭据泄漏。
//
// ⚠️⚠️ **endpoint 必须内嵌凭据**:口令**不在这条路径上**时,
// 「文本不含口令」是**恒真**的断言(恒绿)⇒ 验不到任何东西,却给人
// 「口令泄漏这条路验过了」的错觉(账本 M153)。
// 这里让口令**真的进过**那条会报错的路:地址里带 user:口令@,
// 再让端口非法 ⇒ url.Parse 失败 ⇒ 走的是「剥掉地址」的 parseReason。
//
// ⚠️ 断言守的是「**带口令的那一整段**」(user:<token>)不许出现,
// **不是**「用户名不许出现」—— 契约(L4)允许**已脱敏**的 URL
// (Redact() 把口令抹成 xxxxx,host 与端口原样保留)⇒
// 「user:xxxxx」按契约是允许的,拿它当违规就守了一条契约之外的规则(账本 M162)。
// ⚠️ 也**不许**用 "user:" 这种通用子串:将来任何英文错误文本里出现它都会误炸。
func TestEmailAllocator_ConfigErrorDoesNotLeakToken(t *testing.T) {
	const token = "test-proxy-token-secret"
	cfg := StickyConfig{
		// 内嵌凭据 + 非法端口 ⇒ url.Parse 会失败,错误里**本可以**带出整条地址。
		Endpoint: "http://user:" + token + "@127.0.0.1:not-a-port",
		Token:    token,
	}
	a := NewEmailAllocator(cfg)

	_, _, err := a.Allocate(context.Background(), "leak@example.com")
	if err == nil {
		t.Fatal("端点写错时想要报错,却成功了")
	}
	if strings.Contains(err.Error(), token) {
		t.Errorf("错误文本里出现了口令: %v", err)
	}
	// 守的是「带口令的那一整段内嵌凭据」,不是「用户名」本身。
	// ⚠️ 这条**被上一条蕴含**(含 token ⇒ 必然含 "user:"+token),
	// 是把契约那句话钉住的**冗余断言**,**不是**第二条独立防线(M167)。
	if strings.Contains(err.Error(), "user:"+token) {
		t.Errorf("错误文本里出现了带口令的内嵌凭据: %v", err)
	}
}

// T1.12 代理池分配器:拿到池子里的那条 URL,身份留空。
//
// ⚠️ 身份留空是有意的:文件/API 源没有「身份决定出口」这回事,
// 绑定关系由**代理 URL 本身**承担(代理 URL 里带凭据,本身就是绑定)。
func TestPoolAllocator_ReturnsURLFromPool(t *testing.T) {
	p := NewPool(
		&allocFakeProvider{urls: []string{"http://127.0.0.1:8080"}},
		PoolConfig{},
	)
	a := NewPoolAllocator(p)

	url, id, err := a.Allocate(context.Background(), "pool@example.com")
	if err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	if url != "http://127.0.0.1:8080" {
		t.Errorf("URL = %q,想要 %q", url, "http://127.0.0.1:8080")
	}
	if id != "" {
		t.Errorf("身份 = %q,想要空串", id)
	}
}

// T1.13 池子是 nil 时要报错,**不能 panic**。
func TestPoolAllocator_NilPoolErrors(t *testing.T) {
	a := NewPoolAllocator(nil)

	url, id, err := a.Allocate(context.Background(), "nil@example.com")
	if err == nil {
		t.Fatal("池子是 nil 时想要报错,却成功了")
	}
	if url != "" || id != "" {
		t.Errorf("出错时不该返回绑定: %q / %q", url, id)
	}
}
