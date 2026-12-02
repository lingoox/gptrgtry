# P3-5 指纹 + IP 绑定与批量导入 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 批量导入账号时，一次性把「指纹模板 id + 设备 id + 会话 id + 代理绑定」固定下来，导入之后每个账号的画像与出口稳定不变。

**Architecture:** 新增 `internal/pool/import.go`（package pool）—— 一个**纯库**的批量导入器：读 JSONL 导入文件，给每条记录配好身份，在**一个事务**里批量写进账号表。代理绑定通过一个只由基本类型组成的 `ProxyAllocator` 接口注入，**`internal/pool` 不 import `internal/proxy`**；两个具体分配器（粘性网关 / 代理池）放在 `internal/proxy/alloc.go`，靠 Go 的结构化接口满足它，两边都不新增 import 边。存储层补两处缺口：M98（`UpdateAccount` 挡空 `device_id`）、M99（`session_id` 撞车要有专属报错）。

**Tech Stack:** Go 1.25；`internal/pool`（契约 + 行为）；`internal/pool/sqlite`（`modernc.org/sqlite` v1.38.2，纯 Go 无 cgo）；`internal/browserfp`（append-only 指纹模板库，当前 12 条，id 1..12）；`internal/proxy`（粘性会话网关 / 代理池）；`internal/util`（全仓唯一的 UUID 生成点）。

## Global Constraints

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里不出现真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `test-access-token`）。
- **测试全部离线。** 一律用 `net/http/httptest` 起假服务器，任何测试都不允许访问 `chatgpt.com` 或其它真实域名。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF，`gofmt -l` 会把所有 CRLF 文件都列出来。**只有当 `gofmt -d` 显示真实差异时才 `gofmt -w`**，不要对全仓库跑 `gofmt -w`（会把几十个无关文件的行尾改掉，污染 diff）。**验格式要看索引**：`git show :<file> | gofmt -d`（空 = 干净）。
- **注释与文档用中文**，代码标识符用英文；注释说「为什么」，不只说「是什么」。
- **错误信息里不回显凭据。** 上游返回的 token / cookie / 邮箱一律不进错误文本。**本卡额外要求**：代理 URL 里通常带口令 ⇒ **带口令的代理 URL 不许进错误文本**（**已脱敏**的 URL 是允许的 —— `Redact()` 把口令抹成 `xxxxx`，那样的文本不含凭据；账本 M158/M159）。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
- **提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`。**
- **协调方提交必须用显式路径**（`git add <file>...`），**绝不 `git add -A`**。
- **`internal/pool` 不 import `internal/proxy`。** 代理相关的东西一律通过接口注入。（理由见 §一 L3。）
- **SQL 变异必须保留占位符个数。** `modernc.org/sqlite` **不校验占位符与参数个数**，多出来的参数被静默忽略 ⇒ 后面的 `?` 绑上错位的值 ⇒ 影响 0 行 ⇒ 报错与被测缺陷无关（账本 M116）。本卡的变异不涉及 SQL，但仍要知道这条。

---

## 背景：这一卡在整条链上的位置

规格 §12.2 要求「**每个账号分配的浏览器指纹 + IPv6(IP) 都做好固定**」。P3-2 把「模板 id / device id / session id」三列和「账号 → 身份」的装配入口（`Account.Identity()`）造好了；P3-3/P3-4 把状态机与租约造好了。**但到目前为止没有任何一条代码路径会往账号表里写一条账号** —— 账号表是空的。

P3-5 就是那条路径：**导入**。它要在**写入的那一刻**把身份一次性钉死：

```
导入一条记录 ⇒  模板 id（画像）  +  设备 id（设备级）  +  会话 id（会话级）  +  代理绑定（出口）
                 └─ 之后永不改变 ────────────────────────────────────────────────────┘
