# P5-3 Task 5 · 修复轮 1/5 · 范围复评报告（2026-12-04）

- 复评对象：基线 `7f2cc06` → 当前头 `bfd8af4`；diff 包 `.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/review-task5-fix1.diff`（本轮动的 5 个文件）
- 复评人：范围复评者 · 简报：`task-5-fix1-rereview-brief.md`
- 上一轮任务评审：`docs/orchestration/reports/P5-3-task5-review.md`（0 Critical / 2 Important / 7 Minor）
- 本轮修复报告：`docs/orchestration/reports/P5-3-task5-fix1-report.md`（§1~§8 = F1/F2；§9 = F3；§10 = F3'）

## 我怎么验的（方法与边界）

- **只读**：工作区、索引、HEAD、分支**一个字节都没动**（`git status` 至今只有协调方自己的 `docs/orchestration/tasks/P5-3.md` 是 M 状态）。本报告文件是本轮**唯一**新建的文件。
- **探针一律打在真实代码上**：把工作区整份拷到**仓库外**的临时目录（`cp -r`，不带 `.git`），在那里加临时 `*_test.go` 探针跑真实函数，跑完**整个临时目录删掉**。没有在任何仓内文件里塞探针。
- **回归判定用的是同一批探针跑两个版本**：把上一版（`122c9f4`，F3）的 `internal/cliconf/cliconf.go` 取出来放进同一个临时目录跑同一批探针 ⇒ 直接对比两个版本的输出。
- **全量验收**：临时目录里 `go build ./... && go vet ./... && go test ./... -count=1` **全绿**（`unset OPENAI_*`）；`go list -deps ./internal/util` 只有它自己 ⇒ 仍是 stdlib-only 叶子包；`go list -deps ./internal/cliconf` = `pgdsn` + `util` + `cliconf` ⇒ **不成环**。
- **Postgres 那一半本机没有**：T53.23 ② / T53.25 仍是 SKIP ⇒ 硬判据 ②（连跑两遍都绿）本轮仍未被真实验过，我按简报 §5 只做**代码审查级推理**（结论见 F1 条）。

---

## 发现裁决

### F1（Important 1）· 两个 Postgres 用例不隔离表状态 ⇒ 一旦有 Postgres 必然假红 —— **ADDRESSED**

**证据**

| 项 | 位置 |
|---|---|
| T53.23 ② 邮箱/设备 id 每次唯一 | `cmd/gateway/main_test.go:1505-1510` |
| T53.25 邮箱/设备 id 每次唯一 | `cmd/gateway/main_test.go:1756-1761` |
| 「点名」助手 `acquireOnly` → `sch.Acquire(ctx, []int64{accID})` | `cmd/gateway/main_test.go:1688-1690`，T53.25 调用点 `:1809` |
| 两个调度器各自装一个 Loader（模拟两个进程） | `cmd/gateway/main_test.go:1779-1784` |
| 核心断言「恰好一个」**原样保留** | `cmd/gateway/main_test.go:1835-1837` |
| 断言**收紧**：「领到的就是那个号」 | `cmd/gateway/main_test.go:1829-1832` |
| 离线镜像（SQLite，钉住「点名只领那一个号」） | `cmd/gateway/main_test.go:1704-1735` |

**「写法是不是真的与表状态无关」——代码审查级推理（简报 §5 要求我核的）**

1. **候选集合被 allow 列表钉死**：
   - 有候选源时：`internal/pool/loader.go:108-110` 见到 `len(restrict) > 0` ⇒ 走 `restricted`（`:130-159`）⇒ **按 id 逐个 `GetAccount`** ⇒ 只有名单里、且 `Status == fresh` 的号会进候选；
   - 无候选源时：`internal/pool/lease.go:180-193` 的 `allow` 过滤 ⇒ 不在名单里的号**永远**进不了候选。
   ⇒ **库里躺着多少残留的 fresh 号都不影响**。
