// Package authrefresh 把 internal/auth 的续期接到账号池上。
//
// ⚠️ **本包是「桥」**:它同时依赖 internal/pool 与 internal/auth,
// 是全仓的**第三个**桥包(另两个是 internal/pool/errmap 与 internal/pool/imgquota)。
//
// 为什么需要它:internal/pool 是「契约 + 状态机」,不该知道上游协议的形状;
// 而「怎么用 refresh_token 换新 token、什么错误算账号死了」这份知识
// 必须只有**一份** —— 复制两份迟早漂。
//
// ⚠️ 本包**只读** internal/auth:错误码的形状归 auth 所有,本包只做翻译。
package authrefresh

import (
	"context"
	"errors"
	"strings"

	"gptrgtry/internal/auth"
	"gptrgtry/internal/pool"
	"gptrgtry/internal/proxy"
)

// Refresher 用 internal/auth 续期。
type Refresher struct {
	// BaseURL 覆盖 auth 域根;留空用 auth.Base。
	//
	// ⚠️ **测试必须把它指向 httptest 假服务器** ——
	// 否则测试会真的打 auth.openai.com(违反「测试全部离线」)。
	BaseURL string
}

// ⚠️ 编译期钉住「桥包实现的正是池侧那个接口」——
// 方法名或签名一改,这里就编译不过。
var _ pool.TokenRefresher = (*Refresher)(nil)

// NewRefresher 构造续期器。
func NewRefresher() *Refresher { return &Refresher{} }

// newClient 按账号的身份造一个 auth 客户端。
//
// ⚠️ **代理必须用这个号自己的** —— 每个账号绑定一个出口 IP(项目前提),
// 续期也必须从那个出口发出去,否则上游看到的 IP 变了。
//
// ⚠️ **设备 id 用账号自己的** —— 换设备 id 等于换了一台设备登这个号。
func (r *Refresher) newClient(acc pool.Account) (*auth.Client, error) {
	cfg := auth.Config{
		Proxy:    acc.ProxyURL,
		DeviceID: acc.DeviceID,
	}
	if r.BaseURL != "" {
		cfg.BaseURL = r.BaseURL
	}
	return auth.NewClient(cfg)
}

// RefreshTokens 给账号续期(实现 pool.TokenRefresher)。
//
// ⚠️ **账号侧的终态用 (Dead=true, err=nil) 表达** ——
// 池的契约是:err != nil ⇒ 系统级失败,不许判死。
//
// ⚠️ 「账号没有 refresh_token」这条**不在这里判** —— 那是池的决策
// (池知道账号有没有续期凭据),本包只管「拿着凭据去换」。
func (r *Refresher) RefreshTokens(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
	// ⚠️ ctx 收下但**目前用不上** —— internal/auth 的 Refresh 不吃 ctx
	// (续期请求不可取消,见下游义务 §七·4:要给 internal/auth 加带 ctx 的入口)。
	// 签名必须带 ctx,因为 pool.TokenRefresher 就是这么定的。
	_ = ctx
	c, err := r.newClient(acc)
	if err != nil {
		// ⚠️ 代理不生效之类 ⇒ **系统级失败**,不是账号死了。
		return pool.RefreshOutcome{}, redactCredentials(err, acc)
	}
	resp, err := c.Refresh(acc.RefreshToken)
	if err != nil {
		if code, dead := deadCode(err); dead {
			return pool.RefreshOutcome{Dead: true, Reason: code}, nil
		}
		return pool.RefreshOutcome{}, redactCredentials(err, acc)
	}
	// ⚠️ **新 token 必须齐全** —— internal/auth 只校验 access_token 非空,
	// 上游 200 却没给 refresh_token 时它**不报错**(见 internal/auth/refresh.go)。
	// 池侧也有一道同样的守卫,但「号是怎么死的」这条链的另一端在桥包这里
	// ⇒ 桥包这一侧也补一道。
	//
	// ⚠️ 这是**系统级失败**(上游没给全),不是账号侧终态 ——
	// 账号没死,是上游没给全。
	if resp.AccessToken == "" || resp.RefreshToken == "" {
		return pool.RefreshOutcome{}, errors.New("续期响应里没有新 token")
	}
	return pool.RefreshOutcome{
		AccessToken:  resp.AccessToken,
		RefreshToken: resp.RefreshToken,
	}, nil
}

// deadCode 判断这个续期错误是不是「账号侧终态」。
//
// ⚠️ **只有这两类算死**:
//   - 400 refresh_token_invalidated / invalid_grant:refresh_token 被作废;
//   - 403 account_deactivated:账号被停用。
//
// ⚠️ **5xx / 网络错 / 解析错都不算死** —— 那是系统抖了一下。
// 把好号打死是不可逆的损失(要人工复活才回得来)。
//
// ⚠️ invalid_grant 也算死:它既可能是「token 被作废」,也可能是「token 已被用掉」
// (并发续期时的轮换竞态)。后者由**池侧**的事务内重读挡住 ——
// 若另一个 worker 刚续期成功,账号已经不是 need_refresh ⇒ 不会判死。
func deadCode(err error) (string, bool) {
	var e *auth.APIError
	if errors.As(err, &e) {
		switch e.Status {
		case 400:
			switch e.Code {
			case "refresh_token_invalidated", "invalid_grant":
				return e.Code, true
			}
		case 403:
			if e.Code == "account_deactivated" {
				return e.Code, true
			}
		}
	}
	// ⚠️ **分不出来的错一律不是死** —— 网络错 / 5xx / 解析错都落到这里。
	// 宁可多等一轮,也不要把好号打死。
	return "", false
}

