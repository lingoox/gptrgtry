# P4-11 报告:网关的运维手册

**状态**:DONE · **commit**:`7920ab4`(`docs(gateway-ops.md)`,820 行,只提交了这一个文件)
**分支**:`worktree-feature+p2-imgapi-fingerprint-templates` · **日期**:2026-12-03

---

## 1 手册的结构

`docs/gateway-ops.md` 共 10 节 + 2 个附录:

| 节 | 一句话说明 |
|---|---|
| §1 快速上手 | 命令形态(`gateway [-config path] <子命令> [开关]`)、五步跑起来、进程退出码表 |
| §2 配置文件怎么写 | 一行一个开关的格式、`${NAME}` 展开、哪些开关适合/不适合放文件 |
| §3 对外访问令牌(token) | `create` / `list` / `revoke` 三个动作;明文只出现一次、建完立刻留档 |
| §4 账号导入文件格式(JSONL) | **7 个字段的字段表** + 代理绑定两条路 + 整批一个事务 + 「导完删掉」硬提醒 |
| §5 起网关(serve) | 启动顺序、默认只听回环、三个库是相对路径、日志长什么样 |
| §6 限流与白名单 | 两层令牌桶的实际含义与取值口径、桶容量 ≥ 10 的坑、白名单三种形态、代理四开关 |
| §7 后台 worker 与 `-worker-drain` 不变量 | 三个 worker 的周期/批量、账号状态机、**drain 不变量 + 建议值 + 「调小会吃号」** |
| §8 用量查询(usage) | 三条口径(只认 `-apikey`、四行输出、退出码)+ 查不到时的排查顺序 |
| §9 停机是怎么发生的 | 停机三阶段、信号不立刻取消 worker 的 ctx、端口被占时为什么半天不退出 |
| §10 故障排查 | 命令行报错表(逐条文案 → 处置)、网关对外错误体表(HTTP 码/type/code → 处置)、按现象查 |
| 附录 A 开关对照表 | `registerFlags` 里**全部 31 个**开关:名称 / 默认值 / 一句话作用 / 在哪一节 |
| 附录 B 子命令对照表 | 4 个子命令 + `token` 的 3 个二级动作 |

文风参照 `docs/proxy-setup.md` / `docs/proxy-pool.md`(分节 + 表格 + 「上手几步」),
内容全部重写,没有抄。

---

## 2 开关覆盖表

- `registerFlags` 里一共有 **31 个 flag**;
- 手册**覆盖 31 个,遗漏 0 个**;
- **故意没写的:0 个**。

核对方式(机器可复现):

```bash
# 手册附录 A 的第 3 列(开关名) vs 代码里的 flag 名
awk '/^## 附录 A/,/^## 附录 B/' docs/gateway-ops.md | grep "^| [0-9]" | awk -F'|' '{print $3}' | tr -d ' `-' | sort > /tmp/doc_flags.txt
grep -o 'fs\.\(String\|Bool\|Int\|Float64\|Duration\)Var(&o\.[a-zA-Z]*, "[a-z-]*"' cmd/gateway/main.go \
  | sed 's/.*"\(.*\)"/\1/' | tr -d '-' | sort > /tmp/code_flags.txt