2. **存储层也只认名单**：`internal/pool/postgres/postgres.go:698-707` `candidateIDs` 在候选非空时追加 `AND id IN ($1,…)` ⇒ 全库其它 fresh 号连 SELECT 都看不到。
3. **「恰好一个」由数据库的原子认领保证，不依赖「全库只有一个 fresh 号」**：`internal/pool/postgres/postgres.go:676-691` `claimAccount` = `UPDATE accounts SET status='in_use', … WHERE id=$5 AND status='fresh'` + `RowsAffected()==1` ⇒ 两个并发事务里**只有一个**能把 `fresh` 改成 `in_use`，另一个影响 0 行 ⇒ 顺次试完候选 ⇒ `ErrNoAvailableAccount`。
4. **输家的重试不会把赢家的租约收走**：`internal/pool/lease.go:84-90` 的重试前会 `ReclaimExpiredLeases`，而租约 TTL = **5 分钟**（`internal/pool/store.go:79`）⇒ 刚领走的租约不会被回收 ⇒ 输家第二次仍然拿不到 ⇒ `acquired` 恒为 1、`noAccount` 恒为 1。
5. **「第二次跑撞 UNIQUE」已消除**：`accounts.email` / `accounts.device_id` 都是 UNIQUE，而两条用例每次运行都用**不同的**邮箱与设备 id（`time.Now().UnixNano()`）⇒ 连跑两遍不撞约束。

⇒ **结论：两条用例的写法确实与表状态无关**，硬判据 ①（核心断言不许被削弱）满足且更强；硬判据 ③（改动形状 + 有 Postgres 的机器上怎么验的命令 + 代码审查级推理）满足 —— 执行者已给出验证命令（修复报告 §1.5），**硬判据 ②（连跑两遍都绿）本机无法验，仍归 P5-3-V 人工卡**（我不把 SKIP 当成验过了）。

**离线镜像有牙**：`TestSchedulerRestrictPicksOnlyTheNamedAccount` 插两个 fresh 号并给 A 记一次使用 ⇒ 不点名时调度器按「最少使用优先」会挑 B ⇒ 去掉「点名」这一步该条必红（执行者的变异 1 已给出真实失败行 `main_test.go:1728`）。

---

### F2（Important 2）· 配置文件路径上的 DSN 口令会进错误文本 —— **ADDRESSED**

**证据**

- 回显改成脱敏后的行（行号、路径照旧）：`internal/cliconf/cliconf.go:107` → `redactLine(line)`。
- `redactLine`（`:156-166`）三步：① `redactFragments`（规则 A/B）→ ② `redactUserinfo`（`:302-313`，URL 形态整段抹 userinfo）→ ③ 复用 `internal/pgdsn.Passwords` 逐字替换（`:159-164`）⇒ **「什么算 DSN 口令」只有一份实现**。
- 用例：`internal/cliconf/cliconf_test.go:274`（URL 形态，断言行号仍在）、`:295`（keyword/value 形态）、`cmd/gateway/main_test.go:1660`（**端到端**：配置文件 → `exitCode` → stderr，且断言退出码非 0）。
- **我独立复测的真实输出**（仓库外拷贝，真实 `internal/cliconf` 代码）：
  ```
  accounts-dsn=postgres://u:placeholder-secret-pw@127.0.0.1:1/db?sslmode=disable
    ⇒ "accounts-dsn=postgres://[口令已隐藏]@127.0.0.1:1/db?sslmode=disable"
  accounts-dsn=host=127.0.0.1 port=5432 password=placeholder-secret-pw dbname=gptrgtry
    ⇒ "accounts-dsn=host=127.0.0.1 port=5432 password=[口令已隐藏] dbname=gptrgtry"
  ```
  ⇒ 硬判据里的 `placeholder-secret-pw` **不出现** ✔；诊断价值（行号 + 开关名 + host/port/db/query）全在 ✔。

