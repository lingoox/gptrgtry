package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/pool"
	"gptrgtry/internal/proxy"
)

// ─── T48.23~T48.28 —— 账号导入 ─────────────────────────────────────

// ─── 测试辅助 ─────────────────────────────────────────────────────

// importDBPath 在临时目录里给账号库留一个路径。
//
// ⚠️ **必须在临时目录里** —— 导入会往库里写账号,测试的库文件不许留在仓库里。
func importDBPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "accounts.db")
}

// writeImportFile 把若干行写进临时目录里的一个 JSONL 文件,返回它的路径。
//
// ⚠️ **必须写在 t.TempDir() 里** —— 导入文件里装的是凭据,
//
//	落在仓库里就等于把凭据提交了(t.TempDir() 结束时会自己删掉)。
func writeImportFile(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "accounts.jsonl")
	body := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("写导入文件: %v", err)
	}
	return path
}

// rec 造一行导入记录。
//
// ⚠️ 字段名**逐字写死**,不借 pool.ImportRecord 的 JSON 标签 ——
//
//	借它的话标签改了测试也跟着改,字段名就钉不住了。
func rec(fields ...string) string {
	return "{" + strings.Join(fields, ",") + "}"
}

// kv 造一个字符串字段。
func kv(key, value string) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%q:%s", key, encoded)
}

// kvInt 造一个整数字段。
func kvInt(key string, value int) string {
	return fmt.Sprintf("%q:%d", key, value)
}

// runImportCmd 走**真的命令行解析**跑一条 import 子命令。
//
// ⚠️ **必须过 parseCommand** —— 手写 command{} 的话,
//
//	「-file 没给」那条用例就绕过了 registerFlags ⇒ 开关改名也没人红。
func runImportCmd(t *testing.T, dbPath, file string, extra ...string) (stdout, stderr string, err error) {
	t.Helper()
	full := append([]string{"import", "-file=" + file}, extra...)
	full = append(full, "-accounts-db="+dbPath)
	cmd, err := parseCommand(full, io.Discard)
	if err != nil {
		t.Fatalf("解析命令行 %v: %v", full, err)
	}
	var outBuf, errBuf bytes.Buffer
	err = run(context.Background(), cmd, &outBuf, &errBuf)
	return outBuf.String(), errBuf.String(), err
}

// listImportedAccounts 读出账号库里的**全部**账号。
//
// ⚠️ **每次都新开一个连接** —— runImport 已经把库关掉了,
//
//	复用同一个句柄读不到「刚导入的那批」。
func listImportedAccounts(t *testing.T, dbPath string) []pool.Account {
	t.Helper()
	st, err := openPoolStore(dbPath, "")
	if err != nil {
		t.Fatalf("打开账号库: %v", err)
	}
	defer func() { _ = st.Close() }()
	accts, err := st.ListAccounts(context.Background())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	return accts
}

// accountByEmail 按邮箱在库里找账号;找不到返回 nil。
func accountByEmail(t *testing.T, accts []pool.Account, email string) *pool.Account {
	t.Helper()
	for i := range accts {
		if accts[i].Email == email {
			return &accts[i]
		}
	}
	return nil
}

// missingFingerprintID 给一个**确定不存在**的指纹模板 id。
//
// ⚠️ **不写死一个数字** —— 模板库的 id 将来会变,
//
//	写死的那个数字哪天被人占用了,这条用例就变成「测了个不存在的东西」而恒真。
func missingFingerprintID(t *testing.T) int {
	t.Helper()
	for _, id := range []int{999999, 999998, 123456} {
		if _, ok := browserfp.TemplateByID(id); !ok {
			return id
		}
	}
	t.Fatal("模板库里找不到一个不存在的 id")
	return 0
}

// ─── T48.23 —— 导入成功 ────────────────────────────────────────────

