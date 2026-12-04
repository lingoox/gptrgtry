package imgapi

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// ─── 正文文案分类 ─────────────────────────────────────────────
//
// 上游的失败有两种形态:HTTP 状态码,和「HTTP 200 但正文是拒绝文案」。
// 这里守的是第二种 —— 额度用完 / 内容策略拒绝都是普通 assistant 消息。
//
// ⚠️ **文案形态未实测**,以规格 §3.4 引用的 magpie 观察为准;真实样本见 P2-7。

// 额度用完的文案必须判成额度用完,**不能**判成策略拒绝。
//
// ⚠️ 这条用例的文案**同时含额度标记与策略标记** ——
// 只用一句纯额度文案是测不出「判定顺序」的:两条规则都没命中策略表时,
// 顺序对调也不会变色(恒真用例)。所以这里故意让两条规则都能命中,
// 顺序对调 → 这条必须变红。
func TestClassifyText_QuotaBeforePolicy(t *testing.T) {
	msg := "图像生成请求上限已达到,你的额度将在 3 小时后重置,这次请求也违反了内容政策。"
	err := classifyText(msg)
	if err == nil {
		t.Fatal("应该识别出额度用完")
	}
	if !isKind(err, ErrQuotaExhausted) {
		t.Errorf("判成了 %v,想要额度用完", err)
	}
	// 重置时长要被解析出来
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("错误类型不对:%T", err)
	}
	if e.ResetAt.IsZero() {
		t.Error("ResetAt 没解析出来")
	}
	if d := resetAfterDuration(msg); d != 3*time.Hour {
		t.Errorf("resetAfterDuration=%v,想要 3h", d)
	}
}

// 纯额度文案(不带任何策略词)也要判成额度用完。
func TestClassifyText_PureQuota(t *testing.T) {
	msg := "图像生成请求上限已达到,你的额度将在 3 小时后重置。"
	err := classifyText(msg)
	if err == nil {
		t.Fatal("应该识别出额度用完")
	}
	if !isKind(err, ErrQuotaExhausted) {
		t.Errorf("判成了 %v,想要额度用完", err)
	}
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("错误类型不对:%T", err)
	}
	if e.ResetAt.IsZero() {
		t.Fatal("ResetAt 没解析出来")
	}
	// ResetAt 应该落在「现在 + 3 小时」附近(容 1 分钟)。
	want := time.Now().Add(3 * time.Hour)
	if d := e.ResetAt.Sub(want); d > time.Minute || d < -time.Minute {
		t.Errorf("ResetAt=%v,想要约 %v", e.ResetAt, want)
	}
}

// 策略拒绝不能被误判成额度用完。
func TestClassifyText_ContentPolicy(t *testing.T) {
	msg := "抱歉,我不能帮助生成这个内容,它违反了内容政策。"
	err := classifyText(msg)
	if err == nil {
		t.Fatal("应该识别出策略拒绝")
	}
	if !isKind(err, ErrContentPolicy) {
		t.Errorf("判成了 %v,想要策略拒绝", err)
	}
}

// 英文的策略拒绝也要认。
func TestClassifyText_EnglishPolicy(t *testing.T) {
	msg := "I'm sorry, I can't help with that request. It violates our content policy."
	err := classifyText(msg)
	if err == nil {
		t.Fatal("应该识别出策略拒绝")
	}
	if !isKind(err, ErrContentPolicy) {
		t.Errorf("判成了 %v,想要策略拒绝", err)
	}
}

// 笼统的「不能生成」既不是额度也不是策略 —— 不能瞎判。
func TestClassifyText_GenericIsNotClassified(t *testing.T) {
	if err := classifyText("暂时不能生成这张图片"); err != nil {
		t.Errorf("笼统文案不该被分类,拿到 %v", err)
	}
}

// 普通正文不能被误判。
func TestClassifyText_NormalTextIsNotClassified(t *testing.T) {
	if err := classifyText("这是一只坐在窗台上的橘猫,阳光照在它身上。"); err != nil {
		t.Errorf("正常正文不该被分类,拿到 %v", err)
	}
}

func TestClassifyText_Empty(t *testing.T) {
	if err := classifyText(""); err != nil {
		t.Errorf("空文本不该报错,拿到 %v", err)
	}
	if err := classifyText("   \n\t "); err != nil {
		t.Errorf("空白文本不该报错,拿到 %v", err)
	}
}

// 英文文案也要认。
func TestClassifyText_EnglishQuota(t *testing.T) {
	err := classifyText("You have reached your image generation limit for today.")
	if err == nil {
		t.Fatal("应该识别出额度用完")
	}
	if !isKind(err, ErrQuotaExhausted) {
		t.Errorf("判成了 %v,想要额度用完", err)
	}
}

