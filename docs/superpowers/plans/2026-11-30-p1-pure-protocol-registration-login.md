# 纯协议注册/登录 (P1) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在 `gptrgtry` 里交付一个 Go 库 + 一个 CLI，用纯 HTTP 协议（不依赖浏览器）完成 `auth.openai.com` 的注册与登录，跑到「拿到 access_token / refresh_token / id_token」为止。

**Architecture:** 分三层。`internal/sentinel` 负责 `sentinel.openai.com` 的 challenge 交互（发 req、解 PoW、解 turnstile dx、可选解 so），把结果收敛成三个请求头；`internal/auth` 负责 `auth.openai.com` 的端点编排（authorize → authorize/continue → email-otp/validate → create_account → oauth/token），并跟踪 `auth_page` / 每次换新的 `x-access-flow-invocation-id`；`internal/register` 负责注册状态机（把验证码当成外部注入的入参）。`internal/pkce`、`internal/totp`、`internal/mailbox` 是两个纯函数包和一个邮件 provider。

**Tech Stack:** Go 1.25.0、`github.com/bogdanfinn/tls-client`（TLS 指纹 HTTP）、标准库 `crypto/sha256` / `crypto/hmac` / `crypto/sha1` / `encoding/base32`。

## Global Constraints

这些约束适用于本计划的每一个 Task，不需要在 Task 里重复：

- Go 版本 **1.25.0**，模块名 `gptrgtry`。所有新代码放在 `internal/` 下（Go 内部包约定）。
- **所有协议常量、端点、载荷、请求头一律以 `docs/capture/2026-11-30-auth-openai-registration-flow.md` 为准**（下称「抓包报告」）。实现前先读该文档的 §2、§6、§7。
- **必须经代理** `http://127.0.0.1:7890` 访问 `auth.openai.com` / `sentinel.openai.com`（直连返回 403）。代理地址从配置传入，默认值取自环境变量 `OPENAI_PROXY`。
- sentinel SDK 版本固定 `20260810913b`（抓包实测版本）。sentinel frame URL：`https://sentinel.openai.com/backend-api/sentinel/frame.html?sv=20260810913b`。
- **任何使用 `internal/browserfp` 的包，在使用前必须调用 `browserfp.Init()`**，否则 `browserfp.Get()` 返回 `nil` 会在 `deriveBrowserHints` / `buildWindow` 处 panic。本计划中由 `internal/sentinel` 与 `internal/auth` 的构造函数统一调用一次。
- **真实凭据只从 `outlook.txt` 或环境变量读取，绝不写进代码、测试或提交**。`.gitignore` 已包含 `outlook.txt` / `accounts*.txt` / `credentials*.txt`。
- 代码注释用中文；测试函数名与失败消息用英文（对齐 `internal/fingerprint`、`internal/prooftoken` 既有风格）。
- **不要改动** `internal/browserfp`、`internal/util` 的既有对外行为。
- 现有测试必须保持全绿：`go build ./... && go vet ./... && go test ./...`。
- Windows 环境下 `gofmt -l .` 会因为 `core.autocrlf=true` 把每个文件都列出来（checkout 是 CRLF、仓库存的是 LF），**这不是代码缺陷，不要去"修"**。判断格式是否正确请用 `gofmt -l <新建文件>` 且该文件必须是本次新建的（LF 写入）。

## File Structure

| 文件 | 职责 |
|---|---|
| `internal/pkce/pkce.go` | RFC 7636 PKCE：verifier 生成 + S256 challenge |
| `internal/pkce/pkce_test.go` | RFC 7636 官方向量对拍 |
| `internal/totp/totp.go` | RFC 6238 TOTP（HMAC-SHA1，30s，6 位） |
| `internal/totp/totp_test.go` | RFC 6238 官方向量对拍 |
| `internal/fingerprint/fingerprint.go`（改） | `Options` 增加 `SessionID` / `SearchKeys` / `NullBuildID`，落到 25 字段的 [14] / [15] / [6] |
| `internal/prooftoken/prooftoken.go`（改） | `Config` 增加 `SessionID` / `SearchKeys` / `NullBuildID` / `PageOpenedSeconds`，透传给 `fingerprint.Build25` |
| `internal/sentinel/sentinel.go` | 常量、`Challenge` 响应类型、`Tokens`（三个头的来源） |
| `internal/sentinel/client.go` | `Client.Prepare`：发 sentinel/req + 解 PoW/turnstile/so |
| `internal/sentinel/sentinel_test.go` | 用真实抓包样本验证解析与头组装 |
| `internal/httpclient/Iaurorahttpclient.go`（改） | 接口加 `SetFollowRedirect(bool)`（authorize 需要读 302 而不是跟随） |
| `internal/httpclient/bogdanfinn/tls_client.go`（改） | 实现 `SetFollowRedirect` |
| `internal/auth/auth.go` | `Client`：cookie jar、`auth_page` 跟踪、三个 sentinel 头、每步换新的 `x-access-flow-invocation-id` |
| `internal/auth/endpoints.go` | 各账号端点方法（authorize / continue / otp / register / create_account / password verify / token 交换） |
| `internal/auth/auth_test.go` | 用 `httptest` 假服务器验证请求形状（URL / body / 头） |
| `internal/register/register.go` | 注册状态机：`Start` → `SubmitOTP` → token |
| `internal/register/register_test.go` | 状态机单测（假 auth 服务） |
| `internal/mailbox/mailbox.go` | `Provider` 接口 + `Microsoft` 实现（取 6 位验证码） |
| `internal/mailbox/mailclient/` | 从 `github.com/jocker-l/mailclient` 原样复制的上游源码（含 LICENSE） |
| `internal/mailbox/mailbox_test.go` | 验证码提取正则单测 |
| `cmd/regtest/main.go` | CLI：`-register` / `-login` / `-code` / `-mail-file` 等 |
| `internal/sentinel/testdata/sentinel_20260810913b.json` | 真实抓包样本（已存在，供测试用） |

依赖关系（单向，无环）：

```
util, browserfp, fingerprint ──> prooftoken ──> sentinel ──> auth ──> register ──> cmd/regtest
httpclient ─────────────────────────────────────┘         │
pkce ───────────────────────────────────────────> auth      │
totp ───────────────────────────────────────────> auth      │
mailclient ──> mailbox ─────────────────────────────────────┘
```

---

### Task 1: `internal/pkce` —— PKCE 校验器

**Files:**
- Create: `internal/pkce/pkce.go`
- Test: `internal/pkce/pkce_test.go`

**Interfaces:**
- Consumes: 无
- Produces:
  - `type Pair struct { Verifier, Challenge, Method string }`
  - `func New() (*Pair, error)`
  - `func Challenge(verifier string) (string, error)`

- [ ] **Step 1: 写失败测试**

创建 `internal/pkce/pkce_test.go`：

```go
package pkce

import (
	"strings"
	"testing"
)

// TestChallenge_RFC7636AppendixB 用 RFC 7636 附录 B 的官方向量。
// verifier -> challenge 必须等于 E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM
func TestChallenge_RFC7636AppendixB(t *testing.T) {
	const verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	const want = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	got, err := Challenge(verifier)
	if err != nil {
		t.Fatalf("Challenge() error = %v", err)
	}
	if got != want {
		t.Fatalf("Challenge() = %q, want %q", got, want)
	}
}

// TestChallenge_RejectsBadLength verifier 长度必须在 43..128 之间。
func TestChallenge_RejectsBadLength(t *testing.T) {
	if _, err := Challenge("too-short"); err == nil {
		t.Fatal("Challenge() with 9-byte verifier should fail")
	}
	if _, err := Challenge(strings.Repeat("a", 129)); err == nil {
		t.Fatal("Challenge() with 129-byte verifier should fail")
	}
}

// TestNew_VerifierShape 新生成的 verifier 必须落在 RFC 7636 允许的字符集内,
// 且长度 43..128;challenge 必须与 verifier 自洽。
func TestNew_VerifierShape(t *testing.T) {
	p, err := New()
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if len(p.Verifier) < 43 || len(p.Verifier) > 128 {
		t.Fatalf("verifier length = %d, want 43..128", len(p.Verifier))
	}
	for _, c := range p.Verifier {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~') {
			t.Fatalf("verifier contains disallowed char %q", c)
		}
	}
	if p.Method != "S256" {
		t.Fatalf("Method = %q, want S256", p.Method)
	}
	want, err := Challenge(p.Verifier)
	if err != nil {
		t.Fatalf("Challenge() error = %v", err)
	}
	if p.Challenge != want {
		t.Fatalf("Challenge = %q, want %q", p.Challenge, want)
	}
}

// TestNew_Unique 两次 New() 不能产生相同的 verifier。
func TestNew_Unique(t *testing.T) {
	a, _ := New()
	b, _ := New()
	if a.Verifier == b.Verifier {
		t.Fatal("two verifiers must differ")
	}
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/pkce/ -v`
Expected: FAIL —— `undefined: Challenge`、`undefined: New`

- [ ] **Step 3: 写实现**

创建 `internal/pkce/pkce.go`：

```go
// Package pkce 实现 RFC 7636 的 PKCE (S256)。
//
// auth.openai.com 的 authorize 端点要求 code_challenge_method=S256,
// 换 token 时必须回传原始 code_verifier。
package pkce

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
)

// Method 是本包固定使用的 code_challenge_method。
const Method = "S256"

// Pair 是一组 code_verifier 与它对应的 code_challenge。
type Pair struct {
	// Verifier 是要保存在客户端、换 token 时回传的密钥。
	Verifier string
	// Challenge 是 authorize 请求里的 code_challenge 参数。
	Challenge string
	// Method 是 code_challenge_method,固定为 "S256"。
	Method string
}

// New 生成一对新的 verifier/challenge。
// verifier 是 48 字节随机数的 base64url(无 padding)编码,长度 64,
// 全部落在 RFC 7636 允许的字符集 [A-Za-z0-9-._~] 内。
func New() (*Pair, error) {
	buf := make([]byte, 48)
	if _, err := rand.Read(buf); err != nil {
		return nil, fmt.Errorf("pkce: read random: %w", err)
	}
	verifier := base64.RawURLEncoding.EncodeToString(buf)
	challenge, err := Challenge(verifier)
	if err != nil {
		return nil, err
	}
	return &Pair{Verifier: verifier, Challenge: challenge, Method: Method}, nil
}

// Challenge 按 S256 计算 code_challenge:
//
//	base64url( sha256(code_verifier) ) —— 无 padding
func Challenge(verifier string) (string, error) {
	if len(verifier) < 43 || len(verifier) > 128 {
		return "", errors.New("pkce: verifier length must be between 43 and 128")
	}
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:]), nil
}
```

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./internal/pkce/ -v`
Expected: PASS，4 个测试全绿

- [ ] **Step 5: 提交**

```bash
git add internal/pkce/
git commit -m "feat(pkce): add RFC 7636 PKCE (S256) verifier and challenge"
```

---

### Task 2: `internal/totp` —— RFC 6238 TOTP

**Files:**
- Create: `internal/totp/totp.go`
- Test: `internal/totp/totp_test.go`

**Interfaces:**
- Consumes: 无（标准库）
- Produces:
  - `const Digits = 6`、`const Period = 30`
  - `func Code(secret string, t time.Time) (string, error)`
  - `func Now(secret string) (string, error)`

- [ ] **Step 1: 写失败测试**

创建 `internal/totp/totp_test.go`：

```go
package totp

import (
	"testing"
	"time"
)

// TestCode_RFC6238SHA1Vectors 用 RFC 6238 附录 B 的 SHA-1 官方向量。
// 本包只输出 6 位,官方是 8 位,取低 6 位。
func TestCode_RFC6238SHA1Vectors(t *testing.T) {
	// "12345678901234567890" 的 base32 表示
	const secret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	cases := []struct {
		unix int64
		want string
	}{
		{59, "287082"},        // 官方 94287082
		{1111111109, "081804"}, // 官方 07081804
		{1111111111, "050471"}, // 官方 14050471
		{1234567890, "005924"}, // 官方 89005924
		{2000000000, "279037"}, // 官方 69279037
		{20000000000, "353130"}, // 官方 65353130
	}
	for _, c := range cases {
		got, err := Code(secret, time.Unix(c.unix, 0))
		if err != nil {
			t.Fatalf("Code(t=%d) error = %v", c.unix, err)
		}
		if got != c.want {
			t.Fatalf("Code(t=%d) = %q, want %q", c.unix, got, c.want)
		}
	}
}

// TestCode_AcceptsSpacedAndLowercaseSecret 号池里存的密钥常常带空格和小写。
func TestCode_AcceptsSpacedAndLowercaseSecret(t *testing.T) {
	spaced := "gezd gnbv gy3t qojq gezd gnbv gy3t qojq"
	want := "287082"
	got, err := Code(spaced, time.Unix(59, 0))
	if err != nil {
		t.Fatalf("Code() error = %v", err)
	}
	if got != want {
		t.Fatalf("Code() = %q, want %q", got, want)
	}
}

// TestCode_RejectsBadSecret 空密钥与非法 base32 必须报错,不能返回 "000000"。
func TestCode_RejectsBadSecret(t *testing.T) {
	if _, err := Code("", time.Now()); err == nil {
		t.Fatal("empty secret should fail")
	}
	if _, err := Code("1111", time.Now()); err == nil {
		t.Fatal("invalid base32 secret should fail")
	}
}

// TestNow_Length Now() 也必须输出 6 位。
func TestNow_Length(t *testing.T) {
	got, err := Now("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ")
	if err != nil {
		t.Fatalf("Now() error = %v", err)
	}
	if len(got) != 6 {
		t.Fatalf("Now() = %q, want 6 digits", got)
	}
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/totp/ -v`
Expected: FAIL —— `undefined: Code`、`undefined: Now`

- [ ] **Step 3: 写实现**

创建 `internal/totp/totp.go`：

```go
// Package totp 实现 RFC 6238 的 TOTP (HMAC-SHA1, 30 秒窗口, 6 位数字)。
//
// 用于 auth.openai.com 的 MFA 挑战 (page.type == "mfa_challenge")。
// 只用标准库,零外部依赖。
package totp

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"strings"
	"time"
)

const (
	// Digits 是验证码位数。
	Digits = 6
	// Period 是时间步长(秒)。
	Period = 30
)

// Code 按给定时刻计算 TOTP 验证码。
// secret 是 Base32 字符串,允许带空格、连字符、大小写混写。
func Code(secret string, t time.Time) (string, error) {
	key, err := decodeSecret(secret)
	if err != nil {
		return "", err
	}
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(t.Unix()/Period))
	mac := hmac.New(sha1.New, key)
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", Digits, value%1000000), nil
}

// Now 用当前时间计算 TOTP 验证码。
func Now(secret string) (string, error) {
	return Code(secret, time.Now())
}

// decodeSecret 把用户输入的密钥规整成原始字节。
func decodeSecret(secret string) ([]byte, error) {
	s := strings.ToUpper(strings.TrimSpace(secret))
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "-", "")
	if s == "" {
		return nil, fmt.Errorf("totp: empty secret")
	}
	if pad := (8 - len(s)%8) % 8; pad > 0 {
		s += strings.Repeat("=", pad)
	}
	key, err := base32.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("totp: decode secret: %w", err)
	}
	if len(key) == 0 {
		return nil, fmt.Errorf("totp: empty secret")
	}
	return key, nil
}
```

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./internal/totp/ -v`
Expected: PASS，4 个测试全绿

- [ ] **Step 5: 提交**

```bash
git add internal/totp/
git commit -m "feat(totp): add RFC 6238 TOTP (HMAC-SHA1, 30s, 6 digits)"
```

---

### Task 3: 修正 25 字段指纹的 [6] / [13] / [14] / [15]

抓包报告 §3.1 列出的 3 处差异 + auth 域的 `data-build` 为 `null`：

| 字段 | 实测值 | 现在 Go 的行为 |
|---|---|---|
| [6] | `null`（auth 域无 `data-build`） | 恒为字符串 |
| [13] | 真实 `performance.now()` | `PageOpenedSeconds*1000`，prooftoken 根本没传 → 恒为 0 |
| [14] | SDK 会话 id（`this.sid`，≠ device_id） | 被覆盖成 `DeviceID` |
| [15] | 当前页 URL 的 query keys（auth 域是 `"auth_page"`） | 恒为 `""` |

**注意兼容性**：`internal/prooftoken` 的 `Config.DeviceID` 现在覆盖 [14]，这是 chatgpt.com 会话流的既有行为，**不能破坏**。因此 [14] 的规则是「`SessionID` 非空则用 `SessionID`，否则退回 `DeviceID`」。

