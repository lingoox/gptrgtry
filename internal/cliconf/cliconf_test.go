package cliconf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeConf 写一个临时配置文件,返回它的路径。
func writeConf(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "local.conf")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("写配置文件: %v", err)
	}
	return path
}

// T48.1 SplitConfigArg:四种写法都认,没有 -config 时参数原样返回,缺路径时报错。
func TestSplitConfigArg(t *testing.T) {
	// 四种写法都要摘出同一个路径,剩下的参数原样保留。
	cases := [][]string{
		{"-config", "local.conf", "-list-proxies"},
		{"-config=local.conf", "-list-proxies"},
		{"--config", "local.conf", "-list-proxies"},
		{"--config=local.conf", "-list-proxies"},
	}
	for _, args := range cases {
		path, rest, err := SplitConfigArg(args)
		if err != nil {
			t.Fatalf("SplitConfigArg(%v) 报错: %v", args, err)
		}
		if path != "local.conf" {
			t.Errorf("SplitConfigArg(%v) path = %q, want local.conf", args, path)
		}
		// 剩下的参数里不能还留着 -config/--config,否则会被 flag 包当成开关。
		for _, r := range rest {
			if strings.Contains(r, "config") {
				t.Errorf("SplitConfigArg(%v) 剩下的参数里还有 config: %v", args, rest)
			}
		}
	}
}

// T48.1 没有 -config 时:路径是空串,参数原样返回。
func TestSplitConfigArg_NoConfig(t *testing.T) {
	args := []string{"-list-proxies", "-proxy-file", "proxies.txt"}
	path, rest, err := SplitConfigArg(args)
	if err != nil {
		t.Fatalf("SplitConfigArg 报错: %v", err)
	}
	if path != "" {
		t.Errorf("path = %q, want 空串", path)
	}
	if len(rest) != len(args) {
		t.Fatalf("rest = %v, want %v", rest, args)
	}
	for i := range args {
		if rest[i] != args[i] {
			t.Errorf("rest[%d] = %q, want %q", i, rest[i], args[i])
		}
	}
}

// T48.1 -config 后面没跟路径要报错(不能悄悄当成空路径)。
func TestSplitConfigArg_MissingPath(t *testing.T) {
	if _, _, err := SplitConfigArg([]string{"-config"}); err == nil {
		t.Fatal("-config 后面没路径应该报错")
	}
	if _, _, err := SplitConfigArg([]string{"-list-proxies", "--config"}); err == nil {
		t.Fatal("--config 后面没路径应该报错")
	}
}

