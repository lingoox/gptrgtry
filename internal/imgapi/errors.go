package imgapi

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// 上游错误的五种语义分类。
//
// 账号池靠这些分类决定:换号、冷却、续期、还是打标签。
var (
	// ErrUnauthorized token 失效 —— 走 refresh 续期。
	ErrUnauthorized = errors.New("imgapi: token 无效")
	// ErrRateLimited 被速率限制 —— 短冷却后重试。
	ErrRateLimited = errors.New("imgapi: 被限流")
	// ErrForbidden 账号侧被拒(封禁/风控) —— 换号并累计次数。
	ErrForbidden = errors.New("imgapi: 账号被封")
	// ErrQuotaExhausted 生图额度用完 —— 等 reset_at。
	ErrQuotaExhausted = errors.New("imgapi: 生图额度用完")
	// ErrContentPolicy 内容策略拒绝 —— 调用方的锅,不该换号。
	ErrContentPolicy = errors.New("imgapi: 内容策略拒绝")
)

// Error 是带语义分类的上游错误。
type Error struct {
	// Kind 是上面五个之一。
	Kind error
	// Status 是上游的 HTTP 状态码(0 表示不是 HTTP 错误)。
	Status int
	// RetryAfter 是上游建议的等待时长(429 用)。
	RetryAfter time.Duration
	// ResetAt 是额度重置时刻(额度用完用)。
	ResetAt time.Time
	// Message 是上游原文(**先脱敏,再截断**)。
	//
	// ⚠️ 不是「原文」—— 上游正文里可能带 token/cookie/邮箱,
	// 进错误文本之前先过一遍 redactSecrets。
	Message string
}

func (e *Error) Error() string {
	var b strings.Builder
	if e.Kind != nil {
		// Kind 的文本**已经带 "imgapi: " 前缀**(规格钉死的 sentinel 字面量),
		// 再加一遍就成了 "imgapi: imgapi: 被限流"。
		b.WriteString(e.Kind.Error())
	} else {
		b.WriteString("imgapi: 上游错误")
	}
	if e.Status != 0 {
		fmt.Fprintf(&b, " (HTTP %d)", e.Status)
	}
	if e.RetryAfter > 0 {
		fmt.Fprintf(&b, " retry_after=%s", e.RetryAfter)
	}
	if !e.ResetAt.IsZero() {
		fmt.Fprintf(&b, " reset_at=%s", e.ResetAt.UTC().Format(time.RFC3339))
	}
	if e.Message != "" {
		fmt.Fprintf(&b, ": %s", e.Message)
	}
	return b.String()
}

// Unwrap 让 errors.Is(err, ErrRateLimited) 能用。
func (e *Error) Unwrap() error { return e.Kind }

// isKind 判断 err 是不是某一类。
func isKind(err error, kind error) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind == kind
	}
	return false
}

// kindForStatus 把 HTTP 状态码映射成语义分类。
func kindForStatus(status int) error {
	switch status {
	case http.StatusUnauthorized:
		return ErrUnauthorized
	case http.StatusForbidden:
		return ErrForbidden
	case http.StatusTooManyRequests:
		return ErrRateLimited
	}
	return nil
}