// 关键词被拆到两个 text part 里也要能命中。
//
// ⚠️ collectText 是**无分隔符**拼接的(刻意的:上游流式吐字,
// 一个词被拆到两个 part 里是常态)。所以「用量」+「上限」要能拼回「用量上限」。
func TestClassifyText_SplitKeywordAcrossParts(t *testing.T) {
	// 模拟 collectText 的无分隔符拼接。
	joined := "图像生成请求上" + "限已达到"
	err := classifyText(joined)
	if err == nil {
		t.Fatal("拆开的关键词应该能命中")
	}
	if !isKind(err, ErrQuotaExhausted) {
		t.Errorf("判成了 %v,想要额度用完", err)
	}
}

// 无分隔符拼接**不能**造出假命中。
//
// 表里只放成句短语(不放裸词「额度」),所以「额度」+「没问题」不该命中。
// 这条守着的是「不要往关键词表里堆裸词」这条纪律。
func TestClassifyText_NoFalseHitFromConcatenation(t *testing.T) {
	joined := "额度" + "没问题,可以继续生成"
	if err := classifyText(joined); err != nil {
		t.Errorf("拼接出来的假相邻不该被分类,拿到 %v", err)
	}
}

// 解析不出重置时长时,ResetAt 必须留空 —— 不能设成 now。
//
// 设成 now 等于告诉账号池「额度现在就好了」,会把这个号立刻拉起来再失败一次。
func TestClassifyText_NoResetAtWhenDurationMissing(t *testing.T) {
	err := classifyText("图像生成请求上限已达到。")
	if err == nil {
		t.Fatal("应该识别出额度用完")
	}
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("错误类型不对:%T", err)
	}
	if !e.ResetAt.IsZero() {
		t.Errorf("ResetAt=%v,应该留空", e.ResetAt)
	}
	if d := resetAfterDuration("图像生成请求上限已达到。"); d != 0 {
		t.Errorf("resetAfterDuration=%v,想要 0", d)
	}
}

// 重置时长的单位换算。
func TestResetAfterDuration(t *testing.T) {
	cases := []struct {
		text string
		want time.Duration
	}{
		{"额度将在 3 小时后重置", 3 * time.Hour},
		{"额度将在 45 分钟后重置", 45 * time.Minute},
		{"额度将在 30 秒后重置", 30 * time.Second},
		{"额度将在 2 天后重置", 48 * time.Hour},
		{"额度将在 1 周后重置", 7 * 24 * time.Hour},
		{"额度将在 2 小时之后重置", 2 * time.Hour},
		{"your quota resets in 3 hours", 3 * time.Hour},
		{"your quota resets in 30 minutes", 30 * time.Minute},
		// 没有「重置」两个字就不算重置时长。
		{"处理这个请求用了 5 秒", 0},
		// 英文形态必须附近有 reset,否则时长不算重置时长。
		{"the request took 5 seconds", 0},
		// 完全没有时长。
		{"额度用完了", 0},
	}
	for _, c := range cases {
		if got := resetAfterDuration(c.text); got != c.want {
			t.Errorf("resetAfterDuration(%q)=%v,想要 %v", c.text, got, c.want)
		}
	}
}

// 错误文本里的上游正文要截断(别让错误无限膨胀)。
func TestClassifyText_MessageIsTruncated(t *testing.T) {
	msg := "图像生成请求上限已达到。" + strings.Repeat("啊", 1000)
	err := classifyText(msg)
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("错误类型不对:%T", err)
	}
	if n := len([]rune(e.Message)); n > 301 {
		t.Errorf("Message 有 %d 个 rune,应该截断到 300", n)
	}
}

// 错误文本里不能回显凭据。
//
// 截断**不等于**脱敏 —— 上游正文是上游可控的,
// 万一它把 token/cookie/邮箱回显出来,原样进错误文本就等于抄进了账号池日志。
func TestClassifyText_MessageRedactsCredentials(t *testing.T) {
	msg := "图像生成请求上限已达到。token=test-access-token-0123456789 不能用了," +
		"会话 eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ0ZXN0In0.c2lnbmF0dXJlMTIz 不能用了," +
		"邮箱 tester@example.com。"
	err := classifyText(msg)
	if err == nil {
		t.Fatal("应该识别出额度用完")
	}
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("错误类型不对:%T", err)
	}
	secrets := []string{
		"test-access-token-0123456789",
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ0ZXN0In0.c2lnbmF0dXJlMTIz",
		"tester@example.com",
	}
	for _, secret := range secrets {
		if strings.Contains(e.Message, secret) {
			t.Errorf("错误文本里带出了凭据 %q:%s", secret, e.Message)
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("err.Error() 里带出了凭据 %q:%s", secret, err.Error())
		}
	}
}

