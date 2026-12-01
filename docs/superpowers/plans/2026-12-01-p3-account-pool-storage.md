# P3-1 账号池存储接口与 SQLite 实现 —— 实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development
> to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 定义账号池的存储契约（`internal/pool.Store`），并给出一个可替换的 SQLite 实现，
接口里**预留租约原语**的位置，为 P3-4（取号/归还）与 P5（多节点）留口子。

**Architecture:** **接口先行**。`internal/pool` 只放**领域类型 + 接口 + 错误**，
不含任何 SQLite 专有的东西（不出现 `[]byte`、不出现裸整数时间戳、不出现 SQL 字符串）——
这样分布式阶段换 Postgres 时**只加一个实现、不重写调度器**。
`internal/pool/sqlite` 是这个接口的第一个实现，用**纯 Go 驱动**
（`modernc.org/sqlite`，不需要 cgo），schema 按规格 §12.2 的窄账号表建，
额外加两列租约字段。

**Tech Stack:** Go 1.25 · `database/sql` · `modernc.org/sqlite` v1.38.2（纯 Go，无 cgo）·
`net/http/httptest` 不需要（本卡**完全不碰网络**）· `internal/util.NewUUID`（租约令牌）

---

## Global Constraints

以下每一条都对本卡的**每一个 task**生效，逐字适用：

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里不出现真实邮箱、密码、token、
  TOTP 密钥、代理口令。测试一律用占位值（如 `test-access-token`、`test@example.com`）。
- **测试全部离线。** 本卡**完全不碰网络** —— 不需要 `httptest` 服务器，存储层没有上游。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **错误信息里不回显凭据。** **上游返回的 token / cookie / 邮箱一律不进错误文本。**
  ⇒ 本卡的错误**只能是 sentinel 错误 + 不含凭据的上下文**（例如只带 `id`，**绝不带 email**）。
- **注释与文档用中文**，代码标识符用英文；注释说「为什么」，不只说「是什么」。
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF，`gofmt -l` 会把所有 CRLF 文件都列出来。
  **只有当 `gofmt -d` 显示真实差异时才 `gofmt -w`**，不要对全仓库跑 `gofmt -w`。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
- **本卡额外要求**：`CGO_ENABLED=0 go build ./...` 也必须通过（纯 Go 驱动就是这个目的）。

---

## 背景（实现者需要知道的上下文，一次读完）

**这个项目在做什么**：一个把 ChatGPT 账号池做成网关的 Go 项目。
「账号池」= 一批 ChatGPT 账号，每个账号固定一个浏览器指纹模板 + 一个出口 IP，
网关按「一请求一账号」取号、用完归还。

**规格里与本卡相关的原文**（`docs/superpowers/specs/2026-12-01-gpt-img2-gateway-platform-design.md`）：

- §4.6：
  > SQLite 与「多 VPS 分布式」互斥，必须早定。
  > ⇒ 建议：存储层做成接口，单机 SQLite 实现，分布式阶段换 Postgres；
  > **租约接口在单机版就要留位置**，否则分布式阶段要重写调度器。

- §5 账号状态机（9 态）：
  `fresh` / `in_use` / `cooldown` / `quota_exhausted` / `need_refresh` / `suspect` /
  `banned` / `dead` / `disabled`

- §12.2 窄账号表：

  ```sql
  CREATE TABLE accounts (
    id                INTEGER PRIMARY KEY,
    email             TEXT NOT NULL UNIQUE,
    access_token      TEXT,
    refresh_token     TEXT,
    status            TEXT NOT NULL,   -- fresh/in_use/cooldown/quota_exhausted/
                                    -- need_refresh/suspect/banned/dead/disabled
    status_until      INTEGER,        -- 状态解除时间戳
    fingerprint_id    INTEGER NOT NULL,    -- → browserfp.Templates[id]
    device_id         TEXT NOT NULL UNIQUE, -- 每号唯一
    image_remaining   INTEGER,
    image_reset_at    INTEGER,
    quota_checked_at  INTEGER,
    forbidden_count   INTEGER NOT NULL DEFAULT 0,
    used_count        INTEGER NOT NULL DEFAULT 0,
    last_error        TEXT,
    proxy_url         TEXT,
    proxy_identity    TEXT,
    created_at        INTEGER NOT NULL,
    updated_at        INTEGER NOT NULL
  );
  ```

**本卡的边界（务必守住，不要越界做别人的卡）**：

| 属于本卡 | **不属于**本卡（是别的卡） |
|---|---|
| 领域类型、状态**词表**、错误、接口 | 状态**迁移规则**（P3-3） |
| schema 建表、CRUD、租约原语的**机械实现** | 取号**策略**（选哪个号、TTL 多长、冲突怎么办）—— P3-4 |
| 指纹/device_id/出口 IP 的**列** | 绑定与批量**导入流程** —— P3-5 |
| 额度/计数的**存储原语** | 额度巡检 —— P3-6 |
| — | 429/401/403 的分级动作 —— P3-8 |