⚠️ 附带说明：F2 本身在**带空格**的写法下也仍然成立（`accounts-dsn = postgres://…` 的口令由 `redactUserinfo` 兜住、`accounts-dsn = host=… password=…` 由规则 A 兜住，我都实测过）⇒ **F2 判 ADDRESSED**；F4 的缺口是**非 DSN 凭据**在带空格写法下的漏法，单列在下面。

---

### F3（协调方补充）· 非 DSN 凭据（代理口令 / 节点注册密钥）原样进错误文本 —— **PARTIALLY ADDRESSED**（缺口归到 F4 条目）

**已修好的部分（实测真实输出，全部对上执行者报告 §10.2 的声称）**

```
proxy=1.2.3.4:8080:bob:placeholder-proxy-pw   ⇒ "proxy=1.2.3.4:8080:bob:xxxxx"
control-secret=placeholder-control-secret     ⇒ "control-secret=***"
proxy-token=placeholder-proxy-token           ⇒ "proxy-token=***"
proxy=http://bob:placeholder-proxy-pw@…       ⇒ "proxy=http://[口令已隐藏]@1.2.3.4:8080"
```

**方向裁决三条都照做了**

- 代理形态的判定**没有**在 cliconf 里另写一份 ⇒ 走 `internal/util`（`HasProxyCredentials` `internal/util/redact.go:105-108`、`RedactProxyCredentials` `:133-140`、形状知识只有一份的 `analyzeProxy` `:173-242`）。
- 敏感键名表在 `internal/cliconf` 本包里（`internal/cliconf/cliconf.go:183-194` + `isSensitiveKey` `:197-208`）⇒ **没有**把 cliconf 挂到 `internal/imgapi` 上 ✔。
- 诊断价值留住：行号 + 「不是开关」+ **键名照旧回显**（`redactFragment` `:272-287` 的 `key + "=" + …`）✔。

**没闭合的部分**：F3 提出的**要求**是「代理口令与节点注册密钥必须被抹掉」⇒ 而 `key = value`（**等号两侧有空格**）与 `key value`（**没有 `=`**）这两种写法下，凭据**原样回显**（实测，见 F4）⇒ 我把这两条形态的缺口**单列为 F4**，不重复计入 F3。F3 点名的那三种形态本身**都修好了**。

---

### F3' 缺口 1 · 只切了**第一个** `=` ⇒ 一行里挤了多个开关时后面的凭据原样出去 —— **ADDRESSED**（但它的实现方式**新引入了 F4 的回归**，见下节）

- 扫全行每一个片段：`internal/cliconf/cliconf.go:222-256`（`redactFragments`）+ `:272-287`（`redactFragment`）。
- **只切键与值之间那一个 `=`**：`redactFragment` 用 `strings.Index(tok, "=")` ⇒ 值里的 `=`（base64 尾部 `==`）属于值 ✔。
- 实测：`foo=bar control-secret=placeholder-multi-secret` ⇒ `foo=bar control-secret=***` ✔；`control-secret=YWJjZA==` ⇒ `control-secret=***` ✔。
- 用例：`internal/cliconf/cliconf_test.go:175`（四个子用例，每个一个文件）。
- 变异自证：报告 §10.3 M1（`isSpaceByte` 恒假 ⇒ 只有「一行里挤了多个开关」那个子用例红）—— 精准命中缺口 1，协调方已独立复做。

---

### F3' 缺口 2 · 「具体开关名白名单」换成规则 A / 规则 B —— **ADDRESSED**

- **规则 A（键名含凭据词）**：`internal/cliconf/cliconf.go:183-194` 的 `credentialKeyWords` **正是简报点名的 10 个词**（`secret`/`token`/`password`/`passwd`/`passphrase`/`apikey`/`api-key`/`key`/`credential`/`auth`）；`isSensitiveKey`（`:197-208`）去前导 `-`、转小写、含词即真。
  ⇒ **规则里没有具体开关名** ✔（`control-secret` / `credential` / `auth` 这些名字都**不是**被白名单认出来的，而是被「含凭据词」认出来的）；`internal/cliconf` 包文档「本包只做解析,不懂任何具体的开关名」**未被破坏** ✔；词表可扩展（表 + 一个匹配函数，注释写清了「要加词往这儿加」）✔。