// T48.2 注释与空行忽略,--开关=值 也认(产出 -开关=值)。
func TestConfigFileArgs(t *testing.T) {
	path := writeConf(t, `# 这是注释

-proxy-file=proxies.txt
--proxy-platform=Default
`)
	got, err := ConfigFileArgs(path)
	if err != nil {
		t.Fatalf("ConfigFileArgs 报错: %v", err)
	}
	want := []string{"-proxy-file=proxies.txt", "-proxy-platform=Default"}
	if len(got) != len(want) {
		t.Fatalf("参数 = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("参数[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

// T53.39 **非 DSN 的凭据**也不能进错误文本（协调方验收时发现的缺口 · M706）。
//
// ⚠️ **为什么单开这一组** —— `redactLine` 原本只认 **DSN** 形态
// ⇒ 配置文件里的**代理口令**与**节点注册密钥**会**原样**被回显
// ⇒ 而这一行之所以被回显，恰恰是因为它**漏了 `-` 前缀**
// ⇒ 运维漏写一个横杠 ⇒ 整行连口令一起进 stderr ⇒ 进日志/告警/工单。
//
// ⚠️ **每个用例一个文件** —— `ConfigFileArgs` 遇到**第一个**非法行就返回
// ⇒ 三个非法行写同一个文件时,后两个根本不会被回显 ⇒ 断言会**恒真**、测不出东西。
//
// ⚠️ **探针只断言「真实值不出现」** —— 不去断言「`***` / `xxxxx` 出现没出现」。
func TestConfigFileArgs_BadLineNeverEchoesNonDSNCredentials(t *testing.T) {
	cases := []struct {
		name   string
		line   string
		secret string
		key    string
	}{
		{
			name:   "代理口令(四段式)",
			line:   "proxy=1.2.3.4:8080:bob:placeholder-proxy-pw",
			secret: "placeholder-proxy-pw",
			key:    "proxy",
		},
		{
			name:   "节点注册密钥",
			line:   "control-secret=placeholder-control-secret",
			secret: "placeholder-control-secret",
			key:    "control-secret",
		},
		{
			name:   "粘性网关口令",
			line:   "proxy-token=placeholder-proxy-token",
			secret: "placeholder-proxy-token",
			key:    "proxy-token",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writeConf(t, c.line+"\n")
			_, err := ConfigFileArgs(path)
			if err == nil {
				t.Fatal("不是开关的行应该报错")
			}
			msg := err.Error()
			if strings.Contains(msg, c.secret) {
				t.Errorf("错误文本里有凭据: %q", msg)
			}
			// ⚠️ **诊断价值要留住** —— 行号在、「不是开关」这个提示在。
			if !strings.Contains(msg, "第 1 行") {
				t.Errorf("错误 = %v, want 提到「第 1 行」", err)
			}
			if !strings.Contains(msg, "不是开关") {
				t.Errorf("错误 = %v, want 提到「不是开关」", err)
			}
			// ⚠️ **还要认得出是哪个开关** —— 键名照旧回显，值被抹。
			if !strings.Contains(msg, c.key) {
				t.Errorf("错误 = %v, want 还能认出开关名 %q", err, c.key)
			}
		})
	}
}

// T53.40 **整行的每一个 key=value 片段**都要扫（协调方第二轮验收发现的缺口 · M706）。
//
// ⚠️ **为什么单开这一组** —— 之前的实现只切了**第一个** `=`
// ⇒ `foo=bar control-secret=…` 这种「一行里挤了多个开关」的写法
//
//	后面的凭据会**原样**出去 ⇒ 节点注册密钥泄漏。
//
// ⚠️ **凭据词表不许是「具体开关名白名单」** ——
//
//	`credential` / `auth` / `proxy-passphrase` 这类名字都不在旧表里
//	⇒ 新造一个凭据开关 = 开一个泄漏口 ⇒ 改成「键名含凭据词」。
//
// ⚠️ **每个用例一个文件** —— `ConfigFileArgs` 遇到**第一个**非法行就返回
// ⇒ 多个非法行写同一个文件时,后两个根本不会被回显 ⇒ 断言会**恒真**、测不出东西。
func TestConfigFileArgs_BadLineScansEveryFragment(t *testing.T) {
	cases := []struct {
		name   string
		line   string
		secret string
	}{
		{
			name:   "一行里挤了多个开关",
			line:   "foo=bar control-secret=placeholder-multi-secret",
			secret: "placeholder-multi-secret",
		},
		{
			name:   "凭据词表外的开关名(credential)",
			line:   "credential=placeholder-credential",
			secret: "placeholder-credential",
		},
		{
			name:   "凭据词表外的开关名(auth)",
			line:   "auth=placeholder-auth",
			secret: "placeholder-auth",
		},
		{
			name:   "后缀表漏掉的开关名(passphrase)",
			line:   "proxy-passphrase=placeholder-passphrase",
			secret: "placeholder-passphrase",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writeConf(t, c.line+"\n")
			_, err := ConfigFileArgs(path)
			if err == nil {
				t.Fatal("不是开关的行应该报错")
			}
			msg := err.Error()
			if strings.Contains(msg, c.secret) {
				t.Errorf("错误文本里有凭据: %q", msg)
			}
			// ⚠️ **诊断价值要留住** —— 行号在、「不是开关」这个提示在。
			if !strings.Contains(msg, "第 1 行") {
				t.Errorf("错误 = %v, want 提到「第 1 行」", err)
			}
			if !strings.Contains(msg, "不是开关") {
				t.Errorf("错误 = %v, want 提到「不是开关」", err)
			}
		})
	}
}

// T53.41 **不是凭据的值不许被误抹**（诊断价值）。
//
// ⚠️ **为什么要有这一组** —— 脱敏规则一旦写得太宽
// （「凡是值就抹」⇒ `proxy-file=proxies.txt` 也被抹掉）
// ⇒ 错误文本里什么信息都没有 ⇒ 运维无从下手。
// ⇒ 断言的是「该保留的还在」,不是「`***` 出现没出现」。
func TestConfigFileArgs_BadLineKeepsNonSensitiveValues(t *testing.T) {
	cases := []struct {
		name string
		line string
		keep string
	}{
		{name: "代理池文件路径", line: "proxy-file=proxies.txt", keep: "proxy-file=proxies.txt"},
		{name: "没有凭据的代理地址", line: "proxy=1.2.3.4:8080", keep: "proxy=1.2.3.4:8080"},
		{name: "没有凭据的 DSN", line: "accounts-dsn=postgres://127.0.0.1:1/db", keep: "accounts-dsn=postgres://127.0.0.1:1/db"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writeConf(t, c.line+"\n")
			_, err := ConfigFileArgs(path)
			if err == nil {
				t.Fatal("不是开关的行应该报错")
			}
			msg := err.Error()
			if !strings.Contains(msg, c.keep) {
				t.Errorf("错误 = %v, want 原样保留 %q", err, c.keep)
			}
		})
	}
}

// T53.42 `=` 两侧有空格 / 根本没有 `=` 时,凭据也不许进错误文本（F4 · 上一轮引入的回归）。
//
// ⚠️ **为什么单开这一组** —— 上一轮把片段识别改成「按空白切 token」
// ⇒ `control-secret = value` 被切成 `key` / `=` / `value` **三个** token
// ⇒ 键名与值都认不出来 ⇒ 凭据**原样**回显（那是上一轮 diff 引入的回归）。
//
// ⚠️ **每个用例一个文件** —— `ConfigFileArgs` 遇到**第一个**非法行就返回
// ⇒ 多个非法行写同一个文件时,后面的根本不会被回显 ⇒ 断言**恒真**、测不出东西。
//
// ⚠️ **断言只查「真实值不出现」** —— 不去断言「`***` 出现没出现」（那种断言恒真）。
func TestConfigFileArgs_BadLineWithSpacesAroundEquals(t *testing.T) {
	cases := []struct {
		name   string
		line   string
		secret string
	}{
		{
			name:   "等号两侧都有空格",
			line:   "control-secret = placeholder-space-secret",
			secret: "placeholder-space-secret",
		},
		{
			name:   "等号前有空格",
			line:   "control-secret =placeholder-space-secret",
			secret: "placeholder-space-secret",
		},
		{
			name:   "等号后有空格",
			line:   "control-secret= placeholder-space-secret",
			secret: "placeholder-space-secret",
		},
		{
			name:   "根本没有等号",
			line:   "control-secret placeholder-space-secret",
			secret: "placeholder-space-secret",
		},
		{
			name:   "制表符当分隔",
			line:   "control-secret\t=\tplaceholder-tab-secret",
			secret: "placeholder-tab-secret",
		},
		{
			// ⚠️ **这条的尾巴自带 `secret`** ⇒ 即便「值不吃到行尾」,
			//   尾巴也会被**另一条规则**（孤零零的含凭据词片段 ⇒ 整段抹掉）顺手抹掉
			//   ⇒ **这条断言恒真,测不到「值吃到行尾」那一层**
			//   ⇒ 有牙的是下面两条尾巴**不含凭据词**的用例。
			name:   "凭据值里带空格(尾巴自带凭据词)",
			line:   "control-secret=my placeholder-space-secret",
			secret: "placeholder-space-secret",
		},
		{
			// ⚠️ **尾巴不许含任何凭据词**（secret/token/password/passwd/
			//   passphrase/apikey/api-key/key/credential/auth）
			//   —— 否则尾巴会被**另一条规则**顺手抹掉 ⇒ 断言又变成恒真。
			name:   "凭据值里带空格(尾巴不含凭据词)",
			line:   "control-secret=my placeholder-tail-value",
			secret: "placeholder-tail-value",
		},
		{
			// ⚠️ **同一层、没有 `=` 的那一支** —— 「值吃到行尾」在
			//   `scanFragments` 里有**两处**（有 `=` 的分支 / 没有 `=` 的分支）
			//   ⇒ 两处都要有用例钉住。
			name:   "凭据值里带空格(没有等号,尾巴不含凭据词)",
			line:   "control-secret my placeholder-tail-value",
			secret: "placeholder-tail-value",
		},
		{
			name:   "带空格的代理口令(四段式)",
			line:   "proxy = 1.2.3.4:8080:bob:placeholder-proxy-pw",
			secret: "placeholder-proxy-pw",
		},
		{
			name:   "带空格的凭据开关(credential)",
			line:   "credential = placeholder-credential",
			secret: "placeholder-credential",
		},
		{
			name:   "带空格的代理口令(URL 形态)",
			line:   "proxy = http://bob:placeholder-proxy-pw@1.2.3.4:8080",
			secret: "placeholder-proxy-pw",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writeConf(t, c.line+"\n")
			_, err := ConfigFileArgs(path)
			if err == nil {
				t.Fatal("不是开关的行应该报错")
			}
			msg := err.Error()
			if strings.Contains(msg, c.secret) {
				t.Errorf("错误文本里有凭据: %q", msg)
			}
			// ⚠️ **诊断价值要留住** —— 行号在、「不是开关」这个提示在。
			if !strings.Contains(msg, "第 1 行") {
				t.Errorf("错误 = %v, want 提到「第 1 行」", err)
			}
			if !strings.Contains(msg, "不是开关") {
				t.Errorf("错误 = %v, want 提到「不是开关」", err)
			}
		})
	}
}

