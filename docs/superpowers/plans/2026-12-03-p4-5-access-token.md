# P4-5 访问 token 创建与绑定 —— 实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 给网关加一层「对外访问令牌」—— 能创建、能吊销；请求凭令牌鉴权；令牌能绑到白名单与限流上。

**Architecture:** 令牌**不是账号**，单独一个包 `internal/token`（领域模型 + 存储契约 + 两个存储实现 + 服务面）；
网关侧只留**接线**（`internal/gateway/token.go`）：从 `Authorization: Bearer` 取 secret、查表换成 token id、
把令牌放进 request 的 context，白名单与限流再从 context 里取它。
令牌 id 进白名单（当「精确身份」条目），令牌 id 进限流的桶键。

**Tech Stack:** Go 1.25（标准库 `crypto/rand` / `crypto/sha256` / `database/sql`）；SQLite 驱动用 `modernc.org/sqlite`（纯 Go，不要 cgo）；测试用 `net/http/httptest`。

## Global Constraints

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里不出现真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `test-access-token`）。
- **测试全部离线。** 一律用 `net/http/httptest` 起假服务器，任何测试都不允许访问 `chatgpt.com` 或其它真实域名。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF。**只有当 `gofmt -d` 显示真实差异时才 `gofmt -w`**，不要对全仓库跑 `gofmt -w`。
- **注释与文档用中文**，代码标识符用英文；注释说「为什么」，不只说「是什么」。
- **错误信息里不回显凭据。** 上游返回的 token / cookie / 邮箱一律不进错误文本。
  ⚠️ **本卡的令牌就是凭据** —— secret、secret 的哈希、token id **一律不进错误文本**（日志里也不记 secret 与哈希）。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
- ⚠️ **测试前剥掉 `OPENAI_*` 环境变量** —— 否则 `go test` 会真的去 `auth.openai.com` 换 token，把运营的号轮换掉。
- ⚠️ **提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`；提交一律用显式路径**，绝不 `git add -A` / `git add .`。

---

## 一、现状（**代码事实**，不是推测）

- `internal/gateway/` 现有 6 个文件：`clientaddr.go`（客户端地址解析，P4-4 抽出来的）、`whitelist.go`（白名单本体，P4-4）、`limiter.go`（令牌桶，P4-3）、`openai.go`（协议层：请求解析、`ErrorResponse` / `writeJSON` / `writeError`）、`images.go`（多图拆分 + 内部重试，P4-2）、`server.go`（网关与路由，P4-1）。
- **网关目前没有任何鉴权**：`ServeHTTP` 只认路径与方法，`handleImages` 的顺序是「白名单 → 读请求体 → 解析参数 → 限流 → 取号生图」。
- **白名单已经给本卡留好了口子**（P4-4 §三·3.2 的原文）：
  - `type WhitelistKeyFunc func(r *http.Request) (netip.Addr, string, error)` —— 返回值里那个 `string` 就是「精确身份」，注释写着「留给 P4-5 的 token id」。
  - `parseWhitelistEntries` 的最后一条分支：「**不是 IP ⇒ 当作精确身份** —— 这是留给 P4-5 的 token id 的口子」。
  - `whitelistEntry.matches` 的默认分支：`id != "" && e.id == id`。
- **限流也留好了口子**：`type RateLimitKeyFunc func(r *http.Request) string`，注释写着「P4-5 会把它换成按 token id 分桶」。
- **P4-4 §七 交给本卡的两条义务**（本卡必须兑现）：
  1. **token id 不许带斜杠** —— 含 `/` 的白名单条目会被 `netip.ParsePrefix` 当网段，判非法 ⇒ 整份名单不生效。
  2. **token id 不许长得像 IP** —— 否则会被当成精确 IP 条目，语义完全错。
- **仓库里还没有网关的 `cmd/` 入口**（`internal/gateway` 只有库）⇒ **本卡交付的是「库」，不是「能跑的程序」**。
- **存储层已有两块可参考的样板**：`internal/pool`（接口 + SQLite 实现 + `schema.sql` 口径）与 `internal/pool/sqlite`（`modernc.org/sqlite`，纯 Go，DSN 三参数 `journal_mode(WAL)` / `busy_timeout(5000)` / `_txlock=immediate`，时间列一律**整数秒**）。

---

## 二、决策

- **L1 —— 令牌是「两个值」不是一个值。** `id`（公开标识，进白名单、进用量统计）+ `secret`（客户端持有的凭据，进 `Authorization` 头）。
  ⚠️ **为什么要分开**：白名单里要放的是**能公开标识调用方**的东西，而客户端手里要握的是**不能公开**的东西。合成一个串的话，客户端每次都得把「身份」也带在身上，白名单的语义就糊了。
- **L2 —— id 格式：`tok_` + 16 个小写 hex。**（`crypto/rand` 取 8 字节）
  ⚠️ **这是兑现 P4-4 的两条义务**：固定前缀 ⇒ 不会长得像 IP；十六进制 ⇒ 不会含斜杠。
- **L3 —— secret：32 字节 `crypto/rand` ⇒ base64url 无 padding（43 字符）。**
  ⚠️ base64url 而不是标准 base64：它不带 `=` / `+` / `/`，进 HTTP 头不会惹事。
- **L4 —— 落库只存 SHA-256 十六进制哈希。** 明文**只在创建那一刻返回一次**，之后谁也拿不回来。
- **L5 —— 用 SHA-256，不用 argon2 / bcrypt。**
  ⚠️ 慢哈希是为「人选的弱口令」设计的；这里的 secret 本身是 256 位随机串，暴力猜没有意义。
  而且**查表要用确定性哈希** —— 慢哈希的盐会让它没法当索引用。
- **L6 —— 请求头：`Authorization: Bearer <secret>`。** scheme **大小写不敏感**（RFC 7235），但**只认 bearer**。
- **L7 —— 鉴权失败一律 401**，错误体 `type=invalid_request_error` / `code=invalid_api_key`，**固定文案**。
  ⚠️ 不把「没这个令牌」/「已吊销」/「格式不对」区分开告诉调用方 —— 那是在给攻击者做免费的探测器。
- **L8 —— 鉴权在 `handleImages` 的最前面**（白名单之前、读请求体之前）。
  ⚠️ 先认「你是谁」，再判「你能不能来」；而且令牌不对的请求**不消耗限流令牌、不领号**（与 P4-4 的 L4 同一个口径）。
- **L9 —— 鉴权是**可选**的**：`ServerOptions.Authenticator == nil` ⇒ 不要求令牌 ⇒ **P4-1~P4-4 的既有行为一个字都不变**。
- **L10 —— 令牌放进 request 的 context**（`WithToken` / `TokenFromContext`）。
  ⚠️ 为什么走 context 而不是改 `WhitelistKeyFunc` / `RateLimitKeyFunc` 的签名：那两个函数是 P4-3/P4-4 已经定好的对外签名，改它就是改别人的契约；context 是 Go 里传「请求级附加信息」的通行做法。
- **L11 —— 白名单按令牌判定：`TokenWhitelistKey` 返回（零地址, token id）。**
  ⚠️ **判定主体只有一种**：要么按 IP（P4-4），要么按令牌（本卡），**一份名单里不混装**。
  这是 P4-4 `whitelistEntry.matches` 的结构决定的（IP 条目要求地址有效，身份条目要求 id 非空）—— 本卡不为此改白名单的实现。
- **L12 —— 限流按令牌分桶：`TokenRateLimitKey` 返回 token id。** 没有令牌时**退化到按 IP**（P4-3 的口径）⇒ 不装鉴权器时限流行为不变。
- **L13 —— 存储契约放 `internal/token` 包的 `Store` 接口**，接口里**不出现实现专有的类型**（不出现 `*sql.DB`、不出现 `[]byte`、不出现 SQL 字符串）⇒ 分布式阶段换 Postgres 时不用重写网关。
- **L14 —— 表 `access_token(id, name, secret_hash, created_at, revoked_at)`**，`id` 主键、`secret_hash` UNIQUE、时间列一律**整数秒**（与 `internal/pool/sqlite` 同口径）。
- **L15 —— 吊销语义**：记 `revoked_at` ⇒ **立刻**失效（不是等 TTL）；**重复吊销不改吊销时刻**；吊销不存在的 id ⇒ `ErrNotFound`。
- **L16 —— `name` 是人类可读的标签**，不参与鉴权、允许重复。
- **L17 —— 给 P4-6（按 apikey 查用量）留口子**：令牌 id 要能一路传到用量记录 ⇒ `TokenFromContext` 就是那个口子。
- **L18 —— 三组错误码不许混**：401/`invalid_api_key`（你是谁）、403/`ip_not_allowed`（你能不能来）、429/`rate_limit_error`（你叫得太勤）。
  ⚠️ **P4-7（对外错误码定稿）要把 401 这一组收进它的表** ⇒ 见 §七。
- **L19 —— 仓库位置**：`internal/token`（本体 + 存储）+ `internal/gateway/token.go`（网关接线）。
  ⚠️ 卡片的「交付物」写的是 `internal/gateway/token.go`；本卡**新增** `internal/token` 包 —— 令牌要落库、要跨节点共享（P5-1），塞进 `internal/gateway` 会让网关包背上数据库的重量。
- **L20 —— 明确不做：创建令牌的「运维入口」**（HTTP 管理端点 / CLI）。
  ⚠️ **理由**：网关**还没有 `cmd/` 入口**（M407），管理面要回答「谁能创建」「admin 密钥怎么下发与轮换」「多节点下由主控创建还是各节点自建」—— 那是「网关 cmd 入口」那张卡与 P5-2 的活。
  ⇒ 本卡交付的是**库级 API**（`token.Service.Create` / `Revoke` / `List`），运维入口记在 §七 的义务里。
- **L21 —— 存储契约的错误语义必须两个实现一致**（修复轮 1 新增）：新增三个 sentinel ——
  `ErrDuplicate`（撞 id / 撞 secret 哈希）、`ErrInvalidSecretHash`（secret 哈希不是 64 位小写 hex）、
  `ErrInvalidTime`（吊销时刻是零值）。
  ⚠️ **为什么要现在钉死**：P5-1 要照抄这个 `Store` 接口去做 Postgres 实现 —— 现在不钉死，那边就会复制出第三种语义。
- **L22 —— 存储层也守「只存哈希」**（修复轮 1 新增）：`Store.Create` 收到不是 64 位小写 hex 的 `SecretHash` ⇒ `ErrInvalidSecretHash`，**直接拒收**。
  ⚠️ **为什么要双保险**：只靠 `Service.Create` 算哈希是**单点** —— `Store` 是导出接口，将来任何绕过 Service 的调用（运维入口、批量导入）都可能把**明文 secret** 写进库。
- **L23 —— 吊销时刻是零值 ⇒ `ErrInvalidTime`，不许「假成功」**（修复轮 1 新增）。
  ⚠️ **为什么**：零值时刻在内存实现里会把零值写回去（= 没吊销）、在 SQLite 里会写成 NULL（= 没吊销），而两个实现都返回 nil（成功）⇒ 调用方拿到「吊销成功」，令牌却**还能用**。
- **L24 —— 时间口径统一为 UTC 整秒**（修复轮 1 新增）：服务层与两个存储实现在**写入前**都把时刻归一到 UTC 整秒。
  ⚠️ **为什么**：内存实现原本保留纳秒、SQLite 截断到秒 ⇒ 两个实现对不齐，「同一套用例跑两个实现」会失真；
  归一后两边的读回值**完全相等**，`Service.Create` 返回的那张令牌也与**读回来的**那张相等。

---

## 三、参考实现（**照抄**）

⚠️ 这几段是**本卡的规格**，不是建议 —— 实现者**逐字照抄**。

### 3.1 `internal/token/token.go` —— **新建（全文照抄）**

```go
// Package token 定义「对外访问令牌」的领域模型与存储契约。
//
// ⚠️ 为什么单独一个包:令牌**不是账号**(账号在 internal/pool),
// 但它要落库、要跨节点共享(P5-1)⇒ 先定接口再定实现,换实现不重写网关。
//
// ⚠️ **明文只在创建那一刻存在一次** —— 存储里只有 SHA-256 哈希。
package token

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// IDPrefix 是令牌 id 的固定前缀。
//
// ⚠️ **必须是固定前缀** —— P4-4 的白名单把「不像 IP 的条目」当精确身份,
// 而含 "/" 的条目会被当网段 ⇒ id **不许含斜杠**、**不许长得像 IP**。
const IDPrefix = "tok_"

// idBytes 是 id 随机部分的字节数(16 个 hex = 64 位)。
const idBytes = 8

// secretBytes 是 secret 的随机字节数(256 位)。
const secretBytes = 32

// secretHashLen 是 secret 哈希的十六进制长度(SHA-256 = 32 字节 = 64 位 hex)。
const secretHashLen = 64

// 令牌相关的 sentinel 错误。
//
// ⚠️ **一个都不能带凭据** —— 尤其不能带 secret 或哈希。
var (
	// ErrNotFound 令牌不存在。
	ErrNotFound = errors.New("令牌不存在")
	// ErrRevoked 令牌已被吊销。
	ErrRevoked = errors.New("令牌已被吊销")
	// ErrInvalidTime 吊销时刻无效(零值)。
	//
	// ⚠️ **零值时刻会让「吊销」静默失效** —— 内存实现会把零值写回去(= 没吊销),
	//   SQLite 实现会写成 NULL(= 没吊销);两个实现都返回 nil(成功)
	//   ⇒ 调用方拿到「假成功」,令牌却**还能用**。
	//   所以这里宁可报错,也不给假成功。
	ErrInvalidTime = errors.New("令牌时刻无效")
	// ErrDuplicate 令牌 id 或 secret 哈希已存在。
	//
	// ⚠️ **两个实现必须给同一个错误** —— 换存储实现不该换语义
	//   (P5-1 的 Postgres 实现要照抄这条)。
	ErrDuplicate = errors.New("令牌已存在")
	// ErrInvalidSecretHash secret 哈希格式不对(不是 64 位小写 hex)。
	//
	// ⚠️ **存储层也要守「只存哈希」** —— 只靠 Service.Create 算哈希是不够的:
	//   Store 是导出接口,任何直接调它的代码都可能把**明文 secret** 写进库。
	ErrInvalidSecretHash = errors.New("令牌 secret 哈希格式不对")
)

// Token 是一个对外访问令牌。
//
// ⚠️ **这里只有哈希,没有明文** —— 明文只在创建那一刻返回一次。
type Token struct {
	// ID 是公开标识(tok_xxx)—— 进白名单、进用量统计。
	ID string
	// Name 是人类可读的标签;**不参与鉴权**。
	Name string
	// SecretHash 是 secret 的 SHA-256 十六进制。
	//
	// ⚠️ **不要整体打印 Token** —— `%+v` 会把哈希带进日志;
	//   要打印就只挑 ID / Name / 时刻这些非凭据字段。
	SecretHash string
	// CreatedAt 是创建时刻。
	CreatedAt time.Time
	// RevokedAt 是吊销时刻;零值 = 没吊销。
	RevokedAt time.Time
}

// Revoked 判断这个令牌是否已吊销。
func (t Token) Revoked() bool { return !t.RevokedAt.IsZero() }

// Store 是令牌存储的契约。
//
// ⚠️ 接口里**不出现实现专有的类型**(不出现 *sql.DB、不出现 []byte、不出现 SQL 字符串)
// ⇒ 分布式阶段换 Postgres 时不用重写网关。
type Store interface {
	// Create 落一条新令牌。
	//
	// ⚠️ **三条契约,两个实现必须一致**:
	//   - id 或 secret_hash 撞了 ⇒ ErrDuplicate;
	//   - secret_hash 不是 64 位小写 hex ⇒ ErrInvalidSecretHash(不许落明文);
	//   - 其它错误按实现自己的方式包装(调用方只用 errors.Is 判上面两个)。
	Create(ctx context.Context, t Token) error
	// GetByHash 按 secret 的哈希取令牌;没有返回 ErrNotFound。
	GetByHash(ctx context.Context, hash string) (Token, error)
	// List 列出全部令牌(按创建时间升序,同刻按 id 排)。
	List(ctx context.Context) ([]Token, error)
	// Revoke 记下吊销时刻。
	//
	// ⚠️ **三条契约,两个实现必须一致**:
	//   - at 是零值 ⇒ ErrInvalidTime(零值会让吊销**静默失效**);
	//   - 令牌不存在 ⇒ ErrNotFound;
	//   - 已经吊销过 ⇒ 返回 nil 且**不改**原来的时刻。
	Revoke(ctx context.Context, id string, at time.Time) error
}

// NewID 造一个令牌 id。
//
// ⚠️ **用 crypto/rand** —— math/rand 的序列可预测 ⇒ 别人能猜到别人的 id。
func NewID() (string, error) {
	b := make([]byte, idBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("生成令牌 id 失败")
	}
	return IDPrefix + hex.EncodeToString(b), nil
}

