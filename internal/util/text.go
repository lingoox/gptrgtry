package util

// ─── 自由文本脱敏 ─────────────────────────────────────────────
//
// # 为什么要它
//
// RedactSecrets 只认「凭据词」(token= / password= / 邮箱 / JWT / cookie),
// **不认代理形状** ⇒ DSN 里的口令( postgres://user:pw@host/db )过它一遍**还在**
// ⇒ 光靠 RedactSecrets 的自由文本面是有洞的。
//
// RedactText 是「自由文本」那一档的**统一入口**:
//  1. 文本里 **URL 形状**的片段走 RedactProxy(全仓唯一的代理形状知识)
//     ⇒ DSN / 代理 URL 的口令被抹成掩码;
//  2. 剩下的文本走 RedactSecrets(凭据词)。
//
// # 为什么先 URL 后凭据词(顺序不许反)
//
// 反过来的话,凭据词那条(emailRe)会**先**把 `pw@db.example.com` 认走
// ⇒ URL 那条就无从下手 ⇒ **口令整条留在文本里**。
//
//	"postgres://user:pw@db.example.com/db"
//	  先 RedactSecrets ⇒ "postgres://user:***/db"   ← user: 后面的 pw 没了,URL 也碎了
//	  先 RedactProxy   ⇒ "postgres://user:xxxxx@db.example.com/db" ⇒ 口令已抹
//
// ⚠️ **宁可多抹一点散文** —— 本包的口径是「诊断信息可以丢,凭据不能漏」。
// RedactProxy 认不出来的 URL 形状会变成 "***"(整条 URL 都没了),
// 而 RedactSecrets 会把英文散文里的 "token: please sign in again" 抹掉一半。
// 这两条都是**故意的**。

// RedactText 对自由文本脱敏。
//
// # 口径
//
//   - 文本里 **URL 形状**的片段走 RedactProxy
//     ⇒ DSN( postgres://user:pw@host/db )与代理 URL 里的**口令**被抹成掩码,
//     host / 端口 / 用户名**留着**(诊断价值不丢);
//   - 剩下的文本走 RedactSecrets
//     ⇒ token= / password= / 邮箱 / JWT / cookie 那一类被抹;
//   - 空串返回空串。
//
// # 典型用法
//
//	reason := util.RedactText(err.Error()) // 写进报告/失败明细之前
//
// # 与 RedactSecrets / RedactProxy 的区别
//
//   - RedactSecrets:**只**认凭据词(不认代理/DSN 形状);
//   - RedactProxy:**只**处理代理地址(拿一整条地址进来);
//   - RedactText:**自由文本**那一档 —— 先按 URL 形状切,再按凭据词切。
func RedactText(text string) string {
	if text == "" {
		return ""
	}
	// ⚠️ **顺序**:先抹 URL 形状,再抹凭据词(理由见本文件开头的注释)。
	text = urlInTextRe.ReplaceAllStringFunc(text, RedactProxy)
	return RedactSecrets(text)
}
