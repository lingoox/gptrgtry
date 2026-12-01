# P3-2 账号身份模型与窄表补齐 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让账号表能完整表达「这个账号绑了哪个指纹模板、哪个 device id、哪个 session id、哪个出口 IP」，并能从一条账号记录**装配出可直接用的身份**（`pool.Identity`）。

**Architecture:** 分两层。**存储层**（`internal/pool/sqlite`）只管存取，一个新列 `session_id` 补进窄表；**模型层**（`internal/pool/model.go`，新建）负责把一条账号记录装配成「完整画像 + 设备 + 会话 + 代理」，也就是 `Identity`。`pool.Store` **接口一个字都不改** —— 装配能力是领域模型上的方法，不是存储契约的一部分。

**Tech Stack:** Go 1.25（模块 `gptrgtry`）/ `modernc.org/sqlite` v1.38.2（纯 Go，无 cgo）/ `internal/browserfp` 模板库（append-only，模板 id 1..12）

---

## 背景：P3-1 已经交付了什么，P3-2 补什么

**P3-1 已交付（不要重复做）**：

| 已交付 | 在哪 |
|---|---|
| `pool.Store` 接口（15 个方法，含租约原语） | `internal/pool/store.go` |
| `pool.Account` 结构体（窄：只有 `FingerprintID int`，没有画像大串） | `internal/pool/store.go` |
| 窄账号表 schema（19 列） | `internal/pool/sqlite/schema.sql` |
| SQLite 实现（插入/读/更新/列表/租约/状态/计数） | `internal/pool/sqlite/sqlite.go` |
| 39 条单测 | `internal/pool/sqlite/sqlite_test.go` |

**P3-2 要补的三处**（都是核对过代码后确认的**真实缺口**，不是重造轮子）：

### 缺口 1 —— 窄表里**没有 `session_id` 列**

- 卡片 P3-2 的「坑」写明：**「device_id 与 session_id 要分开存：auth 域用 SessionID，chatgpt.com 域用 DeviceID」**。
- `internal/imgapi/imgapi.go` 的 `Config` **已经有** `SessionID` 字段，它进 `Oai-Session-Id` 请求头（`imgapi.go:164-165`），为空时回落成 `DeviceID`。
- 但账号表（`schema.sql`）**没有这一列**，`pool.Account` **也没有这个字段** ⇒ 现在**没法把一个账号的会话 id 存下来**。
- 规格 §12.2 的建表语句里也没有这一列，规格 §6 写的是「device_id + session_id**?**」（带问号 = 当时没定）。
  **本计划把它定下来**：加列，理由见下面的「关键决定」。

### 缺口 2 —— 没有「账号 → 身份」的装配入口

账号表里存的是 `fingerprint_id`（一个整数），但真正发请求需要**完整的画像**（16 个维度）+ device_id + session_id + 代理。
现在没有任何地方做「id → 模板」的解析，也没有地方定义「session 为空怎么回落」。
⇒ P3-4（取号 → 建客户端）、P3-5（导入 → 固定身份）、P4-1（网关）会各写一遍，复制三份、改一处漏两处。

### 缺口 3 —— `device_id` 允许空串（账本 **M85**，P3-5 之前必须拍板）

`schema.sql` 里 `device_id TEXT NOT NULL UNIQUE`，但 **NOT NULL 挡不住空串** ⇒
一批账号都能塞空串，第二条报的还是「设备 id 已被占用」，**错误信息完全指错方向**。
（规格 §12.2：「两个号共用一个 device_id = 同一台机器登了两个号，比共用指纹严重得多」—— 空串就是全体共用。）

---

## 关键决定（本计划已拍板，实施者照做即可）