// httpError 把非 2xx 响应变成带分类的错误。
//
// 响应头和 body 一起给:429 的重试时长就藏在这两处,
// 不带进来 Error.RetryAfter 就永远是 0(账号池拿不到冷却时长)。
// 解析不出重试时长**不影响分类** —— 429 仍然是 ErrRateLimited。
func (c *Client) httpError(path string, status int, header http.Header, raw []byte) error {
	return &Error{
		Kind:       kindForStatus(status),
		Status:     status,
		RetryAfter: retryAfter(header, raw),
		// ⚠️ body 要**先脱敏、再截断** —— 顺序反了会把凭据**劈成两半**:
		// 截断切在凭据中间时,剩下那半截不带完整形态(比如 JWT 少了三段结构),
		// 脱敏规则认不出来,半截凭据就以「裸片段」的形式留在错误文本里。
		//
		// ⚠️ 脱敏**只作用于 Message**:`raw` 本身不能动 ——
		// `retryAfter(header, raw)` 要用**原始 body** 算冷却时长。
		//
		// 而且原始 body **必须是合法 JSON** —— `parseRetryAfterBody`
		// 靠 `json.Unmarshal` 解析它,**脱敏后的文本不是合法 JSON**
		// (`{"token":"x"}` → `{"token=***"}`)⇒ unmarshal 失败 ⇒
		// **冷却时长静默变成 0**(不报错、不 panic,只是冷却没了 ——
		//  额度耗尽的号 0 秒后又被拉起来,正是卡片「坑」段点名的最坏误判)。
		//
		// **所以:脱敏只能发生在「要塞进 `Message` 的那一刻」,不能提前。**
		//
		// 跟 classifyText 保持同一个形状,别搞出第二种风格。
		Message: fmt.Sprintf("%s: %s", path, snippet([]byte(redactSecrets(string(raw))), 300)),
	}
}

