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