| 决定 | 内容 | 理由 |
|---|---|---|
| **D1** | 窄表**加 `session_id TEXT UNIQUE`**（可空） | 账号表必须能表达「这个号的会话 id」。可空 = 兼容现在的行为；UNIQUE = 两个号共用一个会话 id 同样是「同一台浏览器登了两个号」。SQLite 的 UNIQUE 允许多个 NULL ⇒ 没设会话 id 的账号可以有很多个 |
| **D2** | **空 `session_id` 的含义 = 回落成 `device_id`** | 与 `internal/imgapi` 现有语义**完全一致**（`imgapi.go:108-111`）：`sessionID == "" ⇒ sessionID = DeviceID`。上游对这个头没有强要求，但**不能是空串**（空串会被当成「没有会话」） |
| **D3** | **`session_id` 与 `device_id` 必须不同** | 真浏览器里 device-id 是设备级 UUID、session-id 是会话级 UUID，**两个值不一样**。如果每个号的 session-id 都等于 device-id，上游一眼就能看出这是模板农场。**注意**：本卡只保证「两个字段各自存各自的」，**「必须不同」由 P3-5 生成身份时保证**（P3-5 的活） |
| **D4** | **不加 `exit_ip` 列** | 出口 IP **不是账号的属性**，它是 `proxy_identity` 在代理层（P0-4）解析出来的结果。账号表存 `proxy_url` + `proxy_identity` 就够了 —— 存一份会过期的出口 IP 反而会漂 |
| **D5** | `internal/pool` **可以** import `internal/browserfp`，但**不可以** import `internal/imgapi` | browserfp 是**代码级资产**（规格 §12.1：指纹是代码级资产，集中可审计），pool 用它解析模板 id 是自然的；imgapi 是**协议客户端**，是 pool 的**消费者**不是依赖 —— 反过来 import 会让「imgapi 不碰账号池」（规格 §12.3）变成谎言。`pool.Store` **接口保持零依赖**（装配是领域模型上的方法，不是存储契约） |
| **D6** | **`InsertAccount` 不校验 `fingerprint_id` 是否存在** | 模板 id 存在与否**在 `Identity()` 里查**。理由：① 存储层不该为「模板库」这个代码级资产做耦合校验；② P3-5 导入时本来就要解析模板来选一条，**自然会发现 id 不存在**；③ 加了会破坏 P3-1 已交付的契约（现有往返测试用 `FingerprintID: 42` 这个不存在的 id 当任意值） |
| **D7** | **`InsertAccount` 挡空 `device_id`** | 解决 **M85**（账本里标着「P3-5 之前必须拍板」，本卡就是那个时机）。挡法与现有 `邮箱不能为空` 一致 |
| **D8** | **不改 `pool.Store` 接口** | 本卡是「补模型与表结构」，不是「改契约」。改接口是大事，牵动全部下游 |

---

## Global Constraints

（这些约束对**每一个 task** 都生效，逐字适用）

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里**不出现**真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `test-access-token`、`test@example.com`、`test-device-1`）。
- **测试全部离线。** 本卡**完全不碰网络** —— 存储层没有上游，不需要 `httptest` 服务器。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **错误信息里不回显凭据。** 上游返回的 token / cookie / **邮箱**一律不进错误文本。**注意**：本卡新增的错误文本里**只能出现 id 与模板 id**，**绝不能出现邮箱**。
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF，`gofmt -l` 会把所有 CRLF 文件都列出来 —— **那不是缺陷**。判断格式用 `git show :<file> | gofmt -d`（无输出 = 干净）。**不要对全仓库跑 `gofmt -w`**（会把几十个无关文件的行尾改掉，污染 diff）。
- **注释与文档用中文**，代码标识符用英文；注释说「**为什么**」，不只说「是什么」。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
- **本卡额外要求**：`CGO_ENABLED=0 go build ./...` 也必须通过（纯 Go 驱动就是这个目的）。
- **提交用显式路径**（`git add internal/pool`），**不要** `git add -A` / `git add .`。

---

### Task 1: 身份模型（`internal/pool/model.go`）

**Files:**
- Create: `internal/pool/model.go`
- Create: `internal/pool/model_test.go`