**Files:**
- Modify: `internal/fingerprint/fingerprint.go`
- Modify: `internal/fingerprint/fingerprint_test.go`
- Modify: `internal/prooftoken/prooftoken.go`
- Modify: `internal/prooftoken/prooftoken_test.go`

**Interfaces:**
- Consumes: 无
- Produces:
  - `fingerprint.Options` 新增字段 `SessionID string`、`SearchKeys string`、`NullBuildID bool`
  - `prooftoken.Config` 新增字段 `SessionID string`、`SearchKeys string`、`NullBuildID bool`、`PageOpenedSeconds float64`

- [ ] **Step 1: 写失败测试**

在 `internal/fingerprint/fingerprint_test.go` 末尾追加：

```go
// TestBuild25_AuthDomainFields 验证 auth.openai.com 域下的 4 个字段:
// [6] null、[13] 真实 performance.now()、[14] SDK 会话 id、[15] query keys。
func TestBuild25_AuthDomainFields(t *testing.T) {
	opts := DefaultOptions()
	opts.SessionID = "ac19109d-9ea9-4159-8aa2-fe3d436da4e1"
	opts.SearchKeys = "auth_page"
	opts.NullBuildID = true
	opts.PageOpenedSeconds = 33.5
	opts.Rand = rand.New(rand.NewSource(7))
	got := Build25(opts)

	if got[6] != nil {
		t.Fatalf("[6] = %#v, want nil (auth domain has no data-build)", got[6])
	}
	if v, ok := got[13].(float64); !ok || v != 33500.0 {
		t.Fatalf("[13] = %#v, want float64 33500", got[13])
	}
	if got[14] != opts.SessionID {
		t.Fatalf("[14] = %#v, want %q", got[14], opts.SessionID)
	}
	if got[15] != "auth_page" {
		t.Fatalf("[15] = %#v, want %q", got[15], "auth_page")
	}
}

// TestBuild25_DefaultsUnchanged 默认 Options 下 [6]/[14]/[15] 的行为不变:
// [6] 是 BuildID 字符串,[14]/[15] 是空串。
func TestBuild25_DefaultsUnchanged(t *testing.T) {
	opts := DefaultOptions()
	opts.BuildID = "prod-ab8a6348980a3e1d771c463b9f4f3e4e584f2769"
	opts.Rand = rand.New(rand.NewSource(42))
	got := Build25(opts)

	if got[6] != opts.BuildID {
		t.Fatalf("[6] = %#v, want %q", got[6], opts.BuildID)
	}
	if got[14] != "" {
		t.Fatalf("[14] = %#v, want empty string", got[14])
	}
	if got[15] != "" {
		t.Fatalf("[15] = %#v, want empty string", got[15])
	}
}
```

在 `internal/prooftoken/prooftoken_test.go` 末尾追加：

```go
// TestConfig_SessionIDOverridesDeviceID auth 域下 [14] 是 SDK 会话 id,
// 不是 device_id;SessionID 为空时必须退回 DeviceID(保持 chatgpt.com 行为)。
func TestConfig_SessionIDOverridesDeviceID(t *testing.T) {
	c := &Config{DeviceID: "device-uuid", SessionID: "session-uuid"}
	cfg := c.buildConfig(mathRandNew(1), nil, nil)
	if cfg[14] != "session-uuid" {
		t.Fatalf("[14] = %#v, want session-uuid", cfg[14])
	}

	c2 := &Config{DeviceID: "device-uuid"}
	cfg2 := c2.buildConfig(mathRandNew(1), nil, nil)
	if cfg2[14] != "device-uuid" {
		t.Fatalf("[14] = %#v, want device-uuid (fallback)", cfg2[14])
	}
}

// TestConfig_SearchKeysAndPageOpenedSeconds 验证 [15] query keys 与 [13] 页面时长。
func TestConfig_SearchKeysAndPageOpenedSeconds(t *testing.T) {
	c := &Config{SearchKeys: "auth_page", PageOpenedSeconds: 33.5}
	cfg := c.buildConfig(mathRandNew(1), nil, nil)
	if cfg[15] != "auth_page" {
		t.Fatalf("[15] = %#v, want auth_page", cfg[15])
	}
	v, ok := cfg[13].(float64)
	if !ok || v != 33500.0 {
		t.Fatalf("[13] = %#v, want 33500", cfg[13])
	}
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/fingerprint/ ./internal/prooftoken/ -v`
Expected: FAIL —— `unknown field SessionID`、`unknown field SearchKeys`、`unknown field NullBuildID`、`unknown field PageOpenedSeconds`

- [ ] **Step 3: 改 `internal/fingerprint/fingerprint.go`**

在 `Options` 结构体里追加字段：

```go
	// SessionID 对应 25 字段的 [14]。auth.openai.com 域下它是 SDK 的会话 id
	// (this.sid),与 device_id 不是一回事;chatgpt.com 域下留空(由调用方覆盖)。
	SessionID string
	// SearchKeys 对应 25 字段的 [15]:当前页 URL 的 query key 列表,
	// auth 域为 "auth_page",chatgpt.com 域留空。
	SearchKeys string
	// NullBuildID 为 true 时 25 字段的 [6] 置 null —— auth 域的页面没有
	// data-build 属性,实测就是 null。
	NullBuildID bool
```

在 `Build25` 里，把 `perfNow` 的计算改成：

```go
	perfNow := opts.PageOpenedSeconds * 1000
	if perfNow < 0 {
		perfNow = 0
	}
```

保持不变（`PageOpenedSeconds` 已经是「秒」，×1000 得到毫秒），并把 `buildID` 与 [14]/[15] 改成：

```go
	var buildID any = opts.BuildID
	if opts.NullBuildID {
		buildID = nil
	}
```

并把 config 字面量里的对应三项改成：

```go
		buildID,         // [6]
		primaryLang,     // [7]
		langsStr,        // [8]
		r4,              // [9] (caller 覆盖)
		navigatorProbe,  // [10] hPt 随机选 navigator 属性
		docKey,          // [11] hPt 随机选 document key
		winKey,          // [12] hPt 随机选 window key
		perfNow,         // [13]
		opts.SessionID,  // [14] (caller 覆盖)
		opts.SearchKeys, // [15]
```

同时删掉原来那行 `deviceID := ""`（不再使用）。

- [ ] **Step 4: 改 `internal/prooftoken/prooftoken.go`**

在 `Config` 结构体里追加：

```go
	// SessionID 对应 25 字段的 [14]:SDK 会话 id (this.sid)。
	// 非空时优先于 DeviceID 写入 [14];为空时退回 DeviceID(chatgpt.com 既有行为)。
	SessionID string
	// SearchKeys 对应 25 字段的 [15]:当前页 URL 的 query key 列表。
	SearchKeys string
	// NullBuildID 为 true 时 25 字段的 [6] 置 null (auth 域)。
	NullBuildID bool
	// PageOpenedSeconds 页面加载至今的秒数,对应 [13] performance.now() 的毫秒值。
	PageOpenedSeconds float64
```

在 `buildConfig` 里，把构造 `fingerprint.Options` 的那段改成：

```go
	opts := fingerprint.Options{
		UserAgent:           c.UserAgent,
		Platform:            "Win32",
		ScreenWidth:         c.ScreenWidth,
		ScreenHeight:        c.ScreenHeight,
		HardwareConcurrency: c.HardwareConcurrency,
		JSHeapSizeLimit:     4294967296,
		BuildID:             c.BuildID,
		NullBuildID:         c.NullBuildID,
		Timezone:            c.Timezone,
		SessionID:           c.SessionID,
		SearchKeys:          c.SearchKeys,
		PageOpenedSeconds:   c.PageOpenedSeconds,
		Rand:                rng,
	}
```

并把 [14] 的覆盖逻辑改成：

```go
	// [14]:auth 域是 SDK 会话 id(this.sid),chatgpt.com 域是 device_id。
	// SessionID 优先,为空时退回 DeviceID —— 保持既有行为不变。
	sessionID := c.SessionID
	if sessionID == "" {
		sessionID = c.DeviceID
	}
	if sessionID != "" {
		config[14] = sessionID
	}
	// [15]:当前页 URL 的 query key 列表。
	if c.SearchKeys != "" {
		config[15] = c.SearchKeys
	}
```

- [ ] **Step 5: 跑测试确认通过**

Run: `go test ./internal/fingerprint/ ./internal/prooftoken/ -v`
Expected: PASS，新旧测试全绿

- [ ] **Step 6: 提交**

```bash
git add internal/fingerprint/ internal/prooftoken/
git commit -m "fix(fingerprint): align [6]/[13]/[14]/[15] with the auth.openai.com capture"
```

---

### Task 4: `internal/sentinel` —— 响应类型与三个头的组装

**Files:**
- Create: `internal/sentinel/sentinel.go`
- Test: `internal/sentinel/sentinel_test.go`

**Interfaces:**
- Consumes: `prooftoken.BuildSentinelTokenHeader(p, turnstileToken, sentinelToken, deviceID, flow) string`（`prooftoken.SentinelTokenHeader` 是它的结构体版本，不是函数）
- Produces:
  - `const ReqURL`、`const FrameURL`、`const SDKURL`
  - `type Challenge struct{...}`
  - `type Tokens struct{...}` 及 `Tokens.SentinelTokenHeader()`、`Tokens.SOTokenHeader()`
  - `func ParseChallenge(body []byte) (*Challenge, error)`

**关键格式（抓包报告 §2.4/§7.1）**：

- `openai-sentinel-token` = **裸 JSON** `{"p":…,"t":…,"c":…,"id":…,"flow":…}` —— 与 `prooftoken.BuildSentinelTokenHeader` 一致，直接复用。
- `openai-sentinel-so-token` = **裸 JSON** `{"so":…,"c":…,"id":…,"flow":…}`。
  ⚠️ **注意**：`internal/so.BuildToken` 返回的是 **base64(json)**，那是 chatgpt.com 域的格式，**不能直接用**。本包自己拼裸 JSON。

- [ ] **Step 1: 写失败测试**

创建 `internal/sentinel/sentinel_test.go`：

```go
package sentinel

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type captureFixture struct {
	Requirements  string `json:"requirements"`
	CollectorDX   string `json:"collector_dx"`
	SnapshotDX    string `json:"snapshot_dx"`
	TurnstileDX   string `json:"turnstile_dx"`
	Pow           struct {
		Required   bool   `json:"required"`
		Seed       string `json:"seed"`
		Difficulty string `json:"difficulty"`
	} `json:"pow"`
	SentinelToken string `json:"sentinel_token"`
	DeviceID      string `json:"device_id"`
}

func loadFixture(t *testing.T) captureFixture {
	t.Helper()
	raw, err := os.ReadFile("testdata/sentinel_20260810913b.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var f captureFixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	return f
}

// TestParseChallenge_RealCapture 用真实抓包响应验证解析。
func TestParseChallenge_RealCapture(t *testing.T) {
	body := `{
  "persona": "chatgpt-noauth",
  "token": "gAAAAABrDQG7T3nwlSVPiLEStV7Cq1QNea7-BKRrh2Zzq2Dds30cyHEwY9YcKzuKA2y",
  "expire_after": 540,
  "expire_at": 1796015099,
  "turnstile": {"required": true, "dx": "PBp5bWFybWNMYVd1GW1TElgfQlRFYn5XHWFUYVpwUhBGYSJ9R3VOYUpXBmBhXVVtWHcVeHYKQWNwUVttcnBBB3tFVAQHWRluQm18A3VFdQdeXAoaelRtZ3MSQGBwfxlucFwceEtlFXk0WxAXcGR6VB9QSFJpSFl"},
  "proofofwork": {"required": true, "seed": "0.17884544569842986", "difficulty": "067044"},
  "so": {"required": true, "collector_dx": "PBp5bWF5cXlLe1tt", "snapshot_dx": "PBp5bWFydnlMfFttfBxfaTACQ0xfc2NCBmhJfkttR383bVkVXHBWfltDEXdhQU10RWJqCwk+"}
}`
	ch, err := ParseChallenge([]byte(body))
	if err != nil {
		t.Fatalf("ParseChallenge() error = %v", err)
	}
	if ch.Token == "" || ch.Persona != "chatgpt-noauth" {
		t.Fatalf("token/persona wrong: %#v", ch)
	}
	if ch.ExpireAfter != 540 || ch.ExpireAt != 1796015099 {
		t.Fatalf("expire wrong: %#v", ch)
	}
	if !ch.Turnstile.Required || !strings.HasPrefix(ch.Turnstile.DX, "PBp5") {
		t.Fatalf("turnstile wrong: %#v", ch.Turnstile)
	}
	if !ch.ProofOfWork.Required || ch.ProofOfWork.Seed != "0.17884544569842986" || ch.ProofOfWork.Difficulty != "067044" {
		t.Fatalf("proofofwork wrong: %#v", ch.ProofOfWork)
	}
	if !ch.SO.Required || ch.SO.CollectorDX == "" || ch.SO.SnapshotDX == "" {
		t.Fatalf("so wrong: %#v", ch.SO)
	}
}

// TestParseChallenge_NoChallenges 解析一个不含任何挑战的响应(required 全 false)。
func TestParseChallenge_NoChallenges(t *testing.T) {
	ch, err := ParseChallenge([]byte(`{"persona":"x","token":"t","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":false}}`))
	if err != nil {
		t.Fatalf("ParseChallenge() error = %v", err)
	}
	if ch.Turnstile.Required || ch.ProofOfWork.Required || ch.SO.Required {
		t.Fatalf("expected no challenges: %#v", ch)
	}
}

// TestParseChallenge_RejectsGarbage 非法 JSON 必须报错。
func TestParseChallenge_RejectsGarbage(t *testing.T) {
	if _, err := ParseChallenge([]byte("not json")); err == nil {
		t.Fatal("ParseChallenge(garbage) should fail")
	}
}

// TestTokens_SentinelTokenHeader 头必须是裸 JSON,字段名 p/t/c/id/flow。
func TestTokens_SentinelTokenHeader(t *testing.T) {
	tok := Tokens{
		Proof:     "gAAAAABxxx",
		Turnstile: "tttt",
		Sentinel:  "cccc",
		DeviceID:  "device-1",
		Flow:      "authorize_continue",
	}
	h := tok.SentinelTokenHeader()
	var m map[string]string
	if err := json.Unmarshal([]byte(h), &m); err != nil {
		t.Fatalf("header is not raw JSON: %v (%q)", err, h)
	}
	if m["p"] != "gAAAAABxxx" || m["t"] != "tttt" || m["c"] != "cccc" ||
		m["id"] != "device-1" || m["flow"] != "authorize_continue" {
		t.Fatalf("header fields wrong: %#v", m)
	}
}

// TestTokens_SOTokenHeader so 头也必须是裸 JSON(不是 base64)。
func TestTokens_SOTokenHeader(t *testing.T) {
	tok := Tokens{SO: "sovalue", Sentinel: "cccc", DeviceID: "device-1", Flow: "email_otp_validate"}
	h := tok.SOTokenHeader()
	if strings.HasPrefix(h, "ey") {
		t.Fatalf("so header must be raw JSON, got base64-looking %q", h)
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(h), &m); err != nil {
		t.Fatalf("so header is not raw JSON: %v (%q)", err, h)
	}
	if m["so"] != "sovalue" || m["c"] != "cccc" || m["id"] != "device-1" || m["flow"] != "email_otp_validate" {
		t.Fatalf("so header fields wrong: %#v", m)
	}
}

// TestTokens_FixtureFileReadable 确认抓包样本文件在位且字段齐全。
func TestTokens_FixtureFileReadable(t *testing.T) {
	f := loadFixture(t)
	if !strings.HasPrefix(f.Requirements, "gAAAAAC") {
		t.Fatalf("fixture requirements prefix wrong: %.20q", f.Requirements)
	}
	if f.DeviceID == "" || f.SentinelToken == "" {
		t.Fatalf("fixture missing device_id/sentinel_token")
	}
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/sentinel/ -v`
Expected: FAIL —— `undefined: ParseChallenge`、`undefined: Tokens`

- [ ] **Step 3: 写实现**

创建 `internal/sentinel/sentinel.go`：