---

## 文件结构

| 文件 | 职责 |
|---|---|
| `internal/pool/store.go` | 领域类型（`Account`/`Lease`/`Status`）、状态词表、sentinel 错误、`Store` 接口 |
| `internal/pool/store_test.go` | 词表与错误的单元测试 |
| `internal/pool/sqlite/schema.sql` | 建表 DDL（`go:embed` 进包里） |
| `internal/pool/sqlite/schema_index.sql` | 索引 DDL（同样 `go:embed`） |
| `internal/pool/sqlite/sqlite.go` | `Store` 的 SQLite 实现 |
| `internal/pool/sqlite/sqlite_test.go` | 实现测试（全部离线，用 `t.TempDir()` 里的真文件） |
| `go.mod` / `go.sum` | 加 `modernc.org/sqlite` |

---

## Task 1: 存储接口 —— `internal/pool/store.go`

**Files:**
- Create: `internal/pool/store.go`
- Test: `internal/pool/store_test.go`

**Interfaces:**
- Consumes: 无（这是最底层的一个包）。
- Produces:
  - `pool.Status`（字符串类型）+ 9 个状态常量 + `Status.Valid() bool`
  - `pool.Account`（窄账号记录）
  - `pool.Lease`（租约）
  - `pool.AcquireRequest`
  - `pool.ErrNotFound` / `pool.ErrNoAvailableAccount` / `pool.ErrLeaseLost` / `pool.ErrEmailExists`
  - `pool.Store`（接口）
  - `pool.DefaultLeaseTTL`

---

### Step 1: 写失败测试

创建 `internal/pool/store_test.go`：

```go
package pool

import (
	"strings"
	"testing"
)

// Status 词表必须**恰好**是规格 §5 的 9 态 ——
// 多一个少一个都会让状态机(P3-3)与数据库里的存量数据对不上。
func TestStatus_Valid(t *testing.T) {
	valid := []Status{
		StatusFresh, StatusInUse, StatusCooldown, StatusQuotaExhausted,
		StatusNeedRefresh, StatusSuspect, StatusBanned, StatusDead, StatusDisabled,
	}
	for _, s := range valid {
		if !s.Valid() {
			t.Errorf("状态 %q 应该是合法的", s)
		}
	}
	invalid := []Status{"", "unknown", "FRESH", "in-use", "fresh "}
	for _, s := range invalid {
		if s.Valid() {
			t.Errorf("状态 %q 不该合法", s)
		}
	}
	if len(valid) != 9 {
		t.Errorf("状态词表有 %d 个,规格 §5 是 9 个", len(valid))
	}
}

// 错误里绝不能出现邮箱 —— 邮箱是凭据的一半。
func TestErrors_DontEchoEmail(t *testing.T) {
	const email = "test@example.com"
	for _, err := range []error{
		ErrNotFound, ErrNoAvailableAccount, ErrLeaseLost, ErrEmailExists,
	} {
		if strings.Contains(err.Error(), email) {
			t.Errorf("错误 %q 里出现了邮箱", err)
		}
	}
}
```

### Step 2: 跑测试，确认失败

```bash
go test ./internal/pool/... -count=1
```

Expected: FAIL —— `no Go files in .../internal/pool` 或 `undefined: StatusFresh`。
（目录还不存在时 Go 会报 `no required module provides package`；两种都算「红」。）

### Step 3: 写实现

创建 `internal/pool/store.go`：