// NewSecret 造一个令牌明文 secret。
//
// ⚠️ **base64url 无 padding** —— 免得它带上 "=" / "+" / "/" 这类在 HTTP 头里惹事的字符。
func NewSecret() (string, error) {
	b := make([]byte, secretBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("生成令牌 secret 失败")
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashSecret 算 secret 的哈希。
//
// ⚠️ **SHA-256 就够,不要慢哈希** —— secret 本身是 256 位随机串,
// argon2/bcrypt 是为「人选的弱口令」设计的;在这里慢哈希只会把**每个请求**拖慢,
// 而且查表要用确定性哈希,慢哈希的盐会让它没法当索引用。
func HashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// isSecretHash 判断 s 是不是一个合法的 secret 哈希(64 位小写 hex)。
//
// ⚠️ **存储层用它守住「只存哈希」** —— 只靠 Service.Create 算哈希是不够的。
// Store 是导出接口,直接调它的代码可能把明文 secret 写进库。
func isSecretHash(s string) bool {
	if len(s) != secretHashLen {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

// normalizeTime 把时刻归一到 **UTC 整秒**。
//
// ⚠️ **统一口径** —— 存储层的时间列是整数秒。
// 内存实现若留着纳秒,两个实现就对不齐 ⇒「同一套用例跑两个实现」会失真。
// 归一后,内存实现与 SQLite 实现读回的时刻**完全相等**。
//
// ⚠️ **零值原样保留** —— 零值是「没有这个时刻」,不是 1970。
// 归一后若变成别的值,吊销的零值守卫就失效了。
func normalizeTime(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return t.UTC().Truncate(time.Second)
}

// normalizeToken 把令牌的时间字段归一到 UTC 整秒。
//
// ⚠️ **两个存储实现都在写入前归一** —— 否则内存实现(留纳秒)与
// SQLite 实现(整数秒)会对不齐,「同一套用例跑两个实现」这件事就失真了。
func normalizeToken(t Token) Token {
	t.CreatedAt = normalizeTime(t.CreatedAt)
	t.RevokedAt = normalizeTime(t.RevokedAt)
	return t
}

// Service 是令牌的服务面。
type Service struct {
	store Store
	now   func() time.Time
}

// NewService 造令牌服务。
func NewService(store Store, now func() time.Time) (*Service, error) {
	if store == nil {
		return nil, errors.New("令牌服务没有存储")
	}
	if now == nil {
		now = time.Now
	}
	return &Service{store: store, now: now}, nil
}

// Create 造一个新令牌。
//
// ⚠️ **明文只在这里出现一次** —— 返回给调用方之后,存储里只剩哈希。
func (s *Service) Create(ctx context.Context, name string) (Token, string, error) {
	id, err := NewID()
	if err != nil {
		return Token{}, "", err
	}
	secret, err := NewSecret()
	if err != nil {
		return Token{}, "", err
	}
	tok := Token{
		ID:         id,
		Name:       name,
		SecretHash: HashSecret(secret),
		// ⚠️ **归一到 UTC 整秒** —— 与存储层的口径一致,
		//   这样返回给调用方的这张令牌与**读回来的**那张完全相等。
		CreatedAt: normalizeTime(s.now()),
	}
	if err := s.store.Create(ctx, tok); err != nil {
		return Token{}, "", err
	}
	return tok, secret, nil
}

// Revoke 吊销一个令牌。
//
// ⚠️ **吊销是即时的** —— 查得到但已吊销 ⇒ Resolve 返回 ErrRevoked。
func (s *Service) Revoke(ctx context.Context, id string) error {
	if id == "" {
		return ErrNotFound
	}
	// ⚠️ **归一到 UTC 整秒** —— 与存储层的口径一致。
	return s.store.Revoke(ctx, id, normalizeTime(s.now()))
}

// List 列出全部令牌。
func (s *Service) List(ctx context.Context) ([]Token, error) {
	return s.store.List(ctx)
}

// Resolve 按明文 secret 解析出令牌。
//
// ⚠️ **吊销后立刻失效** —— 查得到但已吊销 ⇒ ErrRevoked。
func (s *Service) Resolve(ctx context.Context, secret string) (Token, error) {
	if secret == "" {
		return Token{}, ErrNotFound
	}
	tok, err := s.store.GetByHash(ctx, HashSecret(secret))
	if err != nil {
		return Token{}, err
	}
	if tok.Revoked() {
		return Token{}, ErrRevoked
	}
	return tok, nil
}
```

### 3.2 `internal/token/memory.go` —— **新建（全文照抄）**

```go
package token

import (
	"context"
	"sort"
	"sync"
	"time"
)

// ⚠️ 编译期断言:这个实现必须真的满足 Store —— 少一个方法要到换实现时才暴露。
var _ Store = (*MemoryStore)(nil)

// MemoryStore 是令牌存储的**内存实现**。
//
// ⚠️ **只给测试用** —— 进程一退就没了;生产用 SQLite 实现。
// 但它不是「假实现」:它与 SQLite 实现**共用同一套用例**(token_test.go 里表驱动)。
type MemoryStore struct {
	mu sync.RWMutex
	// byID 是 id ⇒ 令牌。
	byID map[string]Token
	// byHash 是 secret 哈希 ⇒ id。
	byHash map[string]string
}

// NewMemoryStore 造一个空的内存存储。
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		byID:   make(map[string]Token),
		byHash: make(map[string]string),
	}
}

// Create 落一条新令牌。
func (m *MemoryStore) Create(ctx context.Context, t Token) error {
	// ⚠️ **存储层也拒收明文** —— 只靠 Service.Create 算哈希是不够的:
	//   Store 是导出接口,直接调它的代码可能把明文 secret 写进库。
	if !isSecretHash(t.SecretHash) {
		return ErrInvalidSecretHash
	}
	// ⚠️ **写入前归一时间** —— 与 SQLite 实现(整数秒)保持同一口径。
	t = normalizeToken(t)
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.byID[t.ID]; ok {
		return ErrDuplicate
	}
	if _, ok := m.byHash[t.SecretHash]; ok {
		return ErrDuplicate
	}
	m.byID[t.ID] = t
	m.byHash[t.SecretHash] = t.ID
	return nil
}

// GetByHash 按 secret 的哈希取令牌。
func (m *MemoryStore) GetByHash(ctx context.Context, hash string) (Token, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.byHash[hash]
	if !ok {
		return Token{}, ErrNotFound
	}
	return m.byID[id], nil
}

// List 列出全部令牌(按创建时间升序,同刻按 id 排)。
func (m *MemoryStore) List(ctx context.Context) ([]Token, error) {
	m.mu.RLock()
	out := make([]Token, 0, len(m.byID))
	for _, t := range m.byID {
		out = append(out, t)
	}
	m.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

// Revoke 记下吊销时刻。
func (m *MemoryStore) Revoke(ctx context.Context, id string, at time.Time) error {
	// ⚠️ **零值时刻会让吊销静默失效** —— 写回零值 = 令牌没被吊销,
	//   却返回 nil(成功)⇒ 调用方拿到「假成功」。
	//   与 SQLite 实现一致:宁可报错,也不给假成功。
	if at.IsZero() {
		return ErrInvalidTime
	}
	// ⚠️ **写入前归一时间** —— 与 SQLite 实现(整数秒)保持同一口径。
	at = normalizeTime(at)
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.byID[id]
	if !ok {
		return ErrNotFound
	}
	// ⚠️ **重复吊销不改时间** —— 第一次吊销的时刻才是「失效时刻」。
	if !t.RevokedAt.IsZero() {
		return nil
	}
	t.RevokedAt = at
	m.byID[id] = t
	return nil
}
```

### 3.3 `internal/token/sqlite.go` + `internal/token/schema.sql` —— **新建（全文照抄）**

```go
package token

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"time"

	// ⚠️ **具名导入** —— 除了让它的 init 把 "sqlite" 驱动注册进 database/sql,
	//   还要读它的错误码(唯一性约束冲突 ⇒ ErrDuplicate)。
	//   与 internal/pool/sqlite 用同一个驱动,不需要也不应该再注册一次。
	msqlite "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

// driverName 是 modernc 驱动注册的名字。
//
// ⚠️ **与 internal/pool/sqlite 用同一个名字** —— modernc 的驱动在包 init 时
// 注册一次,两个包都用 "sqlite" 是正常的(不需要也不应该再注册一次)。
const driverName = "sqlite"

// SQLite 的约束错误码。
//
// ⚠️ **驱动返回的是扩展码** —— 主码 SQLITE_CONSTRAINT 是 19。
// 而 UNIQUE / PRIMARYKEY 冲突各有自己的扩展码(2067 / 1555)。
const (
	sqliteConstraint           = 19
	sqliteConstraintPrimaryKey = 1555
	sqliteConstraintUnique     = 2067
)

// DefaultDSN 是单机场景推荐的 DSN。
//
// ⚠️ 三个参数缺一不可:
//   - journal_mode(WAL):读写不互相阻塞;
//   - busy_timeout(5000):并发写时等锁而不是立刻报 "database is locked";
//   - _txlock=immediate:所有事务都是**写事务**,避免 SQLite 从事务升级到写锁时的 BUSY 死锁。
const DefaultDSN = "file:tokens.db?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"

// SQLiteStore 是 Store 的 SQLite 实现。
type SQLiteStore struct {
	db *sql.DB
}

// ⚠️ 编译期断言:这个实现必须真的满足 Store —— 少一个方法要到换实现时才暴露。
var _ Store = (*SQLiteStore)(nil)

// OpenSQLite 打开(或创建)一个 SQLite 库,并把 schema 建好。
//
// dsn 为空时用 DefaultDSN;测试传 ":memory:"。
func OpenSQLite(dsn string) (*SQLiteStore, error) {
	if dsn == "" {
		dsn = DefaultDSN
	}
	db, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("打开 sqlite 库: %w", err)
	}
	// ⚠️ 单机场景下把连接数压到 1:SQLite 的写是整库串行的。
	//   ⚠️ `:memory:` 是**每连接一个独立库** ⇒ 连接数必须压到 1,
	//   否则同一个进程会连到好几个互不相干的空库。
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schemaSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("建表: %w", err)
	}
	return &SQLiteStore{db: db}, nil
}

// Close 关闭底层连接。
func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

// Create 落一条新令牌。
func (s *SQLiteStore) Create(ctx context.Context, t Token) error {
	// ⚠️ **存储层也拒收明文** —— 只靠 Service.Create 算哈希是不够的:
	//   Store 是导出接口,直接调它的代码可能把明文 secret 写进库。
	if !isSecretHash(t.SecretHash) {
		return ErrInvalidSecretHash
	}
	// ⚠️ **写入前归一时间** —— 与内存实现保持同一口径。
	t = normalizeToken(t)
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO access_token (id, name, secret_hash, created_at, revoked_at) VALUES (?, ?, ?, ?, ?)`,
		t.ID, t.Name, t.SecretHash, t.CreatedAt.Unix(), nullableTime(t.RevokedAt))
	if err != nil {
		// ⚠️ **撞 id / 撞 secret_hash ⇒ 同一个 sentinel** ——
		//   内存实现也返回 ErrDuplicate,换存储实现不该换语义。
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: %w", ErrDuplicate, err)
		}
		return fmt.Errorf("落令牌: %w", err)
	}
	return nil
}

// GetByHash 按 secret 的哈希取令牌。
func (s *SQLiteStore) GetByHash(ctx context.Context, hash string) (Token, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, name, secret_hash, created_at, revoked_at FROM access_token WHERE secret_hash = ?`, hash)
	tok, err := scanToken(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Token{}, ErrNotFound
		}
		return Token{}, fmt.Errorf("取令牌: %w", err)
	}
	return tok, nil
}

// List 列出全部令牌(按创建时间升序,同刻按 id 排)。
func (s *SQLiteStore) List(ctx context.Context) ([]Token, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, secret_hash, created_at, revoked_at FROM access_token ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("列令牌: %w", err)
	}
	defer rows.Close()
	out := []Token{}
	for rows.Next() {
		tok, err := scanToken(rows)
		if err != nil {
			return nil, fmt.Errorf("列令牌: %w", err)
		}
		out = append(out, tok)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("列令牌: %w", err)
	}
	return out, nil
}

// Revoke 记下吊销时刻。
func (s *SQLiteStore) Revoke(ctx context.Context, id string, at time.Time) error {
	// ⚠️ **零值时刻会让吊销静默失效** —— 零值会写成 NULL = 令牌没被吊销,
	//   却返回 nil(成功)⇒ 调用方拿到「假成功」。
	//   与内存实现一致:宁可报错,也不给假成功。
	if at.IsZero() {
		return ErrInvalidTime
	}
	// ⚠️ **写入前归一时间** —— 与内存实现保持同一口径。
	at = normalizeTime(at)
	// ⚠️ **重复吊销不改时间** —— 第一次吊销的时刻才是「失效时刻」;
	//   所以这里只在 revoked_at 还是 NULL 时才写。
	res, err := s.db.ExecContext(ctx,
		`UPDATE access_token SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, at.Unix(), id)
	if err != nil {
		return fmt.Errorf("吊销令牌: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("吊销令牌: %w", err)
	}
	if n == 0 {
		// 没改到行 ⇒ 要么不存在,要么早就吊销了。
		var exists int
		err = s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM access_token WHERE id = ?`, id).Scan(&exists)
		if err != nil {
			return fmt.Errorf("吊销令牌: %w", err)
		}
		if exists == 0 {
			return ErrNotFound
		}
	}
	return nil
}

// isUniqueViolation 判断 err 是不是「id 主键撞了」或「secret_hash 撞了」。
//
// ⚠️ **只看主码会把 NOT NULL 也算进来** —— 主码 19 是所有约束共用的。
// 所以这里比**扩展码**:1555 = PRIMARYKEY,2067 = UNIQUE。
func isUniqueViolation(err error) bool {
	var se *msqlite.Error
	if !errors.As(err, &se) {
		return false
	}
	code := se.Code()
	if code&0xff != sqliteConstraint {
		return false
	}
	return code == sqliteConstraintPrimaryKey || code == sqliteConstraintUnique
}

// scanner 是 *sql.Row 与 *sql.Rows 的公共部分。
type scanner interface {
	Scan(dest ...any) error
}

// scanToken 把一行扫成 Token。
func scanToken(sc scanner) (Token, error) {
	var (
		tok       Token
		createdAt int64
		revokedAt sql.NullInt64
	)
	if err := sc.Scan(&tok.ID, &tok.Name, &tok.SecretHash, &createdAt, &revokedAt); err != nil {
		return Token{}, err
	}
	tok.CreatedAt = time.Unix(createdAt, 0).UTC()
	if revokedAt.Valid {
		tok.RevokedAt = time.Unix(revokedAt.Int64, 0).UTC()
	}
	return tok, nil
}

// nullableTime 把零值时间转成 SQL NULL。
//
// ⚠️ **零值 ⇒ NULL** —— 「没吊销」和「吊销于 1970-01-01」是两回事。
func nullableTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.Unix()
}
```

`internal/token/schema.sql`：

```sql
-- 对外访问令牌的表。
--
-- ⚠️ **只存哈希,永远不存明文** —— 明文只在创建那一刻返回一次。
-- ⚠️ **id 是主键** —— 它是白名单里的「精确身份」,也是用量统计的归集键。
-- ⚠️ **secret_hash 唯一** —— 两个令牌撞同一个 secret 是不可能的,
-- 但这条 UNIQUE 让「哈希查表」能走索引,也能挡住实现写错时重复落库。
--
-- 所有时间列都是**整数秒**(UNIX 时间戳),与 internal/pool/sqlite 的口径一致。
CREATE TABLE IF NOT EXISTS access_token (
  id          TEXT    PRIMARY KEY,
  name        TEXT    NOT NULL,
  secret_hash TEXT    NOT NULL UNIQUE,
  created_at  INTEGER NOT NULL,
  revoked_at  INTEGER
);
```

### 3.4 `internal/gateway/token.go` —— **新建（全文照抄）**

```go
package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"strings"

	"gptrgtry/internal/token"
)

// 访问令牌鉴权失败时对外的错误类别与机器可读码。
//
// ⚠️ **与白名单 / 限流那两组分开** —— 「你不许来」(403/ip_not_allowed)、
// 「你叫得太勤」(429/rate_limit_error)、「你是谁」(401/invalid_api_key) 是三回事。
//
// ⚠️ **P4-7（对外错误码定稿）要把这一组收进它的表** ⇒ 见方案的「交给下游的义务」。
const (
	// kindInvalidAPIKey 是「令牌缺失或不对」。
	kindInvalidAPIKey = "invalid_request_error"
	// codeInvalidAPIKey 是令牌鉴权失败的机器可读码。
	codeInvalidAPIKey = "invalid_api_key"
)

