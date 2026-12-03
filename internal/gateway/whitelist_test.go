package gateway

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"gptrgtry/internal/pool"
)

// postFrom 发一次来自指定远端地址的 POST。
func postFrom(t *testing.T, s *Server, remoteAddr, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, ImagesPath, strings.NewReader(body))
	req.RemoteAddr = remoteAddr
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

// newWLServer 造一个装了白名单(可选装限流器)的网关。
func newWLServer(t *testing.T, p AccountPool, c ClientFactory, wl *Whitelist, lim *Limiter) *Server {
	t.Helper()
	s, err := NewServer(p, c, ServerOptions{
		Now:       func() time.Time { return fixedNow },
		Whitelist: wl,
		Limiter:   lim,
	})
	if err != nil {
		t.Fatalf("造网关: %v", err)
	}
	return s
}

// wlServer 造一个只装了白名单的网关(白名单条目非法时直接失败)。
func wlServer(t *testing.T, items []string, opts WhitelistOptions) *Server {
	t.Helper()
	wl, err := NewWhitelist(items, opts)
	if err != nil {
		t.Fatalf("造白名单: %v", err)
	}
	return newWLServer(t, &fakePool{account: pool.Account{ID: 7}}, okFactory(okClient()), wl, nil)
}

// T44.6 —— 不在名单里的 IP ⇒ 403 + ip_not_allowed,且不回显 IP。
func TestWhitelistRejectsUnknownIP(t *testing.T) {
	s := wlServer(t, []string{"192.0.2.1"}, WhitelistOptions{})
	rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("状态码 = %d,想要 403", rec.Code)
	}
	var resp ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应: %v", err)
	}
	if resp.Error.Type != kindIPNotAllowed {
		t.Fatalf("type = %q,想要 %q", resp.Error.Type, kindIPNotAllowed)
	}
	if resp.Error.Code != codeIPNotAllowed {
		t.Fatalf("code = %v,想要 %q", resp.Error.Code, codeIPNotAllowed)
	}
	// ⚠️ **不许回显 IP** —— IP 可伪造,回显只会告诉攻击者他被拒了。
	if strings.Contains(rec.Body.String(), "198.51.100.9") {
		t.Fatalf("响应里回显了客户端 IP: %s", rec.Body.String())
	}
}