// TestImportWritesFreshAccountsWithDistinctSessionIDs —— T48.23:
// 导入 3 条 ⇒ 库里 3 个账号、状态都是 `fresh`;
// 每个号的 `device_id` 非空、**`session_id` 与 `device_id` 不同**。
//
// ⚠️ **会话 id ≠ 设备 id 是硬约束**(P3-2/D3)——
//
//	两个值一样 = 上游一眼看出是模板农场。
func TestImportWritesFreshAccountsWithDistinctSessionIDs(t *testing.T) {
	db := importDBPath(t)
	file := writeImportFile(t,
		rec(kv("email", "alice@example.invalid"),
			kv("access_token", "placeholder-access-alice"),
			kv("refresh_token", "placeholder-refresh-alice"),
			kv("proxy_url", "http://127.0.0.1:18081")),
		rec(kv("email", "bob@example.invalid"),
			kv("access_token", "placeholder-access-bob"),
			kv("refresh_token", "placeholder-refresh-bob"),
			kv("proxy_url", "http://127.0.0.1:18082")),
		rec(kv("email", "carol@example.invalid"),
			kv("access_token", "placeholder-access-carol"),
			kv("refresh_token", "placeholder-refresh-carol"),
			kv("proxy_url", "http://127.0.0.1:18083")),
	)

	stdout, stderr, err := runImportCmd(t, db, file)
	if err != nil {
		t.Fatalf("导入: %v", err)
	}
	if stderr != "" {
		t.Fatalf("stderr 不该有内容: %q", stderr)
	}
	if !strings.Contains(stdout, "已导入账号数: 3") {
		t.Fatalf("stdout = %q,想要含「已导入账号数: 3」", stdout)
	}

	accts := listImportedAccounts(t, db)
	if len(accts) != 3 {
		t.Fatalf("库里 %d 个账号,想要 3 个", len(accts))
	}
	for _, email := range []string{"alice@example.invalid", "bob@example.invalid", "carol@example.invalid"} {
		acct := accountByEmail(t, accts, email)
		if acct == nil {
			t.Fatalf("库里没有 %s", email)
		}
		if acct.Status != pool.StatusFresh {
			t.Fatalf("%s 的状态 = %q,想要 %q", email, acct.Status, pool.StatusFresh)
		}
		if acct.DeviceID == "" {
			t.Fatalf("%s 的 device_id 是空的", email)
		}
		if acct.SessionID == "" {
			t.Fatalf("%s 的 session_id 是空的", email)
		}
		if acct.SessionID == acct.DeviceID {
			t.Fatalf("%s 的 session_id 与 device_id 相同(%q)", email, acct.DeviceID)
		}
	}

	// 凭据要真的落库(导入的意义就是把它们灌进去)。
	if got := accountByEmail(t, accts, "alice@example.invalid").AccessToken; got != "placeholder-access-alice" {
		t.Fatalf("alice 的 access_token = %q,想要 %q", got, "placeholder-access-alice")
	}
}

// ─── T48.24 —— 错误文本里没有凭据 ──────────────────────────────────