```go
// Package pool 定义账号池的存储契约。
//
// ⚠️ 为什么先定接口再定实现:规格 §4.6 说「SQLite 与多 VPS 分布式互斥,必须早定」。
// 单机用 SQLite,分布式阶段换 Postgres ⇒ **接口里不能出现任何实现专有的类型**
// (不出现 []byte、不出现裸整数时间戳、不出现 SQL 字符串、不出现 *sql.DB),
// 否则换实现时要重写调度器 —— 而调度器是整个网关最不该重写的部分。
//
// ⚠️ 租约原语(AcquireLease/RenewLease/ReleaseLease/ReclaimExpiredLeases)在**接口里就要有位置**:
// 分布式阶段要解决「两节点同时拿到同一账号」,靠的就是这套原语。
//
// ⚠️ 本包只定义**词表**与**契约**,不定义行为:
//   - 状态**迁移规则**由状态机(P3-3)负责;
//   - 取号**策略**(选哪个号、租约多长、冲突怎么办)由调度器(P3-4)负责;
//   - 存储层只保证「原子领用」与「状态原样存取」。
package pool

import (
	"context"
	"errors"
	"time"
)

// Status 是账号状态。
//
// ⚠️ 这里只是**词表**,不是状态机 —— 哪些迁移合法由 P3-3 定义。
// 存储层只负责把状态原样存进去,不判断合不合法。
type Status string

const (
	// StatusFresh 可用,可以被领用。
	StatusFresh Status = "fresh"
	// StatusInUse 持有租约,正在处理请求。
	StatusInUse Status = "in_use"
	// StatusCooldown 收到 429,短冷却中。
	StatusCooldown Status = "cooldown"
	// StatusQuotaExhausted 额度用完,等 reset_after 到期。
	StatusQuotaExhausted Status = "quota_exhausted"
	// StatusNeedRefresh 401,待续期。
	StatusNeedRefresh Status = "need_refresh"
	// StatusSuspect 403 累计中。
	StatusSuspect Status = "suspect"
	// StatusBanned 被封禁,等人工解禁。
	StatusBanned Status = "banned"
	// StatusDead 明确不可用,等人工处理。
	StatusDead Status = "dead"
	// StatusDisabled 人工禁用。
	StatusDisabled Status = "disabled"
)

// Valid 判断 s 是不是词表里的状态。
//
// ⚠️ **大小写敏感**:状态是落库的字符串,写错一个大小写就是另一个状态,
// 数据库里看不出来但取号永远取不到 —— 所以这里宁可严格。
func (s Status) Valid() bool {
	switch s {
	case StatusFresh, StatusInUse, StatusCooldown, StatusQuotaExhausted,
		StatusNeedRefresh, StatusSuspect, StatusBanned, StatusDead, StatusDisabled:
		return true
	}
	return false
}

// DefaultLeaseTTL 是租约的默认时长。
//
// ⚠️ 5 分钟是拍的:一次生图请求正常在几十秒内跑完,
// 5 分钟足够跑完又不会让崩掉的节点把账号占太久。
// 真正的取值策略归 P3-4。
const DefaultLeaseTTL = 5 * time.Minute

// 存储层的 sentinel 错误。
//
// ⚠️ **一个都不能带凭据** —— 尤其不能带 email。
// 调用方想加上下文就自己 `fmt.Errorf("%w: id=%d", pool.ErrNotFound, id)`。
var (
	// ErrNotFound 账号不存在。
	ErrNotFound = errors.New("账号不存在")
	// ErrNoAvailableAccount 没有可领用的账号。
	ErrNoAvailableAccount = errors.New("没有可用的账号")
	// ErrLeaseLost 租约已失效(超时、被顶掉、或令牌对不上)。
	ErrLeaseLost = errors.New("租约已失效")
	// ErrEmailExists 邮箱已存在。
	ErrEmailExists = errors.New("邮箱已存在")
)

// Account 是账号池里的一条记录(窄表)。
//
// ⚠️ 这里**不存画像大串**:16 个指纹维度全在 browserfp 的模板库里,
// 表里只存 fingerprint_id —— 这是规格 §12.2 的核心要求。
type Account struct {
	ID   int64
	Email string

	// AccessToken / RefreshToken 是上游凭据 —— 只走数据库,绝不进日志或错误文本。
	AccessToken  string
	RefreshToken string

	// Status 是状态词表里的一个值。
	Status Status
	// StatusUntil 是状态解除时间;零值 = 不限时(比如 fresh、banned)。
	StatusUntil time.Time

	// FingerprintID 指向 browserfp 的模板;DeviceID 是每号唯一的设备标识
	// (规格 §12.2:两个号共用 device_id 比共用指纹严重得多)。
	FingerprintID int
	DeviceID      string

	// ImageRemaining 是 image_gen 的剩余额度。
	// ⚠️ 用指针区分「额度是 0」与「额度未知」——
	// 0 = 用完了(要下架),未知 = 还没查过(不能当成 0 处理)。
	ImageRemaining *int
	// ImageResetAt 是额度恢复时间;零值 = 未知。
	ImageResetAt time.Time
	// QuotaCheckedAt 是上次查额度的时刻;零值 = 没查过。
	QuotaCheckedAt time.Time

	// ForbiddenCount 是 403 累计次数;UsedCount 是被领用过多少次。
	ForbiddenCount int
	UsedCount      int

	// LastError 是最近一次错误的**短描述**。
	// ⚠️ 调用方传进来的必须是**已脱敏**的文本 ——
	// 存储层不脱敏(它无从判断什么算凭据),脱敏是调用方的责任。
	LastError string

	// ProxyURL / ProxyIdentity 是该号绑定的代理与粘性身份。
	// ⚠️ ProxyURL 里可能含代理口令 —— 同样不得进日志与错误文本。
	ProxyURL      string
	ProxyIdentity string

	CreatedAt time.Time
	UpdatedAt time.Time
}

// Lease 是一次取号的结果。
//
// ⚠️ Token 是**防 ABA** 的关键:归还时必须核对 token 一致,
// 否则「A 的租约超时 → 被别人领走 → A 迟到的归还把 B 的租约释放了」。
type Lease struct {
	Account   Account
	Token     string
	ExpiresAt time.Time
}

// AcquireRequest 是取号请求。
type AcquireRequest struct {
	// Candidates 限定候选账号 id;为空表示全部。
	// ⚠️ **选号是上层的责任**(P3-4 会按「最少使用」等策略挑),
	// 存储层只负责在候选里**原子地**领走一个。
	Candidates []int64
	// Now 是「现在」;零值 = 用存储实现自己的时钟。
	// ⚠️ 留这个字段是为了让租约到期能被**确定性地**测试(不用 sleep)。
	Now time.Time
	// TTL 是租约时长;零值 = DefaultLeaseTTL。
	TTL time.Duration
}

// Store 是账号池的存储契约。
//
// ⚠️ 所有方法都吃 context —— 分布式阶段换 Postgres 后,
// 网络往返要能被上层取消。
//
// ⚠️ **实现必须能替换**:任何在接口里出现 SQLite 专有类型的地方都是设计错误。
type Store interface {
	// ---- 账号 ----

	// InsertAccount 插入一个账号,返回它的 id。
	// 邮箱重复时返回 ErrEmailExists。
	InsertAccount(ctx context.Context, a Account) (int64, error)
	// GetAccount 按 id 取账号;不存在返回 ErrNotFound。
	GetAccount(ctx context.Context, id int64) (Account, error)
	// GetAccountByEmail 按邮箱取账号;不存在返回 ErrNotFound。
	GetAccountByEmail(ctx context.Context, email string) (Account, error)
	// UpdateAccount 更新账号的**资料字段**。
	// ⚠️ **不改 status、也不改租约字段** —— 状态只能经 SetStatus 或租约操作改,
	// 否则会绕开「in_use 的号不能被别人领走」这条不变量。
	UpdateAccount(ctx context.Context, a Account) error
	// ListAccounts 列出全部账号,按 id 升序。
	ListAccounts(ctx context.Context) ([]Account, error)

	// ---- 租约原语(分布式阶段就靠这套) ----

	// AcquireLease 从候选里**原子地**领用一个账号并盖上租约令牌。
	// 没有可领的返回 ErrNoAvailableAccount。
	AcquireLease(ctx context.Context, req AcquireRequest) (Lease, error)
	// RenewLease 续租;令牌对不上或已过期返回 ErrLeaseLost。
	RenewLease(ctx context.Context, token string, ttl time.Duration) (Lease, error)
	// ReleaseLease 归还租约,并把账号落到 next 状态。
	// ⚠️ **为什么要 next**:正常归还落 fresh,但「用完发现 429」的归还要落 cooldown(P3-8)。
	// 归还时顺手改状态必须和清租约在**同一个事务**里,否则中间态会被别的节点看到。
	// 令牌对不上返回 ErrLeaseLost。
	ReleaseLease(ctx context.Context, token string, next Status, until time.Time) error
	// ReclaimExpiredLeases 把「in_use 且租约已过期」的账号改回 fresh 并清掉租约,
	// 返回改了几条。
	// ⚠️ 这是**机械动作**,不判断「该不该回收」—— 什么时候回收由上层(P3-4)决定。
	ReclaimExpiredLeases(ctx context.Context, now time.Time) (int64, error)

	// ---- 状态与计数 ----

	// SetStatus 设置账号状态与解除时间;reason 是**已脱敏**的短描述,会存进 last_error。
	SetStatus(ctx context.Context, id int64, s Status, until time.Time, reason string) error
	// IncrementForbidden 把 403 计数 +1 并返回**新的**计数。
	// ⚠️ 返回新计数是为了让上层(P3-9)能直接跟阈值比 —— 读-改-写必须原子。
	IncrementForbidden(ctx context.Context, id int64) (int, error)
	// IncrementUsed 把使用次数 +1。
	IncrementUsed(ctx context.Context, id int64) error
	// SetQuota 记一次额度查询结果。
	SetQuota(ctx context.Context, id int64, remaining int, resetAt time.Time) error

	// ---- 事务 ----

	// WithTx 在一个事务里跑 fn。
	// ⚠️ fn 收到的是**绑定在事务上的** Store;fn 返回错误 ⇒ 回滚,nil ⇒ 提交。
	// fn 里绝不能再开外层事务(会死锁)。
	WithTx(ctx context.Context, fn func(Store) error) error

	// Close 关闭底层连接。
	Close() error
}
```