```

三个 id 的分工不能糊（这是本卡最容易做错的地方）：

| 值 | 层级 | 真浏览器里的含义 | 本卡的硬约束 |
|---|---|---|---|
| `fingerprint_id` | 设备型号 | 这台机器是什么配置、什么系统、什么时区 | 绑模板库里的某一条，**永不改** |
| `device_id` | 设备实例 | 这一台具体的机器的 id | **每号唯一**、**不能是空串** |
| `session_id` | 会话 | 这一次登录会话的 id | **每号唯一**、**必须与该号的 `device_id` 不同** |

`session_id == device_id` 意味着「每个号只有一台设备、且永不开新会话」—— 上游一眼就能看出这是模板农场。同理两个号共用一个 `device_id`（= 同一台浏览器登了两个号）比共用指纹严重得多。

⚠️ **本卡不改 `pool.Store` 接口。** 导入只是「多插入几条账号」，用的是已有的 `InsertAccount` / `WithTx`。存储层那两处改动（M98/M99）都是**实现层**的，不碰契约。

---

## 一、关键决定（本卡已拍板，实施者照做）

| # | 决定 | 理由 |
|---|---|---|
| **L1** | 导入格式 = **JSONL**（一行一个 JSON 对象）。字段名固定：`email`、`access_token`、`refresh_token`、`device_id`、`fingerprint_id`、`proxy_url`、`proxy_identity`。⚠️ **任何一行的失败都要带行号** —— 包括超长行（`sc.Err()`）与首行带 BOM 的情况（账本 M178/M179）。 | 批量导入是流式的；一行坏掉能精确定位到**行号**；比一个大 JSON 数组好定位。 |
| **L2** | 导入器放在 **`internal/pool/import.go`（package `pool`）**，不新建包。 | 卡片交付物写死了；`pool` 已经是「账号池的契约 + 行为」的包。 |
| **L3** | **`internal/pool` 不 import `internal/proxy`。** 代理绑定通过 `ProxyAllocator` 接口注入，接口方法**只用基本类型**（`string, string, error`）。 | ① `internal/proxy` 拖着 `internal/httpclient` + `tls-client`，让账号池核心拖着整套 TLS 客户端不合理；② 因为接口只用基本类型，`internal/proxy` 侧的实现在**不 import pool** 的前提下就能满足它（Go 的结构化接口）⇒ **两边都不新增 import 边**。 |
| **L4** | `ProxyAllocator` 是**一次性分配器**：导入时每个账号调**一次**，绑定随账号落库，**之后由数据库保证稳定**。`EmailAllocator` **额外**保证「同一 email 多次调用给出同一身份」（身份由邮箱哈希派生 —— 粘性网关的性质）；`PoolAllocator` **不**保证跨调用稳定（它是顺序发牌：「一号一未用出口」靠 `Pool.Next` 在**分配那一刻**的出口去重）。返回的 error **不得含任何凭据**（口令 / token / 邮箱）；**代理 URL 也不许以带口令的形态出现**，但**已脱敏**的 URL（`Redact()` 把口令抹成 `xxxxx`）是允许的。 | 代理 URL 带口令；「稳定」的载体是**数据库里那一行**，不是分配器的内存状态。（⚠️ 本条在 2026-12-02 实施后订正过两次 —— ① 原措辞要求「同一 email 重复调用必须给出同一个绑定」，与 §4.2 的 `PoolAllocator` 直接冲突，账本 M147；② 原措辞要求 error「不得含代理 URL」，但 `internal/proxy` 的探活错误会回显一个**已脱敏**的 URL（口令被 `Redact` 抹成 `xxxxx`），字面强度高于实现的实际行为，账本 M158。） |
| **L5** | **模板分配**：记录里给了 `fingerprint_id` 就用它（**并校验模板存在**）；没给就按**批次内序号轮询** `browserfp.Templates()[i % len]`。 | 记录里给了就尊重它（注册时用过的画像要能对上）；轮询比随机均衡，且可复现、可测。 |
| **L6** | **设备 id**：记录里给了 `device_id` 就用它；没给就 `util.NewUUID()` 新生成一个。 | 注册时用过的那个设备 id 必须保留 —— 换了就等于「注册一套、生图另一套」。 |
| **L7** | **会话 id**：**永远新生成**，且**必须与该号的 `device_id` 不同**。生成后比较，相同就**再生成**（最多 5 次），仍相同 ⇒ 报错。 | P3-2/D3。 |
| **L8** | **批内唯一性预检**：`device_id` 与 `session_id` 在批内不得重复。冲突时错误文本**同时给出两条的行号**。 | 数据库的 UNIQUE 也能兜住，但那只说「哪一列撞了」，不说「和第几行撞的」—— 批量导入最需要后者。**邮箱不预检**（数据库的 `ErrEmailExists` 够用，且邮箱要归一化，见 §一 L8 注）。 |
| **L9** | **落库初值**：`status = fresh`、`status_until` = 零值（存 NULL）、`forbidden_count = 0`、`used_count = 0`、`image_remaining` = nil（未知）、`image_reset_at` / `quota_checked_at` = 零值、`last_error` = 空。 | P3-4 方案 §七 给 P3-5 的义务。 |
| **L10** | **整批一个事务**（`store.WithTx`）：任一条失败 ⇒ **全批回滚**，不留半批状态。 | 导入是「准备后提交」；半批状态意味着池子状态不明；修好后重跑干净。 |
| **L11** | **代理分配全部在事务之外、写入之前做完**。 | 分配可能探活（要走网络）⇒ **事务里绝不能有网络调用**（账本 M91：`_txlock=immediate` 时每个事务都持写锁）。 |
| **L12** | **错误文本规范**：只允许出现**行号**与**列名/模板 id**。邮箱、token、原始行内容**一律不许出现**；**代理 URL 不许以带口令的形态出现**，但**已脱敏**的 URL（`Redact()` 把口令抹成 `xxxxx`）允许 —— 导入器用 `%w` 透传分配器的错误，那条错误里的 URL 是否已脱敏由 **L4 的契约**保证。 | 全局约束「错误信息里不回显凭据」；⚠️ 与 L4 对齐（账本 M159）：原措辞「代理 URL 一律不许出现」比 L4 更严，会和分配器透传已脱敏 URL 的实际行为打架。 |
| **L13** | **M99 修法**：`mapWriteError` 增一条 `accounts.session_id` 分支 ⇒ 报错文案 `会话 id 已被占用`。判据用**列名**（`strings.Contains(msg, "accounts.session_id")`），不用值。 | 撞车时要能一眼看出是哪一列。 |
| **L14** | **M98 修法**：`UpdateAccount` 开头加空 `device_id` 守卫，报错文案与 `InsertAccount` 同一条：`设备 id 不能为空`。 | 守卫必须**在 UPDATE 之前**，否则会先把行改坏再报错。 |
| **L15** | **不给账号表加 `exit_ip` 列**。导入不写出口 IP。 | P3-2/D4：出口 IP 是代理层按 `proxy_identity` 解析出来的**结果**，不是账号的属性；存一份会过期的值只会漂。 |
| **L16** | **不做 CLI**：本卡只交付库 + 单测。CLI 入口（读 env/CLI 指向的文件）归 P4-1 或后续卡。 | 卡片交付物写的是 `internal/pool/import.go`，验收命令是 `go test ./internal/pool/...`。库只吃 `io.Reader` ⇒ **它自己永远碰不到磁盘上的文件** ⇒ 「文件本身不入库」这条约束由结构保证。 |
| **L17** | **不做增量 upsert**：邮箱已存在 ⇒ 那条失败 ⇒ **整批回滚**。 | 导入是一次性动作；「按邮箱更新已有账号」是另一件事（且会与「身份固定」打架）。 |
| **L18** | **代理分配器放 `internal/proxy/alloc.go`**（新文件）：`EmailAllocator`（粘性网关）与 `PoolAllocator`（代理池）。 | 代理的概念归代理包；`pool` 不 import 它。 |

> **L8 注**：邮箱在库里的唯一性是按**归一化后**（小写 + 去空格）判定的，那个归一化函数在 `internal/pool/sqlite` 里是私有的。本卡**不做邮箱的批内预检**，让数据库的 `ErrEmailExists` 兜住 —— 这样不必把归一化规则复制一份到 `internal/pool`（复制规则迟早漂移，见 `internal/util/uuid.go` 的同类告诫）。

---

## 二、存储层要改的两处（M98 / M99）

### M98 · `UpdateAccount` 也要挡空 `device_id`

现在 `InsertAccount` 挡了空 `device_id`（`internal/pool/sqlite/sqlite.go:282`），`UpdateAccount` **没挡**。后果：能把某个号的 `device_id` 改成 `""` 且不报错 ⇒ 该号的 `Identity.EffectiveSessionID()` 会返回空串（因为 `SessionID` 为空时回落到 `DeviceID`，而它也是空串）⇒ 发出**空的 `oai-session-id` 头** —— 正是被反复警告的「空串会被当成没有会话」。

改法（`internal/pool/sqlite/sqlite.go`，`UpdateAccount` 函数体开头，紧跟函数签名之后）：

```go
	// ⚠️ device_id 挡空:与 InsertAccount 同一条规则 ——
	// 能把某个号的 device_id 改成空串,它的 EffectiveSessionID() 就会返回空串,
	// 发出空的 oai-session-id 头(等于「没有会话」)。
	// ⚠️ 守卫必须**在 UPDATE 之前**:先改坏再报错就晚了。
	if strings.TrimSpace(a.DeviceID) == "" {
		return errors.New("设备 id 不能为空")
	}
```

### M99 · `mapWriteError` 增 `accounts.session_id` 分支

现在只映射了 `email`（→ `pool.ErrEmailExists`）与 `device_id`（→ `设备 id 已被占用`）。`session_id` 撞车走通用兜底：`写入账号违反唯一性约束: UNIQUE constraint failed: accounts.session_id`。批量导入最容易撞它 —— 报错必须能一眼看出是哪一列。

改法（`internal/pool/sqlite/sqlite.go`，`mapWriteError` 的 `switch` 里，`accounts.device_id` 分支之后）：

```go
		case strings.Contains(msg, "accounts.session_id"):
			return errors.New("会话 id 已被占用")
```

---

## 三、导入流程（**顺序不可颠倒**）

```
读 JSONL ──► 逐条 prepare（算模板 id / 设备 id / 会话 id / 代理绑定）──► 批内重复预检 ──► 一个事务批量写
              ▲                                                        ▲
              └─ 这里可能探活（网络）                        ▲
                                                  事务之外 —— 绝不放进事务（M91）
