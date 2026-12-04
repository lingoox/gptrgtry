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
	"io/fs"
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
		// ⚠️ **路径一律不进错误文本** —— 运维会用邮箱给导入文件命名
		// (alice@example.invalid.jsonl 是很自然的命名)⇒ 文件不存在时,
		// 路径一进错误文本,邮箱就跟着进了错误文本。
		return fmt.Errorf("打开导入文件: %w", openFileReason(err, cmd.opts.importFile))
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

// openFileReason 把「打不开文件」的错误重包成**文本里没有路径**的形状。
//
// ⚠️ **为什么路径不许进错误文本** —— 导入文件是**凭据文件**(里面有 token),
// 而运维习惯用邮箱给它命名 ⇒ 路径一进错误文本,邮箱就跟着进了错误文本
// ⇒ 违反项目铁律「错误信息里不回显凭据」。
//
// ⚠️ **只保留文件名也不算合格** —— 文件名本身可能就是邮箱。
//
// # 做法
//
//   - **底层原因要留住** —— errors.Is(err, fs.ErrNotExist) 必须仍然成立
//     (不能为了脱敏把**错误分类**也丢了)⇒ 取 *fs.PathError 的**底层原因**
//     (syscall.ENOENT 之类)重包 ⇒ 文本变成「打开导入文件: 文件不存在」。
//   - **兜住「取不到底层原因」** —— 错误不是 *fs.PathError 时
//     Unwrap 可能返 nil ⇒ 不许拼出 `%!w(<nil>)`。
func openFileReason(err error, path string) error {
	if err == nil {
		return nil
	}
	var pe *fs.PathError
	if errors.As(err, &pe) && pe.Err != nil {
		// 底层原因(如 syscall.ENOENT)本身**不含路径** ⇒ 直接用它。
		return pe.Err
	}
	// 兜底:错误不是 *fs.PathError(os.Open 理论上不会这样)
	// ⇒ 文本里可能还带着路径 ⇒ 把路径抹掉再重包,
	// 但**保留 Unwrap** ⇒ 错误分类(errors.Is / errors.As)不许丢。
	if path != "" {
		text := strings.ReplaceAll(err.Error(), path, "<导入文件>")
		if text != err.Error() {
			return &pathFreeError{err: err, text: text}
		}
	}
	return err
}

// pathFreeError 是「文本里抹掉了路径」的包装。
//
// ⚠️ **为什么要它** —— 直接 errors.New(text) 会把**错误链**断掉
// (errors.Is / errors.As 全部失效)⇒ 底层原因要留住。
type pathFreeError struct {
	err  error
	text string
}

// Error 给出抹掉路径后的文本。
func (e *pathFreeError) Error() string { return e.text }

// Unwrap 交回原错误 —— 错误分类不许丢。
func (e *pathFreeError) Unwrap() error { return e.err }
