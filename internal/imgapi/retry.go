package imgapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ⚠️ **字段形态未实测。**
//
// 上游 429 到底给的是响应头 Retry-After、body 里的
// retry_after / resets_in_seconds / clears_in,各自是什么类型、
// 单位是秒还是别的 —— 都没有真实抓包样本
// (规格 §9.4「尚未验证项」的真 429 的 Retry-After 表现、
//  §11「待实测清单」的 429 的 Retry-After / body 字段实际取值,
//  两项都还没勾)。
//
// 所以这里的解析器按**容错**写:
//   - 认不出来的值一律当「没有」(返回 0),绝不让整个请求失败,也绝不 panic;
//   - body 不是合法 JSON 就整个忽略 body 里的字段。
//
// 下面按**字段名推断**把 resets_in_seconds 当秒、把 clears_in 当时长,
// 这是**按名字推断,未实测** —— 实测之后要回来校正单位与字段优先级。
//
// 优先级:响应头 Retry-After > body 字段;
// body 三个字段之间:retry_after > resets_in_seconds > clears_in。

// retryAfterFields 是 body 里可能带重试时长的字段,按优先级排列。
var retryAfterFields = []string{"retry_after", "resets_in_seconds", "clears_in"}

// maxRetryAfter 是解析出来的重试时长的上限。
//
// 为什么是 1 小时:上游说「等很久」时,账号池的正确反应是**换号**,
// 而不是把一个正在被限流的号**钉死**一小时 —— 上限的作用是
// 「别让荒谬的值把冷却时长撑到没有意义」,不是「精确表达上游的意图」。
// 1 小时足够长到真的避开一个限流窗口,又短到不会让一个号白等死。
//
// ⚠️ 这个值必须 > 0:它是**上限**,不是下限。
const maxRetryAfter = time.Hour

// retryAfter 从响应头和 body 里解析上游建议的重试时长。
//
// ⚠️ 这是**所有来源的汇合点**(响应头 delta-seconds / HTTP-date、body 里的
// JSON number / 数字字符串 / 时长串都从这里出去)
// ⇒ 上限钳制放在**出口**,而不是在每个换算点各钳一遍:
// 一处钳制 ⇒ 不会漏掉某个来源,将来新增字段也自动被钳。
func retryAfter(header http.Header, raw []byte) time.Duration {
	d, ok := parseRetryAfterHeader(header.Get("Retry-After"))
	if !ok {
		d = parseRetryAfterBody(raw)
	}
	return clampRetryAfter(d)
}

// clampRetryAfter 把时长钳到 [0, maxRetryAfter]。
//
// ⚠️ 溢出成负数的那条路在这里被救回来:秒数大到 int64 装不下时,
// 换算会**绕回负数** —— 而负数在账号池里意味着「立刻重试」
// ⇒ 一个**正在被限流**的号被马上又打一次。
// 负值只可能来自溢出(输入本身为负的路径本来就返回 false ⇒ 当「没有」忽略),
// 溢出说明上游要的是「很久以后」⇒ 按**上限**处理,
// 而不是按 0 处理(那等于「立刻再打一次」)。
//
// ⚠️ 只压上限、**不动下限语义**:HTTP-date 那条「时刻已经过去 ⇒ 取 0」
// 的既有行为在 parseRetryAfterHeader 里就定了,这里不碰它。
func clampRetryAfter(d time.Duration) time.Duration {
	if d < 0 {
		return maxRetryAfter
	}
	if d > maxRetryAfter {
		return maxRetryAfter
	}
	return d
}

// parseRetryAfterHeader 认 Retry-After 的两种形态:
// delta-seconds("120")与 HTTP-date("Wed, 21 Oct 2026 07:28:00 GMT")。
func parseRetryAfterHeader(v string) (time.Duration, bool) {
	s := strings.TrimSpace(v)
	if s == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(s); err == nil {
		if secs < 0 {
			return 0, false
		}
		return time.Duration(secs) * time.Second, true
	}
	if t, err := http.ParseTime(s); err == nil {
		d := time.Until(t)
		if d < 0 {
			// 时刻已经过去了 —— 取 0,不要返回负数。
			d = 0
		}
		return d, true
	}
	return 0, false
}

// parseRetryAfterBody 从 body 的 JSON 里找重试时长字段。
func parseRetryAfterBody(raw []byte) time.Duration {
	if len(raw) == 0 {
		return 0
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		// body 不是 JSON —— 忽略,不报错(错误分类不能被它影响)。
		return 0
	}
	for _, field := range retryAfterFields {
		v, ok := m[field]
		if !ok {
			continue
		}
		if d, ok := parseRetryValue(v); ok {
			return d
		}
	}
	return 0
}

// parseRetryValue 认一个重试时长字段的值。
//
// 数值 → 当秒;字符串 → 先试纯数字(当秒),再试时长串("2m" / "1m30s")。
// 认不出来 → 忽略这个字段(false),不影响整体。
func parseRetryValue(raw json.RawMessage) (time.Duration, bool) {
	// json.Number 只接得住 JSON 数值(和「长得像数字的字符串」)。
	var num json.Number
	if err := json.Unmarshal(raw, &num); err == nil {
		f, err := num.Float64()
		if err != nil || f < 0 {
			return 0, false
		}
		return time.Duration(f * float64(time.Second)), true
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return 0, false
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(s); err == nil {
		if n < 0 {
			return 0, false
		}
		return time.Duration(n) * time.Second, true
	}
	if d, err := time.ParseDuration(s); err == nil {
		if d < 0 {
			return 0, false
		}
		return d, true
	}
	return 0, false
}