// T53.45 孤零零的一个含凭据词片段（F6 · N4）—— 它自己更可能是那个值。
//
// ⚠️ **为什么单开这一组** —— 运维把**值**单独写一行（`-` 漏了、键也漏了）
// ⇒ 这一行正好会被回显 ⇒ 那就是**整条凭据**进 stderr ⇒ 进日志/告警/工单。
// ⇒ 这一层（`maskAll`：孤零零的含凭据词片段整段抹掉）是上一轮新加的，
// 但**没有用例钉住** ⇒ 摘掉它 `go test ./internal/cliconf/` 仍然全绿。
//
// ⚠️ **断言挑「真正会被摘掉的那一段」** —— 断言 `control-secret` 不出现；
// **不**断言「`***` 出现没出现」（那种断言恒真，测不出东西）。
//
// ⚠️ **每个用例一个文件** —— `ConfigFileArgs` 遇到**第一个**非法行就返回。
func TestConfigFileArgs_BadLineMasksLoneSensitiveFragment(t *testing.T) {
	cases := []struct {
		name   string
		line   string
		secret string
	}{
		{
			name:   "孤零零的凭据键名",
			line:   "control-secret",
			secret: "control-secret",
		},
		{
			name:   "孤零零的凭据值",
			line:   "placeholder-credential",
			secret: "placeholder-credential",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writeConf(t, c.line+"\n")
			_, err := ConfigFileArgs(path)
			if err == nil {
				t.Fatal("不是开关的行应该报错")
			}
			msg := err.Error()
			if strings.Contains(msg, c.secret) {
				t.Errorf("错误文本里有凭据: %q", msg)
			}
			// ⚠️ **诊断价值要留住** —— 行号在、「不是开关」这个提示在。
			if !strings.Contains(msg, "第 1 行") {
				t.Errorf("错误 = %v, want 提到「第 1 行」", err)
			}
			if !strings.Contains(msg, "不是开关") {
				t.Errorf("错误 = %v, want 提到「不是开关」", err)
			}
		})
	}
}

// T53.46 裸代理地址（F6 · N6）—— 一行里只有一个代理地址时，它自己就是值。
//
// ⚠️ **为什么单开这一组** —— 规则 B 原本只在「键 = 值」的片段上生效
// ⇒ 一行里**只有一个**裸代理地址（运维把 `-proxy=…` 的开关名整段漏了）时
// ⇒ 代理口令**原文**进 stderr。
// ⇒ 这一层（裸片段也走规则 B）是上一轮新加的，但**没有用例钉住**
// ⇒ 摘掉它 `go test ./internal/cliconf/` 仍然全绿。
//
// ⚠️ **断言挑「真正会被摘掉的那一段」** —— 断言 `placeholder-proxy-pw` 不出现；
// **不**断言「`xxxxx` 出现没出现」（那种断言恒真）。
//
// ⚠️ **每个用例一个文件** —— `ConfigFileArgs` 遇到**第一个**非法行就返回。
func TestConfigFileArgs_BadLineMasksBareProxyCredentials(t *testing.T) {
	cases := []struct {
		name   string
		line   string
		secret string
	}{
		{
			name:   "裸的四段式代理地址",
			line:   "1.2.3.4:8080:bob:placeholder-proxy-pw",
			secret: "placeholder-proxy-pw",
		},
		{
			name:   "裸的 user:pass@host:port",
			line:   "bob:placeholder-proxy-pw@1.2.3.4:8080",
			secret: "placeholder-proxy-pw",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writeConf(t, c.line+"\n")
			_, err := ConfigFileArgs(path)
			if err == nil {
				t.Fatal("不是开关的行应该报错")
			}
			msg := err.Error()
			if strings.Contains(msg, c.secret) {
				t.Errorf("错误文本里有凭据: %q", msg)
			}
			// ⚠️ **诊断价值要留住** —— 行号在、「不是开关」这个提示在。
			if !strings.Contains(msg, "第 1 行") {
				t.Errorf("错误 = %v, want 提到「第 1 行」", err)
			}
			if !strings.Contains(msg, "不是开关") {
				t.Errorf("错误 = %v, want 提到「不是开关」", err)
			}
		})
	}
}