// redactCredentials 把账号自己的凭据从错误文本里抹掉。
//
// ⚠️ **为什么要有这一步**:internal/auth 的 APIError 只对「具名字段」
// 做脱敏(见 auth.sanitizeBody)⇒ 上游把邮箱或 token 值塞进 message
// 这类自由文本时,原样就会躺在错误里,而错误最终会进巡检报告。
//
// ⚠️ **代理地址也在清单里**:acc.ProxyURL 里可能带代理口令 ——
// internal/auth 的代理错误分支现在**自己已经脱敏**(X-10),
// 但这一层是**兜底**:别的形状(上游把地址换种写法回显)仍旧要靠按值抹。
//
// ⚠️ **清单里同时有代理地址的原始形态与规范形态**(见 normalizedProxy)——
// internal/auth 走的是 proxy.Normalize 的结果,那与 acc.ProxyURL
// **不是同一串** ⇒ 只抹原始形态会漏掉规范形态里的代理口令。
//
// ⚠️ **T2.7 断言了邮箱也不在错误文本里** —— internal/auth 的 sanitizeBody
// **不脱敏 email 字段**,这一层是唯一的兜底 ⇒ 删本函数必须同步放宽 T2.7。
//
// ⚠️ **没有要抹的东西就原样返回** —— 保住错误的类型(errors.As 还能用)。
func redactCredentials(err error, acc pool.Account) error {
	if err == nil {
		return nil
	}
	text := err.Error()
	clean := text
	for _, secret := range []string{acc.Email, acc.RefreshToken, acc.AccessToken, acc.ProxyURL, normalizedProxy(acc.ProxyURL)} {
		// ⚠️ 空串不能进 ReplaceAll —— 那会把每个字符之间都塞上 "***"。
		if secret == "" {
			continue
		}
		clean = strings.ReplaceAll(clean, secret, "***")
	}
	if clean == text {
		return err
	}
	return &redactedError{err: err, text: clean}
}

// normalizedProxy 给代理地址的**规范形态** —— internal/auth 实际用的那一串。
//
// 为什么清单里要同时有原始形态与规范形态:
// internal/auth 走的是 proxy.Normalize 的结果 —— 四段式(`host:port:user:pass`)
// 与 `user:pass@host:port` 都会被规范化成 `scheme://user:pass@host:port`,
// 那**不是** acc.ProxyURL 的字符串 ⇒ 只抹原始形态,规范形态里的**代理口令**
// 就抹不掉 ⇒ 会留在巡检报告里。
//
// ⚠️ Normalize 出错时**跳过**:它刻意不把原始行拼进错误
// (那正是 "auth: invalid proxy" 那条**已经安全**的唯一原因)
// ⇒ 这里也不要把错误文本拼进来 —— 错误文本里不许出现原始地址。
func normalizedProxy(raw string) string {
	if raw == "" {
		return ""
	}
	norm, err := proxy.Normalize(raw)
	if err != nil {
		return ""
	}
	return norm
}

// redactedError 是「文本被抹过凭据」的错误。
//
// ⚠️ Unwrap 保住原始错误链 —— errors.As 仍然能拿到 *auth.APIError。
type redactedError struct {
	err  error
	text string
}

// Error 返回抹过凭据的文本。
func (e *redactedError) Error() string { return e.text }

// Unwrap 交回**脱敏副本** —— 绝不交回原错误。
//
// 为什么:原错误里**带着邮箱与代理口令**(那正是本包要抹的东西)
// ⇒ 交回原错误 = 把它们留在错误链里 —— 调用方 errors.As 拿到的就是脏的那一份
// (同包先例:internal/imgapi 的 safeErr.Unwrap 写的就是这件事)。
//
// 内层是 *auth.APIError ⇒ 交回**副本**:结构化字段(Status / Code)留着
// ⇒ errors.As 的判定不受影响;但**未脱敏的 Raw 不许再进链**
// (Raw 就是凭据的来源 —— 它的文档里写着「直接打印会把凭据打出去」)
// ⇒ 副本里把 Raw 清空(完整正文在**上一层**的文本里,那里已经是脱敏过的)。
// 不是 APIError ⇒ 交回一份「文本已脱敏、**不再往下 Unwrap**」的包装。
func (e *redactedError) Unwrap() error {
	if e.err == nil {
		return nil
	}
	var apiErr *auth.APIError
	if errors.As(e.err, &apiErr) && apiErr != nil {
		cp := *apiErr
		cp.Raw = ""
		return &cp
	}
	return &redactedInner{err: e.err, text: e.text}
}

// redactedInner 是「文本已脱敏、**不再往下 Unwrap**」的内层错误。
//
// 为什么要有它:内层错误**不可复制**时(上游的 errors.New),
// 而它的文本又**带凭据** ⇒ 交回原错误就等于把凭据留在错误链里。
type redactedInner struct {
	err  error
	text string
}

// Error 返回抹过凭据的文本。
func (e *redactedInner) Error() string { return e.text }

// Unwrap 返 nil —— 链到此为止(原错误不许再进链)。
func (e *redactedInner) Unwrap() error { return nil }