// errNoToken 表示「这个请求里没有令牌」。
//
// ⚠️ **只给包内用** —— 它不进任何对外的错误文本。
var errNoToken = errors.New("请求里没有访问令牌")

// TokenResolver 把「明文 secret」解析成令牌。
//
// ⚠️ **接口而不是具体类型** —— 测试要能塞假解析器;
//
//	生产实现是 *token.Service(方法名与签名逐字相同)。
type TokenResolver interface {
	// Resolve 按明文 secret 解析令牌;失败返回错误。
	Resolve(ctx context.Context, secret string) (token.Token, error)
}

// TokenAuthenticator 从请求里取访问令牌并校验。
type TokenAuthenticator struct {
	resolver TokenResolver
}

// NewTokenAuthenticator 造鉴权器。
//
// ⚠️ resolver 为 nil ⇒ 造出来也没用(Authenticate 一律失败)⇒ 宁可返回错误。
func NewTokenAuthenticator(resolver TokenResolver) (*TokenAuthenticator, error) {
	if resolver == nil {
		return nil, errors.New("令牌鉴权器没有解析器")
	}
	return &TokenAuthenticator{resolver: resolver}, nil
}

// Authenticate 校验请求里的访问令牌。
//
// ⚠️ **任何失败都只返回 errInvalidToken** —— 不把「没这个令牌」/「已吊销」/
// 「格式不对」区分开告诉调用方,那是在给攻击者做免费的探测器。
func (a *TokenAuthenticator) Authenticate(r *http.Request) (token.Token, error) {
	if a == nil || a.resolver == nil {
		return token.Token{}, errInvalidToken
	}
	secret, ok := BearerSecret(r.Header.Get("Authorization"))
	if !ok {
		return token.Token{}, errInvalidToken
	}
	tok, err := a.resolver.Resolve(r.Context(), secret)
	if err != nil {
		return token.Token{}, errInvalidToken
	}
	return tok, nil
}

// errInvalidToken 是「令牌鉴权没过」的包内错误。
//
// ⚠️ **固定文案** —— 不带 token id、不带 secret、不带哈希。
var errInvalidToken = errors.New("访问令牌无效")

// BearerSecret 从 Authorization 头里取出 secret。
//
// ⚠️ **scheme 大小写不敏感**(RFC 7235)—— "Bearer" 与 "bearer" 都认;
//
//	但**只认 bearer**,别的 scheme 一律不认。
//
// ⚠️ **secret 前后可以有空白** —— 有些客户端会多打一个空格。
func BearerSecret(header string) (string, bool) {
	const prefix = "bearer "
	if len(header) <= len(prefix) {
		return "", false
	}
	if !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", false
	}
	secret := strings.TrimSpace(header[len(prefix):])
	if secret == "" {
		return "", false
	}
	return secret, true
}

// tokenCtxKey 是令牌在 context 里的键。
//
// ⚠️ **用私有空结构体当键** —— 别的包拿不到这个类型 ⇒ 不可能撞键。
type tokenCtxKey struct{}

// WithToken 把令牌放进请求的 context。
//
// ⚠️ **返回新的 request** —— 原 request 的 context 不可改。
func WithToken(r *http.Request, tok token.Token) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), tokenCtxKey{}, tok))
}

// TokenFromContext 从 context 里取令牌。
//
// ⚠️ **这是 P4-6（按 apikey 查用量）的取数口子** —— 用量记账按它归集。
func TokenFromContext(ctx context.Context) (token.Token, bool) {
	tok, ok := ctx.Value(tokenCtxKey{}).(token.Token)
	return tok, ok
}

// TokenWhitelistKey 按**令牌 id**判定白名单。
//
// ⚠️ **认不出令牌 ⇒ 报错 ⇒ 白名单拒绝**(fail-closed)。
// ⚠️ **地址给零值** —— 判定主体只有一种:要么按 IP,要么按令牌,不混装。
func TokenWhitelistKey(r *http.Request) (netip.Addr, string, error) {
	tok, ok := TokenFromContext(r.Context())
	if !ok {
		return netip.Addr{}, "", errNoToken
	}
	return netip.Addr{}, tok.ID, nil
}

// TokenRateLimitKey 按**令牌 id**分桶。
//
// ⚠️ **没有令牌 ⇒ 退化到按 IP**(P4-3 的既有口径)——
//
//	没启用令牌鉴权时,限流行为与本卡之前完全一致。
func TokenRateLimitKey(r *http.Request) string {
	if tok, ok := TokenFromContext(r.Context()); ok {
		return tok.ID
	}
	return defaultRateLimitKey(r)
}

// writeInvalidAPIKey 写一个 401 响应。
//
// ⚠️ **固定文案** —— 不回显 secret、不回显哈希、不回显 token id。
func writeInvalidAPIKey(w http.ResponseWriter) {
	writeJSON(w, http.StatusUnauthorized, ErrorResponse{
		Error: ErrorDetail{
			Message: "访问令牌无效",
			Type:    kindInvalidAPIKey,
			Code:    codeInvalidAPIKey,
		},
	})
}
```

### 3.5 `internal/gateway/server.go` —— **改四处**（其余一个字都不许动）

**① `Server` 结构体加一个字段**（在 `whitelist *Whitelist` 之后）：

```go
	// authenticator 是访问令牌鉴权;nil ⇒ **不要求令牌**(P4-5 之前的行为)。
	authenticator *TokenAuthenticator
```

**② `ServerOptions` 加一个字段**（在 `Whitelist *Whitelist` 之后）：

```go
	// Authenticator 是访问令牌鉴权;nil ⇒ **不要求令牌**。
	//
	// ⚠️ **装了就必须带令牌** —— 鉴权在最前面,令牌不对的请求连白名单都进不去。
	// ⚠️ **不装就是老行为** —— P4-1~P4-4 的既有调用方不受影响。
	Authenticator *TokenAuthenticator
```

**③ `NewServer` 里装配**（`whitelist: opts.Whitelist,` 之后）：

```go
		authenticator: opts.Authenticator,
```

**④ `handleImages` 里把 `ctx` 的捕获挪到鉴权之后** —— **三处编辑，缺一不可**：

- **④-a** **删掉**函数第一行的 `ctx := r.Context()`
  （⚠️ **它捕获的是「还没有令牌」的 context** —— 修复轮 1 的新增，理由见下面）；
- **④-b** 在**函数最前面**（白名单检查之前）插入鉴权块：

```go
	// ⚠️ **鉴权在最前面** —— 令牌不对的请求连白名单都不该进(L12:两道门独立,
	// 但**先后是有讲究的**:先认「你是谁」,再判「你能不能来」)。
	// ⚠️ **令牌一旦装上就是强制的** —— 少了它就没有身份,后面两道门都无从谈起。
	if s.authenticator != nil {
		tok, err := s.authenticator.Authenticate(r)
		if err != nil {
			writeInvalidAPIKey(w)
			return
		}
		// ⚠️ **把令牌放进 context** —— 白名单与限流都从 context 里取它(L8)。
		r = WithToken(r, tok)
	}
```

- **④-c** 在鉴权块**之后**插入：

```go
	// ⚠️ **ctx 在鉴权之后捕获** —— 令牌在 `r.Context()` 里
	// (L10/L17:P4-6 的取数口子就是 `gateway.TokenFromContext(ctx)`)
	// ⇒ 早 capture 会拿不到令牌,用量会静默归不到 token id。
	ctx := r.Context()