// T53.47 代理口令里带空格（F7）—— **半个口令**也不许漏出去。
//
// ⚠️ **为什么单开这一组** —— 规则 B 原来只把**第一个空白之前**的那一截
// 交给 internal/util ⇒ 口令里的空格把口令切成两段 ⇒ 只抹掉前半截，
// 后半截作为**下一个裸片段**原样留在错误文本里
// （`proxy=1.2.3.4:8080:bob:zorblax wickerbasket` ⇒ 输出 `…:bob:xxxxx wickerbasket`）。
// ⇒ 这是**部分凭据泄漏**，与 F5（敏感键的值吃到行尾）同一类。
//
// ⚠️ **占位值不许自带凭据词** —— 尾巴用 `zorblax wickerbasket`
// （词表：secret / token / password / passwd / passphrase / apikey /
// api-key / key / credential / auth —— 一个都不含）
// ⇒ 否则尾巴会被**另一条规则**顺手抹掉 ⇒ 断言恒真、测不到东西。
//
// ⚠️ **断言挑「真正会被漏出去的那一段」** —— 断 `wickerbasket`
// （后半截）与整条口令 `zorblax wickerbasket`；
// **不**断言「`xxxxx` 出现没出现」（那种断言恒真）。
//
// ⚠️ **每个用例一个文件** —— `ConfigFileArgs` 遇到**第一个**非法行就返回。
func TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces(t *testing.T) {
	cases := []struct {
		name   string
		line   string
		secret string
		leak   string
	}{
		{
			name:   "带空格的四段式代理口令",
			line:   "proxy=1.2.3.4:8080:bob:zorblax wickerbasket",
			secret: "zorblax wickerbasket",
			leak:   "wickerbasket",
		},
		{
			name:   "带空格的四段式代理口令(裸形态)",
			line:   "1.2.3.4:8080:bob:zorblax wickerbasket",
			secret: "zorblax wickerbasket",
			leak:   "wickerbasket",
		},
		{
			name:   "带空格的 URL 形态代理口令",
			line:   "proxy=http://bob:zorblax wickerbasket@1.2.3.4:8080",
			secret: "zorblax wickerbasket",
			leak:   "wickerbasket",
		},
		{
			name:   "带空格的 URL 形态代理口令(裸形态)",
			line:   "http://bob:zorblax wickerbasket@1.2.3.4:8080",
			secret: "zorblax wickerbasket",
			leak:   "wickerbasket",
		},
		{
			name:   "带空格的 user:pass@host 形态代理口令",
			line:   "proxy=bob:zorblax wickerbasket@1.2.3.4:8080",
			secret: "zorblax wickerbasket",
			leak:   "wickerbasket",
		},
		{
			// ⚠️ **这条是「URL 兜底」那一层的牙** —— 口令里带 '@'
			//   （没做 percent 编码）⇒ internal/pgdsn 只抹到**第一个** '@'
			//   ⇒ '@' 之后的那一截会被漏出去 ⇒ 这条能抓住它。
			name:   "带空格的 URL 形态代理口令(口令里带 @)",
			line:   "proxy=http://bob:zorblax wickerbasket@midpart@1.2.3.4:8080",
			secret: "zorblax wickerbasket",
			leak:   "midpart",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writeConf(t, c.line+"\n")
			_, err := ConfigFileArgs(path)
			if err == nil {
				t.Fatal("不是开关的行应该报错")
			}
			msg := err.Error()
			if strings.Contains(msg, c.secret) {
				t.Errorf("错误文本里有凭据: %q", msg)
			}
			// ⚠️ **这一条才是有牙的** —— 漏出去的那一截才是「半个口令」。
			if strings.Contains(msg, c.leak) {
				t.Errorf("错误文本里有口令的后半截: %q", msg)
			}
			// ⚠️ **诊断价值要留住** —— 行号在、「不是开关」这个提示在。
			if !strings.Contains(msg, "第 1 行") {
				t.Errorf("错误 = %v, want 提到「第 1 行」", err)
			}
			if !strings.Contains(msg, "不是开关") {
				t.Errorf("错误 = %v, want 提到「不是开关」", err)
			}
		})
	}
}

// T53.48 **没有凭据的值不许被误抹**（F7 的反向 · 诊断价值）。
//
// ⚠️ **为什么要有这一组** —— 修 F7 时最容易犯的错是把规则写成「凡是值就抹」
// ⇒ `proxy=1.2.3.4:8080` / `proxy-file=proxies.txt` /
// `accounts-dsn=postgres://127.0.0.1:1/db` 这三种**没有凭据**的写法
// 被抹掉 ⇒ 错误文本里什么信息都没有 ⇒ 运维无从下手。
// ⇒ 断言的是「该保留的还在」，不是「`***` 出现没出现」。
func TestConfigFileArgs_BadLineKeepsValuesWithoutCredentials(t *testing.T) {
	cases := []struct {
		name string
		line string
		keep string
	}{
		{name: "没有凭据的代理地址", line: "proxy=1.2.3.4:8080", keep: "proxy=1.2.3.4:8080"},
		{name: "代理池文件路径", line: "proxy-file=proxies.txt", keep: "proxy-file=proxies.txt"},
		{name: "没有凭据的 DSN", line: "accounts-dsn=postgres://127.0.0.1:1/db", keep: "accounts-dsn=postgres://127.0.0.1:1/db"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writeConf(t, c.line+"\n")
			_, err := ConfigFileArgs(path)
			if err == nil {
				t.Fatal("不是开关的行应该报错")
			}
			msg := err.Error()
			if !strings.Contains(msg, c.keep) {
				t.Errorf("错误 = %v, want 原样保留 %q", err, c.keep)
			}
		})
	}
}

