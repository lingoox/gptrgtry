package imgapi

import (
	"context"
	"encoding/json"
	"fmt"

	"gptrgtry/internal/prooftoken"
	"gptrgtry/internal/turnstile"
)

// chatRequirements 是 chat-requirements/prepare + finalize 的结果。
type chatRequirements struct {
	Persona      string
	PrepareToken string

	// ProofRequired / ProofSeed / ProofDifficulty 来自 proofofwork 段。
	ProofRequired   bool
	ProofSeed       string
	ProofDifficulty string
	// ProofToken 是解出来的 PoW 结果(finalize 时带上去)。
	ProofToken string

	// TurnstileRequired / TurnstileDX 来自 turnstile 段。
	TurnstileRequired bool
	TurnstileDX       string
	// TurnstileToken 是解出来的 turnstile 结果。
	TurnstileToken string
}

// chatRequirementsToken 跑完整的 sentinel 流程:
// prepare → 解 PoW / turnstile → finalize,返回 chat-requirements token。
//
// 这个 token 只有 540 秒有效期(expire_after),长任务要能重跑,
// 不能把过期的 token 缓存起来用。
func (c *Client) chatRequirementsToken(ctx context.Context) (*chatRequirements, string, error) {
	// ⚠️ 必须用账号自己的画像:DeviceID 和模板都是账号级的。
	// prooftoken.NewConfig 会随机 DeviceID、硬编码时区 —— 不能用。
	proofCfg := prooftoken.NewConfigForTemplate(c.fingerprint, c.deviceID)
	requirements := proofCfg.GenerateRequirementsToken()

	h := c.headers("application/json")
	status, header, raw, err := c.postJSON(ctx, "/backend-api/sentinel/chat-requirements/prepare", h,
		map[string]string{"p": requirements})
	if err != nil {
		return nil, "", err
	}
	if status != 200 {
		return nil, "", c.httpError("/backend-api/sentinel/chat-requirements/prepare", status, header, raw)
	}

	var resp struct {
		Persona      string `json:"persona"`
		PrepareToken string `json:"prepare_token"`
		Proof        struct {
			Required   bool   `json:"required"`
			Seed       string `json:"seed"`
			Difficulty string `json:"difficulty"`
		} `json:"proofofwork"`
		Turnstile struct {
			Required bool   `json:"required"`
			DX       string `json:"dx"`
		} `json:"turnstile"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, "", fmt.Errorf("imgapi: parse prepare: %w", err)
	}
	ch := &chatRequirements{
		Persona:           resp.Persona,
		PrepareToken:      resp.PrepareToken,
		ProofRequired:     resp.Proof.Required,
		ProofSeed:         resp.Proof.Seed,
		ProofDifficulty:   resp.Proof.Difficulty,
		TurnstileRequired: resp.Turnstile.Required,
		TurnstileDX:       resp.Turnstile.DX,
	}
	if ch.PrepareToken == "" {
		return nil, "", fmt.Errorf("imgapi: prepare 没返回 prepare_token")
	}

	payload := map[string]string{"prepare_token": ch.PrepareToken}
	if ch.ProofRequired {
		ch.ProofToken = prooftoken.SolveProofToken(ch.ProofSeed, ch.ProofDifficulty, c.userAgent)
		if ch.ProofToken == "" {
			return nil, "", fmt.Errorf("imgapi: proof token 解不出来")
		}
		payload["proofofwork"] = ch.ProofToken
	}
	if ch.TurnstileRequired && ch.TurnstileDX != "" {
		// ⚠️ 必须传显式画像:window mock 要和 25 字段说的是同一台设备。
		ts, err := turnstile.SolveDXWith(requirements, ch.TurnstileDX, &c.fingerprint.Profile)
		if err != nil {
			return nil, "", fmt.Errorf("imgapi: solve turnstile: %w", err)
		}
		if ts == "" {
			return nil, "", fmt.Errorf("imgapi: turnstile token 解不出来")
		}
		ch.TurnstileToken = ts
		payload["turnstile"] = ts
	}

	status, header, raw, err = c.postJSON(ctx, "/backend-api/sentinel/chat-requirements/finalize", h, payload)
	if err != nil {
		return nil, "", err
	}
	if status != 200 {
		return nil, "", c.httpError("/backend-api/sentinel/chat-requirements/finalize", status, header, raw)
	}
	var fin struct {
		Token       string `json:"token"`
		ExpireAfter int    `json:"expire_after"`
	}
	if err := json.Unmarshal(raw, &fin); err != nil {
		return nil, "", fmt.Errorf("imgapi: parse finalize: %w", err)
	}
	if fin.Token == "" {
		return nil, "", fmt.Errorf("imgapi: finalize 没返回 token")
	}
	return ch, fin.Token, nil
}
