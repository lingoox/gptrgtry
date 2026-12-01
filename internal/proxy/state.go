package proxy

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 出口 IP 使用记录文件。
//
// 为什么要有这个文件:代理池文件是循环使用的(取完一遍从头再来),
// 而「一个账号一个出口 IP」这条约束必须**跨进程**成立 ——
// 否则每跑一次 CLI 都从池子第一条开始,所有账号都挤在同一个出口上,
// 批量回溯停用(实测存活 2 分钟 ~ 6 小时)是必然结果。
//
// 这里记的是出口 IP,不是凭据:没有账号、没有密码、没有 token。
// 但它仍然是「哪个 IP 跑过号」的历史,别把它当普通文件随手发出去。

// LoadUsedIPs 读使用记录文件,返回已用过的出口 IP 集合。
//
// 文件不存在返回空集合(不是错误):第一次用池子时本来就没有记录。
func LoadUsedIPs(path string) (map[string]bool, error) {
	out := map[string]bool{}
	if path == "" {
		return out, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return nil, fmt.Errorf("proxy: read state file: %w", err)
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out[line] = true
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("proxy: scan state file: %w", err)
	}
	return out, nil
}

// SaveUsedIPs 写使用记录文件(追加,把没记过的写进去)。
//
// 用追加而不是全量覆盖:多个进程并发跑号时,全量覆盖会把别的进程刚记的
// 出口 IP 抹掉,等于白记。
func SaveUsedIPs(path string, ips []string) error {
	if path == "" || len(ips) == 0 {
		return nil
	}
	existing, err := LoadUsedIPs(path)
	if err != nil {
		return err
	}
	var fresh []string
	for _, ip := range ips {
		if ip == "" || existing[ip] {
			continue
		}
		existing[ip] = true
		fresh = append(fresh, ip)
	}
	if len(fresh) == 0 {
		return nil
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("proxy: create state dir: %w", err)
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("proxy: open state file: %w", err)
	}
	defer f.Close()
	for _, ip := range fresh {
		if _, err := fmt.Fprintln(f, ip); err != nil {
			return fmt.Errorf("proxy: write state file: %w", err)
		}
	}
	return nil
}
