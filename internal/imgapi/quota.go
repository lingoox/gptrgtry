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
	Remaining int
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
	status, raw, err := c.postJSON(ctx, "/backend-api/conversation/init", h, map[string]any{
		"gizmo_id":                nil,
		"requested_default_model": nil,
		"conversation_id":         nil,
		"timezone_offset_min":     c.tzOffsetMin(),
	})
	if err != nil {
		return Quota{}, err
	}
	if status != 200 {
		return Quota{}, c.httpError("/backend-api/conversation/init", status, raw)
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
		if it.Remaining != nil {
			q.Remaining = *it.Remaining
		}
		if it.ResetAfter != "" {
			if t, err := time.Parse(time.RFC3339Nano, it.ResetAfter); err == nil {
				// 上游给的是微秒精度(如 ...33.504559+00:00),
				// 但重置时刻的语义是「到点放开」—— 截断到秒,
				// 免得调度侧算出 33.5 秒这种没法对齐的时刻。
				q.ResetAt = t.Truncate(time.Second)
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