```go
// Package sentinel 封装 sentinel.openai.com 的 challenge 交互。
//
// auth.openai.com 的每一个账号端点都要先跑一次 sentinel/req,拿到三类挑战:
//   - proofofwork: FNV-1a 挖矿,产出 proof token (gAAAAAB 前缀)
//   - turnstile:  dx 字节码,产出 t (不是 Cloudflare widget)
//   - so:         session-observer,产出 so 头
//
// 抓包报告: docs/capture/2026-11-30-auth-openai-registration-flow.md
package sentinel

import (
	"encoding/json"
	"fmt"
)

// SDK 版本 (2026-08-10),抓包实测的现行版本。
const (
	// SDKVersion 是 sentinel SDK 版本号。
	SDKVersion = "20260810913b"
	// ReqURL 是 sentinel 请求端点。
	ReqURL = "https://sentinel.openai.com/backend-api/sentinel/req"
	// FrameURL 是 sentinel iframe 的地址,用作 Referer。
	FrameURL = "https://sentinel.openai.com/backend-api/sentinel/frame.html?sv=" + SDKVersion
	// SDKURL 是 sentinel SDK 脚本地址。
	SDKURL = "https://sentinel.openai.com/sentinel/" + SDKVersion + "/sdk.js"
)

// Challenge 是 sentinel/req 的响应体。
type Challenge struct {
	Persona     string `json:"persona"`
	Token       string `json:"token"`
	ExpireAfter int    `json:"expire_after"`
	ExpireAt    int64  `json:"expire_at"`
	Turnstile   struct {
		Required bool   `json:"required"`
		DX       string `json:"dx"`
	} `json:"turnstile"`
	ProofOfWork struct {
		Required   bool   `json:"required"`
		Seed       string `json:"seed"`
		Difficulty string `json:"difficulty"`
	} `json:"proofofwork"`
	SO struct {
		Required    bool   `json:"required"`
		CollectorDX string `json:"collector_dx"`
		SnapshotDX  string `json:"snapshot_dx"`
	} `json:"so"`
}

// ParseChallenge 解析 sentinel/req 的响应体。
func ParseChallenge(body []byte) (*Challenge, error) {
	var ch Challenge
	if err := json.Unmarshal(body, &ch); err != nil {
		return nil, fmt.Errorf("sentinel: parse challenge: %w", err)
	}
	return &ch, nil
}

// Tokens 是一次 sentinel 交互的产物,对应账号请求上的两个头。
type Tokens struct {
	// Requirements 是发给 sentinel/req 的 p (gAAAAAC 前缀)。
	Requirements string
	// Proof 是 proof token (gAAAAAB 前缀),进 sentinel-token 头的 p。
	Proof string
	// Turnstile 是 dx 求解产物,进 sentinel-token 头的 t。
	Turnstile string
	// Sentinel 是服务端返回的 token,进 sentinel-token 头的 c。
	Sentinel string
	// SO 是 session-observer 求解产物,进 so-token 头的 so。空表示本次没带 so 头。
	SO string
	// DeviceID 是设备 id。
	DeviceID string
	// Flow 是本次 sentinel 的用途,与账号端点一一对应。
	Flow string
}

// SentinelTokenHeader 生成 openai-sentinel-token 头的值(裸 JSON)。
//
// 抓包实测格式:{"p":"…","t":"…","c":"…","id":"…","flow":"…"}
func (t Tokens) SentinelTokenHeader() string {
	return prooftoken.BuildSentinelTokenHeader(t.Proof, t.Turnstile, t.Sentinel, t.DeviceID, t.Flow)
}

// SOTokenHeader 生成 openai-sentinel-so-token 头的值(裸 JSON)。
//
// 抓包实测格式:{"so":"…","c":"…","id":"…","flow":"…"}
// 注意 internal/so.BuildToken 返回的是 base64(json),那是 chatgpt.com 域的格式,
// auth 域不能那样用。
func (t Tokens) SOTokenHeader() string {
	payload := map[string]string{
		"so":   t.SO,
		"c":    t.Sentinel,
		"id":   t.DeviceID,
		"flow": t.Flow,
	}
	b, _ := json.Marshal(payload)
	return string(b)
}
```

在该文件顶部的 import 里补上 prooftoken：

```go
import (
	"encoding/json"
	"fmt"

	"gptrgtry/internal/prooftoken"
)
```

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./internal/sentinel/ -v`
Expected: PASS，6 个测试全绿

- [ ] **Step 5: 提交**

```bash
git add internal/sentinel/
git commit -m "feat(sentinel): add challenge types and auth-domain header assembly"
```

---

### Task 5: `internal/sentinel` —— HTTP 客户端与三个挑战的求解

**Files:**
- Create: `internal/sentinel/client.go`
- Modify: `internal/sentinel/sentinel_test.go`（追加 httptest 用例）

**Interfaces:**
- Consumes: `prooftoken.Config` / `GenerateRequirementsToken()` / `SolveProofOfWork(seed, difficulty)`、`turnstile.SolveDX(requirementsToken, dx)`、`so.NewSession(reqToken, collectorDX)` / `Start()` / `Snapshot(snapshotDX)`、`httpclient.AuroraHttpClient`
- Produces:
  - `type Config struct{...}`
  - `type Client struct{...}`
  - `func NewClient(httpClient httpclient.AuroraHttpClient, cfg Config) *Client`
  - `func (c *Client) Prepare(ctx context.Context, flow string, pageOpen time.Time) (*Tokens, error)`

**Interfaces 注意**：`httpclient.AuroraHttpClient.Request` 没有 ctx 参数，用 `context` 只做流程编排（本包内不发并发请求），ctx 取消时提前返回。

- [ ] **Step 1: 写失败测试**

在 `internal/sentinel/sentinel_test.go` 末尾追加：

```go
// TestClient_PrepareAgainstFakeServer 用假 sentinel 服务器验证请求形状与
// 挑战求解链路(不含 so —— so 求解尚不可用,见计划 Task 12)。
func TestClient_PrepareAgainstFakeServer(t *testing.T) {
	browserfp.Init()

	var gotPath, gotContentType, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotContentType = r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{
  "persona": "chatgpt-noauth",
  "token": "sentinel-token-value",
  "expire_after": 540,
  "turnstile": {"required": false},
  "proofofwork": {"required": false},
  "so": {"required": false}
}`)
	}))
	defer srv.Close()

	client := NewClient(bogdanfinn.NewStdClient(), Config{
		DeviceID:    "device-1",
		UserAgent:   "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/146.0.0.0 Safari/537.36",
		Language:    "zh-CN",
		Languages:   "zh-CN,zh",
		Timezone:    "Asia/Shanghai",
		SentinelSV:  SDKVersion,
		NullBuildID: true,
	})
	client.ReqURL = srv.URL + "/backend-api/sentinel/req"

	tokens, err := client.Prepare(context.Background(), "authorize_continue", time.Now())
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	if gotPath != "/backend-api/sentinel/req" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotContentType != "text/plain;charset=UTF-8" {
		t.Fatalf("content-type = %q, want text/plain;charset=UTF-8", gotContentType)
	}
	if !strings.Contains(gotBody, `"flow":"authorize_continue"`) {
		t.Fatalf("body missing flow: %q", gotBody)
	}
	if !strings.Contains(gotBody, `"p":"gAAAAAC`) {
		t.Fatalf("body missing requirements token: %q", gotBody)
	}
	if tokens.Sentinel != "sentinel-token-value" {
		t.Fatalf("sentinel token = %q", tokens.Sentinel)
	}
	if tokens.Flow != "authorize_continue" || tokens.DeviceID != "device-1" {
		t.Fatalf("tokens meta wrong: %#v", tokens)
	}
}
```

并在该文件的 import 块补上：

```go
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"time"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/httpclient/bogdanfinn"
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/sentinel/ -v`
Expected: FAIL —— `undefined: NewClient`、`undefined: Config`、`client.ReqURL undefined`

- [ ] **Step 3: 写实现**

创建 `internal/sentinel/client.go`：

```go
package sentinel

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/httpclient"
	"gptrgtry/internal/prooftoken"
	"gptrgtry/internal/so"
	"gptrgtry/internal/turnstile"
)

// Config 是 sentinel 客户端需要的全部上下文。
type Config struct {
	// DeviceID 是设备 id (UUID),进 sentinel/req 的 id 与两个头的 id。
	DeviceID string
	// UserAgent 是浏览器 UA,进 25 字段指纹的 [4]。
	UserAgent string
	// Language 是 navigator.language,进 [7]。
	Language string
	// Languages 是 navigator.languages 逗号连接,进 [8]。
	Languages string
	// Timezone 是 IANA 时区名,进 [1]。
	Timezone string
	// ScreenWidth / ScreenHeight 决定 [0]。
	ScreenWidth  int
	ScreenHeight int
	// HardwareConcurrency 进 [16]。
	HardwareConcurrency int
	// SentinelSV 是 SDK 版本,进 [5]。
	SentinelSV string
	// NullBuildID 为 true 时 [6] 置 null(auth 域实测就是 null)。
	NullBuildID bool
	// SkipSO 为 true 时完全不解 so 段(不发 so 头)。
	SkipSO bool
	// SOBudget 是 so 求解的时间预算,超时即放弃 so 头。默认 5s。
	SOBudget time.Duration
}

// Client 是 sentinel.openai.com 的客户端。
type Client struct {
	// HTTP 是底层 TLS 指纹客户端;为 nil 时 Prepare 会报错。
	HTTP httpclient.AuroraHttpClient
	// Cfg 是指纹与流程上下文。
	Cfg Config
	// ReqURL 是 sentinel 请求地址,测试时可改写。
	ReqURL string
	// FrameURL 是 Referer 用的 iframe 地址。
	FrameURL string
	// SessionID 是 SDK 会话 id(对应指纹 [14]),一次页面加载内保持不变。
	SessionID string
}

// NewClient 构造 sentinel 客户端。内部会调用 browserfp.Init(),
// 保证 browserfp.Get() 不返回 nil(否则 turnstile/so 的 window mock 会 panic)。
func NewClient(httpClient httpclient.AuroraHttpClient, cfg Config) *Client {
	browserfp.Init()
	if cfg.SentinelSV == "" {
		cfg.SentinelSV = SDKVersion
	}
	if cfg.SOBudget <= 0 {
		cfg.SOBudget = 5 * time.Second
	}
	return &Client{
		HTTP:      httpClient,
		Cfg:       cfg,
		ReqURL:    ReqURL,
		FrameURL:  FrameURL,
		SessionID: newUUID(),
	}
}

// Prepare 发一次 sentinel/req,并把三类挑战解成两个请求头的值。
//
// flow 必须是**这一步要服务的账号端点的 flow**(抓包报告 §7.6):
// authorize_continue / email_otp_validate / username_password_create /
// oauth_create_account / password_verify。
// pageOpen 是当前页面加载的时刻,用来算 25 字段的 [13]。
func (c *Client) Prepare(ctx context.Context, flow string, pageOpen time.Time) (*Tokens, error) {
	if c.HTTP == nil {
		return nil, fmt.Errorf("sentinel: http client is nil")
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	pc := c.proofConfig(pageOpen)
	requirements := pc.GenerateRequirementsToken()

	body := prooftoken.BuildSentinelRequestBody(requirements, c.Cfg.DeviceID, flow)
	resp, err := c.HTTP.Request(httpclient.POST, c.ReqURL, c.reqHeaders(), nil, strings.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("sentinel: request: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("sentinel: read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sentinel: unexpected status %d: %s", resp.StatusCode, truncate(raw, 300))
	}

	ch, err := ParseChallenge(raw)
	if err != nil {
		return nil, err
	}

	tokens := &Tokens{
		Requirements: requirements,
		Sentinel:     ch.Token,
		DeviceID:     c.Cfg.DeviceID,
		Flow:         flow,
	}
	if ch.ProofOfWork.Required {
		tokens.Proof = pc.SolveProofOfWork(ch.ProofOfWork.Seed, ch.ProofOfWork.Difficulty)
	}
	if ch.Turnstile.Required {
		t, err := turnstile.SolveDX(requirements, ch.Turnstile.DX)
		if err != nil {
			return nil, fmt.Errorf("sentinel: solve turnstile: %w", err)
		}
		tokens.Turnstile = t
	}
	if ch.SO.Required && !c.Cfg.SkipSO {
		soToken, err := c.solveSO(requirements, ch)
		if err == nil {
			tokens.SO = soToken
		}
		// so 解不出来时**不阻断流程**:抓包显示 password_verify 这类步骤
		// 本来就不带 so 头,服务端是能接受的。
	}
	return tokens, nil
}

// proofConfig 构造本次 sentinel 用的 25 字段上下文。
func (c *Client) proofConfig(pageOpen time.Time) *prooftoken.Config {
	opened := time.Since(pageOpen).Seconds()
	if opened < 0 {
		opened = 0
	}
	return &prooftoken.Config{
		DeviceID:           c.Cfg.DeviceID,
		SessionID:          c.SessionID,
		UserAgent:          c.Cfg.UserAgent,
		Language:           c.Cfg.Language,
		Languages:          c.Cfg.Languages,
		Timezone:           c.Cfg.Timezone,
		ScreenWidth:        c.Cfg.ScreenWidth,
		ScreenHeight:       c.Cfg.ScreenHeight,
		HardwareConcurrency: c.Cfg.HardwareConcurrency,
		SentinelSV:         c.Cfg.SentinelSV,
		NullBuildID:        c.Cfg.NullBuildID,
		SearchKeys:         "auth_page",
		PageOpenedSeconds:  opened,
	}
}

// reqHeaders 是 sentinel/req 的请求头。
// content-type 必须是 text/plain;charset=UTF-8,不是 application/json。
func (c *Client) reqHeaders() httpclient.AuroraHeaders {
	h := httpclient.AuroraHeaders{
		"accept":                "*/*",
		"content-type":          "text/plain;charset=UTF-8",
		"origin":                "https://sentinel.openai.com",
		"referer":               c.FrameURL,
		"user-agent":            c.Cfg.UserAgent,
		"sec-ch-ua-mobile":      "?0",
		"sec-ch-ua-platform":    "Windows",
	}
	return h
}

// solveSO 跑 collector + snapshot,产出 so 值。
func (c *Client) solveSO(requirements string, ch *Challenge) (string, error) {
	session := so.NewSession(requirements, ch.SO.CollectorDX)
	done := session.Start()
	select {
	case <-done:
	case <-time.After(c.Cfg.SOBudget):
		return "", fmt.Errorf("sentinel: so collector exceeded budget %v", c.Cfg.SOBudget)
	}
	return session.Snapshot(ch.SO.SnapshotDX)
}

// truncate 截断长字符串,用于错误信息。
func truncate(b []byte, n int) string {
	if len(b) <= n {
		return string(b)
	}
	return string(b[:n]) + "..."
}
```

再在 `internal/sentinel/sentinel.go` 末尾追加 UUID 生成与 `newUUID`：

```go
// newUUID 生成 v4 UUID。
func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
```

并在 import 里加 `"crypto/rand"`。

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./internal/sentinel/ -v`
Expected: PASS，7 个测试全绿

- [ ] **Step 5: 提交**

```bash
git add internal/sentinel/
git commit -m "feat(sentinel): add sentinel/req client and challenge solving"
```

---

### Task 6: `internal/auth` —— 客户端骨架

**Files:**
- Modify: `internal/httpclient/Iaurorahttpclient.go`（接口加 `SetFollowRedirect`）
- Modify: `internal/httpclient/bogdanfinn/tls_client.go`（实现 `SetFollowRedirect`）
- Create: `internal/auth/auth.go`
- Test: `internal/auth/auth_test.go`

**Interfaces:**
- Consumes: `sentinel.Client`、`pkce.Pair`、`httpclient.AuroraHttpClient`、`browserfp`
- Produces:
  - `const Base`、`const PlatformBase`、`const ClientID`、`const Audience`、`const RedirectURI`、`const Scope`、`const Auth0Client`
  - flow 常量 `FlowAuthorizeContinue` / `FlowEmailOTPValidate` / `FlowUsernamePasswordCreate` / `FlowOAuthCreateAccount` / `FlowPasswordVerify`
  - `type Config struct{...}`
  - `type Client struct{...}`
  - `func NewClient(cfg Config) (*Client, error)`
  - `type StepResponse struct{...}` 与 `StepResponse.Code()`
  - `type TokenResponse struct{...}`

**关键点（抓包报告 §2/§7）**：

- `GET /api/accounts/authorize` 返回 **302**，`Location` 里带 `auth_page` —— 必须**不跟随重定向**才能读到它，所以要加 `SetFollowRedirect(false)`。
- 每个账号请求都要带 `openai-auth-page`（当前页的 auth_page）、`openai-sentinel-token`、以及（该步 sentinel 响应带 so 时）`openai-sentinel-so-token`。
- `x-access-flow-invocation-id` **每步换一个 UUID**；`x-openai-document-navigation-id` **每次页面加载固定**。

- [ ] **Step 1: 改 httpclient 接口**

把 `internal/httpclient/Iaurorahttpclient.go` 的接口改成：

```go
type AuroraHttpClient interface {
	Request(method HttpMethod, url string, headers AuroraHeaders, cookies []*http.Cookie, body io.Reader) (*http.Response, error)
	SetProxy(url string) error
	SetCookies(rawUrl string, cookies []*http.Cookie)
	GetCookies(rawUrl string) []*http.Cookie
	// SetFollowRedirect 控制是否自动跟随 3xx。auth.openai.com 的 authorize
	// 端点必须读到 302 的 Location(里面是 auth_page),所以要能关掉。
	SetFollowRedirect(follow bool)
}
```

在 `internal/httpclient/bogdanfinn/tls_client.go` 末尾追加：

```go
// SetFollowRedirect 控制是否自动跟随 3xx。
func (t *TlsClient) SetFollowRedirect(follow bool) {
	t.Client.SetFollowRedirect(follow)
}
```

- [ ] **Step 2: 写失败测试**

创建 `internal/auth/auth_test.go`：

```go
package auth

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// newTestClient 造一个指向假服务器的 auth.Client。
func newTestClient(t *testing.T, srv *httptest.Server) *Client {
	t.Helper()
	c, err := NewClient(Config{
		Email:      "user@example.com",
		Proxy:      "",
		UserAgent:  "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/146.0.0.0 Safari/537.36",
		Language:   "zh-CN",
		Languages:  "zh-CN,zh",
		Timezone:   "Asia/Shanghai",
		SentinelSV: "20260810913b",
	})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	c.BaseURL = srv.URL
	c.PlatformURL = srv.URL
	c.Sentinel.ReqURL = srv.URL + "/backend-api/sentinel/req"
	return c
}

// TestClient_AuthorizeReadsAuthPage 302 的 Location 里带 auth_page,
// 必须不跟随重定向才能拿到。
func TestClient_AuthorizeReadsAuthPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/accounts/authorize" {
			w.Header().Set("Location", "/log-in-or-create-account?auth_page=ABC123")
			w.WriteHeader(http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	page, err := c.Authorize()
	if err != nil {
		t.Fatalf("Authorize() error = %v", err)
	}
	if page != "ABC123" {
		t.Fatalf("auth page = %q, want ABC123", page)
	}
}

// TestClient_StepHeaders 三件套头 + 每步换新的 invocation id。
func TestClient_StepHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"token":"sentinel-token","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":false}}`)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	c.AuthPage = "PAGE1"

	h1, err := c.stepHeaders("authorize_continue")
	if err != nil {
		t.Fatalf("stepHeaders() error = %v", err)
	}
	if h1["openai-auth-page"] != "PAGE1" {
		t.Fatalf("openai-auth-page = %q", h1["openai-auth-page"])
	}
	if !strings.Contains(h1["openai-sentinel-token"], `"flow":"authorize_continue"`) {
		t.Fatalf("sentinel token header wrong: %q", h1["openai-sentinel-token"])
	}
	if _, ok := h1["openai-sentinel-so-token"]; ok {
		t.Fatal("so header must be absent when sentinel response has no so challenge")
	}
	if h1["x-access-flow-invocation-id"] == "" {
		t.Fatal("missing x-access-flow-invocation-id")
	}

	h2, err := c.stepHeaders("authorize_continue")
	if err != nil {
		t.Fatalf("stepHeaders() error = %v", err)
	}
	if h1["x-access-flow-invocation-id"] == h2["x-access-flow-invocation-id"] {
		t.Fatal("x-access-flow-invocation-id must change per step")
	}
	if h1["x-openai-document-navigation-id"] != h2["x-openai-document-navigation-id"] {
		t.Fatal("x-openai-document-navigation-id must stay stable per page load")
	}
}