// snippet 截断响应体,按 rune 切(不劈 UTF-8)。
func snippet(b []byte, n int) string {
	s := strings.TrimSpace(string(b))
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// ─── 正文文案分类 ─────────────────────────────────────────────
//
// 上游的失败有两种形态:HTTP 状态码,和「HTTP 200 但正文是拒绝文案」。
// 这一段负责第二种 —— **额度用完**和**内容策略拒绝**在 ChatGPT 上都是
// 普通 assistant 消息,不是 HTTP 错误,所以 kindForStatus / httpError 那条
// 链路根本看不见它们(它们是 200)。
//
// ⚠️ **文案形态未实测**,以规格 §3.4 引用的 magpie 观察为准;真实样本见 P2-7。
//
// 关于拼接:collectText 把 SSE 里的多个 text part **无分隔符**拼起来
// ("用量"+"上限" → "用量上限")。这是**刻意**的 —— 上游是流式吐字,
// 一个词被拆到两个 part 里是常态而不是异常,加了分隔符就再也拼不回来了。
// 代价是可能把两个无关片段凑成假相邻("额度"+"没问题" → "额度没问题"),
// 这个代价由下面的关键词表控制:表里只放**成句短语**,不放裸词。

// quotaMarkers 是「额度用完」的文案标记。
//
// ⚠️ 这里**不能**放「不能生成」「无法生成」这类笼统短语 ——
// magpie 踩过:它们会把额度耗尽误判成内容策略拒绝。
// 额度文案都带「上限」「用量」「额度」这类词,并且必须是**成句的短语**
// —— 裸词在无分隔符拼接下会与相邻片段凑成假命中。
var quotaMarkers = []string{
	"图像生成请求上限",
	"图像生成上限",
	"图片生成请求上限",
	"图片生成上限",
	"用量上限",
	"额度已用完",
	"额度用完",
	"额度已耗尽",
	"image generation limit",
	"reached your image",
	"image generations left",
}

// policyMarkers 是「内容策略拒绝」的文案标记。
//
// 真·策略拒绝都会带「内容政策」「防护限制」「违反」这类明确的词。
// ⚠️ 同样不许放笼统短语(见上面的理由)。
var policyMarkers = []string{
	"内容政策",
	"防护限制",
	"违反",
	"moderation",
	"content policy",
	"safety system",
	"不能帮助",
	"无法帮助",
}

// resetAfterRe 解析「3 小时后重置」这类文案里的重置时长。
//
// ⚠️ 「重置」两个字是**必须**的 —— 少了它,任何提到时长的句子都会被
// 当成重置时长(比如「处理这个请求用了 5 秒」)。
//
// ⚠️ 「之后 / 后」是**唯一**允许的连接词 —— 「3 **小时内**重置」的语义是
// 「在 3 小时内」,不是「3 小时后重置」,那是**偏短**的方向(给出一个比
// 真实更短的冷却 = 号被提前拉起来再失败)。宁可解析不出来(ResetAt 留空,
// 交给账号池的保守冷却兜底),也不给偏短的时长。
var resetAfterRe = regexp.MustCompile(`(\d+)\s*(天|周|小时|分钟|秒钟|秒)\s*(?:之后|后)?\s*重置`)

// resetAfterEnRe 解析英文形态的重置时长("your quota resets in 3 hours")。
//
// ⚠️ **邻近判据**:时长必须**紧跟在 reset 之后**,且
//   - 二者之间不跨句号/换行(同一句子里),
//   - 二者之间不超过 20 个字符(「resets in 3 hours」中间的 " in " 只有 4 个)。
//
// 为什么这么定:评审实测过「全文里只要出现过 reset 就取第一个时长」的做法 ——
// "Your quota resets tomorrow. The request took 5 seconds." 会解析成 **5 秒**,
// 也就是「额度耗尽的号 5 秒后就能用」—— 那正是卡片「坑」段点名的最坏误判。
// 偏短的时长比偏长的有害,所以只认**贴着 reset 的那一个**。
//
// 只认「reset 在前、时长在后」的形态:反过来写成「3 days until it resets」
// 的句子不猜 —— 「5 seconds before it resets」这类句子会把**请求耗时**
// 当成重置时长,又是偏短的方向。
var resetAfterEnRe = regexp.MustCompile(`(?i)\bresets?\b[^.\n]{0,20}?\b(\d+)\s*(hours?|minutes?|days?|seconds?)`)

// classifyText 把「HTTP 200 但正文是拒绝文案」的情况分类。
//
// ⚠️ **判定顺序不能反**:额度识别必须在策略识别之前。
//
// 为什么:magpie 踩过这个坑 —— 笼统的文案会把额度耗尽误判成策略拒绝,
// 后果是「额度耗尽的号被当成策略拒绝,不换号,于是同一个号被反复拉起来再失败」。
//
// ⚠️ 判定按**规则优先级**(先查额度表、再查策略表),**绝不**按 part 先后 ——
// 无分隔符拼接下两个片段可能凑出任意相邻关系,靠位置判定就会在
// ErrQuotaExhausted 与 ErrContentPolicy 之间随机翻转(规格 §3.4 点名的最坏误判)。
func classifyText(text string) error {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	low := strings.ToLower(text)

	if containsAny(low, quotaMarkers) {
		e := &Error{Kind: ErrQuotaExhausted, Message: snippet([]byte(redactSecrets(text)), 300)}
		// ⚠️ 解析不出重置时长时**不要**把 ResetAt 设成 now ——
		// 那等于告诉账号池「额度现在就好了」,会把这个号立刻拉起来再失败一次。
		if d := resetAfterDuration(text); d > 0 {
			e.ResetAt = time.Now().Add(d)
		}
		return e
	}
	if containsAny(low, policyMarkers) {
		return &Error{Kind: ErrContentPolicy, Message: snippet([]byte(redactSecrets(text)), 300)}
	}
	return nil
}

// containsAny 判断小写文本里有没有包含其中任意一个标记。
func containsAny(low string, markers []string) bool {
	for _, m := range markers {
		if strings.Contains(low, strings.ToLower(m)) {
			return true
		}
	}
	return false
}

// resetAfterDuration 从「X 后重置」的文案里解析时长。
// 解析不出来返回 0(调用方自己决定兜底)。
func resetAfterDuration(text string) time.Duration {
	if m := resetAfterRe.FindStringSubmatch(text); m != nil {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			return 0
		}
		if d := unitDuration(m[2]); d > 0 {
			return time.Duration(n) * d
		}
		return 0
	}
	// 英文形态:时长必须**紧跟在 reset 之后**(判据见 resetAfterEnRe 的注释)——
	// 别处出现的时长不算,给出一个偏短的冷却比不给更糟。
	low := strings.ToLower(text)
	m := resetAfterEnRe.FindStringSubmatch(low)
	if m == nil {
		return 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0
	}
	if d := unitDuration(strings.TrimSuffix(m[2], "s")); d > 0 {
		return time.Duration(n) * d
	}
	return 0
}