**Interfaces:**
- Consumes: `pool.Account`（P3-1 已交付，在 `internal/pool/store.go`）、`browserfp.TemplateByID(id int) (*browserfp.Template, bool)`（`internal/browserfp/templates.go:363`）
- Produces:
  - `type Identity struct { Template browserfp.Template; DeviceID string; SessionID string; ProxyURL string; ProxyIdentity string }`
  - `func (id Identity) EffectiveSessionID() string`
  - `func (a Account) Identity() (Identity, error)`
  - `pool.Account` 新增字段 `SessionID string`

- [ ] **Step 1: 给 `pool.Account` 加 `SessionID` 字段**

在 `internal/pool/store.go` 的 `Account` 结构体里，`DeviceID` 那一组后面加：

```go
	// SessionID 是会话标识,进 oai-session-id 请求头。
	// 空 = 没单独设,实际用 DeviceID 顶上(见 Identity.EffectiveSessionID)。
	//
	// ⚠️ 它和 DeviceID 是**两回事**:DeviceID 是设备级(每号固定),
	// SessionID 是会话级。真浏览器里这两个值不一样。
	SessionID string
```

- [ ] **Step 2: 写失败的测试**

新建 `internal/pool/model_test.go`（包名 `pool`，不是 `pool_test` —— 测试要能用包内的东西）：

```go
package pool

import (
	"strings"
	"testing"

	"gptrgtry/internal/browserfp"
)

// 模板 id 必须能在模板库里找到 —— 找不到时 Identity 要报错,
// 绝不能回落到随机模板(那会让这个号的画像变掉)。
func TestAccountIdentity_ResolvesTemplate(t *testing.T) {
	a := Account{
		ID:           7,
		Email:        "test@example.com",
		FingerprintID: 1,
		DeviceID:     "test-device-1",
		SessionID:    "test-session-1",
		ProxyURL:     "http://127.0.0.1:1080",
		ProxyIdentity: "test-proxy-identity",
	}
	id, err := a.Identity()
	if err != nil {
		t.Fatalf("Identity: %v", err)
	}
	if id.Template.ID != a.FingerprintID {
		t.Errorf("模板 id = %d,想要 %d", id.Template.ID, a.FingerprintID)
	}
	if id.Template.UA == "" {
		t.Error("模板的 UA 是空的")
	}
	if id.DeviceID != "test-device-1" || id.SessionID != "test-session-1" {
		t.Errorf("设备/会话对不上: %q / %q", id.DeviceID, id.SessionID)
	}
	if id.ProxyURL != "http://127.0.0.1:1080" || id.ProxyIdentity != "test-proxy-identity" {
		t.Errorf("代理绑定对不上: %q / %q", id.ProxyURL, id.ProxyIdentity)
	}
}

// 模板 id 不存在时必须报错,且**错误文本里不能有邮箱**。
func TestAccountIdentity_UnknownTemplateIsError(t *testing.T) {
	a := Account{
		ID:            7,
		Email:         "test@example.com",
		FingerprintID: 999999,
		DeviceID:      "test-device-1",
	}
	_, err := a.Identity()
	if err == nil {
		t.Fatal("模板 id 不存在时想要报错,却成功了")
	}
	if strings.Contains(err.Error(), a.Email) {
		t.Errorf("错误文本里出现了邮箱: %v", err)
	}
}

// session 回落规则:空 ⇒ 顶 DeviceID;非空 ⇒ 用它自己的。
func TestIdentity_EffectiveSessionID(t *testing.T) {
	if got := (Identity{DeviceID: "test-device-1"}).EffectiveSessionID(); got != "test-device-1" {
		t.Errorf("空 session 的回落值 = %q,想要 %q", got, "test-device-1")
	}
	if got := (Identity{DeviceID: "test-device-1", SessionID: "test-session-1"}).EffectiveSessionID(); got != "test-session-1" {
		t.Errorf("有 session 时的值 = %q,想要 %q", got, "test-session-1")
	}
}

// 模板库必须真的有 id 1 —— 上面第一条测试依赖它。
func TestAccountIdentity_TemplateLibraryHasID1(t *testing.T) {
	if _, ok := browserfp.TemplateByID(1); !ok {
		t.Fatal("模板库里没有 id=1")
	}
}
```