// 关键词表里不许出现裸词 —— 否则无分隔符拼接会造出假命中。
func TestMarkers_ArePhrasesNotBareWords(t *testing.T) {
	// 「违反」是规格 §3.4 直接引用的 magpie 观察词(不是本卡自己加的裸词),
	// 所以给它开个口子;其余一律不许是 2 字以内的裸词。
	allow := map[string]bool{"违反": true}
	for _, m := range quotaMarkers {
		if len([]rune(m)) <= 2 && !allow[m] {
			t.Errorf("额度表里出现了裸词 %q", m)
		}
	}
	for _, m := range policyMarkers {
		if len([]rune(m)) <= 2 && !allow[m] {
			t.Errorf("策略表里出现了裸词 %q", m)
		}
	}
	// 笼统短语不许出现在策略表里(magpie 踩过的坑)。
	for _, bad := range []string{"不能生成", "无法生成", "生成失败", "出错了"} {
		for _, m := range policyMarkers {
			if strings.Contains(m, bad) {
				t.Errorf("策略表里不许放笼统短语 %q(在 %q 里)", bad, m)
			}
		}
	}
	// 额度表里不许放会误判成策略的笼统短语。
	for _, bad := range []string{"不能生成", "无法生成"} {
		for _, m := range quotaMarkers {
			if strings.Contains(m, bad) {
				t.Errorf("额度表里不许放笼统短语 %q(在 %q 里)", bad, m)
			}
		}
	}
}

func TestContainsAny(t *testing.T) {
	if !containsAny("abcDEF", []string{"abc"}) {
		t.Error("应该命中")
	}
	if containsAny("abcdef", []string{"xyz"}) {
		t.Error("不该命中")
	}
	if containsAny("", []string{"abc"}) {
		t.Error("空串不该命中")
	}
}

func TestKindForStatus(t *testing.T) {
	cases := map[int]error{
		401: ErrUnauthorized,
		403: ErrForbidden,
		429: ErrRateLimited,
	}
	for status, want := range cases {
		if got := kindForStatus(status); got != want {
			t.Errorf("status %d → %v,想要 %v", status, got, want)
		}
	}
	// 非语义化的状态码不该硬套一个分类。
	if got := kindForStatus(500); got != nil {
		t.Errorf("status 500 → %v,想要 nil", got)
	}
}

func TestError_Unwrap(t *testing.T) {
	err := &Error{Kind: ErrRateLimited, Status: 429}
	if !errors.Is(err, ErrRateLimited) {
		t.Error("errors.Is 认不出来")
	}
	if !strings.Contains(err.Error(), "限流") {
		t.Errorf("错误文本=%q", err.Error())
	}
}

// ─── 修复轮 1 新增 ───────────────────────────────────────────

// 凭据的**实际值**一个字符都不许留在输出里。
//
// ⚠️ 断言查的是**值**,不是「"***" 出现没出现」——
// 评审实测过:只查 "***" 的话,「authorization=*** s3cr3tvalue123」
// 这种「真 token 被孤立出来」的情况照样能过。
func TestRedactSecrets_SecretValuesAreGone(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		secret string
	}{
		{
			name:   "Authorization + Bearer(不透明 token)",
			text:   "Authorization: Bearer s3cr3tvalue123",
			secret: "s3cr3tvalue123",
		},
		{
			// 短 token 也得没 —— 门槛高一点就会漏。
			name:   "authorization + Bearer 短 token",
			text:   "authorization: Bearer abc",
			secret: "abc",
		},
		{
			name:   "Cookie",
			text:   "Cookie: sessionvalue123",
			secret: "sessionvalue123",
		},
		{
			name:   "cookie 多段值",
			text:   "Cookie: sid=abc123456; other=zzz987654",
			secret: "zzz987654",
		},
		{
			name:   "token 标签",
			text:   "token: test-access-token",
			secret: "test-access-token",
		},
		{
			name:   "JWT",
			text:   "会话 eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ0ZXN0In0.c2lnbmF0dXJlMTIz 不能用了",
			secret: "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ0ZXN0In0.c2lnbmF0dXJlMTIz",
		},
		{
			name:   "邮箱",
			text:   "邮箱 tester@example.com。",
			secret: "tester@example.com",
		},
		{
			// 没有标签的裸 Bearer —— 这条专门咬住 bearerSecretRe。
			name:   "无标签的 Bearer",
			text:   "上游说 Bearer baretokenvalue123 已经失效了",
			secret: "baretokenvalue123",
		},
	}
	for _, c := range cases {
		out := redactSecrets(c.text)
		if strings.Contains(out, c.secret) {
			t.Errorf("%s:输出里还留着凭据 %q:%s", c.name, c.secret, out)
		}
	}
}

