// Package imgquota 把账号池的账号接到 imgapi 的额度查询上。
//
// ⚠️ **本包是「桥」**:它同时依赖 internal/pool 与 internal/imgapi,
// 是全仓**两个**桥包之一(另一个是 internal/pool/errmap,把上游错误翻成池的分类)。
//
// 为什么需要它:规格 §12.3 规定「imgapi 不碰账号池」(imgapi 是账号池的消费者),
// 所以 internal/pool 不能 import internal/imgapi;
// 而「账号 → imgapi 客户端」的映射又必须有一份 ——
// 复制两份迟早漂(见 internal/pool/model.go 开头的告诫)。
//
// 本包提供两样东西:
//   - NewClient:账号 → imgapi 客户端的映射(P4-1 建客户端时复用它);
//   - Prober:实现 pool.QuotaProber,查 image_gen 额度。
package imgquota

import (
	"context"

	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/pool"
)

// Prober 用 imgapi 查生图额度。
type Prober struct {
	// BaseURL 覆盖后端根;留空用 imgapi.DefaultBaseURL。
	// 测试用它指向 httptest 假服务器。
	BaseURL string
}

// NewProber 构造额度查询器。
func NewProber() *Prober { return &Prober{} }

// NewClient 按账号的身份造一个生图客户端。
//
// ⚠️ **这是「账号 → 客户端」的唯一映射** —— P4-1 建客户端时用这个,
// 不要自己再写一遍(规则复制两份迟早漂)。
func NewClient(acc pool.Account) (*imgapi.Client, error) {
	id, err := acc.Identity()
	if err != nil {
		return nil, err
	}
	return imgapi.New(imgapi.Config{
		AccessToken: acc.AccessToken,
		Proxy:       acc.ProxyURL,
		Fingerprint: id.Template,
		DeviceID:    id.DeviceID,
		// ⚠️ 用 EffectiveSessionID:空 SessionID 时回落到 DeviceID,
		// 但**不能是空串**(空串会被当成「没有会话」)。
		SessionID: id.EffectiveSessionID(),
	})
}

// ProbeQuota 查这个账号的生图额度。
//
// ⚠️ **上游没报 image_gen 限额时返回 Remaining == nil** ——
// 不是 0。0 是「额度用完了」,两者必须能分开。
//
// ⚠️ **上游报了 image_gen 但 remaining 是 null 时也一样返回 nil** ——
// 那是「上游没报数」,不是「0 次可用」。
// 把「未知」落成 &0 会让账号池把**健康号**当成额度用完给下架
// (规格 §4.1 要求这种号停小时～天,是本项目最贵的一类误判)。
func (p *Prober) ProbeQuota(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
	c, err := NewClient(acc)
	if err != nil {
		return pool.QuotaInfo{}, err
	}
	if p.BaseURL != "" {
		c.BaseURL = p.BaseURL
	}
	q, err := c.Quota(ctx)
	if err != nil {
		return pool.QuotaInfo{}, err
	}
	out := pool.QuotaInfo{ResetAt: q.ResetAt}
	// ⚠️ **两个条件缺一不可**:
	//   - HasLimit:上游给了 image_gen 这一项;
	//   - RemainingKnown:上游**报了** remaining 这个数。
	// 少任何一个都会把「额度未知」当成「额度用完」落库。
	if q.HasLimit && q.RemainingKnown {
		remaining := q.Remaining
		out.Remaining = &remaining
	}
	return out, nil
}