// unitDuration 把「小时 / hour」这类单位名换成时长。
func unitDuration(unit string) time.Duration {
	switch unit {
	case "天", "day":
		return 24 * time.Hour
	case "周", "week":
		return 7 * 24 * time.Hour
	case "小时", "hour":
		return time.Hour
	case "分钟", "minute":
		return time.Minute
	case "秒", "秒钟", "second":
		return time.Second
	}
	return 0
}

// ─── 错误文本脱敏 ─────────────────────────────────────────────
//
// ⚠️ **执行顺序是有讲究的**:先跑「认证 scheme」那条,再跑「带标签」那条。
// 反过来的话,带标签那条会把 scheme 词本身(Bearer,正好 6 个 ASCII 字符)
// 当成「标签的值」抹掉,真 token 被孤立出来留在错误文本里 ——
// 那是**凭据泄漏**,评审实测到过:
//   redactSecrets("authorization: Bearer s3cr3tvalue123")
//     == "authorization=*** s3cr3tvalue123"   ← token 原样留着
//
// ⚠️ **cookie 那条排在「带标签」那条前面**(账本 M62 收口时改的)。
// 为什么:带标签那条的替换值是 "***",而 **"*" 不在 cookie 规则的值字符集里**
// ⇒ 带标签那条先跑的话,cookie 的**整串**值会被从中间截断,
// 后半截("; other=zzz987654")就留在错误文本里 —— 那是**凭据泄漏**。
//   redactSecrets("Cookie: sid=abc123456; other=zzz987654")
//     标签先跑 → "Cookie: sid=***; other=zzz987654"
//     cookie 先跑 → "Cookie=***"                    ← 后半截也没了
// ⚠️ 「scheme 先于带标签」这条**不变**(见上面)。

// bearerSecretRe 认「认证 scheme + 值」:Bearer xxx(也覆盖 Basic / Digest)。
//
// 值的长度门槛是 **1** —— 评审要求「无论 token 什么形态什么长度都不许剩」,
// 门槛高一点就会漏掉短 token。
//
// 字符集只收 ASCII 的凭据字符(十六进制 / base64 / base64url / JWT 都覆盖得到);
// 代价是**非 ASCII 的凭据形态理论上会漏**(实际凭据都是 ASCII)。
var bearerSecretRe = regexp.MustCompile(`(?i)\b(bearer|basic|digest)\s+([A-Za-z0-9._\-+/=~]+)`)

// secretLabelPattern 是「凭据标签」的形状。
//
// 关键词:authorization / token / secret / password / passwd / key / id / bearer /
// signature / sig。
//
// ⚠️ 形状为什么是「**关键词必须结束一段**」而不是「关键词落在标签的**最后一段**」
// (旧形状是 `(?:[a-z0-9]+[_\-])*(关键词)`):
//
//   - **后缀型**:`password_hash=abc` / `token_value=abc` / `sig_value=abc`
//     —— 旧形状认不出来(关键词不在最后一段);
//   - **粘连型**:`mysig=abc` / `xsignature=abc`
//     —— 旧形状也认不出来(关键词与前词之间**没有分隔符**,没有词边界)。
//
// 新形状:标签先按分隔符(`_` / `-` / 其它非字母数字)切词,
// **关键词必须结束一段**(段内可以粘连前缀,如 `mysig`)才算命中
// —— 上面两种形态一起解决。
//
// ⚠️ 「结束一段」是**硬要求**:关键词后面若还有别的词(段内的粘连后缀,
// 如 `signaturevalue=abc`),就**认不出来** —— 那是本形状的已知边界。
//
// ⚠️ 「sig」是 estuary 的**资产级一次性下载签名** ——
// `internal/imgapi/assets.go` 自己写着它「等同资产级 bearer capability」,
// 按项目自己的描述它就是凭据,不许留在错误文本里。
//
// ⚠️ 「cookie」**不在**这里 —— cookie 有自己的规则(cookieSecretRe),
// 它要抹的是**整串** cookie 值("k=v; k2=v2"),不是第一段。
//
// ⚠️ 扩表会**多抹一点散文**(比如 {"id":"file_x"} 里的 id 也会被抹,
// `valid=1` / `monkey=1` 这类也会被抹)——
// 这是**已知且可接受**的取舍:宁可丢一点诊断信息,也不能漏凭据。
const secretLabelPattern = `(?:[a-z0-9_\-]*)(?:authorization|token|secret|password|passwd|key|id|bearer|signature|sig)(?:[_\-][a-z0-9_\-]*)?`

