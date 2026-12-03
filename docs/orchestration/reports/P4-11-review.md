# P4-11 评审报告:网关的运维手册

**评审对象**:`docs/gateway-ops.md`(commit `7920ab4`,820 行,新建)
**评审人**:代码评审者(只读;除本报告外未改动任何文件)
**日期**:2026-12-03
**评审方式**:把手册里的每一条事实断言拿回代码里核对(纯文档卡 ⇒ 不要求变异自证)。

---

## 一、规格符合性

### 结论:**✅ 符合**

逐条对照 `docs/orchestration/tasks/P4-11.md`:

| 卡片的约束 | 落实情况 | 手册位置 |
|---|---|---|
| **目标**:写配置、建令牌、导账号、调限流与白名单、读懂报错 | 五件事都有专节 | §2 / §3 / §4 / §6 / §10 |
| **结果**:`docs/gateway-ops.md` 落盘,每个命令与开关都对得上真实 flag | 落盘;开关 31/31 机器核对无差异(附录 A) | 全文 |
| **交付物**:只有 `docs/gateway-ops.md` | `git show --stat 7920ab4` = **1 file changed, 820 insertions(+),只有 `docs/gateway-ops.md`** ⇒ 纯文档卡约束满足 | — |
| **验收 1**:每个开关都能在 `registerFlags` 里找到同名 flag | 31/31 逐个 diff 一致(见第四节命令 1) | 附录 A |
| **验收 2**:每条命令都能在子命令表里找到 | `serve` / `token create|list|revoke` / `import` / `usage` = `cmdServe`/`cmdToken`/`cmdImport`/`cmdUsage` + `tokenActionCreate|List|Revoke`,逐个对上 | 附录 B |
| **坑 1**:必须写导入文件的 JSONL 字段格式(7 字段 / 一行一条 / 空行跳过 / 首行 BOM) | §4.1 写形态、§4.2 写 7 字段表(字段名与 `ImportRecord` 的 JSON 标签逐字一致)、§4.3 占位符样例 | §4 |
| **坑 2**:导入文件是凭据文件 ⇒ 只放占位符 + 写明「导完删掉」 | §4.3 只用 `alice@example.invalid` / `placeholder-access-token`;§4.6 明写「导入完把文件删掉」+「不要提交进 git」 | §4.3 / §4.6 |
| **坑 3**:不许照抄卡片 / 凭记忆写开关 | 附录 A 与 `registerFlags` 机器 diff 一致;全文 `-xxx` 形态扫描无越界 | 附录 A |
| **坑 4**:`-proxy-token` 走命令行会被 `ps` 看到 ⇒ 推荐 `${NAME}` 展开 | §2.2 给 ✅/❌ 两个例子;§6.4 与附录 A 标注「必须走 `${NAME}`」;全文无手令明文的命令行示例 | §2.2 / §6.4 / 附录 A |
| **坑 5**:令牌明文只出现一次 ⇒ 建完立刻重定向留档 | §3.1 给出 `token create -name ops > ops.token` + 「明文只在这一刻、只在 stdout 上出现一次 / 之后库里只剩哈希 —— 没有第二次找回」 | §3.1 |
| **坑 6**:可以写 worker 的八个开关 | 八个(`-refresh-*` / `-quota-*` / `-expiry-*` / `-worker-timeout` / `-worker-drain`)全部写了含义与默认值 | §7 / 附录 A 16–23 行 |
| **坑 7**:可以写 `gateway usage -apikey=<明文令牌>` | §8 整节 | §8 |
| **坑 8 ①**:只认 `-apikey`、**没有** `-id`、`${NAME}` 可用、别把明文敲命令行 | §8.1 ① 明写「没有 `-id` 这个用法」+ ✅/❌ 两个例子;附录 B 末尾重申 | §8.1 ① / 附录 B |
| **坑 8 ②**:输出固定四行,`images` 是张数不是请求数 | §8.1 ② 四行样例 + 字段表,`images` 那行写明「一个 `n=3` 的请求算 3 张」 | §8.1 ② |
| **坑 8 ③**:退出码 0 / 1(含没给 `-apikey`、查不到令牌也是 1)/ 2 | §8.1 ③ 退出码表逐行对上(实测复核) | §8.1 ③ / §1.3 |
| **坑 9**:必须写「停机是怎么发生的」① 信号不立刻取消 worker 的 ctx ② 端口被占时进程会等 `-worker-drain` | §9.1 + §9.2,两条都在**故障排查**语境下写明 | §9.1 / §9.2 |
| **坑 10**:不许出现真实邮箱 / 域名 / IP 口令 | 全文只有 `alice@example.invalid` / `bob@example.invalid` / `placeholder-*` / `127.0.0.1` / `0.0.0.0` / `203.0.113.0/24` / `198.51.100.7`(均为文档保留网段)/ `http://host:port` | 全文 |
| **坑 11(⚠️⚠️)**:`-worker-drain` 不变量(≥ 一轮续期的最长时间)、默认 30s < 默认 10m 的风险、给可操作建议值、说明「调小它会吃号」 | §7.2 整节:公式(`-refresh-batch` × 单号耗时)、4 步因果链、默认有风险、建议值(最小可用值 ×1.5 / 保守值 `drain ≥ worker-timeout`)、**「⚠️ 调小它会吃号」** | §7.2 |
| **全局护栏**:错误信息不回显凭据 / 注释文档中文 / 命令与 flag 名保留英文 | 满足(手册正文中文,开关名原样;§10.1 的文案逐条与代码一致,不含凭据) | 全文 |