### Step 4: 跑测试，确认绿

```bash
go test ./internal/pool/... -count=1
```

Expected: PASS。

### Step 5: 提交

```bash
git add internal/pool/store.go internal/pool/store_test.go
git commit -m "feat(pool): 账号池存储契约 —— 类型、状态词表与租约原语"
```

提交信息末尾加：

```
Co-Authored-By: Claude Code <noreply@anthropic.com>
```

---

## Task 2: SQLite 实现 —— `internal/pool/sqlite/`

**Files:**
- Create: `internal/pool/sqlite/schema.sql`
- Create: `internal/pool/sqlite/sqlite.go`
- Create: `internal/pool/sqlite/sqlite_test.go`
- Modify: `go.mod` / `go.sum`

**Interfaces:**
- Consumes: Task 1 的 `pool.Store` / `pool.Account` / `pool.Lease` / `pool.Status` / 四个 sentinel 错误。
- Produces:
  - `sqlite.Open(dsn string, opts ...Option) (*sqlite.Store, error)`
  - `sqlite.WithClock(f func() time.Time) Option`

---

### Step 1: 加依赖（纯 Go 驱动，无 cgo）

```bash
go get modernc.org/sqlite@v1.38.2
```

> ⚠️ **版本必须钉死**：v1.38.2 的 `go` 指令是 `go 1.23.0`，与本仓库的 `go 1.25.0` 兼容。
> 别用 `@latest` —— 上游版本会漂移，`go.mod` 里必须留**具体版本号**。
>
> ⚠️ 本机 `GOPROXY=https://goproxy.cn,direct`。若下载失败，换
> `GOPROXY=https://proxy.golang.org,direct go get modernc.org/sqlite@v1.38.2` 重试。
>
> ⚠️ 这个驱动**不需要 cgo** —— 这是规格「纯 go 版本的 sqlite」的要求。
> 加完依赖后跑一次 `CGO_ENABLED=0 go build ./...` 确认。

