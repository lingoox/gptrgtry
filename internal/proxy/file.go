package proxy

import (
	"context"
	"fmt"
	"os"
	"strings"
)

// FileProvider 从「代理池文件」里取代理:每行一个代理。
//
// 支持的行格式(详见 Normalize):
//
//	http://user:pass@1.2.3.4:8080
//	user:pass@1.2.3.4:8080
//	1.2.3.4:8080:user:pass
//	1.2.3.4:8080
//
// 空行和以 # 开头的整行注释会被跳过;**行尾**的 # 不当注释处理
// (密码里可能有 #,猜错就把凭据改坏了)。
//
// 解析不了的行不会让整个文件作废,但会记进 Problems() ——
// 静默跳过会让「池子明明写了 50 条,怎么只取到 30 条」变成灵异事件,
// 所以这些行必须让调用方看到。
type FileProvider struct {
	// path 是文件路径(留作报错信息)。
	path string
	// entries 是解析好的代理。
	entries []fileEntry
	// problems 是解析失败的行(行号 + 原因)。
	problems []string
	// idx 是下一个要取的条目下标。
	idx int
}

// fileEntry 是文件里的一行。
type fileEntry struct {
	url  string
	line int
}

// NewFileProvider 读代理池文件并解析。
//
// 文件读不出来直接报错(路径写错是配置问题,不该静默变成「直连」);
// 单行解析失败不报错,记进 Problems()。
func NewFileProvider(path string) (*FileProvider, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("proxy: read pool file: %w", err)
	}
	p := &FileProvider{path: path}
	for i, line := range strings.Split(string(raw), "\n") {
		lineNo := i + 1
		trimmed := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		norm, err := Normalize(trimmed)
		if err != nil {
			p.problems = append(p.problems, fmt.Sprintf("第 %d 行: %v", lineNo, err))
			continue
		}
		p.entries = append(p.entries, fileEntry{url: norm, line: lineNo})
	}
	if len(p.entries) == 0 {
		if len(p.problems) == 0 {
			return nil, fmt.Errorf("proxy: pool file %s 是空的(没有可用的代理)", path)
		}
		return nil, fmt.Errorf("proxy: pool file %s 里没有可用的代理(共 %d 行有问题)", path, len(p.problems))
	}
	return p, nil
}

// Next 取下一个代理,取完一遍从头再来。
func (p *FileProvider) Next(ctx context.Context) (*Proxy, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(p.entries) == 0 {
		return nil, ErrPoolExhausted
	}
	e := p.entries[p.idx]
	p.idx = (p.idx + 1) % len(p.entries)
	return &Proxy{URL: e.url, Source: fmt.Sprintf("%s:%d", p.path, e.line)}, nil
}

// Len 返回池子大小(会循环使用,所以不是「还剩几条」)。
func (p *FileProvider) Len() int { return len(p.entries) }

// Close 是空操作。
func (p *FileProvider) Close() error { return nil }

// Problems 返回解析失败的行说明。
func (p *FileProvider) Problems() []string { return p.problems }

// Path 返回代理池文件的路径(报错信息里用)。
func (p *FileProvider) Path() string { return p.path }

// Entries 返回文件里的全部条目(不消耗取用顺序)。
func (p *FileProvider) Entries(ctx context.Context) ([]Proxy, error) {
	out := make([]Proxy, 0, len(p.entries))
	for _, e := range p.entries {
		out = append(out, Proxy{URL: e.url, Source: fmt.Sprintf("%s:%d", p.path, e.line)})
	}
	return out, nil
}