// T53.49 **裸片段不许被整段抹掉**（F8 · 诊断价值）。
//
// ⚠️ **为什么要有这一组** —— 现有那些「不许误抹」的用例覆盖的**全是带 `=`** 的形态
// ⇒ **裸片段**（一行里只有一个值、没有 `=`）被整体抹成 `***` 这件事**没有用例钉住**
// ⇒ 把裸片段整段抹掉，`go test ./internal/cliconf/` 仍然全绿
// ⇒ 将来一次重构就能把诊断价值悄悄抹平，没人发现。
//
// ⚠️ **这三个形态协调方已实测** —— `util.HasProxyCredentials` 都是 false
// ⇒ 它们**不该**被抹掉。
//
// ⚠️ **断言的是「该保留的还在」**，不是「`***` 出现没出现」。
func TestConfigFileArgs_BadLineKeepsBareFragmentsWithoutCredentials(t *testing.T) {
	cases := []struct {
		name string
		line string
		keep string
	}{
		{name: "裸的代理地址(没有凭据)", line: "1.2.3.4:8080", keep: "1.2.3.4:8080"},
		{name: "裸的 DSN(没有凭据)", line: "postgres://127.0.0.1:1/db", keep: "postgres://127.0.0.1:1/db"},
		{name: "裸的 user@host:port(只有用户名)", line: "bob@1.2.3.4:8080", keep: "bob@1.2.3.4:8080"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writeConf(t, c.line+"\n")
			_, err := ConfigFileArgs(path)
			if err == nil {
				t.Fatal("不是开关的行应该报错")
			}
			msg := err.Error()
			if !strings.Contains(msg, c.keep) {
				t.Errorf("错误 = %v, want 原样保留 %q", err, c.keep)
			}
		})
	}
}

// T53.50 **代理片段之后**的敏感键值也必须被抹掉（F9 · Critical 回退的钉子）。
//
// ⚠️ **为什么单开这一组** —— 上一轮为了修 F7（代理口令带空格），
//
//	把「值 → 行尾」整截交给脱敏器，然后 `break` 掉了整个片段扫描
//	⇒ **排在代理片段之后**的敏感键值（`control-secret=…`）
//	**再也没机会走规则 A** ⇒ 它的值**原样**进了错误文本。
//	⇒ 旧版（`e562fb6`）是好的 ⇒ 这是**回退**，且**现有测试看不见它**
//	（T53.40 的输入第一个片段不是代理 ⇒ 走不到这条路径）。
//
// ⚠️ **占位值的尾巴不许自带凭据词** —— 否则会被**另一条规则**顺手抹掉
//
//	⇒ 断言恒真、测不到东西。
//	（这里用 `placeholder-value-N`：尾巴 `value-N` 一个凭据词都不含；
//	  键名里带凭据词是**故意**的 —— 规则 A 正是靠它认出来的。）
//
// ⚠️ **每个用例一个文件** —— `ConfigFileArgs` 遇到**第一个**非法行就返回。
func TestConfigFileArgs_BadLineMasksSensitiveFragmentsAfterProxy(t *testing.T) {
	cases := []struct {
		name   string
		line   string
		secret string
		keep   string
	}{
		{
			name:   "代理片段在前、control-secret 在后",
			line:   "proxy=bob:placeholder-pw@1.2.3.4:8080 control-secret=placeholder-value-1",
			secret: "placeholder-value-1",
			keep:   "bob:xxxxx@1.2.3.4:8080",
		},
		{
			name:   "代理片段在前(URL 形态)、control-secret 在后",
			line:   "proxy=http://bob:placeholder-pw@1.2.3.4:8080 control-secret=placeholder-value-2",
			secret: "placeholder-value-2",
		},
		{
			name:   "裸代理片段在前、control-secret 在后",
			line:   "bob:placeholder-pw@1.2.3.4:8080 control-secret=placeholder-value-3",
			secret: "placeholder-value-3",
		},
		{
			name:   "代理片段在前、proxy-token 在后",
			line:   "proxy=bob:placeholder-pw@1.2.3.4:8080 proxy-token=placeholder-value-4",
			secret: "placeholder-value-4",
		},
		{
			name:   "代理片段在前、credential 在后",
			line:   "proxy=bob:placeholder-pw@1.2.3.4:8080 credential=placeholder-value-5",
			secret: "placeholder-value-5",
		},
		{
			name:   "代理片段在前、auth 在后",
			line:   "proxy=bob:placeholder-pw@1.2.3.4:8080 auth=placeholder-value-6",
			secret: "placeholder-value-6",
		},
		{
			name:   "代理片段在前、apikey 在后",
			line:   "proxy=bob:placeholder-pw@1.2.3.4:8080 apikey=placeholder-value-7",
			secret: "placeholder-value-7",
		},
		{
			name:   "代理片段在前、敏感键没有等号",
			line:   "proxy=bob:placeholder-pw@1.2.3.4:8080 control-secret placeholder-value-8",
			secret: "placeholder-value-8",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writeConf(t, c.line+"\n")
			_, err := ConfigFileArgs(path)
			if err == nil {
				t.Fatal("不是开关的行应该报错")
			}
			msg := err.Error()
			// ⚠️ **这一条才是有牙的** —— 排在代理片段之后的那个值不许原样出去。
			if strings.Contains(msg, c.secret) {
				t.Errorf("错误文本里有凭据: %q", msg)
			}
			// ⚠️ **诊断价值要留住** —— 行号在、「不是开关」这个提示在。
			if !strings.Contains(msg, "第 1 行") {
				t.Errorf("错误 = %v, want 提到「第 1 行」", err)
			}
			if !strings.Contains(msg, "不是开关") {
				t.Errorf("错误 = %v, want 提到「不是开关」", err)
			}
			// ⚠️ **该保留的还在** —— 代理的 host:port 与用户名留住（诊断价值）。
			if c.keep != "" && !strings.Contains(msg, c.keep) {
				t.Errorf("错误 = %v, want 原样保留 %q", err, c.keep)
			}
		})
	}
}