```

### 3.1 为什么 prepare 必须在事务之外

`Allocate` 可能触发出口探活（`internal/proxy` 的 `Pool.Next` 会真的走网络）。而 SQLite 的 DSN 带 `_txlock=immediate` ⇒ **每个事务都是写事务、持着独占写锁**。把网络调用放进事务 ⇒ 一次探活 15 秒超时就把整库写锁按住 15 秒。

⇒ **顺序固定**：先把整批的身份与代理绑定算完（`prepare` 循环），再开事务写。

### 3.2 为什么整批一个事务

半批状态意味着「账号池里有一半号、另一半不知道去哪了」。批量导入是一次性动作：**要么全进，要么全不进**；修好那一条重跑即可（邮箱撞车会给出行号）。

### 3.3 三个时间线不要混

- **导入时刻**：身份在此刻钉死，之后永不改变。
- **租约时刻**（P3-4）：领用 / 归还，改的是 `status` 与租约字段，**与身份无关**。
- **额度时刻**（P3-6）：查 `image_gen` 额度，写 `image_remaining` / `image_reset_at`，**与身份无关**。

导入写入的 `status_until` 是**零值**（存 NULL），**不是**「已到期」也不是「不限时」——它表示「当前没有状态解除时间」（P3-4 卡片里的裁定：零值 ⇒ 视为已到期，但对 `fresh` 状态而言没有影响）。

---

## 四、API 全文（照抄）

### 4.1 `internal/pool/import.go`（新文件，package `pool`）

```go
package pool

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/util"
)

// sessionIDRetryLimit 是会话 id 的重试上限。
const sessionIDRetryLimit = 5

// ImportRecord 是导入文件里的一行。
//
// ⚠️ 这些字段里有**凭据**(access_token / refresh_token)——
// 解析失败时**绝不能**把原始行内容拼进错误文本。
type ImportRecord struct {
	// Email 是必填项。
	Email string `json:"email"`
	// AccessToken / RefreshToken 是上游凭据;留空也允许(后面由续期流程补)。
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	// DeviceID 是**注册时用过**的设备 id;留空则导入时新生成一个。
	DeviceID string `json:"device_id"`
	// FingerprintID 是指纹模板 id;留空(0)则按批次内序号轮询分配。
	FingerprintID int `json:"fingerprint_id"`
	// ProxyURL / ProxyIdentity 是**手工指定**的代理绑定;
	// 留空则向 ProxyAllocator 要一个。
	ProxyURL      string `json:"proxy_url"`
	ProxyIdentity string `json:"proxy_identity"`
}

// ProxyAllocator 为一个账号分配代理绑定。
//
// ⚠️ **实现方必须保证返回的 error 里不含任何凭据** ——
// 口令、token、邮箱一律不许出现。
// ⚠️ **代理 URL 也不许以「带口令的形态」出现** —— 但**已脱敏**的 URL 是允许的：
// `internal/proxy` 的 `Redact()` 会把口令抹成 `xxxxx`（保留 host 与端口），
// 那样的文本不含凭据 ⇒ 不违反本契约。
// ⚠️ **拿不准就什么都别放**：错误文本里只留一句「为什么失败」就够了。
type ProxyAllocator interface {
	// Allocate 为 email 分配一条代理绑定。
	//
	// ⚠️ 这是一个**一次性**分配器:导入时每个账号调**一次**,
	// 绑定随账号落库 —— **之后由数据库保证稳定**,不是靠分配器的内存状态。
	//
	// ⚠️ EmailAllocator 额外保证「同一 email 多次调用给出同一身份」
	// (身份由邮箱哈希派生);PoolAllocator **不**保证跨调用稳定
	// (它是顺序发牌,「一号一未用出口」靠 Pool.Next 在分配那一刻的出口去重)。
	Allocate(ctx context.Context, email string) (proxyURL string, proxyIdentity string, err error)
}

// ImportOptions 是导入器的可调项;零值即可用。
type ImportOptions struct {
	// UUID 生成 device_id / session_id;nil = util.NewUUID。
	// 测试用替身注入。
	UUID func() string
	// Templates 是可选的模板候选;nil = browserfp.Templates()。
	//
	// ⚠️ **它只影响「轮询」的候选集**(记录没给 fingerprint_id 时用)。
	// 记录**指定**了 fingerprint_id 时,一律按**全局** browserfp.TemplateByID 校验 ——
	// 模板库是画像的唯一事实源,注入一份候选列表不该另起一套编号体系(账本 M177)。
	Templates []browserfp.Template
}

// ImportResult 是一次导入的结果。
type ImportResult struct {
	// Imported 是成功写入的账号数。
	Imported int
	// IDs 是写入的账号 id(按写入顺序)。
	IDs []int64
}

// Importer 是批量导入器。
type Importer struct {
	store     Store
	allocator ProxyAllocator
	opts      ImportOptions
}

// NewImporter 构造导入器。
func NewImporter(store Store, allocator ProxyAllocator, opts ImportOptions) *Importer {
	return &Importer{store: store, allocator: allocator, opts: opts}
}

// Import 从 r 读 JSONL 并批量导入。
//
// ⚠️ **整个批次是一个事务**:任一条失败 ⇒ 全批回滚,不留半批状态。
// ⚠️ **代理分配在事务之外**:探活要走网络,事务里绝不能有网络调用(账本 M91)。
func (im *Importer) Import(ctx context.Context, r io.Reader) (ImportResult, error) {
	if im.store == nil {
		return ImportResult{}, errors.New("导入器没有存储层")
	}
	parsed, err := parseRecords(r)
	if err != nil {
		return ImportResult{}, err
	}
	if len(parsed) == 0 {
		return ImportResult{}, errors.New("导入文件里没有记录")
	}

	// ① 先把身份与代理绑定全部算好(Allocate 可能探活 ⇒ 有网络)。
	items := make([]preparedAccount, 0, len(parsed))
	for i, p := range parsed {
		it, err := im.prepare(ctx, i, p)
		if err != nil {
			return ImportResult{}, err
		}
		items = append(items, it)
	}

	// ② 批内唯一性预检:设备 id / 会话 id 不能在批内撞。
	if err := checkBatchDuplicates(items); err != nil {
		return ImportResult{}, err
	}

	// ③ 一个事务写完。
	var res ImportResult
	if err := im.store.WithTx(ctx, func(tx Store) error {
		res = ImportResult{}
		for _, it := range items {
			id, err := tx.InsertAccount(ctx, it.account)
			if err != nil {
				return fmt.Errorf("第 %d 条记录写入失败: %w", it.line, err)
			}
			res.IDs = append(res.IDs, id)
			res.Imported++
		}
		return nil
	}); err != nil {
		return ImportResult{}, err
	}
	return res, nil
}

// parsedRecord 是一行解析结果,带行号。
type parsedRecord struct {
	line int
	rec  ImportRecord
}

// parseRecords 读 JSONL。
//
// ⚠️ **错误文本里只有行号,没有原始行内容** —— 一行里可能有 access_token。
func parseRecords(r io.Reader) ([]parsedRecord, error) {
	if r == nil {
		return nil, errors.New("导入源是空的")
	}
	var out []parsedRecord
	sc := bufio.NewScanner(r)
	// 一行不到 1MB:够放一个账号,又不至于让恶意行吃光内存。
	// ⚠️ **bufio 要留判定边界的余量** ⇒ 恰好 1MB(1048576 字节)的那行**会被拒**,
	// 实际可用上限是**严格小于** 1MB(账本 M190)。
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	line := 0
	for sc.Scan() {
		line++
		text := strings.TrimSpace(sc.Text())
		if text == "" {
			// 空行跳过(不算一条记录)。
			continue
		}
		var rec ImportRecord
		if err := json.Unmarshal([]byte(text), &rec); err != nil {
			// ⚠️ 不用 err 的文本:json 的报错可能带上原始片段。
			return nil, fmt.Errorf("第 %d 行不是合法的 JSON", line)
		}
		out = append(out, parsedRecord{line: line, rec: rec})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("读取导入文件: %w", err)
	}
	return out, nil
}

// preparedAccount 是一条备好待写的账号。
type preparedAccount struct {
	line    int
	account Account
}

