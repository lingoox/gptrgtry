package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gptrgtry/internal/cliconf"
)

// writeSharedConfig 写一份临时配置文件(与 config_test.go 的 writeConfig 分开,避免耦合)。
func writeSharedConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shared.conf")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("写配置文件: %v", err)
	}
	return path
}

// T48.6 两份实现不许漂:internal/cliconf 读出来的开关,
// 要与 cmd/regtest 的 parseFlags 实际吃进去的开关逐个相同(同一个开关名、同一个值)。
//
// 为什么要有这条:配置文件的格式规则只有一份(住在 internal/cliconf),
// 一旦有人在 cmd/regtest 里又抄一份实现,两边就会慢慢漂 ——
// 到那时「网关读出来的配置」和「regtest 读出来的配置」会不一样,极难定位。
func TestConfigFileArgs_MatchesRegtestParseFlags(t *testing.T) {
	t.Setenv("TEST_CONFIG_TOKEN", "placeholder-secret")
	path := writeSharedConfig(t, strings.Join([]string{
		"# 注释",
		"-proxy-file=proxies.txt",
		"--proxy-platform=Default",
		"-proxy-check=false",
		"-proxy-token=${TEST_CONFIG_TOKEN}",
		"",
	}, "\n"))

	// 一、internal/cliconf 读出来的参数。
	fileArgs, err := cliconf.ConfigFileArgs(path)
	if err != nil {
		t.Fatalf("cliconf.ConfigFileArgs 报错: %v", err)
	}
	// cmd/regtest 自己那份薄封装必须给出一模一样的结果(不许又抄一份实现)。
	regtestArgs, err := configFileArgs(path)
	if err != nil {
		t.Fatalf("configFileArgs 报错: %v", err)
	}
	if len(regtestArgs) != len(fileArgs) {
		t.Fatalf("cmd/regtest 的参数 = %v, cliconf 的 = %v, want 一样多", regtestArgs, fileArgs)
	}
	for i := range fileArgs {
		if regtestArgs[i] != fileArgs[i] {
			t.Errorf("参数[%d]: cmd/regtest = %q, cliconf = %q, want 一样", i, regtestArgs[i], fileArgs[i])
		}
	}

	// 二、cmd/regtest 的 parseFlags 实际吃进去的值。
	//
	// ⚠️ 必须**先**清环境变量再调 parseFlags:旗标的默认值是在
	// **注册旗标那一刻**读的环境变量,清晚了就来不及了。
	// (同 cmd/regtest/main_test.go 里 parseFlagsOffline 的做法。)
	//
	// ⚠️ **不能用 parseFlagsOffline**:它会断言 opts.proxyFile == "",
	// 而本用例的配置文件**恰恰**设了 proxy-file ⇒ 用它会当场 Fatalf,把测试改坏。
	clearNetworkEnv(t)
	o, err := parseFlags([]string{"-config", path}, io.Discard)
	if err != nil {
		t.Fatalf("parseFlags 报错: %v", err)
	}

	// 三、逐个开关对:名字与值都要相同。
	got := map[string]string{}
	for _, a := range fileArgs {
		name, value, _ := strings.Cut(strings.TrimPrefix(a, "-"), "=")
		got[name] = value
	}
	want := map[string]string{
		"proxy-file":     "proxies.txt",
		"proxy-platform": "Default",
		"proxy-check":    "false",
		"proxy-token":    "placeholder-secret",
	}
	if len(got) != len(want) {
		t.Fatalf("cliconf 读出的开关 = %v, want %v", got, want)
	}
	for name, value := range want {
		if got[name] != value {
			t.Errorf("开关 %s 的值 = %q, want %q", name, got[name], value)
		}
	}

	// 四、反向:parseFlags 落到 options 上的值,也要与文件里写的值一致。
	if o.proxyFile != "proxies.txt" {
		t.Errorf("proxyFile = %q, want proxies.txt", o.proxyFile)
	}
	if o.proxyPlatform != "Default" {
		t.Errorf("proxyPlatform = %q, want Default", o.proxyPlatform)
	}
	if o.proxyCheck {
		t.Error("proxyCheck = true, want false(配置文件里的值要能覆盖默认值)")
	}
	if o.proxyToken != "placeholder-secret" {
		t.Errorf("proxyToken = %q, want 环境变量展开后的值", o.proxyToken)
	}
	if o.configPath != path {
		t.Errorf("configPath = %q, want %q", o.configPath, path)
	}
}
