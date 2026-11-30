// Package sentinel 封装 sentinel.openai.com 的 challenge 交互。
//
// auth.openai.com 的每一个账号端点都要先跑一次 sentinel/req,拿到三类挑战:
//   - proofofwork: FNV-1a 挖矿,产出 proof token (gAAAAAB 前缀)
//   - turnstile:  dx 字节码,产出 t (不是 Cloudflare widget)
//   - so:         session-observer,产出 so 头
//
// 抓包报告: docs/capture/2026-11-30-auth-openai-registration-flow.md
package sentinel

import (
	"crypto/rand"
	"encoding/json"
	"fmt"

	"gptrgtry/internal/prooftoken"
)

// SDK 版本 (2026-08-10),抓包实测的现行版本。
const (
	// SDKVersion 是 sentinel SDK 版本号。
	SDKVersion = "20260810913b"
	// ReqURL 是 sentinel 请求端点。
	ReqURL = "https://sentinel.openai.com/backend-api/sentinel/req"
	// FrameURL 是 sentinel iframe 的地址,用作 Referer。
	FrameURL = "https://sentinel.openai.com/backend-api/sentinel/frame.html?sv=" + SDKVersion
	// SDKURL 是 sentinel SDK 脚本地址。
	SDKURL = "https://sentinel.openai.com/sentinel/" + SDKVersion + "/sdk.js"
)

// Challenge 是 sentinel/req 的响应体。
type Challenge struct {
	Persona     string `json:"persona"`
	Token       string `json:"token"`
	ExpireAfter int    `json:"expire_after"`
	ExpireAt    int64  `json:"expire_at"`
	Turnstile   struct {
		Required bool   `json:"required"`
		DX       string `json:"dx"`
	} `json:"turnstile"`
	ProofOfWork struct {
		Required   bool   `json:"required"`
		Seed       string `json:"seed"`
		Difficulty string `json:"difficulty"`
	} `json:"proofofwork"`
	SO struct {
		Required    bool   `json:"required"`
		CollectorDX string `json:"collector_dx"`
		SnapshotDX  string `json:"snapshot_dx"`
	} `json:"so"`
}

// ParseChallenge 解析 sentinel/req 的响应体。
func ParseChallenge(body []byte) (*Challenge, error) {
	var ch Challenge
	if err := json.Unmarshal(body, &ch); err != nil {
		return nil, fmt.Errorf("sentinel: parse challenge: %w", err)
	}
	return &ch, nil
}

// Tokens 是一次 sentinel 交互的产物,对应账号请求上的两个头。
type Tokens struct {
	// Requirements 是发给 sentinel/req 的 p (gAAAAAC 前缀)。
	Requirements string
	// Proof 是 proof token (gAAAAAB 前缀),进 sentinel-token 头的 p。
	Proof string
	// Turnstile 是 dx 求解产物,进 sentinel-token 头的 t。
	Turnstile string
	// Sentinel 是服务端返回的 token,进 sentinel-token 头的 c。
	Sentinel string
	// SO 是 session-observer 求解产物,进 so-token 头的 so。空表示本次没带 so 头。
	SO string
	// DeviceID 是设备 id。
	DeviceID string
	// Flow 是本次 sentinel 的用途,与账号端点一一对应。
	Flow string
}

// SentinelTokenHeader 生成 openai-sentinel-token 头的值(裸 JSON)。
//
// 抓包实测格式:{"p":"…","t":"…","c":"…","id":"…","flow":"…"}
func (t Tokens) SentinelTokenHeader() string {
	return prooftoken.BuildSentinelTokenHeader(t.Proof, t.Turnstile, t.Sentinel, t.DeviceID, t.Flow)
}

// SOTokenHeader 生成 openai-sentinel-so-token 头的值(裸 JSON)。
//
// 抓包实测格式:{"so":"…","c":"…","id":"…","flow":"…"}
// 注意 internal/so.BuildToken 返回的是 base64(json),那是 chatgpt.com 域的格式,
// auth 域不能那样用。
//
// 本次没有 so 产物时(SO 为空)返回空串,表示这个头整个不发:
// 抓包里没有 so 字段的 sentinel 响应,对应的账号请求就不带 openai-sentinel-so-token。
func (t Tokens) SOTokenHeader() string {
	if t.SO == "" {
		return ""
	}
	payload := map[string]string{
		"so":   t.SO,
		"c":    t.Sentinel,
		"id":   t.DeviceID,
		"flow": t.Flow,
	}
	b, _ := json.Marshal(payload)
	return string(b)
}

// newUUID 生成 v4 UUID。
func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