// 脱敏之后的值必须**进不了**错误文本(err.Error() 走的是同一份 Message)。
func TestRedactSecrets_SecretNotInErrorText(t *testing.T) {
	text := "图像生成请求上限已达到。Authorization: Bearer s3cr3tvalue123"
	err := classifyText(text)
	if err == nil {
		t.Fatal("应该识别出额度用完")
	}
	if strings.Contains(err.Error(), "s3cr3tvalue123") {
		t.Errorf("err.Error() 里带出了凭据:%s", err.Error())
	}
}

// 英文重置时长必须**紧跟在 reset 之后** —— 别处出现的时长不算。
//
// 评审实测过的坏例子:"Your quota resets tomorrow. The request took 5 seconds."
// 在「全文第一个时长」的做法下会解析成 5 秒 ——
// 那等于告诉账号池「额度耗尽的号 5 秒后可用」,是卡片「坑」段点名的最坏误判。
func TestResetAfterDuration_EnglishMustBeAdjacentToReset(t *testing.T) {
	cases := []struct {
		text string
		want time.Duration
	}{
		{"Your quota resets in 3 hours.", 3 * time.Hour},
		{"Processing took 2 hours. Your quota resets in 3 days.", 72 * time.Hour},
		// 「tomorrow」不猜 —— 宁可给 0(交给账号池的保守冷却兜底)。
		{"Your quota resets tomorrow. The request took 5 seconds.", 0},
		{"The request took 5 seconds.", 0},
		// reset 与时长之间隔了一个句号 → 不算邻近。
		{"Your quota resets. The request took 5 seconds.", 0},
	}
	for _, c := range cases {
		if got := resetAfterDuration(c.text); got != c.want {
			t.Errorf("resetAfterDuration(%q)=%v,想要 %v", c.text, got, c.want)
		}
	}
}

// 「3 小时内重置」不是「3 小时后重置」—— 偏短的时长是有害方向。
func TestResetAfterDuration_RejectsShorterDirection(t *testing.T) {
	if d := resetAfterDuration("你的额度将在 3 小时内重置。"); d != 0 {
		t.Errorf("resetAfterDuration=%v,想要 0(「小时内」是偏短方向)", d)
	}
	// 「3 小时后重置」仍然要认 —— 别把好的那条也堵掉。
	if d := resetAfterDuration("你的额度将在 3 小时后重置。"); d != 3*time.Hour {
		t.Errorf("resetAfterDuration=%v,想要 3h", d)
	}
}

// 规格 §3.4 点名的词**必须在表里** —— 谁删了表都会变红。
//
// 之前的 TestMarkers_ArePhrasesNotBareWords 只查「不该有什么」,
// 从不查「该有什么」:把 policyMarkers 里的「违反」删掉,全包测试照样绿。
func TestMarkers_ContainSpecWords(t *testing.T) {
	quotaSpec := []string{"图像生成请求上限", "用量上限"}
	for _, m := range quotaSpec {
		if !markerListHas(quotaMarkers, m) {
			t.Errorf("额度表里没有规格 §3.4 点名的词 %q", m)
		}
	}
	policySpec := []string{"内容政策", "防护限制", "违反"}
	for _, m := range policySpec {
		if !markerListHas(policyMarkers, m) {
			t.Errorf("策略表里没有规格 §3.4 点名的词 %q", m)
		}
	}
}

// markerListHas 判断标记表里有没有某个词。
func markerListHas(list []string, m string) bool {
	for _, x := range list {
		if x == m {
			return true
		}
	}
	return false
}

// snippet 的边界:恰好 n 不截断,超过 n 截断且不劈开 UTF-8。
func TestSnippet_Boundaries(t *testing.T) {
	// 恰好等于 n:不截断。
	if got := snippet([]byte("abcde"), 5); got != "abcde" {
		t.Errorf("snippet=%q,想要 %q", got, "abcde")
	}
	// 超过 n:截断到 n 个 rune,加省略号。
	if got := snippet([]byte("abcdef"), 5); got != "abcde…" {
		t.Errorf("snippet=%q,想要 %q", got, "abcde…")
	}
	// 多字节字符当边界 —— 不能劈开 UTF-8。
	got := snippet([]byte("🐱🐱🐱"), 2)
	if got != "🐱🐱…" {
		t.Errorf("snippet=%q,想要 %q", got, "🐱🐱…")
	}
	if !utf8.ValidString(got) {
		t.Errorf("snippet 截出了非法 UTF-8:%q", got)
	}
	// 两端空白先去掉。
	if got := snippet([]byte("  ab  "), 5); got != "ab" {
		t.Errorf("snippet=%q,想要 %q", got, "ab")
	}
}

