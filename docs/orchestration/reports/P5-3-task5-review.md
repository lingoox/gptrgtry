# P5-3 Task 5 评审 —— 接线：三个 DSN 开关 + 端到端

> 评审对象:base `2b352f5` → head `f02364e`(评审包 `.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/review-task5.diff`,12 个文件)
> 需求:`docs/orchestration/tasks/P5-3.md` 第 3756 行起的「Task 5 简报正文」(同源副本 `.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-5-brief.md`)
> 实现者报告:`docs/orchestration/reports/P5-3-task5-report.md`
> 评审者:任务评审者 · 日期:2026-12-04

---

### Spec Compliance

**❌ Issues found**(主体实现逐条对得上,两处需要修;一处清单越界需补简报)

**✅ 对上了的部分(逐条核对)**

| 简报要求 | 实现 | 证据 |
|---|---|---|
| §2.1 `options` 三个 DSN 字段,紧跟 `accountsDB/tokensDB/usageDB` | 一字不差,连注释块都照抄 | `cmd/gateway/main.go:107-112` |
| §2.2 `registerFlags` 三行,开关名 `-accounts-dsn/-tokens-dsn/-usage-dsn`,默认 `""` | 三个开关名、默认值、帮助文本逐字一致 | `cmd/gateway/main.go:281-283` |
| §2.3-1 留空 = 行为一字不差 | 默认值确实是 `""`,没塞 `DefaultPostgresDSN` | `cmd/gateway/main.go:281-283` |
| §2.3-2 三个独立开关 | 三个独立 `StringVar`,无共用 DSN | `cmd/gateway/main.go:281-283` |
| §3.2 三个 `open*Store` 的确切签名 | `openPoolStore(path, dsn string) (pool.Store, error)` / `openTokenStore(path, dsn string) (tokenStore, error)` / `openUsageStore(path, dsn string) (usageStore, error)` | `cmd/gateway/main.go:380` / `:403` / `:426` |
| §3.2 两个本地接口 `tokenStore` / `usageStore` 的确切定义 | 嵌入 + `Close() error`,注释一字不差 | `cmd/gateway/main.go:360-365`、`:367-373` |
| §3.2 账号库不许再包一层 | 直接返回 `pool.Store` | `cmd/gateway/main.go:380` |
| §3.3 九个调用点一处都不能漏 | 9/9 全改(`main.go:613/632/705`、`import.go:24`、`token.go:20`、`usage.go:30/36`、`import_test.go`、`usage_test.go`) | 见上 |
| §3.3 `openUsageStoreForTest` 改返回 `usageStore` | 已改;`recordUsage` 的参数类型也跟着改(简报 §3.3 的下游要求) | `cmd/gateway/usage_test.go:49-60`、`:73` |
| §4.1 双路径形状 | 三个函数形状一致,`strings.TrimSpace(dsn) != ""` 判空,Postgres 连不上**报错不退回** | `cmd/gateway/main.go:381-397`、`:404-420`、`:427-443` |
| §4.2 导入别名 `poolpostgres` | 已用别名;`token`/`usage` 没有另起别名、没有建子包 | `cmd/gateway/main.go:100` |
| §4.3 DSN 不进错误文本(实现侧) | 三个 `fmt.Errorf` 只带库名 + `%w`,**没有**把 `dsn` 拼进去 | `cmd/gateway/main.go:385`、`:408`、`:431` |
| §4.3 不许绕过 `pgdsn.Scrub` | 没绕过:上游三个 `Open*` 自己 Scrub | `internal/pool/postgres/postgres.go:194`、`internal/token/postgres.go:102`、`internal/usage/postgres.go:96` |
| §5 本轮**不做**的清单 | M675 一个字没动(TTL 取值/认领方式/`ClaimForMaintenance*` 签名原样);无文档改动;`internal/pool/postgres/**`、`internal/token/**`、`internal/usage/**`、`internal/pgdsn/**`、`internal/pool/store.go`、`internal/pool/sqlite/**`、`cmd/control/**`、`internal/gateway/**` 均未出现在 diff 里 | diff 文件清单 |
| §6.1 T53.22 | 类型断言 + 三库各自「写进去再读回来」(邮箱/status、令牌 id、requests/images) | `cmd/gateway/main_test.go:1359-1444` |
| §6.2 T53.23 ① | 三个库各一遍,断「有错」+「返回的实现是 nil」,不断错误文案 | `cmd/gateway/main_test.go:1447-1487` |
| §6.2 T53.23 ② | `GOPTRGTRY_TEST_PG_DSN` 没设 ⇒ `t.Skip`,与 Task 3/4 同一判据;设了 ⇒ 类型断言 + 真插真读 | `cmd/gateway/main_test.go:1489`;判据在 `:1343`(`pgDSNOrSkip`)、`:1338`(`badDSN`) |
| §6.3 T53.24 | 三个库各一遍:口令一个字都不许出现 + DSN 原文一个字都不许出现 + 原始信息不许被抹光(要含「账号库/令牌库/用量库」);**且**日志段走真进程入口 `exitCode` | `cmd/gateway/main_test.go:1550-1647` |
| §6.4 T53.25 | 两个独立 `poolpostgres.Open`、两个 Scheduler、一个 `fresh` 号、`close(start)` 做同步点(无 `time.Sleep`)、断言「恰好一个」 | `cmd/gateway/main_test.go:1649-1726` |
| §6.5 T53.36 | 只断「认领」在、「候选」不在,不逐字断整行 | `cmd/gateway/main_test.go:1728-1750` |
| §6.6 T53.35 | 假 Store 只覆写 `ReleaseMaintenance`、快照 ctx 形状、场景 A/B 都在 | `internal/pool/maintenance_test.go:1038-1230`(快照类型 `:1054-1082`、断言 `:1144-1165`) |
| §7 M672 改法形状 | `context.WithTimeout(context.WithoutCancel(ctx), releaseWriteTimeout)` + `defer cancel()`;**批量路径 `releaseClaims` 也在内部加上限**(两处都改);那句已经不准的旧注释改成了说得对的话 | `internal/pool/refresh.go:425-433`、`:445-460`;`internal/pool/expiry.go:283-291`、`:303-317` |
| §8 M676 改法形状 | 两行日志都改成「认领 %d」 | `cmd/gateway/worker.go:283`、`:314` |
| §9 六条变异 | 报告 §6 逐条给了锚点原文、命中数=1、改法、红色用例 + 失败输出行、还原 sha1;另补 P53-M33b/M34b 证明到期侧也有牙 | `docs/orchestration/reports/P5-3-task5-report.md:398-509` |
| §10 验收命令 / gofmt / 改动边界 | 我独立复核:`git show :<file> | gofmt -d` 12 个文件**全空**;`git diff --name-only 2b352f5 f02364e` = 12 个本卡文件 + 协调方的 `docs/orchestration/logs/2026-12-04.md`(`46689d6`,非本卡);两个本卡提交都带 `Co-Authored-By` 且文件清单干净(未夹带) | 已复核 |
| §14 报告契约 10 项 | 1~10 项齐备(含「哪些代码行在真实 PG 上从未运行过」逐条 SQL 清单) | 报告全文 |