// T44.7 —— 在名单里的 IP ⇒ 放行。
func TestWhitelistAllowsListedIP(t *testing.T) {
	s := wlServer(t, []string{"192.0.2.1"}, WhitelistOptions{})
	rec := postFrom(t, s, "192.0.2.1:1234", `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200", rec.Code)
	}
}

// T44.8 —— CIDR(v4):网段内放行,网段外拒绝。
func TestWhitelistMatchesIPv4CIDR(t *testing.T) {
	s := wlServer(t, []string{"192.0.2.0/24"}, WhitelistOptions{})
	if rec := postFrom(t, s, "192.0.2.55:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("网段内的地址被拒了,状态码 = %d", rec.Code)
	}
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("网段外的地址没被拒,状态码 = %d", rec.Code)
	}
}

// T44.9 —— CIDR(v6):网段内放行,网段外拒绝。
func TestWhitelistMatchesIPv6CIDR(t *testing.T) {
	s := wlServer(t, []string{"2001:db8::/32"}, WhitelistOptions{})
	if rec := postFrom(t, s, "[2001:db8::1]:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("v6 网段内的地址被拒了,状态码 = %d", rec.Code)
	}
	if rec := postFrom(t, s, "[2001:db9::1]:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("v6 网段外的地址没被拒,状态码 = %d", rec.Code)
	}
}

// T44.10 —— 空名单 ⇒ 放行一切(且只告警一次)。
func TestWhitelistEmptyListAllowsAll(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New(&buf, "", 0)
	s := wlServer(t, nil, WhitelistOptions{Logger: logger})
	for i := 0; i < 2; i++ {
		rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("空名单时请求被拒了,状态码 = %d", rec.Code)
		}
	}
	if !strings.Contains(buf.String(), "白名单为空") {
		t.Fatalf("空名单时没有告警,日志 = %q", buf.String())
	}
	if n := strings.Count(buf.String(), "白名单为空"); n != 1 {
		t.Fatalf("告警打了 %d 次,想要 1 次", n)
	}
}

// T44.11 —— 热更新:加一条 ⇒ 新 IP 放行。
func TestWhitelistHotUpdateAddsEntry(t *testing.T) {
	s := wlServer(t, []string{"192.0.2.1"}, WhitelistOptions{})
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("更新前不该放行,状态码 = %d", rec.Code)
	}
	wl := s.whitelist
	if err := wl.SetWhitelist([]string{"192.0.2.1", "198.51.100.9"}); err != nil {
		t.Fatalf("热更新: %v", err)
	}
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("更新后该放行,状态码 = %d", rec.Code)
	}
}

// T44.12 —— 热更新:删一条 ⇒ 原 IP 被拒。
func TestWhitelistHotUpdateRemovesEntry(t *testing.T) {
	s := wlServer(t, []string{"192.0.2.1", "198.51.100.9"}, WhitelistOptions{})
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("更新前该放行,状态码 = %d", rec.Code)
	}
	wl := s.whitelist
	if err := wl.SetWhitelist([]string{"192.0.2.1"}); err != nil {
		t.Fatalf("热更新: %v", err)
	}
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("更新后不该放行,状态码 = %d", rec.Code)
	}
}

// T44.13 —— 非法条目 ⇒ 报错且旧名单原样保留。
func TestWhitelistRejectsInvalidEntryAndKeepsOld(t *testing.T) {
	s := wlServer(t, []string{"192.0.2.1"}, WhitelistOptions{})
	wl := s.whitelist
	err := wl.SetWhitelist([]string{"192.0.2.1", "not-a-cidr/24"})
	if err == nil {
		t.Fatalf("非法网段却收下了")
	}
	// ⚠️ **错误里不许回显条目内容**。
	if strings.Contains(err.Error(), "not-a-cidr") {
		t.Fatalf("错误里回显了名单条目: %v", err)
	}
	// ⚠️ **旧名单原样还在**。
	if rec := postFrom(t, s, "192.0.2.1:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("旧名单没保留,状态码 = %d", rec.Code)
	}
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("旧名单没保留,状态码 = %d", rec.Code)
	}
}

// T44.14 —— 白名单在限流之前 ⇒ 被拒的请求不消耗限流令牌。
func TestWhitelistCheckHappensBeforeRateLimit(t *testing.T) {
	clk := newFakeClock()
	lim, err := NewLimiter(testLimitCfg(0.0001, 10), clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	wl, err := NewWhitelist([]string{"192.0.2.1"}, WhitelistOptions{})
	if err != nil {
		t.Fatalf("造白名单: %v", err)
	}
	s := newWLServer(t, &fakePool{account: pool.Account{ID: 7}}, okFactory(okClient()), wl, lim)
	rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("状态码 = %d,想要 403", rec.Code)
	}
	// ⚠️ **限流器一个桶都没建** —— 说明压根没走到限流那一步。
	if len(lim.buckets) != 0 {
		t.Fatalf("被白名单拒的请求还是走了限流(桶数 = %d)", len(lim.buckets))
	}
	if lim.global.tokens != float64(lim.cfg.GlobalBurst) {
		t.Fatalf("全局令牌被扣了: %v", lim.global.tokens)
	}
}

// T44.15 —— 白名单在取号之前 ⇒ 被拒的请求一个号都不领。
func TestWhitelistCheckHappensBeforeAcquire(t *testing.T) {
	p := &fakePool{account: pool.Account{ID: 7}}
	wl, err := NewWhitelist([]string{"192.0.2.1"}, WhitelistOptions{})
	if err != nil {
		t.Fatalf("造白名单: %v", err)
	}
	s := newWLServer(t, p, okFactory(okClient()), wl, nil)
	before := p.acquireCalls
	rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("状态码 = %d,想要 403", rec.Code)
	}
	if p.acquireCalls != before {
		t.Fatalf("被白名单拒的请求还是领了号(Acquire %d -> %d)", before, p.acquireCalls)
	}
}

// T44.16 —— 白名单不认 X-Forwarded-For。
func TestWhitelistIgnoresForwardedFor(t *testing.T) {
	s := wlServer(t, []string{"192.0.2.1"}, WhitelistOptions{})
	req := httptest.NewRequest(http.MethodPost, ImagesPath, strings.NewReader(`{"prompt":"一只猫"}`))
	req.RemoteAddr = "198.51.100.9:1234"
	req.Header.Set("X-Forwarded-For", "192.0.2.1")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("带 XFF 的请求不该被放行,状态码 = %d", rec.Code)
	}
}

// T44.17 —— 认不出客户端地址 ⇒ 拒绝。
func TestWhitelistDeniesUnparseableClientAddr(t *testing.T) {
	s := wlServer(t, []string{"192.0.2.1"}, WhitelistOptions{})
	rec := postFrom(t, s, "garbage", `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("认不出客户端地址却放行了,状态码 = %d", rec.Code)
	}
}