// T53.51 **裸形态**的代理口令里带 '@' 时，后半截也不许漏出去（F10）。
//
// ⚠️ **为什么单开这一组** —— 上一轮只有「有 `=`」的那一支有
//
//	「判定说有凭据、却抹不动 ⇒ 整段抹掉」的**安全网**
//	⇒ 裸形态这一支没有 ⇒ URL 兜底层的**脱敏侧**没有牙：
//	摘掉它，裸形态的口令后半截会漏出去，而 `go test ./internal/cliconf/` 仍然全绿。
//	⇒ 这一层是**裸形态下唯一**挡住「口令后半截泄漏」的东西。
//
// ⚠️ **第一条用例（简报指定）** —— 裸形态 ＋ 口令里带 '@'
//
//	⇒ 断言口令的后半截**不出现**。
//
// ⚠️ **第二条用例（安全网的牙）** —— 「判定说有凭据、却抹不动」的那条路：
//
//	第一个片段是**认不出代理形状**的 URL（`url.Parse` 报「invalid port」），
//	而**整条尾巴**的形状判定（最后那个 '@'）命中 ⇒ 判定说有凭据
//	⇒ 脱敏却抹不动 ⇒ **安全网**把那一段整段抹掉。
//	⇒ 摘掉安全网 ⇒ 口令**原样**进错误文本 ⇒ 这条用例必红。
//
// ⚠️ **占位值的尾巴不许自带凭据词** —— `pw` / `x` 都不在词表里
//
//	（secret / token / password / passwd / passphrase / apikey /
//	api-key / key / credential / auth）⇒ 断言不是恒真。
//
// ⚠️ **每个用例一个文件** —— `ConfigFileArgs` 遇到**第一个**非法行就返回。
func TestConfigFileArgs_BadLineMasksBareProxyPasswordWithAtSign(t *testing.T) {
	cases := []struct {
		name   string
		line   string
		secret string
		leak   string
	}{
		{
			name:   "裸形态的 URL 代理口令里带 @",
			line:   "http://bob:zorblax wickerbasket@midpart@1.2.3.4:8080",
			secret: "zorblax wickerbasket",
			leak:   "midpart",
		},
		{
			name:   "裸形态、形状认不出但尾巴认得出(安全网的牙)",
			line:   "http://bob:placeholder-pw control-secret=placeholder-x@y",
			secret: "placeholder-pw",
			leak:   "placeholder-pw",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writeConf(t, c.line+"\n")
			_, err := ConfigFileArgs(path)
			if err == nil {
				t.Fatal("不是开关的行应该报错")
			}
			msg := err.Error()
			if strings.Contains(msg, c.secret) {
				t.Errorf("错误文本里有凭据: %q", msg)
			}
			// ⚠️ **这一条才是有牙的** —— 漏出去的那一截才是「半个口令」。
			if strings.Contains(msg, c.leak) {
				t.Errorf("错误文本里有口令的后半截: %q", msg)
			}
			// ⚠️ **诊断价值要留住** —— 行号在、「不是开关」这个提示在。
			if !strings.Contains(msg, "第 1 行") {
				t.Errorf("错误 = %v, want 提到「第 1 行」", err)
			}
			if !strings.Contains(msg, "不是开关") {
				t.Errorf("错误 = %v, want 提到「不是开关」", err)
			}
		})
	}
}

// T53.52 **没有凭据的值不许被误抹**（F9 的反向 · 诊断价值）。
//
// ⚠️ **为什么单开这一组** —— 修 F9（切凭据区域）时最容易犯的错是
//
//	把「判定说有凭据」写成「凡是值就抹」
//	⇒ `proxy=1.2.3.4:8080`（没有凭据）被抹成 `***`
//	⇒ 错误文本里什么信息都没有 ⇒ 运维无从下手。
//
// ⚠️ **复合形态也要留住** —— 「一行里挤了多个开关」时，
//
//	**没有凭据**的那个代理地址仍要原样保留。
//
// ⚠️ **断言的是「该保留的还在」**，不是「`***` 出现没出现」。
func TestConfigFileArgs_BadLineKeepsValuesWithoutCredentialsAfterProxy(t *testing.T) {
	cases := []struct {
		name string
		line string
		keep string
	}{
		{name: "没有凭据的代理地址", line: "proxy=1.2.3.4:8080", keep: "proxy=1.2.3.4:8080"},
		{name: "代理池文件路径", line: "proxy-file=proxies.txt", keep: "proxy-file=proxies.txt"},
		{name: "没有凭据的 DSN", line: "accounts-dsn=postgres://127.0.0.1:1/db", keep: "accounts-dsn=postgres://127.0.0.1:1/db"},
		{name: "没有凭据的代理地址(排在别的片段后面)", line: "foo=bar proxy=1.2.3.4:8080", keep: "proxy=1.2.3.4:8080"},
		{name: "没有凭据的代理地址(后面还有别的片段)", line: "proxy=1.2.3.4:8080 foo=bar", keep: "proxy=1.2.3.4:8080"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writeConf(t, c.line+"\n")
			_, err := ConfigFileArgs(path)
			if err == nil {
				t.Fatal("不是开关的行应该报错")
			}
			msg := err.Error()
			if !strings.Contains(msg, c.keep) {
				t.Errorf("错误 = %v, want 原样保留 %q", err, c.keep)
			}
		})
	}
}

