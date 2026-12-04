// cmd/gateway/import.go —— 账号导入。
//
// ⚠️ **导入文件是凭据文件**(里面有 access_token / refresh_token)——
// 只从**路径**读,文件本身不入库;错误文本里不回显文件内容。
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"gptrgtry/internal/pool"
	"gptrgtry/internal/proxy"
)

// runImport 跑账号导入。
func runImport(ctx context.Context, cmd *command, stdout, stderr io.Writer) error {
	if strings.TrimSpace(cmd.opts.importFile) == "" {
		return errors.New("import 需要 -file")
	}
	store, err := openPoolStore(cmd.opts.accountsDB, cmd.opts.accountsDSN)
	if err != nil {
		return err
	}
	defer store.Close()

	// 代理分配器:给了 -proxy-sticky 就按邮箱派生身份(L17);
	// 没给 ⇒ 记录里必须自带 proxy_url(否则 importer 会给出一句清楚的报错)。
	var alloc pool.ProxyAllocator
	if cmd.opts.proxySticky != "" {
		alloc = proxy.NewEmailAllocator(proxy.StickyConfig{
			Endpoint: cmd.opts.proxySticky,
			Identity: cmd.opts.proxyIdentity,
			Platform: cmd.opts.proxyPlatform,
			Token:    cmd.opts.proxyToken,
		})
	}

	f, err := os.Open(cmd.opts.importFile)
	if err != nil {
		return fmt.Errorf("打开导入文件: %w", err)
	}
	defer f.Close()

	imp := pool.NewImporter(store, alloc, pool.ImportOptions{})
	res, err := imp.Import(ctx, f)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "已导入账号数: %d\n", res.Imported)
	return nil
}