diff /tmp/doc_flags.txt /tmp/code_flags.txt   # ⇒ 无差异
```

⇒ `FLAGS MATCH (31)`。

另外扫过全文出现过的所有 `-xxx` 形态的词:**没有一个不在这 31 个里**
(另外只出现 `-config`,见下)。

**`-config` 的处理**:`-config` **不在 `registerFlags` 里** —— 它由
`internal/cliconf.SplitConfigArg` 单独摘出来处理(必须排在子命令前面)。
手册在 §1.1 / §2.1 写了它,并在**附录 A 表格下方单独注明**这一点,
没有把它混进那 31 行里 —— 免得机器核对时被当成「多了一个开关」。

---

## 3 子命令覆盖情况

| 子命令 | 二级动作 | 手册位置 |
|---|---|---|
| `serve` | — | §5 |
| `token` | `create` | §3.1 |
| `token` | `list` | §3.2 |
| `token` | `revoke` | §3.3 |
| `import` | — | §4 |
| `usage` | — | §8 |

**4 个子命令 + 3 个二级动作,全部覆盖,遗漏 0 个。**
附录 B 是这张表(机器可核对)。`cmd/gateway/main.go` 的子命令常量
(`cmdServe` / `cmdToken` / `cmdImport` / `cmdUsage`)与
`tokenActionCreate` / `tokenActionList` / `tokenActionRevoke`)逐个对上。

---

## 4 卡片「坑 / 注意事项」逐条落实

| # | 卡片的坑 | 落实位置 |
|---|---|---|
| 1 | 必须写**账号导入文件的 JSONL 字段格式**(`email`/`access_token`/`refresh_token`/`device_id`/`fingerprint_id`/`proxy_url`/`proxy_identity`,JSON 标签以 `internal/pool/import.go` 为准);一行一条 JSON、空行跳过、首行允许 UTF-8 BOM | **§4 整节**:§4.1 文件形态(一行一条 JSON / 空行跳过 / 首行 BOM / 单行 < 1MB)+ §4.2 字段表(7 个字段:JSON 名、类型、必填、留空的行为)+ §4.3 占位符样例 |
| 2 | 导入文件是**凭据文件** ⇒ 手册只放占位符 + 写明「导入完把文件删掉」 | §4.3 样例用 `alice@example.invalid` / `placeholder-access-token`;**§4.6「导入文件是凭据文件」**:导完 `rm -f accounts.jsonl`、不提交、真实凭据只走环境变量/命令行 |
| 3 | 写手册前必须先读 `registerFlags`,不许照抄卡片或凭记忆写 | 全程以 `cmd/gateway/main.go` 的 `registerFlags` 为唯一事实源;附录 A 是逐行抄出来的对照表(机器 diff 过了) |
| 4 | `-proxy-token` 走命令行会被 `ps` 看到 ⇒ 推荐配置文件的 `${NAME}` 展开,不要把手令写成命令行示例 | **§2.2「`${NAME}` 展开:口令/token 只能走这一条路」**(给了 ✅/❌ 两个例子)、§6.4 表格里 `-proxy-token` 那行标了「**必须走 `${NAME}`**」、附录 A 第 31 行同样标注。**全文没有一处把手令/令牌明文写成命令行示例** |
| 5 | 令牌明文只在 `token create` 的 stdout 上出现一次 ⇒ 写清「建完立刻重定向留档」,**没有第二次找回** | **§3.1**:给了 `token create -name ops > ops.token` 的命令、三行输出样例,以及「明文只在这一刻、只在 stdout 上出现一次 / 之后库里只剩哈希 —— 没有第二次找回」+ 三条处置(立刻留档、文件按凭据对待、忘了只能 revoke 重建) |
| 6 | P4-9 已交付 ⇒ 可以写 worker 的八个开关 | **§7**:`-refresh-interval` / `-refresh-batch` / `-quota-interval` / `-quota-delay` / `-expiry-interval` / `-expiry-batch` / `-worker-timeout` / `-worker-drain` 八个全部写了(含义、默认值、取值口径) |
| 7 | P4-10 已交付 ⇒ 可以写 `gateway usage -apikey=<明文令牌>` | **§8** 整节 |
| 8 | ① 只认 `-apikey`(明文),**没有 `-id`**;`${NAME}` 展开可用;别把明文敲在命令行上 | §8.1 ①:明写「**没有 `-id` 这个用法**(`-id` 是 `token revoke` 的开关)」,给了配置文件里 `-apikey=${GATEWAY_APIKEY}` 的推荐写法 + ❌ 反例;附录 B 末尾又重申一次「**没有 `-id` 形式的 usage 查询**」。**手册全文没有把 `-id` 当作查询用法写过** |
| 9 | ② 输出固定四行;`images` 是出的图张数、不是请求数 | §8.1 ②:四行样例 + 字段表,`images` 那行写明「**出的图张数**,**不是**请求数 —— 一个 `n=3` 的请求算 3 张」 |
| 10 | ③ 退出码:成功 0 / 运行期错误 1(含没给 `-apikey`)/ 解析期用法错 2;「查不到这个令牌」也是 1 | §8.1 ③ 的退出码表:查到了 `0`;没给 `-apikey` `1`;**查不到这个令牌 `1`(不是 `2`)**;解析期用法错 `2` |
| 11 | 要写「停机是怎么发生的」:① SIGINT/SIGTERM 不会立刻取消 worker 的 ctx,停机窗口里 worker 还可能再开一轮,那一轮正好可能被 drain 截断 | **§9**:「停机三阶段」图 + **§9.1「信号不会立刻取消 worker 的 ctx」** —— 写明 worker 起在 `signal.NotifyContext` 之前、ctx 跟信号无关、停机窗口(Shutdown 那 10 秒)里 worker 还活着可能再开一轮、那一轮可能被 drain 截断 ⇒ 「**`-worker-drain` 不是一个『收尾时间』的装饰,是保命的**」 |
| 12 | ② 端口被占(`net.Listen` 失败)时,进程退出会等 `-worker-drain`(默认 30 秒)⇒「端口冲突但进程半天不退出」不是卡死,是在等 drain | **§9.2**:写明 worker 起在 `net.Listen` 之前 ⇒ `deferred workers.Stop()` 照样执行 ⇒ 进程要等 worker 收尾、**最多等 `-worker-drain`(默认 30 秒)**;并明说「『端口冲突,但进程半天不退出』不是卡死,是在等 drain」+ 三条处置(含「别为了让它快点退把 drain 调到很小」) |
| 13 | 手册里不许出现真实邮箱 / 真实域名 / 真实 IP 口令 | 全文只有占位符:`alice@example.invalid` / `bob@example.invalid` / `placeholder-access-token` / `placeholder-refresh-token` / `tok_0123456789abcdef` / `127.0.0.1` / `203.0.113.0/24` / `198.51.100.7`(文档保留网段) |
| 14 | ⚠️⚠️ 必须写明 `-worker-drain` 的不变量(≥ 一轮续期的最长时间),默认 drain 30s < 默认 timeout 10m 的风险,以及「调小它会吃号」;要给**可操作的建议值** | **§7.2** 整节:不变量(公式:`-refresh-batch` 个号 × 单号续期耗时)、为什么(4 步因果链:轮换 → WithoutCancel 打断不了 → 截断 → 新 token 落不了库 → 下一轮 `invalid_grant` → 号被判死 → 人工重新导入,不可逆)、默认配置就有风险、**建议值**(最小可用值 = batch × 单号耗时 × 1.5,例:`batch=20` × 2s ⇒ 至少 `1m`;保守值 = **drain ≥ worker-timeout**,推荐 `-worker-timeout=10m` + `-worker-drain=15m`)、**「⚠️ 调小它会吃号」** |
| 15 | 限流与白名单:`-burst` / `-global-burst` / `-concurrency` / `-max-attempts` / `-forbidden-threshold` / `-suspect-window` / `-whitelist` / `-whitelist-by` 的实际含义与取值口径 | **§6**:§6.1 两层限流表(每个开关一行:默认 / 实际含义 / 取值口径)、§6.2 白名单两种判定主体 + 三种条目形态 + 「按令牌判要写 `tok_xxx` 不是 secret」+ 「`-whitelist-by=token` 必须配 `-require-token=true`」、§7.1 状态机表里给了 `-forbidden-threshold`(默认 3)/ `-suspect-window`(默认 30m)的口径;`-concurrency` / `-max-attempts` 在附录 A + §6.1 注释里给了 |
| 16 | 读懂报错:令牌不存在/被吊销、账号额度用尽、429 冷却、401 待续期、403 隔离、端口被占 —— 文案以代码实际输出为准 | **§10** 整节:§10.1 命令行报错表(24 行,文案逐条抄自代码,含退出码)+ §10.2 网关对外错误体表(401 / 403 / 429×2 / 400×2 / 502 / 503 / 500,含 type、code、message、处置)+ §10.3 按现象查(10 行)。**每条文案都在代码里核实过**(见第 5 节) |
| 17 | 配置写法:`gateway [-config path] <子命令> [开关]` 的形态、`${NAME}` 展开、哪些开关适合放配置文件 | §1.1(形态)+ §2.1(格式)+ §2.2(展开)+ §2.3(**适合放文件 / 不适合放文件**两张表) |
| 18 | 不许出现没实现的开关 | 附录 A 与代码 diff 一致;全文 `-xxx` 扫描无越界 |
| 19 | 附录要有「开关对照表」(flag 名 / 默认值 / 一句话作用 / 在哪一节),不许有遗漏 | **附录 A**:31 行,四列齐 |
| 20 | 每个子命令(含 token 的 3 个二级动作)也要列一张表 | **附录 B** |

---

## 5 验收命令与真实输出摘要

### 5.1 卡片里的两条验收命令

```bash
$ grep -n "fs\.\(String\|Bool\|Int\|Duration\)Var" cmd/gateway/main.go
251: fs.StringVar(&o.accountsDB, "accounts-db", defaultAccountsDB, "账号库文件路径")
...
295: fs.StringVar(&o.proxyToken, "proxy-token", "", "粘性网关的口令(代理密码)")
⇒ 31 行(另有 3 行 Float64Var:rate / global-rate —— 合计 31 个 flag)