### Step 2: 写 schema

创建 `internal/pool/sqlite/schema.sql`：

```sql
-- 账号池的窄账号表(规格 §12.2)。
--
-- ⚠️ 画像不在表里:16 个指纹维度全在 browserfp 的模板库,这里只存 fingerprint_id。
-- ⚠️ device_id 必须 UNIQUE —— 两个号共用一个 device_id =「同一台机器登了两个号」,
--    比共用指纹严重得多。
--
-- 额外加两列租约字段(lease_token / lease_expires_at):
-- 分布式阶段要解决「两节点同时拿到同一账号」,靠的就是这一对。
CREATE TABLE IF NOT EXISTS accounts (
  id                INTEGER PRIMARY KEY AUTOINCREMENT,
  email             TEXT    NOT NULL UNIQUE,
  access_token      TEXT,
  refresh_token     TEXT,
  status            TEXT    NOT NULL,
  status_until      INTEGER,
  fingerprint_id    INTEGER NOT NULL,
  device_id         TEXT    NOT NULL UNIQUE,
  image_remaining   INTEGER,
  image_reset_at    INTEGER,
  quota_checked_at  INTEGER,
  forbidden_count   INTEGER NOT NULL DEFAULT 0,
  used_count        INTEGER NOT NULL DEFAULT 0,
  last_error        TEXT,
  proxy_url         TEXT,
  proxy_identity    TEXT,
  lease_token       TEXT,
  lease_expires_at  INTEGER,
  created_at        INTEGER NOT NULL,
  updated_at        INTEGER NOT NULL
);

```

再建一个 `internal/pool/sqlite/schema_index.sql`：

```sql
-- 取号时按 status 过滤 —— 没有这个索引,账号池一大就退化成全表扫。
CREATE INDEX IF NOT EXISTS idx_accounts_status ON accounts(status);
```

### Step 3: 写实现骨架 —— `sqlite.go`（建表 + 连接）

创建 `internal/pool/sqlite/sqlite.go`，**先只写这些**（后面几步再加方法）：

```go
// Package sqlite 是 pool.Store 的 SQLite 实现。
//
// ⚠️ 为什么用 modernc.org/sqlite 而不是 mattn/go-sqlite3:
// 前者是**纯 Go**实现,不需要 cgo —— 交叉编译、静态链接、CI 镜像都不受限,
// 也符合规格「纯 go 版本的 sqlite」的要求。
package sqlite

import (
	"database/sql"
	_ "embed"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// ⚠️ Step 6 会往这个 import 块里加回 "context"(querier 接口要用)。

//go:embed schema.sql
var schemaSQL string

//go:embed schema_index.sql
var schemaIndexSQL string

// driverName 是 modernc 驱动注册的名字。
const driverName = "sqlite"

// DefaultDSN 是单机场景推荐的 DSN。
//
// ⚠️ 三个参数缺一不可:
//   - journal_mode(WAL):读写不互相阻塞;
//   - busy_timeout(5000):并发写时等锁而不是立刻报 "database is locked";
//   - _txlock=immediate:所有事务都是**写事务**,避免 SQLite 从事务升级到写锁时
//     的 BUSY 死锁(两个事务同时读、然后都想写 ⇒ 必炸)。
const DefaultDSN = "file:accounts.db?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"

// Store 是 pool.Store 的 SQLite 实现。
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// Option 是 Open 的选项。
type Option func(*Store)

// WithClock 换掉「现在」的来源,供测试确定性地控制租约到期。
func WithClock(f func() time.Time) Option {
	return func(s *Store) { s.now = f }
}

// Open 打开(或创建)一个 SQLite 库,并把 schema 建好。
//
// dsn 为空时用 DefaultDSN;传 ":memory:" 或 "file:xxx?params" 都可以。
func Open(dsn string, opts ...Option) (*Store, error) {
	if dsn == "" {
		dsn = DefaultDSN
	}
	db, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("打开 sqlite 库: %w", err)
	}
	// ⚠️ 单机场景下把连接数压到 1:SQLite 的写是整库串行的,
	// 多连接只会换来更多的 "database is locked" 与更复杂的竞态。
	// 分布式阶段换 Postgres 时这条自然消失。
	db.SetMaxOpenConns(1)
	// ⚠️ 两条 DDL **分开执行** —— 一次 Exec 能不能吃多语句取决于驱动的实现细节,
	// 分开最省心,也不必赌。
	if _, err := db.Exec(schemaSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("建表: %w", err)
	}
	if _, err := db.Exec(schemaIndexSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("建索引: %w", err)
	}
	s := &Store{db: db, now: time.Now}
	for _, o := range opts {
		o(s)
	}
	return s, nil
}
```



