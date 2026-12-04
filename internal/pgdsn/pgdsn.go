// Package pgdsn 负责把 DSN(及其中的口令)从错误文本里抹掉。
//
// ⚠️ **为什么要有它** —— 本卡有**三个** Postgres 实现
// (internal/pool/postgres · internal/token · internal/usage)
// ⇒ 三处都要做同一件事:**DSN 里有口令 ⇒ 口令与 DSN 一个字都不许进错误文本**(D9)
// ⇒ **不许抄三份** —— 安全相关的代码抄三份 ⇒ 改一处忘两处
// ⇒ 这里是**唯一**的那一份。
//
// ⚠️ **口令解码用 url.PathUnescape,不用 url.QueryUnescape** ——
// 后者把 `+` 当空格 ⇒ 口令 `a+b` 会解成 `a b`
// ⇒ `a b` 也被登记成待脱敏口令 ⇒ **不相关文本里的 `a b` 被误抹**。
package pgdsn

import (
	"errors"
	"net/url"
	"strings"
)

// minScrubPasswordLen 是「口令太短 ⇒ 不做逐字替换」的门槛。
//
// ⚠️ **为什么要有门槛** —— 口令短到一两个字符时,`strings.ReplaceAll` 会把
// 整条消息打成碎片(例如 "syntax error" 里的 "a" 被替换掉 ⇒ 错误信息全毁,
// 没法排查)。⇒ 短口令**不参与逐字替换**;
// ⚠️ 但**DSN 原文的整体替换照旧** ⇒ DSN 仍然一个字都不许进错误文本。
const minScrubPasswordLen = 4

// Scrub 返回一个错误:原错误文本里的 DSN 与口令已被抹掉。
//
// ⚠️ **故意不保留 %w 链** —— 包裹会把可能含 DSN 的原始文本又拼回去。
//
// ⚠️ **原错误里没有 DSN、也没有口令 ⇒ 原样返回** —— 别误伤无关的错误。
func Scrub(dsn string, err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	changed := false
	// ⚠️ **DSN 原文的整体替换不受长度门槛限制** ——
	//   它是一整段,不会误伤 ⇒ 短口令的 DSN 也照样不进错误文本。
	if dsn != "" && strings.Contains(msg, dsn) {
		msg = strings.ReplaceAll(msg, dsn, "[DSN 已隐藏]")
		changed = true
	}
	// ⚠️ **口令逐字替换要过长度门槛** —— 见 minScrubPasswordLen。
	for _, secret := range Passwords(dsn) {
		if len(secret) < minScrubPasswordLen {
			continue
		}
		if strings.Contains(msg, secret) {
			msg = strings.ReplaceAll(msg, secret, "[口令已隐藏]")
			changed = true
		}
	}
	if !changed {
		return err
	}
	return errors.New(msg)
}

// Passwords 返回 DSN 里可能出现的口令的**全部形态**
// (原样 / percent 解码 / keyword=value 形态 / URI query 形态)。
//
// ⚠️ **为什么要给全部形态** —— 同一个口令在错误文本里可能是**任何一种样子**:
//   - 原样:`postgres://u:pw@h/db` 里的 `pw`;
//   - percent 解码:`postgres://u:p%40ss@h/db` 里的 `p@ss`(这才是真身);
//   - keyword/value:`host=h password=pw dbname=db` 里的 `pw`;
//   - URI query:`postgres://u@h/db?password=zzz` 里的 `zzz`
//     (libpq 的 URI query 是**合法的连接参数位置**)。
//
// ⇒ 少一种形态 = 那一种形态的口令原样泄漏进错误文本。
func Passwords(dsn string) []string {
	out := make([]string, 0, 4)
	seen := make(map[string]bool, 4)
	add := func(s string) {
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, s)
	}
	for _, pw := range rawPasswords(dsn) {
		add(pw)
		if dec, ok := decodePassword(pw); ok {
			add(dec)
		}
	}
	return out
}