// prepare 备好一条账号:模板 id、设备 id、会话 id、代理绑定。
func (im *Importer) prepare(ctx context.Context, idx int, p parsedRecord) (preparedAccount, error) {
	line := p.line
	email := strings.TrimSpace(p.rec.Email)
	if email == "" {
		return preparedAccount{}, fmt.Errorf("第 %d 条记录缺少邮箱", line)
	}

	// 指纹模板:记录里指定了就用它(并校验存在);没指定就按批次内序号轮询。
	fpID := p.rec.FingerprintID
	if fpID == 0 {
		tpls := im.opts.Templates
		if len(tpls) == 0 {
			tpls = browserfp.Templates()
		}
		if len(tpls) == 0 {
			return preparedAccount{}, errors.New("指纹模板库是空的")
		}
		fpID = tpls[idx%len(tpls)].ID
	} else if _, ok := browserfp.TemplateByID(fpID); !ok {
		return preparedAccount{}, fmt.Errorf("第 %d 条记录的指纹模板 %d 不存在", line, fpID)
	}

	// 设备 id:记录里指定了就用(注册时用过的那一个);没指定就生成。
	deviceID := strings.TrimSpace(p.rec.DeviceID)
	if deviceID == "" {
		deviceID = im.newUUID()
		if deviceID == "" {
			return preparedAccount{}, fmt.Errorf("第 %d 条记录:生成设备 id 失败", line)
		}
	}

	// 会话 id:永远新生成,且必须与设备 id 不同(P3-2/D3)。
	sessionID, err := im.newSessionID(deviceID)
	if err != nil {
		return preparedAccount{}, fmt.Errorf("第 %d 条记录: %w", line, err)
	}

	// 代理绑定:记录里手工指定了就用它;没指定就向分配器要一个。
	proxyURL := strings.TrimSpace(p.rec.ProxyURL)
	proxyIdentity := strings.TrimSpace(p.rec.ProxyIdentity)
	if proxyURL == "" {
		if im.allocator == nil {
			return preparedAccount{}, fmt.Errorf("第 %d 条记录没有代理绑定", line)
		}
		u, id, err := im.allocator.Allocate(ctx, email)
		if err != nil {
			// ⚠️ 分配器的 error 里不得含任何凭据,代理 URL 也不许带口令
			//   ——契约 L4 里写死了(已脱敏的 URL 是允许的)。
			return preparedAccount{}, fmt.Errorf("第 %d 条记录分配代理失败: %w", line, err)
		}
		proxyURL, proxyIdentity = u, id
	}

	return preparedAccount{
		line: line,
		account: Account{
			Email:         email,
			AccessToken:   p.rec.AccessToken,
			RefreshToken:  p.rec.RefreshToken,
			Status:        StatusFresh,
			FingerprintID: fpID,
			DeviceID:      deviceID,
			SessionID:     sessionID,
			ProxyURL:      proxyURL,
			ProxyIdentity: proxyIdentity,
		},
	}, nil
}

// newSessionID 生成一个与 deviceID 不同的会话 id。
//
// ⚠️ 「会话 id ≠ 设备 id」是硬约束(P3-2/D3):真浏览器里这两个是不同层级的值,
// 相同 ⇒ 上游一眼看出是模板农场。
func (im *Importer) newSessionID(deviceID string) (string, error) {
	for i := 0; i < sessionIDRetryLimit; i++ {
		s := im.newUUID()
		if s != "" && s != deviceID {
			return s, nil
		}
	}
	return "", fmt.Errorf("连续 %d 次生成的会话 id 都与设备 id 相同", sessionIDRetryLimit)
}

// newUUID 取一个 UUID。
func (im *Importer) newUUID() string {
	if im.opts.UUID != nil {
		return im.opts.UUID()
	}
	return util.NewUUID()
}

// checkBatchDuplicates 预检批内的设备 id / 会话 id 是否撞车。
//
// ⚠️ 数据库的 UNIQUE 约束也能兜住,但那只会告诉你「哪一列撞了」,
// 不会告诉你「和第几行撞的」—— 批量导入最需要后者。
func checkBatchDuplicates(items []preparedAccount) error {
	devSeen := map[string]int{}
	sessSeen := map[string]int{}
	for _, it := range items {
		d := it.account.DeviceID
		if prev, ok := devSeen[d]; ok {
			return fmt.Errorf("第 %d 条与第 %d 条的设备 id 相同", it.line, prev)
		}
		devSeen[d] = it.line
		s := it.account.SessionID
		if prev, ok := sessSeen[s]; ok {
			return fmt.Errorf("第 %d 条与第 %d 条的会话 id 相同", it.line, prev)
		}
		sessSeen[s] = it.line
	}
	return nil
}
```

### 4.2 `internal/proxy/alloc.go`（新文件，package `proxy`）

```go
package proxy

import (
	"context"
	"errors"
)

// EmailAllocator 是「粘性会话网关」的账号级分配器。
//
// ⚠️ 为什么单独一个类型:StickyProvider 是**一条**代理,
// 身份在构造时就烤进了 URL;而批量导入要给**每个账号**一条 ——
// 身份不同 ⇒ 出口不同。
type EmailAllocator struct {
	cfg StickyConfig
}

// NewEmailAllocator 构造按账号分配的粘性代理分配器。
//
// ⚠️ cfg.Account 会被忽略:每号一个身份,身份由邮箱派生
// (见 AccountForEmail)。
func NewEmailAllocator(cfg StickyConfig) *EmailAllocator {
	return &EmailAllocator{cfg: cfg}
}

// Allocate 为 email 分配一条粘性代理。
//
// ⚠️ 同一 email 重复调用 ⇒ 同一个身份 ⇒ 同一个出口。
func (a *EmailAllocator) Allocate(ctx context.Context, email string) (string, string, error) {
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	cfg := a.cfg
	cfg.Email = email
	cfg.Account = ""
	p, err := NewStickyProvider(cfg)
	if err != nil {
		return "", "", err
	}
	return p.url, p.identity, nil
}

// PoolAllocator 是「代理池」的账号级分配器:一个账号一条代理。
//
// ⚠️ 出口 IP 不重复这件事由 Pool 保证(P0-4:探活 + 去重);
// 这里只是把它的一次取用包装成「按账号分配」。
type PoolAllocator struct {
	pool *Pool
}

// NewPoolAllocator 构造代理池分配器。
func NewPoolAllocator(p *Pool) *PoolAllocator {
	return &PoolAllocator{pool: p}
}