- **规则 B（值是带凭据的代理地址）**：判定放在 `internal/util`（简报放行）✔；`internal/cliconf/cliconf.go:282-285` 调用 `util.HasProxyCredentials` + `util.RedactProxyCredentials` ⇒ **没有**拿 `util.RedactProxy` 的返回值当判据（`RedactProxy` 对认不出来的形态返回 `***`，拿它当判据会把普通值全抹掉）✔；**没有**在 cliconf 里另写一份四段式判定 ✔。
- 实测：`credential=placeholder-credential` ⇒ `***` ✔；`auth=placeholder-auth` ⇒ `***` ✔；`proxy-passphrase=placeholder-passphrase` ⇒ `***` ✔；`proxy=1.2.3.4:8080`（无凭据）⇒ **原样** ✔（未被误抹）。
- `internal/util` 新导出的两个函数语义写进了注释（`HasProxyCredentials` `:82-104`、`RedactProxyCredentials` `:110-132`）✔ ⇒ 供 X-10 直接复用。
- 变异自证：报告 §10.3 M2（`k := ""`）与 M3（`HasProxyCredentials` 恒假）—— 协调方已独立复做。

---

### F3' 缺口 3 · 过度脱敏的边界要列**清单** —— **ADDRESSED**

- 修复报告 §10.7 给了三档清单：**整段 `***`**（规则 A 命中的键名 + 同款误抹 `monkey=` / `tokens-dsn=` / `keyboard=`）/ **只抹口令**（`host:port:user:xxxxx`、`postgres://[口令已隐藏]@host/db?query` 留住、`bob:xxxxx@host:port`）/ **原样保留**（`proxy-file=proxies.txt` / `proxy=1.2.3.4:8080` / 无凭据 DSN / `bob@host:port` / `[::1]:8080` / 任何认不出代理形状的值）。
- **不是「凡是值就抹」** ✔：`proxy-file=proxies.txt`、`proxy=1.2.3.4:8080`、`accounts-dsn=postgres://127.0.0.1:1/db` 三条实测**原样保留**（用例 `internal/cliconf/cliconf_test.go:230`）。
- 我把报告 §10.2 声称的每一条探针输出都用真实代码复跑过，**逐条一致**（含 `monkey=placeholder-monkey` ⇒ `monkey=***`）。

---

### F4（协调方本轮探针实测到的残留缺口）· 等号两侧有空格时凭据原样回显 —— **NOT ADDRESSED**，并**升级**：它是**本轮 diff 引入的回归**

#### 1）机制（读代码 + 打到真实代码上实测，两者一致）

`internal/cliconf/cliconf.go:222-256` 的 `redactFragments` **按空白把整行切成 token**；`redactFragment`（`:272-287`）只在 **token 内部**找 `=`。
⇒ `key = value` 被切成 `key` / `=` / `value` **三个** token ⇒ 没有任何一个 token 含 `=` ⇒ `redactFragment` 走「没有 `=` ⇒ 原样」那一支 ⇒ **规则 A 拿不到键名、规则 B 拿不到值** ⇒ 整行原样回显。

**我的实测输出**（仓库外拷贝，真实 `internal/cliconf` 代码）：

