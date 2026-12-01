# P3-2 报告 —— 账号身份模型与窄表补齐

**卡**：`docs/orchestration/tasks/P3-2.md`（账号表结构：fingerprint_id + device_id + 出口 IP）
**状态**：DONE_WITH_CONCERNS（实现与验收全绿；共 **8 条**顾虑，其中 1~3 条非阻塞、4~8 条记录，见 §4）
**执行者**：Claude Code（实现轮）
**工作目录**：`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`

## 0. 提交

| # | commit | 说明 |
|---|---|---|
| 1 | `32df25b` | `feat(pool): 账号身份模型(Identity),从账号记录装配画像/设备/会话` —— Task 1 |
| 2 | `018257b` | `feat(pool): 窄账号表补 session_id 列,并挡空 device_id` —— Task 2 |

两次提交都只动了 `internal/pool`（`git add` 用显式路径，未用 `-A` / `.`）：

```
32df25b  internal/pool/model.go      | 73 +++++
         internal/pool/model_test.go  | 72 +++++
         internal/pool/store.go       |  7 +++
018257b  internal/pool/sqlite/schema.sql    |  3 ++
         internal/pool/sqlite/sqlite.go     | 22 +++++---
         internal/pool/sqlite/sqlite_test.go| 105 ++++++++++++++++
```

> 说明：实施期间协调方在同一个 worktree 里并发提交了 `86af990 docs(orchestration): P3-2 派发实现,卡片置 doing/impl`（作者 lingoox）。
> 那不是我提交的 —— 我的两次提交都不含 `docs/orchestration/` 下的文件。

---

## 1. 两个 Task 逐条对照

### Task 1：身份模型（`internal/pool/model.go`）

#### Step 1 — 给 `pool.Account` 加 `SessionID` 字段

改在 `internal/pool/store.go` 的 `Account` 结构体里，`DeviceID` 那一组之后：

```go
	FingerprintID int
	DeviceID      string

	// SessionID 是会话标识,进 oai-session-id 请求头。
	// 空 = 没单独设,实际用 DeviceID 顶上(见 Identity.EffectiveSessionID)。
	//
	// ⚠️ 它和 DeviceID 是**两回事**:DeviceID 是设备级(每号固定),
	// SessionID 是会话级。真浏览器里这两个值不一样。
	SessionID string
```

`git diff 86af990 HEAD -- internal/pool/store.go` 的**全部**内容就是上面这 7 行 ——
`pool.Store` **接口的签名一个字都没改**（决定 D8 遵守）。

#### Step 2~3 — 先写失败的测试（RED）

新建 `internal/pool/model_test.go`（包名 `pool`，按方案要求不是 `pool_test`），4 条测试：

- `TestAccountIdentity_ResolvesTemplate`
- `TestAccountIdentity_UnknownTemplateIsError`（断言错误文本里**没有邮箱**）
- `TestIdentity_EffectiveSessionID`
- `TestAccountIdentity_TemplateLibraryHasID1`

RED 输出（实现前，编译失败）：

```
$ go test ./internal/pool/ -run 'TestAccountIdentity|TestIdentity_Effective' -count=1
# gptrgtry/internal/pool [gptrgtry/internal/pool.test]
internal\pool\model_test.go:22:15: a.Identity undefined (type Account has no field or method Identity)
internal\pool\model_test.go:48:14: a.Identity undefined (type Account has no field or method Identity)
internal\pool\model_test.go:59:13: undefined: Identity
internal\pool\model_test.go:62:13: undefined: Identity
FAIL	gptrgtry/internal/pool [build failed]
FAIL
```

#### Step 4 — 实现 `internal/pool/model.go`

照方案「照抄」，只把结构体字面量的对齐按 gofmt 修正（方案原文那几行 `FingerprintID: 1,` 与
`ProxyIdentity: ...` 没对齐，gofmt 会重排；语义一字未改）。关键行：