// Error.Error() 的各分支:Status / RetryAfter / ResetAt / Message 各自出现时都要在文本里。
func TestError_Error_Branches(t *testing.T) {
	e := &Error{Kind: ErrUnauthorized, Status: 401}
	if !strings.Contains(e.Error(), "HTTP 401") {
		t.Errorf("Status 没进错误文本:%q", e.Error())
	}

	e = &Error{Kind: ErrRateLimited, RetryAfter: 90 * time.Second}
	if !strings.Contains(e.Error(), "retry_after=1m30s") {
		t.Errorf("RetryAfter 没进错误文本:%q", e.Error())
	}

	ts := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	e = &Error{Kind: ErrQuotaExhausted, ResetAt: ts}
	if !strings.Contains(e.Error(), "reset_at=2026-12-01T08:00:00Z") {
		t.Errorf("ResetAt 没进错误文本:%q", e.Error())
	}

	e = &Error{Kind: ErrContentPolicy, Message: "上游正文"}
	if !strings.Contains(e.Error(), ": 上游正文") {
		t.Errorf("Message 没进错误文本:%q", e.Error())
	}

	// 四个可选字段都没有时,只出主分支。
	e = &Error{Kind: ErrForbidden}
	if e.Error() != ErrForbidden.Error() {
		t.Errorf("错误文本=%q,想要 %q", e.Error(), ErrForbidden.Error())
	}
}

// ─── 修复轮 2:HTTP 错误链路的脱敏 ────────────────────────────

// httpError 造出来的 *Error ⇒ err.Error() ⇒ 里面**没有凭据**。
//
// ⚠️ 断言查的是**凭据的实际值**,不是「"***" 出现没出现」。
//
// 为什么这条重要:`Error.Message` 会经 err.Error() 进**账号池日志** ——
// 上游 4xx 的 body 若回显了请求里的 Authorization / Cookie / 邮箱,
// 原样回显就等于把凭据抄进日志(全局硬约束第 1 条)。
func TestHTTPError_RedactsSecretsFromBody(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		secret string
	}{
		{
			name:   "Authorization + Bearer",
			body:   "Authorization: Bearer s3cr3tvalue123",
			secret: "s3cr3tvalue123",
		},
		{
			name:   "Cookie",
			body:   "Cookie: sessionvalue123",
			secret: "sessionvalue123",
		},
		{
			name:   "token 标签",
			body:   "token: test-access-token",
			secret: "test-access-token",
		},
		{
			name:   "邮箱",
			body:   "上游说这个账号 user@example.com 已被封禁",
			secret: "user@example.com",
		},
		{
			name:   "JWT",
			body:   "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.sig",
			secret: "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.sig",
		},
	}
	// httpError 不用 client 的任何字段 —— 直接给一个零值 client,
	// 这样这条用例**一个网络包都不发**。
	c := &Client{}
	for _, tc := range cases {
		err := c.httpError("/backend-api/f/conversation", http.StatusBadRequest, nil, []byte(tc.body))
		out := err.Error()
		if strings.Contains(out, tc.secret) {
			t.Errorf("%s:错误文本里带出了凭据 %q:%s", tc.name, tc.secret, out)
		}
		// 顺便确认错误文本本身还在(别把整个 Message 抹空了)。
		if !strings.Contains(out, "/backend-api/f/conversation") {
			t.Errorf("%s:路径不该被抹掉:%s", tc.name, out)
		}
	}
}