// TestStepResponse_Code 从 continue_url 里取 code=ac.1.… 。
func TestStepResponse_Code(t *testing.T) {
	r := &StepResponse{ContinueURL: "https://platform.openai.com/auth/callback?code=ac.1.AABn5VAtns_xyz&scope=openid&state=st"}
	if got := r.Code(); got != "ac.1.AABn5VAtns_xyz" {
		t.Fatalf("Code() = %q", got)
	}
	empty := &StepResponse{}
	if got := empty.Code(); got != "" {
		t.Fatalf("Code() on empty = %q, want empty", got)
	}
}

// TestParseTokenResponse 解析 oauth/token 的响应。
func TestParseTokenResponse(t *testing.T) {
	raw := []byte(`{"access_token":"AT","refresh_token":"RT","id_token":"IT","expires_in":3600}`)
	tok, err := parseTokenResponse(raw)
	if err != nil {
		t.Fatalf("parseTokenResponse() error = %v", err)
	}
	if tok.AccessToken != "AT" || tok.RefreshToken != "RT" || tok.IDToken != "IT" || tok.ExpiresIn != 3600 {
		t.Fatalf("token response wrong: %#v", tok)
	}
}
```

- [ ] **Step 3: 跑测试确认失败**

Run: `go test ./internal/auth/ -v`
Expected: FAIL —— `undefined: NewClient`、`undefined: Config`、`undefined: Client`

- [ ] **Step 4: 写 `internal/auth/auth.go`**

```go
// Package auth 编排 auth.openai.com 的登录与注册端点。
//
// 抓包报告: docs/capture/2026-11-30-auth-openai-registration-flow.md
// 每个账号端点之前都要先跑一次 sentinel/req(sentinel.Client.Prepare),
// 拿到 openai-sentinel-token (+ 可选 openai-sentinel-so-token) 两个头。
package auth

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/httpclient"
	"gptrgtry/internal/httpclient/bogdanfinn"
	"gptrgtry/internal/pkce"
	"gptrgtry/internal/sentinel"
)

// auth.openai.com 的常量(抓包报告 §1)。
const (
	// Base 是 auth 域根地址。
	Base = "https://auth.openai.com"
	// PlatformBase 是 platform 域根地址。
	PlatformBase = "https://platform.openai.com"
	// ClientID 是 OpenAI Platform 的 OAuth client id。
	ClientID = "app_2SKx67EdpoN0G6j64rFvigXD"
	// Audience 是 OAuth audience。
	Audience = "https://api.openai.com/v1"
	// RedirectURI 是 OAuth 回调地址。
	RedirectURI = "https://platform.openai.com/auth/callback"
	// Scope 是申请的 scope。
	Scope = "openid profile email offline_access"
	// Auth0Client 是 auth0 client 标识。
	Auth0Client = "eyJuYW1lIjoiYXV0aDAtc3BhLWpzIiwidmVyc2lvbiI6IjEuMjEuMCJ9"
)

// 每一步对应的 sentinel flow(抓包报告 §7.5)。
const (
	// FlowAuthorizeContinue 用于 authorize/continue 与 passwordless/send-otp。
	FlowAuthorizeContinue = "authorize_continue"
	// FlowEmailOTPValidate 用于 email-otp/validate。
	FlowEmailOTPValidate = "email_otp_validate"
	// FlowUsernamePasswordCreate 用于 user/register(注册时设密码)。
	FlowUsernamePasswordCreate = "username_password_create"
	// FlowOAuthCreateAccount 用于 create_account。
	FlowOAuthCreateAccount = "oauth_create_account"
	// FlowPasswordVerify 用于 password/verify(登录时校验密码)。
	FlowPasswordVerify = "password_verify"
)

// Config 是 auth 客户端的配置。
type Config struct {
	// Email 是要注册/登录的邮箱。
	Email string
	// Password 是密码(注册设密码 / 登录校验密码时用)。
	Password string
	// Proxy 是 HTTP 代理,例如 http://127.0.0.1:7890。空表示直连。
	Proxy string
	// UserAgent 是浏览器 UA。
	UserAgent string
	// Language / Languages 是 navigator.language / navigator.languages。
	Language  string
	Languages string
	// Timezone 是 IANA 时区名。
	Timezone string
	// DeviceID 是设备 id,空则自动生成。
	DeviceID string
	// SentinelSV 是 sentinel SDK 版本,空则用当期版本。
	SentinelSV string
	// SkipSO 为 true 时不发 so 头。
	SkipSO bool
}

// Client 是 auth.openai.com 的客户端。
type Client struct {
	// HTTP 是底层 TLS 指纹客户端。
	HTTP httpclient.AuroraHttpClient
	// Cfg 是配置。
	Cfg Config
	// BaseURL / PlatformURL 是服务地址,测试时可改写。
	BaseURL     string
	PlatformURL string
	// Sentinel 是 sentinel 客户端。
	Sentinel *sentinel.Client
	// PKCE 是本次流程用的 PKCE 对。
	PKCE *pkce.Pair
	// AuthPage 是当前页面的 auth_page 值。
	AuthPage string
	// DocNavigationID 是本次页面加载的固定导航 id。
	DocNavigationID string
	// PageOpen 是当前页面加载时刻。
	PageOpen time.Time
}

// NewClient 构造 auth 客户端。
func NewClient(cfg Config) (*Client, error) {
	browserfp.Init()
	if cfg.DeviceID == "" {
		cfg.DeviceID = newUUID()
	}
	if cfg.UserAgent == "" {
		cfg.UserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/146.0.0.0 Safari/537.36"
	}
	if cfg.Language == "" {
		cfg.Language = "zh-CN"
	}
	if cfg.Languages == "" {
		cfg.Languages = cfg.Language + "," + strings.Split(cfg.Language, "-")[0]
	}
	if cfg.Timezone == "" {
		cfg.Timezone = "Asia/Shanghai"
	}

	httpClient := bogdanfinn.NewStdClient()
	if cfg.Proxy != "" {
		if err := httpClient.SetProxy(cfg.Proxy); err != nil {
			return nil, fmt.Errorf("auth: set proxy: %w", err)
		}
	}

	pair, err := pkce.New()
	if err != nil {
		return nil, fmt.Errorf("auth: pkce: %w", err)
	}

	fp := browserfp.Get()
	c := &Client{
		HTTP:            httpClient,
		Cfg:             cfg,
		BaseURL:         Base,
		PlatformURL:     PlatformBase,
		PKCE:            pair,
		DocNavigationID: newUUID(),
		PageOpen:        time.Now(),
	}
	c.Sentinel = sentinel.NewClient(httpClient, sentinel.Config{
		DeviceID:            cfg.DeviceID,
		UserAgent:           cfg.UserAgent,
		Language:            cfg.Language,
		Languages:           cfg.Languages,
		Timezone:            cfg.Timezone,
		ScreenWidth:         fp.ScreenWidth,
		ScreenHeight:        fp.ScreenHeight,
		HardwareConcurrency: fp.HardwareConcurrency,
		SentinelSV:          cfg.SentinelSV,
		NullBuildID:         true,
		SkipSO:              cfg.SkipSO,
	})
	c.setDeviceCookie()
	return c, nil
}

// setDeviceCookie 设置 oai-did cookie(Domain=.openai.com),
// auth.openai.com 与 sentinel.openai.com 都要带它(抓包实测)。
func (c *Client) setDeviceCookie() {
	if c.HTTP == nil {
		return
	}
	c.HTTP.SetCookies(Base, []*http.Cookie{{
		Name:   "oai-did",
		Value:  c.Cfg.DeviceID,
		Path:   "/",
		Domain: ".openai.com",
	}})
}

// AuthorizeURL 拼 authorize 请求的 URL。
func (c *Client) AuthorizeURL() string {
	q := url.Values{}
	q.Set("issuer", Base)
	q.Set("client_id", ClientID)
	q.Set("audience", Audience)
	q.Set("redirect_uri", RedirectURI)
	q.Set("device_id", c.Cfg.DeviceID)
	q.Set("screen_hint", "login_or_signup")
	q.Set("max_age", "0")
	q.Set("scope", Scope)
	q.Set("response_type", "code")
	q.Set("response_mode", "query")
	q.Set("state", newUUID())
	q.Set("nonce", newUUID())
	q.Set("code_challenge", c.PKCE.Challenge)
	q.Set("code_challenge_method", c.PKCE.Method)
	q.Set("auth0Client", Auth0Client)
	return c.BaseURL + "/api/accounts/authorize?" + q.Encode()
}

// Authorize 发 authorize 请求,从 302 的 Location 里取 auth_page。
//
// 必须临时关掉自动跟随重定向(httpclient.AuroraHttpClient.SetFollowRedirect),
// 否则 302 的 Location 会被跟掉,拿不到 auth_page。
func (c *Client) Authorize() (string, error) {
	c.HTTP.SetFollowRedirect(false)
	defer c.HTTP.SetFollowRedirect(true)

	headers := httpclient.AuroraHeaders{
		"user-agent": c.Cfg.UserAgent,
		"accept":     "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
	}
	resp, err := c.HTTP.Request(httpclient.GET, c.AuthorizeURL(), headers, nil, nil)
	if err != nil {
		return "", fmt.Errorf("auth: authorize: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		return "", fmt.Errorf("auth: authorize status %d", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	u, err := url.Parse(loc)
	if err != nil {
		return "", fmt.Errorf("auth: parse location: %w", err)
	}
	page := u.Query().Get("auth_page")
	if page == "" {
		return "", fmt.Errorf("auth: authorize redirect has no auth_page: %q", loc)
	}
	c.AuthPage = page
	return page, nil
}

// stepHeaders 组装一个账号端点请求的头。
//
// flow 必须是该端点对应的 sentinel flow(见本包的 flow 常量)。
func (c *Client) stepHeaders(flow string) (httpclient.AuroraHeaders, error) {
	tokens, err := c.Sentinel.Prepare(context.Background(), flow, c.PageOpen)
	if err != nil {
		return nil, err
	}
	h := httpclient.AuroraHeaders{
		"accept":                        "application/json",
		"content-type":                  "application/json",
		"origin":                        "https://auth.openai.com",
		"referer":                       "https://auth.openai.com/",
		"user-agent":                    c.Cfg.UserAgent,
		"x-access-flow-invocation-id":   newUUID(),
		"x-openai-document-navigation-id": c.DocNavigationID,
		"openai-sentinel-token":         tokens.SentinelTokenHeader(),
	}
	if c.AuthPage != "" {
		h["openai-auth-page"] = c.AuthPage
	}
	if tokens.SO != "" {
		h["openai-sentinel-so-token"] = tokens.SOTokenHeader()
	}
	return h, nil
}

// StepResponse 是一个账号端点的响应。
type StepResponse struct {
	// ContinueURL 是下一步要去的地址。
	ContinueURL string `json:"continue_url"`
	// Method 是 continue_url 的方法。
	Method string `json:"method"`
	// Page 是页面类型描述。
	Page struct {
		Type              string         `json:"type"`
		BackstackBehavior string         `json:"backstack_behavior"`
		Payload           map[string]any `json:"payload"`
	} `json:"page"`
	// Session 是 oai-client-auth-session。
	Session map[string]any `json:"oai-client-auth-session"`
	// Raw 是原始响应体。
	Raw []byte `json:"-"`
}

// PageType 返回 page.type。
func (r *StepResponse) PageType() string { return r.Page.Type }

// PayloadString 从 page.payload 里取一个字符串字段。
func (r *StepResponse) PayloadString(key string) string {
	if r == nil || r.Page.Payload == nil {
		return ""
	}
	if v, ok := r.Page.Payload[key].(string); ok {
		return v
	}
	return ""
}

// Code 从 continue_url 里取 OAuth code(ac.1.…)。
func (r *StepResponse) Code() string {
	if r == nil || r.ContinueURL == "" {
		return ""
	}
	u, err := url.Parse(r.ContinueURL)
	if err != nil {
		return ""
	}
	return u.Query().Get("code")
}

// TokenResponse 是 oauth/token 的响应。
type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	Scope        string `json:"scope"`
}

// parseTokenResponse 解析 oauth/token 的响应体。
func parseTokenResponse(raw []byte) (*TokenResponse, error) {
	var t TokenResponse
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("auth: parse token response: %w", err)
	}
	if t.AccessToken == "" {
		return nil, fmt.Errorf("auth: token response has no access_token: %s", string(raw))
	}
	return &t, nil
}