// labelledSecretRe 认「带标签的凭据」:token=xxx / secret: xxx / authorization: xxx。
//
// ⚠️ 标签与分隔符之间必须容忍一个**可选的引号** ——
// JSON 形状的键是 `"token":"值"`,标签后面多了一个**闭引号**
// (否则 `\btoken\b\s*[:=]` 匹配不上 `"token":`,JSON 形态的凭据一个都认不出来)。
//
// ⚠️ 值**不含空格** —— 值后面跟的是空格就算另一个词了。
// 这条规则**不认识认证 scheme**:scheme 由上面那条处理。
var labelledSecretRe = regexp.MustCompile(`(?i)\b(` + secretLabelPattern + `)\b["']?\s*[:=]\s*["']?([A-Za-z0-9._\-+/=~]+)`)

// cookieSecretRe 认 cookie 的值。
//
// cookie 的值常常是 "k=v; k2=v2" 一串 —— 只抹第一段会漏,所以这里按
// 「抹掉整串 cookie 值」处理(段与段之间允许有空格)。
//
// 标签允许 "set-cookie" 这种**连字符前缀**。
var cookieSecretRe = regexp.MustCompile(`(?i)\b((?:[a-z0-9]+[_\-])*cookie)\b["']?\s*[:=]\s*["']?[A-Za-z0-9._\-+/=~]+(?:\s*;\s*[A-Za-z0-9._\-+/=~]+)*`)

// jwtRe 认 JWT(上游的 access token 就是这种形态)。
var jwtRe = regexp.MustCompile(`eyJ[A-Za-z0-9_\-]+\.[A-Za-z0-9_\-]+\.[A-Za-z0-9_\-]+`)

// emailRe 认邮箱。
var emailRe = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)

// redactSecrets 把正文里「长得像凭据」的东西抹掉。
//
// 为什么:**截断不等于脱敏**。Error.Message 是上游正文,而正文是上游可控的 ——
// 万一上游把 token/cookie/邮箱回显进来,原样进错误文本就等于把它抄进了
// 账号池日志。所以这里抹一遍。
//
// ⚠️ **已知取舍(M46)**:宁可丢一点诊断信息,也不能漏凭据。
// 值字符集只收 ASCII,所以**中文散文不会被误抹**
// (「token: 建议重新登录」原样保留 —— 值不是 ASCII,匹配不上);
// 但**英文散文会被误抹**:「token: please sign in again」会变成
// 「token=*** sign in again」("please" 正好 6 个字符,过了门槛)。
// 这条取舍是**故意**的:门槛不能为了保住散文而抬高(那会放大漏抹面)。
//
// 副作用:认证 scheme 先跑、带标签后跑时,输出可能是
// 「authorization=*** ***」这种轻微冗余 —— 宁可丑,也不能让真 token 剩下一个字符。
func redactSecrets(text string) string {
	text = bearerSecretRe.ReplaceAllString(text, "${1} ***")
	// ⚠️ cookie 必须在带标签**之前**(理由见本节开头的注释)。
	text = cookieSecretRe.ReplaceAllString(text, "${1}=***")
	text = labelledSecretRe.ReplaceAllString(text, "${1}=***")
	text = jwtRe.ReplaceAllString(text, "***")
	text = emailRe.ReplaceAllString(text, "***")
	return text
}