// T44.18 —— v4-mapped 归一化:两种写法判定一致。
func TestWhitelistNormalizesV4MappedAddr(t *testing.T) {
	s := wlServer(t, []string{"192.0.2.0/24"}, WhitelistOptions{})
	if rec := postFrom(t, s, "192.0.2.7:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("v4 写法被拒了,状态码 = %d", rec.Code)
	}
	if rec := postFrom(t, s, "[::ffff:192.0.2.7]:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("v4-mapped 写法被拒了,状态码 = %d", rec.Code)
	}
}

// T44.19 —— 白名单与限流看的是同一个地址。
func TestWhitelistAndLimiterShareClientAddr(t *testing.T) {
	clk := newFakeClock()
	lim, err := NewLimiter(testLimitCfg(0.0001, 10), clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	wl, err := NewWhitelist([]string{"192.0.2.0/24"}, WhitelistOptions{})
	if err != nil {
		t.Fatalf("造白名单: %v", err)
	}
	s := newWLServer(t, &fakePool{account: pool.Account{ID: 7}}, okFactory(okClient()), wl, lim)
	if rec := postFrom(t, s, "192.0.2.7:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200", rec.Code)
	}
	// ⚠️ **限流的桶键就是归一化后的地址** —— 两边同源。
	if _, ok := lim.buckets["192.0.2.7"]; !ok {
		t.Fatalf("限流的桶键不是归一化后的地址,桶 = %v", lim.buckets)
	}
}

// T44.21 —— 精确 IP 条目**剥掉 IPv6 zone**。
//
// ⚠️ **客户端侧的 zone 已被 clientAddr 剥掉** ⇒ 名单侧也要剥 ⇒ 两边口径一致。
func TestWhitelistStripsZoneFromExactEntry(t *testing.T) {
	s := wlServer(t, []string{"fe80::1%eth0"}, WhitelistOptions{})
	if rec := postFrom(t, s, "[fe80::1%eth0]:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("带 zone 的精确条目没匹配上,状态码 = %d", rec.Code)
	}
}