// newUUID 生成 v4 UUID。
func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
```

> `net/http` 的 import 要保留（用 `http.StatusFound` 与 `http.Cookie`）。
> `httpclient.AuroraHttpClient` 只有 `Request`（返回 `*http.Response`），没有 `Do` —— 
> `Request` 返回的响应带 `Header` 与 `StatusCode`，足够读 302 的 Location。

- [ ] **Step 5: 跑测试确认通过**

Run: `go test ./internal/auth/ -v`
Expected: PASS，4 个测试全绿。同时 `go build ./...` 必须通过（`bogdanfinn.TlsClient` 已实现新接口方法）。

- [ ] **Step 6: 提交**

```bash
git add internal/httpclient/ internal/auth/
git commit -m "feat(auth): add auth.openai.com client skeleton with sentinel headers"
```

---

### Task 7: `internal/auth` —— 账号端点

**Files:**
- Create: `internal/auth/endpoints.go`
- Modify: `internal/auth/auth_test.go`（追加用例）

**Interfaces:**
- Consumes: `Client.stepHeaders`、`Client.AuthPage`
- Produces:
  - `func (c *Client) SessionDump() (*SessionDump, error)`
  - `func (c *Client) Continue(email string) (*StepResponse, error)`
  - `func (c *Client) SendPasswordlessOTP() (*StepResponse, error)`
  - `func (c *Client) ResendOTP() error`
  - `func (c *Client) ValidateOTP(code string) (*StepResponse, error)`
  - `func (c *Client) RegisterPassword(email, password string) (*StepResponse, error)`
  - `func (c *Client) SendSignupOTP() (*StepResponse, error)`
  - `func (c *Client) CreateAccount(name, birthdate string) (*StepResponse, error)`
  - `func (c *Client) VerifyPassword(password string) (*StepResponse, error)`
  - `func (c *Client) ExchangeToken(code string) (*TokenResponse, error)`
  - `type SessionDump struct{...}`

**端点与载荷（全部来自抓包报告 §2/§6/§7）**：

| 方法 | 端点 | body | flow | so |
|---|---|---|---|---|
| `Continue` | `POST /api/accounts/authorize/continue` | `{"username":{"value":"<email>","kind":"email"},"screen_hint":"login_or_signup"}` | `authorize_continue` | ✅ |
| `SendPasswordlessOTP` | `POST /api/accounts/passwordless/send-otp` | 空 | `authorize_continue` | ✅ |
| `ResendOTP` | `POST /api/accounts/email-otp/resend` | 空 | —（不带 sentinel 头） | ❌ |
| `ValidateOTP` | `POST /api/accounts/email-otp/validate` | `{"code":"123456"}` | `email_otp_validate` | ✅ |
| `RegisterPassword` | `POST /api/accounts/user/register` | `{"password":"…","username":"<email>"}` | `username_password_create` | ❌ |
| `SendSignupOTP` | `GET /api/accounts/email-otp/send` | — | — | — |
| `CreateAccount` | `POST /api/accounts/create_account` | `{"name":"…","birthdate":"YYYY-MM-DD"}` | `oauth_create_account` | ✅ |
| `VerifyPassword` | `POST /api/accounts/password/verify` | `{"password":"…"}` | `password_verify` | ❌ |
| `ExchangeToken` | `POST /api/accounts/oauth/token` | `{"client_id","code_verifier","grant_type":"authorization_code","code","redirect_uri"}` | — | — |

`ExchangeToken` 的额外要求（抓包报告 §6.3）：**必须同源**（`Origin: https://auth.openai.com`）+ 带会话 cookie；`code` 一次性，失败即 `invalid_grant`。

- [ ] **Step 1: 写失败测试**

在 `internal/auth/auth_test.go` 末尾追加：

```go
// TestClient_ContinueRequestShape 验证 authorize/continue 的 URL/body/头。
func TestClient_ContinueRequestShape(t *testing.T) {
	var gotPath, gotBody, gotAuthPage, gotFlow string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/backend-api/sentinel/req") {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"token":"sentinel-token","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":false}}`)
			return
		}
		gotPath = r.URL.Path
		gotAuthPage = r.Header.Get("openai-auth-page")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		var m map[string]any
		json.Unmarshal(raw, &m)
		if st, ok := m["openai-sentinel-token"].(string); ok {
			var h map[string]string
			json.Unmarshal([]byte(st), &h)
			gotFlow = h["flow"]
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"continue_url":"https://platform.openai.com/auth/callback?code=ac.1.X","method":"GET","page":{"type":"email_otp_verification","payload":{"email_verification_mode":"passwordless_signup"}}}`)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	c.AuthPage = "PAGE1"
	resp, err := c.Continue("user@example.com")
	if err != nil {
		t.Fatalf("Continue() error = %v", err)
	}
	if gotPath != "/api/accounts/authorize/continue" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuthPage != "PAGE1" {
		t.Fatalf("openai-auth-page = %q", gotAuthPage)
	}
	if gotFlow != "authorize_continue" {
		t.Fatalf("flow = %q", gotFlow)
	}
	if !strings.Contains(gotBody, `"kind":"email"`) || !strings.Contains(gotBody, `"value":"user@example.com"`) {
		t.Fatalf("body wrong: %q", gotBody)
	}
	if resp.PageType() != "email_otp_verification" {
		t.Fatalf("page type = %q", resp.PageType())
	}
	if resp.PayloadString("email_verification_mode") != "passwordless_signup" {
		t.Fatalf("payload wrong: %#v", resp.Page.Payload)
	}
	if resp.Code() != "ac.1.X" {
		t.Fatalf("code = %q", resp.Code())
	}
}

// TestClient_VerifyPasswordRequestShape 验证 password/verify 的 body 与 flow。
func TestClient_VerifyPasswordRequestShape(t *testing.T) {
	var gotBody, gotFlow string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/backend-api/sentinel/req") {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"token":"sentinel-token","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":false}}`)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		var m map[string]any
		json.Unmarshal(raw, &m)
		if st, ok := m["openai-sentinel-token"].(string); ok {
			var h map[string]string
			json.Unmarshal([]byte(st), &h)
			gotFlow = h["flow"]
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"continue_url":"https://platform.openai.com/auth/callback?code=ac.1.Y","method":"GET","page":{"type":"external_url"}}`)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	c.AuthPage = "PAGE2"
	resp, err := c.VerifyPassword("secret-pass")
	if err != nil {
		t.Fatalf("VerifyPassword() error = %v", err)
	}
	if gotBody != `{"password":"secret-pass"}` {
		t.Fatalf("body = %q", gotBody)
	}
	if gotFlow != "password_verify" {
		t.Fatalf("flow = %q", gotFlow)
	}
	if resp.Code() != "ac.1.Y" {
		t.Fatalf("code = %q", resp.Code())
	}
}

// TestClient_ResendOTPSendsNoSentinelHeader resend 不带任何 sentinel 头。
func TestClient_ResendOTPSendsNoSentinelHeader(t *testing.T) {
	var gotPath string
	var gotSentinel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotSentinel = r.Header.Get("openai-sentinel-token")
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"success":true}`)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	c.AuthPage = "PAGE3"
	if err := c.ResendOTP(); err != nil {
		t.Fatalf("ResendOTP() error = %v", err)
	}
	if gotPath != "/api/accounts/email-otp/resend" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotSentinel != "" {
		t.Fatalf("resend must not carry sentinel header, got %q", gotSentinel)
	}
}

// TestClient_ExchangeTokenSameOrigin oauth/token 必须同源且带 PKCE。
func TestClient_ExchangeTokenSameOrigin(t *testing.T) {
	var gotBody, gotOrigin string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotOrigin = r.Header.Get("Origin")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"access_token":"AT","refresh_token":"RT","id_token":"IT","expires_in":3600}`)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	tok, err := c.ExchangeToken("ac.1.Z")
	if err != nil {
		t.Fatalf("ExchangeToken() error = %v", err)
	}
	if tok.AccessToken != "AT" {
		t.Fatalf("access token = %q", tok.AccessToken)
	}
	if gotOrigin != "https://auth.openai.com" {
		t.Fatalf("origin = %q, want https://auth.openai.com", gotOrigin)
	}
	for _, want := range []string{`"client_id":"app_2SKx67EdpoN0G6j64rFvigXD"`, `"grant_type":"authorization_code"`, `"code":"ac.1.Z"`, `"code_verifier"`} {
		if !strings.Contains(gotBody, want) {
			t.Fatalf("body missing %s: %q", want, gotBody)
		}
	}
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/auth/ -v`
Expected: FAIL —— `undefined: (*Client).Continue` 等

- [ ] **Step 3: 写 `internal/auth/endpoints.go`**

```go
package auth

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"gptrgtry/internal/httpclient"
)

// SessionDump 是 client_auth_session_dump 的响应。
type SessionDump struct {
	SessionID         string `json:"session_id"`
	CountryCodeHint   string `json:"country_code_hint"`
	OpenAIClientID    string `json:"openai_client_id"`
	DestinationApp    string `json:"destination_app_name"`
	RequestedScopes   []string `json:"requested_oauth_scopes"`
	ClientAuthSession struct {
		SessionID   string `json:"session_id"`
		SigningID   string `json:"auth_session_logging_id"`
		CountryHint string `json:"country_code_hint"`
	} `json:"client_auth_session"`
}

// postJSON 发一个 JSON POST,带 stepHeaders(flow) 组装的头。
func (c *Client) postJSON(path, flow string, payload any) (*StepResponse, error) {
	headers, err := c.stepHeaders(flow)
	if err != nil {
		return nil, err
	}
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("auth: marshal payload: %w", err)
		}
		body = bytes.NewReader(raw)
	}
	resp, err := c.HTTP.Request(httpclient.POST, c.BaseURL+path, headers, nil, body)
	if err != nil {
		return nil, fmt.Errorf("auth: post %s: %w", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("auth: read %s: %w", path, err)
	}
	return c.parseStep(path, resp.StatusCode, raw)
}

// parseStep 解析账号端点的响应,并在出错时把服务端错误原样带出来。
func (c *Client) parseStep(path string, status int, raw []byte) (*StepResponse, error) {
	if status != http.StatusOK {
		return nil, fmt.Errorf("auth: %s status %d: %s", path, status, string(raw))
	}
	var step StepResponse
	if err := json.Unmarshal(raw, &step); err != nil {
		return nil, fmt.Errorf("auth: parse %s: %w", path, err)
	}
	step.Raw = raw
	c.trackAuthPage(step.ContinueURL)
	return &step, nil
}

// trackAuthPage 从 continue_url 里更新当前 auth_page。
func (c *Client) trackAuthPage(continueURL string) {
	if continueURL == "" {
		return
	}
	u, err := url.Parse(continueURL)
	if err != nil {
		return
	}
	if p := u.Query().Get("auth_page"); p != "" {
		c.AuthPage = p
	}
}

// SessionDump 取会话信息(session_id / country_code_hint)。
func (c *Client) SessionDump() (*SessionDump, error) {
	headers := httpclient.AuroraHeaders{
		"accept":     "application/json",
		"user-agent": c.Cfg.UserAgent,
		"referer":    "https://auth.openai.com/",
	}
	resp, err := c.HTTP.Request(httpclient.GET, c.BaseURL+"/api/accounts/client_auth_session_dump", headers, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("auth: session dump: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("auth: read session dump: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("auth: session dump status %d: %s", resp.StatusCode, string(raw))
	}
	var dump struct {
		ClientAuthSession SessionDump `json:"client_auth_session"`
		SessionID         string      `json:"session_id"`
	}
	if err := json.Unmarshal(raw, &dump); err != nil {
		return nil, fmt.Errorf("auth: parse session dump: %w", err)
	}
	out := dump.ClientAuthSession
	if out.SessionID == "" {
		out.SessionID = dump.SessionID
	}
	return &out, nil
}

// Continue 提交邮箱。服务端按账号是否存在返回不同的 page.type:
//   - email_otp_verification → 新账号(注册),验证码已发出
//   - login_password         → 账号已存在(登录)
func (c *Client) Continue(email string) (*StepResponse, error) {
	return c.postJSON("/api/accounts/authorize/continue", FlowAuthorizeContinue, map[string]any{
		"username":    map[string]string{"value": email, "kind": "email"},
		"screen_hint": "login_or_signup",
	})
}

// SendPasswordlessOTP 触发无密码登录的发码(空 body)。
func (c *Client) SendPasswordlessOTP() (*StepResponse, error) {
	return c.postJSON("/api/accounts/passwordless/send-otp", FlowAuthorizeContinue, nil)
}

// ResendOTP 重新发码(空 body,且不带任何 sentinel 头)。
func (c *Client) ResendOTP() error {
	headers := httpclient.AuroraHeaders{
		"accept":       "application/json",
		"content-type": "application/json",
		"origin":       "https://auth.openai.com",
		"referer":      "https://auth.openai.com/",
		"user-agent":   c.Cfg.UserAgent,
	}
	if c.AuthPage != "" {
		headers["openai-auth-page"] = c.AuthPage
	}
	resp, err := c.HTTP.Request(httpclient.POST, c.BaseURL+"/api/accounts/email-otp/resend", headers, nil, nil)
	if err != nil {
		return fmt.Errorf("auth: resend otp: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("auth: resend otp status %d: %s", resp.StatusCode, string(raw))
	}
	return nil
}

// ValidateOTP 提交邮箱验证码。
func (c *Client) ValidateOTP(code string) (*StepResponse, error) {
	return c.postJSON("/api/accounts/email-otp/validate", FlowEmailOTPValidate, map[string]string{"code": code})
}

// RegisterPassword 注册时设置密码。
func (c *Client) RegisterPassword(email, password string) (*StepResponse, error) {
	return c.postJSON("/api/accounts/user/register", FlowUsernamePasswordCreate, map[string]string{
		"password": password,
		"username": email,
	})
}

// SendSignupOTP 触发注册流程的发码(GET /api/accounts/email-otp/send)。
// 抓包显示它返回 302 跳回 email-verification 页;这里不跟随重定向。
func (c *Client) SendSignupOTP() (*StepResponse, error) {
	c.HTTP.SetFollowRedirect(false)
	defer c.HTTP.SetFollowRedirect(true)

	headers := httpclient.AuroraHeaders{
		"accept":     "application/json",
		"user-agent": c.Cfg.UserAgent,
		"referer":    "https://auth.openai.com/",
	}
	if c.AuthPage != "" {
		headers["openai-auth-page"] = c.AuthPage
	}
	resp, err := c.HTTP.Request(httpclient.GET, c.BaseURL+"/api/accounts/email-otp/send", headers, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("auth: send signup otp: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	step := &StepResponse{Raw: raw}
	if loc := resp.Header.Get("Location"); loc != "" {
		step.ContinueURL = loc
		c.trackAuthPage(loc)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusFound {
		return nil, fmt.Errorf("auth: send signup otp status %d: %s", resp.StatusCode, string(raw))
	}
	return step, nil
}

// CreateAccount 建号,成功后 continue_url 里带 OAuth code。
func (c *Client) CreateAccount(name, birthdate string) (*StepResponse, error) {
	return c.postJSON("/api/accounts/create_account", FlowOAuthCreateAccount, map[string]string{
		"name":      name,
		"birthdate": birthdate,
	})
}

// VerifyPassword 登录时校验密码。
func (c *Client) VerifyPassword(password string) (*StepResponse, error) {
	return c.postJSON("/api/accounts/password/verify", FlowPasswordVerify, map[string]string{"password": password})
}

// ExchangeToken 用 code + PKCE verifier 换 token。
//
// 必须同源(Origin: https://auth.openai.com)并带会话 cookie,
// 且 code 是一次性的 —— 失败后不能重试。
func (c *Client) ExchangeToken(code string) (*TokenResponse, error) {
	payload := map[string]string{
		"client_id":     ClientID,
		"code_verifier": c.PKCE.Verifier,
		"grant_type":    "authorization_code",
		"code":          code,
		"redirect_uri":  RedirectURI,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("auth: marshal token request: %w", err)
	}
	headers := httpclient.AuroraHeaders{
		"accept":       "application/json",
		"content-type": "application/json",
		"origin":       "https://auth.openai.com",
		"referer":      "https://auth.openai.com/",
		"user-agent":   c.Cfg.UserAgent,
	}
	resp, err := c.HTTP.Request(httpclient.POST, c.BaseURL+"/api/accounts/oauth/token", headers, nil, bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("auth: exchange token: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("auth: read token response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("auth: exchange token status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return parseTokenResponse(body)
}
```

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./internal/auth/ -v`
Expected: PASS，8 个测试全绿

- [ ] **Step 5: 提交**

```bash
git add internal/auth/
git commit -m "feat(auth): add account endpoints (continue/otp/register/create/password/token)"
```

---

### Task 8: `internal/register` —— 注册状态机

**Files:**
- Create: `internal/register/register.go`
- Test: `internal/register/register_test.go`

**Interfaces:**
- Consumes: `auth.Client` 及 Task 7 的端点方法
- Produces:
  - `type Config struct{...}`
  - `type Stage int` 与常量 `StageNeedOTP` / `StageDone`
  - `type State struct{...}`
  - `func Start(cfg Config) (*State, error)`
  - `func (s *State) Stage() Stage`
  - `func (s *State) SubmitOTP(code string) (*State, error)`
  - `func (s *State) Tokens() *auth.TokenResponse`

**流程**：

```
Start:
  authorize            → auth_page
  session dump         → session_id
  continue(email)      → page.type
      "email_otp_verification" → 账号不存在,验证码已发 → StageNeedOTP
      "login_password"         → 账号已存在 → 返回错误
  (若 cfg.Password != "" —— password 路径)
      register_password(email, password) → continue_url=/api/accounts/email-otp/send
      send_signup_otp()                  → 发码 → StageNeedOTP