**❌ 越界 / 需修的两处**(详见 Issues)

1. **多改了一个文件**:`cmd/gateway/worker_test.go`(简报 §1 的「只许改这些文件」清单里没有它)。
2. **少了一层隔离**:T53.23 ② / T53.25 直接在共享的 Postgres 上写固定邮箱、且不清表 ⇒ 一旦有 Postgres,这两条**必然假红**(Issues #1)。
3. **凭据卫生有一个未覆盖的口子**:配置文件路径下 `internal/cliconf` 会把整行原文回显进错误文本 ⇒ DSN 口令可进 stderr/日志(Issues #2)。

**⚠️ Cannot verify from diff**

- **Postgres 那一半在本机一次都没跑过**(T53.23 ② / T53.25 都是 SKIP):「DSN 非空 ⇒ 真的是 Postgres 实现」「两个调度器共用一个 PG ⇒ 同一个号不会被两个节点同时领走」这两条至今**没有任何一次真实运行**。协调方该做的:在一台有 Postgres 的机器上设 `GOPTRGTRY_TEST_PG_DSN` 跑 `go test ./cmd/gateway/ -run 'TestOpenStoresUsePostgresWhenDSNSet|TestTwoSchedulersShareOnePostgresAccount' -count=1`(**注意:按 Issues #1 的结论,这两条今天在有 Postgres 的机器上会红,得先修**)。这是 M690 / 人工卡 P5-3-V 的缺口,本任务没解决、也没义务解决。
- **跨节点原子领用的真实并发语义**:`internal/pool/postgres` 侧靠「事务内 `UPDATE … WHERE id=$n AND status='fresh'` + `RowsAffected==1`」而不是 `FOR UPDATE/SKIP LOCKED`(实现者自陈,报告 §7.1 末尾)。这段属于 Task 3 的产物,本 diff 改不到 ⇒ 协调方该在 P5-3-V 上人工验。
- **变异自证的原始证据**(sha1、命中数、临时目录纪律):diff 里看不到,只能采信报告 §6 的逐条记录。
- **`internal/cliconf` 的 `${VAR}` 展开与新开关在配置文件里的端到端**:机制本身是通用的(`internal/cliconf/cliconf.go:85-110`,逐行拼成 `-flag=value` 再喂 flag 包)⇒ 无需额外适配这点我核过;但「配置文件里放 DSN 后端到端跑一遍」本轮没有用例覆盖。

---

### Strengths

- **接线本身零自由度偏差**:三个开关的名字/默认值/帮助文本、三个函数签名、两个本地接口的定义、九个调用点 —— 全部逐字对上简报(§2~§4),没有自作主张的抽象、没有多余的一层包装。
- **双路径的语义是对的**:Postgres 分支**连不上就报错、不悄悄退回 SQLite**(`cmd/gateway/main.go:381-388`),这正是跨节点保证的生死线;空 DSN 的判据用 `strings.TrimSpace(dsn) != ""` 而不是 `dsn != ""`,避免了拿一个垃圾 DSN 去连库。
- **凭据卫生在实现侧是干净的**:三个 `fmt.Errorf` 只带库名 + `%w`,**一处都没有把 `dsn` 拼进消息**(`cmd/gateway/main.go:385/408/431`);我另外核了上游三个 `Open*` 确实都走 `pgdsn.Scrub`(`internal/pool/postgres/postgres.go:194`、`internal/token/postgres.go:102`、`internal/usage/postgres.go:96`)⇒ 实现者的注释不是空话。
- **T53.24 有真牙,而且自己发现了自己的假牙**:第一版日志段只调 `run()`(它把错误**返回**给调用方,一个字都不写 stderr)⇒ 那条检查恒真;实现者自查发现后改走 `exitCode` 真进程入口并**单独补了一个提交**(`f02364e`)而不是 `--amend`。报告 §6.3 的变异证据显示日志段确实能红(`main_test.go:1634`)⇒ 这条断言不是摆设。我复核跑过:**PASS**。
- **T53.35 避开了一个真正的假红陷阱**:归还路径上是 `defer cancel()` ⇒ 函数一返回派生 ctx 就被取消 ⇒ 事后看 ctx 永远是「已取消」⇒ 场景 A 会永远红。实现者改成**在写库那一刻快照 ctx 形状**(`err`/`hasDeadline`/`left`,`internal/pool/maintenance_test.go:1054-1082`)⇒ 这个坑很隐蔽,避开了说明对 ctx 语义是真的懂。
- **M672 两处同口径、且没动既有注释**:续期(`internal/pool/refresh.go:429`)与到期(`internal/pool/expiry.go:287`)共用同一个 `releaseWriteTimeout` 常量(`internal/pool/refresh.go:390`),批量路径也在**内部**补上限而不是改调用点,简报点名要改的那句「不许再动它」的旧注释也改成了说得对的话。
- **M676 只换词、不动格式**,并且在两处补了「为什么是『认领』」的注释(`cmd/gateway/worker.go:274-275`、`:307`)—— 口径变了但可解释,正是看板能读对的前提。
- **测试替身是真替身**:T53.35 用的是**假 Store**(内嵌 `pool.Store`、只覆写 `ReleaseMaintenance`)而不是真数据库;T53.25 用 `close(start)` 这个 channel 做同步点、没有 `time.Sleep`;T53.22 不只断言类型、三个库都**写进去再读回来**。
- **改动边界干净**:本卡两个提交只碰 12 个文件,协调方的 `docs/orchestration/logs/2026-12-04.md` 没被夹带;提交信息带 `Co-Authored-By`;12 个文件 `gofmt` 干净(我独立复核过)。
- **报告如实**:M690(Postgres 那半没跑)、并发提交事故(`git reset --soft` 顶掉协调方的 `46689d6` 后立即恢复)、自查发现的假牙,都主动写进了报告,没有含糊。

---

### Issues

#### Critical (Must Fix)

无。

#### Important (Should Fix)

**#1 T53.23 ② 与 T53.25 不隔离 Postgres 的表状态 ⇒ 一旦有 Postgres,这两条必然假红**
`cmd/gateway/main_test.go:1503-1504`(T53.23 ② 插 `t5323@example.invalid`,`Status: pool.StatusFresh`,**不清表**)、`cmd/gateway/main_test.go:1664-1665`(T53.25 插 `t5325@example.invalid`,同样不清表)、断言在 `cmd/gateway/main_test.go:1715-1719`。

- **为什么错**:
  1. `pickCandidates` 在没有候选源时列出**全库**的 `fresh` 账号(`internal/pool/lease.go:176-193`)⇒ T53.25 的前提是「全库只有一个 fresh 号」,而这个前提不成立。
  2. T53.23 ② 在**同一次测试运行里**先跑(同文件、行号更小)并留下一个 `fresh` 号 ⇒ T53.25 看到**两个** fresh 号 ⇒ 两个调度器各领走**不同**的号(第二个会在第一个号上撞 `UPDATE … WHERE status='fresh'` 守卫失败后顺次试下一个)⇒ `acquired == 2` ⇒ `cmd/gateway/main_test.go:1715` 报「拿到租约的调度器数 = 2,想要 1」⇒ **确定性假红**。
  3. Postgres 是**持久**的:第二次跑整套测试时,T53.23 ② 的 `accounts.email` 有 `UNIQUE` 约束(`internal/pool/postgres/postgres.go` 的 schema)⇒ 插同一个邮箱直接冲突 ⇒ `cmd/gateway/main_test.go:1503` 报 fatal ⇒ **第二条假红**。
- **为什么重要**:T53.25 是**整张卡唯一一条验证「两个节点不会同时领走同一个号」**的用例 —— 也就是 Task 5 存在的理由。它今天在有 Postgres 的机器上必然红,而本机没有 Postgres ⇒ 它**从来没被跑过** ⇒ 这颗雷会留给人工卡 P5-3-V。而且失败信息会指向「跨节点保证破了」,极易误导排查方向。
- **仓库既有惯例就是对的、这次没照做**:`internal/pool/postgres/postgres_test.go:44-51` 明确写着「每个用例必须看到干净的表……残留的行会让后面的用例撞 email/device_id 的唯一约束(假红),或者让『只该回收一条』这类断言变成假绿」⇒ 用 `TRUNCATE TABLE accounts RESTART IDENTITY`。
- **怎么改**(二选一,推荐前者):
  - **推荐**:把 T53.25 的断言从「全局恰好一个 fresh 号」改成**只考这一个号** —— 给两个调度器都传 `restrict`:`sch.Acquire(ctx, []int64{accID})`(`internal/pool/lease.go:167-193` 的 `allow` 逻辑就是为这个准备的)。这样无论库里有多少残留号,「两个节点抢同一个号」这件事被**精确**地测到了,而且断言还能加强成「两个租约的 Account.ID 相同 ⇒ 破」。简报 §6.4 写的是 `Acquire(ctx, nil)`,但那条写法的可测性前提在共享库上不成立 ⇒ **简报该改,实现也该改**。
  - 或者:在用例开头把 `accounts` 表 `TRUNCATE`(需要 `cmd/gateway` 侧能拿到 `pgx` 连接来执行,`go.mod` 里已有 `github.com/jackc/pgx/v5`),或把邮箱改成每次运行唯一(`fmt.Sprintf("t5325-%d@example.invalid", time.Now().UnixNano())`)。
  - T53.23 ② 同理:邮箱必须每次运行唯一(或先 TRUNCATE),否则第二次跑必红。

**#2 配置文件路径下,DSN 口令仍可能进错误文本 ⇒ 报告 §11「已由 T53.24 钉住」是**过头**的**
`internal/cliconf/cliconf.go:100`:
```go
return nil, fmt.Errorf("配置文件 %s 第 %d 行不是开关(要以 - 开头): %q", path, lineNo, line)
```
- **为什么错**:配置文件的格式要求每行以 `-` 开头(`internal/cliconf/cliconf.go:97-101`)。运维把 DSN 写进配置文件时若漏了 `-`(例如写 `accounts-dsn=postgres://u:口令@…`),这一行会被**原样 `%q` 回显**进错误文本;该错误一路走到 `cmd/gateway/main.go:196-198` 的 `fmt.Fprintln(stderr, "error:", err)` ⇒ **口令进 stderr ⇒ 进日志/告警/工单**。这与全局约束「DSN 里的口令也不许进错误文本」直接冲突。
- **为什么重要**:Task 5 正是**第一次**把「按设计就带口令」的凭据引到配置文件这条面上;简报 §2.3.3 还明确鼓励「口令可以用 `${PGPASSWORD}` 从环境变量取」⇒ 配置文件就是 DSN 的主战场。而本任务报告 §11 结尾写「DSN 一个字都不许进日志 / 错误文本 / metrics —— **已由 T53.24 钉住**」—— T53.24 只钉住了「开关传进来 → 开库失败」这一条路径,配置文件这条路径没覆盖 ⇒ **这句话是过头声明**,不该拿它当「凭据卫生已闭合」的依据。
- **怎么改**:两个方向,任选(或都做):
  1. `internal/cliconf/cliconf.go:100` 不要回显整行原文 —— 只回显行号 + 「看起来像什么」,或把回显内容按 `pgdsn.Passwords` 脱敏后再打(注意:`internal/cliconf` 现在不依赖 `internal/pgdsn`,引一个新依赖要协调方拍板)。
  2. 在 `cmd/gateway` 这一层把「配置解析失败」的错误**统一再脱敏一遍**(用 `pgdsn.Scrub` 把三个 DSN 的原文与口令从错误文本里抹掉)—— 这样任何配置文件解析错误都过一遍保险,不用逐个改 cliconf 的错误文案。
  - ⚠️ `internal/cliconf` **不在** Task 5 简报 §1 的「只许改这些文件」里,也不在「不许改」清单里 ⇒ 严格说属于清单外 ⇒ **要么协调方给本卡开这个口子,要么另开一张卡**;但「不得让口令进错误文本」是本卡的全局约束,不能因为清单没列就不管。
  - 补一条用例(离线可跑):写一个临时配置文件,内容是一行不带 `-` 的 `accounts-dsn=postgres://u:placeholder-secret-pw@…` ⇒ 调 `exitCode([]string{"-config", path, "serve"}, &buf)` ⇒ 断言 buf 里没有 `placeholder-secret-pw`。

#### Minor (Nice to Have)

**#3 `cmd/gateway/worker_test.go` 越过了简报 §1 的清单 —— 改动本身是正确且最小的,但简报该补**
`cmd/gateway/worker_test.go:651`(`const marker = "续期巡检: 认领 "`),另有两处注释措辞 `:590`、`:622`、`:644-649`。
- **判断:这个改动是正确且最小的** —— `firstRefreshCandidates` 把日志文案当**定位标记**用,`cmd/gateway/worker.go:283` 一改文案,它就永远找不到那条报告 ⇒ 既有的 `TestWorkerRespectsRefreshBatchLimit` 会因 3 秒超时而红。不改就是「让既有测试红」,改这一行标记是唯一最小解。断言逻辑(抠出数字、比对 == 2)一个字没动 ⇒ **没有削弱既有断言的强度**。
- **为什么不越界**:简报 §1 的清单是「只许改这些文件」,但 `worker_test.go` 既不在清单里、也不在「不许改」清单里 ⇒ 属于**清单遗漏**,不是「不许改却改了」。
- **要协调方做的**:把 `cmd/gateway/worker_test.go` 补进简报 §1 的测试清单,并注明「只许改 M676 直接导致的日志标记与注释措辞」⇒ 否则下一位执行者会撞同一个坑。**不必退回本次改动。**

**#4 实现者自陈的「断言放宽」全部是简报要求的,只有一处会掩盖真实缺陷 —— 可接受**
报告 §10 顾虑 1 的表格逐条核对:T53.24 不断言具体措辞(简报 §6.3 明文要求)、T53.23 ① 不断言连不上文案(简报 §6.2 明文要求)、T53.22 不断言文件路径形式(§6.1 明文要求)、T53.36 只断两个词(§6.5 明文要求)—— **都是简报自己规定的**。
- 唯一有掩盖能力的是 T53.35 场景 B 的 `left <= 15*time.Second`(`internal/pool/maintenance_test.go:1158`):把上限从 10 秒改成 12 秒这条变异打不红。**但简报 §6.6 本来就写「别写死太紧:> 0 且 <= 15s」** ⇒ 合规,且这条用例要抓的是「**有没有上限**」而不是「精确等于 10 秒」⇒ 判断:取舍正确,不构成缺陷。**若要更硬**,可以在 `releaseWriteTimeout` 上加一条纯离线断言(常量就是 10 秒),但那是「测常量」不是「测行为」,收益有限。

**#5 DSN 只在判空时 `TrimSpace`,传给驱动的是原始串**
`cmd/gateway/main.go:381/404/427` 用 `strings.TrimSpace(dsn) != ""` 判空,但 `poolpostgres.Open(dsn)` / `token.OpenPostgres(dsn)` / `usage.OpenPostgres(dsn)` 拿到的是**未裁剪**的原始串 ⇒ 一个前后带空格的 DSN 会被驱动拒掉(报错文本里会带这串 DSN,不过 `pgdsn.Scrub` 会把它抹掉,`internal/pgdsn/pgdsn.go:33-57`)。**简报 §4.3 就是这么规定的** ⇒ 合规;只是提一句:要么把裁剪后的串传下去,要么在帮助文本里写明「不要带前后空格」。

**#6 局部变量名遮蔽了同名的包级接口类型**
`cmd/gateway/main.go:632`(`tokenStore, err := openTokenStore(...)`)与 `cmd/gateway/main.go:705`(`usageStore, err := openUsageStore(...)`)、`cmd/gateway/usage.go:30/36` —— 变量名与 `cmd/gateway/main.go:360/368` 声明的**接口类型同名**,函数后半段再想引用该类型就会编译不过。合法但读起来容易迷路。建议变量改名(`tokenSt` / `usageSt`,与新测试里的写法一致)。

**#7 批量归还循环里 `ctx` 被遮蔽**
`internal/pool/refresh.go:449`、`internal/pool/expiry.go:307`:`ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseWriteTimeout)` 在循环体里用 `:=` 新声明了 `ctx`。
- **语义是对的**(Go 的 `:=` 作用域从声明处开始 ⇒ 右值的 `ctx` 取的是**外层**参数 ⇒ 每一条都从同一个父 ctx 派生 10 秒窗口,不是从上一条派生)⇒ 我专门核过,不是 bug。
- 但同名遮蔽让人一眼看不出「RHS 拿的是外层 ctx」⇒ 建议改成 `rctx, cancel := ...`,一眼可读。

**#8 新增的假 Store 与既有假 Store 高度重复**
`internal/pool/maintenance_test.go:1111`(`cancelOnGuardStore`)与既有的 `internal/pool/maintenance_test.go:952`(`cancelOnGuardedStatusStore`):`WithTx` 包一层事务绑定 Store 的逻辑**几乎逐字相同**(`:1117` vs `:968`),`SetStatusGuarded` 的函数体**完全相同**(`:1127` vs `:975`)。差异只有「额外把 ReleaseMaintenance 的 ctx 记下来」这一点。
- 由于简报要求 `maintenance_test.go`「只许加不许改既有用例」,新增类型是合理的妥协(不碰既有类型)⇒ 只算**轻微重复**,不算「逐字复制的逻辑块」级别的损害。
- 更省的做法:把「在 SetStatusGuarded 里取消」这个行为并进 `releaseSpyStore`(`maintenance_test.go:1097`),只留**一个**假 Store 类型,`cancelOnGuardStore` 就没必要存在。

**#9 T53.24 的 `open` 闭包丢弃了句柄**
`cmd/gateway/main_test.go:1561/1566/1571`:`open: func() error { _, err := openPoolStore(ts.accounts, badDSN); return err }` —— 一旦将来回归成「开库成功」,句柄不会被 Close(不过同一处 `err == nil` 会先 `t.Fatalf`,所以没有实际泄漏)⇒ 只是不严谨,无实际影响。

---

### Assessment

**Task quality:** Needs fixes

**Reasoning:** 接线主体(三个开关、三个签名、两个本地接口、九个调用点、双路径、M672、M676)逐字对得上简报,凭据卫生在实现侧也是干净的,T53.24/T53.35 两条用例都有真牙(实现者还自己抓出了 T53.24 的假牙并单独补提交);但**两个 Postgres 用例没有隔离表状态**(#1)⇒ 一旦有 Postgres,T53.25 会**确定性假红**、T53.23 ② 第二次跑必红,而这正是人工卡 P5-3-V 要验的那条「两个节点不会同时领走同一个号」;另外**配置文件路径上的口令回显**(#2)让「DSN 不许进错误文本」这条全局约束没有被真正闭合,报告 §11 那句「已由 T53.24 钉住」说过头了。两条都修完即可放行;#3 只需协调方补简报清单。