- [ ] **Step 3: 跑测试确认失败**

```bash
go test ./internal/pool/ -run 'TestAccountIdentity|TestIdentity_Effective' -count=1
```

Expected: **编译失败** —— `a.Identity undefined`、`id.EffectiveSessionID undefined`、`Account.SessionID undefined`。

- [ ] **Step 4: 实现 `internal/pool/model.go`**

新建文件，内容如下（**照抄**，注释是需求的一部分）：

```go
package pool

import (
	"fmt"

	"gptrgtry/internal/browserfp"
)

// Identity 是账号绑定的身份:画像 + 设备 + 会话 + 出口。
//
// ⚠️ 为什么要有这一层:账号表里存的是 fingerprint_id(一个整数),
// 而真正发请求需要的是**完整的画像**(16 个维度)+ device_id + session_id + 代理。
// 没有这一层,P3-4(取号→建客户端)、P3-5(导入→固定身份)、P4-1(网关)
// 都要各写一遍「id → 模板」的解析和「session 回落」的规则 ——
// 复制三份,改一处漏两处。
//
// ⚠️ 本包**不 import internal/imgapi**:imgapi 是协议客户端,
// 是账号池的**消费者**而不是依赖(规格 §12.3:imgapi 不碰账号池)。
// 反过来 import 会让那条边界变成谎言。
//
// ⚠️ ProxyURL 里可能含代理口令 —— 不得进日志与错误文本。
type Identity struct {
	// Template 是这个账号绑定的完整画像。
	//
	// ⚠️ 它是**值**不是指针:模板是 append-only 的只读资产,
	// 拷一份出来没人能改坏它(Profile 全是标量,拷贝是浅拷贝但没有引用类型字段)。
	Template browserfp.Template

	// DeviceID 是每号唯一的设备标识:进 25 字段 [14]、oai-device-id 头。
	DeviceID string

	// SessionID 是会话标识:进 oai-session-id 头。
	// 空 = 没单独设,实际用 EffectiveSessionID() 的回落值。
	SessionID string

	// ProxyURL 是这个号绑定的代理;ProxyIdentity 是粘性身份。
	//
	// ⚠️ 出口 IP **不在这里** —— 出口 IP 是代理层(P0-4)按身份解析出来的结果,
	// 不是账号的属性。存一份会过期的出口 IP 只会漂。
	ProxyURL      string
	ProxyIdentity string
}

// EffectiveSessionID 返回实际会发出去的会话 id。
//
// ⚠️ 回落规则与 internal/imgapi 现有语义**完全一致**
// (imgapi.go:108-111):空 ⇒ 复用 DeviceID。
// 上游对这个头没有强要求,但不能是空串 —— 空串会被当成「没有会话」。
func (id Identity) EffectiveSessionID() string {
	if id.SessionID != "" {
		return id.SessionID
	}
	return id.DeviceID
}

// Identity 从一条账号记录装配出身份。
//
// ⚠️ 模板 id 查不到时**必须报错,绝不能回落到随机模板** ——
// 回落到随机模板 = 这个账号的画像会变,直接破坏「每账号固定指纹」这个前提。
func (a Account) Identity() (Identity, error) {
	tpl, ok := browserfp.TemplateByID(a.FingerprintID)
	if !ok {
		// ⚠️ 错误文本里只有 id 与模板 id —— **绝不带邮箱**。
		return Identity{}, fmt.Errorf("账号 id=%d 的指纹模板 %d 不存在", a.ID, a.FingerprintID)
	}
	return Identity{
		Template:      *tpl,
		DeviceID:      a.DeviceID,
		SessionID:     a.SessionID,
		ProxyURL:      a.ProxyURL,
		ProxyIdentity: a.ProxyIdentity,
	}, nil
}
```