SubmitOTP(code):
  validate_otp(code)  → page.type="about_you"
  create_account(name, birthdate) → page.type="external_url", continue_url 带 code
  exchange_token(code) → access/refresh/id_token → StageDone
```

- [ ] **Step 1: 写失败测试**

创建 `internal/register/register_test.go`：

```go
package register

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeServer 模拟 auth.openai.com 的注册流程。
func fakeServer(t *testing.T, calls *[]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		*calls = append(*calls, path)
		switch {
		case path == "/api/accounts/authorize":
			w.Header().Set("Location", "/log-in-or-create-account?auth_page=AP")
			w.WriteHeader(http.StatusFound)
		case strings.HasSuffix(path, "/backend-api/sentinel/req"):
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"token":"sentinel-token","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":false}}`)
		case path == "/api/accounts/client_auth_session_dump":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"session_id":"authsess_x","client_auth_session":{"session_id":"authsess_x"}}`)
		case path == "/api/accounts/authorize/continue":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"continue_url":"https://auth.openai.com/email-verification?auth_page=BQ","method":"GET","page":{"type":"email_otp_verification","payload":{"email_verification_mode":"passwordless_signup"}}}`)
		case path == "/api/accounts/email-otp/validate":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"continue_url":"https://auth.openai.com/about-you?auth_page=CR","method":"GET","page":{"type":"about_you"}}`)
		case path == "/api/accounts/create_account":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"continue_url":"https://platform.openai.com/auth/callback?code=ac.1.CODE&scope=openid","method":"GET","page":{"type":"external_url"}}`)
		case path == "/api/accounts/oauth/token":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"access_token":"AT","refresh_token":"RT","id_token":"IT","expires_in":3600}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"error":"unexpected path"}`)
		}
	}))
	return srv
}

// TestStart_WaitsForOTP Start 应跑到「验证码待注入」并返回 StageNeedOTP。
func TestStart_WaitsForOTP(t *testing.T) {
	var calls []string
	srv := fakeServer(t, &calls)
	defer srv.Close()

	st, err := Start(Config{
		Email:  "user@example.com",
		Name:   "Test User",
		Birthdate: "1996-11-30",
		BaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if st.Stage() != StageNeedOTP {
		t.Fatalf("stage = %v, want StageNeedOTP", st.Stage())
	}
	joined := strings.Join(calls, ",")
	for _, want := range []string{"/api/accounts/authorize", "/api/accounts/authorize/continue"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("calls %q missing %q", joined, want)
		}
	}
}

// TestSubmitOTP_ExchangesToken 提交验证码后应换到 token。
func TestSubmitOTP_ExchangesToken(t *testing.T) {
	var calls []string
	srv := fakeServer(t, &calls)
	defer srv.Close()

	st, err := Start(Config{
		Email:     "user@example.com",
		Name:      "Test User",
		Birthdate: "1996-11-30",
		BaseURL:   srv.URL,
	})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	st, err = st.SubmitOTP("123456")
	if err != nil {
		t.Fatalf("SubmitOTP() error = %v", err)
	}
	if st.Stage() != StageDone {
		t.Fatalf("stage = %v, want StageDone", st.Stage())
	}
	tok := st.Tokens()
	if tok == nil || tok.AccessToken != "AT" || tok.RefreshToken != "RT" {
		t.Fatalf("tokens = %#v", tok)
	}
	joined := strings.Join(calls, ",")
	for _, want := range []string{"/api/accounts/email-otp/validate", "/api/accounts/create_account", "/api/accounts/oauth/token"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("calls %q missing %q", joined, want)
		}
	}
}

// TestStart_ExistingAccountFails 账号已存在时 Start 必须报错而不是干等验证码。
func TestStart_ExistingAccountFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/accounts/authorize":
			w.Header().Set("Location", "/log-in-or-create-account?auth_page=AP")
			w.WriteHeader(http.StatusFound)
		case strings.HasSuffix(r.URL.Path, "/backend-api/sentinel/req"):
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"token":"t","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":false}}`)
		case r.URL.Path == "/api/accounts/client_auth_session_dump":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"session_id":"s"}`)
		case r.URL.Path == "/api/accounts/authorize/continue":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"continue_url":"https://auth.openai.com/log-in/password?auth_page=BQ","method":"GET","page":{"type":"login_password"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	_, err := Start(Config{Email: "user@example.com", BaseURL: srv.URL})
	if err == nil {
		t.Fatal("Start() should fail when the account already exists")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("error = %v, want mention of existing account", err)
	}
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/register/ -v`
Expected: FAIL —— `undefined: Start`、`undefined: Config`

- [ ] **Step 3: 写 `internal/register/register.go`**

```go
// Package register 是 auth.openai.com 的注册状态机。
//
// 验证码当成外部注入的入参:Start 跑到邮箱验证页就返回,
// 拿到验证码后调 SubmitOTP 继续。mailbox 只是验证码来源的一种实现。
package register

import (
	"fmt"
	"strings"

	"gptrgtry/internal/auth"
)

// Stage 是注册流程的阶段。
type Stage int

const (
	// StageNeedOTP 表示流程停在邮箱验证码这一步,等待外部注入。
	StageNeedOTP Stage = iota
	// StageDone 表示已经换到 token。
	StageDone
)

// String 返回阶段的可读名字。
func (s Stage) String() string {
	switch s {
	case StageNeedOTP:
		return "need_otp"
	case StageDone:
		return "done"
	default:
		return fmt.Sprintf("stage(%d)", int(s))
	}
}

// Config 是注册的配置。
type Config struct {
	// Email 是要注册的邮箱。
	Email string
	// Password 非空时走「设密码」路径(user/register + email-otp/send)。
	Password string
	// Name 是建号时填的名字。
	Name string
	// Birthdate 是建号时填的出生日期 YYYY-MM-DD。
	Birthdate string
	// Proxy 是 HTTP 代理。
	Proxy string
	// UserAgent 是浏览器 UA。
	UserAgent string
	// SkipSO 为 true 时不发 openai-sentinel-so-token 头。
	SkipSO bool
	// BaseURL / PlatformURL 是服务地址,测试时可改写。
	BaseURL     string
	PlatformURL string
}

// State 是注册状态机的状态。
type State struct {
	client *auth.Client
	stage  Stage
	tokens *auth.TokenResponse
	name      string
	birthdate string
}

// Stage 返回当前阶段。
func (s *State) Stage() Stage { return s.stage }

// Tokens 返回换到的 token(未完成时为 nil)。
func (s *State) Tokens() *auth.TokenResponse { return s.tokens }

// Start 跑注册流程,直到「验证码待注入」这一步。
//
// 返回的 State 处于 StageNeedOTP;调用方拿到验证码后调 SubmitOTP 继续。
func Start(cfg Config) (*State, error) {
	if strings.TrimSpace(cfg.Email) == "" {
		return nil, fmt.Errorf("register: email is required")
	}
	if cfg.Name == "" {
		cfg.Name = "Test User"
	}
	if cfg.Birthdate == "" {
		cfg.Birthdate = "1996-01-01"
	}

	client, err := auth.NewClient(auth.Config{
		Email:     cfg.Email,
		Password:  cfg.Password,
		Proxy:     cfg.Proxy,
		UserAgent: cfg.UserAgent,
		SkipSO:    cfg.SkipSO,
	})
	if err != nil {
		return nil, fmt.Errorf("register: new client: %w", err)
	}
	if cfg.BaseURL != "" {
		client.BaseURL = cfg.BaseURL
		client.PlatformURL = cfg.PlatformURL
		client.Sentinel.ReqURL = cfg.BaseURL + "/backend-api/sentinel/req"
	}

	if _, err := client.Authorize(); err != nil {
		return nil, fmt.Errorf("register: authorize: %w", err)
	}
	if _, err := client.SessionDump(); err != nil {
		return nil, fmt.Errorf("register: session dump: %w", err)
	}

	step, err := client.Continue(cfg.Email)
	if err != nil {
		return nil, fmt.Errorf("register: continue: %w", err)
	}
	switch step.PageType() {
	case "email_otp_verification":
		// 新账号:验证码已发。
	case "login_password":
		return nil, fmt.Errorf("register: account %s already exists", cfg.Email)
	default:
		return nil, fmt.Errorf("register: unexpected page type %q", step.PageType())
	}

	if cfg.Password != "" {
		if _, err := client.RegisterPassword(cfg.Email, cfg.Password); err != nil {
			return nil, fmt.Errorf("register: set password: %w", err)
		}
		if _, err := client.SendSignupOTP(); err != nil {
			return nil, fmt.Errorf("register: send signup otp: %w", err)
		}
	}

	return &State{client: client, stage: StageNeedOTP, name: cfg.Name, birthdate: cfg.Birthdate}, nil
}

// SubmitOTP 注入邮箱验证码,继续走完建号与 token 交换。
func (s *State) SubmitOTP(code string) (*State, error) {
	if s.stage != StageNeedOTP {
		return s, fmt.Errorf("register: cannot submit otp in stage %s", s.stage)
	}
	if strings.TrimSpace(code) == "" {
		return s, fmt.Errorf("register: otp code is empty")
	}

	step, err := s.client.ValidateOTP(code)
	if err != nil {
		return s, fmt.Errorf("register: validate otp: %w", err)
	}
	if step.PageType() != "about_you" {
		return s, fmt.Errorf("register: unexpected page type %q after otp", step.PageType())
	}

	step, err = s.client.CreateAccount(s.name, s.birthdate)
	if err != nil {
		return s, fmt.Errorf("register: create account: %w", err)
	}
	authCode := step.Code()
	if authCode == "" {
		return s, fmt.Errorf("register: create_account did not return a code")
	}

	tokens, err := s.client.ExchangeToken(authCode)
	if err != nil {
		return s, fmt.Errorf("register: exchange token: %w", err)
	}
	s.tokens = tokens
	s.stage = StageDone
	return s, nil
}
```

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./internal/register/ -v`
Expected: PASS，3 个测试全绿

- [ ] **Step 5: 提交**

```bash
git add internal/register/
git commit -m "feat(register): add registration state machine with external OTP injection"
```

---

### Task 9: `internal/mailbox` —— 邮件取码

**Files:**
- Create: `internal/mailbox/mailbox.go`
- Create: `internal/mailbox/mailclient/`（从上游复制）
- Test: `internal/mailbox/mailbox_test.go`

**Interfaces:**
- Consumes: `github.com/jocker-l/mailclient`（复制进 `internal/mailbox/mailclient`）
- Produces:
  - `type Params struct{...}`
  - `type Provider interface{ WaitOTP(ctx context.Context, p Params) (string, error) }`
  - `type Microsoft struct{...}`、`func NewMicrosoft(baseURL string) *Microsoft`
  - `func ExtractOTP(body string) string`

**复制上游代码**（上游无外部依赖，`go.mod` 只有 `module` + `go` 指令）：

```bash
mkdir -p internal/mailbox/mailclient
cp D:/lingoox_workspace/_research/mailclient/client.go   internal/mailbox/mailclient/
cp D:/lingoox_workspace/_research/mailclient/crypto.go   internal/mailbox/mailclient/
cp D:/lingoox_workspace/_research/mailclient/envelope.go internal/mailbox/mailclient/
cp D:/lingoox_workspace/_research/mailclient/fetch.go    internal/mailbox/mailclient/
cp D:/lingoox_workspace/_research/mailclient/models.go   internal/mailbox/mailclient/
cp D:/lingoox_workspace/_research/mailclient/session.go  internal/mailbox/mailclient/
cp D:/lingoox_workspace/_research/mailclient/LICENSE     internal/mailbox/mailclient/
```

复制后把 `internal/mailbox/mailclient` 里的 `package mailclient` 保持不变，
并在 `internal/mailbox/mailbox.go` 里用 `import mailclient "gptrgtry/internal/mailbox/mailclient"` 引用。
（若上游文件里有 `module` 相关的 import path 引用，用 `grep -rn "jocker-l/mailclient" internal/mailbox/mailclient/` 检查并改成新路径。）

- [ ] **Step 1: 写失败测试**

创建 `internal/mailbox/mailbox_test.go`：

```go
package mailbox

import "testing"

// TestExtractOTP 从 OpenAI 验证码邮件正文里提取 6 位数字。
func TestExtractOTP(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{
			name: "chinese template",
			body: "输入此临时验证码以继续：\n\n616515\n\n如果你无意登录 OpenAI，请重置密码。",
			want: "616515",
		},
		{
			name: "english template",
			body: "Your temporary login code is 805716. Do not share it with anyone.",
			want: "805716",
		},
		{
			name: "no code",
			body: "hello world",
			want: "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ExtractOTP(c.body); got != c.want {
				t.Fatalf("ExtractOTP() = %q, want %q", got, c.want)
			}
		})
	}
}

// TestExtractOTP_PrefersSixDigitCandidate 邮件里出现多个数字时取 6 位的那一个。
func TestExtractOTP_PrefersSixDigitCandidate(t *testing.T) {
	body := "OpenAI 2026 reference 616515 code"
	if got := ExtractOTP(body); got != "616515" {
		t.Fatalf("ExtractOTP() = %q, want 616515", got)
	}
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/mailbox/ -v`
Expected: FAIL —— `undefined: ExtractOTP`

- [ ] **Step 3: 写 `internal/mailbox/mailbox.go`**

```go
// Package mailbox 从邮箱里取 OpenAI 发出的邮箱验证码。
//
// 上游 github.com/jocker-l/mailclient 是对 mail.chatai.codes 的协议逆向,
// 已原样复制到 internal/mailbox/mailclient(保留 LICENSE)。
package mailbox

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	mailclient "gptrgtry/internal/mailbox/mailclient"
)

// DefaultBaseURL 是 mail.chatai.codes 的默认地址。
const DefaultBaseURL = "https://mail.chatai.codes"

// DefaultFrom 是 OpenAI 验证码邮件的发件人关键字。
const DefaultFrom = "openai"

// otpPattern 匹配 6 位验证码。
var otpPattern = regexp.MustCompile(`\b(\d{6})\b`)

// Params 是一次取码的入参。
type Params struct {
	// Email 是收码邮箱。
	Email string
	// ClientID / RefreshToken 是该邮箱的 graph 凭据(来自 outlook.txt)。
	ClientID     string
	RefreshToken string
	// From 是发件人关键字,空则用 DefaultFrom。
	From string
	// Since 只看这个时间之后收到的邮件,空则不看时间。
	Since time.Time
	// Timeout 是等待验证码的最长时间。
	Timeout time.Duration
	// Interval 是轮询间隔。
	Interval time.Duration
}

// Provider 是验证码来源。
type Provider interface {
	// WaitOTP 阻塞等待验证码并返回 6 位数字。
	WaitOTP(ctx context.Context, p Params) (string, error)
}

// ExtractOTP 从邮件正文里提取 6 位验证码,取不到返回空串。
func ExtractOTP(body string) string {
	m := otpPattern.FindStringSubmatch(body)
	if m == nil {
		return ""
	}
	return m[1]
}

// Microsoft 是通过 mail.chatai.codes 取码的 Provider。
type Microsoft struct {
	// BaseURL 是 mail.chatai.codes 的地址。
	BaseURL string
}

// NewMicrosoft 构造 Microsoft provider。
func NewMicrosoft(baseURL string) *Microsoft {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Microsoft{BaseURL: baseURL}
}

// WaitOTP 轮询邮箱直到出现符合发件人条件的验证码。
func (m *Microsoft) WaitOTP(ctx context.Context, p Params) (string, error) {
	if p.Timeout <= 0 {
		p.Timeout = 3 * time.Minute
	}
	if p.Interval <= 0 {
		p.Interval = 5 * time.Second
	}
	from := p.From
	if from == "" {
		from = DefaultFrom
	}

	client := mailclient.NewClient(m.BaseURL)
	deadline := time.Now().Add(p.Timeout)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		code, err := m.fetchOnce(client, p, from)
		if err == nil && code != "" {
			return code, nil
		}
		if time.Now().After(deadline) {
			if err != nil {
				return "", fmt.Errorf("mailbox: wait otp: %w", err)
			}
			return "", fmt.Errorf("mailbox: no otp found within %v", p.Timeout)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(p.Interval):
		}
	}
}

// fetchOnce 抓一次邮箱并尝试提取验证码。
func (m *Microsoft) fetchOnce(client *mailclient.Client, p Params, from string) (string, error) {
	if err := client.InitSession(); err != nil {
		return "", err
	}
	payload := mailclient.Payload{
		Email:        p.Email,
		ClientID:     p.ClientID,
		RefreshToken: p.RefreshToken,
	}
	res, err := client.FetchGraph(payload)
	if err != nil {
		return "", err
	}
	for _, mail := range res.Emails {
		if !strings.Contains(strings.ToLower(mail.From+" "+mail.Subject), strings.ToLower(from)) {
			continue
		}
		if !p.Since.IsZero() && !mailAfter(mail.Date, p.Since) {
			continue
		}
		body := mail.BodyText
		if body == "" {
			body = mail.BodyHTML
		}
		if code := ExtractOTP(body); code != "" {
			return code, nil
		}
	}
	return "", nil
}

// mailAfter 判断邮件时间是否晚于 since。
// mailclient 的 Email.Date 是字符串(实测形如 "2026-11-30T05:22:24Z",RFC3339)。
// 解析不了就返回 true —— 宁可多看一封,也不要漏掉验证码。
func mailAfter(date string, since time.Time) bool {
	if date == "" {
		return true
	}
	t, err := time.Parse(time.RFC3339, date)
	if err != nil {
		return true
	}
	return t.After(since)
}
```

> ⚠️ 上游 `mailclient.Email` 的字段已核对：`ID/Subject/From/FromName/Date(string)/BodyText/BodyHTML`；
> `Client.InitSession() error`、`Client.FetchGraph(Payload) (GraphResponse, error)`、
> `Payload{Email, ClientID, RefreshToken}`、`GraphResponse{Success, Protocol, Count, Emails}`。
> `Email.Date` 是**字符串**，所以用 `mailAfter` 解析，不能直接 `.Before()`。

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./internal/mailbox/ -v`
Expected: PASS，2 个测试全绿

- [ ] **Step 5: 提交**

```bash
git add internal/mailbox/
git commit -m "feat(mailbox): add OTP extraction and mail.chatai.codes provider"
```

---

### Task 10: `cmd/regtest` —— CLI

**Files:**
- Create: `cmd/regtest/main.go`

**Interfaces:**
- Consumes: `register.Start` / `SubmitOTP`、`mailbox.Provider`
- Produces: 一个可执行文件 `cmd/regtest`

**命令行约定**：

```
regtest -register                 # 注册(默认动作)
regtest -login                    # 登录(用密码)
regtest -email <addr>             # 必填
regtest -password <pwd>           # 可选:注册时设密码 / 登录时用
regtest -proxy <url>              # 默认取环境变量 OPENAI_PROXY
regtest -code <6位数字>           # 手动注入验证码;不给则用 -mail-file 自动取
regtest -mail-file <path>         # outlook.txt 格式的邮箱清单
regtest -mail-index <n>           # 清单里的第几行(0 基)
regtest -name / -birthdate        # 建号信息
regtest -skip-so                  # 不发 so 头
regtest -json                     # 以 JSON 输出 token
```

- [ ] **Step 1: 写实现**

创建 `cmd/regtest/main.go`：

```go
// Command regtest 是纯协议注册/登录的测试 CLI。
//
// 用法示例:
//
//	regtest -register -email user@hotmail.com -proxy http://127.0.0.1:7890 -code 123456
//	regtest -register -email user@hotmail.com -mail-file outlook.txt -mail-index 2
//	regtest -login -email user@hotmail.com -password 'openai-account-password'
//	regtest -login -email user@hotmail.com -mail-file outlook.txt
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"gptrgtry/internal/mailbox"
	"gptrgtry/internal/register"
)

