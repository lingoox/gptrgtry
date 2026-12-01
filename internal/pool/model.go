package pool

import (
	"fmt"

	"gptrgtry/internal/browserfp"
)

// Identity 是账号绑定的身份:画像 + 设备 + 会话 + 出口。
//
// ⚠️ 为什么要有这一层:账号表里存的是 fingerprint_id(一个整数),
// 而真正发请求需要的是**完整的画像**(16 个维度)+ device_id + session_id + 代理。
// 没有这一层,P3-4(取号→建客户端)、P3-5(导入→固定身份)、P4-1(网关)
// 都要各写一遍「id → 模板」的解析和「session 回落」的规则 ——
// 复制三份,改一处漏两处。
//
// ⚠️ 本包**不 import internal/imgapi**:imgapi 是协议客户端,
// 是账号池的**消费者**而不是依赖(规格 §12.3:imgapi 不碰账号池)。
// 反过来 import 会让那条边界变成谎言。
//
// ⚠️ ProxyURL 里可能含代理口令 —— 不得进日志与错误文本。
type Identity struct {
	// Template 是这个账号绑定的完整画像。
	//
	// ⚠️ 它是**值**不是指针:模板是 append-only 的只读资产,
	// 拷一份出来没人能改坏它(Profile 全是标量,拷贝是浅拷贝但没有引用类型字段)。
	Template browserfp.Template

	// DeviceID 是每号唯一的设备标识:进 25 字段 [14]、oai-device-id 头。
	DeviceID string

	// SessionID 是会话标识:进 oai-session-id 头。
	// 空 = 没单独设,实际用 EffectiveSessionID() 的回落值。
	SessionID string

	// ProxyURL 是这个号绑定的代理;ProxyIdentity 是粘性身份。
	//
	// ⚠️ 出口 IP **不在这里** —— 出口 IP 是代理层(P0-4)按身份解析出来的结果,
	// 不是账号的属性。存一份会过期的出口 IP 只会漂。
	ProxyURL      string
	ProxyIdentity string
}

// EffectiveSessionID 返回实际会发出去的会话 id。
//
// ⚠️ 回落规则与 internal/imgapi 现有语义**完全一致**
// (imgapi.go:108-111):空 ⇒ 复用 DeviceID。
// 上游对这个头没有强要求,但不能是空串 —— 空串会被当成「没有会话」。
func (id Identity) EffectiveSessionID() string {
	if id.SessionID != "" {
		return id.SessionID
	}
	return id.DeviceID
}

// Identity 从一条账号记录装配出身份。
//
// ⚠️ 模板 id 查不到时**必须报错,绝不能回落到随机模板** ——
// 回落到随机模板 = 这个账号的画像会变,直接破坏「每账号固定指纹」这个前提。
func (a Account) Identity() (Identity, error) {
	tpl, ok := browserfp.TemplateByID(a.FingerprintID)
	if !ok {
		// ⚠️ 错误文本里只有 id 与模板 id —— **绝不带邮箱**。
		return Identity{}, fmt.Errorf("账号 id=%d 的指纹模板 %d 不存在", a.ID, a.FingerprintID)
	}
	return Identity{
		Template:      *tpl,
		DeviceID:      a.DeviceID,
		SessionID:     a.SessionID,
		ProxyURL:      a.ProxyURL,
		ProxyIdentity: a.ProxyIdentity,
	}, nil
}