// T53.53 **一个凭据区域里有好几个凭据**时，每一个都得被抹掉。
//
// ⚠️ **为什么单开这一组** —— 规则 B 的形状判定是**整段**做的，
// 而 internal/util 的 userinfo 形态取的是**最后一个** '@'
// ⇒ 整段里**前面**那个凭据可能**没被抹到**
// （`proxy=bob:…@1.2.3.4:8080 proxy=http://bob:…@1.2.3.4:8080`
//
//	⇒ url.Parse 把整段当成「scheme:opaque」，userinfo 那半边也不认
//	⇒ 只有**后面**那个凭据被抹掉）。
//
// ⇒ 抹完整段之后**再逐片段抹一遍**兜住 ⇒ 这一组就是钉它的。
//
// ⚠️ **占位值的尾巴不许自带凭据词** —— `placeholder-alpha` / `placeholder-beta`
//
//	（secret / token / password / passwd / passphrase / apikey /
//	api-key / key / credential / auth —— 一个都不含）
//	⇒ 断言不是恒真。
//
// ⚠️ **每个用例一个文件** —— `ConfigFileArgs` 遇到**第一个**非法行就返回。
func TestConfigFileArgs_BadLineMasksEveryCredentialInOneRegion(t *testing.T) {
	cases := []struct {
		name    string
		line    string
		secrets []string
		keep    string
	}{
		{
			name:    "一个区域里有两个凭据(一个是 URL 形态)",
			line:    "proxy=bob:placeholder-alpha@1.2.3.4:8080 proxy=http://bob:placeholder-beta@1.2.3.4:8080",
			secrets: []string{"placeholder-alpha", "placeholder-beta"},
			keep:    "1.2.3.4:8080",
		},
		{
			name:    "一个区域里有两个凭据(都是裸的)",
			line:    "bob:placeholder-alpha@1.2.3.4:8080 bob:placeholder-beta@1.2.3.4:8080",
			secrets: []string{"placeholder-alpha", "placeholder-beta"},
			keep:    "1.2.3.4:8080",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writeConf(t, c.line+"\n")
			_, err := ConfigFileArgs(path)
			if err == nil {
				t.Fatal("不是开关的行应该报错")
			}
			msg := err.Error()
			for _, s := range c.secrets {
				if strings.Contains(msg, s) {
					t.Errorf("错误文本里有凭据 %q: %q", s, msg)
				}
			}
			// ⚠️ **诊断价值要留住** —— host:port 还在。
			if !strings.Contains(msg, c.keep) {
				t.Errorf("错误 = %v, want 原样保留 %q", err, c.keep)
			}
		})
	}
}

// T53.43 带空格的写法**不许误抹**（诊断价值）。
//
// ⚠️ **为什么单开这一组** —— 修 F4 时最容易犯的错是把规则写成「凡是值就抹」
// ⇒ `proxy = 1.2.3.4:8080` 这种没有凭据的值也被抹成 `***`
// ⇒ 错误文本里什么信息都没有 ⇒ 运维无从下手。
// ⇒ 断言的是「该保留的还在」,不是「`***` 出现没出现」。
func TestConfigFileArgs_BadLineWithSpacesKeepsNonSensitiveValues(t *testing.T) {
	cases := []struct {
		name string
		line string
		keep string
	}{
		{name: "没有凭据的代理地址", line: "proxy = 1.2.3.4:8080", keep: "proxy = 1.2.3.4:8080"},
		{name: "代理池文件路径", line: "proxy-file = proxies.txt", keep: "proxy-file = proxies.txt"},
		{name: "没有凭据的 DSN", line: "accounts-dsn = postgres://127.0.0.1:1/db", keep: "accounts-dsn = postgres://127.0.0.1:1/db"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writeConf(t, c.line+"\n")
			_, err := ConfigFileArgs(path)
			if err == nil {
				t.Fatal("不是开关的行应该报错")
			}
			msg := err.Error()
			if !strings.Contains(msg, c.keep) {
				t.Errorf("错误 = %v, want 原样保留 %q", err, c.keep)
			}
		})
	}
}

// T53.44 两条 Minor 的回归用例。
//
// ⚠️ **Minor 1：裸值不许被误当成「键 + 值」** —— 一个值本身带 `=`
// (`postgres://u:pw@h/db?sslmode=disable`)在旧实现里会从**里面**那个 `=`
// 切成「键 = 值」⇒ 非敏感值 `disable` 被误抹成 `***`（诊断价值损失）。
// ⇒ 现在值是**一整段**（只切键与值之间那一个 `=`）⇒ `sslmode=disable` 留住。
//
// ⚠️ **Minor 2：userinfo 按片段处理** —— 旧实现是在**整行**上找 `://` 与 `@`
// ⇒ 会跨片段吞内容(`foo=http://h -x=a@b` ⇒ `-x=a` 被一起抹掉)
// ⇒ 现在只在**一个片段内部**找 ⇒ 跨片段的散文保住。
func TestConfigFileArgs_BadLineKeepsDSNQueryAndOtherFragments(t *testing.T) {
	cases := []struct {
		name   string
		line   string
		secret string
		keep   []string
	}{
		{
			name:   "DSN 的 query 不许被误抹",
			line:   "accounts-dsn = postgres://u:placeholder-secret-pw@127.0.0.1:1/db?sslmode=disable",
			secret: "placeholder-secret-pw",
			keep:   []string{"sslmode=disable"},
		},
		{
			name: "userinfo 不许跨片段吞内容",
			line: "foo=http://h -x=a@b",
			keep: []string{"foo=http://h -x=a@b"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writeConf(t, c.line+"\n")
			_, err := ConfigFileArgs(path)
			if err == nil {
				t.Fatal("不是开关的行应该报错")
			}
			msg := err.Error()
			if c.secret != "" && strings.Contains(msg, c.secret) {
				t.Errorf("错误文本里有凭据: %q", msg)
			}
			for _, k := range c.keep {
				if !strings.Contains(msg, k) {
					t.Errorf("错误 = %v, want 原样保留 %q", err, k)
				}
			}
		})
	}
}

// T48.2 不是开关的行要报错,行号从 1 开始(第 2 行 ⇒ 说「第 2 行」)。
func TestConfigFileArgs_BadLineReportsLineNumber(t *testing.T) {
	path := writeConf(t, "# 注释\nproxy-file=proxies.txt\n")
	_, err := ConfigFileArgs(path)
	if err == nil {
		t.Fatal("不是开关的行应该报错")
	}
	if !strings.Contains(err.Error(), "第 2 行") {
		t.Errorf("错误 = %v, want 提到「第 2 行」", err)
	}
}