func main() {
	var (
		doRegister = flag.Bool("register", false, "注册(默认动作)")
		doLogin    = flag.Bool("login", false, "登录")
		email      = flag.String("email", "", "邮箱")
		password   = flag.String("password", "", "密码")
		proxy      = flag.String("proxy", os.Getenv("OPENAI_PROXY"), "HTTP 代理")
		code       = flag.String("code", "", "手动注入的 6 位邮箱验证码")
		mailFile   = flag.String("mail-file", "", "outlook.txt 格式的邮箱清单")
		mailIndex  = flag.Int("mail-index", 0, "清单里的第几行(0 基)")
		name       = flag.String("name", "Test User", "建号名字")
		birthdate  = flag.String("birthdate", "1996-11-30", "建号出生日期 YYYY-MM-DD")
		skipSO     = flag.Bool("skip-so", false, "不发 openai-sentinel-so-token 头")
		asJSON     = flag.Bool("json", false, "以 JSON 输出 token")
	)
	flag.Parse()

	if *email == "" {
		fatal("-email is required")
	}
	if *doLogin && *doRegister {
		fatal("-login and -register are mutually exclusive")
	}
	if !*doLogin && !*doRegister {
		*doRegister = true
	}

	provider, mailParams, err := buildProvider(*mailFile, *mailIndex)
	if err != nil {
		fatal(err.Error())
	}

	st, err := register.Start(register.Config{
		Email:      *email,
		Password:   *password,
		Proxy:      *proxy,
		Name:       *name,
		Birthdate:  *birthdate,
		SkipSO:     *skipSO,
	})
	if err != nil {
		fatal(fmt.Sprintf("start failed: %v", err))
	}
	fmt.Printf("[1/2] stage=%s, waiting for OTP…\n", st.Stage())

	otp := *code
	if otp == "" {
		if provider == nil {
			fatal("no OTP provided: pass -code or -mail-file")
		}
		otp, err = provider.WaitOTP(context.Background(), mailParams)
		if err != nil {
			fatal(fmt.Sprintf("wait otp failed: %v", err))
		}
	}
	fmt.Printf("[2/2] otp=%s\n", otp)

	st, err = st.SubmitOTP(otp)
	if err != nil {
		fatal(fmt.Sprintf("submit otp failed: %v", err))
	}
	tok := st.Tokens()
	if tok == nil {
		fatal("no tokens returned")
	}
	if *asJSON {
		out, _ := json.MarshalIndent(tok, "", "  ")
		fmt.Println(string(out))
		return
	}
	fmt.Printf("access_token : %s\n", tok.AccessToken)
	fmt.Printf("refresh_token: %s\n", tok.RefreshToken)
	fmt.Printf("id_token     : %s\n", tok.IDToken)
}

// buildProvider 按 -mail-file / -mail-index 构造取码 provider。
func buildProvider(path string, index int) (mailbox.Provider, mailbox.Params, error) {
	if path == "" {
		return nil, mailbox.Params{}, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, mailbox.Params{}, fmt.Errorf("read mail file: %w", err)
	}
	var lines []string
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, strings.TrimSpace(l))
		}
	}
	if index < 0 || index >= len(lines) {
		return nil, mailbox.Params{}, fmt.Errorf("mail index %d out of range (%d lines)", index, len(lines))
	}
	parts := strings.Split(lines[index], "----")
	if len(parts) < 4 {
		return nil, mailbox.Params{}, fmt.Errorf("mail file line %d is not email----password----client_id----refresh_token", index)
	}
	params := mailbox.Params{
		Email:        parts[0],
		ClientID:     parts[2],
		RefreshToken: parts[3],
	}
	return mailbox.NewMicrosoft(mailbox.DefaultBaseURL), params, nil
}

func fatal(msg string) {
	fmt.Fprintln(os.Stderr, "error:", msg)
	os.Exit(1)
}
```

> `register.Config` 的 `SkipSO bool` 字段在 Task 8 已经加好，`Start` 里也已透传给
> `auth.Config{SkipSO: cfg.SkipSO, …}`，这里直接用即可。
> `main.go` 的 import 需要 `"context"`（给 `provider.WaitOTP` 用）。

- [ ] **Step 2: 编译并跑一次 help**

Run: `go build ./... && go run ./cmd/regtest -h`
Expected: 打印 flag 用法后退出码 2（`-h` 是 flag 的标准行为）

- [ ] **Step 3: 提交**

```bash
git add cmd/regtest/ internal/register/
git commit -m "feat(cmd): add regtest CLI for pure-protocol registration and login"
```

---

### Task 11: e2e 冒烟 —— 用真实账号跑通注册

**Files:**
- Modify: `docs/capture/2026-11-30-auth-openai-registration-flow.md`（追加「纯协议实测」一节）
- Modify: `docs/superpowers/specs/2026-11-30-chatgpt-pure-protocol-registration-design.md`（更新 §11 证据表、§12 开放项）

**Interfaces:**
- Consumes: `cmd/regtest`
- Produces: 一段可复现的实测记录 + 更新后的文档

- [ ] **Step 1: 准备一个未使用过的测试邮箱**

```bash
cd D:/lingoox_workspace/gptrgtry
head -5 outlook.txt | cut -d'-' -f1
```

挑一个**没用过**的行（前面的抓包已消耗掉第 1、2 行）。记录下它的行号（0 基）。

- [ ] **Step 2: 手动注入验证码跑一次**

```bash
cd D:/lingoox_workspace/gptrgtry
go run ./cmd/regtest -register \
  -email <第3行的邮箱> \
  -proxy http://127.0.0.1:7890 \
  -name "Test User" -birthdate 1996-11-30
```

命令会停在 `waiting for OTP…`。用现成的取码工具拿验证码：

```bash
cd D:/lingoox_workspace/_research/mailclient
go run ./cmd/code D:/lingoox_workspace/gptrgtry/outlook.txt <行号> openai
```

把 6 位码填回去重跑一次（`-code <码>`），**注意**：code 一次性，`authorize/continue` 会重跑，所以整个流程要重新跑一遍，验证码要用**最新**那封邮件里的。

更稳的做法是直接用自动取码：

```bash
go run ./cmd/regtest -register \
  -email <第3行的邮箱> \
  -mail-file outlook.txt -mail-index <行号> \
  -proxy http://127.0.0.1:7890
```

- [ ] **Step 3: 记录结果**

在 `docs/capture/2026-11-30-auth-openai-registration-flow.md` 末尾追加一节：

```markdown
## 9. 纯协议实测（Go 端）

日期：2026-11-30

| 步骤 | 结果 |
|---|---|
| `GET /api/accounts/authorize` | 302，`auth_page=<A>` ✅ |
| `POST sentinel/req` | 200，PoW/turnstile 解出 ✅ |
| `POST /api/accounts/authorize/continue` | 200，`page.type=email_otp_verification` ✅ |
| `POST /api/accounts/email-otp/validate` | 200，`page.type=about_you` ✅ |
| `POST /api/accounts/create_account` | 200，`code=ac.1.…` ✅ |
| `POST /api/accounts/oauth/token` | 200，拿到 access/refresh/id_token ✅ |

**踩坑记录**：
- <按实际情况填写>
```

- [ ] **Step 4: 更新设计文档**

在设计文档 §11「已完成的验证证据」追加一行：

```markdown
| **纯协议端到端** | ✅ Go 端 `cmd/regtest -register` 跑通：authorize → sentinel → continue → otp → create_account → oauth/token，拿到 access/refresh/id_token |
```

并把 §12.2 里已解决的项划掉。

- [ ] **Step 5: 提交**

```bash
git add docs/
git commit -m "docs: record the pure-protocol end-to-end run"
```

---

### Task 12: `internal/so` —— 补齐 Date 与定时器,真正解出 so 值

**背景（本计划实施过程中的实测结论）**：

- `internal/so` 的 collector 字节码能正常解密并执行（`internal/sentinel/testdata/sentinel_20260810913b.json` 里的真实样本，collector 437 条指令、snapshot 703 条指令）。
- 但 `Session.Snapshot` 永远返回 `so: vm unresolved`。原因已定位到两点：
  1. **window mock 里没有 `Date` 对象**（`internal/so/so.go` 的 `buildWindow` 只有 `performance`,没有 `Date`）——字节码里凡是调 `Date.now()` 的地方都拿不到值。
  2. **`setInterval` mock 是 `time.Tick`**（返回一个 channel,从不回调注册的函数）——浏览器里 collector 靠定时器周期性采集,Go 侧从来没有真正执行过那些回调,所以 snapshot 读到的都是占位值(例如 `AAAAAAAAAAA=`)。
- 另外 collector 的字节码里 **没有 opcode 3**(store result),所以结果不是走 success 回调,而是落在某个寄存器上 —— 需要在 snapshot 跑完后从寄存器里取。
- `internal/turnstile` 侧**没有这个问题**:用同一份真实样本,`SolveDX` 能解出 token。

**这个 Task 是条件性的**：Task 11 的 e2e 如果在**不带 so 头**的情况下也跑通了,说明服务端不强制要求 so 头,本 Task 可以推迟到 P2。如果 e2e 在 `authorize/continue` 处被拒(403/400),本 Task 就是 P1 的阻塞项,必须做。

- [ ] **Step 1: 写一个能稳定复现的失败测试**

创建 `internal/so/so_test.go`：

```go
package so

import (
	"encoding/json"
	"os"
	"testing"

	"gptrgtry/internal/browserfp"
)

type capturedChallenge struct {
	Requirements string `json:"requirements"`
	CollectorDX  string `json:"collector_dx"`
	SnapshotDX   string `json:"snapshot_dx"`
}

