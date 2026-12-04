package util

import (
	"regexp"
)

// ─── 凭据词脱敏 ─────────────────────────────────────────────
//
// ⚠️ **执行顺序是有讲究的**:先跑「认证 scheme」那条,再跑「带标签」那条。
// 反过来的话,带标签那条会把 scheme 词本身(Bearer,正好 6 个 ASCII 字符)
// 当成「标签的值」抹掉,真 token 被孤立出来留在错误文本里 ——
// 那是**凭据泄漏**,评审实测到过:
//   RedactSecrets("authorization: Bearer s3cr3tvalue123")
//     == "authorization=*** s3cr3tvalue123"   ← token 原样留着
//
// ⚠️ **cookie 那条排在「带标签」那条前面**(账本 M62 收口时改的)。
// 为什么:带标签那条的替换值是 "***",而 **"*" 不在 cookie 规则的值字符集里**
// ⇒ 带标签那条先跑的话,cookie 的**整串**值会被从中间截断,
// 后半截("; other=zzz987654")就留在错误文本里 —— 那是**凭据泄漏**。
//   RedactSecrets("Cookie: sid=abc123456; other=zzz987654")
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

// RedactSecrets 把正文里「长得像凭据」的东西抹掉。
//
// 为什么:**截断不等于脱敏**。错误正文是上游可控的 ——
// 万一上游把 token/cookie/邮箱回显进来,原样进错误文本就等于把它抄进了
// 账号池日志。所以这里抹一遍。
//
// # 为什么放在 internal/util
//
// 以前只有 internal/imgapi 一份(`redactSecrets`),internal/auth **没有**
// ⇒ auth 侧的自由文本凭据面没有兜底(账本 **M728**)。
// 内部/auth / internal/imgapi / internal/proxy 三份「代理错误拼装」
// 抄了三份 ⇒ 迟早漂(账本 **M727**、**M725**)
// ⇒ 现在这一份是**全仓唯一**的凭据词脱敏实现,三个包共用。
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
func RedactSecrets(text string) string {
	text = bearerSecretRe.ReplaceAllString(text, "${1} ***")
	// ⚠️ cookie 必须在带标签**之前**(理由见本节开头的注释)。
	text = cookieSecretRe.ReplaceAllString(text, "${1}=***")
	text = labelledSecretRe.ReplaceAllString(text, "${1}=***")
	text = jwtRe.ReplaceAllString(text, "***")
	text = emailRe.ReplaceAllString(text, "***")
	return text
}
