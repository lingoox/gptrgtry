// cmd/gateway/usage.go —— 用量查询命令。
//
// ⚠️ **只读** —— 这个命令不碰账号池、不碰上游,只查「用量库」与「令牌库」两个库。
//
// ⚠️ **必须走 gateway.UsageQuerier**(L1)—— 不许自己查 usage.Store / token.Store:
// UsageQuerier 已经把「先哈希再解析」「吊销的令牌也查得到」这两件事做对了。
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"gptrgtry/internal/gateway"
	"gptrgtry/internal/token"
)

// runUsage 跑用量查询。
//
// ⚠️ **查询键只有明文 apikey 一个**(L2)—— 库里只有哈希,先哈希再解析。
func runUsage(ctx context.Context, cmd *command, stdout io.Writer) error {
	secret := strings.TrimSpace(cmd.opts.apiKey)
	if secret == "" {
		return errors.New("usage 需要 -apikey")
	}

	// ⚠️ **只开两个库** —— 用量库 + 令牌库;账号库跟这个命令没关系(L6)。
	usageStore, err := openUsageStore(cmd.opts.usageDB, cmd.opts.usageDSN)
	if err != nil {
		return err
	}
	defer usageStore.Close()

	tokenStore, err := openTokenStore(cmd.opts.tokensDB, cmd.opts.tokensDSN)
	if err != nil {
		return err
	}
	defer tokenStore.Close()

	q, err := gateway.NewUsageQuerier(usageStore, tokenStore)
	if err != nil {
		return err
	}

	sum, err := q.SummaryBySecret(ctx, secret)
	if err != nil {
		// ⚠️ **固定文案** —— 不回显 secret、不回显哈希、不回显邮箱(L5)。
		if errors.Is(err, token.ErrNotFound) {
			return errors.New("查不到这个令牌")
		}
		return err
	}

	// ⚠️ **只打统计数字** —— 哈希与 secret 一个字节都不许出现(L4)。
	// ⚠️ **消耗额是张数不是钱** —— 本仓拿不到单价,不许编金额(L8)。
	fmt.Fprintf(stdout, "requests: %d\n", sum.Requests)
	fmt.Fprintf(stdout, "successes: %d\n", sum.Successes)
	fmt.Fprintf(stdout, "failures: %d\n", sum.Failures)
	fmt.Fprintf(stdout, "images: %d\n", sum.Images)
	return nil
}