// TestSession_SnapshotResolves 用真实的 20260810913b 样本验证 collector+snapshot
// 能解出 so 值(该样本来自 auth.openai.com 的 sentinel/req 响应)。
func TestSession_SnapshotResolves(t *testing.T) {
	browserfp.Init()
	raw, err := os.ReadFile("../sentinel/testdata/sentinel_20260810913b.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var f capturedChallenge
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}

	session := NewSession(f.Requirements, f.CollectorDX)
	<-session.Start()

	out, err := session.Snapshot(f.SnapshotDX)
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if out == "" {
		t.Fatal("Snapshot() returned empty result")
	}
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/so/ -v -run TestSession_SnapshotResolves`
Expected: FAIL —— `so: vm unresolved`

- [ ] **Step 3: 给 window mock 补 `Date`**

在 `internal/so/so.go` 的 `buildWindow` 里,给 `mockWin` 加:

```go
	now := time.Now()
	dateObj := map[string]any{
		"now": func() float64 { return float64(time.Now().UnixMilli()) },
		"getTime": func() float64 { return float64(time.Now().UnixMilli()) },
		"getTimezoneOffset": func() float64 { _, off := time.Now().Zone(); return float64(-off / 60) },
		"toString": func() string { return now.Format("Mon Jan 2 2006 15:04:05") },
	}
	mockWin["Date"] = dateObj
```

并把 `location` 的 `href` 改成 auth 域(与 turnstile 一致):

```go
	"location": map[string]any{"href": "https://auth.openai.com/email-verification", "origin": "https://auth.openai.com", "search": ""},
```

> `mockWin` 与 `doc` 里的 `location` 是同一个 map,改 `doc["location"]` 那一处即可。

- [ ] **Step 4: 让 `setInterval` 真正回调**

在 `internal/so/so.go` 里,把 `"setInterval": time.Tick` 换成一个真正的定时器登记器:

```go
	// timers 收集 setTimeout/setInterval 登记的回调,runQueue 排空后按序执行。
	timers := newTimerQueue()
```

并在 `soSolver` 结构体上加字段:

```go
	timers *timerQueue
```

`timerQueue` 的最小实现(新建文件 `internal/so/timers.go`):

```go
package so

import "time"

// timerEntry 是一个待触发的定时器回调。
type timerEntry struct {
	// Delay 是登记时的延迟。
	Delay time.Duration
	// Fn 是回调函数。
	Fn any
	// Interval 大于 0 表示是 setInterval(会重复触发)。
	Interval time.Duration
	// Seq 是登记顺序,保证同延迟时按登记顺序执行。
	Seq int
	// registeredAt 是登记时刻,用来判断是否到期。
	registeredAt time.Time
}

// due 判断该定时器是否已到期。
func (e *timerEntry) due(now time.Time) bool {
	return now.Sub(e.registeredAt) >= e.Delay
}

// timerQueue 是 VM 里的定时器登记表。
type timerQueue struct {
	entries []*timerEntry
	seq     int
}

// newTimerQueue 建一个空的定时器队列。
func newTimerQueue() *timerQueue { return &timerQueue{} }

// add 登记一个回调。
func (q *timerQueue) add(delay time.Duration, fn any, interval time.Duration) {
	q.seq++
	q.entries = append(q.entries, &timerEntry{
		Delay:        delay,
		Fn:           fn,
		Interval:     interval,
		Seq:          q.seq,
		registeredAt: time.Now(),
	})
}

// dueEntries 取出所有已到期的回调(按登记顺序)。
func (q *timerQueue) dueEntries(now time.Time) []*timerEntry {
	var out []*timerEntry
	for _, e := range q.entries {
		if e.due(now) {
			out = append(out, e)
		}
	}
	return out
}
```

在 `buildWindow` 里把两个 mock 换成:

```go
		"setTimeout": func(fn any, delay any) any {
			timers.add(toDuration(delay), fn, 0)
			return len(timers.entries)
		},
		"setInterval": func(fn any, delay any) any {
			timers.add(toDuration(delay), fn, toDuration(delay))
			return len(timers.entries)
		},
		"clearInterval": func(id any) any { return nil },
		"clearTimeout":  func(id any) any { return nil },
```

并加一个辅助函数:

```go
// toDuration 把 JS 的毫秒数转成 time.Duration。
func toDuration(v any) time.Duration {
	switch n := v.(type) {
	case float64:
		return time.Duration(n) * time.Millisecond
	case int:
		return time.Duration(n) * time.Millisecond
	case int64:
		return time.Duration(n) * time.Millisecond
	default:
		return 0
	}
}
```

在 `runQueue` 的循环里,队列排空后处理到期的定时器:

```go
func (s *soSolver) runQueue() error {
	for {
		q, ok := s.getReg(pcReg).([]any)
		if !ok || len(q) == 0 {
			// 队列空了:把到期的定时器回调压回队列继续跑。
			if s.timers != nil && s.runDueTimers() {
				continue
			}
			return nil
		}
		...
	}
}

// runDueTimers 执行到期的定时器回调,返回是否有回调被触发。
func (s *soSolver) runDueTimers() bool {
	if s.timers == nil || len(s.timers.entries) == 0 {
		return false
	}
	now := time.Now()
	if len(s.timers.dueEntries(now)) == 0 {
		return false
	}
	remaining := s.timers.entries[:0]
	for _, e := range s.timers.entries {
		if !e.due(now) {
			remaining = append(remaining, e)
			continue
		}
		if e.Interval > 0 {
			e.registeredAt = now // 周期定时器重新计时
			remaining = append(remaining, e)
		}
		fn, ok := e.Fn.(vmFunc)
		if !ok {
			continue
		}
		if _, err := fn(); err != nil {
			return false
		}
	}
	s.timers.entries = remaining
	return true
}
```

> **定时器回调的形态**：`vmFunc` 的定义是 `func(args ...any) (any, error)`，
> 浏览器里 `setInterval(fn, ms)` 的 `fn` 是 JS 闭包，字节码里通常以「子队列」的形式存在
> （`callbackReg` = reg 30 存的就是这个）。因此 `e.Fn` 很可能**不是** `vmFunc`，而是
> 一个装着子队列的 `[]any`。Step 5 的诊断会先确认这一点，再决定怎么接。

- [ ] **Step 5: 跑测试；仍失败则按诊断步骤定位**

Run: `go test ./internal/so/ -v -run TestSession_SnapshotResolves`
Expected: PASS

若仍是 `so: vm unresolved`，加一个**只打印不断言**的诊断测试（同包，可直接读 `session.collector.regs`）：

```go
// TestSession_SnapshotDiagnostic 只打印,用于定位「snapshot 的结果到底在哪个寄存器」。
// 这个测试不设断言,诊断完成后删掉。
func TestSession_SnapshotDiagnostic(t *testing.T) {
	browserfp.Init()
	raw, err := os.ReadFile("../sentinel/testdata/sentinel_20260810913b.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var f capturedChallenge
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	session := NewSession(f.Requirements, f.CollectorDX)
	<-session.Start()
	out, err := session.Snapshot(f.SnapshotDX)
	t.Logf("snapshot out=%q err=%v", out, err)
	for k, v := range session.collector.regs {
		t.Logf("reg %s = %T %v", k, v, v)
	}
}
```

按打印结果对号入座：

| 打印现象 | 结论 | 处理 |
|---|---|---|
| 某个寄存器是非空字符串，且不是 `AAAAAAAAAAA=` 这类占位 | 结果在寄存器里，不在 success 回调 | 在 `run` 的 snapshot 分支里把该寄存器接成 `s.resolved = latin1Base64Encode(v)` |
| 所有字符串寄存器都是占位值 | collector 没采到东西 | Step 4 的定时器没接上，回到 Step 4 检查 `e.Fn` 类型 |
| `e.Fn` 打印类型是 `[]any` 而不是 `vmFunc` | 定时器回调是「子队列」 | 在 `runDueTimers` 里把该 `[]any` 压回 `pcReg`，让 `runQueue` 再跑一轮 |

诊断完成后：删掉诊断测试，把上面的正式实现补进 `internal/so/so.go`，并把结论追加到
`docs/capture/2026-11-30-auth-openai-registration-flow.md` 的 §8。

- [ ] **Step 6: 跑全量测试并提交**

Run: `go build ./... && go vet ./... && go test ./...`
Expected: 全绿

```bash
git add internal/so/
git commit -m "fix(so): add Date/timer support so the session-observer token resolves"
```

---

## Self-Review

**1. 规格覆盖**

| 设计文档章节 | 对应 Task |
|---|---|
| §4 包结构(pkce/sentinel/totp/auth/register/mailbox/cmd) | Task 1/4/5/2/6/7/8/9/10 |
| §5.2 flow 参数化 + `p` 三处修正 | Task 3 + Task 4/5 |
| §5.3 验证码外部注入 | Task 8 (`Start` / `SubmitOTP`) |
| §5.4 TOTP | Task 2(MFA 端点本身未抓到,TOTP 已具备) |
| §5.5 邮件自动取码 | Task 9 |
| §6.1 注册数据流 | Task 6/7/8 |
| §6.2 登录数据流 | Task 7(`VerifyPassword` / `SendPasswordlessOTP`) |
| §9 测试策略 | 每个 Task 的测试步骤 + Task 11 的 e2e |
| §12.2 开放项 | Task 11(实测回填)+ Task 12(so) |

**2. 占位符扫描**

无 TBD / TODO / 「类似 Task N」。「按实际情况填写」只出现在 Task 11 的**文档回填**步骤里(那里填的是实测结果,不是代码),可以接受。

**3. 类型一致性**

- `sentinel.Tokens.SentinelTokenHeader()` / `SOTokenHeader()` —— Task 4 定义,Task 5 填充,Task 6 使用。✅
- `auth.StepResponse.Code()` / `PageType()` / `PayloadString()` —— Task 6 定义,Task 7/8 使用。✅
- `auth.Client.stepHeaders(flow)` —— Task 6 定义(Task 7 的 `postJSON` 调用)。✅
- `register.State.SubmitOTP` 返回 `(*State, error)` —— Task 8 定义,Task 10 使用。✅
- `mailbox.Provider.WaitOTP(ctx, Params)` —— Task 9 定义,Task 10 使用。✅
- `httpclient.AuroraHttpClient.SetFollowRedirect(bool)` —— Task 6 加接口,`bogdanfinn.TlsClient` 实现,Task 6/7 调用。✅

**已知需要实现时确认的两处**(已在对应 Task 里核对过源码,结论已写进代码):
- `auth.Client.Authorize` 用 `c.HTTP.Request(...)`(接口没有 `Do`)。✅ 已在 Task 6 给出唯一写法。
- `mailclient.Email.Date` 是**字符串**(RFC3339),不是 `time.Time`。✅ Task 9 已改成 `mailAfter()` 解析。

**已核对的上游/既有 API**(实施时可直接依赖):

| API | 位置 | 结论 |
|---|---|---|
| `fingerprint.Options` | `internal/fingerprint/fingerprint.go:19` | `Languages` 是 `[]string`；`PageOpenedSeconds` 已是「秒」,`Build25` 内部 ×1000 ✅ |
| `fingerprint.Build25` | 同上 `:72` | `[6]/[14]/[15]` 目前分别是 `buildID`/`""`/`""` ✅ |
| `prooftoken.Config` | `internal/prooftoken/prooftoken.go:53` | `Languages` 是**字符串**(`"zh-CN,zh"`),`buildConfig` 内部拆成 `[]string` ✅ |
| `prooftoken.BuildSentinelTokenHeader` | 同上 `:340` | 返回裸 JSON ✅ |
| `prooftoken.SentinelTokenHeader` | 同上 `:325` | 是**结构体**,不是函数 —— 不要当函数调用 |
| `httpclient.AuroraHeaders` | `internal/httpclient/Iaurorahttpclient.go:27` | `map[string]string`,可以直接下标赋值 ✅ |
| `httpclient.AuroraHttpClient` | 同上 `:8` | 仓库里**只有** `bogdanfinn.TlsClient` 一个实现,加接口方法不会打破别处 ✅ |
| `tls_client.HttpClient.SetFollowRedirect(bool)` | `tls-client@v1.15.1/client.go:39` | 上游确实有这个方法 ✅ |
| `so.NewSession/Start/Snapshot` | `internal/so/so.go:57/66/92` | `Snapshot` 返回 `(string, error)` ✅ |
| `so` 寄存器常量 | 同上 `:33-38` | `pcReg=9`/`successReg=3`/`callbackReg=30` —— Task 12 用得上 ✅ |
| `so.buildWindow` | 同上 `:549` | `mockWin` 里**没有** `Date`,`setTimeout: time.AfterFunc`、`setInterval: time.Tick` —— Task 12 的前提成立 ✅ |
| `turnstile.SolveDX(requirements, dx)` | `internal/turnstile/turnstile.go:76` | 签名匹配 ✅ |
| `browserfp.Get()` | `internal/browserfp/browserfp.go:156` | 未调 `Init()` 时返回 `nil` —— 必须先 `Init()` ✅ |
| `mailclient` API | `D:/lingoox_workspace/_research/mailclient` | `NewClient/InitSession/FetchGraph`、`Payload{Email,ClientID,RefreshToken}`、`GraphResponse{Success,Protocol,Count,Emails}` ✅ |
| 抓包样本 | `internal/sentinel/testdata/sentinel_20260810913b.json` | 字段与 Task 4 的 `captureFixture` 结构一致 ✅ |

---

## 计划修订（控制器）

执行期发现的问题，按发现顺序记录。修订只改必要的地方，不重排既有任务。

### A1 —— Task 8 追加 `Login`：密码登录状态机（**新增能力**）

**发现**：本计划第 49 行的文件结构表写明 `cmd/regtest/main.go` 要提供 `-login`，第 2911 行的用法示例也是 `regtest -login`（配 `-password`）。但 Task 10 给出的 `main.go` 代码**只声明了 `doLogin` 这个 flag、校验了它与 `-register` 互斥，之后就再也没用过它** —— `-login` 跑起来会走完整的注册流程，是一个哑开关。

同时，全计划**没有任何一层代码承载登录流程**：`internal/register` 只有注册用的 `Start`/`SubmitOTP`；而抓包报告 §7.1 的密码登录流程（authorize → session dump → authorize/continue（`page.type=login_password`）→ password/verify → oauth/token）没有对应实现。Task 7 已经把 `auth.Client` 的 `VerifyPassword` / `ExchangeToken` 准备好了，只差编排。

**修订**：Task 8 在 `internal/register` 里**追加** `func Login(cfg Config) (*State, error)`（**不新增包**，依赖链 `… → auth → register → cmd/regtest` 不变）：

- 流程：`Authorize()` → `SessionDump()` → `Continue(cfg.Email)` → 要求 `step.PageType() == "login_password"`（若返回 `email_otp_verification` 说明账号不存在 → 报错退出）→ `VerifyPassword(cfg.Password)` → 从 `continue_url` 取 `code` → `ExchangeToken(code)` → `stage = StageDone` 且 `tokens` 落库。
- `cfg.Password` 为空时 `Login` 直接报错（密码登录必须有密码）。
- Task 10 的 CLI：`-login` 分支改走 `register.Login(...)`，**不再**走 OTP 等待与 `SubmitOTP`。

**理由**：交付物是「库 + 一个 CLI」，登录必须真能跑通；`-login` 不能是个哑开关。

### A2 —— Task 7 的 brief 测试有事实错误（已由 implementer 修正并披露）

brief 的四个测试从**请求体**里读 `openai-sentinel-token`，但该 token 只出现在**请求头**里（`stepHeaders` 组装）。照抄 brief 会让两个 flow 断言永远失败（`gotFlow` 恒为 `""`）。实现改为从请求头解析 flow（新增测试 helper `sentinelFlowFromHeader`）。断言的仍然是「端点发了正确的 flow」，只是取值的来源改成头。

### A3 —— 新增 Task 13：按 `email_verification_mode` 分支 + 补齐 passwordless 登录 + CLI 密码来源修正

**发现（Task 11 的 e2e 暴露，两条都是真缺陷）**：

1. **分支判定漏了 payload。** Task 11 用纯协议建好账号后跑 `-login`，
   `authorize/continue` 返回 `page.type=email_otp_verification` 而不是 `login_password`，
   CLI 报「账号不存在」。当时的结论是「账号在 auth 侧的账号索引里查不到」。
   **这个结论是错的。** 抓包报告 §7.2/§7.3 写得很清楚：`email_otp_verification` 这一支
   还要看 `page.payload.email_verification_mode`：
   - `passwordless_signup` → 账号不存在（本次是注册）
   - `passwordless_login` → **账号存在**，服务端在提供「邮箱验证码登录」这条路

   一次性探针（用完即删）对 Task 11 建的那个账号打印出来是
   **`page.type=email_otp_verification` + `email_verification_mode=passwordless_login`**
   ⇒ 账号**是**可见的，Task 11 的「账号查不到」结论被推翻。
   根因在 `internal/register`：`Start` / `Login` 只看 `page.type`，
   **从不读 payload 里的 mode** —— 这正是 Task 8 记账里那条 deferred minor
   「`Start` 忽略 `page.payload.email_verification_mode`」，e2e 把它升级成了 Important。

2. **CLI 把邮箱密码当成了账号密码。** `cmd/regtest` 的 `resolvePassword(flagPwd, filePwd)`
   会把**邮箱清单第 2 段**填进 `register.Config.Password`。但那 2 段是**邮箱本身**的密码：
   上游 `jocker-l/mailclient` 的 `cmd/code`、`cmd/probe`、`cmd/link` 都只取 `f[0]/f[2]/f[3]`
   （邮箱 / client_id / refresh_token），从不用 `f[1]`；`internal/mailbox` 也完全不用密码
   （取码走 Graph / IMAP 的 OAuth）。
   ⇒ **Task 11 §9.3 踩坑 1 的结论「池里密码全是 8 位所以 password 路径不可用」也是错的**：
   那 8 位是**邮箱密码**，从来没被当成账号密码用过；账号密码必须由 `-password` 单独给。

**修订**：新增 Task 13（落在 `internal/register` + `cmd/regtest` 两个包，不新增包）：

- `internal/register`：
  - 导出 `ModePasswordlessSignup` / `ModePasswordlessLogin` 两个常量；
  - `Start` / `Login` 按 `email_verification_mode` 分支（不再是「`email_otp_verification` ⇒ 账号不存在」）；
  - 新增 `LoginWithCode(cfg Config) (*State, error)`：passwordless 登录状态机
    （authorize → session dump → continue → `passwordless/send-otp` → 停在 `StageNeedOTP`；
     之后 `SubmitOTP` → `email-otp/validate` → 直接拿 code → `oauth/token`）；
  - `State` 加 `kind` 字段，`SubmitOTP` 按 kind 分派后续（注册：validate → about_you → create_account → exchange；
    passwordless 登录：validate → code → exchange）。
- `cmd/regtest`：`-login` 且给了 `-password` → 密码登录；`-login` 且**没给** `-password` → passwordless 登录
  （要 `-code` 或 `-mail-file`）；**邮箱清单里的密码不再当账号密码用**。
- 文档：修正抓包报告 §9.2/§9.3/§9.4 里被推翻的结论。

**理由**：交付物是「库 + 一个 CLI」，登录必须真能跑通；而且这批邮箱的清单里根本没有账号密码，
与之一致的登录方式就是 passwordless。

### A4 —— Task 12（`internal/so`）推迟到 P2

**判定依据**：Task 12 的 brief 里写明「如果 Task 11 的 e2e 在**不带 so 头**的情况下也跑通了，
说明服务端不强制要求 so 头，本 Task 可以推迟到 P2」。实测：整条注册链路在 so 求解快速失败
（没有 so token）的情况下**全通**，服务端照单全收 ⇒ 满足推迟条件。
连带的三个小项（`en-US` 语言缝、`browserfp.Get()` 的 nil 保护、collector 没有步数上限）
一并留到 P2 处理。