```go
type Identity struct {
	Template      browserfp.Template
	DeviceID      string
	SessionID     string
	ProxyURL      string
	ProxyIdentity string
}

// EffectiveSessionID 返回实际会发出去的会话 id。
func (id Identity) EffectiveSessionID() string {
	if id.SessionID != "" {
		return id.SessionID
	}
	return id.DeviceID
}

// Identity 从一条账号记录装配出身份。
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

- 决定 **D2**（空 session 回落成 device_id）落在 `EffectiveSessionID()`。
- 决定 **D5**：`internal/pool` 只 import `internal/browserfp`，**没有** import `internal/imgapi`。
  `internal/browserfp` 不 import 任何 internal 包 ⇒ 无 import 环（`go build ./...` 通过即证明）。

### Task 2：窄表补 `session_id` + 挡空 `device_id`

#### Step 1 — schema（`internal/pool/sqlite/schema.sql`）

只加一列（20 列表）：

```sql
  device_id         TEXT    NOT NULL UNIQUE,
  -- session_id 是会话标识,进 oai-session-id 头;空 = 没单独设(回落 device_id)。
  -- ⚠️ UNIQUE 允许出现多个 NULL,所以「没设会话 id」的账号可以有任意多个。
  session_id        TEXT    UNIQUE,
  image_remaining   INTEGER,
```

决定 **D1**：可空 + UNIQUE。没有加 `exit_ip`（**D4**），没有加迁移框架。

#### Step 2 — `accountColumns` 加一列

```go
const accountColumns = `id, email, access_token, refresh_token, status, status_until,
	fingerprint_id, device_id, session_id, image_remaining, image_reset_at, quota_checked_at,
	forbidden_count, used_count, last_error, proxy_url, proxy_identity,
	created_at, updated_at`
```

#### Step 3 — `scanAccount` 读这一列

var 块里加 `sessionID sql.NullString`，`sc.Scan(...)` 的 `&a.DeviceID` 之后加 `&sessionID`，
取值区加 `a.SessionID = sessionID.String`：

```go
	err := sc.Scan(
		&a.ID, &a.Email, &accessToken, &refreshToken, &a.Status, &statusUntil,
		&a.FingerprintID, &a.DeviceID, &sessionID, &imageRemaining, &imageResetAt, &quotaCheckedAt,
		&a.ForbiddenCount, &a.UsedCount, &lastError, &proxyURL, &proxyIdentity,
		&createdAt, &updatedAt,
	)
	...
	a.SessionID = sessionID.String