**唯一一处偏离验收字面**:`-config` **不在 `registerFlags` 里**(它由 `internal/cliconf.SplitConfigArg` 单独摘出),因此不满足「每个开关都能在 `registerFlags` 里找到同名 flag」的字面表述。手册在 §1.1 / §2.1 写了它,并在**附录 A 表格下方单独注明**「`-config` **不在** `registerFlags` 里 —— 它由 `internal/cliconf` 单独摘出来处理」,没有混进那 31 行。属于**已披露的合理例外**,不判为不符合。

---

## 二、质量结论

### 结论:**需修改**(2 条 Important 需改;无 Critical)

手册整体质量高:31 个开关 31/31 对齐、每条报错文案都经实测复核、卡片的每一条「坑」都落到了具体章节。问题集中在**一处对外错误体的字段取值写错**(运维/调用方按手册写匹配逻辑会踩坑),另有若干处**把竞态说成确定顺序**、**把有条件的校验说成无条件**、**错误表漏行**。

### Critical(0 条)

无。没有发现会让运维照着敲就产生不可逆损失的错误断言;凭据卫生干净(无真实邮箱/域名/IP 口令/token)。

### Important(2 条)

#### I-1 `docs/gateway-ops.md:723` —— §10.2 写了一个网关**从来不发出**的 `code`

**手册里写的**(第 723 行,§10.2 对外错误体表):

```
| `400` | `invalid_request_error` | `unsupported_n` | `n=11 超出上限(最多 10 张)` | `n` 超上限 |
```

**代码里实际的**:

- `internal/gateway/openai.go:168-172` 确实构造了 `BadRequest{Code: "unsupported_n"}`;
- 但 `internal/gateway/server.go:198` 对 `*BadRequest` 走的是 `writeError(w, http.StatusBadRequest, bad.Type, bad.Message)`;
- 而 `internal/gateway/openai.go:235-243` 的 `writeError` **只填 `Message` 与 `Type`,不填 `Code`** ⇒ `code` 永远是 `null`。
- 实测(本机起网关 + curl):
  ```
  HTTP/1.1 400 Bad Request
  {"error":{"message":"n=11 超出上限(最多 10 张)","type":"invalid_request_error","param":null,"code":null}}
  ```
  `unsupported_response_format` 同理(`openai.go:180` 设了 Code,同样被 `writeError` 丢掉)。

**为什么是错**:手册在**同一张表**里把别的 400 行的 `code` 写成 `—`(即 null,正确),偏偏给 `n` 越界这一行写了 `unsupported_n`。调用方/运维按手册写「`code == "unsupported_n"` ⇒ 提示词张数越界」的分支,**永远匹配不上**,只能落到兜底分支;反过来,真按 `code != null` 过滤「结构化 400」的逻辑也会误判。状态码 400 与 `message` 是对的,所以不是全错,但**字段取值是错的**。

(附注:根因在代码侧 —— `BadRequest.Code` 是一个被 `writeError` 丢弃的死字段。**修文档还是修代码要协调方裁决**:若判定「对外契约就以代码为准」,手册改成 `code: null`;若判定「代码漏传 Code 是 bug」,则改 `writeError` 并补测试。**本卡不改 Go 代码**,故此处只报事实。)