### Step 4: 写建表测试

创建 `internal/pool/sqlite/sqlite_test.go`（**先只写这一个测试**）：

```go
package sqlite

import (
	"path/filepath"
	"testing"
)

// Open 必须把 schema 建好 —— 库文件是**新建**的,
// 没有这一步,后面每一条 SQL 都会报 "no such table: accounts"。
// testDSN 给测试用一份**完整**的 DSN ——
// 参数要和 DefaultDSN 一致(尤其 _txlock=immediate),
// 否则测试里的事务行为和生产不一样,会漏掉锁相关的问题。
func testDSN(t *testing.T) string {
	t.Helper()
	return "file:" + filepath.Join(t.TempDir(), "t.db") +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
}

func TestOpen_CreatesSchema(t *testing.T) {
	st, err := Open(testDSN(t))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	var n int
	err = st.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='accounts'`).Scan(&n)
	if err != nil {
		t.Fatalf("查 sqlite_master: %v", err)
	}
	if n != 1 {
		t.Fatalf("accounts 表的数量 = %d,想要 1", n)
	}
}
```

### Step 5: 跑测试，确认绿

```bash
go test ./internal/pool/sqlite/... -count=1
```

Expected: PASS。

### Step 6: 加 CRUD 实现与测试

**实现**（加到 `sqlite.go`）：

- 一个内部类型 `querier`，把 `*sql.DB` 与 `*sql.Tx` 的公共部分收在一起：

  ```go
  // querier 是 *sql.DB 与 *sql.Tx 的公共部分。
  type querier interface {
  	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
  	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
  	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
  }
  ```

- `Store` 里加一个 `q querier` 字段；`Open` 里 `s.q = db`；`WithTx` 里用 `tx` 构造一个新 `Store`。
- ⚠️ **绝不能在事务里再开事务**：`Store` 里加一个 `inTx bool`；
  `WithTx` 在 `inTx` 为真时**直接返回错误**，不要 `BeginTx`
  （连接池上限是 1，外层事务占着唯一那条连接，内层 `BeginTx` 会**死等**）。
  内部实现拆成「接受 `querier` 的私有函数」，
  顶层方法自己开事务后调用它 —— 事务内的 Store 走同一条路径，不会嵌套。
- 时间一律**截断到秒**再存（`t.Truncate(time.Second)`）——
  SQLite 存的是整数秒，不截断的话读写一趟就漂了。**接口返回的也是秒精度**。
- `nil` 的时间字段（零值 `time.Time`）存成 SQL `NULL`，读回来是零值。
- `ImageRemaining` 用 `*int`：SQL `NULL` ⇔ `nil`（未知），`0` 是「额度用完了」，两者必须能分开。

实现这五个方法：

```go
// InsertAccount 插入一个账号,返回 id。
// 邮箱重复返回 pool.ErrEmailExists。
func (s *Store) InsertAccount(ctx context.Context, a pool.Account) (int64, error)

// GetAccount 按 id 取账号;不存在返回 pool.ErrNotFound。
func (s *Store) GetAccount(ctx context.Context, id int64) (pool.Account, error)

// GetAccountByEmail 按邮箱取账号;不存在返回 pool.ErrNotFound。
// ⚠️ 邮箱按小写归一化后存取 —— ChatGPT 的邮箱不区分大小写,
//   归一化才能避免「同一个号被存成两条」。
func (s *Store) GetAccountByEmail(ctx context.Context, email string) (pool.Account, error)

// UpdateAccount 更新资料字段(不含 status 与租约字段)。
func (s *Store) UpdateAccount(ctx context.Context, a pool.Account) error