// 脱敏**不许**影响 RetryAfter 的计算。
//
// retryAfter(header, raw) 用的是**原始 body** —— 脱敏只该作用于 Message。
// 要是把 raw 本身换成脱敏后的版本,冷却时长就可能算错。
func TestHTTPError_RetryAfterNotAffectedByRedaction(t *testing.T) {
	c := &Client{}

	// ① 响应头给 Retry-After。
	h := http.Header{}
	h.Set("Retry-After", "90")
	err := c.httpError("/backend-api/f/conversation", http.StatusTooManyRequests, h,
		[]byte(`{"detail":"token: test-access-token 被拒绝了"}`))
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("错误类型不对:%T", err)
	}
	if e.RetryAfter != 90*time.Second {
		t.Errorf("RetryAfter=%v,想要 90s", e.RetryAfter)
	}
	if strings.Contains(e.Message, "test-access-token") {
		t.Errorf("错误文本里带出了凭据:%s", e.Message)
	}

	// ② body 顶层字段给重试时长(响应头没有)。
	err = c.httpError("/backend-api/f/conversation", http.StatusTooManyRequests, http.Header{},
		[]byte(`{"detail":"authorization: Bearer s3cr3tvalue123","retry_after":30}`))
	if !errors.As(err, &e) {
		t.Fatalf("错误类型不对:%T", err)
	}
	if e.RetryAfter != 30*time.Second {
		t.Errorf("RetryAfter=%v,想要 30s", e.RetryAfter)
	}
	if strings.Contains(e.Message, "s3cr3tvalue123") {
		t.Errorf("错误文本里带出了凭据:%s", e.Message)
	}

	// ③ ★ 凭据在**顶层字段**时,脱敏会把 body 弄成**非法 JSON**:
	//    `{"token":"sk-abcdef123456","retry_after":30}` 脱敏后是
	//    `{"token=***,"retry_after":30}` —— unmarshal 失败 ⇒ 冷却时长
	//    **静默变成 0** ⇒ 额度耗尽的号 0 秒后又被拉起来。
	//    这条用例同时守住两件事:脱敏生效 **且** 脱敏没伤到 JSON 解析。
	err = c.httpError("/backend-api/f/conversation", http.StatusTooManyRequests, http.Header{},
		[]byte(`{"token":"sk-abcdef123456","retry_after":30}`))
	if !errors.As(err, &e) {
		t.Fatalf("错误类型不对:%T", err)
	}
	if e.RetryAfter != 30*time.Second {
		t.Errorf("RetryAfter=%v,想要 30s(脱敏后的 body 不是合法 JSON,解析会失败)", e.RetryAfter)
	}
	if strings.Contains(e.Error(), "sk-abcdef123456") {
		t.Errorf("错误文本里带出了凭据:%s", e.Error())
	}

	// ④ 纯 JSON、顶层没有任何凭据字段 —— 解析路径本身没被改坏。
	err = c.httpError("/backend-api/f/conversation", http.StatusTooManyRequests, http.Header{},
		[]byte(`{"detail":"quota exceeded","retry_after":30}`))
	if !errors.As(err, &e) {
		t.Fatalf("错误类型不对:%T", err)
	}
	if e.RetryAfter != 30*time.Second {
		t.Errorf("RetryAfter=%v,想要 30s", e.RetryAfter)
	}
}

// JSON 形态的错误体 —— 上游 /backend-api/* 的错误体**最可能就是 JSON**。
//
// ⚠️ 协调方实测:修复轮 2 之前,`redactSecrets` 对 JSON 形态**9 条里漏 7 条**
// (JSON 的闭引号卡在标签和冒号之间;`access_token` 的关键词前面是下划线,
// 没有词边界 ⇒ `\btoken\b` 压根匹配不到)。
//
// 断言的是**凭据原值**不在 `err.Error()` 里 —— 中间隔着 snippet 的截断,
// 这是最容易出错的地方(所以要端到端测,别只测 redactSecrets 自己)。
func TestHTTPError_RedactsJSONBodies(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		secret string
	}{
		{"token", `{"token":"sk-abcdef123456"}`, "sk-abcdef123456"},
		{"access_token", `{"access_token":"abc123def456"}`, "abc123def456"},
		{"cookie", `{"cookie":"sessionvalue123"}`, "sessionvalue123"},
		{"password", `{"password":"hunter2"}`, "hunter2"},
		{"set-cookie", `{"set-cookie":"sid=abc123; path=/"}`, "sid=abc123"},
		{"secret", `{"secret":"shhh-9f8e7d"}`, "shhh-9f8e7d"},
		{"api_key", `{"api_key":"AKIAIOSFODNN7EXAMPLE"}`, "AKIAIOSFODNN7EXAMPLE"},
		// ⚠️ 「session_cookie」:cookie 前面带前缀(下划线是单词字符)
		// ⇒ `\bcookie\b` 没有词边界,靠的是 cookieSecretRe 的**前缀组**。
		// 去掉前缀组这条就会漏,所以这里必须有断言守着。
		{"session_cookie", `{"session_cookie":"abc123def456"}`, "abc123def456"},
		{"error 里的 Bearer", `{"error":"Authorization: Bearer s3cr3tvalue123"}`, "s3cr3tvalue123"},
		{"message 里的邮箱", `{"message":"contact user@example.com"}`, "user@example.com"},
		// 嵌 JSON:标签在里层。
		{"嵌套 JSON", `{"error":{"message":"denied","token":"sk-abcdef123456"}}`, "sk-abcdef123456"},
		// 值后面还有 JSON 尾巴 —— 值字符集不许把后面的引号/逗号一起吃进去,
		// 尾巴也不许被当成值。
		{"带尾巴", `{"token":"sk-abcdef123456","expires":3600}`, "sk-abcdef123456"},
	}
	c := &Client{}
	for _, tc := range cases {
		err := c.httpError("/backend-api/f/conversation", http.StatusBadRequest, nil, []byte(tc.body))
		out := err.Error()
		if strings.Contains(out, tc.secret) {
			t.Errorf("%s:错误文本里带出了凭据 %q:%s", tc.name, tc.secret, out)
		}
	}
	// 「带尾巴」那条:尾巴必须还在(证明值字符集没把 JSON 结构一起吃掉)。
	err := c.httpError("/backend-api/f/conversation", http.StatusBadRequest, nil,
		[]byte(`{"token":"sk-abcdef123456","expires":3600}`))
	out := err.Error()
	if !strings.Contains(out, "expires") || !strings.Contains(out, "3600") {
		t.Errorf("JSON 尾巴被吃掉了:%s", out)
	}
}

