// cmd/gateway/token.go —— 令牌管理面。
//
// ⚠️ **三个动作都走 token.Service** —— 不许直接调 token.Store(L2):
// Store 是导出接口,绕过 Service 就绕过了「明文只返回一次」。
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"gptrgtry/internal/token"
)

// runToken 跑令牌管理面。
func runToken(ctx context.Context, cmd *command, stdout, stderr io.Writer) error {
	store, err := openTokenStore(cmd.opts.tokensDB, cmd.opts.tokensDSN)
	if err != nil {
		return err
	}
	defer store.Close()
	svc, err := token.NewService(store, time.Now)
	if err != nil {
		return err
	}

	switch cmd.action {
	case tokenActionCreate:
		return tokenCreate(ctx, svc, cmd.opts, stdout)
	case tokenActionList:
		return tokenList(ctx, svc, stdout)
	case tokenActionRevoke:
		return tokenRevoke(ctx, svc, cmd.opts, stdout)
	default:
		return fmt.Errorf("未知动作 %q(可用:%s / %s / %s)",
			cmd.action, tokenActionCreate, tokenActionList, tokenActionRevoke)
	}
}

// tokenCreate 造一个令牌并把明文打到 stdout。
//
// ⚠️ **明文只在这里出现一次**(L3)—— 之后库里只剩哈希。
// ⚠️ **输出里不含哈希**(L4)—— 只打 id / secret / 时刻。
func tokenCreate(ctx context.Context, svc *token.Service, o options, stdout io.Writer) error {
	if strings.TrimSpace(o.tokenName) == "" {
		return errors.New("token create 需要 -name")
	}
	tok, secret, err := svc.Create(ctx, o.tokenName)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "id: %s\n", tok.ID)
	fmt.Fprintf(stdout, "secret: %s\n", secret)
	fmt.Fprintf(stdout, "created_at: %s\n", tok.CreatedAt.UTC().Format(time.RFC3339))
	return nil
}

// tokenList 列出令牌。
//
// ⚠️ **只打非凭据字段** —— 绝不整体打印 token.Token
// (`%+v` 会把 SecretHash 带出来,L4)。
// ⚠️ **每行四列**:ID / 名字 / 创建时刻 / 状态。
func tokenList(ctx context.Context, svc *token.Service, stdout io.Writer) error {
	toks, err := svc.List(ctx)
	if err != nil {
		return err
	}
	for _, t := range toks {
		state := "有效"
		if t.Revoked() {
			state = "已吊销 " + t.RevokedAt.UTC().Format(time.RFC3339)
		}
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n",
			t.ID, t.Name, t.CreatedAt.UTC().Format(time.RFC3339), state)
	}
	return nil
}

// tokenRevoke 吊销一个令牌。
//
// ⚠️ **吊销是即时的** —— 之后 Resolve 返回 token.ErrRevoked。
func tokenRevoke(ctx context.Context, svc *token.Service, o options, stdout io.Writer) error {
	if strings.TrimSpace(o.tokenID) == "" {
		return errors.New("token revoke 需要 -id")
	}
	if err := svc.Revoke(ctx, o.tokenID); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "已吊销: %s\n", o.tokenID)
	return nil
}