```

#### Step 4 — `InsertAccount` 写这一列 + 挡空 `device_id`

```go
	email := normalizeEmail(a.Email)
	if email == "" {
		return 0, errors.New("邮箱不能为空")
	}
	// ⚠️ device_id 挡空:NOT NULL 挡不住空串 ——
	// 一批账号都塞空串 = 全批账号共用「同一台设备」,比共用指纹严重得多。
	// 错误文本里**只有 id 与模板 id 这类非凭据信息**,绝不带邮箱。
	if strings.TrimSpace(a.DeviceID) == "" {
		return 0, errors.New("设备 id 不能为空")
	}
	res, err := s.q.ExecContext(ctx, `
INSERT INTO accounts (
  email, access_token, refresh_token, status, status_until,
  fingerprint_id, device_id, session_id, image_remaining, image_reset_at, quota_checked_at,
  forbidden_count, used_count, last_error, proxy_url, proxy_identity,
  created_at, updated_at
) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		email, nullString(a.AccessToken), nullString(a.RefreshToken), string(a.Status), toDBTime(a.StatusUntil),
		a.FingerprintID, a.DeviceID, nullString(a.SessionID), nullInt(a.ImageRemaining), toDBTime(a.ImageResetAt), toDBTime(a.QuotaCheckedAt),
		...
```

- 用 `nullString(a.SessionID)`（空串 → SQL NULL），否则多个空串会撞 UNIQUE。
- 决定 **D7**：挡空 `device_id`（账本 M85）。错误文本 `设备 id 不能为空` —— **不含邮箱**。

#### Step 5 — `UpdateAccount` 更新这一列

```go
UPDATE accounts SET
  access_token = ?, refresh_token = ?,
  fingerprint_id = ?, device_id = ?, session_id = ?,
  ...
		a.FingerprintID, a.DeviceID, nullString(a.SessionID),
```

`session_id` 与 `device_id` 同一性质（身份标识，不是状态），所以 `UpdateAccount` 能改它；
`status` / 租约字段 / `email` / `created_at` 的禁改约定一条没动。

#### Step 6 — 追加测试（未改已有测试）

在 `internal/pool/sqlite/sqlite_test.go` **末尾**追加 4 条：

- `TestInsertGet_SessionIDRoundTrip`（钉 INSERT + UPDATE 两条路径）
- `TestInsertGet_EmptySessionIDRoundTripsAsEmpty`
- `TestInsertAccount_DuplicateSessionIDRejected`
- `TestInsertAccount_EmptyDeviceIDRejected`（并断言错误文本里没有邮箱）

---

## 2. 测试证据

### 验收命令（全部在提交后的干净工作区跑过）

```
$ go build ./...            → BUILD OK
$ go vet ./...              → VET OK
$ CGO_ENABLED=0 go build ./... → CGO0 BUILD OK
$ go test ./internal/pool/... -count=1
ok  	gptrgtry/internal/pool	0.671s
ok  	gptrgtry/internal/pool/sqlite	3.015s
$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.405s
ok  	gptrgtry/internal/auth	0.220s
ok  	gptrgtry/internal/browserfp	0.514s
ok  	gptrgtry/internal/fingerprint	0.495s
ok  	gptrgtry/internal/httpclient	0.712s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.363s
ok  	gptrgtry/internal/mailbox	1.577s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.446s
ok  	gptrgtry/internal/pool	0.456s
ok  	gptrgtry/internal/pool/sqlite	2.083s
ok  	gptrgtry/internal/prooftoken	0.610s
ok  	gptrgtry/internal/proxy	0.152s
ok  	gptrgtry/internal/register	0.231s
ok  	gptrgtry/internal/sentinel	0.245s
ok  	gptrgtry/internal/so	0.452s
ok  	gptrgtry/internal/totp	0.450s
ok  	gptrgtry/internal/turnstile	0.720s
ok  	gptrgtry/internal/util	0.555s
（go test ./... 输出里除 "ok" 与 "no test files" 外无任何其它行 ⇒ 全绿）
```

测试总数：`internal/pool` 6 条（2 条原有 + 4 条新增），`internal/pool/sqlite` 41 条（37 条原有 + 4 条新增），
合计 47 条 —— 全 PASS。

### 新增测试名清单（8 条）

| 测试 | 位置 | 钉住的行为 |
|---|---|---|
| `TestAccountIdentity_ResolvesTemplate` | `internal/pool/model_test.go` | 模板 id → 完整画像；设备/会话/代理绑定原样带出 |
| `TestAccountIdentity_UnknownTemplateIsError` | `internal/pool/model_test.go` | 模板 id 不存在 ⇒ 报错；**错误文本里没有邮箱** |
| `TestIdentity_EffectiveSessionID` | `internal/pool/model_test.go` | 空 session ⇒ 顶 DeviceID；非空 ⇒ 用自己的 |
| `TestAccountIdentity_TemplateLibraryHasID1` | `internal/pool/model_test.go` | 模板库里真的有 id=1 |
| `TestInsertGet_SessionIDRoundTrip` | `internal/pool/sqlite/sqlite_test.go` | session_id 走 INSERT 与 UPDATE 两条路径都能原样往返 |
| `TestInsertGet_EmptySessionIDRoundTripsAsEmpty` | `internal/pool/sqlite/sqlite_test.go` | 没设 session ⇒ 存 NULL ⇒ 读回空串 |
| `TestInsertAccount_DuplicateSessionIDRejected` | `internal/pool/sqlite/sqlite_test.go` | 两号共用 session id 被 UNIQUE 拒 |
| `TestInsertAccount_EmptyDeviceIDRejected` | `internal/pool/sqlite/sqlite_test.go` | 空 device id 被拒；**错误文本里没有邮箱** |

### 提交前自查清单

| 项 | 结果 |
|---|---|
| `go build ./... && go vet ./... && go test ./... -count=1` 全绿 | ✅ |
| `CGO_ENABLED=0 go build ./...` 通过 | ✅ |
| `git show :<file> \| gofmt -d` 无输出（model.go / model_test.go / store.go / sqlite.go / sqlite_test.go） | ✅（5 个文件 diff 均为 0 字节） |
| `internal/pool` 没有 import `internal/imgapi` | ✅ `grep -rn '"gptrgtry/internal/imgapi"' internal/pool/` 无输出（详见 §4 顾虑 1） |
| 无 import 环 | ✅ `go build ./...` 通过即证明 |
| `pool.Store` 接口签名未改 | ✅ `git diff 86af990 HEAD -- internal/pool/store.go` 只有 1 个新增字段 |
| 新增/修改的错误文本里没有邮箱 / token / 代理口令 | ✅（见 §3 M1/M5 与 §4 顾虑 2 的实测输出） |
| 五条变异自证都跑过 | ✅ 见 §3 |
| `git status` 无残留 | ✅（提交后与全部变异还原后均为空；临时探针已删） |
| 测试全程离线、不碰网络 | ✅ 本卡无任何 `httptest` / 网络调用，存储层无上游 |
| 不实现手机短信验证码 | ✅ 未涉及 |
| 未改 `docs/orchestration/` 下任何文件（除本报告） | ✅ |
| 未加 `exit_ip` 列、未加迁移框架、未改 `browserfp` 模板库 | ✅ |

---

## 3. 五条变异自证（M1~M5）

方法：改坏 → 跑对应测试看 RED → `git checkout -- <file>` 还原 → 再跑 `./internal/pool/...` 看 GREEN。
每条改坏用的都是**临时改动**，还原后工作区与提交内容完全一致（`git status` 为空）。

### M1 — `Identity()` 模板查不到时回落成随机模板

改坏：`tpl, ok := browserfp.TemplateByID(...)`；`if !ok { tpl = browserfp.RandomTemplate(nil) }`（并删掉 `fmt` import 以免编译失败）。

RED：

```
$ go test ./internal/pool/ -run 'TestAccountIdentity_UnknownTemplateIsError' -count=1
--- FAIL: TestAccountIdentity_UnknownTemplateIsError (0.00s)
    model_test.go:50: 模板 id 不存在时想要报错,却成功了
FAIL
FAIL	gptrgtry/internal/pool	0.728s
FAIL
```

还原后 GREEN：

```
$ git checkout -- internal/pool/model.go
$ go test ./internal/pool/... -count=1
ok  	gptrgtry/internal/pool	0.641s
ok  	gptrgtry/internal/pool/sqlite	3.824s
```

### M2 — `EffectiveSessionID()` 永远返回 `id.DeviceID`

改坏：函数体只剩 `return id.DeviceID`。

RED：

```
$ go test ./internal/pool/ -run 'TestIdentity_EffectiveSessionID' -count=1
--- FAIL: TestIdentity_EffectiveSessionID (0.00s)
    model_test.go:63: 有 session 时的值 = "test-device-1",想要 "test-session-1"
FAIL
FAIL	gptrgtry/internal/pool	0.642s
FAIL
```

还原后 GREEN：

```
$ git checkout -- internal/pool/model.go
$ go test ./internal/pool/... -count=1
ok  	gptrgtry/internal/pool	0.632s
ok  	gptrgtry/internal/pool/sqlite	3.724s
```

### M3 — `InsertAccount` 的 INSERT 列表去掉 `session_id`

改坏：INSERT 列表删掉 `session_id,`、占位符 18→17、参数删掉 `nullString(a.SessionID)`。

RED（前半段红）：

```
$ go test ./internal/pool/sqlite/ -run 'TestInsertGet_SessionIDRoundTrip' -count=1
--- FAIL: TestInsertGet_SessionIDRoundTrip (0.07s)
    sqlite_test.go:1206: 插入后 session id = "",想要 "test-session-1"
FAIL
FAIL	gptrgtry/internal/pool/sqlite	1.196s
FAIL
```

还原后 GREEN：

```
$ git checkout -- internal/pool/sqlite/sqlite.go
$ go test ./internal/pool/... -count=1
ok  	gptrgtry/internal/pool	0.721s
ok  	gptrgtry/internal/pool/sqlite	3.600s
```

### M4 — `UpdateAccount` 的 UPDATE 列表去掉 `session_id`

改坏：UPDATE 列表删掉 `session_id = ?,`、参数删掉 `nullString(a.SessionID)`。

RED（后半段红）：

```
$ go test ./internal/pool/sqlite/ -run 'TestInsertGet_SessionIDRoundTrip' -count=1
--- FAIL: TestInsertGet_SessionIDRoundTrip (0.03s)
    sqlite_test.go:1219: 更新后 session id = "test-session-1",想要 "test-session-2"
FAIL
FAIL	gptrgtry/internal/pool/sqlite	1.159s
FAIL
```

还原后 GREEN：

```
$ git checkout -- internal/pool/sqlite/sqlite.go
$ go test ./internal/pool/... -count=1
ok  	gptrgtry/internal/pool	0.652s
ok  	gptrgtry/internal/pool/sqlite	3.647s
```

### M5 — `InsertAccount` 去掉空 `device_id` 的检查

改坏：删掉 `if strings.TrimSpace(a.DeviceID) == "" { ... }` 这一段。

RED：

```
$ go test ./internal/pool/sqlite/ -run 'TestInsertAccount_EmptyDeviceIDRejected' -count=1
--- FAIL: TestInsertAccount_EmptyDeviceIDRejected (0.03s)
    sqlite_test.go:1277: 空 device id 时想要报错,却成功了
FAIL
FAIL	gptrgtry/internal/pool/sqlite	1.313s
FAIL
```

还原后 GREEN：

```
$ git checkout -- internal/pool/sqlite/sqlite.go
$ go test ./internal/pool/... -count=1
ok  	gptrgtry/internal/pool	0.663s
ok  	gptrgtry/internal/pool/sqlite	3.803s
$ git status --short
（空 —— 工作区与提交内容一致）
```

### 额外（不在 M1~M5 内，但顺手实测）

用一个**临时探针**（`internal/pool/sqlite/zz_probe_test.go`，跑完**已删除**、未提交）看「session_id 重复」时的真实错误文本：

```
重复 session_id 的错误文本 = 写入账号违反唯一性约束: constraint failed: UNIQUE constraint failed: accounts.session_id (2067)
```

—— 文本里**没有邮箱、没有 token**，符合脱敏要求（见 §4 顾虑 2）。

---

## 4. 顾虑

1. **（非阻塞，仅是清单措辞与方案代码的冲突）** 卡的「提交前自查清单」要求
   `grep -rn "internal/imgapi" internal/pool/` 应无输出，但**方案钦定的 `model.go` 原文里就有两处注释**
   提到 `internal/imgapi`（`model.go:17` 「本包**不 import internal/imgapi**」与 `model.go:46`
   「回落规则与 internal/imgapi 现有语义**完全一致**」）。所以按字面 grep 必然有两行命中。
   我按**实质**（有无 import）核过：`grep -rn '"gptrgtry/internal/imgapi"' internal/pool/` **无输出**，
   `internal/pool` 只 import 了 `gptrgtry/internal/browserfp`。**没有改方案原文的注释** ——
   那是需求的一部分，而且写的正是这条边界。给协调方留个记录：以后做机械 grep 检查时，
   这类「用注释声明禁令」的写法会让检查项恒不通过。

2. **（非阻塞）重复 `session_id` 的错误文本是通用的**，不像 `device_id` 那样有专门文案。
   `mapWriteError` 里只映射了 `accounts.email` → `pool.ErrEmailExists`、
   `accounts.device_id` → `设备 id 已被占用`；`accounts.session_id` 会落到兜底分支
   `写入账号违反唯一性约束: constraint failed: UNIQUE constraint failed: accounts.session_id (2067)`。
   **不泄漏凭据**（实测文本见上），但可读性差 —— 运维看到这条要自己判断是哪一列撞了。
   我**没有擅自加映射**：方案对 `sqlite.go` 的改动点列得很具体（Step 2~5 只提
   `accountColumns` / `scanAccount` / `InsertAccount` / `UpdateAccount`），加映射属于超出方案范围的改动。
   **建议 P3-5（批量导入）在生成身份时把这件事显式处理掉**，或者下一轮给 `mapWriteError` 补一条
   `accounts.session_id` 分支。

3. **（非阻塞）`InsertAccount` 挡空 `device_id` 只挡「插入」，没挡「更新」。**
   `UpdateAccount` 仍然可以把 `device_id` 改成空串（UNIQUE 约束下第二个空串会报「设备 id 已被占用」，
   第一个空串能写进去）。方案的 Step 4/Step 5 明确只要求「插入时挡空」，我照做了。
   严格说「所有账号都有非空 device_id」这条不变量目前**只由插入路径保证**。
   如果 P3-5 之后有「改绑设备」的流程，需要在那一层再挡一次。

4. **（非阻塞）`session_id` 与 `device_id`「必须不同」这条仍然没有在本卡落地** —— 这是方案
   **D3** 明确划给 P3-5 的活，本卡只保证「两列各自存各自的」。两条 UNIQUE 约束都是**列内**唯一，
   **不保证两列之间不相等**：现在的 schema 允许 `session_id == device_id`。
   符合方案，但 P3-5 落地前这条不变量是敞开的。

5. **（记录）schema 变了 ⇒ 本地旧库要删。** 按方案「明确不做的事」：本项目还没发过版，
   旧的 `accounts.db` 直接删掉重建即可。本卡**没有**加迁移框架（`PRAGMA user_version` 之类）。
   旧库直接拿来用会报 `no such column: session_id`（显式报错，不会静默出错）。

6. **（记录）方案里的代码整体是能跑通的**，没有「方案里的代码跑不通」的情况。
   唯一的差异是方案给的测试代码里有几处结构体字面量**没按 gofmt 对齐**
   （`FingerprintID: 1,` 与 `ProxyIdentity: ...` 混排）。我按 gofmt 对齐后写入，
   **语义一字未改**，只影响排版。gofmt 检查（按方案指定的 `git show :<file> | gofmt -d`）全部无输出。

7. **（记录）并发提交。** 实施期间协调方在同一 worktree 提交了 `86af990`
   （`docs(orchestration): P3-2 派发实现,卡片置 doing/impl`）。我的两次提交都以它为父提交，
   且**不含** `docs/orchestration/` 下任何文件 —— 没有踩到协调方的账本/卡片文件。

8. **真实网络端到端没跑。** 本卡本来也不该跑：它只碰存储层与领域模型，
   全程离线（无 `httptest`、无任何出网调用），存储层没有上游。
   「装配出的 `Identity` 真能被 `imgapi` 正确消费」这件事，要到 P3-4（取号 → 建客户端）
   才有端到端验证；本卡只能保证 `Identity` 的字段与规则本身是对的。

---

## 5. 交付物清单

| 文件 | 状态 |
|---|---|
| `internal/pool/model.go` | **新建** — `Identity` / `EffectiveSessionID()` / `Account.Identity()` |
| `internal/pool/model_test.go` | **新建** — 4 条测试 |
| `internal/pool/store.go` | **改** — `Account` 加 `SessionID` 字段（接口未动） |
| `internal/pool/sqlite/schema.sql` | **改** — 加 `session_id TEXT UNIQUE` |
| `internal/pool/sqlite/sqlite.go` | **改** — `accountColumns` / `scanAccount` / `InsertAccount` / `UpdateAccount` |
| `internal/pool/sqlite/sqlite_test.go` | **改** — 末尾追加 4 条测试 |
| `docs/orchestration/reports/P3-2-report.md` | **新建** — 本报告 |