| 输入行（漏了 `-`） | 输出 | 判定 |
|---|---|---|
| `control-secret = placeholder-space-secret` | **原样** | 🔴 **凭据原样在** |
| `control-secret =placeholder-space-secret` | **原样** | 🔴 **凭据原样在** |
| `control-secret= placeholder-space-secret` | `control-secret=*** ***` | ✔ 侥幸被 `maskTail` 兜住 |
| `control-secret placeholder-space-secret`（**没有 `=`**） | **原样** | 🔴 **凭据原样在** |
| `control-secret\t=\tplaceholder-tab-secret` | **原样** | 🔴 **凭据原样在** |
| `proxy = 1.2.3.4:8080:bob:placeholder-proxy-pw` | **原样** | 🔴 **代理口令原样在（规则 B 也失效）** |
| `proxy = http://bob:placeholder-proxy-pw@1.2.3.4:8080` | `http://[口令已隐藏]@…` | ✔ 靠 `redactUserinfo` 兜住 |
| `credential = placeholder-credential` | **原样** | 🔴 **凭据原样在** |

⇒ 协调方探针实测的那条**成立**，而且**不止那一种写法**：`=` 前后有空格、`=` 前有空格、以及**根本没有 `=`** 三类都漏。

#### 2）**回归判定（本轮最重要的发现）**

上一版（`122c9f4`，F3）是把**整行**按**第一个** `=` 切的（`redactSensitiveValue`：`key = line[:i]`、`val = line[i+1:]`）⇒ `key = "control-secret "` ⇒ `isSensitiveKey` 里 `TrimSpace` 后命中表 ⇒ **被抹掉了**。
我把 `122c9f4` 的 `internal/cliconf/cliconf.go` 放进同一个临时目录跑**同一批探针**：

| 输入行 | `122c9f4`（上一版） | `bfd8af4`（当前头） |
|---|---|---|
| `control-secret = placeholder-space-secret` | `control-secret =***` ✔ | **原样** 🔴 |
| `control-secret =placeholder-space-secret` | `control-secret =***` ✔ | **原样** 🔴 |
| `control-secret= placeholder-space-secret` | `control-secret=***` ✔ | `control-secret=*** ***` ✔ |
| `control-secret placeholder-space-secret` | 原样 🔴 | 原样 🔴（这一条**不是**回归，是老洞） |
| `proxy = 1.2.3.4:8080:bob:placeholder-proxy-pw` | `proxy =1.2.3.4:8080:bob:xxxxx` ✔ | **原样** 🔴 |

⇒ **本轮为修「缺口 1」而重写的片段切分，把上一版已经抹掉的形态又漏出来了** ⇒ 这是**本轮 diff 引入的回归**，不是「一直就有的老洞」⇒ **不许挂账，必须在本轮修掉**。

#### 3）裁决

- **是不是真实的凭据泄漏？** **是。** 节点注册密钥 / 代理口令 / 粘性网关口令会**原文**进错误文本 ⇒ 进 `cmd/gateway` 的 stderr ⇒ 进日志/告警/工单（与 F2/F3 的后果完全同构）。
- **严重度：Important。**
  - 为什么不是 Critical：触发条件与 F2/F3 **完全相同**（这一行之所以被回显，就是因为它**漏了 `-`**），影响面同级 ⇒ 协调方把 F2/F3 定为 Important，本条**同级**；
  - 为什么**不能降级**：① 后果是**凭据原文**外泄；② 它是**本轮引入的回归**（上一版是好的）⇒ 按「回归」处理，不按「老洞」挂账；
  - **提请协调方拍板的升级条件**：若 `control-secret` 被当作高价值长期凭据、且日志会外发到第三方告警平台，可按 **Critical** 处理。我按与 F2/F3 同级判 **Important**。
- **属不属于本卡的修复范围？属于。**
  - 同一个文件、同一个函数（`internal/cliconf/cliconf.go` 的 `redactLine` / `redactFragments`）—— 正是本轮 F2/F3/F3' 的修复对象；
  - 全局约束「错误信息里不回显凭据」直接适用；
  - 本轮把 F3' 缺口 2 的规则 A/B 定为**本卡验收口径** ⇒ 规则 A/B「覆盖不到带空格的写法」= 本卡未闭合 ⇒ **不该另开卡**。

#### 4）修法方向（根因 + 兜底，三层，全在 `internal/cliconf/cliconf.go` 内部，**不动 `internal/util`**）