- [ ] **Step 5: 跑测试确认通过**

```bash
go test ./internal/pool/ -count=1
```

Expected: PASS（4 条新测试 + P3-1 已有的 `store_test.go` 全绿）。

- [ ] **Step 6: 提交**

```bash
git add internal/pool/store.go internal/pool/model.go internal/pool/model_test.go
git commit -m "feat(pool): 账号身份模型(Identity),从账号记录装配画像/设备/会话"
```

提交信息末尾加：

```
Co-Authored-By: Claude Code <noreply@anthropic.com>
```

---

### Task 2: 窄表补 `session_id` + 挡空 `device_id`

**Files:**
- Modify: `internal/pool/sqlite/schema.sql`（加一列）
- Modify: `internal/pool/sqlite/sqlite.go`（`accountColumns` / `scanAccount` / `InsertAccount` / `UpdateAccount`）
- Modify: `internal/pool/sqlite/sqlite_test.go`（追加测试）

**Interfaces:**
- Consumes: Task 1 的 `pool.Account.SessionID`
- Produces: 存储层能存取 `session_id`；`InsertAccount` 拒绝空 `device_id`

- [ ] **Step 1: 改 schema**

`internal/pool/sqlite/schema.sql` 里，把

```sql
  device_id         TEXT    NOT NULL UNIQUE,
```

改成

```sql
  device_id         TEXT    NOT NULL UNIQUE,
  -- session_id 是会话标识,进 oai-session-id 头;空 = 没单独设(回落 device_id)。
  -- ⚠️ UNIQUE 允许出现多个 NULL,所以「没设会话 id」的账号可以有任意多个。
  session_id        TEXT    UNIQUE,
```

（**只加这一列，别动别的。**）

- [ ] **Step 2: `accountColumns` 加一列**

`internal/pool/sqlite/sqlite.go:159`：

```go
const accountColumns = `id, email, access_token, refresh_token, status, status_until,
	fingerprint_id, device_id, session_id, image_remaining, image_reset_at, quota_checked_at,
	forbidden_count, used_count, last_error, proxy_url, proxy_identity,
	created_at, updated_at`
```

⚠️ **列顺序变了** —— 下面 `scanAccount` 的 Scan 参数顺序必须跟着改，否则会串列。

- [ ] **Step 3: `scanAccount` 读这一列**

`internal/pool/sqlite/sqlite.go` 的 `scanAccount`：在 var 块里加 `sessionID sql.NullString`，
在 `sc.Scan(...)` 的**对应位置**加 `&sessionID`（位置 = `&a.DeviceID` 之后），
并在取值区加 `a.SessionID = sessionID.String`。

- [ ] **Step 4: `InsertAccount` 写这一列 + 挡空 device_id**

`InsertAccount` 的 INSERT 列表里，`device_id` 后面加 `session_id`，
VALUES 的 `?` 数量 +1，参数里 `a.DeviceID` 后面加 `nullString(a.SessionID)`
（**用 `nullString`** —— 空串要存成 SQL NULL，否则多个空串会撞 UNIQUE）。

同时在函数开头的校验区（`email` 校验之后）加：

```go
	if strings.TrimSpace(a.DeviceID) == "" {
		return 0, errors.New("设备 id 不能为空")
	}
```

（`strings` 已经 import 了；若没有就加上。）

- [ ] **Step 5: `UpdateAccount` 更新这一列**

`UpdateAccount` 的 UPDATE 列表里，`device_id = ?` 后面加 `session_id = ?`，
参数里对应加 `nullString(a.SessionID)`。
（`UpdateAccount` 本来就能改 `device_id`，`session_id` 与它同一性质 —— 都是「身份标识」，不是「状态」。）

- [ ] **Step 6: 写失败的测试**

