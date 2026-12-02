# P3-5 Task 1 报告 —— 存储层加固(M98 / M99)+ 代理分配器

> 本报告对应 `docs/orchestration/tasks/P3-5.md` 的 **Task 1**(方案全文见
> `.superpowers/sdd/2026-12-02-p3-5-fingerprint-ip-binding-import/task-1-brief.md`)。
> 卡片状态**未改动**(由协调方统一改写)。

---

## 1. 状态摘要

| 项 | 值 |
|---|---|
| 状态 | **DONE**(修复轮 1、2、3 均已并入;见 §8、§9、§10) |
| 改动文件 | `internal/pool/sqlite/sqlite.go`(M98 + M99)、`internal/pool/sqlite/sqlite_test.go`(T1.1~T1.7)、`internal/proxy/alloc.go`(新)、`internal/proxy/alloc_test.go`(新,T1.8~T1.13);修复轮 2 另改 `internal/proxy/probe.go` / `internal/proxy/pool.go`(纯注释);修复轮 3 新增 `internal/proxy/probe_test.go`(T1.14) |
| 验收命令 | `go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿 |
| 变异自证 | M1、M2、M16(=方案现称 **M16b**)、M17、M18 全部按预期变红并已还原;另补一条**替代变异**验 T1.9(见 §4.3);**修复轮 1** 追加 **M19** 的变异证据(见 §8.5),**修复轮 2** 复跑 M19 确认收紧后的 T1.11 仍有牙(见 §9.5),**修复轮 3** 新增 **M20** 的变异证据(见 §10.1) |
| import 边界 | `internal/pool` 依赖 = {browserfp, pool};`internal/proxy` 依赖 = {httpclient, httpclient/bogdanfinn, proxy} ⇒ **两边都没有新增 import 边** |

---

## 2. 改了哪些文件、每一处改动的**为什么**

### 2.1 `internal/pool/sqlite/sqlite.go` —— 两处(照抄 brief §二)

**① M98:`UpdateAccount` 开头加空 `device_id` 守卫**

```go
func (s *Store) UpdateAccount(ctx context.Context, a pool.Account) error {
	// ⚠️ device_id 挡空:与 InsertAccount 同一条规则 ——
	// 能把某个号的 device_id 改成空串,它的 EffectiveSessionID() 就会返回空串,
	// 发出空的 oai-session-id 头(等于「没有会话」)。
	// ⚠️ 守卫必须**在 UPDATE 之前**:先改坏再报错就晚了。
	if strings.TrimSpace(a.DeviceID) == "" {
		return errors.New("设备 id 不能为空")
	}
	now := s.nowSec()
	...
```

**为什么**:`InsertAccount` 早就有这条守卫,`UpdateAccount` 漏了 ⇒ 能把某个号的
`device_id` 改成 `""` 而不报错 ⇒ `Identity.EffectiveSessionID()` 返回空串 ⇒
发出**空的 `oai-session-id` 头**(等于「没有会话」)。
守卫**必须在 UPDATE 之前**:先改坏再报错就晚了 —— 这条由 T1.3 钉住。
用 `TrimSpace` 而不是 `== ""`:纯空格同样是「没给设备 id」。

**② M99:`mapWriteError` 增 `accounts.session_id` 分支**

```go
		case strings.Contains(msg, "accounts.device_id"):
			return errors.New("设备 id 已被占用")
		case strings.Contains(msg, "accounts.session_id"):
			return errors.New("会话 id 已被占用")
```

**为什么**:批量导入最容易撞 `session_id`(每个号都要新生成一个会话 id)。
原来的通用兜底只说「写入账号违反唯一性约束: UNIQUE constraint failed: accounts.session_id」——
看不出是哪一列撞的。判据用**列名**(`strings.Contains(msg, "accounts.session_id")`),
不用值(值可能带凭据语义)。

**③(顺带)补了 `mapWriteError` 的文档注释**,说明会话 id 也要专属文案(M99)——
只改代码不写「为什么」,下一轮有人会把它当成冗余分支删掉。

### 2.2 `internal/proxy/alloc.go`(新文件)

两个「按账号分配代理」的分配器,内容与 brief §4.2 一致,并**多加了一处**东西:

```go
// proxyAllocator 是「按账号分配代理」的契约镜像。
type proxyAllocator interface {
	Allocate(ctx context.Context, email string) (proxyURL string, proxyIdentity string, err error)
}

var (
	_ proxyAllocator = (*EmailAllocator)(nil)
	_ proxyAllocator = (*PoolAllocator)(nil)
)
```

**为什么加这个**:brief L3 要求 `internal/proxy` **不 import `internal/pool`**,
但 Task 2 会在 `internal/pool` 里定义同形状的 `ProxyAllocator`。
Go 的接口是结构化的,两边靠**方法签名**对齐即可。
在 proxy 侧写一份**镜像接口 + 编译期断言**,能挡住 **proxy 侧**的签名漂移 ——
少一个方法或改了参数类型,`go build` 立刻红。
⚠️ **它只锁住 proxy 侧**:镜像接口**定义在 `internal/proxy` 包内**、断言的是 proxy 侧自己的类型
⇒ **pool 侧改了签名,proxy 包不会编译失败**。真正的**跨包**护栏留给 Task 2:
`internal/pool/import_test.go`(`package pool_test`)可以 import `internal/proxy`
而不产生循环(`internal/proxy` 不 import `internal/pool`),
在那里写 `var _ pool.ProxyAllocator = (*proxy.EmailAllocator)(nil)` 才是有效的跨包断言。
**这没有新增 import 边**:镜像接口只用基本类型,不 import 任何 pool 包。

`EmailAllocator` 每次 `Allocate` 都用 `cfg.Email = email; cfg.Account = ""` 重新构造一条
`StickyProvider` ⇒ 身份由 `AccountForEmail(email)`(sha256 前 12 位十六进制,前缀 `acct-`)派生
⇒ **同一 email 恒得同一身份 ⇒ 恒得同一出口**。
`PoolAllocator` 从 `Pool.Next` 取一条,身份留空(文件/API 源没有「身份决定出口」这回事,
绑定关系由代理 URL 本身承担)。

### 2.3 测试文件

- `internal/pool/sqlite/sqlite_test.go`:**追加** T1.1~T1.7(未改动既有测试)。
- `internal/proxy/alloc_test.go`(新文件,package `proxy`):T1.8~T1.13。

---

## 3. 逐条测试:测试名 + 断言的是什么

### 3.1 `internal/pool/sqlite/sqlite_test.go`(package `sqlite`)

| # | 测试名 | 断言的是什么 |
|---|---|---|
| T1.1 | `TestUpdateAccount_EmptyDeviceIDRejected` | 插一个号 → 取出来 → `DeviceID = ""` → `UpdateAccount` 必须返回错误,且文案含 `设备 id 不能为空` |
| T1.2 | `TestUpdateAccount_WhitespaceDeviceIDRejected` | `DeviceID = "   "`(纯空格)同样被挡 —— 证明用的是 `TrimSpace` 而不是 `== ""` |
| T1.3 | `TestUpdateAccount_EmptyDeviceID_NoRowTouched` | 挡下之后**原行一个字段都没变**:`device_id` 仍是旧值、`fingerprint_id` 仍是旧值(故意在请求里带 `fingerprint_id = 99`,若 UPDATE 真跑了就会被写进去)⇒ 证明守卫在 UPDATE **之前** |
| T1.4 | `TestInsertAccount_DuplicateSessionID_NamesColumn` | 插两条 `session_id` 相同 ⇒ 第二条报错文案含 `会话 id 已被占用`,且**不含**那个 session id 的值 |
| T1.5 | `TestInsertAccount_DuplicateDeviceID_NamesColumn` | 设备 id 撞车 ⇒ 文案含 `设备 id 已被占用`(回归护栏:别把 M99 的分支加歪) |
| T1.6 | `TestInsertAccount_DuplicateEmail_IsErrEmailExists` | 邮箱撞车 ⇒ `errors.Is(err, pool.ErrEmailExists)` 为真(M99 不能把邮箱分支挤掉) |
| T1.7 | `TestSchema_NoExitIPColumn` | `PRAGMA table_info(accounts)` 的列清单里**没有** `exit_ip`(P3-2/D4 回归护栏) |

> **T1.7 的实现说明**:brief 的 Note 说要看现有测试文件有没有现成 db 句柄 ——
> **有**:`sqlite_test.go` 是同包测试,既有测试(如 `TestOpen_CreatesSchema`、
> `leaseFields`)早就在用 `st.db.QueryRow(...)`。所以 T1.7 直接用
> `st.db.Query("PRAGMA table_info(accounts)")`,**没有为了测试改任何生产代码的可见性**,
> 也不需要退化成「查 `sqlite_master` 的建表 SQL」那个备选方案。

### 3.2 `internal/proxy/alloc_test.go`(package `proxy`)

| # | 测试名 | 断言的是什么 |
|---|---|---|
| T1.8 | `TestEmailAllocator_SameEmailSameIdentity` | 同一 email 调两次 ⇒ **身份相同**且 **URL 相同**(「每账号一个固定出口」的基础) |
| T1.9 | `TestEmailAllocator_DifferentEmailDifferentIdentity` | 两个不同 email ⇒ 身份**不同**(否则两个号挤在同一个出口) |
| T1.10 | `TestEmailAllocator_DefaultIdentityIsHashed` | 默认身份模板下:身份以 `acct-` 开头、**不含原始邮箱**;URL 里也不含原始邮箱(邮箱进了代理认证 = 网关日志里有邮箱) |
| T1.11 | `TestEmailAllocator_ConfigErrorDoesNotLeakToken` | endpoint 写成**内嵌凭据**且解析失败的形态(`http://user:<token>@127.0.0.1:not-a-port`)⇒ 返回错误,且错误文本**既不含**那个 token、**也不含** `user:<token>` 这一整段内嵌凭据(代理 URL 通常带口令 ⇒ 错误文本带口令 = 凭据泄漏)。⚠️ **endpoint 必须内嵌凭据**:口令不在这条路径上时「文本不含口令」是**恒真**的断言 ⇒ 验不到任何东西(账本 M153)。⚠️ 断言里**不许用 `"user:"` 这种通用子串**(会误伤未来的英文错误文本),且契约(L4)允许**已脱敏**的 URL ⇒ 这条只守「带口令的那一段不许出现」,**不**守「用户名不许出现」(账本 M162)。判别力由 **M19** 证明(§8.5,修复轮 2 复跑见 §9.5) |
| T1.12 | `TestPoolAllocator_ReturnsURLFromPool` | 用假 `Provider` ⇒ `Allocate` 返回池子里那条 URL(`http://127.0.0.1:8080`),且**身份是空串** |
| T1.13 | `TestPoolAllocator_NilPoolErrors` | `NewPoolAllocator(nil)` ⇒ 返回错误、**不 panic**,且不返回任何绑定 |

### 3.3 `internal/proxy/probe_test.go`(package `proxy`,修复轮 3 新增)

| # | 测试名 | 断言的是什么 |
|---|---|---|
| T1.14 | `TestProber_ProbeErrorDoesNotLeakPassword` | 默认探活器 `Prober` 探不通(死端口 `127.0.0.1:9`)⇒ 错误文本**含** `xxxxx`(口令已被 `Redact` 抹掉)且**不含**占位口令 `test-proxy-password` ⇒ 「默认探活器会用 `Redact`」这条契约有自动化守卫(账本 M163,判别力由 **M20** 证明,见 §10.1) |

> **假 `Provider` 的选择**:没有复用 `pool_test.go` 里已有的 `fakeProvider`(它的 `Source` 是空的),
> 而是另写了一个 `allocFakeProvider`(**`Source` 非空**)。
> 理由:「把 `px.Source` 当身份返回」这种改坏(M18)在 `Source` 为空时是**测不出来的** ——
> 空串返回和空串期望刚好相等。假来源必须带非空 `Source`,M18 才有判别力。

---

## 4. 变异自证(逐条证据)

做法:改坏实现 → 跑对应测试 → 确认红因与被测约束对得上 → 还原 → 再跑一遍确认变绿。
还原用的是**改动前的工作区副本**(备份在 `/tmp`,不在仓库里),还原后用 `diff` 逐字节核对过
「还原后的文件 == 备份」,再跑测试确认变绿。

### 4.1 M1 —— 删掉 `UpdateAccount` 里的空 `device_id` 守卫 ⇒ 期望 T1.1 / T1.2 / T1.3 变红

**怎么改的**:把 `UpdateAccount` 函数体开头的那 5 行守卫(注释 + `if strings.TrimSpace(a.DeviceID) == "" { return errors.New("设备 id 不能为空") }`)整段删掉。

**红了**:

```
--- FAIL: TestUpdateAccount_EmptyDeviceIDRejected (0.04s)
    sqlite_test.go:1523: device_id 为空时想要报错,却成功了
--- FAIL: TestUpdateAccount_WhitespaceDeviceIDRejected (0.03s)
    sqlite_test.go:1543: device_id 是空格时想要报错,却成功了
--- FAIL: TestUpdateAccount_EmptyDeviceID_NoRowTouched (0.03s)
    sqlite_test.go:1572: device_id 为空时想要报错,却成功了
    sqlite_test.go:1580: device_id = "",想要原值 "test-device-test@example.com"(原行不该被改坏)
    sqlite_test.go:1583: fingerprint_id = 99,想要原值 1(原行不该被改坏)
FAIL	gptrgtry/internal/pool/sqlite	1.391s
```

**红因对不对**:对。
T1.1 / T1.2 是「不再报错」;
T1.3 同时报出**两个**症状 —— 不报错 **且** 原行被改坏(`device_id` 变成 `""`、`fingerprint_id` 变成 `99`),
这正是 brief 期望的「T1.3:原行的 device_id 被改成了空串」。
(T1.3 里的「没报错」用的是 `t.Errorf` 而不是 `t.FatalError`,故意让它**继续往下走**,
把「行被改坏」这个症状也报出来 —— 否则守卫写在 UPDATE 之后这个缺陷会被 `Fatal` 掩盖掉。)

**还原后**:`cp` 回备份 → `diff` 无差异 →
`go test ./internal/pool/sqlite/ -run 'TestUpdateAccount_EmptyDeviceIDRejected|TestUpdateAccount_WhitespaceDeviceIDRejected|TestUpdateAccount_EmptyDeviceID_NoRowTouched' -count=1`
⇒ `ok gptrgtry/internal/pool/sqlite 1.544s`。

### 4.2 M2 —— 删掉 `mapWriteError` 的 `accounts.session_id` 分支 ⇒ 期望 T1.4 变红

**怎么改的**:把 `case strings.Contains(msg, "accounts.session_id"): return errors.New("会话 id 已被占用")` 两行删掉。

**红了**:

```
--- FAIL: TestInsertAccount_DuplicateSessionID_NamesColumn (0.03s)
    sqlite_test.go:1616: 错误文案 = "写入账号违反唯一性约束: constraint failed: UNIQUE constraint failed: accounts.session_id (2067)",想要含 "会话 id 已被占用"
FAIL	gptrgtry/internal/pool/sqlite	1.362s
```

**红因对不对**:对 —— 文案从 `会话 id 已被占用` 变回通用兜底。
(T1.5 设备 id 分支、T1.6 邮箱分支仍然绿 ⇒ 证明只改坏了会话 id 这一条。)
顺带确认:通用兜底文案里出现的是**列名** `accounts.session_id`,**没有** session id 的值。

**还原后**:`go test ./internal/pool/sqlite/ -run 'TestInsertAccount_DuplicateSessionID_NamesColumn|TestInsertAccount_DuplicateDeviceID_NamesColumn|TestInsertAccount_DuplicateEmail_IsErrEmailExists' -count=1`
⇒ `ok gptrgtry/internal/pool/sqlite 1.444s`。

### 4.3 M16 —— `EmailAllocator` 每次生成随机身份而不是由邮箱派生 ⇒ 期望 T1.8 / T1.9 变红

**怎么改的**:在 `Allocate` 里把 `cfg.Email = email` 改成 `cfg.Email = email + "-MUTATION-" + strconv.Itoa(seq)`(每次调用序号 +1),
即身份不再由邮箱稳定派生(等价于「每次随机」)。

**红了**:

```
--- FAIL: TestEmailAllocator_SameEmailSameIdentity (0.00s)
    alloc_test.go:60: 同一 email 两次的身份不同: "acct-dd1ec76d38c4" / "acct-39950b5fe78a"
    alloc_test.go:63: 同一 email 两次的 URL 不同: "http://acct-dd1ec76d38c4:test-proxy-token@127.0.0.1:2260" / "http://acct-39950b5fe78a:test-proxy-token@127.0.0.1:2260"
FAIL	gptrgtry/internal/proxy	0.198s
```

**⚠️ 与 brief 不一致的地方(如实报出)**:brief 期望 M16 让 **T1.8 和 T1.9 都红**,
但实际 **只有 T1.8 红,T1.9 仍绿**。
原因:T1.9 断言的是「两个**不同** email 的身份不同」——
「随机身份」对两个不同 email 几乎必然给出**不同**身份 ⇒ T1.9 的断言照样成立 ⇒ 绿。
换句话说,**brief 给 M16 写的红因(「同一 email 两次调用身份不同」)只对 T1.8 成立**,
T1.9 天然不归它管。这是方案里的一处红因写错,不是实现问题。

**为 T1.9 补的替代变异(能真正验证该约束)**:把身份改成**与邮箱无关**(恒定身份)。
(方案已在 2026-12-02 收编这条变异,编号 **M16b**;brief §六 现在是 M16 / M16b 两条。)

```go
	cfg.Email = "mutation-fixed@example.com"   // 身份不再由 email 派生
```

**红了**:

```
--- FAIL: TestEmailAllocator_DifferentEmailDifferentIdentity (0.00s)
    alloc_test.go:81: 两个不同 email 的身份相同: "acct-6fc94f88f52c"
FAIL	gptrgtry/internal/proxy	0.185s
```

**红因对不对**:对 —— 两个不同 email 拿到同一个身份(两个号挤在同一个出口)。
这次 T1.8 仍然绿(恒定身份对同一 email 当然是稳定的)⇒ 两条测试互补,谁也替不了谁。

**还原后**:`cp` 回备份 → `diff` 无差异 →
`go test ./internal/proxy/ -run 'TestEmailAllocator|TestPoolAllocator' -count=1` ⇒ `ok gptrgtry/internal/proxy 0.237s`。

### 4.4 M17 —— `EmailAllocator` 直接用原始邮箱当身份(不哈希) ⇒ 期望 T1.10 变红

**怎么改的**:在 `Allocate` 里加 `cfg.Identity = "{email}"` ⇒ 身份模板渲染出原始邮箱,不再走 `AccountForEmail` 的哈希。

**红了**:

```
--- FAIL: TestEmailAllocator_DefaultIdentityIsHashed (0.00s)
    alloc_test.go:99: 身份 = "hash-me@example.com",想要以 "acct-" 开头
    alloc_test.go:102: 身份里出现了原始邮箱: "hash-me@example.com"
FAIL	gptrgtry/internal/proxy	0.213s
```

**红因对不对**:对 —— 身份里出现了原始邮箱(且不再是 `acct-` 哈希形态)。
(T1.8 / T1.9 仍然绿:同一 email 仍稳定、不同 email 仍不同 ⇒ 这条变异只破坏「哈希」这一条。)

**还原后**:`cp` 回备份 → `diff` 无差异 → 同上一条命令 ⇒ 绿。

### 4.5 M18 —— `PoolAllocator` 把 `px.Source` 当成身份返回 ⇒ 期望 T1.12 变红

**怎么改的**:`return px.URL, "", nil` 改成 `return px.URL, px.Source, nil`。

**红了**:

```
--- FAIL: TestPoolAllocator_ReturnsURLFromPool (0.00s)
    alloc_test.go:149: 身份 = "file:http://127.0.0.1:8080",想要空串
FAIL	gptrgtry/internal/proxy	0.204s
```

**红因对不对**:对 —— 身份不是空串。
**这条能红的前提**是假 `Provider` 的 `Source` **非空**(见 §3.2 的说明);
若复用 `pool_test.go` 里 `Source` 为空的 `fakeProvider`,这条变异会**测不出来**。

**还原后**:`cp` 回备份 → `diff` 无差异 →
`go test ./internal/proxy/ -run 'TestEmailAllocator|TestPoolAllocator' -count=1` ⇒ `ok gptrgtry/internal/proxy 0.237s`。

### 4.6 还原的总验证

五条变异(M1/M2/M16/M17/M18)+ 一条替代变异全部还原后:

```
$ diff /tmp/p35bak/alloc.go internal/proxy/alloc.go && echo "alloc.go identical to backup"
alloc.go identical to backup
$ diff /tmp/p35bak/sqlite.go internal/pool/sqlite/sqlite.go && echo "sqlite.go identical to backup"
sqlite.go identical to backup
$ go test ./internal/pool/sqlite/ ./internal/proxy/ -count=1
ok  	gptrgtry/internal/pool/sqlite	2.795s
ok  	gptrgtry/internal/proxy	0.183s
```

备份目录 `/tmp/p35bak` 用完即删(不在仓库里,没有提交)。

---

## 5. 与方案(brief)不一致的地方

1. **M16 的红因**:brief 期望 T1.8 与 T1.9 同时变红,实际只有 T1.8 红(§4.3 已说明原因与替代变异)。
   **没有偷偷改方案**,在此报出由协调方裁定。
2. **实现层面**:brief §4.2 的 `alloc.go` 全文照抄,**额外加了一个镜像接口
   `proxyAllocator` + 编译期断言**(§2.2)。这是**新增**,不是替换 ——
   brief 里的两个分配器类型、方法签名、行为一字未改。
   加它的理由:挡住 **proxy 侧**的签名漂移(少一个方法或改了参数类型,`go build` 立刻红),
   同时**不新增 import 边**(L3 的硬护栏不受影响)。
   ⚠️ 它**只锁 proxy 侧**:pool 侧改了签名,proxy 包不会编译失败 ⇒
   真正的跨包断言留给 Task 2 的 `internal/pool/import_test.go`(`package pool_test`,
   在那里 `var _ pool.ProxyAllocator = (*proxy.EmailAllocator)(nil)` 才有效)。
   断言用 `go list -deps` 验过:`internal/pool` 的依赖里没有 `internal/proxy`,反之亦然。
3. **T1.3 的断言方式**:brief 只说「原行没被动过」,实现里额外把
   「没报错」改成 `t.Errorf`(不是 `Fatal`),让「行被改坏」这个症状也能报出来(§4.1)。

---

## 6. 没有验证、但我认为有风险的地方

1. **导入器(Task 2)与这两个分配器的对接没有验过** ——
   本卡只保证两个分配器满足 `Allocate(ctx, email) (string, string, error)` 这个形状;
   Task 2 的 `pool.ProxyAllocator` 是不是**恰好**这个签名,要等 Task 2 落地时验。
   本卡用镜像接口 + 编译期断言把**本卡这一侧**的漂移风险堵死了,但跨包对齐仍要 Task 2 自己确认。
2. **`EmailAllocator` 每次调用都重建 `StickyProvider`** ——
   语义上没问题(构造是纯计算,不发网络请求),但**没有做性能压测**;
   批量导入几千个号时,每个号会多做几次 `url.Parse` + sha256,量级上应该可以忽略,未实测。
3. **`PoolAllocator` 的「同一 email 恒得同一条代理」没有保证** ——
   `Pool.Next` 是**顺序发牌**(不探活时按 URL 去重),同一个 email 第二次调用
   会拿到**池子里下一条**,不是同一条。
   ⚠️ **【已由协调方订正吸收,账本 M147 / M149】**:
   订正后的 L4 明确「`PoolAllocator` **不**保证跨调用稳定」——
   它是**一次性分配器**:导入时每个账号调**一次**,绑定随账号落库,
   **之后由数据库保证稳定**;「一号一未用出口」靠 `Pool.Next` 在**分配那一刻**的出口去重。
   ⇒ 我按 brief §4.2 参考实现照抄**是对的**,**不需要回改行为**,
   本轮只把 `alloc.go` 里那条**订正前**的旧契约注释改掉(见「修复轮 1」§8.1)。
   真正的**跨包**护栏留给 Task 2(见 §2.2 与 §8.1 的说明)。
4. **`PoolAllocator` 的探活开销**:`Pool.Next` 开了探活时会真的走网络(账号池探活 ⇒ 15 秒超时),
   导入器必须把分配放在事务外(brief L11/M91)。本卡只提供分配器,**不控制调用时机** ——
   那是 Task 2 的义务,已在报告里提醒。
5. **`T1.7` 的覆盖面**:只查了 `accounts` 表的列名。
   如果哪天有人用 `ALTER TABLE` 之类加列而又忘了改 `schema.sql` 的语义,这条护栏会红 ——
   但它**不覆盖**「表以外的存储」(比如备份文件里的旧 schema),那不在本卡范围。
6. **M99 的判据是错误文本里含 `accounts.session_id`** ——
   依赖 modernc 驱动错误文案里带表名列名(实测 2067 的文案是
   `UNIQUE constraint failed: accounts.session_id`,带表名)。
   若将来换驱动 / 换 SQLite 版本导致文案变化,这条会退化成通用兜底 ——
   T1.4 会立刻红(它是护栏),不会静默漏掉。

---

## 7. 自检清单(brief 末尾的 Global Constraints)

- [x] 没有真实凭据进代码 / 测试 / 文档 / 提交信息(测试里一律 `test-access-token` / `test-proxy-token` / `test@example.com` 这类占位值)。
- [x] 测试全部离线,不访问真实域名(粘性网关端点 `http://127.0.0.1:2260` 只是拼 URL 用,测试**不连**它;代理池用假 `Provider`)。
- [x] 错误文本里没有邮箱、token、代理 URL、原始行内容(T1.4 显式断言 session id 的值不进错误文本;T1.11 断言**内嵌凭据的**口令与 `user:` 段都不进错误文本)。
- [x] `internal/pool` **没有** import `internal/proxy`(`go list -deps ./internal/pool` ⇒ 只有 browserfp / pool)。
- [x] `internal/proxy` **没有** import `internal/pool`(`go list -deps ./internal/proxy` ⇒ 只有 httpclient / bogdanfinn / proxy)。
- [x] 没有给 `accounts` 表加 `exit_ip` 列(T1.7 护栏;`schema.sql` 未改)。
- [x] `go build ./... && go vet ./... && go test ./... -count=1` 全绿。
- [x] 提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`。
- [x] 提交用显式 pathspec(`git add <file>...`),**没有** `git add -A`。
- [x] 格式验索引:`git show :<file> | gofmt -d` 对四个文件**全为空**。
- [x] 没有动卡片 `docs/orchestration/tasks/P3-5.md`;没有实现 Task 2(`internal/pool/import.go` 不存在)。
- [x] 临时辅助文件(备份目录、追加用的临时块)用完即删,未提交。
---

## 8. 修复轮 1

> 评审结论:需求符合度 ✅、任务质量「通过」;1 个 Important 必须修,3 个 Minor 经协调方授权并入本轮。
> BASE = `7bf8402`(本卡的实现提交),本轮在其之上改。

### 8.1 【Important】`internal/proxy/alloc.go` —— 共享契约注释里固化的是**订正前**的旧契约

**问题**:镜像接口 `proxyAllocator` 的注释写着

> ⚠️ **同一 email 重复调用必须给出同一个绑定** ——
> 身份稳定 ⇒ 出口稳定(这是「每账号一个固定出口」的基础)。

这条注释挂在**两个分配器共同满足**的接口上,但 `PoolAllocator.Allocate` 每次都调
`a.pool.Next(ctx)`(顺序发牌)⇒ 同一 email 第二次调用拿到的是**池子里下一条**。
**契约注释断言的不变量,被它自己的一个实现违反。**
Task 2 / P4-1 读 `alloc.go` 时最先看到的就是这个契约镜像 ——
照它假设「分配器天然同 email 稳定」,就会对 `PoolAllocator` 写出错误假设或多余的 email→代理映射表。

**怎么改的**(只改注释,**不动行为**):

1. 镜像接口的注释换成**订正后的 L4**(账本 M147 / M149):

   > `ProxyAllocator` 是**一次性分配器**:导入时每个账号调**一次**,绑定随账号落库,
   > **之后由数据库保证稳定**。`EmailAllocator` **额外**保证「同一 email 多次调用给出同一身份」
   > (身份由邮箱哈希派生 —— 粘性网关的性质);`PoolAllocator` **不**保证跨调用稳定
   > (它是顺序发牌:「一号一未用出口」靠 `Pool.Next` 在**分配那一刻**的出口去重)。

   并补一句「『稳定』的载体是**数据库里那一行**,不是分配器的内存状态 —— 别照着旧措辞给
   `PoolAllocator` 写 email→代理 的映射表」,直接堵住那个具体的误用。
   接口方法上的旧注释(`同一 email 重复调用必须给出同一个绑定`)一并换成
   「返回的 error **不得含代理 URL 与任何凭据**(代理 URL 里通常带口令)」
   —— 这条对**两个**实现都成立,且是真约束(L4 的后半句)。

2. `PoolAllocator.Allocate` 的注释补上订正后的说明
   (与订正后 brief §4.2 的参考实现逐字一致):

   > ⚠️ **不保证跨调用稳定**:它是顺序发牌,同一 email 第二次调会拿到下一条。
   > 「一号一未用出口」靠的是 Pool.Next 在**分配那一刻**的出口去重;
   > 分配完之后绑定随账号落库,之后由数据库保证稳定(L4)。

3. `EmailAllocator.Allocate` 的注释**保持不变**(「同一 email 重复调用 ⇒ 同一个身份 ⇒ 同一个出口」
   对它成立)。

**顺带把「镜像接口的作用范围」在注释里说准**(评审第 4 条 Minor 的同一处):
镜像接口**定义在 `internal/proxy` 包内**、断言的是 proxy 侧自己的类型
⇒ 它**只锁住 proxy 侧**的签名漂移;**pool 侧改了签名,proxy 包不会编译失败**。
真正的**跨包**护栏留给 Task 2:`internal/pool/import_test.go`(`package pool_test`)
可以 import `internal/proxy` 而不产生循环(`internal/proxy` 不 import `internal/pool`),
在那里写 `var _ pool.ProxyAllocator = (*proxy.EmailAllocator)(nil)` 才是有效的跨包断言。
这段说明也写进了 `alloc.go` 的注释里(免得下次又有人当成跨包护栏)。

**行为零变化**:`EmailAllocator` / `PoolAllocator` 的方法体一个字没改;
`go test ./internal/proxy/ -count=1` 全绿。

### 8.2 【Minor】T1.11 原本是**恒真断言**,没有判别力

**问题**:原 T1.11 用的 endpoint 是 `http://127.0.0.1`(少端口)。
`NewStickyProvider` 的错误路径顺序是 `Normalize(endpoint)` → `renderIdentity` → `ApplyCredentials`,
而 `Token` 字段**只参与第三步** ⇒ 少端口在**第一步**就报错,
那时 token 根本没进过任何数据结构 ⇒ `strings.Contains(err.Error(), token)` **恒为 false**
⇒ 这条测试**对任何实现都不可能失败**,却给人「口令泄漏这条路验过了」的安全感(账本 M153)。

**怎么改的**:endpoint 改成**内嵌凭据**且解析失败的形态 ——
口令**真的进过**那条会报错的路径:

```go
	const token = "test-proxy-token-secret"
	cfg := StickyConfig{
		// 内嵌凭据 + 非法端口 ⇒ url.Parse 会失败,错误里**本可以**带出整条地址。
		Endpoint: "http://user:" + token + "@127.0.0.1:not-a-port",
		Token:    token,
	}
```

断言加到**两条**:错误文本**既不含**那个 token、**也不含** `user:` 这一段凭据。

**先确认它走的是哪条路**(临时辅助测试,已删):错误文本是

```
proxy: sticky endpoint: proxy: 地址格式不对: invalid port ":not-a-port" after host
```

⇒ 确实是 `url.Parse` 失败 → `parseReason` 剥掉地址那条路(而不是「少端口」那种压根没碰口令的路)。

### 8.3 【Minor】`UpdateAccount` 的文档注释没写新增的前置条件

那段注释详列了「不改 forbidden_count / used_count / email / created_at」,
但没写「调用方必须带上**非空 `device_id`**」。
新守卫让「只想改 token 的调用方」必须先把 device_id 也带回来 ——
今天没有生产调用方(零风险),但注释成本最低。

**怎么改的**:在 `UpdateAccount` 的文档注释里补一段:

> ⚠️ **调用方必须带上非空 device_id**:空的(或全是空格的)device_id
> 会被守卫挡下,报「设备 id 不能为空」——
> 「只想改 token」的调用方也得把 device_id 原样带回来。

**只改注释,没动守卫逻辑。**

### 8.4 【Minor】报告措辞(本节即其记录)

- §2.2 与 §5.2:镜像接口的说法从「把两边的签名漂移从运行期挪到编译期」改成
  「**只锁住 proxy 侧**;跨包护栏留给 Task 2 的 `import_test.go`」。
- §6.3(L4 冲突那条顾虑):标注为「**已由协调方订正吸收**(M147 / M149)」——
  订正后的 L4 明确 `PoolAllocator` 不保证跨调用稳定 ⇒ 我照抄 §4.2 参考实现**是对的**,
  不用回改行为,只需改注释(见 §8.1)。
- §4.3:原替代变异在方案里已被收编为 **M16b**,本报告补上了这个编号。

### 8.5 M19 的变异自证(本轮新增)

**变异**:`internal/proxy/normalize.go` 的 `parseReason` 改成直接返回 `err.Error()`
(不再剥掉地址):

```go
 func parseReason(err error) string {
-	var ue *url.Error
-	if errors.As(err, &ue) && ue.Err != nil {
-		return ue.Err.Error()
-	}
-	// 不是 url.Error 的都是我们自己写的消息(不带原始地址)。
 	return err.Error()
 }
```

**怎么改的**:只替换这一个函数体,其余不动。
(`url.Error` 的 `Error()` 会把整条地址带出来:`parse "http://user:…:not-a-port": invalid port …`。)

**红了**:

```
=== RUN   TestEmailAllocator_ConfigErrorDoesNotLeakToken
    alloc_test.go:132: 错误文本里出现了口令: proxy: sticky endpoint: proxy: 地址格式不对: parse "http://user:test-proxy-token-secret@127.0.0.1:not-a-port": invalid port ":not-a-port" after host
    alloc_test.go:135: 错误文本里出现了内嵌凭据: proxy: sticky endpoint: proxy: 地址格式不对: parse "http://user:test-proxy-token-secret@127.0.0.1:not-a-port": invalid port ":not-a-port" after host
--- FAIL: TestEmailAllocator_ConfigErrorDoesNotLeakToken (0.00s)
FAIL
FAIL	gptrgtry/internal/proxy	0.209s
```

**红因对不对**:对 —— 两条断言**都**炸了:口令出现在错误文本里、`user:` 这一段凭据也出现了。
这证明改写后的 T1.11 **有牙**:它守的正是「错误路径不许把地址(含口令)带出来」这条约束
(`normalize.go` 里 `parseReason` 的存在意义)。

**还原后怎么确认变绿**:

```
$ git checkout -- internal/proxy/normalize.go
$ git status --short internal/proxy/
 M internal/proxy/alloc.go
 M internal/proxy/alloc_test.go        ← 只有本轮该改的两个文件,normalize.go 已回到 BASE
$ go test ./internal/proxy/ -count=1
ok  	gptrgtry/internal/proxy	0.211s
```

### 8.6 本轮的验收

```
$ go build ./... && go vet ./... && go test ./... -count=1
(全绿,20 个包 0 失败)
```

- `git show :internal/proxy/alloc.go | gofmt -d` ⇒ 空
- `git show :internal/proxy/alloc_test.go | gofmt -d` ⇒ 空
- `git show :internal/pool/sqlite/sqlite.go | gofmt -d` ⇒ 空
- 提交用显式 pathspec:`internal/proxy/alloc.go`、`internal/proxy/alloc_test.go`、
  `internal/pool/sqlite/sqlite.go`、`docs/orchestration/reports/P3-5-task1-report.md`
  (**没有** `git add -A`;工作区里别人的 `docs/orchestration/*` 改动一律没碰)。
- 临时辅助文件(确认错误路径用的 `internal/proxy/zz_tmp_test.go`、备份目录)用完即删、未提交。
- 卡片 `docs/orchestration/tasks/P3-5.md` **未改动**;`internal/pool/import.go` **仍不存在**(Task 2 未开工)。
---

## 9. 修复轮 2

> BASE = `e42e96e`(协调方订正方案:账本补 M158~M162)。
> scoped re-review 判定上一轮的 4 条 finding 全部 ADDRESSED、无新的 Critical/Important;
> 本轮只处理**遗留的 4 个 Minor**,**没有行为变更** —— 3 处注释 + 1 处测试断言收紧。
> 本轮改动的文件:`internal/proxy/alloc.go`、`internal/proxy/probe.go`、
> `internal/proxy/pool.go`、`internal/proxy/alloc_test.go`、本报告。

### 9.1 `internal/proxy/alloc.go` —— 契约注释与实现**字面不一致**(账本 M158)

**问题**:上一轮我按协调方给的措辞把镜像接口的方法注释写成

```go
		// ⚠️ 返回的 error **不得含代理 URL 与任何凭据**(代理 URL 里通常带口令)。
```

协调方订正后指出:这个措辞**字面比实现的实际行为更严** ——
`internal/proxy/probe.go` 的 `Prober.Probe` 结尾是

```go
	return Exit{}, fmt.Errorf("proxy: probe %s failed: %w", Redact(proxyURL), lastErr)
```

`Redact()`(= `u.Redacted()`)**只把口令抹成 `xxxxx`**,host 与端口**原样保留**
⇒ 真实的错误文本里**会**出现一个**已脱敏**的 URL。
契约说「不得含代理 URL」,实现做的是「不得含**带口令的**代理 URL」
⇒ 代码与方案之间有一条**字面不一致**。

**为什么必须改**:契约注释是**下游读到的承诺**。如果它比实现更严,
读代码的人要么以为实现有 bug(去「修」一个没坏的地方),
要么以为 `PoolAllocator` 会把脱敏 URL 也吞掉(于是自己写一套更严的过滤,重复劳动)。
契约文本必须与**实现真实保证**一字对齐,否则它就不是契约,是噪声。

**改前**:

```go
		// ⚠️ 返回的 error **不得含代理 URL 与任何凭据**(代理 URL 里通常带口令)。
```

**改后**(与订正后方案 §4.1 的 `ProxyAllocator` 注释**逐行比对一致**;
re-review 逐行核过:**第 2~5 行字节级一致**,**只有第 1 行不同** ——
方案写「**实现方必须保证**返回的 error 里不含任何凭据」,这里写「返回的 error **不得含任何凭据**」,
**语义等价**;另外**放置位置**也不同:方案里「一次性分配器」那段在**方法级**、
「错误契约」那段在**类型级**,而镜像侧是**类型级 = 一次性契约**、**方法级 = 错误契约**。
两组语句**都在**、**不矛盾**,但确实不是「一字不差」):

```go
		// ⚠️ 返回的 error **不得含任何凭据** ——
		// 口令、token、邮箱一律不许出现。
		// ⚠️ **代理 URL 也不许以「带口令的形态」出现** —— 但**已脱敏**的 URL 是允许的：
		// `internal/proxy` 的 `Redact()` 会把口令抹成 `xxxxx`（保留 host 与端口），
		// 那样的文本不含凭据 ⇒ 不违反本契约。
		// ⚠️ **拿不准就什么都别放**：错误文本里只留一句「为什么失败」就够了。
```

**代码行为一个字都没改** —— `Redact` 的行为是对的(口令已经没了),这轮只改**注释**。

### 9.2 `internal/proxy/alloc.go` —— 「ProxyAllocator」没说清是**哪一个**

**问题**:第 11 行原本写的是

```go
// 账号池那边会定义一个同形状的接口(ProxyAllocator),
```

读代码的人会以为**本文件里**就有这个接口 ——
其实本文件里那个叫 `proxyAllocator`(**小写**、未导出),而 `ProxyAllocator`(大写、导出)
是 **pool 侧**(`internal/pool` 包)将来要定义的那个。
两个名字只差首字母大小写,在同一段话里出现 ⇒ 极易误读。

**改后**:

```go
// 账号池那边会定义一个同形状的接口 —— **`pool.ProxyAllocator`**
// (internal/pool 包里那个**导出**接口;不是本文件里这个**小写**的镜像)。
```

一句话就把两个名字区分开了(全名 `pool.ProxyAllocator` + 括注说明「不是本文件里这个小写的」)。

### 9.3 `internal/proxy/probe.go` + `pool.go` —— `ExitProber` 的错误契约(账本 M159)

**问题**:`PoolAllocator.Allocate` 把 `pool.Next` 的错误**原样透传**,
而 `PoolConfig.Prober` 明确支持换成**自定义 `ExitProber`**。
默认的 `Prober` 会 `Redact()`(口令已抹成 `xxxxx`)⇒ **真实路径不漏**;
但**自定义探活器**返回的错误文本**不受我们管** ⇒ 它会原样进错误链,
再被下游的导入器用 `%w` 透传进导入报告 ⇒ 那时已经晚了(报告里已经写下了凭据)。

**为什么这条要写进接口契约**:这条是**自定义实现方**的义务,不是调用方的义务。
默认 `Prober` 做对了 ⇒ 洞只在「有人换了个自定义探活器」时出现,
而那正是**没人会去看**的地方 —— 所以义务必须写在**接口上**,而不是写在默认实现上。

**改后**(`internal/proxy/probe.go` 的 `ExitProber.Probe`):

```go
	// Probe 走给定代理访问回显服务,返回出口信息。
	//
	// ⚠️ **返回的 error 不得含任何凭据** —— 口令、token、邮箱一律不许出现。
	// ⚠️ **要带代理地址必须先 Redact()**:proxyURL 里通常带口令,
	// 原样拼进错误文本 = 凭据泄漏。
	// ✅ 默认的 Prober 已经这么做(见 Prober.Probe:它用 Redact(proxyURL))。
	// ⚠️ 这条约束同样约束**自定义探活器**:
	// Pool.Next 会把探活器的错误原样带出去,再被下游(导入器)用 %w 透传
	// ⇒ 自定义探活器的错误文本也受本契约约束。
	Probe(ctx context.Context, proxyURL string) (Exit, error)
```

**改后**(`internal/proxy/pool.go` 的 `PoolConfig.Prober` 字段):

```go
	// Prober 是自定义的出口探测器,留空用默认的(真的走网络)。
	// 测试用替身注入。
	//
	// ⚠️ **自定义探活器的错误文本也受 ExitProber 的契约约束**:
	// 不得含任何凭据,要带代理地址必须先 Redact()
	// (Pool.Next 会把探活器的错误原样带出去,再被下游用 %w 透传)。
	Prober ExitProber
```

⚠️ **只加注释,没有加测试、没有改 `Pool` 的行为** —— 理由(已裁定):
这类守卫在 `PoolAllocator` 侧**写不出有牙的测试**:只能用假探活器,
而假探活器的错误文本是**它自己的** ⇒ 断言只能验到假探活器、验不到 `PoolAllocator`;
走真探活器则要联网,违反「测试全部离线」的硬约束。⇒ 洞堵在**接口契约**这一层。

### 9.4 `internal/proxy/alloc_test.go` —— T1.11 的断言收紧(账本 M162)

**问题**:上一轮的断言是

```go
	if strings.Contains(err.Error(), "user:") {
		t.Errorf("错误文本里出现了内嵌凭据: %v", err)
	}
```

两个毛病:

1. `"user:"` 是**通用子串** —— 将来任何英文错误文本里出现 "user:" 都会误炸
   (例如未来某天上游的错误文案里带 "user:" 这种字样)。
2. 它比契约**更严**:契约(L4)允许**已脱敏**的 URL ⇒
   「user:xxxxx」按契约是**允许**的 ⇒ 这条断言在守一条**契约之外**的规则。

**改前**:

```go
	if strings.Contains(err.Error(), "user:") {
		t.Errorf("错误文本里出现了内嵌凭据: %v", err)
	}
```

**改后**:

```go
	// 守的是「带口令的那一整段内嵌凭据」,不是「用户名」本身。
	if strings.Contains(err.Error(), "user:"+token) {
		t.Errorf("错误文本里出现了带口令的内嵌凭据: %v", err)
	}
```

现在守的正是契约那一行:**带口令的那一段**不许出现;
而**已脱敏**的 `user:xxxxx` **不会**触发它(契约允许它)⇒ 断言与契约严丝合缝。
测试的注释里也补了这两条理由(通用子串会误炸 / 契约允许已脱敏)。

### 9.5 判别力复验:收紧后的 T1.11 仍然有牙(M19 复跑)

收紧断言**不能**把 T1.11 变成恒绿(否则又回到 M153 的老问题)。复跑 M19:

**变异**:`internal/proxy/normalize.go` 的 `parseReason` 改成直接返回 `err.Error()`(不再剥掉地址)。

**红了**:

```
=== RUN   TestEmailAllocator_ConfigErrorDoesNotLeakToken
    alloc_test.go:138: 错误文本里出现了口令: proxy: sticky endpoint: proxy: 地址格式不对: parse "http://user:test-proxy-token-secret@127.0.0.1:not-a-port": invalid port ":not-a-port" after host
    alloc_test.go:142: 错误文本里出现了带口令的内嵌凭据: proxy: sticky endpoint: proxy: 地址格式不对: parse "http://user:test-proxy-token-secret@127.0.0.1:not-a-port": invalid port ":not-a-port" after host
--- FAIL: TestEmailAllocator_ConfigErrorDoesNotLeakToken (0.00s)
FAIL
FAIL	gptrgtry/internal/proxy	0.221s
```

**两条断言都炸了** —— 收紧后的那条(`"user:"+token`)同样有牙:
它匹配到的正是错误文本里那段 `user:test-proxy-token-secret`。
⇒ 收紧**只**去掉误炸面,**没有**去掉判别力。

**还原后**:`git checkout -- internal/proxy/normalize.go` ⇒
`git status --short` 只剩本轮该改的 4 个文件 ⇒ `go test ./internal/proxy/ -count=1` ⇒ `ok`。

### 9.6 本轮验收

```
$ go build ./... && go vet ./... && go test ./... -count=1
(全绿,20 个包 0 失败)
```

- `git show :internal/proxy/alloc.go | gofmt -d` ⇒ 空
- `git show :internal/proxy/probe.go | gofmt -d` ⇒ 空
- `git show :internal/proxy/pool.go | gofmt -d` ⇒ 空
- `git show :internal/proxy/alloc_test.go | gofmt -d` ⇒ 空
- 提交用显式 pathspec(**没有** `git add -A`)。
  ⚠️ **文件范围的一处说明**:协调方本轮的清单写的是「只碰 `alloc.go` / `probe.go` / `alloc_test.go`」,
  但**第 3 条要求**「在 `PoolConfig.Prober` 字段的注释上补一句」——
  `PoolConfig` 定义在 **`internal/proxy/pool.go`**(不在 `probe.go`)⇒
  该字段的注释只能改 `pool.go`。本轮因此多碰了 `internal/proxy/pool.go`,
  **只加注释,一行代码逻辑都没动**(见上面的 diff)。
- 临时辅助文件用完即删、未提交;`internal/proxy/normalize.go` 只作为 M19 的变异对象,已还原。
- 卡片 `docs/orchestration/tasks/P3-5.md` **未改动**;
  `internal/pool` 的任何文件**未碰**(`internal/pool/import.go` 仍不存在)。

### 9.7 本轮**没有**验证、但认为有风险的地方

1. **`ExitProber` 的错误契约没有任何自动化守卫** ——
   按裁定,这条只写在接口注释上,`PoolAllocator` 侧**写不出有牙的测试**。
   ⇒ 它是一条**靠人读**的契约。若将来有人写自定义探活器时忘了 `Redact()`,
   系统**不会**在测试里报出来,只会在真实导入报告里泄漏口令。
   **最弱的一环**是「有人替换 `PoolConfig.Prober`」这个入口 ——
   目前全仓只有测试在用它(`PoolConfig{Prober: …}`),生产路径用默认 `Prober`(已 `Redact`)。
2. **本轮改的注释里「`Redact()` 把口令抹成 `xxxxx`(保留 host 与端口)」这句**已有**自动化守卫** ——
   `internal/proxy/proxy_test.go` 的 `TestRedact_HidesPassword`(第 70~78 行)
   断言的正是 `http://user:xxxxx@1.2.3.4:8080`(口令抹掉、host 与端口保留)⇒
   这句**不是**无测试的口头承诺。
   ⚠️ **但它仍依赖标准库 `url.URL.Redacted()` 的行为**:若哪天标准库改了 `Redacted()` 的写法,
   那个测试会红(它是护栏),但**注释里的这句话会先过期**。风险低(标准库不会乱改)。
   ⚠️ 另注:`Redact()` 本身的**单元**行为有守卫,但「`Prober.Probe` 有没有真的调用它」
   在修复轮 2 之前**没有**守卫 —— 那一半由修复轮 3 的 **T1.14** 补上(§10)。
3. **T1.11 的两条断言现在有重叠**:`strings.Contains(err, token)` 蕴含
   `strings.Contains(err, "user:"+token)` ⇒ 第二条严格弱于第一条。
   保留两条是刻意的(各守契约的一句话:「不得含任何凭据」/「不得含带口令的那一段」),
   但要清楚:**真正有判别力的只有第一条**,第二条的作用是**把契约的那句话钉在测试里**。
   这一点在本轮之前没有写下来,现已补进 §9.4。
4. **`internal/proxy` 之外没有任何地方引用 `ExitProber`** ——
   `PoolConfig.Prober` 是唯一的注入口(全仓搜索确认)。
   所以这条契约目前只影响「将来写自定义探活器的人」,不影响现有代码路径。
---

## 10. 修复轮 3(收尾轮)

> BASE = `7ec47dc`(协调方补 T1.14 / M20,账本补 M163~M167)。
> scoped re-review 判定修复轮 2 的 4 个遗留项**全部 ADDRESSED**、**无新的 Critical/Important**;
> 本轮处理 5 条 Minor/nit —— **1 条新增测试 + 3 处注释 + 报告 2 处措辞改准**,**无行为变更**。
> 本轮改动的文件:`internal/proxy/probe_test.go`(新)、`internal/proxy/alloc.go`、
> `internal/proxy/alloc_test.go`、本报告。

### 10.1 【条目 1 / M163】新增 T1.14 —— 默认探活器的「已脱敏」承诺要有自动化守卫

**问题**:修复轮 2 给 `ExitProber` 契约加了一句

> ✅ 默认的 `Prober` 已经这么做(见 `Prober.Probe`:它用 `Redact(proxyURL)`)。

那是那条契约里**唯一带具体行为承诺**的一句,却**没有任何自动化守卫**:
将来有人把 `Redact(proxyURL)` 改成 `proxyURL`,测试不会报,
口令会直接进错误文本、再被下游用 `%w` 透传进导入报告。

**新增的文件**:`internal/proxy/probe_test.go`(该包此前**没有** probe 的测试文件)。

**T1.14 `TestProber_ProbeErrorDoesNotLeakPassword` 断言的是什么**:

| 断言 | 内容 |
|---|---|
| 前置 | 代理 = `http://user:test-proxy-password@127.0.0.1:9`(占位口令 + **死端口**);回显地址用 `httptest` 起在 **127.0.0.1**(**不用** `DefaultProbeURLs` —— 那是真实域名) |
| 前置 | `Prober{URLs: [srv.URL], Timeout: 2s}.Probe(ctx, proxyURL)` **必须报错**(死端口连不上 ⇒ 走错误分支) |
| 断言 ① | 错误文本**含** `xxxxx` ⇒ 口令确实被 `Redact` 抹成了 `xxxxx` |
| 断言 ② | 错误文本**不含**那个占位口令 `test-proxy-password` |

**为什么这样设计**:

- **完全离线**:回显服务是 `httptest` 起的本地服务器,代理指向 `127.0.0.1:9`
  (discard 端口,没人监听)⇒ 请求**必然失败** ⇒ 一定走 `Prober.Probe` 的错误分支。
  ⚠️ 本地服务器其实**不会**被真正访问到(请求先经过那个死端口代理就断了),
  起它只是为了让 `URLs` 有一个**合法、不触达外网**的回显地址。
- **占位口令**:`test-proxy-password` —— 明显的假值,不是任何真实凭据。

**M20 变异的红因与还原证据**:

*怎么改的*:把 `internal/proxy/probe.go` 的 `Prober.Probe` 结尾那句

```go
	return Exit{}, fmt.Errorf("proxy: probe %s failed: %w", Redact(proxyURL), lastErr)
```

里的 `Redact(proxyURL)` 改成 `proxyURL`(只改这一处,其余不动):

```go
	return Exit{}, fmt.Errorf("proxy: probe %s failed: %w", proxyURL, lastErr)
```

*红了*:

```
=== RUN   TestProber_ProbeErrorDoesNotLeakPassword
    probe_test.go:43: 错误文本里没有 xxxxx(脱敏痕迹): proxy: probe http://user:test-proxy-password@127.0.0.1:9 failed: Get "http://127.0.0.1:62784": dial tcp 127.0.0.1:9: connectex: No connection could be made because the target machine actively refused it.
    probe_test.go:47: 错误文本里出现了口令: proxy: probe http://user:test-proxy-password@127.0.0.1:9 failed: Get "http://127.0.0.1:62784": dial tcp 127.0.0.1:9: connectex: No connection could be made because the target machine actively refused it.
--- FAIL: TestProber_ProbeErrorDoesNotLeakPassword (0.00s)
FAIL
FAIL	gptrgtry/internal/proxy	0.221s
```

*红因对不对*:对 —— **两条断言同时炸了**:
①「没有 xxxxx」说明脱敏痕迹消失了;②「出现了口令」说明占位口令**原样**进了错误文本。
这正是 M20 描述的失效模式(`Redact(proxyURL)` 被换成 `proxyURL` ⇒ 口令进错误文本 ⇒
再被下游 `%w` 透传进导入报告)⇒ T1.14 确实**有牙**。

*还原*:

```
$ git checkout -- internal/proxy/probe.go
$ git status --short
 M docs/orchestration/reports/P3-5-task1-report.md
 M internal/proxy/alloc.go
 M internal/proxy/alloc_test.go
?? internal/proxy/probe_test.go
$ git status --short | grep probe.go || echo "(没有 probe.go —— 还原干净)"
(没有 probe.go —— 还原干净)
```

`probe.go` **不在** `git status --short` 里 ⇒ 还原干净(评审者会看工作区状态,这是硬要求)。

*还原后确认变绿*:

```
$ go test ./internal/proxy/ -run 'TestProber_ProbeErrorDoesNotLeakPassword' -count=1 -v
=== RUN   TestProber_ProbeErrorDoesNotLeakPassword
--- PASS: TestProber_ProbeErrorDoesNotLeakPassword (0.00s)
PASS
ok  	gptrgtry/internal/proxy	0.240s
```

### 10.2 【条目 2 / M164】报告 §9.7 第 2 条改准 —— `Redact()` 的行为**已有**自动化守卫

**改前**(不准确):

> 2. **本轮改的注释里「`Redact()` 把口令抹成 `xxxxx`(保留 host 与端口)」这句本身没有测试** ——
>    它依赖标准库 `url.URL.Redacted()` 的行为(实测:口令替换成 `xxxxx`,host/端口保留)。
>    若哪天标准库改了 `Redacted()` 的写法,这句话会过期。风险低(标准库不会乱改),
>    但它是**注释里唯一一处依赖外部行为**的断言。

**改后**(准确):

> 2. **本轮改的注释里「`Redact()` 把口令抹成 `xxxxx`(保留 host 与端口)」这句**已有**自动化守卫** ——
>    `internal/proxy/proxy_test.go` 的 `TestRedact_HidesPassword`(第 70~78 行)
>    断言的正是 `http://user:xxxxx@1.2.3.4:8080`(口令抹掉、host 与端口保留)⇒
>    这句**不是**无测试的口头承诺。
>    ⚠️ **但它仍依赖标准库 `url.URL.Redacted()` 的行为**:若哪天标准库改了 `Redacted()` 的写法,
>    那个测试会红(它是护栏),但**注释里的这句话会先过期**。风险低(标准库不会乱改)。
>    ⚠️ 另注:`Redact()` 本身的**单元**行为有守卫,但「`Prober.Probe` 有没有真的调用它」
>    在修复轮 2 之前**没有**守卫 —— 那一半由修复轮 3 的 **T1.14** 补上(§10)。

**为什么**:`TestRedact_HidesPassword`(`internal/proxy/proxy_test.go:70`)断言的正是
`http://user:xxxxx@1.2.3.4:8080` —— 口令抹掉、host 与端口保留 ⇒
「`Redact()` 把口令抹成 `xxxxx`(保留 host 与端口)」这句**本来就有**自动化守卫,
写成「没有测试」是**不准确**的。
补上的那句「另一半」也是本轮 T1.14 存在的意义:守卫要分两层 ——
**`Redact()` 自己的行为**(早就有)与**`Prober.Probe` 有没有真的调用它**(本轮才补上)。

### 10.3 【条目 3 / M165】报告 §9.1 的「一字不差」改准

**改前**:

> **改后**(与订正后方案 §4.1 的 `ProxyAllocator` 注释**一字不差**):

**改后**:

> **改后**(与订正后方案 §4.1 的 `ProxyAllocator` 注释**逐行比对一致**;
> re-review 逐行核过:**第 2~5 行字节级一致**,**只有第 1 行不同** ——
> 方案写「**实现方必须保证**返回的 error 里不含任何凭据」,这里写「返回的 error **不得含任何凭据**」,
> **语义等价**;另外**放置位置**也不同:方案里「一次性分配器」那段在**方法级**、
> 「错误契约」那段在**类型级**,而镜像侧是**类型级 = 一次性契约**、**方法级 = 错误契约**。
> 两组语句**都在**、**不矛盾**,但确实不是「一字不差」):

**代码一个字都没动** —— 只是把报告里那句过头的话改准。

### 10.4 【条目 4 / M166】`internal/proxy/alloc.go` 的账本引用更新

**改前**:

```go
// ⚠️⚠️ **契约(订正后的 L4,账本 M147)**:
```

**改后**:

```go
// ⚠️⚠️ **契约(订正后的 L4,账本 M147/M158)**:
```

**为什么**:L4 的措辞在修复轮 2 已被 **M158** 二次订正(错误契约那条)⇒
只引 M147 会让人以为「订正后的 L4」就是第一次那个版本。
**一行注释,零行为变更。**

### 10.5 【条目 5 / M167】T1.11 第二条断言的「冗余」说明

**问题**:`strings.Contains(err, token)` **蕴含** `strings.Contains(err, "user:"+token)`
⇒ 第二条**永远不会**在第一条绿的时候单独变红 ⇒ 它**不是**「第二条独立防线」。
re-review 判定这是**表述冗余、不构成缺陷,测试本身不用改** ——
但只读测试的人可能误会。

**改后**(`internal/proxy/alloc_test.go`,第二条断言上方):

```go
	// 守的是「带口令的那一整段内嵌凭据」,不是「用户名」本身。
	// ⚠️ 这条**被上一条蕴含**(含 token ⇒ 必然含 "user:"+token),
	// 是把契约那句话钉住的**冗余断言**,**不是**第二条独立防线(M167)。
	if strings.Contains(err.Error(), "user:"+token) {
```

**只加注释,断言逻辑一个字没改。**

### 10.6 本轮的验收

```
$ go build ./... && go vet ./... && go test ./... -count=1
(全绿,20 个包 0 失败)
```

- `git show :internal/proxy/probe_test.go | gofmt -d` ⇒ 空(新建文件也验了)
- `git show :internal/proxy/alloc.go | gofmt -d` ⇒ 空
- `git show :internal/proxy/alloc_test.go | gofmt -d` ⇒ 空
- 提交用显式 pathspec(**没有** `git add -A`)。
- `internal/proxy/probe.go` 只作为 M20 的变异对象,已 `git checkout --` 还原,
  `git status --short` 里**没有**它。
- 临时辅助文件用完即删、未提交。
- 卡片 `docs/orchestration/tasks/P3-5.md` **未改动**;
  `internal/pool` 的任何文件**未碰**(`internal/pool/import.go` 仍不存在)。

### 10.7 本轮**没有**验证、但认为有风险的地方

1. **T1.14 依赖「死端口一定连不上」这个环境假设** ——
   `127.0.0.1:9`(discard)在绝大多数机器上没人监听 ⇒ 连接被拒。
   ⚠️ **极端情况下**(机器上真的有个服务在 9 端口、且它是 HTTP 代理)这条测试会失败。
   概率极低,但**不是零** —— 与「测试全部离线」无关(仍在 127.0.0.1),只是脆弱性。
   更稳的写法是用 `net.Listen("tcp", "127.0.0.1:0")` 起一个**当场关掉**的监听器拿端口,
   但那也只是把概率推得更低;我按协调方指定的形态写了。
2. **T1.14 只验了 `Prober.Probe` 这一个错误出口** ——
   `probeOnce` 里还有一条 `fmt.Errorf("proxy not applied (want %s, got %q)", Redact(proxyURL), Redact(got))`
   (它已经 `Redact` 了),但**没有**对应的自动化守卫。
   要触发它需要「代理设上了但 `GetProxy()` 回读不一致」⇒ 需要真的挂一个 HTTP 代理,
   ⇒ 又是「要么联网、要么造假探活器」的老问题。本轮**没有**加,列在这里备查。
3. **`Redact()` 对「无凭据的 URL」不做任何改动** ——
   `Redact("http://1.2.3.4:8080")` 原样返回。也就是说,错误文本里出现一个**不带口令**的
   代理地址是允许的(契约如此)。这与「host 与端口是敏感信息吗」的判断有关 ——
   本卡按方案的口径(已脱敏的 URL 允许)执行,**没有**额外收紧。
4. **本轮没有引入任何新的 import** ——
   `probe_test.go` 只 import 标准库(`context` / `net/http` / `net/http/httptest` / `strings` / `testing` / `time`),
   `internal/proxy` 的依赖边界**没变**。