#### I-2 `docs/gateway-ops.md:44` —— 「`-config` **必须排在子命令前面**」是**错的**

**手册里写的**(第 44-45 行,§1.1):

```
- `-config` **必须排在子命令前面** —— 它由 `internal/cliconf` 单独摘出来,
  摘出来之后才知道文件里的参数排在哪。
```

**代码里实际的**:`internal/cliconf/cliconf.go:60-78` 的 `SplitConfigArg` **遍历全部 argv**,把 `-config` / `--config` / `-config=path` 从任何位置摘掉 ⇒ `-config` **位置无关**。

实测:`gateway serve -config ok.conf` **正常起网关**(日志 `网关已启动: 127.0.0.1:8080`),并没有报任何位置错误。

**为什么是错**:手册把一个不存在的硬约束写成「必须」,并给了一个错误的理由(「摘出来之后才知道文件里的参数排在哪」—— 真正的理由是 flag 包「遇到第一个非开关参数就停」,所以**子命令必须是第一个非开关参数**,而 `-config` 会被提前摘走)。附带地,手册**没有**说清真正的约束:`gateway -addr=0.0.0.0:8080 serve` 会报
`error: 未知子命令 "-addr=0.0.0.0:8080"(可用:serve / token / import / usage)`(实测),
而 §10.1 的报错表只把「未知子命令」写成 `未知子命令 "xxx"`,运维照着 §10.1 排查时会被引向「子命令名写错」,而真实原因是**开关写在了子命令前面**。

### Minor(5 条)

| # | 位置 | 手册写的 | 代码/实测实际 | 为什么是错(影响) |
|---|---|---|---|---|
| M-1 | `docs/gateway-ops.md:350-352` | 「worker 起在 `net.Listen` **之前** ⇒ 所以 `网关已启动` 那一行**之前会先打三行巡检日志**」 | 三个 worker 是 **goroutine**,与 `net.Listen`/打印并发。实测:`续期巡检` → `网关已启动: 127.0.0.1:18099` → `到期扫描` → `额度巡检` | 把**竞态说成了确定顺序**。运维照此排查会以为「看到 `网关已启动` 就说明三行巡检都打过了」;实际顺序不保证(下一行「端口被占时那三行巡检日志照样会出现」倒是实测成立,因为 goroutine 已在跑) |
| M-2 | `docs/gateway-ops.md:422-428`、`:693-694` | 把 `error: -whitelist-by 只能是 auto / ip / token` 与 `error: -whitelist-by=token 需要 -require-token=true` 写成**启动时的无条件校验** | `cmd/gateway/main.go:547-551`:`resolveWhitelistBy` 与 `-require-token` 的检查**都在 `if items := splitList(o.whitelist); len(items) > 0` 之内** ⇒ **`-whitelist` 留空时这两条校验根本不会执行** | 写错 `-whitelist-by=xx` 但没给 `-whitelist` 时,网关**照常启动**、不报任何错。运维以为「拼错会被拦下」,结果是把白名单门整个漏掉(§6.2 自己也说了留空 = 不装白名单) |
| M-3 | `docs/gateway-ops.md:712-727`(§10.2) | §10.2 声称是「网关对外的错误体」表 | 实际还有 4 条对外错误体没进表:404 `not_found` / `找不到该路径`(`server.go:149`)、405 `invalid_request_error` / `该端点只支持 POST`(`server.go:153`)、400 `读请求体失败`(`server.go:191`)、400 `不支持的 response_format: "url"(只支持 b64_json)`(`openai.go:178`,`code` 同样是 `null`) | 表不全 ⇒ 调用方按表做错误分类时,404/405/`response_format` 报错落到「未知」分支 |
| M-4 | `docs/gateway-ops.md:681-710`(§10.1) | §10.1 声称是「命令行自己的报错」表 | 漏了 `error: 未知动作 "xxx"(可用:create / list / revoke)`(`cmd/gateway/token.go:38-39`) | `token` 动作名拼错时报的文案与「未知子命令」不同族,表里没有 ⇒ 排查时要多绕一圈 |
| M-5 | `docs/gateway-ops.md:301-311`(§4.5)、`:681-710`(§10.1) | 导入错误表漏了 `第 N 条记录分配代理失败: ...`(`internal/pool/import.go:266`) | `-proxy-sticky` 指向的粘性网关不可达 / 探活失败时,导入会以这条报错结束(且**整批回滚**) | 这是配了 `-proxy-sticky` 的运维最可能撞上的一条导入失败,表里没有 ⇒ 会误以为是「代理绑定写错了」而不是「粘性网关探活失败」 |