// Allocate 从池子里取一条代理。
//
// ⚠️ 粘性身份留空:文件/API 源没有「身份决定出口」这回事,
// 绑定关系由**代理 URL 本身**承担。
//
// ⚠️ **不保证跨调用稳定**:它是顺序发牌,同一 email 第二次调会拿到下一条。
// 「一号一未用出口」靠的是 Pool.Next 在**分配那一刻**的出口去重;
// 分配完之后绑定随账号落库,之后由数据库保证稳定(L4)。
func (a *PoolAllocator) Allocate(ctx context.Context, email string) (string, string, error) {
	if a.pool == nil {
		return "", "", errors.New("proxy: 代理池是空的")
	}
	px, err := a.pool.Next(ctx)
	if err != nil {
		return "", "", err
	}
	return px.URL, "", nil
}
```

---

## 五、测试用例表（**逐条都要有**）

### Task 1 的测试

`internal/pool/sqlite/sqlite_test.go`（**包名 `sqlite`**，追加到现有文件）：

| # | 测试名 | 断言 |
|---|---|---|
| T1.1 | `TestUpdateAccount_EmptyDeviceIDRejected` | `UpdateAccount` 传 `DeviceID: ""` ⇒ 返回错误，文案含 `设备 id 不能为空` |
| T1.2 | `TestUpdateAccount_WhitespaceDeviceIDRejected` | `DeviceID: "   "` ⇒ 同样被挡（用的是 `TrimSpace`） |
| T1.3 | `TestUpdateAccount_EmptyDeviceID_NoRowTouched` | 挡下之后**原行没被动过**：`GetAccount` 拿回来的 `DeviceID` 仍是旧值、`FingerprintID` 也没变 ⇒ 证明守卫在 UPDATE **之前** |
| T1.4 | `TestInsertAccount_DuplicateSessionID_NamesColumn` | 插两条 `session_id` 相同 ⇒ 第二条报错，文案含 `会话 id 已被占用`，**且不含**那个 session id 的值 |
| T1.5 | `TestInsertAccount_DuplicateDeviceID_NamesColumn` | 回归护栏：文案含 `设备 id 已被占用` |
| T1.6 | `TestInsertAccount_DuplicateEmail_IsErrEmailExists` | `errors.Is(err, pool.ErrEmailExists)` 为真 |
| T1.7 | `TestSchema_NoExitIPColumn` | 查 `PRAGMA table_info(accounts)` ⇒ **没有** `exit_ip` 列（P3-2/D4 的回归护栏） |

`internal/proxy/alloc_test.go`（新文件，**包名 `proxy`**）：

| # | 测试名 | 断言 |
|---|---|---|
| T1.8 | `TestEmailAllocator_SameEmailSameIdentity` | 同一 email 调两次 ⇒ identity 与 url 都相同 |
| T1.9 | `TestEmailAllocator_DifferentEmailDifferentIdentity` | 两个不同 email ⇒ identity 不同 |
| T1.10 | `TestEmailAllocator_DefaultIdentityIsHashed` | 默认身份模板下 identity 以 `acct-` 开头，且**不含原始邮箱** |
| T1.11 | `TestEmailAllocator_ConfigErrorDoesNotLeakToken` | endpoint 写成**内嵌凭据**且解析失败的形态（如 `http://user:<token>@127.0.0.1:not-a-port`）⇒ 返回错误，且错误文本**既不含**那个 token、**也不含** `user:<token>` 这一整段内嵌凭据。⚠️ **endpoint 必须内嵌凭据**：口令不在这条路径上时，「文本不含口令」是**恒真**的断言 ⇒ 验不到任何东西（账本 M153）。⚠️ 断言里**不许用 `"user:"` 这种通用子串**（会误伤未来的英文错误文本），且契约（L4）允许**已脱敏**的 URL ⇒ 这条只守「带口令的那一段不许出现」，**不**守「用户名不许出现」（账本 M162）。判别力由 **M19** 证明 |
| T1.12 | `TestPoolAllocator_ReturnsURLFromPool` | 用一个假 provider（假 `Provider` 实现）⇒ `Allocate` 返回池子里的那条 URL，**身份为空串** |
| T1.13 | `TestPoolAllocator_NilPoolErrors` | `NewPoolAllocator(nil)` ⇒ 报错，不 panic |
| T1.14 | `TestProber_ProbeErrorDoesNotLeakPassword` | 用**死端口**当代理（`http://user:<占位口令>@127.0.0.1:9`）、回显地址也只给 `127.0.0.1` ⇒ `Prober.Probe` 报错，且错误文本**含** `xxxxx`（口令已抹成 xxxxx）、**不含**那个占位口令。⚠️ 这是 `ExitProber` 契约里那句「✅ 默认的 `Prober` 已经这么做」的**唯一自动化守卫**（账本 **M163**）—— 注释里的承诺不能只靠人读。判别力由 **M20** 证明 |

### Task 2 的测试（`internal/pool/import_test.go`，**包名 `pool_test`**）

⚠️ **必须是 `package pool_test`**：`internal/pool/sqlite` 依赖 `internal/pool`，同包测试再 import sqlite 会 **import cycle**。

| # | 测试名 | 断言 |
|---|---|---|
| T2.1 | `TestImport_InitialStateIsFresh` | 导入 1 条 ⇒ 库里那条：`Status == fresh`、`StatusUntil.IsZero()`、`UsedCount == 0`、`ForbiddenCount == 0`、`ImageRemaining == nil` |
| T2.2 | `TestImport_SessionIDDiffersFromDeviceID` | 注入一个 UUID 生成器，**依次**返回 `["same-value", "same-value", "second-value"]`（**前两次同值、第三次另一个值**）⇒ 设备 id = 第 1 次的值、会话 id = 第 3 次的值（**两个不同的值**）且 `session_id != device_id`。⚠️ **生成器的形状不能写成「交替返回两个不同的值」** —— 那样会话 id 仍不等于设备 id，**M3 就测不出来**（账本 M138 / M171） |
| T2.3 | `TestImport_SessionIDAlwaysEqual_FailsAndWritesNothing` | 注入一个**永远返回同一个值**的生成器 ⇒ 导入报错（文案含 `会话 id`），且 `ListAccounts` **为空** |
| T2.4 | `TestImport_DeviceIDUniquePerAccount` | 默认生成器（真实 `util.NewUUID`）⇒ 两条记录的 `device_id` 不同 |
| T2.5 | `TestImport_SessionIDUniquePerAccount` | 两条记录的 `session_id` 不同 |
| T2.6 | `TestImport_TemplateRoundRobin` | 3 条记录都没给 `fingerprint_id` ⇒ 落库的模板 id 依次是 `browserfp.Templates()[0..2]` 的 id |
| T2.7 | `TestImport_RecordFingerprintIDHonored` | 记录给 `fingerprint_id: 5` ⇒ 落库是 5（不是轮询结果） |
| T2.8 | `TestImport_UnknownFingerprintIDRejected` | 记录给 `fingerprint_id: 999` ⇒ 报错含 `999` 与 `不存在`，且**什么都没写** |
| T2.9 | `TestImport_RecordDeviceIDHonored` | 记录给 `device_id: "fixed-device-1"` ⇒ 落库就是这个值 |
| T2.10 | `TestImport_UsesAllocatorForProxy` | 假分配器返回 `("http://proxy.local:8080", "acct-xyz")` ⇒ 落库的 `proxy_url` / `proxy_identity` 就是它们 |
| T2.11 | `TestImport_RecordProxyOverridesAllocator` | 记录里带了 `proxy_url` ⇒ **分配器一次都没被调用**（断言调用次数为 0），落库用的是记录里的 |
| T2.12 | `TestImport_AllocatorFailureAbortsEverything` | 分配器返回错误 ⇒ 导入报错，且 `ListAccounts` **为空** |
| T2.13 | `TestImport_DuplicateEmailInDB_RollsBackWholeBatch` | 先插一条邮箱 X；再导入 **2 条**：**第 1 条是别的邮箱、第 2 条才是 X** ⇒ 报错含 `邮箱已存在`，且 `ListAccounts` 数量与导入前**相同**（**第 1 条也必须被回滚**）。⚠️ **重复邮箱必须在第二条** —— 放第一条时失败发生在事务的第一次 INSERT，库里本来就没东西可回滚 ⇒ 这条断言**恒真**、验不到「半批状态」（账本 M175） |
| T2.14 | `TestImport_DuplicateDeviceInBatch_NamesBothLines` | 两条记录给了同一个 `device_id` ⇒ 报错文本**同时含两条的行号**（断言 `第 1 条` 与 `第 2 条`），且什么都没写 |
| T2.15 | `TestImport_DuplicateSessionInBatch_NamesBothLines` | 同上，会话 id 撞车 |
| T2.16 | `TestImport_MalformedJSONLine_ReportsLineNumber` | 第 2 行是垃圾 ⇒ 报错含 `第 2 行`，且**不含**那一行的原文 |
| T2.17 | `TestImport_MissingEmail_ReportsLineNumber` | 记录没有邮箱 ⇒ 报错含 `第 1 条` 与 `缺少邮箱`，**不含**任何邮箱 |
| T2.18 | `TestImport_ErrorTextNeverContainsCredentials` | 记录里 `email: "user@example.com"`、`access_token: "SUPER-SECRET-TOKEN"`；故意触发一个错误 ⇒ 错误文本**既不含邮箱也不含 token** |
| T2.19 | `TestImport_EmptyInput_Errors` | 空输入 ⇒ 报错，什么都没写 |
| T2.20 | `TestImport_BlankLinesSkipped` | 文件里有空行 ⇒ 空行**不算记录**（导入 2 条 ⇒ `Imported == 2`） |
| T2.21 | `TestImport_ResultReportsIDs` | `Imported == n`，`IDs` 长度 n 且互不相同；每个 id 能 `GetAccount` 取到 |
| T2.22 | `TestImport_StoredIdentityResolvesTemplate` | 导入后取账号调 `Identity()` ⇒ 拿到的模板 id 与落库的 `fingerprint_id` 一致（画像真的固定住了） |
| T2.23 | `TestImport_DefaultAllocatorNil_IsRejected` | 分配器为 nil 且记录没给 `proxy_url` ⇒ 报错含 `没有代理绑定` |
| T2.24 | `TestImport_ProxyAllocationHappensOutsideTransaction` | **L11 的守卫**（实施者自加）：分配器被调用时**事务还没开** ⇒ 断言分配器替身看到的「事务深度」为 0。⚠️ 事务里放网络调用 = 一次长时间写锁（账本 M91）—— 这条硬约束此前只有注释里的承诺 |
| T2.25 | `TestImport_UsesExactlyOneTransaction` | **L10 的守卫**（实施者自加）：导入 N 条 ⇒ `WithTx` **只被调一次**（不是一个记录一个事务） |
| T2.26 | `TestImport_PersistsCredentials` | **导入器唯一的业务载荷就是凭据** ⇒ 记录里带 `access_token` / `refresh_token` ⇒ 落库的账号**原样带着这两个字段**。⚠️ **必须导入两条带不同值的记录**（如 `token-A` / `token-B`）并**分别**断言落库值 ⇒ 只有一条记录时，「把落库写成写死的常量」也能过（账本 **M189**）。缺这条 ⇒ 把落库那两行改成 `""` 全套测试**照样全绿**（账本 M176） |
| T2.27 | `TestImport_FirstLineBOMIsTolerated` | **BOM 守卫**（实施者自加）：首行带 UTF-8 BOM ⇒ 导入**成功**、且落库的**邮箱与内容都对**（断言到具体值，不只是「成功 + 1 条」）。⚠️ **中间行带 BOM 必须报错**（「第 2 行不是合法的 JSON」）—— 不许把它也剥掉，那会**掩盖**数据损坏（账本 **M191**） |
| T2.28 | `TestImport_OversizedLineReportsLineNumber` | **行号守卫**（实施者自加）：某一行超长（>1MB）⇒ 报错**带那一行的行号**（例：坏行是第 2 行 ⇒ 报「第 2 行」）。⚠️ 行号算术要**真的对**：`line+1` 改成 `line` 必须变红（账本 **M192**） |