// T53.37 配置文件里写了带口令的 DSN(漏了 `-`)⇒ 错误文本里**不许**有口令。
//
// ⚠️ **为什么这条要紧** —— 这一行原本是被 `%q` **原样**回显的
// ⇒ 口令一路走到 stderr ⇒ 进日志/告警/工单。
//
// ⚠️ **探针只断言「真实值不出现」** —— 不去断言「`[口令已隐藏]` 出现没出现」
// (那种断言恒真,测不出东西)。
func TestConfigFileArgs_BadLineNeverEchoesDSNPassword(t *testing.T) {
	const secret = "placeholder-secret-pw"
	path := writeConf(t, "# 注释\naccounts-dsn=postgres://u:"+secret+"@127.0.0.1:1/db?sslmode=disable\n")
	_, err := ConfigFileArgs(path)
	if err == nil {
		t.Fatal("不是开关的行应该报错")
	}
	msg := err.Error()
	if strings.Contains(msg, secret) {
		t.Errorf("错误文本里有口令: %q", msg)
	}
	// ⚠️ **诊断价值要留住** —— 行号必须在(运维照着行号就能找到那一行)。
	if !strings.Contains(msg, "第 2 行") {
		t.Errorf("错误 = %v, want 提到「第 2 行」", err)
	}
}

// T53.37 keyword/value 形态的 DSN(`host=… password=…`)也要脱敏。
//
// ⚠️ **为什么单开一条** —— PG 的 keyword/value 是**另一种**合法写法
// ⇒ 只认 URL 形态就会让这种口令原样泄漏。
func TestConfigFileArgs_BadLineNeverEchoesKeywordValuePassword(t *testing.T) {
	const secret = "placeholder-secret-pw"
	path := writeConf(t, "accounts-dsn=host=127.0.0.1 port=5432 password="+secret+" dbname=gptrgtry\n")
	_, err := ConfigFileArgs(path)
	if err == nil {
		t.Fatal("不是开关的行应该报错")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("错误文本里有口令: %q", err.Error())
	}
}

// T48.3 空开关(单独一个 -)要报错。
func TestConfigFileArgs_EmptySwitch(t *testing.T) {
	path := writeConf(t, "-proxy-file=proxies.txt\n-\n")
	_, err := ConfigFileArgs(path)
	if err == nil {
		t.Fatal("空的开关应该报错")
	}
	if !strings.Contains(err.Error(), "第 2 行") {
		t.Errorf("错误 = %v, want 提到「第 2 行」", err)
	}
}

// T48.3 配置文件读不到要报错,错误里要带路径(不然用户不知道是哪个文件)。
func TestConfigFileArgs_MissingFile(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.conf")
	_, err := ConfigFileArgs(missing)
	if err == nil {
		t.Fatal("配置文件不存在应该报错")
	}
	if !strings.Contains(err.Error(), missing) {
		t.Errorf("错误 = %v, want 提到路径 %q", err, missing)
	}
}

// T48.4 ${NAME} 要换成环境变量的值。
func TestExpandEnv(t *testing.T) {
	t.Setenv("CLICONF_TEST_TOKEN", "placeholder-token-value")
	got, err := ExpandEnv("proxy-token=${CLICONF_TEST_TOKEN}")
	if err != nil {
		t.Fatalf("ExpandEnv 报错: %v", err)
	}
	if got != "proxy-token=placeholder-token-value" {
		t.Errorf("ExpandEnv = %q, want proxy-token=placeholder-token-value", got)
	}
}

// T48.4 没设置的环境变量要报错,且错误里要提到变量名。
//
// 静默换成空串的话,网关口令就成了空 —— 那时表现是「认证失败」,
// 跟「环境变量没设」完全不像,极难定位。
func TestExpandEnv_MissingVariable(t *testing.T) {
	const name = "CLICONF_TEST_MISSING_TOKEN"
	// t.Setenv 负责结束后恢复原值,os.Unsetenv 把它真正 unset 掉。
	t.Setenv(name, "placeholder")
	if err := os.Unsetenv(name); err != nil {
		t.Fatalf("unsetenv: %v", err)
	}
	if _, ok := os.LookupEnv(name); ok {
		t.Fatalf("%s 还被设置着,测不了「没设置」这条路", name)
	}
	_, err := ExpandEnv("proxy-token=${" + name + "}")
	if err == nil {
		t.Fatal("引用了没设置的环境变量应该报错")
	}
	if !strings.Contains(err.Error(), name) {
		t.Errorf("错误 = %v, want 提到环境变量名 %q", err, name)
	}
}

// T48.5 配置文件里的 ${NAME} 要展开成值(凭据不落盘)。
func TestConfigFileArgs_ExpandsEnv(t *testing.T) {
	t.Setenv("CLICONF_TEST_PROXY_TOKEN", "placeholder-secret")
	path := writeConf(t, "-proxy-token=${CLICONF_TEST_PROXY_TOKEN}\n")
	got, err := ConfigFileArgs(path)
	if err != nil {
		t.Fatalf("ConfigFileArgs 报错: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("参数 = %v, want 1 个", got)
	}
	if got[0] != "-proxy-token=placeholder-secret" {
		t.Errorf("参数[0] = %q, want -proxy-token=placeholder-secret", got[0])
	}
	if strings.Contains(got[0], "${") {
		t.Errorf("参数[0] = %q, want 不该留下 ${...}", got[0])
	}
}

// T48.5 配置文件里引用了没设置的环境变量 ⇒ 报错(不许静默展开成空串)。
func TestConfigFileArgs_MissingEnv(t *testing.T) {
	const name = "CLICONF_TEST_MISSING_TOKEN"
	t.Setenv(name, "placeholder")
	if err := os.Unsetenv(name); err != nil {
		t.Fatalf("unsetenv: %v", err)
	}
	path := writeConf(t, "-proxy-token=${"+name+"}\n")
	if _, err := ConfigFileArgs(path); err == nil {
		t.Fatal("引用了没设置的环境变量应该报错")
	} else if !strings.Contains(err.Error(), name) {
		t.Errorf("错误 = %v, want 提到环境变量名 %q", err, name)
	}
}