在 `internal/pool/sqlite/sqlite_test.go` **末尾追加**（不要改已有测试）：

```go
// session_id 必须能原样往返 —— 它进 oai-session-id 头,不能丢。
//
// ⚠️ 这里**两条路径都要钉**:直接带 session_id 插入(钉 INSERT 的列),
// 以及事后用 UpdateAccount 改(钉 UPDATE 的列)。
// 只测后者的话,INSERT 漏掉这一列也测不出来。
func TestInsertGet_SessionIDRoundTrip(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	// ① 插入时就带上 session_id
	id, err := st.InsertAccount(ctx, pool.Account{
		Email:         "sess@example.com",
		AccessToken:   "test-access-token",
		RefreshToken:  "test-refresh-token",
		Status:        pool.StatusFresh,
		FingerprintID: 1,
		DeviceID:      "test-device-1",
		SessionID:     "test-session-1",
	})
	if err != nil {
		t.Fatalf("InsertAccount: %v", err)
	}
	got, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if got.SessionID != "test-session-1" {
		t.Errorf("插入后 session id = %q,想要 %q", got.SessionID, "test-session-1")
	}

	// ② 再用 UpdateAccount 改成另一个值
	got.SessionID = "test-session-2"
	if err := st.UpdateAccount(ctx, got); err != nil {
		t.Fatalf("UpdateAccount: %v", err)
	}
	got2, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if got2.SessionID != "test-session-2" {
		t.Errorf("更新后 session id = %q,想要 %q", got2.SessionID, "test-session-2")
	}
}

// 没设 session id 的账号:存成 NULL,读回来是空串。
func TestInsertGet_EmptySessionIDRoundTripsAsEmpty(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertFresh(t, st, "nosess@example.com")
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.SessionID != "" {
		t.Errorf("没设 session id 时读回来 = %q,想要空串", a.SessionID)
	}
}

// 两个号共用一个 session id 必须被拒 —— 那等于「同一台浏览器登了两个号」。
func TestInsertAccount_DuplicateSessionIDRejected(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	a1 := pool.Account{
		Email:         "dup1@example.com",
		AccessToken:   "test-access-token",
		RefreshToken:  "test-refresh-token",
		Status:        pool.StatusFresh,
		FingerprintID: 1,
		DeviceID:      "test-device-1",
		SessionID:     "test-session-shared",
	}
	if _, err := st.InsertAccount(ctx, a1); err != nil {
		t.Fatalf("插入第一个号: %v", err)
	}
	a2 := a1
	a2.Email = "dup2@example.com"
	a2.DeviceID = "test-device-2"
	if _, err := st.InsertAccount(ctx, a2); err == nil {
		t.Fatal("两个号共用一个 session id 时想要报错,却成功了")
	}
}

// device_id 不能是空串 —— 全批账号共用空串 =「同一台机器登了所有号」。
func TestInsertAccount_EmptyDeviceIDRejected(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	_, err := st.InsertAccount(ctx, pool.Account{
		Email:         "nodev@example.com",
		AccessToken:   "test-access-token",
		RefreshToken:  "test-refresh-token",
		Status:        pool.StatusFresh,
		FingerprintID: 1,
		DeviceID:      "",
	})
	if err == nil {
		t.Fatal("空 device id 时想要报错,却成功了")
	}
	if strings.Contains(err.Error(), "nodev@example.com") {
		t.Errorf("错误文本里出现了邮箱: %v", err)
	}
}
```

（`strings` 若未 import 就加上。）

- [ ] **Step 7: 跑测试确认通过**

```bash
go test ./internal/pool/... -count=1
```

Expected: PASS。**如果 `TestInsertGet_SessionIDRoundTrip` 红了**，说明 Step 2~5 有一处漏改（最常见：列顺序与 Scan 参数顺序没对齐）。

- [ ] **Step 8: 提交**