1. **【根因·推荐】把片段识别从「按空白切 token」改成「键 + 可选空白 + `=` + 可选空白 + 值」的一整段**
   - 在 `redactFragments` 里改成一个小扫描器：先读一个非空白**键**；再**跳过可选空白**；若下一个字节是 `=`（或紧跟在键后的 `=`），则消费掉 `=` 及其两侧空白；再读一个非空白**值** ⇒ 把 `(键, 值)` 交给 `redactFragment` 判规则 A / 规则 B。
   - 回写时**保留原来的分隔形态**（`key = v` 就还原成 `key = ***`）⇒ 诊断价值（行里的结构）不丢。
   - 这样 `key = v` / `key =v` / `key= v` / `key=v` **四种写法行为一致**。
   - ⚠️ 值里带 `=` 的口径不变：只切**键与值之间**那一个 `=`（base64 尾部 `==` 仍属于值）。
2. **【兜底】规则 A 不依赖 `=`**
   - 扫到任何一个 token，若它本身（去掉尾部 `=`、去前导 `-`、转小写）**含凭据词** ⇒ 抹掉它的值部分，**并把它之后不含 `=` 的碎片一并抹掉**。
   - 这正好可以**复用现有的 `maskTail` 机制**（`:229`、`:237-246`）：把 `maskTail` 的触发条件从「上一段命中规则 A」扩展到「本 token 自己就是敏感键名」⇒ `control-secret placeholder-secret` 这类**没有 `=`** 的写法也被抹掉。
3. **【整行兜底·可选但建议】**
   - 若整行里出现**独立成词**的敏感键名（正则 `\b[\w.-]*(secret|token|password|passwd|passphrase|apikey|api-key|key|credential|auth)[\w.-]*\b`），把该键名**之后到行尾**整段抹掉。
   - 方向与卡片一致（「宁可多抹一点散文，也不能漏凭据」）；代价只是诊断价值再降一点（**行号与键名仍在**）。
4. **规则 B 必须跟着 1 一起生效**：新扫描器找到的值（`host:port:user:pass`）照旧交给 `util.HasProxyCredentials` / `util.RedactProxyCredentials` ⇒ `proxy = 1.2.3.4:8080:bob:pw` ⇒ `proxy = 1.2.3.4:8080:bob:xxxxx`。

**必须补的回归用例**（每个用例**一个文件**，按卡片规矩断言「真实值不出现」+「该保留的还在」）：
- `control-secret = placeholder-space-secret`
- `control-secret =placeholder-space-secret`
- `control-secret= placeholder-space-secret`
- `control-secret placeholder-space-secret`
- `proxy = 1.2.3.4:8080:bob:placeholder-proxy-pw`
- `credential = placeholder-credential`
- 反向（**不许误抹**）：`proxy = 1.2.3.4:8080` / `proxy-file = proxies.txt` / `accounts-dsn = postgres://127.0.0.1:1/db`
- ⚠️ **同时**保证 F2 / F3 / F3' 现有的那批用例**继续绿**（不许回退）。

**必须补的变异自证**：把新扫描器改回「只认 token 内含 `=`」⇒ 上面六条**必须变红**（锚点字面且唯一、编译得过、仓库外干净拷贝、还原 sha1 一致）。

---

## 本轮 diff 里新引入的问题

### Important 1 · 片段切分改成「按空白切 token」⇒ `key = value` 形态的凭据从「被抹」退回「原样」

- **位置**：`internal/cliconf/cliconf.go:222-256`（`redactFragments`）
- **性质**：**回归**（`122c9f4` 是抹掉的，本轮漏出来了）—— 详见上面 F4 第 2/3/4 节
- **影响面**：节点注册密钥 / 代理口令 / 粘性网关口令 / 任何「键名含凭据词」的值，在 `=` 两侧有空格或没有 `=` 时**原文**进错误文本
- **必须在本轮修掉**（不许挂账到下一轮）

