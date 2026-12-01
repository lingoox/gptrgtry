package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeConfig 写一个临时配置文件。
func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "local.conf")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("写配置文件: %v", err)
	}
	return path
}

// TestParseFlags_ConfigFile 配置文件里的开关要生效。
func TestParseFlags_ConfigFile(t *testing.T) {
	path := writeConfig(t, `
# 注释
-proxy-file=proxies.txt
-proxy-platform=Default
-proxy-check=true
`)
	o, err := parseFlags([]string{"-config", path}, os.Stderr)
	if err != nil {
		t.Fatalf("parseFlags 报错: %v", err)
	}
	if o.proxyFile != "proxies.txt" {
		t.Errorf("proxyFile = %q, want proxies.txt", o.proxyFile)
	}
	if o.proxyPlatform != "Default" {
		t.Errorf("proxyPlatform = %q, want Default", o.proxyPlatform)
	}
	if o.configPath != path {
		t.Errorf("configPath = %q, want %q", o.configPath, path)
	}
}

// TestParseFlags_CommandLineOverridesConfig 命令行要能覆盖配置文件。
func TestParseFlags_CommandLineOverridesConfig(t *testing.T) {
	path := writeConfig(t, "-proxy-file=from-config.txt\n")
	o, err := parseFlags([]string{"-config", path, "-proxy-file", "from-cli.txt"}, os.Stderr)
	if err != nil {
		t.Fatalf("parseFlags 报错: %v", err)
	}
	if o.proxyFile != "from-cli.txt" {
		t.Errorf("proxyFile = %q, want 命令行给的值", o.proxyFile)
	}
}

// TestParseFlags_ConfigEnvExpansion 配置里可以引用环境变量。
//
// 口令/token 写成明文就等于把凭据存盘;引用环境变量就只剩名字。
func TestParseFlags_ConfigEnvExpansion(t *testing.T) {
	t.Setenv("TEST_PROXY_TOKEN", "s3cret-token")
	path := writeConfig(t, "-proxy-token=${TEST_PROXY_TOKEN}\n")
	o, err := parseFlags([]string{"-config", path}, os.Stderr)
	if err != nil {
		t.Fatalf("parseFlags 报错: %v", err)
	}
	if o.proxyToken != "s3cret-token" {
		t.Errorf("proxyToken = %q, want 环境变量里的值", o.proxyToken)
	}
}

// TestParseFlags_ConfigMissingEnv 引用了没设置的环境变量要报错。
//
// 静默替换成空串的话,代理口令就成了空 —— 那时表现是「代理回 407」,
// 跟「环境变量没设」完全不像,极难定位。
func TestParseFlags_ConfigMissingEnv(t *testing.T) {
	os.Unsetenv("TEST_PROXY_TOKEN_MISSING")
	path := writeConfig(t, "-proxy-token=${TEST_PROXY_TOKEN_MISSING}\n")
	if _, err := parseFlags([]string{"-config", path}, os.Stderr); err == nil {
		t.Fatal("引用了没设置的环境变量应该报错")
	} else if !strings.Contains(err.Error(), "TEST_PROXY_TOKEN_MISSING") {
		t.Errorf("错误 = %v, want 提到环境变量名", err)
	}
}

// TestParseFlags_ConfigBadLine 配置文件里不是开关的行要报错(并指出行号)。
func TestParseFlags_ConfigBadLine(t *testing.T) {
	path := writeConfig(t, "# 注释\nproxy-file=proxies.txt\n")
	if _, err := parseFlags([]string{"-config", path}, os.Stderr); err == nil {
		t.Fatal("不是开关的行应该报错")
	} else if !strings.Contains(err.Error(), "第 2 行") {
		t.Errorf("错误 = %v, want 指出行号", err)
	}
}

// TestParseFlags_ConfigMissingFile 配置文件读不到要报错。
func TestParseFlags_ConfigMissingFile(t *testing.T) {
	if _, err := parseFlags([]string{"-config", filepath.Join(t.TempDir(), "nope.conf")}, os.Stderr); err == nil {
		t.Fatal("配置文件不存在应该报错")
	}
}

// TestSplitConfigArg -config 的两种写法都要认。
func TestSplitConfigArg(t *testing.T) {
	cases := [][]string{
		{"-config", "a.conf", "-list-proxies"},
		{"-config=a.conf", "-list-proxies"},
		{"--config", "a.conf"},
		{"--config=a.conf"},
	}
	for _, args := range cases {
		path, rest, err := splitConfigArg(args)
		if err != nil {
			t.Fatalf("splitConfigArg(%v) 报错: %v", args, err)
		}
		if path != "a.conf" {
			t.Errorf("splitConfigArg(%v) path = %q, want a.conf", args, path)
		}
		for _, r := range rest {
			if strings.Contains(r, "config") {
				t.Errorf("splitConfigArg(%v) 剩下的参数里还有 -config: %v", args, rest)
			}
		}
	}
	// 没有 -config 时路径为空,参数原样返回。
	path, rest, err := splitConfigArg([]string{"-list-proxies"})
	if err != nil || path != "" || len(rest) != 1 {
		t.Errorf("= %q %v %v, want 空路径与原样参数", path, rest, err)
	}
}

// TestSplitConfigArg_MissingValue -config 后面没跟路径要报错。
func TestSplitConfigArg_MissingValue(t *testing.T) {
	if _, _, err := splitConfigArg([]string{"-config"}); err == nil {
		t.Fatal("-config 后面没路径应该报错")
	}
}