// T44.23 —— **迟到的**空名单告警(快照已过期)⇒ **不误报、也不置位**。
//
// ⚠️ **置位比误报更危险** —— 误报把「已经告警过空」置上,
// 下一次**真变空**就不告警了 ⇒ **静默 fail-open** 复现。
//
// ⚠️ **白盒用例**:同包测试**直接驱动内部状态**,把那个窄窗口**确定性地**复现出来
// (压测式的并发用例会 flaky ⇒ 钉不住)。
func TestWhitelistDoesNotWarnOnStaleEmptySnapshot(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New(&buf, "", 0)
	wl, err := NewWhitelist(nil, WhitelistOptions{Logger: logger})
	if err != nil {
		t.Fatalf("造白名单: %v", err)
	}
	// ⚠️ **模拟**「Allowed 取到空快照 ⇒ 然后名单被推成非空 ⇒ 才轮到 warnEmpty 取锁」。
	entries, err := parseWhitelistEntries([]string{"192.0.2.1"})
	if err != nil {
		t.Fatalf("造条目: %v", err)
	}
	wl.mu.Lock()
	wl.entries = entries
	wl.mu.Unlock()
	// 这次 warnEmpty 看到的名单**非空** ⇒ 不该告警、也不该置位。
	wl.warnEmpty()
	if strings.Contains(buf.String(), "白名单为空") {
		t.Fatalf("名单其实非空却告警了,日志 = %q", buf.String())
	}
	// ⚠️ **关键**:因为没有置位,下一次**真变空**必须**再**告警。
	if err := wl.SetWhitelist(nil); err != nil {
		t.Fatalf("热更新: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, ImagesPath, strings.NewReader(`{"prompt":"一只猫"}`))
	req.RemoteAddr = "198.51.100.9:1234"
	if !wl.Allowed(req) {
		t.Fatalf("空名单时不该拒绝")
	}
	if n := strings.Count(buf.String(), "白名单为空"); n != 1 {
		t.Fatalf("真变空后告警了 %d 次,想要 1 次", n)
	}
}

// T44.22 —— 名单「空 → 有 → 空」⇒ **第二次变空要再告警一次**。
//
// ⚠️ **白名单静默 fail-open 必须看得见** —— 只告警「一辈子一次」的话,
// 「空 → 有 → 空」的第二次变空就是**静默失效**,日志里一条新告警都没有。
func TestWhitelistWarnsAgainWhenListBecomesEmpty(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New(&buf, "", 0)
	s := wlServer(t, nil, WhitelistOptions{Logger: logger})
	// 第一次为空 ⇒ 告警一次。
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("空名单时请求被拒了,状态码 = %d", rec.Code)
	}
	if n := strings.Count(buf.String(), "白名单为空"); n != 1 {
		t.Fatalf("第一次为空时告警打了 %d 次,想要 1 次", n)
	}
	// 推一份有效名单 ⇒ 名单生效。
	if err := s.whitelist.SetWhitelist([]string{"192.0.2.1"}); err != nil {
		t.Fatalf("热更新: %v", err)
	}
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("名单生效后不该放行,状态码 = %d", rec.Code)
	}
	// 再清空 ⇒ 必须**再**告警一次。
	if err := s.whitelist.SetWhitelist(nil); err != nil {
		t.Fatalf("热更新: %v", err)
	}
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("名单又空了却没放行,状态码 = %d", rec.Code)
	}
	if n := strings.Count(buf.String(), "白名单为空"); n != 2 {
		t.Fatalf("第二次变空后告警一共打了 %d 次,想要 2 次", n)
	}
}

// T44.20 —— 精确身份条目生效(P4-5 的接入口)。
func TestWhitelistMatchesExactIdentity(t *testing.T) {
	key := func(r *http.Request) (netip.Addr, string, error) {
		return netip.Addr{}, "tok_abc", nil
	}
	s := wlServer(t, []string{"tok_abc"}, WhitelistOptions{Key: key})
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("身份匹配却没放行,状态码 = %d", rec.Code)
	}
	s2 := wlServer(t, []string{"tok_xyz"}, WhitelistOptions{Key: key})
	if rec := postFrom(t, s2, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("身份不匹配却放行了,状态码 = %d", rec.Code)
	}
}