> 附带说明(非发现):§7.1 的状态机全表(401→`need_refresh` / 429→`cooldown`(60s 或上游 `Retry-After`)/ 403→`suspect`→`banned` / 额度用尽→`quota_exhausted`(`reset_at`,取不到 6h)/ 策略拒绝与 5xx→`fresh`)已逐条与 `internal/pool/state.go:186-246` + `internal/pool/threshold.go:19` 核对,**完全一致**;`-forbidden-threshold=0` 的「只累计不封号」语义也与 `threshold.go:27-30` 一致。

---

## 三、我亲自跑过的核对命令

### 1. 开关 31/31 机器核对(附录 A vs `registerFlags`)

```bash
awk '/^## 附录 A/,/^## 附录 B/' docs/gateway-ops.md | grep "^| [0-9]" | awk -F'|' '{print $3}' | tr -d ' `-' | sort > /tmp/doc_flags.txt
grep -oE 'fs\.(String|Bool|Int|Float64|Duration)Var\(&o\.[a-zA-Z]+, "[a-z-]+"' cmd/gateway/main.go \
  | sed 's/.*"\(.*\)"/\1/' | tr -d '-' | sort > /tmp/code_flags.txt
wc -l /tmp/doc_flags.txt /tmp/code_flags.txt   # 31 / 31
diff /tmp/doc_flags.txt /tmp/code_flags.txt && echo "FLAGS MATCH"
```
⇒ **FLAGS MATCH(31 / 31)**。

### 2. 全文 `-xxx` 形态扫描(查越界开关)

```bash
grep -oE '(^|[[:space:]`"'"'"'(])-[a-z][a-z0-9-]*' docs/gateway-ops.md | tr -d ' `"'"'"'(' | sort -u
```
⇒ 除 31 个真开关外,只剩 `-config`(已披露)、`-h`、`-xxx`(占位)、`-n`/`-s`(`sed -n 's/^secret: //p'` 的 sed 参数)、以及 `-refresh-`/`-quota-`/`-expiry-`/`-global-` 这类前缀提及 —— **无越界开关**。

### 3. 纯文档卡约束(只动了一个文件)

```bash
git show --stat 7920ab4
git show --name-only --format= 7920ab4
git diff --stat ec2f283..7920ab4
```
⇒ `docs/gateway-ops.md | 820 +++++` —— **只有 `docs/gateway-ops.md` 一个文件**;`cmd/**`、`internal/**`、卡片文件均未被改动。

### 4. build / vet / test 全绿(已摘掉 `OPENAI_*`)

```bash
env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
  go build ./... && go vet ./... && go test ./... -count=1
```
⇒ **27 个包 ok + 2 个包无测试文件,全绿**(与实现者报告一致)。

### 5. 逐条实测文案与退出码(在 `/tmp/gwtest` 临时目录跑真二进制,未碰仓库)

```bash
go build -o /tmp/gw ./cmd/gateway && cd /tmp/gwtest
```

| 命令 | 实测输出 | 实测退出码 | 手册对应位置 | 结论 |
|---|---|---|---|---|
| `gw` | `error: 用法不对:要给子命令 serve / token / import / usage` | 2 | §1.3 / §10.1 | ✅ 逐字一致 |
| `gw token` | `error: 用法不对:token 子命令要给动作 create / list / revoke` | 2 | §1.3 / §10.1 | ✅ |
| `gw frobnicate` | `error: 未知子命令 "frobnicate"(可用:serve / token / import / usage)` | 1 | §1.3 / §10.1 | ✅ |
| `gw serve -nope` | `flag provided but not defined: -nope` + 整份用法 | 1 | §1.3 / §10.1 | ✅ |
| `gw serve -h` | 打印用法 | 2 | §1.3 / §8.1 | ✅ |
| `gw token create -name ops` | `id: tok_d9ffe5d97c4f5770` / `secret: <43 字符 base64url>` / `created_at: 2026-12-03T12:20:51Z` | 0 | §3.1 / 附录 A | ✅ |
| `gw token list` | `tok_…\tops\t2026-12-03T12:20:51Z\t有效` | 0 | §3.2 | ✅ |
| `gw token revoke -id tok_nope` | `error: 令牌不存在` | 1 | §3.3 / §10.1 | ✅ |
| `gw token revoke` | `error: token revoke 需要 -id` | 1 | §3.3 / §10.1 | ✅ |
| `gw usage` | `error: usage 需要 -apikey` | 1 | §8.1 ③ | ✅ |
| `gw usage -apikey=wrongsecret` | `error: 查不到这个令牌` | 1 | §8.1 ③ / §10.1 | ✅ |
| `gw usage`(配置文件 `-apikey=${GATEWAY_APIKEY}`) | `requests/successes/failures/images` **四行** | 0 | §8.1 ② | ✅ |
| 吊销后再 `usage` | 仍返回四行 | 0 | §8.3 | ✅ |
| 换工作目录后 `usage` | `error: 查不到这个令牌` | 1 | §5.2 / §8.2 | ✅ |
| `gw import` | `error: import 需要 -file` | 1 | §10.1 | ✅ |
| `gw import -file bad.jsonl`(第 3 行坏) | `error: 第 3 行不是合法的 JSON` | 1 | §4.5 / §10.1 | ✅ |
| `gw import -file noproxy.jsonl` | `error: 第 1 条记录没有代理绑定` | 1 | §4.4 / §4.5 | ✅ |
| `gw import -file empty.jsonl` | `error: 导入文件里没有记录` | 1 | §4.5 / §10.1 | ✅ |
| `gw import -file bom.jsonl`(带 BOM) | `已导入账号数: 1` | 0 | §4.1 | ✅(BOM 处理正确) |
| `gw serve -whitelist=1.2.3.4 -whitelist-by=xx` | `error: -whitelist-by 只能是 auto / ip / token` | 1 | §6.2 / §10.1 | ✅ |
| `gw serve -whitelist=tok_x -whitelist-by=token -require-token=false` | `error: -whitelist-by=token 需要 -require-token=true` | 1 | §6.2 / §10.1 | ✅ |
| `gw serve -rate=1 -burst=4` | `error: 限流: 每桶容量 4 < MaxImages(10) => n=10 的请求永远进不来` | 1 | §6.1 / §10.1 | ✅ |
| `gw serve -global-rate=1 -global-burst=4` | `error: 限流: 全局容量 4 < MaxImages(10) => n=10 的请求永远进进来` | 1 | §6.1 / §10.1 | ✅ |
| `-config space.conf`(空格分隔) | `flag provided but not defined: -addr 127.0.0.1:8080` | 1 | §2.1 / §10.1 | ✅ |
| `-config env.conf`(`${NAME}` 未设) | `error: 配置文件 env.conf 第 1 行: 引用了没设置的环境变量: RESIN_PROXY_TOKEN` | 1 | §2.2 / §10.1 | ✅ |
| `-config notflag.conf` | `error: 配置文件 notflag.conf 第 1 行不是开关(要以 - 开头): "hello world"` | 1 | §2.1 / §10.1 | ✅ |
| 端口被占(`serve -addr=127.0.0.1:18099` × 2) | `error: 监听 127.0.0.1:18099: listen tcp …: bind: Only one usage of each socket address …` | 1(**耗时 0s**,池空秒退) | §9.2 / §10.1 | ✅(含 Windows 文案说明) |
| `gw serve -config ok.conf`(**-config 放在子命令后面**) | **正常起网关**,`网关已启动: 127.0.0.1:8080` | — | §1.1 | ❌ **手册 §1.1「必须排在子命令前面」被证伪(I-2)** |
| `gw -addr=127.0.0.1:18099 serve`(开关写在子命令前) | `error: 未知子命令 "-addr=127.0.0.1:18099"(可用:…)` | 1 | §1.1 / §10.1 | ⚠️ 真正的位置约束手册没写(I-2 附带) |

### 6. 对外错误体实测(起真网关 + curl)

| 请求 | 实测响应体 | 手册 §10.2 | 结论 |
|---|---|---|---|
| 无 `Authorization` | `{"error":{"message":"访问令牌无效","type":"invalid_request_error","param":null,"code":"invalid_api_key"}}` 401 | 401 / invalid_request_error / invalid_api_key / 访问令牌无效 | ✅ |
| 白名单不命中 | `{"error":{"message":"来源不在白名单内","type":"ip_not_allowed","param":null,"code":"ip_not_allowed"}}` 403 | 同 | ✅ |
| 触发网关限流 | `{"error":{"message":"请求过于频繁,请稍后再试","type":"rate_limit_error","param":null,"code":"rate_limit_exceeded"}}` 429 + `Retry-After: 99` | 同 | ✅ |
| 池里没号 | `{"error":{"message":"当前没有可用的账号","type":"no_account_available","param":null,"code":null}}` 503 | 同 | ✅ |
| `n=11` | `{"error":{"message":"n=11 超出上限(最多 10 张)","type":"invalid_request_error","param":null,"code":null}}` 400 | 手册写 `code=unsupported_n` | ❌ **I-1** |
| `prompt` 为空白 | `{"error":{"message":"prompt 不能为空",…,"code":null}}` 400 | code 写 `—` | ✅ |
| 请求体非 JSON | `{"error":{"message":"请求体不是合法的 JSON",…,"code":null}}` 400 | 同 | ✅ |
| `model` 不支持 | `{"error":{"message":"不支持的 model: \"dall-e\"",…,"code":null}}` 400 | 同 | ✅ |
| `response_format:"url"` | `{"error":{"message":"不支持的 response_format: \"url\"(只支持 b64_json)",…,"code":null}}` 400 | **表里没有这一行** | ⚠️ **M-3** |
| 错误路径 | `{"error":{"message":"找不到该路径","type":"not_found",…}}` 404 | **表里没有这一行** | ⚠️ **M-3** |
| GET 而非 POST | `{"error":{"message":"该端点只支持 POST","type":"invalid_request_error",…}}` 405 | **表里没有这一行** | ⚠️ **M-3** |

### 7. 凭据卫生扫描

```bash
grep -nEo "[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}" docs/gateway-ops.md | sort -u
grep -nEo "https?://[A-Za-z0-9._~:/?#@!$&'()*+,;=%-]+" docs/gateway-ops.md | sort -u
grep -nEo "\b([0-9]{1,3}\.){3}[0-9]{1,3}(/[0-9]+)?\b" docs/gateway-ops.md | sort -u
grep -niE "chatgpt|openai\.com|resin\.|example\.com" docs/gateway-ops.md
```
⇒ 邮箱只有 `alice@example.invalid` / `bob@example.invalid`;URL 只有 `http://127.0.0.1:8080/v1/images/generations` / `http://host:port`;IP 只有 `127.0.0.1` / `0.0.0.0` / `203.0.113.0/24` / `198.51.100.7`(均为 RFC 5737 文档保留网段);**无真实域名、无真实口令/token**。⇒ 凭据卫生 ✅。

### 8. 代码逐文件核对(不变量 / 默认值 / 文案)

| 手册断言 | 代码位置 | 结论 |
|---|---|---|
| 附录 A 31 个开关的默认值 | `cmd/gateway/main.go:251-296` + `cmd/gateway/worker.go:41,47` + `internal/gateway/limiter.go:17-25` + `internal/pool/{refresh,quota,expiry,state,threshold}.go` 的 `Default*` | ✅ 全对(`-burst` 0→10=`MaxImages`、`-global-burst` 0→50、`-max-attempts` 0→3、`-forbidden-threshold` 3、`-suspect-window` 30m、`-worker-timeout` 10m、`-worker-drain` 30s) |
| §4.2 七个字段与 JSON 标签 | `internal/pool/import.go:27-41`(`email`/`access_token`/`refresh_token`/`device_id`/`fingerprint_id`/`proxy_url`/`proxy_identity`) | ✅ 逐字一致 |
| §4.1 一行一条 / 空行跳过 / BOM / <1MB / 错误里只有行号 | `internal/pool/import.go:159-206`(BOM 剥离、`sc.Buffer(…, 1<<20)`、`"第 %d 行不是合法的 JSON"`、`"读取导入文件失败(第 %d 行)"`) | ✅ |
| §4.5 导入错误文案 | `internal/pool/import.go:109,195,220,237,260,319` | ✅ 逐字一致 |
| §7.1 状态机全表 | `internal/pool/state.go:186-246` + `internal/pool/threshold.go:19` + `internal/pool/state.go:83,86,88` | ✅ 逐行一致 |
| §7.3 续期失败三档 | `internal/pool/refresh.go:243-269`(`no_refresh_token` 判死、系统级失败状态不动) | ✅ |
| §7 / §9 worker 语义(第一轮立刻跑、操作跑在 `WithoutCancel` 上、`drain` 上界、drain 超时日志) | `cmd/gateway/worker.go:173,185-210,160-175` | ✅ |
| §9.1 信号不立刻取消 worker ctx | `cmd/gateway/main.go:428-442`(worker 先起)vs `:456`(`signal.NotifyContext` 后建) | ✅ |
| §9.2 端口被占时 `defer workers.Stop()` 照样执行 | `cmd/gateway/main.go:442` 的 `defer` + `:449-452` 的 `net.Listen` 失败返回 | ✅ |
| §6.1 两层限流、拒绝不扣令牌、`Retry-After` ≤ 3600s、只装一个限流器、桶 ≥ 10 | `internal/gateway/limiter.go:143-200,308-321,35` + `cmd/gateway/main.go:532-543` | ✅ |
| §6.2 白名单三形态 / 校验 / 留空不装 | `internal/gateway/whitelist.go:134-157,194-228` + `cmd/gateway/main.go:547-571` | ✅(仅 M-2 的「无条件」措辞有问题) |
| §8.1 ① 只认 `-apikey` / 没有 `-id` | `cmd/gateway/usage.go:23-63` + `internal/gateway/usage.go:87-96`(`GetByHash`,吊销也能查) | ✅ |
| §8.2 明文首尾空白会被去掉 | `cmd/gateway/usage.go:24`(`strings.TrimSpace`) | ✅ |
| §5.3 日志前缀/UTC/巡检计数格式/「生图失败: id=N unauthorized/401」 | `cmd/gateway/worker.go:279,294,308` + `cmd/gateway/main.go:417` + `internal/gateway/server.go:212` + `internal/gateway/images.go:266-289` | ✅ |
| §6.4 `-proxy-identity` 默认 `{account}`、未替换占位符报错 | `internal/proxy/sticky.go:118,125-127` | ✅ |
| §10.2 502 / 500 文案 | `internal/gateway/server.go:254-260`(上游请求失败)、`internal/gateway/images.go:243`(上游没有返回图片)、`:190-193`(生图客户端构造失败)、`internal/gateway/errors.go:152`(网关内部错误) | ✅ |

---

## 四、建议的修改清单(只列事实修正,不做主观扩写)

| 优先级 | 文件:行 | 建议 |
|---|---|---|
| 必须 | `docs/gateway-ops.md:723` | §10.2 该行的 `code` 改成 `null`(与实测一致),或先由协调方裁决「改代码让 `writeError` 带上 `BadRequest.Code`」再改文档。**二选一,不要两边都留着矛盾的说法** |
| 必须 | `docs/gateway-ops.md:44-45` | 删掉「`-config` **必须排在子命令前面**」这个不成立的约束,改成「`-config` 位置随意(`internal/cliconf` 会从 argv 里摘走);但**所有其它开关必须写在子命令之后**」 |
| 建议 | `docs/gateway-ops.md:350-352` | 把「`网关已启动` 那一行之前会先打三行巡检日志」改成「三行巡检日志与 `网关已启动` 先后不确定(并发)」 |
| 建议 | `docs/gateway-ops.md:693-694` | 给那两条白名单校验补上前提:「**仅当 `-whitelist` 非空时才校验**」 |
| 建议 | `docs/gateway-ops.md:712-727` | §10.2 补 404 / 405 / `读请求体失败` / `不支持的 response_format` 四行 |
| 建议 | `docs/gateway-ops.md:681-710` | §10.1 补 `error: 未知动作 "xxx"(可用:create / list / revoke)` |
| 建议 | `docs/gateway-ops.md:301-311` | §4.5 / §10.1 补 `第 N 条记录分配代理失败: …` |

---

## 五、评审边界说明

- 本卡是**纯文档卡** ⇒ 未做变异自证;自证手段是「把手册的每一条事实断言拿回代码/实跑里核对」。
- 评审全程**只读**:未修改 `docs/gateway-ops.md`、`cmd/**`、`internal/**`、卡片与实现者报告;唯一新增的文件是本报告 `docs/orchestration/reports/P4-11-review.md`。
- 未对「建议加更多内容」类主观扩写提要求;上文只列事实错误 / 约束未落实 / 编造。