// TestImportErrorTextHasLineNumberButNoCredentials —— T48.24:
//
//	① 某条缺 `email` ⇒ 报错里**有行号、没有邮箱**;
//	② 某条的 `fingerprint_id` 不存在 ⇒ 报错里**有行号、没有邮箱**。
//
// ⚠️ **逐字节查** —— 「邮箱字段是空的所以查不到」那种断言恒真,
//
//	真正要查的是**别的记录的**邮箱与 token 有没有漏进来。
func TestImportErrorTextHasLineNumberButNoCredentials(t *testing.T) {
	t.Run("缺邮箱", func(t *testing.T) {
		db := importDBPath(t)
		file := writeImportFile(t,
			rec(kv("email", "alice@example.invalid"),
				kv("access_token", "placeholder-access-alice"),
				kv("proxy_url", "http://127.0.0.1:18081")),
			rec(kv("access_token", "placeholder-access-nomail"),
				kv("refresh_token", "placeholder-refresh-nomail"),
				kv("proxy_url", "http://127.0.0.1:18082")),
		)

		_, _, err := runImportCmd(t, db, file)
		if err == nil {
			t.Fatal("缺邮箱的导入不该成功")
		}
		text := err.Error()
		if !strings.Contains(text, "第 2 条") {
			t.Fatalf("错误 = %q,想要含行号「第 2 条」", text)
		}
		for _, secret := range []string{
			"alice@example.invalid",
			"placeholder-access-alice",
			"placeholder-access-nomail",
			"placeholder-refresh-nomail",
		} {
			if strings.Contains(text, secret) {
				t.Fatalf("错误文本里出现了 %q: %q", secret, text)
			}
		}
	})

	t.Run("指纹模板不存在", func(t *testing.T) {
		db := importDBPath(t)
		missing := missingFingerprintID(t)
		file := writeImportFile(t,
			rec(kv("email", "alice@example.invalid"),
				kv("proxy_url", "http://127.0.0.1:18081")),
			rec(kv("email", "bob@example.invalid"),
				kvInt("fingerprint_id", missing),
				kv("proxy_url", "http://127.0.0.1:18082")),
		)

		_, _, err := runImportCmd(t, db, file)
		if err == nil {
			t.Fatal("指纹模板不存在的导入不该成功")
		}
		text := err.Error()
		if !strings.Contains(text, "第 2 条") {
			t.Fatalf("错误 = %q,想要含行号「第 2 条」", text)
		}
		if !strings.Contains(text, fmt.Sprint(missing)) {
			t.Fatalf("错误 = %q,想要含模板 id %d", text, missing)
		}
		for _, secret := range []string{"alice@example.invalid", "bob@example.invalid"} {
			if strings.Contains(text, secret) {
				t.Fatalf("错误文本里出现了邮箱 %q: %q", secret, text)
			}
		}
	})
}

// ─── T48.25 —— 代理绑定 ────────────────────────────────────────────

// TestImportKeepsRecordProxyURLVerbatim —— T48.25:
// 记录自带 `proxy_url` ⇒ **不需要分配器**也能导入成功;
// 库里的 `proxy_url` 与文件里**逐字相同**。
//
// ⚠️ 「逐字相同」是硬要求 —— 代理 URL 里带口令,
//
//	被规范化一下就可能把口令转义成别的东西 ⇒ 连不上代理。
func TestImportKeepsRecordProxyURLVerbatim(t *testing.T) {
	db := importDBPath(t)
	const proxyURL = "http://127.0.0.1:18081"
	file := writeImportFile(t,
		rec(kv("email", "alice@example.invalid"), kv("proxy_url", proxyURL)),
	)

	if _, _, err := runImportCmd(t, db, file); err != nil {
		t.Fatalf("导入: %v", err)
	}

	accts := listImportedAccounts(t, db)
	if len(accts) != 1 {
		t.Fatalf("库里 %d 个账号,想要 1 个", len(accts))
	}
	if accts[0].ProxyURL != proxyURL {
		t.Fatalf("库里的 proxy_url = %q,想要逐字 %q", accts[0].ProxyURL, proxyURL)
	}
}

// ─── T48.26 —— 粘性身份分配 ────────────────────────────────────────

// TestImportAllocatesStickyIdentityPerEmail —— T48.26:
// 给了 `-proxy-sticky` 且记录没写 `proxy_url` ⇒ 导入成功;
// 库里的 `proxy_identity` == `proxy.AccountForEmail(该邮箱)`。
//
// ⚠️ **完全离线** —— EmailAllocator 与 AccountForEmail 都是**纯计算**,
//
//	不发任何网络请求(所以这条用例不需要起任何服务器)。
func TestImportAllocatesStickyIdentityPerEmail(t *testing.T) {
	db := importDBPath(t)
	const email = "carol@example.invalid"
	file := writeImportFile(t,
		rec(kv("email", email), kv("proxy_url", "")),
	)

	if _, _, err := runImportCmd(t, db, file, "-proxy-sticky=http://127.0.0.1:2260"); err != nil {
		t.Fatalf("导入: %v", err)
	}

	accts := listImportedAccounts(t, db)
	if len(accts) != 1 {
		t.Fatalf("库里 %d 个账号,想要 1 个", len(accts))
	}
	want := proxy.AccountForEmail(email)
	if accts[0].ProxyIdentity != want {
		t.Fatalf("库里的 proxy_identity = %q,想要 %q", accts[0].ProxyIdentity, want)
	}
	// 身份要真的进了代理 URL(不然「身份决定出口」这件事就没接上)。
	if accts[0].ProxyURL == "" {
		t.Fatal("库里的 proxy_url 是空的")
	}
	if !strings.Contains(accts[0].ProxyURL, want) {
		t.Fatalf("库里的 proxy_url = %q,想要含身份 %q", accts[0].ProxyURL, want)
	}
}