// ListAccounts 列出全部账号,按 id 升序。
func (s *Store) ListAccounts(ctx context.Context) ([]pool.Account, error)
```

**测试**（加到 `sqlite_test.go`）：

| 测试名 | 断言 |
|---|---|
| `TestInsertGet_RoundTrip` | 插入一个**字段全满**的账号（tokens、status=cooldown、status_until、fingerprint_id、device_id、ImageRemaining=&7、ImageResetAt、QuotaCheckedAt、forbidden/used 计数、last_error、proxy_url/identity），读回来**逐字段相等**；`ImageRemaining` 解引用后是 7 |
| `TestGetAccount_NotFound` | 返回 `pool.ErrNotFound`（用 `errors.Is`），且**错误文本里不含邮箱** |
| `TestGetAccountByEmail_NotFound` | 返回 `pool.ErrNotFound`，错误文本里**不含邮箱** |
| `TestInsertAccount_DuplicateEmail` | 第二次插同邮箱 ⇒ `errors.Is(err, pool.ErrEmailExists)` |
| `TestUpdateAccount_KeepsStatus` | `UpdateAccount` 改资料字段 ⇒ `status` **不变**、`lease_token` **不变** |
| `TestListAccounts_OrderedByID` | 插 3 个 ⇒ `ListAccounts` 返回 3 条且 id 升序 |
| `TestTimestamps_TruncatedToSecond` | 存一个带**亚秒**的时间戳，读回来是**秒精度**（`Equal(now.Truncate(time.Second))`） |

> ⚠️ **`ImageRemaining` 的 nil 与 0 必须分别测**：nil 读回来是 nil，0 读回来是**非 nil 的 0**。

### Step 7: 加租约实现与测试

**实现**：

```go
// AcquireLease 从候选里原子地领用一个账号。
//
// ⚠️ **原子性靠两步**:先 SELECT 出候选(fresh),再对**每一个**候选跑
// `UPDATE ... WHERE id=? AND status='fresh'` —— 只有 RowsAffected==1 的那次算领到。
// 并发时两个事务抢同一个号,只有一个能改成功。
// ⚠️ 整个过程必须在一个事务里(WithTx),否则 SELECT 与 UPDATE 之间有窗口。
func (s *Store) AcquireLease(ctx context.Context, req pool.AcquireRequest) (pool.Lease, error)

// RenewLease 续租:把 lease_expires_at 往后推,并同步 status_until。
// 令牌对不上(已被顶掉/已归还)⇒ pool.ErrLeaseLost。
func (s *Store) RenewLease(ctx context.Context, token string, ttl time.Duration) (pool.Lease, error)

// ReleaseLease 归还租约:清租约字段 + 把状态落到 next。
// 令牌对不上 ⇒ pool.ErrLeaseLost(防 ABA)。
func (s *Store) ReleaseLease(ctx context.Context, token string, next pool.Status, until time.Time) error

// ReclaimExpiredLeases 把 in_use 且租约已过期的账号改回 fresh,返回改了几条。
func (s *Store) ReclaimExpiredLeases(ctx context.Context, now time.Time) (int64, error)
```

实现要点：

- 租约令牌用 `util.NewUUID()`（全仓唯一的 UUID 生成点）——
  **不要另写一份 crypto/rand 代码**。
- `AcquireRequest.Now` 为零值时用 `s.now()`；`TTL` 为零值时用 `pool.DefaultLeaseTTL`。
- `AcquireLease` 领到的账号状态是 `pool.StatusInUse`，`status_until` = 租约到期时刻。
- 候选为空时 `WHERE status='fresh'`；候选非空时**在 Go 里拼 `AND id IN (?,?,…)`**，
  **不要用 `json_each`**（那是 SQLite 的 JSON1 扩展，别给它添依赖）。
- 没有可领的 ⇒ `pool.ErrNoAvailableAccount`。

**测试**：

| 测试名 | 断言 |
|---|---|
| `TestAcquireLease_SetsInUse` | 领到后：账号 `status == in_use`、`status_until` == 租约到期时刻、令牌非空、`ExpiresAt` 非零 |
| `TestAcquireLease_SecondCallTakesAnother` | 两个 fresh 号 ⇒ 第一次领到甲、第二次领到乙（**不是同一个号**）；第三次 ⇒ `pool.ErrNoAvailableAccount` |
| `TestAcquireLease_RespectsCandidates` | 候选只给其中一个 id ⇒ 领到的就是它 |
| `TestAcquireLease_SkipsNonFresh` | 号是 `cooldown` ⇒ 领不到（`ErrNoAvailableAccount`） |
| `TestRenewLease_Extends` | 续租后 `ExpiresAt` 变大 |
| `TestRenewLease_StaleToken` | 令牌乱填 ⇒ `pool.ErrLeaseLost` |
| `TestReleaseLease_BackToFresh` | 归还后账号 `status == fresh`、租约字段清空、`last_error` 不变 |
| `TestReleaseLease_WithNextStatus` | 归还时传 `next=cooldown` ⇒ 账号状态是 `cooldown`、`status_until` 是传进去的时刻 |
| `TestReleaseLease_StaleToken` | 用旧令牌归还 ⇒ `pool.ErrLeaseLost`（**ABA 防护**） |
| `TestReclaimExpiredLeases` | 一个 in_use 且租约已过期的号 ⇒ 回收后回到 `fresh`、租约清空、返回 1；未过期的**不动** |

> ⚠️ **测试里的时间必须可控**：用 `WithClock` 把 `s.now` 固定成某个时刻，
> 需要「租约已过期」时把 `AcquireRequest.Now` 传成**将来**的时间。
> **不要用 `time.Sleep`** —— 那是 flaky 的来源。

### Step 8: 加状态/计数/额度与事务的实现与测试

**实现**：

```go
// SetStatus 设置状态与解除时间,并把 reason 存进 last_error。
func (s *Store) SetStatus(ctx context.Context, id int64, st pool.Status, until time.Time, reason string) error

