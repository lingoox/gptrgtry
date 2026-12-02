# P3-5 Task 1 报告 —— 存储层加固(M98 / M99)+ 代理分配器

> 本报告对应 `docs/orchestration/tasks/P3-5.md` 的 **Task 1**(方案全文见
> `.superpowers/sdd/2026-12-02-p3-5-fingerprint-ip-binding-import/task-1-brief.md`)。
> 卡片状态**未改动**(由协调方统一改写)。

---

## 1. 状态摘要

| 项 | 值 |
|---|---|
| 状态 | **DONE** |
| 改动文件 | `internal/pool/sqlite/sqlite.go`(M98 + M99)、`internal/pool/sqlite/sqlite_test.go`(T1.1~T1.7)、`internal/proxy/alloc.go`(新)、`internal/proxy/alloc_test.go`(新,T1.8~T1.13) |
| 验收命令 | `go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿 |
| 变异自证 | M1、M2、M16、M17、M18 全部按预期变红并已还原;另补一条**替代变异**验 T1.9(见 §4.2) |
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
在 proxy 侧写一份**镜像接口 + 编译期断言**,能把「两边的签名会不会漂」这件事
从运行期挪到编译期 —— 少一个方法或改了参数类型,`go build` 立刻红。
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
| T1.11 | `TestEmailAllocator_ConfigErrorDoesNotLeakToken` | 端点写错(少端口)⇒ 返回错误,且错误文本**不含**配置里的口令 `test-proxy-token-secret`(代理 URL 通常带口令 ⇒ 错误文本带口令 = 凭据泄漏) |
| T1.12 | `TestPoolAllocator_ReturnsURLFromPool` | 用假 `Provider` ⇒ `Allocate` 返回池子里那条 URL(`http://127.0.0.1:8080`),且**身份是空串** |
| T1.13 | `TestPoolAllocator_NilPoolErrors` | `NewPoolAllocator(nil)` ⇒ 返回错误、**不 panic**,且不返回任何绑定 |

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

**为 T1.9 补的替代变异(能真正验证该约束)**:把身份改成**与邮箱无关**(恒定身份):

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
   加它的理由:把「Task 2 定义的 `pool.ProxyAllocator` 与 proxy 侧的签名会不会漂」
   从运行期问题变成编译期问题,同时**不新增 import 边**(L3 的硬护栏不受影响)。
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
   会拿到**池子里下一条**,不是同一条!
   ⚠️ 这与 brief L4 的契约「同一 email 重复调用必须给出同一个绑定」**直接冲突**。
   我按 brief §4.2 的参考实现照抄了(`PoolAllocator.Allocate` 每次都调 `pool.Next`),
   **没有自行加映射表** —— 加了就是超出「照抄参考实现」的行为改动,且会给 `proxy` 包引入
   「email → 代理」的持久状态(与 Task 2 的导入语义耦合)。
   **报给协调方裁定**:要么 Task 2 侧保证「每个 email 只调一次分配器」(导入是批量一次性动作,
   天然满足),要么给 `PoolAllocator` 加一个内存里的 email→绑定 映射(但那样就有了状态与生命周期问题)。
   **本卡自己的测试 T1.12 只断言「取到池子里那条 URL + 身份为空串」,没有断言「同 email 两次同一条」**
   —— 就是因为这条契约在参考实现下**不成立**,硬写会红。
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
- [x] 错误文本里没有邮箱、token、代理 URL、原始行内容(T1.4 显式断言 session id 的值不进错误文本;T1.11 断言口令不进错误文本)。
- [x] `internal/pool` **没有** import `internal/proxy`(`go list -deps ./internal/pool` ⇒ 只有 browserfp / pool)。
- [x] `internal/proxy` **没有** import `internal/pool`(`go list -deps ./internal/proxy` ⇒ 只有 httpclient / bogdanfinn / proxy)。
- [x] 没有给 `accounts` 表加 `exit_ip` 列(T1.7 护栏;`schema.sql` 未改)。
- [x] `go build ./... && go vet ./... && go test ./... -count=1` 全绿。
- [x] 提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`。
- [x] 提交用显式 pathspec(`git add <file>...`),**没有** `git add -A`。
- [x] 格式验索引:`git show :<file> | gofmt -d` 对四个文件**全为空**。
- [x] 没有动卡片 `docs/orchestration/tasks/P3-5.md`;没有实现 Task 2(`internal/pool/import.go` 不存在)。
- [x] 临时辅助文件(备份目录、追加用的临时块)用完即删,未提交。