// ─── T48.27 —— 缺代理绑定 ──────────────────────────────────────────

// TestImportWithoutProxyBindingReportsLineNumber —— T48.27:
// 记录没写 `proxy_url` 且**没给** `-proxy-sticky` ⇒ 报错并指出**行号**。
func TestImportWithoutProxyBindingReportsLineNumber(t *testing.T) {
	db := importDBPath(t)
	file := writeImportFile(t,
		rec(kv("email", "alice@example.invalid"), kv("proxy_url", "http://127.0.0.1:18081")),
		rec(kv("email", "bob@example.invalid")),
	)

	_, _, err := runImportCmd(t, db, file)
	if err == nil {
		t.Fatal("没有代理绑定的导入不该成功")
	}
	text := err.Error()
	if !strings.Contains(text, "第 2 条") {
		t.Fatalf("错误 = %q,想要含行号「第 2 条」", text)
	}
	if !strings.Contains(text, "没有代理绑定") {
		t.Fatalf("错误 = %q,想要含「没有代理绑定」", text)
	}
	if strings.Contains(text, "bob@example.invalid") {
		t.Fatalf("错误文本里出现了邮箱: %q", text)
	}
}

// ─── 导入文件打不开时,错误文本里不许有路径 ──────────────────────

// TestImportMissingFileErrorHasNoPath —— 导入文件**不存在**时:
//
//	① 错误文本里**不许出现**那个路径(路径是用邮箱命名的 ⇒ 路径一进文本,邮箱就进了文本);
//	② **错误分类不许丢** —— errors.Is(err, fs.ErrNotExist) 仍要成立。
//
// ⚠️ **为什么②也要断言** —— 脱敏很容易顺手把错误**重包成一个新的 errors.New**
// ⇒ 错误分类没了 ⇒ 调用方分不出「文件不存在」与「权限不足」。
//
// ⚠️ **路径要真的像邮箱** —— 用一个普通的 "missing.jsonl" 断言不出问题:
// 那种路径本来就不算凭据。
func TestImportMissingFileErrorHasNoPath(t *testing.T) {
	db := importDBPath(t)
	missing := filepath.Join(t.TempDir(), "leaky@example.invalid.jsonl")

	_, _, err := runImportCmd(t, db, missing)
	if err == nil {
		t.Fatal("导入文件不存在时不该成功")
	}
	text := err.Error()

	// ⚠️ **本用例的牙** —— 路径(以及路径里的邮箱)一个字都不许出现。
	for _, leak := range []string{missing, "leaky@example.invalid"} {
		if strings.Contains(text, leak) {
			t.Fatalf("错误文本里出现了路径 %q: %q", leak, text)
		}
	}
	// ⚠️ **诊断信息要留住** —— 前缀不许被脱敏吃掉。
	if !strings.Contains(text, "打开导入文件") {
		t.Fatalf("错误 = %q,想要含「打开导入文件」", text)
	}
	// ⚠️ **错误分类不许丢** —— 「文件不存在」这件事必须还能被判定。
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("错误 = %q,errors.Is(err, fs.ErrNotExist) 不成立(错误分类被脱敏弄丢了)", text)
	}
}

