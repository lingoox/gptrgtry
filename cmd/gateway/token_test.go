package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gptrgtry/internal/token"
)

// ─── T48.18~T48.22 —— token 管理面 ─────────────────────────────────

// tokenDBPath 在临时目录里给令牌库留一个路径。
//
// ⚠️ **必须是临时目录里的真文件** —— 令牌库没有内存实现,
//
//	用真的 SQLite 才测得出「库里只剩哈希」这条。
func tokenDBPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "tokens.db")
}

// runTokenCmd 走**真的命令行解析**跑一条 token 子命令。
//
// ⚠️ **必须过 parseCommand** —— 手写 options{} 的话,
//
//	「-name / -id 没给」那两条用例就绕过了 registerFlags ⇒ 开关改名也没人红。
func runTokenCmd(t *testing.T, dbPath string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	full := append([]string{"token"}, args...)
	full = append(full, "-tokens-db="+dbPath)
	cmd, err := parseCommand(full, io.Discard)
	if err != nil {
		t.Fatalf("解析命令行 %v: %v", full, err)
	}
	var outBuf, errBuf bytes.Buffer
	err = run(context.Background(), cmd, &outBuf, &errBuf)
	return outBuf.String(), errBuf.String(), err
}

// openTokenSvc 打开令牌库并造一个令牌服务(测试结束时关库)。
func openTokenSvc(t *testing.T, path string) *token.Service {
	t.Helper()
	dsn, err := dsnWithPath(token.DefaultDSN, path)
	if err != nil {
		t.Fatalf("拼令牌库 DSN: %v", err)
	}
	st, err := token.OpenSQLite(dsn)
	if err != nil {
		t.Fatalf("打开令牌库: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc, err := token.NewService(st, time.Now)
	if err != nil {
		t.Fatalf("造令牌服务: %v", err)
	}
	return svc
}

// storedTokens 读出库里**全部**令牌记录。
func storedTokens(t *testing.T, path string) []token.Token {
	t.Helper()
	toks, err := openTokenSvc(t, path).List(context.Background())
	if err != nil {
		t.Fatalf("列令牌: %v", err)
	}
	return toks
}

// fieldOf 从 stdout 里取 "字段: 值" 那一行的值。
//
// ⚠️ **按行取而不是按子串取** —— 免得「id: 」这种前缀跟别的字段撞上。
func fieldOf(t *testing.T, stdout, field string) string {
	t.Helper()
	prefix := field + ": "
	for _, line := range strings.Split(stdout, "\n") {
		if rest, ok := strings.CutPrefix(line, prefix); ok {
			return rest
		}
	}
	t.Fatalf("stdout 里没有 %q 这一行: %q", prefix, stdout)
	return ""
}

// ─── T48.18 —— token create:明文只出现一次,库里只剩哈希 ───────────

// TestTokenCreatePrintsPlaintextOnceAndStoresOnlyHash —— T48.18:
//
// stdout 上明文 secret **恰好出现一次**;stderr 空;stdout 里不含哈希;
// 库里那条记录的 SecretHash == token.HashSecret(明文)。
func TestTokenCreatePrintsPlaintextOnceAndStoresOnlyHash(t *testing.T) {
	db := tokenDBPath(t)

	stdout, stderr, err := runTokenCmd(t, db, "create", "-name=ops")
	if err != nil {
		t.Fatalf("token create: %v", err)
	}
	if stderr != "" {
		t.Fatalf("stderr 不该有内容: %q", stderr)
	}

	// id 必须带固定前缀 —— 白名单拿它当精确身份。
	id := fieldOf(t, stdout, "id")
	if !strings.HasPrefix(id, token.IDPrefix) {
		t.Fatalf("id = %q,想要 %q 前缀", id, token.IDPrefix)
	}
	secret := fieldOf(t, stdout, "secret")
	if secret == "" {
		t.Fatal("secret 是空的")
	}

	// ⚠️ **数出现次数** —— 出现两次 = 明文泄漏到别处了。
	if n := strings.Count(stdout, secret); n != 1 {
		t.Fatalf("明文 secret 在 stdout 里出现 %d 次,想要 1 次;stdout: %q", n, stdout)
	}

	hash := token.HashSecret(secret)
	if strings.Contains(stdout, hash) {
		t.Fatalf("stdout 里含哈希: %q", stdout)
	}

	// 库里只有一条记录,且只剩哈希。
	toks := storedTokens(t, db)
	if len(toks) != 1 {
		t.Fatalf("库里 %d 条记录,想要 1 条", len(toks))
	}
	if toks[0].SecretHash != hash {
		t.Fatalf("库里的 SecretHash = %q,想要 %q", toks[0].SecretHash, hash)
	}
	if toks[0].ID != id {
		t.Fatalf("库里的 ID = %q,想要 %q", toks[0].ID, id)
	}
	if toks[0].Name != "ops" {
		t.Fatalf("库里的 Name = %q,想要 %q", toks[0].Name, "ops")
	}

	// ⚠️ **用真值断言** —— 打出来的创建时刻要跟库里那条完全一致。
	wantCreated := toks[0].CreatedAt.UTC().Format(time.RFC3339)
	if got := fieldOf(t, stdout, "created_at"); got != wantCreated {
		t.Fatalf("打出来的 created_at = %q,想要 %q", got, wantCreated)
	}

	// ⚠️ **库里存的就是这个哈希** —— 所以这个明文能解析出令牌。
	//   这条同时兜住「存进去的哈希不是 HashSecret(明文)」的走偏。
	resolved, err := openTokenSvc(t, db).Resolve(context.Background(), secret)
	if err != nil {
		t.Fatalf("用明文解析令牌: %v", err)
	}
	if resolved.ID != id {
		t.Fatalf("解析出的 ID = %q,想要 %q", resolved.ID, id)
	}
}

// ─── T48.19 —— token create:一次性 ────────────────────────────────

// TestTokenCreateIsOneTime —— T48.19:
// 同一个库里建两次 ⇒ 两次的明文不同、id 不同;
// 第一次的明文在第二次的输出里不出现。
func TestTokenCreateIsOneTime(t *testing.T) {
	db := tokenDBPath(t)

	firstOut, _, err := runTokenCmd(t, db, "create", "-name=ops")
	if err != nil {
		t.Fatalf("第一次 token create: %v", err)
	}
	secondOut, _, err := runTokenCmd(t, db, "create", "-name=ops")
	if err != nil {
		t.Fatalf("第二次 token create: %v", err)
	}

	firstSecret := fieldOf(t, firstOut, "secret")
	secondSecret := fieldOf(t, secondOut, "secret")
	if firstSecret == secondSecret {
		t.Fatal("两次的明文 secret 相同 —— 明文不是一次性的")
	}
	firstID := fieldOf(t, firstOut, "id")
	secondID := fieldOf(t, secondOut, "id")
	if firstID == secondID {
		t.Fatal("两次的 id 相同")
	}
	if strings.Contains(secondOut, firstSecret) {
		t.Fatalf("第二次的输出里出现了第一次的明文: %q", secondOut)
	}

	// 库里两条记录,哈希各不相同,且都不含明文。
	toks := storedTokens(t, db)
	if len(toks) != 2 {
		t.Fatalf("库里 %d 条记录,想要 2 条", len(toks))
	}
	if toks[0].SecretHash == toks[1].SecretHash {
		t.Fatal("两条记录的哈希相同")
	}
	for _, tok := range toks {
		if strings.Contains(tok.SecretHash, firstSecret) ||
			strings.Contains(tok.SecretHash, secondSecret) {
			t.Fatalf("库里存了明文: %q", tok.SecretHash)
		}
	}
}

// ─── T48.20 —— token list:只列非凭据字段 ──────────────────────────

// TestTokenListShowsColumnsWithoutCredentials —— T48.20:
// 输出里不含 secret、也不含哈希(逐字节查);每行四列:ID / 名字 / 创建时刻 / 状态;
// 吊销后状态变成「已吊销 <时刻>」。
func TestTokenListShowsColumnsWithoutCredentials(t *testing.T) {
	db := tokenDBPath(t)

	firstOut, _, err := runTokenCmd(t, db, "create", "-name=ops")
	if err != nil {
		t.Fatalf("token create: %v", err)
	}
	secondOut, _, err := runTokenCmd(t, db, "create", "-name=ci")
	if err != nil {
		t.Fatalf("token create: %v", err)
	}
	firstSecret := fieldOf(t, firstOut, "secret")
	secondSecret := fieldOf(t, secondOut, "secret")
	secondID := fieldOf(t, secondOut, "id")

	if _, _, err := runTokenCmd(t, db, "revoke", "-id="+secondID); err != nil {
		t.Fatalf("token revoke: %v", err)
	}

	stdout, stderr, err := runTokenCmd(t, db, "list")
	if err != nil {
		t.Fatalf("token list: %v", err)
	}
	if stderr != "" {
		t.Fatalf("stderr 不该有内容: %q", stderr)
	}

	// ⚠️ **逐字节查** —— 「出现了 *** 就算过」那种断言恒真,查不出泄漏。
	for _, secret := range []string{firstSecret, secondSecret} {
		if strings.Contains(stdout, secret) {
			t.Fatalf("输出里含明文 secret: %q", stdout)
		}
	}
	toks := storedTokens(t, db)
	for _, tok := range toks {
		if strings.Contains(stdout, tok.SecretHash) {
			t.Fatalf("输出里含哈希: %q", stdout)
		}
	}

	lines := strings.Split(strings.TrimRight(stdout, "\n"), "\n")
	if len(lines) != len(toks) {
		t.Fatalf("输出 %d 行,库里 %d 条记录;输出: %q", len(lines), len(toks), stdout)
	}
	byID := make(map[string]token.Token, len(toks))
	for _, tok := range toks {
		byID[tok.ID] = tok
	}
	for _, line := range lines {
		cols := strings.Split(line, "\t")
		if len(cols) != 4 {
			t.Fatalf("一行 %d 列,想要 4 列: %q", len(cols), line)
		}
		tok, ok := byID[cols[0]]
		if !ok {
			t.Fatalf("输出的 ID %q 不在库里", cols[0])
		}
		if cols[1] != tok.Name {
			t.Fatalf("名字列 = %q,想要 %q", cols[1], tok.Name)
		}
		wantCreated := tok.CreatedAt.UTC().Format(time.RFC3339)
		if cols[2] != wantCreated {
			t.Fatalf("创建时刻列 = %q,想要 %q", cols[2], wantCreated)
		}
		wantState := "有效"
		if tok.Revoked() {
			wantState = "已吊销 " + tok.RevokedAt.UTC().Format(time.RFC3339)
		}
		if cols[3] != wantState {
			t.Fatalf("状态列 = %q,想要 %q", cols[3], wantState)
		}
	}

	// 吊销过的那条,状态必须带吊销时刻;没吊销的那条是「有效」。
	var sawRevoked, sawValid bool
	for _, line := range lines {
		cols := strings.Split(line, "\t")
		tok := byID[cols[0]]
		if tok.Revoked() {
			sawRevoked = true
			if !strings.HasPrefix(cols[3], "已吊销 ") {
				t.Fatalf("已吊销的令牌状态 = %q,想要「已吊销 <时刻>」", cols[3])
			}
			if !strings.Contains(cols[3], tok.RevokedAt.UTC().Format(time.RFC3339)) {
				t.Fatalf("状态里的吊销时刻 = %q,想要含 %q", cols[3], tok.RevokedAt.UTC().Format(time.RFC3339))
			}
		} else {
			sawValid = true
			if cols[3] != "有效" {
				t.Fatalf("没吊销的令牌状态 = %q,想要「有效」", cols[3])
			}
		}
	}
	if !sawRevoked || !sawValid {
		t.Fatalf("没同时看到已吊销与有效的两条;输出: %q", stdout)
	}
}

// ─── T48.21 —— token revoke:即时生效且幂等 ────────────────────────

// TestTokenRevokeTakesEffectAndIsIdempotent —— T48.21:
// 吊销后 svc.Resolve 返回 token.ErrRevoked;再吊销一次不报错;
// 吊销不存在的 id ⇒ 报错、退出码 1。
func TestTokenRevokeTakesEffectAndIsIdempotent(t *testing.T) {
	db := tokenDBPath(t)

	createOut, _, err := runTokenCmd(t, db, "create", "-name=ops")
	if err != nil {
		t.Fatalf("token create: %v", err)
	}
	secret := fieldOf(t, createOut, "secret")
	id := fieldOf(t, createOut, "id")

	// 吊销前能解析。
	if _, err := openTokenSvc(t, db).Resolve(context.Background(), secret); err != nil {
		t.Fatalf("吊销前解析令牌: %v", err)
	}

	stdout, stderr, err := runTokenCmd(t, db, "revoke", "-id="+id)
	if err != nil {
		t.Fatalf("token revoke: %v", err)
	}
	if stderr != "" {
		t.Fatalf("stderr 不该有内容: %q", stderr)
	}
	if !strings.Contains(stdout, "已吊销: "+id) {
		t.Fatalf("吊销的输出 = %q,想要含 %q", stdout, "已吊销: "+id)
	}

	// ⚠️ **吊销是即时的** —— Resolve 立刻返回 ErrRevoked。
	if _, err := openTokenSvc(t, db).Resolve(context.Background(), secret); !errors.Is(err, token.ErrRevoked) {
		t.Fatalf("吊销后 Resolve 的错误 = %v,想要 token.ErrRevoked", err)
	}

	// ⚠️ **重复吊销不报错** —— Store.Revoke 的契约就是幂等。
	if _, _, err := runTokenCmd(t, db, "revoke", "-id="+id); err != nil {
		t.Fatalf("重复吊销不该报错: %v", err)
	}

	// 吊销不存在的 id ⇒ 退出码 1。
	var buf bytes.Buffer
	code := exitCode([]string{"token", "revoke", "-id=tok_notexist", "-tokens-db=" + db}, &buf)
	if code != 1 {
		t.Fatalf("吊销不存在的 id 的退出码 = %d,想要 1;stderr: %s", code, buf.String())
	}
	if !strings.Contains(buf.String(), "令牌不存在") {
		t.Fatalf("吊销不存在的 id 该报「令牌不存在」;stderr: %s", buf.String())
	}
}

// ─── T48.22 —— 缺参数 ─────────────────────────────────────────────

// TestTokenCreateAndRevokeRequireFlags —— T48.22:
// token create 没给 -name ⇒ 报错;token revoke 没给 -id ⇒ 报错。
func TestTokenCreateAndRevokeRequireFlags(t *testing.T) {
	db := tokenDBPath(t)

	cases := []struct {
		args []string
		want string
	}{
		{[]string{"create"}, "-name"},
		{[]string{"create", "-name=   "}, "-name"},
		{[]string{"revoke"}, "-id"},
		{[]string{"revoke", "-id=  "}, "-id"},
	}
	for _, c := range cases {
		_, _, err := runTokenCmd(t, db, c.args...)
		if err == nil {
			t.Fatalf("token %v 不该成功", c.args)
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Fatalf("token %v 的错误 = %v,想要含 %q", c.args, err, c.want)
		}

		// 走一遍 exitCode ⇒ 退出码 1。
		full := append([]string{"token"}, c.args...)
		full = append(full, "-tokens-db="+db)
		var buf bytes.Buffer
		if code := exitCode(full, &buf); code != 1 {
			t.Fatalf("token %v 的退出码 = %d,想要 1;stderr: %s", c.args, code, buf.String())
		}
	}
}
