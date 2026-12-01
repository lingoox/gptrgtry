package auth

import (
	"gptrgtry/internal/sentinel"
)

// AddPassword 给账号设置/修改密码。
//
// 抓包报告 §12.1:POST /api/accounts/password/add
// {"password":"<新密码>"}
//
// 头:openai-auth-page + openai-sentinel-token(其它账号端点那套),
// sentinel 的 flow 是 **password_reset**(不是 password_verify、也不是 username_password_create)。
//
// ⚠️ **这是唯一能设出「能用的密码」的端点**:
//
// 抓包里浏览器的注册流程**一次 user/register 都没调**,最后一步就是
// `password/add`(用的就是注册表单里那个密码)。
// 而只用 `user/register` 设过密码的账号,拿那个密码去登录会被服务端拒绝 ——
//
//	POST /api/accounts/password/verify → 401
//	{"error":{"code":"password_reset_required",
//	          "message":"For improved security please change your password and then log in again."}}
//
// ⇒ 想要「能用的账号密码」,就得在账号建好之后走一遍这条流程
// (纯协议实测通过,见抓包报告 §12.3)。
//
// ⚠️ 另一个边界:账号**已经有可用密码**时再调它,服务端回 400
// `password_already_set`(「You already have a password. Please reset it instead.」)
// —— 改密码是另一条流程(本轮没抓,留在 P2)。
func (c *Client) AddPassword(password string) (*StepResponse, error) {
	return c.postJSON("/api/accounts/password/add", sentinel.FlowPasswordReset, map[string]string{
		"password": password,
	})
}
