package imgapi

import (
	"errors"
	"strings"
	"testing"
	"time"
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