### Minor 1 · 「键/值切分只看 token 里第一个 `=`」会把一个**裸值**误当成「键 + 值」

- **位置**：`internal/cliconf/cliconf.go:272-287`（`redactFragment`）
- **现象**：一个 fragment 本身是「值」而不是「key=value」（例如 `postgres://u:pw@h/db?sslmode=disable` 单独成一个 token）⇒ `strings.Index(tok,"=")` 切在 `sslmode=` 上 ⇒ 「键」变成 `postgres://u:pw@h/db?sslmode`、「值」变成 `disable`
- **实测后果**：`accounts-dsn = postgres://u:placeholder-secret-pw@127.0.0.1:1/db?sslmode=disable` ⇒ 输出 `…?sslmode=***` ⇒ **非敏感值 `disable` 被误抹**（诊断价值损失，方向安全）；同时「键」那一截里含不含凭据词会**偶然**决定规则 A 是否触发 ⇒ 行为不可预期
- **修法**：跟着 F4 的新扫描器一起修（扫描器按「键 + `=` + 值」的结构走，不会把裸值当 key=value）

### Minor 2 · `redactUserinfo` 跨片段边界找 `://` 与 `@`

- **位置**：`internal/cliconf/cliconf.go:302-313`
- **现象**：它在**整行**上找第一个 `://` 与其后第一个 `@` ⇒ 两个片段之间的内容会被一起抹掉（例：`foo=http://h -x=a@b` ⇒ `foo=http://[口令已隐藏]@b`，`-x=a` 被吞）
- **方向安全**（宁可少说），只是诊断价值损失 ⇒ Minor；跟着 F4 的新扫描器改成**按片段**处理即可

### Minor 3 · `maskTail` 会把凭据片段之后的散文也抹掉

- **位置**：`internal/cliconf/cliconf.go:229`、`:237-246`
- 例：`control-secret=abc 备注说明` ⇒ `备注说明` 也被抹成 `***`
- 这一条**执行者已在修复报告 §10.7 登记**（卡片方向「宁可多抹」）⇒ **我认可，不要求改**；但请在修 F4 时**别顺手把它收窄**（收窄会重新打开泄漏口）

### 其余本轮 diff：**无新问题**

- `internal/util/redact.go` 的 `analyzeProxy` 抽取：我逐条比对了 `RedactProxy` / `HasProxyCredentials` / `RedactProxyCredentials` 三个导出函数的行为，除 X-6 那条 IPv6 分支外与旧实现**等价**；IPv6 那一支（`[::1]:8080:bob` ⇒ `***`）我核了**全部调用方** —— `internal/proxy.Redact`（`internal/proxy/normalize.go:197`）与 `internal/imgapi`（`internal/imgapi/imgapi.go:237`）**只用于显示与日志**，不用于生成可用 URL ⇒ **不破坏任何调用方**（X-6 已归档，本条只是我复核过的确认）。
- `internal/util` 仍是 **stdlib-only 叶子包**（`go list -deps ./internal/util` 只输出它自己；新代码只用了 `net/url` + `strings`）✔；`internal/cliconf → {internal/pgdsn, internal/util}` **不成环** ✔。
- `cmd/gateway/main_test.go` 的改动（唯一邮箱/设备 id、点名领用、离线镜像、端到端脱敏用例）**没有**引入新问题：断言都是「真实值不出现」/「该保留的还在」/「恰好一个」，没有恒真断言；测试全部离线（`t.TempDir()` 的真 SQLite + `httptest`）；Postgres 侧没 DSN 就 `t.Skip` ✔。

---

## 范围外的观察