// 脱敏必须在**截断之前** —— 截断会把凭据劈成两半。
//
// 反了(先截断再脱敏)的后果:截断切在凭据中间,剩下那半截**不带完整形态**
// (JWT 少了三段结构、Bearer 少了标签),脱敏规则认不出来 ——
// 半截凭据就以「裸片段」的形式留在错误文本里。
//
// 这条用例把凭据摆到正好跨过第 300 个 rune 的位置。
func TestHTTPError_NoHalfCredentialAtBoundary(t *testing.T) {
	const jwt = "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjMifQ.c2lnbmF0dXJl"
	const bearerToken = "secret-at-the-boundary"

	cases := []struct {
		name string
		// body 是塞进响应体的那一段(可能带标签,可能不带)。
		body string
		// secret 是**不许**出现在错误文本里的值。
		secret string
	}{
		// 无标签的 JWT:截断切在中间时,剩下的半截**不带三段结构**,
		// jwtRe 认不出来 —— 这是「顺序反了」真正会漏的那一种。
		{"JWT(无标签)", jwt, jwt},
		// 带标签的:标签后面的值同样不许剩下任何前缀残片。
		{"Bearer(带标签)", "Bearer " + bearerToken, bearerToken},
	}
	c := &Client{}
	for _, tc := range cases {
		// 填充到凭据正好跨过第 300 个 rune(截断会切在凭据中间)。
		// 填充与凭据之间留一个空格 —— 真实 body 里凭据前面总有个分隔符,
		// 而且脱敏规则认标签靠的是**词边界**:
		// 「aaaBearer」是**一个词**,标签根本认不出来(那是填充的伪影,不是真实形态)。
		pad := strings.Repeat("a", 300-len(tc.body)/2)
		err := c.httpError("/backend-api/f/conversation", http.StatusBadRequest, nil,
			[]byte(pad+" "+tc.body))
		out := err.Error()
		if strings.Contains(out, tc.secret) {
			t.Errorf("%s:错误文本里带出了完整的凭据:%s", tc.name, out)
		}
		// 半截凭据(前缀残片)也不许在。
		for n := 4; n < len(tc.secret); n++ {
			if strings.Contains(out, tc.secret[:n]) {
				t.Errorf("%s:错误文本里带出了凭据的前缀残片 %q:%s", tc.name, tc.secret[:n], out)
				break
			}
		}
	}
}

