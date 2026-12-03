package imgapi

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Quota 是一个账号的生图额度。
type Quota struct {
	// Remaining 是剩余可生成次数。
	//
	// ⚠️ **这个数只有在 RemainingKnown 为 true 时才有意义** ——
	// 上游的 remaining 可能是 null(上游没报这个数),
	// 那是「未知」,不是「0 次可用」。
	// 零值 0 与 null 必须能分开:混成同一个值时,
	// 账号池会把**健康号**当成额度用完给下架(最贵的一类误判)。
	Remaining int
	// RemainingKnown 表示上游**报了** remaining 这个数。
	//
	// false = 上游没给(remaining 为 null)⇒ 额度未知,不是用完了。
	// 它与 HasLimit 是两件事:HasLimit 说「上游给了 image_gen 这一项」,
	// RemainingKnown 说「这一项里带没带着可用的次数」。
	RemainingKnown bool
	// ResetAt 是额度重置时刻(上游给的是 UTC)。
	ResetAt time.Time
	// HasLimit 表示上游给了 image_gen 这一项。
	// false = 上游没报限额(可能是不限量的套餐)。
	HasLimit bool
}

// Quota 查生图额度。**不消耗生图次数** —— 上游的 /conversation/init
// 只是返回当前额度和重置时间,所以可以放心用来做配额调度。
func (c *Client) Quota(ctx context.Context) (Quota, error) {
	h := c.headers("application/json")
	status, header, raw, err := c.postJSON(ctx, "/backend-api/conversation/init", h, map[string]any{
		"gizmo_id":                nil,
		"requested_default_model": nil,
		"conversation_id":         nil,
		"timezone_offset_min":     c.tzOffsetMin(),
	})
	if err != nil {
		return Quota{}, err
	}
	if status != 200 {
		return Quota{}, c.httpError("/backend-api/conversation/init", status, header, raw)
	}

	var resp struct {
		LimitsProgress []struct {
			FeatureName string `json:"feature_name"`
			Remaining   *int   `json:"remaining"`
			ResetAfter  string `json:"reset_after"`
		} `json:"limits_progress"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return Quota{}, fmt.Errorf("imgapi: parse conversation init: %w", err)
	}
	for _, it := range resp.LimitsProgress {
		if it.FeatureName != "image_gen" {
			continue
		}
		q := Quota{HasLimit: true}
		// ⚠️ **只在真拿到数的时候才置 RemainingKnown** ——
		// 上游给了 image_gen 但 remaining 为 null ⇒ 「上游没报数」,
		// 与「0 次可用」是两回事,必须能分开。
		if it.Remaining != nil {
			q.Remaining = *it.Remaining
			q.RemainingKnown = true
		}
		if it.ResetAfter != "" {
			if t, err := time.Parse(time.RFC3339Nano, it.ResetAfter); err == nil {
				// 上游给的时刻是权威值,原样保留 —— **不要截断**。
				//
				// Truncate 是向过去截:截到整秒会让调度侧以为额度在真实重置时刻
				// 之前就放开了,那个窗口里放出去的请求会吃到 429。
				// 这套逻辑存在的理由正是「额度用完要有准确的恢复时间」,
				// 恢复时刻算错方向是实质问题。
				//
				// 真要「对齐到整秒」,唯一正确的方向是向上取整
				// (t.Truncate(time.Second).Add(time.Second)),而不是截断。
				q.ResetAt = t
			}
		}
		return q, nil
	}
	return Quota{}, nil
}

// tzOffsetMin 返回该账号时区**当前生效**的分钟偏移(用于上游的 timezone_offset_min)。
//
// 用 CurrentTimezoneOffset 而不是 Profile.TimezoneOffset:后者存的是标准时
// 偏移(纽约 -300 / 洛杉矶 -480),夏令时期间与真实浏览器差 60 分钟。
func (c *Client) tzOffsetMin() int {
	return c.fingerprint.CurrentTimezoneOffset()
}