// rawPasswords 按三种 DSN 形态把口令**原样**抠出来(不解码)。
//
// ⚠️ **三种形态各走各的** —— 抠不出来就返回空串,
//
//	别用「一种形态的结果」去覆盖另一种形态的答案。
func rawPasswords(dsn string) []string {
	var out []string
	if pw := userinfoPassword(dsn); pw != "" {
		out = append(out, pw)
	}
	if pw := keywordValuePassword(dsn); pw != "" {
		out = append(out, pw)
	}
	if pw := queryPassword(dsn); pw != "" {
		out = append(out, pw)
	}
	return out
}

// userinfoPassword 从 URL 形态的 DSN 里抠出口令。
//
// ⚠️ **认的形态** —— `postgres://user:password@host/db`
//
// ⚠️ 返回的是**原样**的口令(percent 编码的不解码)——
// 解码形态由 decodePassword 负责。
func userinfoPassword(dsn string) string {
	i := strings.Index(dsn, "://")
	if i < 0 {
		return ""
	}
	rest := dsn[i+3:]
	at := strings.Index(rest, "@")
	if at < 0 {
		return ""
	}
	userinfo := rest[:at]
	colon := strings.Index(userinfo, ":")
	if colon < 0 {
		return ""
	}
	return userinfo[colon+1:]
}

// keywordValuePassword 从 keyword/value 形态的 DSN 里抠出 `password=` 的值。
//
// ⚠️ **为什么不能只靠 URL 形态** —— keyword/value 是 PG 官方支持的另一种写法
// (`psql "host=... password=..."`),运维给的 DSN 可能是这种
// ⇒ 只认 `://` 就会让口令**原样泄漏**进错误文本。
func keywordValuePassword(dsn string) string {
	for _, field := range splitDSNFields(dsn) {
		v, ok := strings.CutPrefix(field, "password=")
		if !ok {
			continue
		}
		// ⚠️ PG 的 keyword/value 允许单引号包裹的值 ⇒ 去掉外层引号。
		if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
			v = v[1 : len(v)-1]
		}
		return v
	}
	return ""
}

// queryPassword 从 URI 的 query 部分抠出 `password=` 的值。
//
// ⚠️ **为什么必须认这一形态** —— libpq 的 URI **query 部分是合法的连接参数位置**
// (`postgres://u@h/db?password=zzz`)⇒ 不认它 ⇒ 口令原样进错误文本。
func queryPassword(dsn string) string {
	i := strings.Index(dsn, "?")
	if i < 0 {
		return ""
	}
	for _, field := range strings.Split(dsn[i+1:], "&") {
		key, value, ok := strings.Cut(field, "=")
		if !ok {
			continue
		}
		if !strings.EqualFold(key, "password") {
			continue
		}
		return value
	}
	return ""
}

// splitDSNFields 按空格切开 keyword/value 形态的 DSN。
//
// ⚠️ **单引号里的空格不算分隔符** —— PG 允许 `password='a b'`。
func splitDSNFields(dsn string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	for _, r := range dsn {
		switch {
		case r == '\'':
			inQuote = !inQuote
			cur.WriteRune(r)
		case (r == ' ' || r == '\t') && !inQuote:
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// decodePassword 解出口令的 percent 编码形态。
//
// ⚠️ **用 url.PathUnescape,不用 url.QueryUnescape** ——
//
//	后者把 `+` 当空格 ⇒ 口令 `a+b` 解成 `a b`
//	⇒ `a b` 也被登记成待脱敏口令 ⇒ 不相关文本里的 `a b` 被误抹。
//
// ⚠️ **解不出变化就当没有编码形态** —— 免得把同一份口令登记两遍。
func decodePassword(s string) (string, bool) {
	dec, err := url.PathUnescape(s)
	if err != nil || dec == s {
		return "", false
	}
	return dec, true
}
