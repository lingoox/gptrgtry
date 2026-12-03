package main

import (
	"gptrgtry/internal/cliconf"
)

// splitConfigArg 从参数里摘出 -config,返回配置文件路径与剩下的参数。
//
// ⚠️ **实现搬到 internal/cliconf 了** —— cmd/gateway 要读同一种格式的配置文件,
// 而格式规则只有一份(抄成两份,规则一改就只改一处 ⇒ 迟早漂)。
//
// 这里保留同名薄封装,是为了 **cmd/regtest 现有的测试一个字都不用改**。
func splitConfigArg(args []string) (string, []string, error) {
	return cliconf.SplitConfigArg(args)
}

// configFileArgs 读配置文件,返回可以喂给 flag 包的参数列表。
//
// ⚠️ 同样只是薄封装 —— 真正的实现在 internal/cliconf。
func configFileArgs(path string) ([]string, error) {
	return cliconf.ConfigFileArgs(path)
}