// TestOpenFileReasonFallbackAndNilBranches —— `openFileReason` 的**兜底分支**
// 与 **nil 分支**。
//
// ⚠️ **为什么要有它** —— 兜底分支(os.Open 理论上不会产生「不是 *fs.PathError」
// 的错误)与 nil 分支**一直没有用例** ⇒ 那两段代码是没人验证过的代码。
// 兜底分支恰恰是**唯一**会把「路径」从文本里抹掉的地方 ⇒ 它漏了就是漏凭据。
//
// ⚠️ **三条断言查的都是「事实」** —— 路径不出现 / 错误分类还在 / 原样返回;
// 不是「"***" 出现没出现」(后者恒真)。
func TestOpenFileReasonFallbackAndNilBranches(t *testing.T) {
	t.Run("兜底分支: 路径从文本里抹掉,错误分类留住", func(t *testing.T) {
		// ⚠️ **路径要真的像邮箱** —— 用一个普通的 "missing.jsonl" 断言不出问题:
		// 那种路径本来就不算凭据。
		path := filepath.Join(t.TempDir(), "leaky@example.invalid.jsonl")
		orig := errors.New("打不开 " + path)

		got := openFileReason(orig, path)
		if got == nil {
			t.Fatal("返回值不该是 nil")
		}
		text := got.Error()
		// ⚠️ **本用例的牙** —— 路径(以及路径里的邮箱)一个字都不许出现。
		for _, leak := range []string{path, "leaky@example.invalid"} {
			if strings.Contains(text, leak) {
				t.Fatalf("错误文本里出现了路径 %q: %q", leak, text)
			}
		}
		// ⚠️ **错误分类不许丢** —— 脱敏很容易顺手把错误**重包成一个新的 errors.New**
		// ⇒ 错误链断了 ⇒ 调用方分不出「文件不存在」与「权限不足」。
		if !errors.Is(got, orig) {
			t.Fatalf("错误 = %q,errors.Is 不成立(错误链被脱敏弄断了)", text)
		}
	})

	t.Run("路径本来就不在文本里: 原样返回", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "leaky@example.invalid.jsonl")
		orig := errors.New("打不开文件: 权限不足")

		got := openFileReason(orig, path)
		if got != orig {
			t.Fatalf("返回值 = %v,想要原错误 %v(路径不在文本里就不该重包)", got, orig)
		}
	})

	t.Run("nil 分支", func(t *testing.T) {
		if got := openFileReason(nil, "leaky@example.invalid.jsonl"); got != nil {
			t.Fatalf("返回值 = %v,想要 nil", got)
		}
	})
}

// ─── T48.28 —— 导入是一个事务 ──────────────────────────────────────

// TestImportRollsBackWholeBatchOnDuplicateEmail —— T48.28:
// 第 2 条非法(邮箱重复)⇒ 报错,且**第 1 条也不在库里**(全批回滚)。
//
// ⚠️ **必须查「第一条也不在库里」** —— 只查「库里没有第 2 条」不够:
//
//	「半批状态」(第 1 条写进去了、第 2 条没写)也满足那一条 ⇒ 恒真。
func TestImportRollsBackWholeBatchOnDuplicateEmail(t *testing.T) {
	db := importDBPath(t)
	const email = "alice@example.invalid"
	file := writeImportFile(t,
		rec(kv("email", email), kv("proxy_url", "http://127.0.0.1:18081")),
		rec(kv("email", email), kv("proxy_url", "http://127.0.0.1:18082")),
	)

	_, _, err := runImportCmd(t, db, file)
	if err == nil {
		t.Fatal("邮箱重复的导入不该成功")
	}
	if !strings.Contains(err.Error(), "第 2 条") {
		t.Fatalf("错误 = %q,想要含行号「第 2 条」", err.Error())
	}

	// ⚠️ **整批回滚** —— 第 1 条也不该在库里。
	accts := listImportedAccounts(t, db)
	if len(accts) != 0 {
		t.Fatalf("全批回滚后库里还有 %d 个账号,想要 0 个: %+v", len(accts), accts)
	}
}