---

## 六、变异自证（**十八条都要自己跑，交不出证据等于没做**）

做法：按下面的描述**故意改坏实现**，跑对应测试，确认**它真的变红**，且**红因与被测的那条约束对得上**；然后 `git checkout -- <文件>` 还原，再跑一遍确认变绿。

⚠️ **写变异前先自己算一遍这个变异会不会改变可观察行为**（账本 M138 的教训：协调方自己指定过一条**恒等变换**的变异，实施者只能诚实报出 GREEN）。下面每一条都设计成**一定会红**。

⚠️ **2026-12-02 订正**：M16 原写「期望变红 = T1.8 / T1.9」—— 实施者实测发现**只有 T1.8 会红**
（随机身份对两个不同 email 几乎必然不同 ⇒ T1.9 的断言照样成立）。
⇒ 拆成 **M16**（T1.8）与 **M16b**（T1.9：把身份改成**与邮箱无关的恒定值**）。账本 **M148**。

| # | 变异 | 期望变红的测试 | 红因应该是 |
|---|---|---|---|
| **M1** | 删掉 `UpdateAccount` 里的空 `device_id` 守卫 | T1.1 / T1.2 / T1.3 | T1.1/T1.2：不再报错；T1.3：原行的 `device_id` 被改成了空串 |
| **M2** | 删掉 `mapWriteError` 的 `accounts.session_id` 分支 | T1.4 | 文案从 `会话 id 已被占用` 变回通用兜底 |
| **M3** | `newSessionID` 去掉「与 device id 比较」这一步，直接返回第一次生成的值 | T2.2 | `session_id == device_id` |
| **M4** | `newSessionID` 连续相同时不报错，直接返回最后一个候选 | T2.3 | 不再报错，且会话 id 与设备 id 相同 |
| **M5** | 模板轮询改成「永远取第一条」 | T2.6 | 第 2、3 条的模板 id 不再是 `Templates()[1]`/`[2]` |
| **M6** | 忽略记录里的 `fingerprint_id`（总是轮询） | T2.7 | 落库的模板 id 不是 5 |
| **M7** | 忽略记录里的 `device_id`（总是新生成） | T2.9 | 落库的不是 `fixed-device-1` |
| **M8** | 即使记录里带了 `proxy_url` 也去调分配器 | T2.11 | 分配器调用次数变成 1 |
| **M9** | 吞掉分配器的错误（用空 url 继续往下走） | T2.12 | 不再报错，且有账号被写进去了 |
| **M10** | 去掉批内重复预检 `checkBatchDuplicates` | T2.14 / T2.15 | 错误文本从「第 N 条与第 M 条…」变成数据库的 `设备 id 已被占用` / `会话 id 已被占用`。⚠️ **实测的准确红因**（账本 M172）：**与失败行相撞的那一条**的行号消失，但**失败行自己的行号仍在**（导入器的包裹文案「第 N 条记录写入失败」带着它）⇒ 所以 T2.14 / T2.15 断的是**另一条**行号 |
| **M11** | `WithTx` 的回调里忽略 `InsertAccount` 的错误并继续 | T2.13 | 另一条记录被写进去了（半批状态） |
| **M12** | 导入时把 `status` 写成 `in_use` | T2.1 | `status` 不是 `fresh` |
| **M13** | 导入时把 `used_count` 写成 1 | T2.1 | `used_count != 0` |
| **M14** | 解析失败时把原始行内容拼进错误文本 | T2.16 / T2.18 | 错误文本里出现了那一行的原文（含 token） |
| **M15** | 去掉空行过滤（空行当成一条记录） | T2.20 | ⚠️ **实测的准确红因**（账本 M172）：空行在 **JSON 解析那一步**就炸了 ⇒ 报「第 N 行不是合法的 JSON」，**不是**「`Imported` 多了 1」也不是「报缺少邮箱」。仍是红，只是拦在更早的一步 |
| **M16** | `EmailAllocator` 每次生成随机身份而不是由邮箱派生 | T1.8 | 同一 email 两次调用身份不同 |
| **M16b** | `EmailAllocator` 的身份**与邮箱无关**(改成恒定值) | T1.9 | 两个不同 email 拿到同一个身份 |
| **M17** | `EmailAllocator` 直接用原始邮箱当身份（不哈希） | T1.10 | identity 里出现了原始邮箱 |
| **M18** | `PoolAllocator` 把 `px.Source` 当成身份返回 | T1.12 | 身份不是空串 |
| **M19** | `internal/proxy/normalize.go` 的 `parseReason` 改成直接返回 `err.Error()`（不再剥掉地址） | T1.11 | 错误文本里出现了代理口令（`url.Error` 会把整条地址带出来） |