// M62 · 凭据标签:关键词落在标签的**任意一段**都要认得出来。
//
// 旧形状(关键词必须在标签的**最后一段**)实测漏掉两种形态:
//   - **后缀型**:password_hash= / token_value= / sig_value=
//   - **粘连型**:mysig= / xsignature=(与前词之间没有分隔符)
//
// ⚠️ 断言查的是**凭据的实际值**,不是「"***" 出现没出现」。
func TestSecretLabelPattern_AnySegmentHits(t *testing.T) {
	const secret = "SUPERSECRET"

	cases := []struct {
		name string
		text string
	}{
		{"后缀型 password_hash", "password_hash=" + secret},
		{"后缀型 token_value", "token_value=" + secret},
		{"后缀型 sig_value", "sig_value=" + secret},
		{"粘连型 mysig", "mysig=" + secret},
		{"粘连型 xsignature", "xsignature=" + secret},
		{"多段前缀 password_hash", "my_password_hash=" + secret},
		{"JSON 形状", `{"password_hash":"` + secret + `"}`},
		{"JSON 形状(粘连)", `{"mysig":"` + secret + `"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := redactSecrets(tc.text)
			if strings.Contains(out, secret) {
				t.Errorf("输出里还留着凭据 %q:%s", secret, out)
			}
		})
	}
}

// M62 的另一头:扩表不许把**普通词**当成标签。
//
// 「signal」「design」「assigned」里都含 sig/id,但它们**不是**凭据标签
// (旧用例只查了 "sig" 这一类;这里把 "id" 也钉上)。
func TestSecretLabelPattern_DoesNotOverreach(t *testing.T) {
	for _, text := range []string{
		"design=abc123 signal=def456 assigned=ghi789",
		"the design of the signal is fine, signature mismatch",
	} {
		if out := redactSecrets(text); out != text {
			t.Errorf("普通词被当成标签抹掉了:\n输入:%s\n输出:%s", text, out)
		}
	}
}

// ─── 修复轮 3 新增 ───────────────────────────────────────────

// 脱敏值的字符集必须覆盖 base64 的 `/` `+` `=`。
//
// 为什么:标准 base64 的字母表里有 `+` 和 `/`(base64url 是 `-` 和 `_`),
// 结尾还常有 `=` 填充 —— **含 `/ + =` 是常态**,不是边缘情况。
// 字符集一旦少收这三个,脱敏就只抹掉值的前半截,后半截原样留在错误文本里。
//
// ⚠️ 断言查的是**后缀**而不只是整个值 ——
// 整个值被抹掉时后缀当然也不在,但字符集被改坏时是「前半截没了、后半截还在」,
// 只查整个值会漏掉这种情况。
func TestHTTPError_RedactsBase64ValueCharset(t *testing.T) {
	// 纯 base64 串(含 `/`、`+`、`=`),刻意把 `/` `+` 放在靠前的位置 ——
	// 字符集一坏,后面那一大截就会残留。
	const value = "aB3d+/Ef9hIjKlMnOpQrStUvWxYz0="

	cases := []struct {
		name string
		body string
	}{
		{"带标签", `{"token":"` + value + `"}`},
		{"cookie 标签", `{"session_cookie":"` + value + `"}`},
	}
	c := &Client{}
	for _, tc := range cases {
		err := c.httpError("/backend-api/f/conversation", http.StatusBadRequest, nil, []byte(tc.body))
		out := err.Error()
		if strings.Contains(out, value) {
			t.Errorf("%s:错误文本里带出了完整的 base64 值 %q:%s", tc.name, value, out)
			continue
		}
		// 后缀残片也不许在 —— 长度 4 起查(太短的片段容易与
		// 路径里的 `/`、JSON 里的 `=` 撞上)。
		for n := 4; n <= len(value); n++ {
			if strings.Contains(out, value[len(value)-n:]) {
				t.Errorf("%s:错误文本里带出了 base64 值的残片 %q:%s",
					tc.name, value[len(value)-n:], out)
				break
			}
		}
	}
}

// `sig` / `signature` 是**凭据标签** —— estuary 的资产级一次性下载签名。
//
// `internal/imgapi/assets.go` 自己写着它「等同资产级 bearer capability」,
// 按项目自己的描述它就是凭据,不许留在错误文本里。
func TestHTTPError_RedactsSignatureLabels(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		secret string
	}{
		{"sig= 形态", `sig=ABCDEF123456`, "ABCDEF123456"},
		{"JSON 里的 sig", `{"sig":"abc123def"}`, "abc123def"},
		{"estuary URL 里的 sig", `https://x/estuary/content?id=file_x&sig=ABCDEF123456`, "ABCDEF123456"},
		{"signature= 形态", `signature=ABCDEF123456`, "ABCDEF123456"},
		{"JSON 里的 signature", `{"signature":"abc123def"}`, "abc123def"},
	}
	c := &Client{}
	for _, tc := range cases {
		err := c.httpError("/backend-api/f/conversation", http.StatusBadRequest, nil, []byte(tc.body))
		out := err.Error()
		if strings.Contains(out, tc.secret) {
			t.Errorf("%s:错误文本里带出了签名 %q:%s", tc.name, tc.secret, out)
		}
	}
}

// 加了 `sig` 之后**不许误伤**含 "sig" 但不是 "sig" 的词。
//
// `\b` 词边界要起作用:「design」「signal」「assigned」里的 "sig" 前后
// 都是单词字符 ⇒ 没有词边界 ⇒ 不许被当成标签。
//
// ⚠️ 「signature」本身是**标签**(见上面的用例),但**散文里**的
// 「signature」后面没跟 `:`/`=` ⇒ 不该被当成「标签:值」的形状。
func TestRedactSecrets_SigSubstringsAreNotLabels(t *testing.T) {
	cases := []string{
		"the design of the signal is fine, signature mismatch",
		"design=abc123 signal=def456 assigned=ghi789",
	}
	for _, text := range cases {
		out := redactSecrets(text)
		if out != text {
			t.Errorf("含 sig 的普通词被当成标签抹掉了:\n输入:%s\n输出:%s", text, out)
		}
	}
}