- `internal/imgapi/**`、`internal/proxy/**`、`internal/pool/**` 是**别的卡在途**的改动 ⇒ 按简报要求**不计入本卡结论**。只提三条与本卡**相邻**的核对结果，供协调方放心（都**不是**发现）：
  1. `internal/proxy/file.go:59` 解析代理池文件失败时只记「第 N 行: 原因」，而 `internal/proxy/normalize.go:96-103` 的 `parseReason` 把 `url.Error` 拆开**只取内层原因** ⇒ **不会**回显含口令的原始行 ⇒ 这条路径**没有**同类泄漏口 ✔。
  2. `cmd/control/main.go:307-333`（节点密钥文件 `节点名=密钥`）的报错只说「第 N 行不是 `节点名=密钥`」，**不回显内容** ✔。
  3. `internal/control/master/config.go:56-70`（JSON 规则文件）的错误来自 `json.Decoder` 且带 `%w`（理论上 `json.UnmarshalTypeError` 可能带上出错字段的值）⇒ 但该文件是**规则**不是凭据文件（凭据在上面第 2 条那个密钥文件里）⇒ 风险低，**登记为观察**，不必在本卡处理。
- `internal/proxy/normalize.go` 里另有一份「代理长什么样」的知识 —— 它是**规范化**（要真的解析出 host/port/user/pass）而不是**脱敏**，与 `internal/util.analyzeProxy` 用途不同 ⇒ **不**算「抄两份迟早漂」那类问题，不作为发现。

---

## 结论

**修复轮 1/5 仍有发现未修 ⇒ 本轮不通过（Needs fixes）。**

**未修的发现（1 条）**

- **F4（Important）—— 等号两侧有空格（或根本没有 `=`）时，节点注册密钥 / 代理口令 / 粘性网关口令**原样**进错误文本 ⇒ 进 stderr ⇒ 进日志/告警/工单；并且这是**本轮 diff 引入的回归**（上一版 `122c9f4` 是抹掉的）⇒ **必须在本轮修掉，不许挂账**。修法方向见「F4 第 4 节」（根因：把片段识别改成「键 + 可选空白 + `=` + 可选空白 + 值」的一整段；兜底：规则 A 不依赖 `=` + 复用 `maskTail`；规则 B 跟着新扫描器一起生效；配 6 条正向 + 3 条反向回归用例 + 1 条变异自证）。

**已修并复核通过的**

| 编号 | 裁决 | 复核方式 |
|---|---|---|
| F1 | **ADDRESSED** | 代码审查级推理（候选 allow 列表 + `id IN (...)` + `UPDATE … WHERE status='fresh'` + `RowsAffected==1` + TTL 5min ⇒ 与表状态无关）+ 离线镜像有牙；硬判据 ② 仍待 P5-3-V 在真 Postgres 上验 |
| F2 | **ADDRESSED** | 真实代码实测：URL 形态与 keyword/value 形态的口令都不出现，行号与诊断价值都在 |
| F3 | **PARTIALLY ADDRESSED** | 点名的三种形态都修好、方向三条都照做；未闭合的带空格形态归到 F4 |
| F3' 缺口 1 | **ADDRESSED** | 全行扫描 + 只切键值之间那一个 `=`（实测 base64 `==` 不受影响）；但其实现方式引入了上面的回归 |
| F3' 缺口 2 | **ADDRESSED** | 规则 A（10 个词、无具体开关名）+ 规则 B（判定在 `internal/util`、不拿 `RedactProxy` 返回值当判据）；`credential=`/`auth=`/`proxy-passphrase=` 都已抹、无凭据的没误抹 |
| F3' 缺口 3 | **ADDRESSED** | 修复报告 §10.7 三档清单齐全；报告声称的探针输出我逐条复跑一致 |

**另有两处 Minor 建议随 F4 一并处理**（不单独开轮）：片段切分把裸值误当 key=value（导致 `sslmode=disable` 被误抹）；`redactUserinfo` 跨片段边界。

**修完 F4 后的验收清单**：① 补齐上面列的 6 条正向 + 3 条反向回归用例（每个用例一个文件）；② 加 1 条变异（扫描器改回「只认 token 内含 `=`」⇒ 6 条红）；③ 复查 F2/F3/F3' 现有用例**不许变红**；④ `go build ./... && go vet ./... && go test ./... -count=1` 全绿。