⚠️ **2026-12-02 追加（M19）**：任务评审发现 **T1.11 的断言对任何实现都不可能失败** ——
它用的 endpoint「少端口」会在 `Normalize` 的**第一步**就报错，那一步**根本没碰 `Token`** ⇒
「错误文本不含口令」这条断言是**空的**，给人「口令泄漏这条路验过了」的错觉。
⇒ T1.11 改成「endpoint **内嵌凭据**且解析失败」的形态，让口令**真的进过**那条错误路径；
M19 就是给这条断言装上牙的变异。账本 **M153**。

| **M20** | `internal/proxy/probe.go` 的 `Prober.Probe` 里 `Redact(proxyURL)` 改成 `proxyURL` | T1.14 | 错误文本里出现了代理口令（原文带 `user:<占位口令>@`） |

⚠️ **2026-12-02 追加（M20）**：scoped re-review 指出，`ExitProber` 契约里那句「✅ 默认的 `Prober` 已经这么做（它用 `Redact(proxyURL)`）」**没有任何自动化守卫** —— 而它恰是那条契约里**唯一带具体行为承诺**的一句。注释里的承诺不能只靠人读 ⇒ 补 **T1.14**（死端口 + `127.0.0.1`，全程离线），**M20** 就是把 `Redact(proxyURL)` 改成 `proxyURL` 的那条变异。账本 **M163**。

---

## 七、交给下游的义务（本卡只拍板，落地在别的卡）

1. **P4-1（网关）/ 后续卡 —— CLI 入口**：本卡只交付**库**（吃 `io.Reader`）。**谁来读那个文件**（路径只能来自 env/CLI 参数、文件本身不入库）是下游的事。导入文件格式见 §一 L1。
2. **P3-7（动态加载）**：导入的号是 `fresh` / `status_until` 为 NULL / `used_count = 0` ⇒ 动态加载的起点一致，不要以为导入过的号是「用过一次」。
3. **P3-7 / P4-1（建客户端）**：账号表里**没有** `exit_ip` 列 ⇒ 建客户端时**不要**去账号表找出口 IP，出口由代理层按 `proxy_identity` 解析（P3-2/D4）。
4. **⚠️ P2-9（注册链路走模板画像）—— 本卡发现的一处跨卡缺口**：目前**注册链路根本没有绑指纹模板** ⇒ 导入时绑的模板与注册时的画像**可能不是同一套**。本卡不修（不在交付物里），但要登记：**注册侧要开始用模板库**，否则「注册一套、生图另一套」的问题依然在。
5. **⚠️ cmd/regtest —— 本卡发现的第二处跨卡缺口**：注册流程**没有把 device_id 输出出来** ⇒ 运营拿不到「注册时用的那一个设备 id」⇒ 导入文件里的 `device_id` 字段目前只能手填。**建议在 P2-9 或 P2-6 的后续里让 `cmd/regtest` 把 device_id 一并打印**，否则 L6（保留注册时的设备 id）在流程上落不了地。
6. **M127**（`pool.Store.AcquireLease` 的契约没写「候选顺序不保证保留」）：本卡**不调** `AcquireLease`，不受影响；但 P3-7 / P5-3 若自己调，**不能**假设候选顺序被保留。
7. **M130**（两条约定只写进了 P3-4 的方案）：「候选顺序不保证保留」与「SQL 变异必须保留占位符个数」这两条约定应该写进 `docs/orchestration/README.md` 的「硬护栏」—— **留最终整枝评审处理**，本卡不动。
8. **账本**：本卡新发现的 Minor 与已修项，登记进 `docs/orchestration/deferred-minors.md`（编号接在现有最大号之后）。

---

## Global Constraints（实施者自检清单）