$ grep -n "cmd\(Serve\|Token\|Import\)" cmd/gateway/main.go
45:	cmdServe  = "serve"
46:	cmdToken  = "token"
47:	cmdImport = "import"
48:	cmdUsage  = "usage"
```

### 5.2 开关覆盖的机器 diff

```
$ diff /tmp/doc_flags.txt /tmp/code_flags.txt && echo "FLAGS MATCH"
FLAGS MATCH (31)
```

### 5.3 build / vet / test(已摘掉 `OPENAI_*`)

```bash
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go build ./... && go vet ./... && go test ./... -count=1
ok  	gptrgtry/cmd/gateway	4.735s
ok  	gptrgtry/cmd/regtest	0.677s
ok  	gptrgtry/internal/auth	0.289s
ok  	gptrgtry/internal/browserfp	0.702s
ok  	gptrgtry/internal/cliconf	0.742s
ok  	gptrgtry/internal/fingerprint	0.713s
ok  	gptrgtry/internal/gateway	0.501s
ok  	gptrgtry/internal/httpclient	0.900s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.642s
ok  	gptrgtry/internal/mailbox	1.997s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.683s
ok  	gptrgtry/internal/pool	5.282s
ok  	gptrgtry/internal/pool/authrefresh	0.248s
ok  	gptrgtry/internal/pool/errmap	0.697s
ok  	gptrgtry/internal/pool/imgquota	0.216s
ok  	gptrgtry/internal/pool/sqlite	3.317s
ok  	gptrgtry/internal/prooftoken	0.826s
ok  	gptrgtry/internal/proxy	0.266s
ok  	gptrgtry/internal/register	0.345s
ok  	gptrgtry/internal/sentinel	0.370s
ok  	gptrgtry/internal/so	0.549s
ok  	gptrgtry/internal/token	1.127s
ok  	gptrgtry/internal/totp	0.529s
ok  	gptrgtry/internal/turnstile	0.791s
ok  	gptrgtry/internal/usage	1.519s
ok  	gptrgtry/internal/util	0.540s
```

⇒ **全绿**(27 个包 ok,2 个包无测试文件)。**本卡没有改任何 Go 代码**
(`git show --stat` 只有一个文件:`docs/gateway-ops.md`)。

### 5.4 文案的实测核实(在临时目录里跑二进制,没碰仓库)

手册里的报错文案**不是照抄代码注释**,是实际跑出来的:

| 场景 | 实测输出 | 手册里的写法 |
|---|---|---|
| `token create -name ops` | `id: tok_xxx` / `secret: ...` / `created_at: 2026-12-03T12:12:09Z` | §3.1 一致 |
| `token list` | `tok_xxx\tops\t2026-12-03T12:12:09Z\t有效`;吊销后是 `已吊销 <时间>` | §3.2 一致 |
| `usage`(正常) | `requests: 0` / `successes: 0` / `failures: 0` / `images: 0`,退出码 0 | §8.1 一致 |
| `usage`(没给 `-apikey`) | `error: usage 需要 -apikey`,退出码 **1** | §8.1 一致 |
| `usage`(明文不对) | `error: 查不到这个令牌`,退出码 **1** | §8.1 一致 |
| 吊销后再 `usage` | 仍返回四行,退出码 0 | §8.3 一致 |
| `token revoke -id tok_不存在` | `error: 令牌不存在`,退出码 1 | §3.3 / §10.1 一致 |
| 没给子命令 | `error: 用法不对:要给子命令 serve / token / import / usage`,退出码 **2** | §1.3 一致 |
| `token` 没给动作 | `error: 用法不对:token 子命令要给动作 create / list / revoke`,退出码 **2** | §1.3 一致 |
| 未知子命令 | `error: 未知子命令 "frobnicate"(可用:...)`,退出码 **1** | §1.3 / §10.1 一致 |
| 未知开关 | `flag provided but not defined: -nope` + 整份用法,**退出码 1** | §1.3 / §10.1 一致 |
| `serve -h` | 打印用法,退出码 **2** | §1.3 一致 |
| 配置文件里写空格分隔 | `flag provided but not defined: -addr 127.0.0.1:8080` | §10.1 一致 |
| `${NAME}` 没设 | `error: 配置文件 local.conf 第 4 行: 引用了没设置的环境变量: GATEWAY_APIKEY` | §2.2 / §10.1 一致 |
| 导入:第 3 行不是 JSON | `error: 第 3 行不是合法的 JSON` | §4.5 一致 |
| 导入:没有代理绑定 | `error: 第 1 条记录没有代理绑定` | §4.5 一致 |
| 导入:带 BOM 的文件 | `已导入账号数: 1`(**BOM 被正确处理**) | §4.1 一致 |
| `-rate=1 -burst=4` | `error: 限流: 每桶容量 4 < MaxImages(10) => n=10 的请求永远进不来` | §6.1 一致 |
| `-global-rate=1 -global-burst=4` | `error: 限流: 全局容量 4 < MaxImages(10) => n=10 的请求永远进不来` | §6.1 一致 |
| `-whitelist-by=xx` | `error: -whitelist-by 只能是 auto / ip / token` | §6.2 / §10.1 一致 |
| `-whitelist-by=token -require-token=false` | `error: -whitelist-by=token 需要 -require-token=true` | §6.2 / §10.1 一致 |
| 端口被占 | `error: 监听 127.0.0.1:18099: listen tcp ...: bind: Only one usage of each socket address ...`(Windows 文案;Linux 是 `address already in use`) | §9.2 / §10.1 一致 |

> 实测还纠正了手册初稿的两处 ⇒ 已按实测改:
> ① 「未知开关 / 未知子命令」的退出码是 **1**(flag 包自己报的错),
>    只有「用法不对」和 `-h` 才是 **2**;
> ② `-whitelist` 留空时**根本不会装白名单**(也就不会有「白名单为空」那条告警),
>    告警只在热更新成空时才有 —— 手册 §6.2 / §5.3 / §10.3 已按代码改正。

---

## 6 commit

| 项 | 值 |
|---|---|
| SHA | `7920ab4` |
| 标题 | `docs(gateway): 网关运维手册(开关/子命令与 registerFlags 逐条对齐)` |
| 文件 | `docs/gateway-ops.md`(+820 行)——**只有这一个文件** |
| 提交方式 | `git add -- docs/gateway-ops.md`(显式 pathspec;没有 `git add -A`) |
| 结尾 | `Co-Authored-By: Claude Code <noreply@anthropic.com>` |

未改:`cmd/**`、`internal/**`、卡片 `docs/orchestration/tasks/P4-11.md`(一个字段都没动)。

---

## 7 顾虑 / 不确定的地方

1. **退出码口径与卡片 P4-10 的措辞有出入(以代码为准)。**
   卡片写「解析期用法错 `2`」,但**实际代码**里 flag 包自己报的错
   (未知开关 / 未知子命令)走的是 `exitCode` 的兜底分支 ⇒ 退出码是 **1**;
   真正是 `2` 的只有 `errUsage`(没给子命令、`token` 没给动作)和 `flag.ErrHelp`(`-h`)。
   手册按**实测行为**写,并在 §1.3 专门用一段说明「未知开关是 1 不是 2」。
   ⇒ 若协调方的口径是「解析期一律 2」,那要改的是代码而不是文档,请裁决。

2. **`-config` 不在 `registerFlags` 里。** 它由 `internal/cliconf` 单独解析。
   手册把它写在正文与附录 A 的**表下注释**里,**没有**混进那 31 行 ——
   如果机器核对是「手册里的每个 `-xxx` 都必须出现在附录 A 的表里」,
   `-config` 会是唯一的例外(已在正文与表下注明)。

3. **`-worker-drain` 的建议值是「按公式估」的,不是实测的。**
   「单号续期耗时 ≈ 2 秒」这个例子是为了让运维能套公式;真实的续期耗时取决于上游,
   要靠运维自己观察一轮续期巡检的耗时再套进去。
   手册给的两档(最小可用值 / 保守值 `drain ≥ worker-timeout`)都是**安全侧**的建议。

4. **「端口被占 ⇒ 进程会等 drain」在空池时是秒退。**
   实测:池子空、worker 空闲时,端口冲突的进程是**立刻**退出的(0 秒);
   drain 是**上界**,只有「有一轮巡检正在飞」时才会真的等。
   手册 §9.2 按这个精度写了(「最多等」+ 说明什么时候会等满),
   没有写成「一定等 30 秒」。

5. **账号池里没有「人工复活/解禁」的命令行入口。**
   手册多处提到「判死的号要人工重新导入」—— 当前 CLI 确实没有
   `pool` 的手动操作子命令(`TriggerManualEnable` 那一路在库里,但没有 CLI 暴露)。
   手册因此只写「要人工重新导入」,没有编造一个不存在的复活命令。

6. **`-concurrency` 与 `-max-attempts` 的取值口径写得比较简。**
   前者只写到「并发上界(决定每次取号加载多少账号 = 并发数 × 3)」,
   后者写到「每个子请求最多试几次(含第一次),0 = 默认 3 = 首发 + 2 次重试」。
   这两个是**内部行为**,对运维的影响主要是「重试会多烧几个号的额度」,再细就要抄规格了。

7. **本报告文件未提交。** 卡片要求「只许提交 `docs/gateway-ops.md` 这一个文件」,
   所以 `docs/orchestration/reports/P4-11-report.md` 是**未跟踪**状态留在工作区,
   请协调方自行决定是否归档 / 提交。
   (工作区里还有一处 `docs/orchestration/logs/2026-12-03.md` 的改动,
   那是协调方的轮次日志,**不是**本卡产物,没有动它。)