```bash
git add internal/pool/sqlite/schema.sql internal/pool/sqlite/sqlite.go internal/pool/sqlite/sqlite_test.go
git commit -m "feat(pool): 窄账号表补 session_id 列,并挡空 device_id"
```

提交信息末尾加：

```
Co-Authored-By: Claude Code <noreply@anthropic.com>
```

---

## 变异自证（**五条都要自己跑，交不出证据等于没做**）

改动完成后，**故意把实现改坏，确认对应测试变红，再 `git checkout --` 还原**。
每条都要在报告里贴**真实的 RED 输出**。

| # | 怎么改坏 | 哪个测试必须变红 |
|---|---|---|
| **M1** | `Identity()` 里模板查不到时改成「返回一条随机模板」（`browserfp.RandomTemplate(nil)`）而不是报错 | `TestAccountIdentity_UnknownTemplateIsError` |
| **M2** | `EffectiveSessionID()` 改成永远返回 `id.DeviceID` | `TestIdentity_EffectiveSessionID` |
| **M3** | `InsertAccount` 的 INSERT 列表里去掉 `session_id` | `TestInsertGet_SessionIDRoundTrip`（前半段红） |
| **M4** | `UpdateAccount` 的 UPDATE 列表里去掉 `session_id` | `TestInsertGet_SessionIDRoundTrip`（后半段红） |
| **M5** | `InsertAccount` 里去掉空 `device_id` 的检查 | `TestInsertAccount_EmptyDeviceIDRejected` |

**临时探针跑完立刻 `git checkout --` 还原**，还原后 `go test ./internal/pool/... -count=1` 必须仍然全绿。

> ⚠️ **不要提交任何故意改坏的代码。** 改坏 → 跑 → 看输出 → `git checkout -- <file>` → 再跑一次确认绿。

---

## 全卡自查清单（提交前逐条打勾）

- [ ] `go build ./... && go vet ./... && go test ./... -count=1` 全绿
- [ ] `CGO_ENABLED=0 go build ./...` 通过
- [ ] `git show :internal/pool/model.go | gofmt -d` 无输出；`store.go` / `sqlite.go` / `sqlite_test.go` 同样
- [ ] `internal/pool` **没有** import `internal/imgapi`
      —— 查** import 语句**：`grep -rn '"gptrgtry/internal/imgapi"' internal/pool/` 应无输出。
      ⚠️ 不要用 `grep -rn "internal/imgapi" internal/pool/` —— 那会命中 `model.go` 里提到这个包的**注释文字**（那是需求的一部分，不是 import）。
- [ ] 没有 import 环：`go build ./...` 通过即证明（`internal/browserfp` 不 import 任何 internal 包）
- [ ] `pool.Store` **接口的签名一个字都没改**（`git diff` 里 `store.go` 只多了一个字段 + 一个新文件）
- [ ] 新增/修改的错误文本里**没有邮箱、没有 token、没有代理口令**
- [ ] 五条变异自证都跑过，输出贴进报告
- [ ] `git status` 除了你要提交的文件没有别的残留

---

## 明确**不做**的事（本卡范围外）

- **不改 `pool.Store` 接口**（D8）。
- **不实现状态迁移规则** —— 那是 P3-3。
- **不实现取号策略 / 归还流程** —— 那是 P3-4。
- **不实现批量导入**（生成 device_id / session_id / 挑模板）—— 那是 P3-5。
  **本卡只负责「能存」，不负责「怎么生成」**；D3 说「session_id 与 device_id 必须不同」由 P3-5 保证。
- **不碰 `internal/browserfp` 的模板库本身**（不改模板、不加模板、不改 id）。
- **不加 `exit_ip` 列**（D4）。
- **不加迁移框架**（`PRAGMA user_version` 之类）：本项目还没发过版，旧的 `accounts.db` 直接删掉重建即可。
  改 schema 后如果本地有旧库文件，**删掉它**（报错信息会直接点名缺哪列，不会静默出错）。