- [ ] 没有真实凭据进代码 / 测试 / 文档 / 提交信息。
- [ ] 测试全部离线，不访问真实域名。
- [ ] 错误文本里没有邮箱、token、原始行内容，也没有**带口令的**代理 URL。
- [ ] `internal/pool` **没有** import `internal/proxy`（`go list -deps` 或直接看 import 块）。
- [ ] `internal/proxy` **没有** import `internal/pool`。
- [ ] 没有给 `accounts` 表加 `exit_ip` 列。
- [ ] 导入的账号：`status=fresh`、`status_until` 为 NULL、`used_count=0`、`forbidden_count=0`、`image_remaining` 为 NULL。
- [ ] 每个账号的 `session_id` 非空、每批唯一、且与自己的 `device_id` 不同。
- [ ] 每个账号的 `device_id` 非空、每批唯一。
- [ ] `go build ./... && go vet ./... && go test ./... -count=1` 全绿。
- [ ] 提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`。

---

### Task 1: 存储层加固（M98 / M99）+ 代理分配器

**任务目标**：把导入要依赖的两块底座补齐 —— 存储层挡住空 `device_id`（M98）、给 `session_id` 撞车一个专属报错（M99）；代理侧提供两个「按账号分配代理」的分配器。

**任务结果（完成的定义）**：
- `UpdateAccount` 传空 `device_id` 会被挡，且**原行不被改坏**；
- `session_id` 撞车时报 `会话 id 已被占用`；
- `EmailAllocator` 同一 email 恒给出同一身份，`PoolAllocator` 从池子里取代理；
- 本任务自己的 14 条测试全绿（T1.1~T1.14）。

**Files:**
- Modify: `internal/pool/sqlite/sqlite.go`（M98 + M99，两处）
- Create: `internal/proxy/alloc.go`
- Test: `internal/pool/sqlite/sqlite_test.go`（追加 T1.1~T1.7）、`internal/proxy/alloc_test.go`（新，T1.8~T1.13）、`internal/proxy/probe_test.go`（新，T1.14）

**Interfaces:**
- Consumes: `pool.Account`（`DeviceID` / `SessionID` / `ProxyURL` / `ProxyIdentity` 字段）、`proxy.StickyConfig` / `proxy.NewStickyProvider` / `proxy.Pool.Next`（同包内直接用）。
- Produces: `proxy.NewEmailAllocator(cfg StickyConfig) *EmailAllocator`、`proxy.NewPoolAllocator(p *Pool) *PoolAllocator`，两者的 `Allocate(ctx, email) (string, string, error)` **满足 Task 2 定义的 `pool.ProxyAllocator`**（结构化接口，**不需要** import `internal/pool`）。

**Notes:**
- ⚠️ `sqlite_test.go` 的包名是 `sqlite`（同包），可以访问私有函数；`proxy/alloc_test.go` 的包名是 `proxy`。
- ⚠️ T1.7 的 `PRAGMA table_info(accounts)` 需要能拿到底层 `*sql.DB` —— 看现有 `sqlite_test.go` 里有没有现成的 db 句柄；没有就用 `s.DB()`（或该包里已有的访问方式）。**不要**为此改生产代码的可见性；实在拿不到就把 T1.7 改成「查 `sqlite_master` 的建表 SQL 里不含 `exit_ip`」。

- [x] **Step 1: 写失败的测试**（T1.1~T1.3：M98；T1.4：M99；T1.7：schema 护栏）
- [x] **Step 2: 跑测试确认失败**：`go test ./internal/pool/sqlite/ -run 'TestUpdateAccount_EmptyDeviceID|TestUpdateAccount_WhitespaceDeviceID|TestUpdateAccount_EmptyDeviceID_NoRowTouched|TestInsertAccount_DuplicateSessionID_NamesColumn|TestSchema_NoExitIPColumn' -count=1` ⇒ 期望 FAIL（`TestSchema_NoExitIPColumn` 应当已经是绿的 —— 它是护栏）
- [x] **Step 3: 实施 M98 + M99**（照抄 §二 的两段代码）
- [x] **Step 4: 跑测试确认通过**：同一条命令 ⇒ 期望 PASS
- [x] **Step 5: 写 `internal/proxy/alloc_test.go`**（T1.8~T1.13，含一个假 `Provider` 实现）
- [x] **Step 6: 跑测试确认失败**：`go test ./internal/proxy/ -run 'TestEmailAllocator|TestPoolAllocator' -count=1` ⇒ 期望 FAIL（`EmailAllocator` 还不存在）
- [x] **Step 7: 实施 `internal/proxy/alloc.go`**（照抄 §4.2）
- [x] **Step 8: 跑测试确认通过**：同一条命令 ⇒ 期望 PASS
- [x] **Step 9: 跑变异 M1、M2、M16、M17、M18** ⇒ 每条都要**红**，且红因与 §六 表里写的一致；跑完 `git checkout -- internal/pool/sqlite/sqlite.go internal/proxy/alloc.go` 还原
- [x] **Step 9b: 跑变异 M19 / M20** ⇒ T1.11 / T1.14 必须**红**（M19：`parseReason` 不再剥地址；M20：`Redact(proxyURL)` → `proxyURL`）；跑完 `git checkout -- internal/proxy/normalize.go internal/proxy/probe.go` 还原
- [x] **Step 10: 全仓自检**：`go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿；`git show :<file> | gofmt -d` 对每个改动的 .go 文件为空
- [x] **Step 11: 提交**（显式路径，不用 `git add -A`）：
  ```bash
  git add internal/pool/sqlite/sqlite.go internal/pool/sqlite/sqlite_test.go internal/proxy/alloc.go internal/proxy/alloc_test.go
  git commit -m "feat(pool): 存储层挡住空 device_id(M98)与 session_id 撞车报错(M99),并加按账号分配的代理分配器

Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

---

### Task 2: 批量导入器

**任务目标**：实现 `internal/pool/import.go` —— 读 JSONL，给每条记录配好「模板 id + 设备 id + 会话 id + 代理绑定」，在一个事务里批量写进账号表。

**任务结果（完成的定义）**：
- 一条记录 ⇒ 账号表里一行，身份四件套齐且**当场钉死**；
- 任一条失败 ⇒ **全批回滚**，不留半批状态；
- 错误文本里没有邮箱、token，代理 URL 不带口令；
- 本任务自己的 23 条测试全绿。

**Files:**
- Create: `internal/pool/import.go`
- Test: `internal/pool/import_test.go`（新，**包名 `pool_test`**）

**Interfaces:**
- Consumes: `pool.Store`（`InsertAccount` / `WithTx` / `ListAccounts` / `GetAccount`）、`pool.Account` / `pool.StatusFresh`、`browserfp.Templates()` / `browserfp.TemplateByID`、`util.NewUUID`、`proxy.AccountForEmail`（**只用于测试里断言身份形态**；生产代码**不 import `internal/proxy`**）。
- Produces: `pool.ImportRecord` / `pool.ProxyAllocator` / `pool.ImportOptions` / `pool.ImportResult` / `pool.Importer` / `pool.NewImporter(store, allocator, opts)` / `(*Importer).Import(ctx, r) (ImportResult, error)`。

**Notes:**
- ⚠️ 测试文件**必须**是 `package pool_test`（`internal/pool/sqlite` 依赖 `internal/pool`，同包测试 import sqlite 会 **import cycle**）。
- ⚠️ 测试要用 `internal/pool/sqlite` 的实现当 `Store`。先照现有 `internal/pool/sqlite/sqlite_test.go` 的方式建一个临时库（`t.TempDir()` + `sqlite.Open`）。
- ⚠️ 假分配器要能**统计调用次数**（T2.11）与**返回错误**（T2.12）。
- ⚠️ **本任务要写跨包的编译期断言**（账本 **M152**）：
  `internal/proxy/alloc.go` 里那份**镜像**接口只能锁住 **proxy 侧**的签名，
  锁不住 pool 侧 ⇒ **真正的跨包护栏写在这里**，在 `internal/pool/import_test.go`
  （`package pool_test`，import `internal/proxy` **不产生循环** —— `internal/proxy` 不 import `internal/pool`）里写：

  ```go
  var _ pool.ProxyAllocator = (*proxy.EmailAllocator)(nil)
  var _ pool.ProxyAllocator = (*proxy.PoolAllocator)(nil)
  ```

  少一个方法或改了参数类型，`go build` 立刻红 —— 这正是「两边的签名会不会漂」要的东西。

- [ ] **Step 1: 写失败的测试**（T2.1~T2.23 全套）
- [ ] **Step 2: 跑测试确认失败**：`go test ./internal/pool/ -count=1` ⇒ 期望 FAIL（`Import` 还不存在）
- [ ] **Step 3: 实施 `internal/pool/import.go`**（照抄 §4.1）
- [ ] **Step 4: 跑测试确认通过**：`go test ./internal/pool/ -count=1` ⇒ 期望 PASS
- [x] **Step 5: 跑变异 M3~M15** ⇒ 每条都要**红**，且红因与 §六 表里写的一致；还原见下面的注
- ⚠️ **还原命令的坑**（账本 **M173**）：`git checkout -- internal/pool/import.go` 在**提交之前**是**空操作** ——
  那时文件还没被跟踪，`git checkout` 拿它没辙 ⇒ 要么先 `git add` 再还原，
  要么留一份 pristine 副本（`cp` 一份，改完 `cp` 回去）并用 `md5sum` 校验。
  **本卡实施者用的是 pristine 副本**。
- [ ] **Step 6: 全仓自检**：`go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿；`git show :internal/pool/import.go | gofmt -d` 为空
- [ ] **Step 7: 提交**（显式路径）：
  ```bash
  git add internal/pool/import.go internal/pool/import_test.go
  git commit -m "feat(pool): 批量导入账号 —— 一次性钉死模板 id / 设备 id / 会话 id / 代理绑定

Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

---

## 明确**不做**的事（本卡范围外）

- **不做 CLI**（只交付库）—— 见 L16 与 §七 第 1 条。
- **不做增量 upsert / 按邮箱更新已有账号** —— 见 L17。
- **不改 `pool.Store` 接口** —— 导入只用已有的 `InsertAccount` / `WithTx`。
- **不改账号表结构**（不加 `exit_ip`、不加任何新列）—— 见 L15。
- **不做真实账号的导入演练** —— 会消耗真实凭据与额度，留给 P2-7 那类 `human` 卡。
- **不改注册链路 / `cmd/regtest`**（§七 第 4、5 条登记为跨卡缺口）。
- **不改 `internal/proxy` 的既有行为**（`Pool` / `StickyProvider` / `AccountForEmail` 一律不动）。
- **不碰 git 历史里的凭据残留**（P0-8 / X-1）—— 未获用户拍板前不得改写历史，也不得 push。
- **不做跨节点的分布式导入** —— 那是 P5-3 的事。
