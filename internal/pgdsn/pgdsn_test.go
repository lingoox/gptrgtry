package pgdsn

import (
	"errors"
	"strings"
	"testing"
)

// TestScrub_CoversAllDSNShapes —— T53.34:四种 DSN 形态里的口令都不许进错误文本。
//
// ⚠️ **四种形态**(评审实测过的)——
//  1. URL 形态:`postgres://u:pw@h/db`
//  2. keyword/value 形态:`host=h user=u password=pw dbname=db`
//     (PG 官方支持的另一种写法)
//  3. percent 编码形态:`postgres://u:p%40ss@h/db`(解码后的 `p@ss` 才是真身)
//  4. URI query 形态:`postgres://u@h/db?password=zzz`
//     (libpq 的 URI query 是**合法的连接参数位置**)
//
// ⚠️ **断言要写死** —— 不许断言「包含 `[口令已隐藏]`」这种依赖具体措辞的话;
// 只断言「口令**一个字都不许出现**」与「DSN 原文一个字都不许出现」。
func TestScrub_CoversAllDSNShapes(t *testing.T) {
	const (
		longPW = "s3cr3t-pass"
		encPW  = "p%40ssw0rd" // DSN 里的形态
		decPW  = "p@ssw0rd"   // 解码后的真身
	)
	cases := []struct {
		name     string
		dsn      string
		password string // 真身(解码后)
		encoded  string // DSN 里出现的形态
	}{
		{"URL 形态", "postgres://u:" + longPW + "@h/db", longPW, longPW},
		{"keyword/value 形态", "host=h user=u password=" + longPW + " dbname=db", longPW, longPW},
		{"percent 编码形态", "postgres://u:" + encPW + "@h/db", decPW, encPW},
		{"URI query 形态", "postgres://u@h/db?password=" + longPW + "&x=1", longPW, longPW},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// ① 错误文本里带**整个 DSN**。
			msg := Scrub(c.dsn, errors.New("连接失败: "+c.dsn)).Error()
			assertNoSecret(t, msg, c.dsn, c.password, c.encoded)
			if !strings.Contains(msg, "连接失败") {
				t.Errorf("错误文本把原始信息也抹掉了:%q", msg)
			}
			// ② 错误文本里**只有口令**(没有整个 DSN)——
			//    ⚠️ 这一条才是 keyword/value 形态与 percent 解码形态的**判别力**所在:
			//    DSN 原文的整体替换在这里帮不上忙,只能靠口令本身被脱敏。
			msg2 := Scrub(c.dsn, errors.New("认证失败: "+c.password)).Error()
			assertNoSecret(t, msg2, c.dsn, c.password, c.encoded)
			if !strings.Contains(msg2, "认证失败") {
				t.Errorf("错误文本把原始信息也抹掉了:%q", msg2)
			}
		})
	}

	// ⚠️ **短口令**:不参与逐字替换(否则整条消息会被打成碎片),
	// 但 **DSN 原文仍然一个字都不许进错误文本**。
	t.Run("短口令形态", func(t *testing.T) {
		const dsn = "postgres://u:a@h/db"
		msg := Scrub(dsn, errors.New("连接失败: "+dsn+" (syntax error)")).Error()
		if strings.Contains(msg, dsn) {
			t.Errorf("错误文本里出现了 DSN 原文:%q", msg)
		}
		if !strings.Contains(msg, "syntax error") {
			t.Errorf("短口令把错误消息打成碎片了:%q", msg)
		}
	})

	// ⚠️ **加号不当空格** —— 口令 `ab+cd` 解码时**不能**变成 `a b`。
	//
	// 用 url.QueryUnescape 的话,`ab+cd` 会解成 `ab cd`
	// ⇒ `ab cd` 被登记成待脱敏口令 ⇒ **不相关文本**里的 `ab cd` 被误抹。
	t.Run("加号不当空格", func(t *testing.T) {
		const dsn = "postgres://u:ab+cd@h/db"
		msg := Scrub(dsn, errors.New("无关文本里有 ab cd,不该被抹掉")).Error()
		if !strings.Contains(msg, "ab cd") {
			t.Errorf("口令里的加号被当成了空格 ⇒ 不相关文本被误抹:%q", msg)
		}
		// ⚠️ 但 DSN 原文仍然一个字都不许进错误文本。
		msg2 := Scrub(dsn, errors.New("连接失败: "+dsn)).Error()
		if strings.Contains(msg2, dsn) {
			t.Errorf("错误文本里出现了 DSN 原文:%q", msg2)
		}
	})

	// ⚠️ **不含 DSN 的错误原样返回** —— 别误伤。
	t.Run("无关错误原样返回", func(t *testing.T) {
		orig := errors.New("语法错误")
		err := Scrub("postgres://u:p@h/db", orig)
		if err.Error() != "语法错误" {
			t.Errorf("错误文本 = %q,想要原样返回", err.Error())
		}
		// ⚠️ **身份也要保住** —— 不只是文本一样:
		//   一个「无论改没改都 errors.New(msg)」的写法**文本照样对**
		//   ⇒ 少了这一句,「原样返回」这条断言**没有牙**。
		if !errors.Is(err, orig) {
			t.Errorf("原样返回时丢了错误身份:errors.Is 不认得出原错误")
		}
		if Scrub("postgres://u:p@h/db", nil) != nil {
			t.Errorf("nil 错误不该被包成非 nil")
		}
	})

	// ⚠️ **Passwords 要给全形态** —— 少一种 = 那一种形态的口令原样泄漏。
	t.Run("Passwords 给全形态", func(t *testing.T) {
		got := Passwords("postgres://u:p%40ss@h/db?password=zzz")
		for _, want := range []string{"p%40ss", "p@ss", "zzz"} {
			if !contains(got, want) {
				t.Errorf("Passwords 里没有 %q: %v", want, got)
			}
		}
	})
}

// assertNoSecret 断言错误文本里没有 DSN 原文、也没有口令的任何形态。
func assertNoSecret(t *testing.T, msg string, secrets ...string) {
	t.Helper()
	for _, s := range secrets {
		if s == "" {
			continue
		}
		if strings.Contains(msg, s) {
			t.Errorf("错误文本里出现了不该出现的串 %q:%q", s, msg)
		}
	}
}

// contains 判断列表里有没有这个值。
func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