// IncrementForbidden 把 403 计数 +1 并返回**新的**计数。
// ⚠️ 「+1」与「读回新值」必须在同一个事务里,否则并发下读到的是别人的值。
func (s *Store) IncrementForbidden(ctx context.Context, id int64) (int, error)

// IncrementUsed 把使用次数 +1。
func (s *Store) IncrementUsed(ctx context.Context, id int64) error

// SetQuota 记一次额度查询:remaining / reset_at / quota_checked_at。
func (s *Store) SetQuota(ctx context.Context, id int64, remaining int, resetAt time.Time) error

// WithTx 在一个事务里跑 fn;fn 返回错误 ⇒ 回滚。
func (s *Store) WithTx(ctx context.Context, fn func(pool.Store) error) error
```

**测试**：

| 测试名 | 断言 |
|---|---|
| `TestSetStatus` | 状态与 `status_until` 都落库；`last_error` = reason |
| `TestSetStatus_RejectsUnknownStatus` | 传一个不在词表里的状态 ⇒ **报错**（存储层也要挡一道，不能把垃圾状态写进库） |
| `TestIncrementForbidden_ReturnsNewCount` | 连续调三次 ⇒ 返回 1、2、3，且库里 `forbidden_count` 也是 3 |
| `TestIncrementUsed` | 调两次 ⇒ `used_count` == 2 |
| `TestSetQuota` | `image_remaining`、`image_reset_at`、`quota_checked_at` 都落库 |
| `TestWithTx_Commit` | fn 返回 nil ⇒ 改动**留下** |
| `TestWithTx_Rollback` | fn 返回一个错误 ⇒ 改动**回滚**（库里看不到） |
| `TestWithTx_NestedStoreIsBound` | fn 收到的 Store 与外层**不是同一个**（是绑定在事务上的那个）—— 但它**能**看到事务内的改动 |

### Step 9: 收尾自查

```bash
gofmt -l internal/pool/            # 只看新目录;CRLF 噪音用 git show :<file> | gofmt -d 复核
go build ./... && go vet ./... && go test ./... -count=1
CGO_ENABLED=0 go build ./...        # 纯 Go 驱动的硬要求
git status --short                 # 除了要提交的文件,没有别的残留
```

再**亲手做两条变异自证**（跑完立刻 `git checkout --` 还原）：

1. 把 `AcquireLease` 里 `UPDATE ... WHERE id=? AND status='fresh'` 的
   `AND status='fresh'` **去掉** ⇒ `TestAcquireLease_SecondCallTakesAnother` 必须变红
   （否则就变成「两个事务领走同一个号」了）。
2. 把 `ReleaseLease` 的令牌校验**去掉** ⇒ `TestReleaseLease_StaleToken` 必须变红
   （否则 ABA 防护就没了）。

两条都跑完、确认变红、还原、全绿，才算做完。

### Step 10: 提交

```bash
git add internal/pool/sqlite go.mod go.sum
git commit -m "feat(pool): 账号池存储的 SQLite 实现 —— 窄账号表与租约原语"
```

提交信息末尾加：

```
Co-Authored-By: Claude Code <noreply@anthropic.com>
```

---

## 全卡自查清单

- [ ] `go build ./... && go vet ./... && go test ./... -count=1` 全绿
- [ ] `CGO_ENABLED=0 go build ./...` 通过（纯 Go 驱动）
- [ ] `go test ./internal/pool/... -count=1` 通过
- [ ] `go.mod` 里 `modernc.org/sqlite` 是**具体版本号**，不是 `latest`
- [ ] 接口里**没有** `*sql.DB` / `[]byte` / 裸整数时间戳 / SQL 字符串
- [ ] 状态词表**恰好 9 个**，与规格 §5 一致
- [ ] 所有错误文本里**不含邮箱、token、代理口令**
- [ ] `AcquireLease` 真的原子（变异自证第 1 条变红）
- [ ] `ReleaseLease` 真的校验令牌（变异自证第 2 条变红）
- [ ] 时间戳**秒精度**往返一致
- [ ] `ImageRemaining` 的 `nil` 与 `0` 能分开
- [ ] `git status` 没有多余残留；临时探针已删
- [ ] 提交信息带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`