```

⚠️ **④-a 与 ④-c 是修复轮 1 新增的**（任务评审 I-1）：
原来 `ctx := r.Context()` 在**鉴权之前** ⇒ `generateAll(ctx, req)` 拿到的是**没有令牌**的 context
⇒ P4-6 拿 `TokenFromContext(ctx)` 会**恒为空** ⇒ 用量**静默归不到 token id**。
⇒ 现在 `ctx` 在**鉴权之后**捕获 ⇒ 传下去的 context **带令牌**。

### 3.6 **不许改**的文件

- `internal/gateway/whitelist.go` / `clientaddr.go` / `limiter.go` / `openai.go` / `images.go` / `scheduler.go`
- `internal/gateway/` 下**既有的六个测试文件**（`server_test.go` / `images_test.go` / `limiter_test.go` / `openai_test.go` / `clientaddr_test.go` / `whitelist_test.go`）
- `internal/pool/**`、`internal/imgapi/**`、`internal/httpclient/**`、`internal/util/**`
- `go.mod` / `go.sum`

⚠️ `modernc.org/sqlite` **已经在 `go.mod` 里**（`internal/pool/sqlite` 在用）⇒ **不许** `go get`、不许改 `go.mod` / `go.sum`。

---

## 四、端到端链路（本卡要证明的那条）

1. **建令牌**：运维调 `token.Service.Create(ctx, "给客户 A")`
   ⇒ 拿到 `Token{ID: "tok_1a2b…"}` 与**明文 secret**（只此一次）。
   ⇒ **id 写进白名单**（当精确身份条目），**secret 交给客户端**。
2. **客户端请求**：`POST /v1/images/generations`，头 `Authorization: Bearer <secret>`。
3. **网关鉴权**（第一步）：`BearerSecret` 剥 scheme ⇒ `token.Service.Resolve` 算 SHA-256 查 `access_token`
   ⇒ 得到 `Token{ID}`；**查不到 / 已吊销 / 头不对 ⇒ 401**（`invalid_api_key`）。
4. **令牌进 context**：`r = WithToken(r, tok)`。
5. **白名单**（第二步）：`TokenWhitelistKey(r)` ⇒ `(零地址, tok.ID)` ⇒ 名单里有这个 id 吗？
   ⇒ 没有 ⇒ **403**（`ip_not_allowed`，P4-4 的那组码不许换）。
6. **限流**（第三步）：`TokenRateLimitKey(r)` ⇒ `tok.ID` ⇒ **每个令牌一个桶**；超额 ⇒ **429**。
7. **取号、生图、回包**（与 P4-1/P4-2 完全一样，本卡不碰）。

⚠️ **三道门的顺序就是 L8 定的**：鉴权 → 白名单 → 限流。
⚠️ **401 与 403 都不消耗限流令牌、不领号**（P4-4 的 L4 口径，401 也照此办理）。


## 五、测试用例表（**逐条都要有**）

### 5.1 用例表

| 编号 | 讲什么 | 在哪儿 | 钉住什么 | 破了会红在哪 |
|---|---|---|---|---|
| T45.1 | 令牌 id 形如 `tok_` + 16 个小写 hex，**不含斜杠**、**不像 IP** | `internal/token/token_test.go`:`TestIDFormat` | L2（兑现 P4-4 的两条义务） | 前缀/长度/字符集断言失败 |
| T45.2 | secret 是 43 字符 base64url（无 `=` `+` `/`），**每次都不一样** | `internal/token/token_test.go`:`TestSecretFormat` | L3 | 长度/字符集/重复断言失败 |
| T45.3 | 哈希是 64 位十六进制，**不等于明文**，且稳定 | `internal/token/token_test.go`:`TestHashSecret` | L5 | 「哈希等于明文」断言失败 |
| T45.4 | 创建返回明文 secret，**存储里只有哈希** | `internal/token/token_test.go`:`TestStoreSuite` | L1/L4 | 「令牌里存的是明文」断言失败 |
| T45.5 | 存储里**任何字段**都不含明文 secret（`SecretHash` 一栏另查「是合法哈希、且不是明文」） | `internal/token/token_test.go`:`TestStoreSuite` | L4 | 字段含明文 ⇒ 失败 |
| T45.6 | 按明文解析 ⇒ 得到**同一个 id** | `internal/token/token_test.go`:`TestStoreSuite` | L1 | id 对不上 ⇒ 失败 |
| T45.7 | 错的 secret / 空 secret ⇒ `ErrNotFound` | `internal/token/token_test.go`:`TestStoreSuite` | L4 | 错误类型断言失败 |
| T45.8 | **吊销后立刻失效** ⇒ `ErrRevoked` | `internal/token/token_test.go`:`TestStoreSuite` | L15 | 错误类型断言失败 |
| T45.9 | **重复吊销不改吊销时刻**（两次吊销发生在不同时刻） | `internal/token/token_test.go`:`TestStoreSuite` | L15 | 时刻变了 ⇒ 失败 |
| T45.10 | 吊销不存在的 id ⇒ `ErrNotFound` | `internal/token/token_test.go`:`TestStoreSuite` | L15 | 错误类型断言失败 |
| T45.11 | 多次创建的 id 与 secret **互不相同** | `internal/token/token_test.go`:`TestServiceCreateIsUnique` | L2/L3 | 重复断言失败 |
| T45.12 | 没有存储 ⇒ 造不出服务 | `internal/token/token_test.go`:`TestServiceNeedsStore` | L13 | 造出了服务 ⇒ 失败 |
| T45.13 | 带对令牌的请求**照常生图**（200） | `internal/gateway/token_test.go`:`TestAuthValidToken` | L6/L8 | 状态码不是 200 |
| T45.14 | scheme **大小写不敏感**（`Bearer`/`bearer`/`BEARER`/`BeArEr` 都认） | `internal/gateway/token_test.go`:`TestAuthSchemeIsCaseInsensitive` | L6 | 状态码不是 200 |
| T45.15 | 缺头 / 非 bearer / 空 bearer / 未知 secret / **已吊销** ⇒ 一律 **401** | `internal/gateway/token_test.go`:`TestAuthRejects` | L6/L7/L15 | 状态码不是 401 |
| T45.16 | 401 正文**不含** secret / 哈希 / id，且 `type`/`code` 正确 | `internal/gateway/token_test.go`:`TestAuthErrorBodyLeaksNothing` | L7 | 正文含敏感内容 ⇒ 失败 |
| T45.17 | **不装**鉴权器 ⇒ 行为与本卡之前**完全一致**（200） | `internal/gateway/token_test.go`:`TestAuthOptional` | L9 | 状态码不是 200 |
| T45.18 | 令牌不对 ⇒ **401**（不是 403）—— 鉴权在白名单**之前** | `internal/gateway/token_test.go`:`TestAuthBeforeWhitelist` | L8 | 状态码是 403 |
| T45.19 | 白名单**按令牌 id** 判定：名单内 ⇒ 200，名单外 ⇒ 403 | `internal/gateway/token_test.go`:`TestWhitelistByToken` | L11 | 名单内不是 200 / 名单外不是 403 |
| T45.20 | 限流**按令牌分桶**：甲超额不影响乙 | `internal/gateway/token_test.go`:`TestRateLimitPerToken` | L12 | 乙被连带 ⇒ 429 |
| T45.21 | 401 的请求**不消耗限流令牌**（一个桶都不建） | `internal/gateway/token_test.go`:`TestAuthFailureDoesNotConsumeLimiter` | L8 | 建了桶 ⇒ 失败 |
| T45.22 | `BearerSecret` 的边界（空头、`Basic`、`BearerXabc`、多余空白） | `internal/gateway/token_test.go`:`TestBearerSecret` | L6 | 取值/布尔断言失败 |
| T45.23 | 令牌能进 context 也能取回来 | `internal/gateway/token_test.go`:`TestTokenFromContext` | L10/L17 | 取不到 / id 对不上 |
| T45.32 | 鉴权后的令牌**一路传到下游**拿到的 context 里（`generateAll` 收到的那个 `ctx` 必须**带令牌**） | `internal/gateway/token_test.go`:`TestTokenReachesDownstreamContext` | L10/L17 | `ctx` 早 capture ⇒ 下游拿不到令牌 ⇒ 断言失败 |
| T45.24 | 存储层**撞 id** ⇒ `ErrDuplicate` | `internal/token/token_test.go`:`TestStoreSuite` | L21 | 错误类型断言失败 |
| T45.25 | 存储层**撞 secret 哈希** ⇒ `ErrDuplicate` | `internal/token/token_test.go`:`TestStoreSuite` | L21 | 错误类型断言失败 |
| T45.26 | 存储层收到**非哈希**的 `SecretHash` ⇒ `ErrInvalidSecretHash`，且**没落库** | `internal/token/token_test.go`:`TestStoreSuite` | L22 | 错误类型断言失败 / 明文落库 ⇒ 失败 |
| T45.27 | 存储层用**零值时刻**吊销 ⇒ `ErrInvalidTime`，且**令牌既没被吊销、也没失效** | `internal/token/token_test.go`:`TestStoreSuite` | L23 | 错误类型断言失败 |
| T45.28 | 时间口径统一为 **UTC 整秒**：创建时刻无纳秒、时区是 UTC，**读回来的**与**返回的**完全相等 | `internal/token/token_test.go`:`TestStoreSuite` | L24 | 时刻口径断言失败 |
| T45.29 | 唯一性冲突的判定**精确到扩展码**：NOT NULL 冲突**不算**唯一性冲突，主键 / UNIQUE 冲突才算 | `internal/token/token_test.go`:`TestSQLiteUniqueViolationIsPrecise` | L21 | NOT NULL 被误判成 `ErrDuplicate` ⇒ 断言失败 |
| T45.30 | **存储层自己**在写入前归一时间（**绕开 Service 直连 Store**）：截掉纳秒、时区归 UTC | `internal/token/token_test.go`:`TestStoreSuite` | L24 | 存储层没归一 ⇒ 时刻口径断言失败 |
| T45.31 | **吊销时刻**也在**存储层**归一到 UTC 整秒（**绕开 Service 直连 Store** 调 `Revoke`） | `internal/token/token_test.go`:`TestStoreSuite` | L24 | 存储层没归一 ⇒ 时刻口径断言失败 |

⚠️ **T45.4~T45.10 与 T45.24~T45.28 与 T45.30 与 T45.31 是「两个实现共用的一套」** —— 内存实现与 SQLite 实现**跑同一份用例**
（`TestStoreSuite` 里 `t.Run("内存实现", …)` 与 `t.Run("SQLite 实现", …)`）⇒ 换实现不许偷偷改语义。
⚠️ **T45.24~T45.27 与 T45.30 与 T45.31 走的是 `Store` 层**（不是 Service 层）—— 它们钉的是**存储契约**，
所以 `runStoreSuite` 里把 `store` 句柄单独留着，服务层绕不过它们。
⚠️ **T45.30 与 T45.31 必须绕开 Service** —— 走 Service 的话归一在服务层就做完了，存储层那半截**观测不到**
（这正是它们要补的那个缺口）；**T45.29 只跑 SQLite 实现**（扩展码是驱动的行为，内存实现没有对应物）。

### 5.2 **不许改**的既有用例

- `internal/gateway/server_test.go` / `images_test.go` / `limiter_test.go` / `openai_test.go` / `clientaddr_test.go` / `whitelist_test.go`
  —— **一个字都不许改**（本卡只**新增** `internal/gateway/token_test.go` 与 `internal/token/token_test.go`）。
  ⚠️ 特别地：P4-4 的 `TestWhitelistMatchesExactIdentity`（T44.20）**不许动** —— 它证明的正是「非 IP 条目当精确身份」这条通道。
- `internal/pool/**` 与 `internal/imgapi/**` 的全部既有用例。

### 5.3 `internal/token/token_test.go` —— **新建（全文照抄）**

```go
package token

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// fixedNow 是测试用的固定时刻。
var fixedNow = time.Unix(1700000000, 0).UTC()

// TestIDFormat —— T45.1:令牌 id 必须是 `tok_` + 16 个小写 hex。
//
// ⚠️ **这是 P4-4 交给本卡的两条义务之一**:
//   - 不许含斜杠(含 "/" 的白名单条目会被当网段);
//   - 不许长得像 IP(否则会被当精确 IP 条目)。
func TestIDFormat(t *testing.T) {
	for i := 0; i < 50; i++ {
		id, err := NewID()
		if err != nil {
			t.Fatalf("造 id: %v", err)
		}
		if !strings.HasPrefix(id, IDPrefix) {
			t.Fatalf("id 没有前缀 %q: %q", IDPrefix, id)
		}
		if strings.Contains(id, "/") {
			t.Fatalf("id 含斜杠: %q", id)
		}
		body := strings.TrimPrefix(id, IDPrefix)
		if len(body) != 16 {
			t.Fatalf("id 随机部分长度 = %d,想要 16: %q", len(body), id)
		}
		for _, c := range body {
			if !strings.ContainsRune("0123456789abcdef", c) {
				t.Fatalf("id 含非小写 hex 字符 %q: %q", c, id)
			}
		}
	}
}

// TestSecretFormat —— T45.2:secret 是 256 位随机(base64url 无 padding),每次都不一样。
func TestSecretFormat(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		s, err := NewSecret()
		if err != nil {
			t.Fatalf("造 secret: %v", err)
		}
		if len(s) != 43 {
			t.Fatalf("secret 长度 = %d,想要 43: %q", len(s), s)
		}
		if strings.ContainsAny(s, "=+/") {
			t.Fatalf("secret 含不该有的字符: %q", s)
		}
		if seen[s] {
			t.Fatalf("secret 重复了: %q", s)
		}
		seen[s] = true
	}
}

// TestHashSecret —— T45.3:哈希是 SHA-256 十六进制,且**不等于明文**。
func TestHashSecret(t *testing.T) {
	s, err := NewSecret()
	if err != nil {
		t.Fatalf("造 secret: %v", err)
	}
	h := HashSecret(s)
	if h == s {
		t.Fatalf("哈希等于明文")
	}
	if len(h) != 64 {
		t.Fatalf("哈希长度 = %d,想要 64: %q", len(h), h)
	}
	if h != HashSecret(s) {
		t.Fatalf("同一个 secret 两次哈希不同")
	}
	if h == HashSecret(s+"x") {
		t.Fatalf("不同的 secret 哈希相同")
	}
}

// TestStoreSuite —— T45.4~T45.10 + T45.24~T45.28:内存实现与 SQLite 实现**共用同一套用例**。
func TestStoreSuite(t *testing.T) {
	t.Run("内存实现", func(t *testing.T) {
		runStoreSuite(t, func(t *testing.T) Store { return NewMemoryStore() })
	})
	t.Run("SQLite 实现", func(t *testing.T) {
		runStoreSuite(t, func(t *testing.T) Store {
			s, err := OpenSQLite(":memory:")
			if err != nil {
				t.Fatalf("开 sqlite: %v", err)
			}
			t.Cleanup(func() { _ = s.Close() })
			return s
		})
	})
}

// runStoreSuite 是两个实现共用的那套用例。
func runStoreSuite(t *testing.T, open func(t *testing.T) Store) {
	t.Helper()
	ctx := context.Background()

	// ⚠️ **时钟是可变的** —— T45.9 要证明「重复吊销不改时刻」,
	// 那就得让两次吊销发生在**不同时刻**。
	now := fixedNow
	// ⚠️ **存储句柄单独留着** —— T45.24~T45.27 钉的是 **Store 层**的契约,
	//   走 Service 层就绕过了它们。
	store := open(t)
	svc, err := NewService(store, func() time.Time { return now })
	if err != nil {
		t.Fatalf("造服务: %v", err)
	}

	// T45.4:创建返回明文 secret 与 id,存储里只有哈希。
	tok, secret, err := svc.Create(ctx, "给测试用")
	if err != nil {
		t.Fatalf("创建令牌: %v", err)
	}
	if secret == "" {
		t.Fatalf("secret 是空的")
	}
	if tok.SecretHash == secret {
		t.Fatalf("令牌里存的是明文")
	}
	if tok.SecretHash != HashSecret(secret) {
		t.Fatalf("令牌里的哈希不对")
	}
	if !tok.CreatedAt.Equal(fixedNow) {
		t.Fatalf("创建时刻 = %v,想要 %v", tok.CreatedAt, fixedNow)
	}
	if tok.Revoked() {
		t.Fatalf("新令牌不该是已吊销的")
	}

	// T45.5:存储里任何字段都不含明文。
	list, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("列令牌: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("列出了 %d 个令牌,想要 1 个", len(list))
	}
	for _, f := range []string{list[0].ID, list[0].Name} {
		if strings.Contains(f, secret) {
			t.Fatalf("存储里有字段含明文 secret")
		}
	}
	// ⚠️ **SecretHash 这一栏单独查** —— 64 位 hex 里几乎不可能嵌进 43 位 base64url,
	//   「含明文」这个断言在它身上近乎恒真;真正要钉的是「它是哈希、且不是明文」。
	if list[0].SecretHash == secret {
		t.Fatalf("存储里的 SecretHash 就是明文")
	}
	if !isSecretHash(list[0].SecretHash) {
		t.Fatalf("存储里的 SecretHash 不是合法哈希: %q", list[0].SecretHash)
	}

	// T45.6:按明文解析 ⇒ 得到同一个 id。
	got, err := svc.Resolve(ctx, secret)
	if err != nil {
		t.Fatalf("解析令牌: %v", err)
	}
	if got.ID != tok.ID {
		t.Fatalf("解析出的 id = %q,想要 %q", got.ID, tok.ID)
	}

	// T45.7:错误的 secret ⇒ ErrNotFound。
	if _, err := svc.Resolve(ctx, secret+"x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("错 secret 的错误 = %v,想要 ErrNotFound", err)
	}
	if _, err := svc.Resolve(ctx, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("空 secret 的错误 = %v,想要 ErrNotFound", err)
	}

	// T45.8:吊销后解析 ⇒ ErrRevoked。
	if err := svc.Revoke(ctx, tok.ID); err != nil {
		t.Fatalf("吊销令牌: %v", err)
	}
	if _, err := svc.Resolve(ctx, secret); !errors.Is(err, ErrRevoked) {
		t.Fatalf("吊销后的错误 = %v,想要 ErrRevoked", err)
	}

	// T45.9:重复吊销不改「失效时刻」。
	after, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("列令牌: %v", err)
	}
	first := after[0].RevokedAt
	now = fixedNow.Add(time.Minute)
	if err := svc.Revoke(ctx, tok.ID); err != nil {
		t.Fatalf("重复吊销: %v", err)
	}
	after2, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("列令牌: %v", err)
	}
	if !after2[0].RevokedAt.Equal(first) {
		t.Fatalf("重复吊销改了吊销时刻: %v ⇒ %v", first, after2[0].RevokedAt)
	}

	// T45.10:吊销不存在的 id ⇒ ErrNotFound。
	if err := svc.Revoke(ctx, "tok_0000000000000000"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("吊销不存在的令牌 = %v,想要 ErrNotFound", err)
	}

	// T45.24:撞 id ⇒ ErrDuplicate。
	// ⚠️ **两个实现必须给同一个错误** —— 换存储实现不该换语义。
	dupID := Token{ID: tok.ID, Name: "撞 id", SecretHash: HashSecret("撞 id 用的")}
	if err := store.Create(ctx, dupID); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("撞 id 的错误 = %v,想要 ErrDuplicate", err)
	}

	// T45.25:撞 secret 哈希 ⇒ ErrDuplicate。
	dupHash := Token{ID: "tok_1111111111111111", Name: "撞哈希", SecretHash: tok.SecretHash}
	if err := store.Create(ctx, dupHash); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("撞哈希的错误 = %v,想要 ErrDuplicate", err)
	}

	// T45.26:secret 哈希不是 64 位小写 hex ⇒ ErrInvalidSecretHash(存储层不许落明文)。
	plain := Token{ID: "tok_2222222222222222", Name: "明文", SecretHash: "THIS-IS-PLAINTEXT-NOT-A-HASH"}
	if err := store.Create(ctx, plain); !errors.Is(err, ErrInvalidSecretHash) {
		t.Fatalf("落明文的错误 = %v,想要 ErrInvalidSecretHash", err)
	}
	afterPlain, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("列令牌: %v", err)
	}
	for _, tk := range afterPlain {
		if tk.SecretHash == plain.SecretHash {
			t.Fatalf("明文被落进存储了")
		}
	}

	// T45.27:吊销时刻是零值 ⇒ ErrInvalidTime(不许「假成功」)。
	live, liveSecret, err := svc.Create(ctx, "还没吊销的")
	if err != nil {
		t.Fatalf("创建令牌: %v", err)
	}
	if err := store.Revoke(ctx, live.ID, time.Time{}); !errors.Is(err, ErrInvalidTime) {
		t.Fatalf("零值时刻吊销的错误 = %v,想要 ErrInvalidTime", err)
	}
	// ⚠️ **零值时刻不许把令牌变成已吊销,也不许让它失效** ——
	//   「假成功」比报错更危险。
	if _, err := svc.Resolve(ctx, liveSecret); err != nil {
		t.Fatalf("零值时刻吊销后令牌不该失效: %v", err)
	}
	if live.Revoked() {
		t.Fatalf("零值时刻吊销后令牌被标成已吊销了")
	}

	// T45.28:时间口径统一为 **UTC 整秒** —— 两个实现读回的时刻必须一致。
	now = time.Unix(1700000000, 123456789).In(time.FixedZone("东八区", 8*3600))
	precise, _, err := svc.Create(ctx, "带纳秒")
	if err != nil {
		t.Fatalf("创建令牌: %v", err)
	}
	if precise.CreatedAt.Nanosecond() != 0 {
		t.Fatalf("创建时刻带纳秒 = %v", precise.CreatedAt)
	}
	if precise.CreatedAt.Location() != time.UTC {
		t.Fatalf("创建时刻不是 UTC = %v", precise.CreatedAt.Location())
	}
	list3, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("列令牌: %v", err)
	}
	var readBack Token
	for _, tk := range list3 {
		if tk.ID == precise.ID {
			readBack = tk
		}
	}
	if readBack.ID == "" {
		t.Fatalf("读回不到刚建的令牌")
	}
	if !readBack.CreatedAt.Equal(precise.CreatedAt) {
		t.Fatalf("读回的时刻 = %v,想要 %v", readBack.CreatedAt, precise.CreatedAt)
	}
	if readBack.CreatedAt.Nanosecond() != 0 || readBack.CreatedAt.Location() != time.UTC {
		t.Fatalf("读回的时刻口径不对 = %v", readBack.CreatedAt)
	}

	// T45.30:存储层**自己**也要在写入前归一时间。
	// ⚠️ **必须绕过 Service 直连 Store** —— 走 Service 的话归一在服务层就做完了,
	//   存储层那半截永远不会被观测到。
	raw := Token{
		ID:         "tok_4444444444444444",
		Name:       "直接写存储",
		SecretHash: HashSecret("直接写存储"),
		CreatedAt:  time.Unix(1700000000, 123456789).In(time.FixedZone("东八区", 8*3600)),
	}
	if err := store.Create(ctx, raw); err != nil {
		t.Fatalf("直接写存储: %v", err)
	}
	readRaw, err := store.GetByHash(ctx, raw.SecretHash)
	if err != nil {
		t.Fatalf("读回刚写的令牌: %v", err)
	}
	if readRaw.CreatedAt.Nanosecond() != 0 {
		t.Fatalf("存储层没把纳秒截掉 = %v", readRaw.CreatedAt)
	}
	if readRaw.CreatedAt.Location() != time.UTC {
		t.Fatalf("存储层没归一时区 = %v", readRaw.CreatedAt.Location())
	}
	if !readRaw.CreatedAt.Equal(time.Unix(1700000000, 0).UTC()) {
		t.Fatalf("存储层归一后的时刻 = %v,想要 %v", readRaw.CreatedAt, time.Unix(1700000000, 0).UTC())
	}

	// T45.31:吊销时刻也要在**存储层**归一到 UTC 整秒。
	// ⚠️ **必须直连 Store** —— 走 Service 的话归一在服务层就做完了,
	//   存储层那半截永远不会被观测到。
	revokeRaw := Token{
		ID:         "tok_6666666666666666",
		Name:       "直接吊销",
		SecretHash: HashSecret("直接吊销"),
		CreatedAt:  time.Unix(1700000001, 0).UTC(),
	}
	if err := store.Create(ctx, revokeRaw); err != nil {
		t.Fatalf("落待吊销的令牌: %v", err)
	}
	revokeAt := time.Unix(1700000002, 987654321).In(time.FixedZone("东八区", 8*3600))
	if err := store.Revoke(ctx, revokeRaw.ID, revokeAt); err != nil {
		t.Fatalf("直接吊销: %v", err)
	}
	readRevoked, err := store.GetByHash(ctx, revokeRaw.SecretHash)
	if err != nil {
		t.Fatalf("读回被吊销的令牌: %v", err)
	}
	if readRevoked.RevokedAt.Nanosecond() != 0 {
		t.Fatalf("存储层没把吊销时刻的纳秒截掉 = %v", readRevoked.RevokedAt)
	}
	if readRevoked.RevokedAt.Location() != time.UTC {
		t.Fatalf("存储层没把吊销时刻的时区归到 UTC = %v", readRevoked.RevokedAt.Location())
	}
	if !readRevoked.RevokedAt.Equal(time.Unix(1700000002, 0).UTC()) {
		t.Fatalf("存储层归一后的吊销时刻 = %v,想要 %v", readRevoked.RevokedAt, time.Unix(1700000002, 0).UTC())
	}
}

// TestSQLiteUniqueViolationIsPrecise —— T45.29:唯一性冲突的判定必须**精确到扩展码**。
//
// ⚠️ **为什么钉这条** —— 主码 SQLITE_CONSTRAINT(19) 是**所有约束共用**的。
// NOT NULL=1299、CHECK=275、UNIQUE=2067、PRIMARYKEY=1555,低 8 位全都是 19。
// 只比主码的话,NOT NULL 冲突会被误报成「令牌已存在」。
func TestSQLiteUniqueViolationIsPrecise(t *testing.T) {
	s, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("开 sqlite: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	// ① **NOT NULL 冲突** —— name 列是 NOT NULL,这里直接绕过 Go 侧塞一个 NULL。
	_, err = s.db.Exec(
		`INSERT INTO access_token (id, name, secret_hash, created_at, revoked_at) VALUES (?, NULL, ?, ?, ?)`,
		"tok_3333333333333333", HashSecret("塞 NULL 的"), 1700000000, nil)
	if err == nil {
		t.Fatalf("没触发 NOT NULL 约束冲突")
	}
	if isUniqueViolation(err) {
		t.Fatalf("NOT NULL 冲突被误判成唯一性冲突: %v", err)
	}

	// ② **PRIMARYKEY 冲突** —— 撞 id。
	first := Token{
		ID:         "tok_4444444444444444",
		Name:       "先来的",
		SecretHash: HashSecret("先来的"),
		CreatedAt:  time.Unix(1700000000, 0).UTC(),
	}
	if err := s.Create(context.Background(), first); err != nil {
		t.Fatalf("落第一条: %v", err)
	}
	_, err = s.db.Exec(
		`INSERT INTO access_token (id, name, secret_hash, created_at, revoked_at) VALUES (?, ?, ?, ?, ?)`,
		first.ID, "后来的", HashSecret("后来的"), 1700000000, nil)
	if err == nil {
		t.Fatalf("没触发主键冲突")
	}
	if !isUniqueViolation(err) {
		t.Fatalf("主键冲突没被认出来: %v", err)
	}

	// ③ **UNIQUE 冲突** —— 撞 secret_hash。
	_, err = s.db.Exec(
		`INSERT INTO access_token (id, name, secret_hash, created_at, revoked_at) VALUES (?, ?, ?, ?, ?)`,
		"tok_5555555555555555", "撞哈希的", first.SecretHash, 1700000000, nil)
	if err == nil {
		t.Fatalf("没触发唯一性冲突")
	}
	if !isUniqueViolation(err) {
		t.Fatalf("唯一性冲突没被认出来: %v", err)
	}
}

// TestServiceCreateIsUnique —— T45.11:多次创建的 id 与 secret 都互不相同。
func TestServiceCreateIsUnique(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(NewMemoryStore(), func() time.Time { return fixedNow })
	if err != nil {
		t.Fatalf("造服务: %v", err)
	}
	ids := map[string]bool{}
	secrets := map[string]bool{}
	for i := 0; i < 100; i++ {
		tok, secret, err := svc.Create(ctx, "批量")
		if err != nil {
			t.Fatalf("创建令牌: %v", err)
		}
		if ids[tok.ID] {
			t.Fatalf("id 重复: %q", tok.ID)
		}
		if secrets[secret] {
			t.Fatalf("secret 重复")
		}
		ids[tok.ID] = true
		secrets[secret] = true
	}
}

// TestServiceNeedsStore —— T45.12:没有存储 ⇒ 造不出服务。
func TestServiceNeedsStore(t *testing.T) {
	if _, err := NewService(nil, nil); err == nil {
		t.Fatalf("没有存储却造出了服务")
	}
}
```

### 5.4 `internal/gateway/token_test.go` —— **新建（全文照抄）**

⚠️ 这份测试**复用** `server_test.go` 里已有的 `fakePool` / `fakeImageClient` / `okFactory` / `postJSON` / `fixedNow`
⇒ **不要**在 `token_test.go` 里再定义一遍（会重复定义 ⇒ 编译不过）。

```go
package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/pool"
	"gptrgtry/internal/token"
)

// newTokenService 造一个令牌服务(内存存储 + 固定时钟)。
func newTokenService(t *testing.T) *token.Service {
	t.Helper()
	svc, err := token.NewService(token.NewMemoryStore(), func() time.Time { return fixedNow })
	if err != nil {
		t.Fatalf("造令牌服务: %v", err)
	}
	return svc
}

// newAuthServer 造一个「要令牌」的网关。
func newAuthServer(t *testing.T, svc *token.Service, opts ServerOptions) *Server {
	t.Helper()
	auth, err := NewTokenAuthenticator(svc)
	if err != nil {
		t.Fatalf("造鉴权器: %v", err)
	}
	opts.Authenticator = auth
	client := &fakeImageClient{result: &imgapi.Result{Images: []imgapi.Image{{Data: []byte{1, 2, 3}}}}}
	p := &fakePool{account: pool.Account{ID: 7}}
	opts.Now = func() time.Time { return fixedNow }
	s, err := NewServer(p, okFactory(client), opts)
	if err != nil {
		t.Fatalf("造网关: %v", err)
	}
	return s
}

// postAuth 发一次带 Authorization 头的 POST。
func postAuth(t *testing.T, s *Server, header string, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, ImagesPath, strings.NewReader(body))
	if header != "" {
		req.Header.Set("Authorization", header)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

// makeToken 造一个令牌,返回 (令牌, 明文 secret)。
func makeToken(t *testing.T, svc *token.Service, name string) (token.Token, string) {
	t.Helper()
	tok, secret, err := svc.Create(t.Context(), name)
	if err != nil {
		t.Fatalf("创建令牌: %v", err)
	}
	return tok, secret
}

// TestAuthValidToken —— T45.13:带对令牌的请求照常生图。
func TestAuthValidToken(t *testing.T) {
	svc := newTokenService(t)
	_, secret := makeToken(t, svc, "给测试用")
	s := newAuthServer(t, svc, ServerOptions{})

	rec := postAuth(t, s, "Bearer "+secret, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200;正文: %s", rec.Code, rec.Body.String())
	}
}

// TestAuthSchemeIsCaseInsensitive —— T45.14:scheme 大小写不敏感(RFC 7235)。
func TestAuthSchemeIsCaseInsensitive(t *testing.T) {
	svc := newTokenService(t)
	_, secret := makeToken(t, svc, "给测试用")
	s := newAuthServer(t, svc, ServerOptions{})

	for _, scheme := range []string{"Bearer", "bearer", "BEARER", "BeArEr"} {
		rec := postAuth(t, s, scheme+" "+secret, `{"prompt":"一只猫"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("scheme = %q 时状态码 = %d,想要 200", scheme, rec.Code)
		}
	}
}

// TestAuthRejects —— T45.15:各种不对的令牌一律 401。
func TestAuthRejects(t *testing.T) {
	svc := newTokenService(t)
	revoked, revokedSecret := makeToken(t, svc, "要吊销的")
	if err := svc.Revoke(t.Context(), revoked.ID); err != nil {
		t.Fatalf("吊销令牌: %v", err)
	}
	s := newAuthServer(t, svc, ServerOptions{})

	cases := []struct {
		name   string
		header string
	}{
		{"没有 Authorization 头", ""},
		{"不是 bearer", "Basic dXNlcjpwYXNz"},
		{"bearer 后面是空的", "Bearer "},
		{"只有 bearer 这个词", "Bearer"},
		{"未知 secret", "Bearer tok_not_a_real_secret"},
		{"已吊销的令牌", "Bearer " + revokedSecret},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := postAuth(t, s, c.header, `{"prompt":"一只猫"}`)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("状态码 = %d,想要 401;正文: %s", rec.Code, rec.Body.String())
			}
		})
	}
}

// TestAuthErrorBodyLeaksNothing —— T45.16:401 正文**不含** secret / 哈希 / id。
func TestAuthErrorBodyLeaksNothing(t *testing.T) {
	svc := newTokenService(t)
	tok, secret := makeToken(t, svc, "给测试用")
	s := newAuthServer(t, svc, ServerOptions{})

	rec := postAuth(t, s, "Bearer "+secret+"x", `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d,想要 401", rec.Code)
	}
	body := rec.Body.String()
	for _, secretish := range []string{secret, tok.SecretHash, tok.ID} {
		if strings.Contains(body, secretish) {
			t.Fatalf("401 正文里含敏感内容 %q: %s", secretish, body)
		}
	}
	var resp ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解响应体: %v", err)
	}
	if resp.Error.Type != kindInvalidAPIKey || resp.Error.Code != codeInvalidAPIKey {
		t.Fatalf("type/code = %q/%q,想要 %q/%q", resp.Error.Type, resp.Error.Code, kindInvalidAPIKey, codeInvalidAPIKey)
	}
}

// TestAuthOptional —— T45.17:不装鉴权器 ⇒ 行为与本卡之前完全一致。
func TestAuthOptional(t *testing.T) {
	client := &fakeImageClient{result: &imgapi.Result{Images: []imgapi.Image{{Data: []byte{1, 2, 3}}}}}
	p := &fakePool{account: pool.Account{ID: 7}}
	s, err := NewServer(p, okFactory(client), ServerOptions{Now: func() time.Time { return fixedNow }})
	if err != nil {
		t.Fatalf("造网关: %v", err)
	}
	rec := postJSON(t, s, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200", rec.Code)
	}
}

// TestAuthBeforeWhitelist —— T45.18:令牌不对 ⇒ **401**(不是 403)。
//
// ⚠️ **鉴权在白名单之前** —— 先认「你是谁」,再判「你能不能来」。
func TestAuthBeforeWhitelist(t *testing.T) {
	svc := newTokenService(t)
	// 白名单里只有这个 IP,而请求用的是别的 IP。
	wl, err := NewWhitelist([]string{"192.0.2.1"}, WhitelistOptions{})
	if err != nil {
		t.Fatalf("造白名单: %v", err)
	}
	s := newAuthServer(t, svc, ServerOptions{Whitelist: wl})

	req := httptest.NewRequest(http.MethodPost, ImagesPath, strings.NewReader(`{"prompt":"一只猫"}`))
	req.RemoteAddr = "198.51.100.9:1234"
	req.Header.Set("Authorization", "Bearer 不是真令牌")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d,想要 401;正文: %s", rec.Code, rec.Body.String())
	}
}

// TestWhitelistByToken —— T45.19:白名单按令牌 id 判定。
func TestWhitelistByToken(t *testing.T) {
	svc := newTokenService(t)
	allowed, allowedSecret := makeToken(t, svc, "在名单里")
	_, otherSecret := makeToken(t, svc, "不在名单里")

	wl, err := NewWhitelist([]string{allowed.ID}, WhitelistOptions{Key: TokenWhitelistKey})
	if err != nil {
		t.Fatalf("造白名单: %v", err)
	}
	s := newAuthServer(t, svc, ServerOptions{Whitelist: wl})

	rec := postAuth(t, s, "Bearer "+allowedSecret, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("名单内的令牌状态码 = %d,想要 200;正文: %s", rec.Code, rec.Body.String())
	}
	rec = postAuth(t, s, "Bearer "+otherSecret, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("名单外的令牌状态码 = %d,想要 403;正文: %s", rec.Code, rec.Body.String())
	}
}

// TestRateLimitPerToken —— T45.20:限流按令牌分桶。
func TestRateLimitPerToken(t *testing.T) {
	svc := newTokenService(t)
	_, aSecret := makeToken(t, svc, "甲")
	_, bSecret := makeToken(t, svc, "乙")

	lim, err := NewLimiter(LimiterConfig{
		PerKeyRate:  1,
		PerKeyBurst: MaxImages,
		GlobalRate:  100,
		GlobalBurst: 100,
	}, func() time.Time { return fixedNow })
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	s := newAuthServer(t, svc, ServerOptions{
		Limiter:      lim,
		RateLimitKey: TokenRateLimitKey,
	})

	// 甲用光自己的桶。
	for i := 0; i < MaxImages; i++ {
		rec := postAuth(t, s, "Bearer "+aSecret, `{"prompt":"一只猫"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("甲的第 %d 次请求状态码 = %d,想要 200", i+1, rec.Code)
		}
	}
	rec := postAuth(t, s, "Bearer "+aSecret, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("甲超额后的状态码 = %d,想要 429", rec.Code)
	}
	// ⚠️ **乙有自己的桶** —— 甲超额不影响乙。
	rec = postAuth(t, s, "Bearer "+bSecret, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("乙的状态码 = %d,想要 200;正文: %s", rec.Code, rec.Body.String())
	}
}

// TestAuthFailureDoesNotConsumeLimiter —— T45.21:401 的请求**不消耗限流令牌**。
func TestAuthFailureDoesNotConsumeLimiter(t *testing.T) {
	svc := newTokenService(t)
	lim, err := NewLimiter(LimiterConfig{}, func() time.Time { return fixedNow })
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	s := newAuthServer(t, svc, ServerOptions{
		Limiter:      lim,
		RateLimitKey: TokenRateLimitKey,
	})

	rec := postAuth(t, s, "Bearer 不是真令牌", `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d,想要 401", rec.Code)
	}
	// ⚠️ **一个桶都不该被建出来** —— 401 发生在限流之前。
	if len(lim.buckets) != 0 {
		t.Fatalf("401 的请求建了 %d 个桶,想要 0 个", len(lim.buckets))
	}
}

// TestBearerSecret —— T45.22:BearerSecret 的边界。
func TestBearerSecret(t *testing.T) {
	cases := []struct {
		header string
		want   string
		ok     bool
	}{
		{"Bearer abc", "abc", true},
		{"bearer abc", "abc", true},
		{"BEARER abc", "abc", true},
		{"Bearer   abc  ", "abc", true},
		{"Bearer", "", false},
		{"Bearer ", "", false},
		{"", "", false},
		{"Basic abc", "", false},
		{"BearerX abc", "", false},
		{"abc", "", false},
	}
	for _, c := range cases {
		got, ok := BearerSecret(c.header)
		if ok != c.ok || got != c.want {
			t.Fatalf("BearerSecret(%q) = (%q, %v),想要 (%q, %v)", c.header, got, ok, c.want, c.ok)
		}
	}
}

// ctxClient 是会**记住 context** 的假生图客户端 —— 用来验「下游拿到的 ctx 里有没有令牌」。
type ctxClient struct {
	gotCtx context.Context
}

// Generate 实现 ImageClient。
func (c *ctxClient) Generate(ctx context.Context, opts imgapi.GenerateOptions) (*imgapi.Result, error) {
	c.gotCtx = ctx
	return &imgapi.Result{Images: []imgapi.Image{{Data: []byte{1, 2, 3}}}}, nil
}

// TestTokenReachesDownstreamContext —— T45.32:鉴权后的令牌必须**一路传到下游**拿到的 context 里。
//
// ⚠️ **为什么钉这条** —— 方案 §七 把 `gateway.TokenFromContext(ctx)` 定成 P4-6（用量落库）的
// **取数口子** ⇒ 那个 ctx 就是 `generateAll(ctx, req)` 收到的那个
// ⇒ 如果 `ctx := r.Context()` 在**鉴权之前**捕获,那个 ctx 里**没有令牌**
// ⇒ 用量会**静默归不到 token id**。
func TestTokenReachesDownstreamContext(t *testing.T) {
	svc := newTokenService(t)
	tok, secret := makeToken(t, svc, "传到下游")

	client := &ctxClient{}
	p := &fakePool{account: pool.Account{ID: 7}}
	auth, err := NewTokenAuthenticator(svc)
	if err != nil {
		t.Fatalf("造鉴权器: %v", err)
	}
	s, err := NewServer(p, okFactory(client), ServerOptions{
		Now:           func() time.Time { return fixedNow },
		Authenticator: auth,
	})
	if err != nil {
		t.Fatalf("造网关: %v", err)
	}

	rec := postAuth(t, s, "Bearer "+secret, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200;正文: %s", rec.Code, rec.Body.String())
	}
	if client.gotCtx == nil {
		t.Fatalf("下游一次都没被调用")
	}
	got, ok := TokenFromContext(client.gotCtx)
	if !ok {
		t.Fatalf("下游拿到的 context 里没有令牌")
	}
	if got.ID != tok.ID {
		t.Fatalf("下游拿到的令牌 id = %q,想要 %q", got.ID, tok.ID)
	}
}

// TestTokenFromContext —— T45.23:令牌能进 context 也能取回来。
func TestTokenFromContext(t *testing.T) {
	svc := newTokenService(t)
	tok, _ := makeToken(t, svc, "给测试用")

	req := httptest.NewRequest(http.MethodPost, ImagesPath, strings.NewReader(`{}`))
	if _, ok := TokenFromContext(req.Context()); ok {
		t.Fatalf("还没放令牌就取到了")
	}
	req = WithToken(req, tok)
	got, ok := TokenFromContext(req.Context())
	if !ok {
		t.Fatalf("放进去取不回来")
	}
	if got.ID != tok.ID {
		t.Fatalf("取到的 id = %q,想要 %q", got.ID, tok.ID)
	}
}
```

---

## 六、变异自证（**每条都要自己跑，交不出证据等于没做**）

做法：在**仓库外的副本**上做（不要改工作区），每条先**打印锚点命中次数**（≠ 1 立即中止）
⇒ 打上变异 ⇒ 跑 `go test ./internal/token/ ./internal/gateway/ -count=1`
⇒ 确认红在**断言失败**（**编译失败 / panic 都算假红**）⇒ **用 pristine 副本 `cp` 回去 + md5 比对** ⇒ 还原后仍全绿。
⚠️ **全程不用 `git checkout --`**；副本放**仓库外**、**不在 `%TEMP%` 底下**；**跑完即删，不许提交**。

| 编号 | 变异点 | 锚点 | 期望红 | 期望原因 |
|---|---|---|---|---|
| P45-M1 | **落库存明文**（哈希那一栏直接放 secret） | `internal/token/token.go`:锚点 `SecretHash: HashSecret(secret),` ⇒ 换成 `SecretHash: secret,` | T45.4 / T45.5 | ⚠️ **修复轮 1 之后红点前移**：存储层的哈希格式守卫（L22）**先把明文拒了** ⇒ 实际红在「令牌 secret 哈希格式不对」；**仍是断言失败**，仍是真红 |
| P45-M2 | **id 不带前缀** | `internal/token/token.go`:锚点 `return IDPrefix + hex.EncodeToString(b), nil` ⇒ 换成 `return hex.EncodeToString(b), nil` | T45.1 | 前缀断言失败 |
| P45-M3 | **解析时不查吊销状态** | `internal/token/token.go`:锚点 `if tok.Revoked() {` / `return Token{}, ErrRevoked` / `}` **整块**删掉 | T45.8 | 吊销后仍能解析 ⇒ 错误类型断言失败 |
| P45-M4 | **鉴权失败写 403** | `internal/gateway/server.go`:锚点 `writeInvalidAPIKey(w)` ⇒ 换成 `writeIPNotAllowed(w)` | T45.15 | 状态码是 403 不是 401 |
| P45-M5 | **鉴权挪到白名单之后** | `internal/gateway/server.go`:把**鉴权块**与**白名单块**整块对调 | T45.18 | 令牌不对时先撞白名单 ⇒ 403 |
| P45-M6 | **白名单 key 不给 token id** | `internal/gateway/token.go`:锚点 `return netip.Addr{}, tok.ID, nil` ⇒ 换成 `return netip.Addr{}, "ip:" + tok.ID, nil` | T45.19 | 名单里的 id 匹配不上 ⇒ 403 |
| P45-M7 | **限流 key 退回按 IP** | `internal/gateway/token.go`:锚点 `if tok, ok := TokenFromContext(r.Context()); ok {` / `return tok.ID` / `}` **整块**换成 `return defaultRateLimitKey(r)` | T45.20 | 甲乙共用一个桶 ⇒ 乙被连带 429 |
| P45-M8 | **令牌没进 context** | `internal/gateway/token.go`:锚点 `return r.WithContext(context.WithValue(r.Context(), tokenCtxKey{}, tok))` ⇒ 换成 `return r` | T45.19 | 白名单拿不到 token id ⇒ 403 |
| P45-M9 | **不剥 scheme**（把整个头当 secret） | `internal/gateway/token.go`:锚点 `secret := strings.TrimSpace(header[len(prefix):])` ⇒ 换成 `secret := strings.TrimSpace(header)` | T45.13 | 解析不出令牌 ⇒ 401 |
| P45-M10 | **重复吊销会改时刻** | `internal/token/sqlite.go`:锚点 `WHERE id = ? AND revoked_at IS NULL` ⇒ 换成 `WHERE id = ?` | T45.9 | 第二次吊销把时刻改了 |
| P45-M11 | **id 固定不变** | `internal/token/token.go`:锚点 `NewID` **整个函数** ⇒ 换成固定返回 `IDPrefix + "0000000000000000"` | T45.11 | id 重复 ⇒ 唯一性断言失败 |
| P45-M12 | **name 里藏明文** | `internal/token/token.go`:锚点 `Name:       name,` ⇒ 换成 `Name:       name + secret,` | T45.5 | 存储字段含明文 secret |
| P45-M13 | **鉴权挪到限流之后** | `internal/gateway/server.go`:把**鉴权块**从原位移到**限流块之后**（限流块与 `generateAll` 之间） | T45.21 | 401 之前限流已经建了桶 |
| P45-M22 | **`ctx` 早 capture**（在鉴权之前捕获 ⇒ 传下去的 context 没有令牌） | `internal/gateway/server.go`:锚点 ① `// ⚠️ **ctx 在鉴权之后捕获** ……` / `ctx := r.Context()` **整块**删掉;锚点 ② `func (s *Server) handleImages(w http.ResponseWriter, r *http.Request) {` 之后插入 `ctx := r.Context()` | T45.32 | 下游拿到的 context 里没有令牌 ⇒ 断言失败 |
| P45-M14 | **解析失败就放过** | `internal/gateway/token.go`:锚点 `if err != nil {` / `return token.Token{}, errInvalidToken` / `}` ⇒ **只把中间那一行**换成 `return token.Token{}, nil`（**保留 `if err != nil {` 与 `}`**） | T45.15 | 令牌不对也放行 ⇒ 不是 401 |
| P45-M15 | **存储层不校验哈希格式** | `internal/token/memory.go`:锚点 `if !isSecretHash(t.SecretHash) {` / `return ErrInvalidSecretHash` / `}` **整块**删掉 | T45.26 | 明文被收下 ⇒ 错误类型断言失败 |
| P45-M16 | **时间不归一到 UTC 整秒** | `internal/token/token.go`:锚点 `return t.UTC().Truncate(time.Second)` ⇒ 换成 `return t` | T45.28 | 读回的时刻带纳秒/非 UTC ⇒ 口径断言失败 |
| P45-M17 | **零值时刻吊销静默失效** | `internal/token/memory.go`:锚点 `if at.IsZero() {` / `return ErrInvalidTime` / `}` **整块**删掉 | T45.27 | 没报错 ⇒ 错误类型断言失败 |
| P45-M18 | **唯一性冲突不映射成 `ErrDuplicate`** | `internal/token/sqlite.go`:锚点 `if isUniqueViolation(err) {` / `return fmt.Errorf("%w: %w", ErrDuplicate, err)` / `}` **整块**删掉 | T45.24/T45.25 | 返回驱动原始错误 ⇒ 错误类型断言失败 |
| P45-M19 | **唯一性冲突只比主码**（NOT NULL 会被误判成「令牌已存在」） | `internal/token/sqlite.go`:锚点 `code := se.Code()` / `if code&0xff != sqliteConstraint {` / `return false` / `}` / `return code == sqliteConstraintPrimaryKey \|\| code == sqliteConstraintUnique` ⇒ 换成 `code := se.Code()` / `return code&0xff == sqliteConstraint` | T45.29 | NOT NULL 冲突被误判 ⇒ 断言失败 |
| P45-M20 | **内存实现写入前不归一时间** | `internal/token/memory.go`:锚点 `// ⚠️ **写入前归一时间** —— 与 SQLite 实现(整数秒)保持同一口径。` / `t = normalizeToken(t)` **整块**删掉 | T45.30 | 存储层没归一 ⇒ 时刻口径断言失败 |
| P45-M21 | **内存实现吊销时刻不归一** | `internal/token/memory.go`:锚点 `// ⚠️ **写入前归一时间** —— 与 SQLite 实现(整数秒)保持同一口径。` / `at = normalizeTime(at)` **整块**删掉 | T45.31 | 吊销时刻没归一 ⇒ 时刻口径断言失败 |

⚠️ **P45-M13 的位置有讲究**：限流块里用了 `req.N`，所以鉴权块只能挪到**限流块之后**；
挪到限流块**之前**会让 `req` 还没定义 ⇒ **编译失败 = 假红**（硬约束 #13）。
⚠️ **P45-M22 的两个锚点要一起做**（删一处 + 插一处）—— 只删不插 ⇒ `ctx` 未定义 ⇒ **编译失败 = 假红**。
⚠️ **P45-M14 只能换「中间那一行」**（修复轮 1 的实测更正）：
把 `if err != nil {` / `return token.Token{}, errInvalidToken` / `}` **整块**换成
`return token.Token{}, nil` ⇒ `err` 变成**未使用的局部变量** ⇒ **编译失败 = 假红**（硬约束 #13）；
**只换 `return` 那一行**（`if` 条件留着 ⇒ `err` 仍被使用）⇒ 编译得过 ⇒
解析失败时返回「零值令牌 + nil 错误」⇒ 令牌不对也放行 ⇒ T45.15 红在断言失败 ⇒ **真红**。
⚠️ **P45-M11 要整函数换**：只把 `b := make([]byte, idBytes)` 换成固定切片 ⇒ `rand.Read(b)` 立刻把它覆盖回随机值 ⇒ **行为没变 ⇒ 不会红**。
⚠️ **P45-M15 / P45-M17 只删内存实现那一处**：SQLite 实现里同名的那段是**另一处锚点**（不同文件）⇒ 命中数各自 = 1。
⚠️ **P45-M16 改的是 `normalizeTime` 的返回值** ⇒ 服务层与两个存储实现**同时**失准 ⇒ T45.28 会红（两个子测试都红）。
⚠️ **P45-M11 的实际红点**是 T45.11（`创建令牌: 令牌已存在`）**加** T45.10 —— 固定 id `tok_0000000000000000`
  恰好撞上用例里「吊销不存在的 id」用的那个 id ⇒ 仍是**断言失败**，仍是真红。
⚠️ **P45-M19 只改判定那一处**：`sqliteConstraintPrimaryKey` / `sqliteConstraintUnique` 两个常量**留着不用**
  ⇒ Go 允许**未使用的常量**（只有未使用的局部变量与 import 才编译不过）⇒ **不会编译失败 = 不会假红**。
⚠️ **P45-M20 只删内存实现那一处**：`normalizeToken` 在 `token.go` 里定义、`sqlite.go` 里也在用
  ⇒ 删掉内存实现这一处调用**不会**造成「未使用」⇒ **不会编译失败 = 不会假红**。
⚠️ **P45-M21 也有同名的两处注释，但锚点不同**：`Create` 那处是 `t = normalizeToken(t)`，
  `Revoke` 那处是 `at = normalizeTime(at)` ⇒ 各自命中数 = 1。
⚠️ **P45-M21 只对内存实现有红**：SQLite 实现写的是 `at.Unix()`（整数秒）⇒ 那一侧**天然**是整秒 UTC，
  所以 SQLite 侧那行归一调用是**冗余的**（删了行为不变、**测不出来**）⇒ **不是缺陷，是冗余**，
  已记进 `deferred-minors.md`（M494）**待 P5-1 拍板**。

⇒ **协调方已在「本方案的参考实现」上实跑过这十四条**：锚点命中数 = 1、**都是断言失败**、
**没有编译失败也没有 panic**、md5 还原一致、还原后全绿。
⚠️ **修复轮 1 的实测更正（Task 2）** —— **P45-M14 的锚点已改**：
原先写的「整块换成 `return token.Token{}, nil`」会让 `err` 变成**未使用的局部变量**
⇒ **编译失败 = 假红**（硬约束 #13）⇒ 现在改成**只换中间那一行**（`if` 条件留着）。
⇒ 修订后协调方**独立重跑 Task 2 的八条**：**8/8 全部真红**（锚点命中 = 1、
**红在断言失败**、**无编译失败、无 panic**、md5 还原一致、还原后全绿）。**实施者照着跑，要交出同样的证据。**
⚠️ **修复轮 1 之后，Task 1 的变异变成十条**（M1 / M2 / M3 / M10 / M11 / M12 / **M15 / M16 / M17 / M18**），
另外八条（M4~M9、M13、M14）仍属 Task 2。⇒ 协调方已在**订正后的**参考实现上实跑过这**十条**：
锚点命中数 = 1、**都是断言失败**、**没有编译失败也没有 panic**、md5 还原一致、还原后全绿。
⚠️ **修复轮 2 之后，Task 1 的变异变成十二条**（上面那十条 **加 M19 / M20**）
⇒ 协调方已在**补了 T45.29 / T45.30 的**参考实现上实跑过这**十二条**：
锚点命中数 = 1、**都是断言失败**、**没有编译失败也没有 panic**、md5 还原一致、还原后全绿。
⚠️ **修复轮 3 之后，Task 1 的变异变成十三条**（上面那十二条 **加 M21**）
⇒ 协调方已在**补了 T45.31 的**参考实现上实跑过这**十三条**：
锚点命中数 = 1、**都是断言失败**、**没有编译失败也没有 panic**、md5 还原一致、还原后全绿。

---

## 七、交给下游的义务（本卡只拍板，落地在别的卡）

- **P4-6（usage 落库 · 按 apikey 查用量）** —— 令牌 id 要能一路传到用量记录 ⇒ **取数口子就是 `gateway.TokenFromContext(ctx)`**（L17）。
  ⇒ 用量记账按 **token id** 归集；没装鉴权器时没有 token id ⇒ 那时按 IP 还是按「匿名」归集，**P4-6 要拍板**。
  ⚠️ **修复轮 1 新增**：那个 `ctx` 是 **`generateAll(ctx, req)` 收到的那个** ⇒
  **网关必须把 `ctx` 捕获在鉴权之后**（否则 P4-6 拿到的是**空 context** ⇒ 用量**静默归不到 token id**），
  这条已由 **T45.32** 钉住 ⇒ P4-6 落地时**直接用 `TokenFromContext(ctx)` 即可**，不必再改网关。
- **P4-7（对外错误码定稿）** —— 本卡新增了 **401 / `type=invalid_request_error` / `code=invalid_api_key`** 这一组
  ⇒ 与 **403 / `ip_not_allowed`**、**429 / `rate_limit_error`** **三组不许混**（L18）。
- **P5-1（共享存储）** —— 令牌要跨节点共享 ⇒ `internal/token` 的 `Store` 接口就是为它留的位置（接口里没有实现专有类型，L13）。
  ⚠️ **本卡的 SQLite 实现是单机版**（一个 `tokens.db` 文件）⇒ 多节点各建各的 ⇒ **P5-1 必须换掉它**。
- **P5-2（配置下发）** —— ① 令牌的**创建 / 吊销的运维入口**（HTTP 管理端点或 CLI）**不在本卡**（L20）：
  网关还没有 `cmd/` 入口，管理密钥的下发与轮换、多节点下「谁能创建」都要先拍板；
  ② 限流规则下发时，**per-token 的桶**要能被主控看见（P5-2 的配置视图里要有 token 这一维）。
- **「网关 `cmd/` 入口」那张卡（尚未建卡）** —— 本卡的 `token.Service` 只有**库级 API**，
  没有 `cmd/` 就没有「运维怎么建一个令牌」这条命令 ⇒ 建卡时要带上这条义务。
- **P4-4 的两条义务** —— 本卡用 `tok_` 前缀 + 十六进制 id **兑现**（L2）；白名单按令牌判定时，
  名单里放的是 **token id**（`tok_xxx`），**不是 secret**。
- **「网关 `cmd/` 入口」那张卡 —— 运维入口必须走 `token.Service.Create`，不许直接调 `token.Store.Create`**（修复轮 1 新增，理由见 L22）：
  `Store` 是导出接口，绕过 Service 就绕过了「明文只返回一次」这条保证。
- **P4-6 / P5-2 —— 不要整体打印 `token.Token`**（修复轮 1 新增）：`%+v` 会把 `SecretHash` 带进日志，
  而约束明写「日志里也不记 secret 与哈希」⇒ 要打印就只挑 ID / Name / 时刻这些非凭据字段。
- **P4-6（或下一轮）—— 顺手改一句注释**（修复轮 1 的复评 M-3，见 **M506**）：
  `handleImages` 里白名单块的注释仍写「**白名单在最前面**」，但**鉴权块已经在它之前**
  （这是 L12 有意设计的顺序：先认「你是谁」，再判「你能不能来」）** ⇒ 改成**相对顺序**的表述。

---

## 八、Task 划分

⚠️ **本卡有 2 个 Task。** 理由：Task 1（令牌本体 + 存储）是**独立可验收**的领域层，
Task 2（网关接线）依赖它 —— 但两者**都能单独过一遍评审**。

### Task 1: `internal/token` 包 —— 令牌本体 + 存储

**Files:**
- Create: `internal/token/token.go`
- Create: `internal/token/memory.go`
- Create: `internal/token/sqlite.go`
- Create: `internal/token/schema.sql`
- Test: `internal/token/token_test.go`

**Interfaces:**
- Consumes: 标准库 `context` / `crypto/rand` / `crypto/sha256` / `encoding/base64` / `encoding/hex` / `errors` / `fmt` / `strings` / `time` / `sort` / `sync` / `database/sql` / `embed`；驱动 `modernc.org/sqlite`（**已在 go.mod 里**）。
- Produces:
  - `token.Token{ID, Name, SecretHash, CreatedAt, RevokedAt}`、`func (t Token) Revoked() bool`
  - `token.Store` 接口（`Create` / `GetByHash` / `List` / `Revoke`）
  - `token.MemoryStore` + `token.NewMemoryStore()`
  - `token.SQLiteStore` + `token.OpenSQLite(dsn)`
  - `token.Service` + `token.NewService(store, now)`；`Create` / `Revoke` / `List` / `Resolve`
  - `token.NewID()` / `token.NewSecret()` / `token.HashSecret(secret)`；常量 `token.IDPrefix`
  - sentinel：`token.ErrNotFound` / `token.ErrRevoked` / `token.ErrInvalidTime` / `token.ErrDuplicate` / `token.ErrInvalidSecretHash`

**Steps:**

- [ ] **Step 0: 基线** —— 跑 `go build ./... && go vet ./... && go test ./... -count=1`，**必须全绿**才开始改。
  ⚠️ 测试前**剥掉 `OPENAI_*` 环境变量**。

- [ ] **Step 1: 写 `internal/token/token.go`** —— 照抄 §三·3.1 全文。

- [ ] **Step 2: 写 `internal/token/memory.go`** —— 照抄 §三·3.2 全文。

- [ ] **Step 3: 写 `internal/token/sqlite.go` 与 `internal/token/schema.sql`** —— 照抄 §三·3.3 全文。
  ⚠️ **驱动用空导入** `_ "modernc.org/sqlite"`（只借它的 `init` 注册 "sqlite" 驱动名，不必引它的类型）。

- [ ] **Step 4: 写 `internal/token/token_test.go`** —— 照抄 §5.3 全文。

- [ ] **Step 5: 跑测试确认绿** —— `go test ./internal/token/ -count=1`
  **期望**：全绿（T45.1~T45.12；两个存储实现各跑一遍同一套用例）。

- [ ] **Step 6: 索引版 gofmt** ——
  ```bash
  git show :internal/token/token.go        | gofmt -d   # 空 = 干净
  git show :internal/token/memory.go       | gofmt -d
  git show :internal/token/sqlite.go       | gofmt -d
  git show :internal/token/token_test.go   | gofmt -d
  ```
  ⚠️ **不要对全仓库跑 `gofmt -w`**。

- [ ] **Step 7: 变异自证（修复轮 1 后是本 Task 的十条）** —— 按 §六 跑
  **P45-M1 / M2 / M3 / M10 / M11 / M12 / M15 / M16 / M17 / M18**：
  每条先打印锚点命中次数（≠ 1 立即中止）⇒ 打上变异 ⇒ 跑
  `go test ./internal/token/ ./internal/gateway/ -count=1` ⇒ 确认是**断言失败**
  （不是编译失败、不是 panic）⇒ **用 pristine 副本 `cp` 回去 + md5 比对** ⇒ 还原后仍全绿。
  ⚠️ **全程不用 `git checkout --`**；副本放**仓库外**且**不在 `%TEMP%` 底下**，**跑完即删**。

- [ ] **Step 8: 提交** —— 用**显式路径**：
  ```bash
  git commit -F <msgfile> -- internal/token/token.go internal/token/memory.go internal/token/sqlite.go internal/token/schema.sql internal/token/token_test.go
  ```
  ⚠️ **绝不 `git add -A` / `git add .`**；提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`；
  ⚠️ **不要**改 `docs/orchestration/tasks/P4-5.md` 的状态字段、**不要**改 `docs/orchestration/status.json` / `README.md`。

- [ ] **Step 9: 写报告** —— 完整实施报告写进 `docs/orchestration/reports/P4-5-task1-report.md`
  （含：改了什么 / T45.1~T45.12 逐条 / **红→绿的真实输出** /
  **P45-M1、M2、M3、M10、M11、M12 的真实输出**（含锚点命中次数与还原后的 md5）/
  build·vet·test 的真实输出 / 索引版 gofmt 的真实输出 / 约束自查 / **顾虑清单**），
  然后**只回传**：状态（DONE / DONE_WITH_CONCERNS / NEEDS_CONTEXT / BLOCKED）、commit SHA、**一行**测试摘要、顾虑要点。

---

### 修复轮 1（Task 1）：把「存储契约的边界」补齐

**背景**：Task 1 的实施交回后，任务评审给出 **规格 ✅ / 质量 ✅、Critical 0 / Important 3 / Minor 10**。
三条 Important 全部落在**存储契约的边界**上，而且**都住在本方案自己的参考实现里** ——
所以先**订正方案**（本节），再改代码（实施者照抄订正后的 §三 / §5.3）。

| 编号 | 评审的 Important | 拍板 | 落到方案的哪一条 |
|---|---|---|---|
| E-1 | `Store.Revoke(ctx, id, 零值时间)` 返回成功但**令牌没被吊销** | **改实现**：零值 ⇒ `ErrInvalidTime`（宁可报错，也不给「假成功」） | L23 + T45.27 + P45-M17 |
| E-2 | `Store.Create` 的冲突契约**无用例**，且两个实现**错误语义不一致** | **改实现**：统一成 `ErrDuplicate` + 补共享用例 | L21 + T45.24/T45.25 + P45-M18 |
| E-3 | 存储层**不校验 `SecretHash` 是哈希** ⇒ 明文可落库 | **改实现**：存储层拒收非 64 位小写 hex ⇒ `ErrInvalidSecretHash` | L22 + T45.26 + P45-M15 |

**顺带订正的两条**（它们是上面三条的**同源后果**，不是新需求）：

- **时间口径统一为 UTC 整秒**（L24）—— 内存实现原本保留纳秒、SQLite 截断到秒
  ⇒ 两个实现对不齐，「同一套用例跑两个实现」失真（T45.28 + P45-M16）。
- **删掉 `SQLiteStore.now` / `Option` / `WithClock`** —— 那个 `now` 字段**从来没被读过**，
  `WithClock` 是个**空操作**却写着「供测试确定性地控制吊销时刻」（评审 B-4）。
  ⚠️ 吊销时刻是**调用方传进来的**，存储层不拥有时钟 ⇒ 这套 API 是死的 ⇒ 删掉。

**评审的 10 条 Minor**：B-7 / B-9 / B-10 / B-11 / B-12 / B-13 记进
`docs/orchestration/deferred-minors.md`；B-8（`MemoryStore` 缺编译期接口断言）**一行**，随本轮一起补。

### 修复轮 2（Task 1）：把两条「实现是对的、但没被钉住」的缺口补上

**背景**：修复轮 1 的**范围化复评**给出 **✅ 通过（附条件）** —— F-1~F-8 八条全部修好且正确，
但留了 **2 条 Important**，而这两条**全是「测试缺口」**，**实现本身是对的**：

- **I-1**：`isUniqueViolation` 若只比**主码** `SQLITE_CONSTRAINT`(19)，**整套用例照样全绿** ——
  而 `NOT NULL`=1299、`CHECK`=275、`UNIQUE`=2067、`PRIMARYKEY`=1555，**低 8 位全都是 19**
  ⇒ `NOT NULL` 冲突会被误报成「令牌已存在」（`ErrDuplicate`）。
- **I-2**：「两个存储实现**都在写入前归一时间**」这半截**没被钉住** —— 服务层先归一了，
  存储层那半截**永远观测不到** ⇒ 删掉**任一**实现的归一，整套用例**照样全绿**。

**拍板**：本轮**只补测试，不改实现**（评审结论：实现是对的，不许动）。

| 编号 | 复评的 Important | 拍板 | 落到方案的哪一条 |
|---|---|---|---|
| I-1 | 唯一性冲突的判定**没钉住扩展码** | **补测试**：新增 T45.29，三种冲突各钉一次 | T45.29 + P45-M19 |
| I-2 | 存储层的**写入前归一**没被观测到 | **补测试**：新增 T45.30，**绕开 Service 直连 Store** | T45.30 + P45-M20 |

- **T45.29**（`TestSQLiteUniqueViolationIsPrecise`，**顶层测试**，只跑 SQLite 实现）：
  ① `NOT NULL` 冲突 ⇒ **必须不算**唯一性冲突；② `PRIMARYKEY` 冲突 ⇒ **必须算**；③ `UNIQUE` 冲突 ⇒ **必须算**。
- **T45.30**（塞进**共享的** `runStoreSuite`，两个实现都跑）：写入一条**带纳秒、带非 UTC 时区**的令牌
  ⇒ 读回来必须**无纳秒、时区是 UTC**。⚠️ **必须绕开 Service 直连 Store** ——
  走 Service 的话归一在服务层就做完了，存储层那半截**观测不到**（这正是要补的那个缺口）。

⚠️ **本轮只动一个文件**：`internal/token/token_test.go`。
⚠️ **不许改实现**（`token.go` / `memory.go` / `sqlite.go` / `schema.sql`）—— 复评说它们是对的。
⚠️ **T45.29 用到了 SQLiteStore 的 `db` 字段**（同一包内，非导出字段）⇒ 编译得过，**不越权**。

### 修复轮 3（Task 1）：把**吊销时刻**的归一也钉住

**背景**：修复轮 2 的实施交回是 **DONE_WITH_CONCERNS** —— 两条用例（T45.29 / T45.30）都补上了，
四条变异全真红，但实施者**主动多跑了两条探针**并留证，发现**存储层的归一还有两处没被钉住**：

- **N-D** —— 删掉 `SQLiteStore.Create` 里的 `t = normalizeToken(t)` ⇒ **测试照样全绿**。
  原因：SQLite 的 `created_at` 列是**整数秒**（`t.CreatedAt.Unix()`）⇒ **天然**就是整秒
  ⇒ SQLite 侧那一行归一调用是**冗余的**，**客观上钉不住**（不是缺陷）。
- **N-H** —— 删掉 `MemoryStore.Revoke` 里的 `at = normalizeTime(at)` ⇒ **测试照样全绿**。
  原因：吊销时刻的归一**只在存储层发生**时才会被观测到，而 T45.27 走零值、T45.9 走 Service。
  ⚠️ **这一处是真会被观测到的**：内存实现存的是**原始时刻**（`t.RevokedAt = at`），
  SQLite 实现存的是 `at.Unix()`（整数秒）⇒ 删掉内存那一行，**两个实现就会分叉**
  （内存留纳秒 + 本地时区，SQLite 是整秒 UTC）⇒ **违反 L24「两个存储实现写入前归一」**。

**拍板**：本轮**只补一条用例 + 一条变异**，**不动实现**：

| 编号 | 缺口 | 拍板 | 落到方案的哪一条 |
|---|---|---|---|
| N-H | **吊销时刻**的存储层归一没被钉住 | **补测试**：新增 T45.31，**绕开 Service 直连 Store** 调 `Revoke` | T45.31 + P45-M21 |
| N-D | SQLite 侧 `Create` 的归一**冗余**、钉不住 | **接受现状**，不动代码 | 记 `deferred-minors.md` **M494**，**P5-1 拍板**时决定是删冗余还是留作防御性写法 |

- **T45.31**（塞进**共享的** `runStoreSuite`，两个实现都跑）：落一条令牌，
  再**直连 Store** 用一个**带纳秒、带非 UTC 时区**的时刻吊销 ⇒ 读回来的 `RevokedAt`
  必须**无纳秒、时区是 UTC、等于 `time.Unix(1700000002, 0).UTC()`**。
  ⚠️ **必须绕开 Service** —— 走 Service 的话归一在服务层就做完了，存储层那半截**观测不到**。

⚠️ **本轮只动一个文件**：`internal/token/token_test.go`。
⚠️ **不许改实现**（`token.go` / `memory.go` / `sqlite.go` / `schema.sql`）—— 实现是对的。

### Task 2: 网关接线 —— 鉴权 + 白名单/限流按令牌

**Files:**
- Create: `internal/gateway/token.go`
- Create: `internal/gateway/token_test.go`
- Modify: `internal/gateway/server.go`（**只改 §三·3.5 的四处**）

**Interfaces:**
- Consumes: Task 1 的 `token.Token` / `token.Service`（`Resolve(ctx, secret)` 的签名**逐字相同** ⇒ `*token.Service` 直接满足 `gateway.TokenResolver`）。
- Produces:
  - `gateway.TokenResolver` 接口；`gateway.TokenAuthenticator` + `gateway.NewTokenAuthenticator(resolver)`
  - `gateway.BearerSecret(header string) (string, bool)`
  - `gateway.WithToken(r *http.Request, tok token.Token) *http.Request`；`gateway.TokenFromContext(ctx context.Context) (token.Token, bool)`
  - `gateway.TokenWhitelistKey(r *http.Request) (netip.Addr, string, error)`（塞进 `WhitelistOptions.Key`）
  - `gateway.TokenRateLimitKey(r *http.Request) string`（塞进 `ServerOptions.RateLimitKey`）
  - `ServerOptions.Authenticator *TokenAuthenticator`（`nil` ⇒ 不要求令牌）

**Steps:**

- [ ] **Step 0: 基线** —— `go build ./... && go vet ./... && go test ./... -count=1` **全绿**才开始改。
  ⚠️ 测试前**剥掉 `OPENAI_*` 环境变量**。

- [ ] **Step 1: 写 `internal/gateway/token.go`** —— 照抄 §三·3.4 全文。

- [ ] **Step 2: 改 `internal/gateway/server.go`** —— 照抄 §三·3.5 的**四处**。
  ⚠️ **只改这四处**；`server.go` 的其余部分一个字都不许动。
  ⚠️ 鉴权块必须落在 `ctx := r.Context()` 之后、白名单检查**之前**（L8）。

- [ ] **Step 3: 写 `internal/gateway/token_test.go`** —— 照抄 §5.4 全文。
  ⚠️ **复用** `server_test.go` 里已有的 `fakePool` / `fakeImageClient` / `okFactory` / `postJSON` / `fixedNow`，
  **不要**重复定义（重复定义 ⇒ 编译不过）。

- [ ] **Step 4: 跑测试确认绿** —— `go test ./internal/gateway/... -count=1`
  **期望**：全绿，**包括 P4-1 / P4-2 / P4-3 / P4-4 的全部既有用例**。

- [ ] **Step 5: 索引版 gofmt** ——
  ```bash
  git show :internal/gateway/token.go      | gofmt -d   # 空 = 干净
  git show :internal/gateway/token_test.go | gofmt -d
  git show :internal/gateway/server.go     | gofmt -d
  ```

- [ ] **Step 6: 变异自证（本 Task 的八条 + 重跑 Task 1 的六条）** —— 按 §六 跑
  **P45-M4 / M5 / M6 / M7 / M8 / M9 / M13 / M14**，并**把 Task 1 的六条也重跑一遍**
  （代码变了 ⇒ 变异要重新在**新的**代码上跑）。
  ⚠️ 每条都要交出：**锚点命中次数**（= 1）、**红了没有**、**是不是断言失败**（编译失败 / panic 都算假红）、**还原后的 md5**。

- [ ] **Step 7: 提交** —— 用**显式路径**：
  ```bash
  git commit -F <msgfile> -- internal/gateway/token.go internal/gateway/token_test.go internal/gateway/server.go
  ```
  ⚠️ 同 Task 1 的三条注意（显式路径 / Co-Authored-By / 不许改卡片状态字段）。

- [ ] **Step 8: 写报告** —— 完整实施报告写进 `docs/orchestration/reports/P4-5-task2-report.md`
  （含：改了什么 / T45.13~T45.23 逐条 / **红→绿的真实输出** /
  **十四条变异逐条的真实输出**（含锚点命中次数与还原后的 md5）/
  build·vet·test 的真实输出 / 索引版 gofmt 的真实输出 / 约束自查 / **顾虑清单**），
  然后**只回传**：状态、commit SHA、**一行**测试摘要、顾虑要点。

---

### 修复轮 1（Task 2）：把 `ctx` 的捕获挪到鉴权之后

**背景**：Task 2 的任务评审给出 **规格 ✅ / 质量 ✅、Critical 0 / Important 1 / Minor 3**。
那 **1 条 Important** 落在**本方案自己的参考实现里** ⇒ 按 P4-3 / P4-4 / P4-5 的先例，**先订正方案**，再改代码。

- **I-1**：`handleImages` 的 `ctx := r.Context()` 在**鉴权之前**捕获 ⇒ 鉴权后令牌在 `r.Context()` 里，
  但 `generateAll(ctx, req)` 收到的 `ctx` **还是没有令牌的那个** ⇒
  方案 §七 指定给 P4-6 的取数口子 `TokenFromContext(ctx)` 在**记账点上恒为空**
  ⇒ 用量会**静默归不到 token id**（评审用副本探针实测：`ctx 里没有令牌` / `r.Context() 里有令牌`）。

**拍板**：**改实现**（一行挪位）—— 不是改契约，因为 L10/L17 已经写明「令牌要能一路传到下游」，
是**实现没兑现**。

| 编号 | 评审的 Important | 拍板 | 落到方案的哪一条 |
|---|---|---|---|
| I-1 | `ctx` 在鉴权**之前**捕获 ⇒ 令牌传不到下游 ⇒ P4-6 的取数口子恒为空 | **改实现**：`ctx` 的捕获挪到鉴权之后 | §三·3.5 ④-a/④-c + T45.32 + P45-M22 + §七 |

⚠️ **本轮只动两个文件**：`internal/gateway/server.go`（**只改 §三·3.5 ④ 的三处**）与
`internal/gateway/token_test.go`（加 T45.32）。**不许改** `internal/gateway/token.go`（它是对的）。

---

## 明确**不做**的事（本卡范围外）

1. **创建 / 吊销令牌的运维入口**（HTTP 管理端点、CLI）—— 见 L20 与 §七。
2. **令牌的到期时间**（`expires_at`）—— 本卡只有「吊销」这一种失效手段。
3. **令牌与账号池的绑定**（例如「一个令牌只能用某个客户群的号」）—— 不在本卡。
4. **令牌的白名单与限流规则本身的配置下发** —— 那是 P5-2。
5. **跨节点共享令牌存储** —— 本卡是单机 SQLite，替换是 P5-1 的活（§七）。
6. **用量记账** —— P4-6。
7. **对外错误码的总表** —— P4-7（本卡只加自己那一组，见 L18）。
8. **改 `internal/gateway/whitelist.go` 让一份名单能混装 IP 与令牌** —— 本卡不动白名单的实现（L11）。

---

## 协调方订正与验证记录

### 第一轮（2026-12-03 08:40）：P4-5 补技术方案 ⇒ **本轮不派发**

- **为什么本轮不派发**：P4-5 是**设计级卡片**（P3 及之后）⇒ 卡片正文只有目标与结果，
  没有可直接执行的细则 ⇒ 按 loop 的规矩，**先补方案、把方案展开成 brief 内联回卡片**，下一轮才派发。
- **协调方在「仓库外副本」上复验了本方案的参考实现**（代码**原样**抽自 §三 / §五，不是手抄）：
  `gofmt -l` **干净**；`go build ./...` / `go vet ./...` **rc=0**；
  `go test ./internal/token/ ./internal/gateway/ -count=1` **rc=0**；
  **十四条变异 14/14 全部真红**（锚点命中数全 1、**全是断言失败**、**无编译失败、无 panic**、
  md5 还原一致、还原后全绿）。
- ⚠️ **首轮复验时两条变异没红/假红，已当场改正**：
  - **P45-M11** 只把 `b := make([]byte, idBytes)` 换成固定切片 ⇒ `rand.Read(b)` 立刻把它覆盖回随机值
    ⇒ **行为没变 ⇒ 不会红** ⇒ 改成**整函数**替换（`NewID` 直接返回固定 id）。
  - **P45-M13** 原写法把鉴权块挪到限流块**之前** ⇒ 限流块里的 `req.N` 那时还没定义
    ⇒ **编译失败 = 假红**(硬约束 #13) ⇒ 改成挪到限流块**之后**。

### 第二轮（2026-12-03 09:08）：修复轮 1 —— **先订正方案，再改代码**

- **背景**：Task 1 实施交回后，任务评审给出 **规格 ✅ / 质量 ✅、Critical 0 / Important 3 / Minor 10**。
  三条 Important 都住在**本方案自己的参考实现**里 ⇒ 按 P4-3 / P4-4 的先例，**先订正方案**。
- **协调方的拍板**（E-1 / E-2 / E-3，见 §八「修复轮 1（Task 1）」）：
  **零值时刻 ⇒ `ErrInvalidTime`；冲突 ⇒ `ErrDuplicate`；非哈希 ⇒ `ErrInvalidSecretHash`**
  —— 三条都**改实现**（不是改契约），因为它们都让「失败」被伪装成「成功」。
- **协调方在「仓库外副本」上复验了订正后的参考实现**（代码**原样**抽自 §三 / §5.3，不是手抄）：
  `gofmt -l` **干净**；`go build ./...` / `go vet ./...` **rc=0**；
  `go test ./internal/token/ -count=1` **rc=0**（两个实现各跑一遍同一套用例）。
- **Task 1 的十条变异 10/10 全部真红**（M1 / M2 / M3 / M10 / M11 / M12 / **M15 / M16 / M17 / M18**）：
  锚点命中数全 1、**全是断言失败**、**无编译失败、无 panic**、md5 还原一致、还原后全绿。
  （副本放在 `D:/tmp/p45fix/`，**跑完即删**，从未入库。）

### 第三轮（2026-12-03 09:23）：修复轮 1 交回 ⇒ 协调方独立验收

- **实施交回**：`f0ae6c5`（代码，4 个 `internal/token/` 文件）/ `8f73172`（报告追加）。
  F-1~F-8 全部落地；`go build ./... && go vet ./... && go test ./... -count=1` **全绿**（25 包）。
- **协调方独立复验**（不信报告，信命令）：
  - **越权文件检查**（`0ce9af8..HEAD`）⇒ 只有 4 个白名单文件 + 报告文件 ⇒ **无越权**；
  - 4 个文件与**订正后方案的参考实现逐字一致**（归一化行尾后 byte-for-byte 相同）⇒ **实现 = 方案**；
  - **独立重跑十条变异**（仓库外副本 `D:/tmp/p45acc2`，**跑完即删**）：
    锚点命中均 = 1、**全部红在断言失败**（无编译失败、无 panic）、命中预期测试、还原后全绿 ⇒ **10/10 真红**；
    且 pristine 的 md5 与订正时复验用的那三份**完全一致** ⇒ 跑的就是提交出去的那份代码。
- ⚠️ **本轮又订正了方案两处措辞**（**代码不动**）：M1 的「期望红」因存储层守卫而**红点前移**，
  M11 的实际红点是 T45.11 **加** T45.10 ⇒ 两处都仍是**断言失败 = 真红**，只是描述要准。
- **实施者提的顾虑**：C1（M1 红点前移，已订正方案措辞）、C2（M11 红点，已订正）、
  C4（`isSecretHash` 是包内私有，P5-1 的 Postgres 实现若要复用可能需要导出 ⇒ 记进 `deferred-minors.md`）、
  C7（`OpenSQLite` 去掉可变参数属导出 API 变更，**仓库内**只有 `internal/token/token_test.go` 调用，已同步）。

### 第四轮（2026-12-03 09:39）：修复轮 2 —— **只补测试，把两条缺口钉住**

- **背景**：修复轮 1 的**范围化复评**给出 **✅ 通过（附条件）**，F-1~F-8 八条全部修好且正确，
  但留了 **2 条 Important** —— **两条全是「测试缺口」**（实现是对的，没被用例钉住）。
- **协调方的拍板**：**只补测试，不改实现**（见 §八「修复轮 2（Task 1）」的 I-1 / I-2）。
- **协调方在「仓库外副本」上复验了补完的参考实现**（代码**原样**抽自 §5.3，不是手抄）：
  `gofmt -l` **干净**；`go build ./...` / `go vet ./...` **rc=0**；`go test ./internal/token/ -count=1` **rc=0**。
  ⇒ 补完的 §5.3 与副本里那份 `token_test.go` **逐字一致**（脚本比对通过）。
- **Task 1 的十二条变异 12/12 全部真红**（M1 / M2 / M3 / M10 / M11 / M12 / M15 / M16 / M17 / M18 / **M19 / M20**）：
  锚点命中数全 1、**全是断言失败**、**没有编译失败也没有 panic**、md5 还原一致、还原后全绿。
  （副本放在 `D:/tmp/p45fix2/`，**跑完即删**，从未入库。）
- ⚠️ **M19 / M20 是「会让实现退化的变异」**：它们分别对应 I-1 与 I-2 ——
  打了这两个变异，整套用例**照样全绿**（这就是复评说的缺口）；补完 T45.29 / T45.30 之后**都红**。

### 第五轮（2026-12-03 09:58）：修复轮 2 交回 ⇒ 协调方独立验收 + 修复轮 3

- **实施交回**：`6200db3`（代码，只含 `internal/token/token_test.go`，+81 行）/ `7b4baf9`（报告，+440 行）。
  状态 **DONE_WITH_CONCERNS**。
- **协调方独立复验**（不信报告，信命令）：
  - **越权文件检查**（`c0d44e1..HEAD`）⇒ 实施者的两个提交分别只含
    `internal/token/token_test.go` 与 `docs/orchestration/reports/P4-5-task1-report.md`
    ⇒ **无越权**（中间的 `2341910` 是协调方自己记 Minor 的提交）；
  - `internal/token/token_test.go` 与**订正后方案的 §5.3 逐字一致**（10735 chars，逐字相同）⇒ **实现 = 方案**；
  - **索引版 `gofmt -d`** ⇒ **输出为空**；
  - `go build ./...` / `go vet ./...` / `go test ./... -count=1` **rc=0**；
  - **独立重跑十二条变异**（仓库外副本，**跑完即删**）：锚点命中均 = 1、**全部红在断言失败**
    （无编译失败、无 panic）、命中预期测试、还原后全绿 ⇒ **12/12 真红**。
- ⚠️ **实施者的顾虑 C1（存储层归一还剩两处没被钉住）** —— 协调方**核了代码**，分两种情况：
  - **N-D（SQLite 侧 `Create` 的归一）**：SQLite 写的是 `t.CreatedAt.Unix()`（**整数秒**）
    ⇒ 那一行归一调用**客观冗余**，**钉不住**（不是缺陷）⇒ **接受现状**，记 **M494**，**P5-1 拍板**；
  - **N-H（内存侧 `Revoke` 的归一）**：内存存**原始时刻**、SQLite 存 `at.Unix()`（整数秒）
    ⇒ 删掉内存那一行，**两个实现就会分叉** ⇒ **违反 L24** ⇒ **是真缺口** ⇒ 进**修复轮 3**。
- **修复轮 3 的方案订正**：补 **T45.31**（用例表 + §5.3 参考实现）+ **P45-M21**（变异表）
  + §八「修复轮 3（Task 1）」小节 + 本条记录。
- **协调方在「仓库外副本」上复验了补完的参考实现**：`gofmt -l` **干净**；`go test ./internal/token/ -count=1` **rc=0**；
  **十三条变异 13/13 全部真红**（M1 / M2 / M3 / M10 / M11 / M12 / M15 / M16 / M17 / M18 / M19 / M20 / **M21**）：
  锚点命中数全 1、**全是断言失败**、**无编译失败、无 panic**、md5 还原一致、还原后全绿。
  （副本放在 `D:/tmp/p45fix3/`，**跑完即删**，从未入库。）

### 第六轮（2026-12-03 10:37）：Task 2 交回 ⇒ 协调方独立验收

- **实施交回**：`2e02023`（代码：`internal/gateway/token.go` + `token_test.go` + `server.go`）/
  `d3d88bf`（报告）。状态 **DONE**。
- **协调方独立复验**（不信报告，信命令）：
  - **越权文件检查**（`f58c4fd..HEAD`）⇒ 代码提交只含那三个文件、报告提交只含报告文件 ⇒ **无越权**；
  - `internal/gateway/token.go` 与**方案 §3.4 逐字一致**；`internal/gateway/token_test.go`
    与**方案 §5.4 逐字一致** ⇒ **实现 = 方案**；
  - `internal/gateway/server.go` = 基线 **+ 方案 §3.5 的四处**（gofmt 之后逐字一致，
    **只差一个空行** —— 实施者在 `ctx := r.Context()` 之后留了一行空白）⇒ 已在 §3.5 ④ **补上那个空行**；
  - **索引版 `gofmt -d`** 三个文件 ⇒ **输出全为空**；
  - `go build ./...` / `go vet ./...` / `go test ./... -count=1` **rc=0**；
  - **独立重跑 Task 2 的八条变异**（仓库外副本，**跑完即删**）⇒ **8/8 全部真红**。
- ⚠️ **两条变异第一次跑是「假红」，已当场订正方案（代码不动）**：
  - **P45-M13**：协调方第一版脚本把鉴权块**挪到了限流块之前**（而不是方案说的「限流块之后」）
    ⇒ 那时 `req.N` 还没定义 ⇒ **编译失败** ⇒ 这是**脚本写错**，不是实现的问题
    ⇒ 改成方案原意（挪到限流块之后）后 **真红**；
  - **P45-M14**：**方案自己的锚点写法**会导致**整块**替换 ⇒ `err` 变成未使用的局部变量
    ⇒ **编译失败 = 假红**（硬约束 #13）⇒ 已把方案改成**只换 `return` 那一行**，
    改后**真红**（T45.15 红在断言失败）。
- **实施者的顾虑**：gofmt 会因为新加的 `authenticator` 字段（14 字符）比 `rateLimitKey`（12 字符）长
  而**重排** `&Server{…}` 复合字面量的对齐列（连带 8 行空白）⇒ 协调方裁定：
  **保 gofmt 干净**（索引版 `gofmt -d` 必须为空是仓库硬规则）⇒
  **空白连带改动不算「第五处功能改动」**。

### 第七轮（2026-12-03 10:52）：Task 2 任务评审交回 ⇒ **先订正方案**，再进修复轮 1

- **评审交回**：`docs/orchestration/reports/P4-5-task2-review.md`。
  **规格 ✅ / 质量 ✅、Critical 0 / Important 1 / Minor 3**；T45.13~T45.23 十一条**逐条**核对通过；
  八条变异独立复跑 **8/8 真红**；401 正文实测**不含** secret / 哈希 / id。
- **那 1 条 Important**：**`ctx` 在鉴权之前捕获** ⇒ 令牌**传不到下游** ⇒
  P4-6 的取数口子 `TokenFromContext(ctx)` 在记账点上**恒为空** ⇒ 用量**静默归不到 token id**。
  ⚠️ 评审指出：方案 §三·3.5 ④ **逐字如此** ⇒ **实施没有偏差**，是**方案自己的参考实现有缺陷**
  ⇒ 按先例**先订正方案**（§三·3.5 ④-a/④-c + T45.32 + P45-M22 + §七），再派修复轮 1。
- **协调方在「仓库外副本」上复验了订正后的参考实现**：
  `gofmt -l` **干净**；`go build ./...` / `go vet ./...` / `go test ./internal/gateway/ -count=1` **rc=0**；
  **九条变异 9/9 全部真红**（M4 / M5 / M6 / M7 / M8 / M9 / M13 / M14 / **M22**）：
  锚点命中数全 1、**全是断言失败**、**无编译失败、无 panic**、md5 还原一致、还原后全绿。
  （副本放在 `D:/tmp/p45t2f1/`，**跑完即删**，从未入库。）
- ⚠️ **P45-M22 的两个锚点要一起做**（删掉新的 `ctx` + 在函数开头插回旧的）：
  只删不插 ⇒ `ctx` 未定义 ⇒ **编译失败 = 假红**。

### 第八轮（2026-12-03 11:0x）：修复轮 1 交回 ⇒ 协调方独立验收 + 范围化复评**通过** ⇒ **本卡归档**

- **实施交回**：`707ee9a`（代码：`internal/gateway/server.go` + `token_test.go`）/ `0e2a7d2`（报告）。状态 **DONE**。
- **协调方独立复验**（不信报告，信命令）：
  - **越权检查**（`a1be377..HEAD`）⇒ 只含那三个文件、两个提交各自只碰该碰的文件 ⇒ **无越权**；
  - `server.go` 与 `token_test.go` 与**订正后方案的参考实现逐字一致**（6877 / 10579 chars）；
  - **索引版 `gofmt -d`** 两个文件 ⇒ **输出全空**；
  - `go build ./...` / `go vet ./...` / `go test ./internal/gateway/ -count=1` /
    **`go test ./... -count=1`** ⇒ **rc=0**；
  - `TestTokenReachesDownstreamContext` 单跑 ⇒ **PASS**；
  - **独立重跑九条变异**（仓库外副本，跑完即删）⇒ **9/9 全部真红**（含 **M22**）：
    锚点命中全 1、**红在断言失败**、**无编译失败、无 panic**、md5 还原一致、还原后全绿。
- **范围化复评**（`subagent(a63eba2628bf6de04)`，model `sonnet`）：
  **规格 ✅ / 质量 ✅、Critical 0 / Important 0 / Minor 3**；
  **I-1 判定为已闭合**（`ctx := r.Context()` 确在鉴权块**之后**、鉴权块逐字未改、
  `generateAll(ctx, req)` 拿到的 ctx **带令牌**）；
  复评员**自己做的变异**（删与插同时做）⇒ **编译通过**、`go test` rc=1、**红在断言**
  （`下游拿到的 context 里没有令牌`）、**只红这一条**；变异后的 md5 **恰好等于修复前文件的 md5**
  ⇒ 变异精确还原了原状态（**交叉验证**）；还原后全绿，副本与脚本跑完即删。
- 复评的 3 条 Minor 记 **M504 / M505 / M506** ⇒ **不进修复轮**：
  M-1（用例自造网关没复用 `newAuthServer`，brief 不许改该辅助函数）、
  M-2（`ctxClient.gotCtx` 无锁，`generateAll` 并发化那天会变竞争源）、
  M-3（白名单块注释仍写「白名单在最前面」，**上一轮遗留**，本轮 brief 不许改 ⇒ 转 P4-6）。
- ⇒ **本卡两个 Task 全部完成 ⇒ 归档**。
