# P4-11 修复轮 1/5 报告

**状态**:DONE · **commit**:`d9321e8`(只含 `docs/gateway-ops.md`,+36 / -5 行)
**基线**:`7920ab4`(第 1 轮交付) · **日期**:2026-12-03

本轮**只修 2 条 Important**,5 条 Minor 一律未动(留给 `deferred-minors.md`)。
未改任何 Go 代码;未改卡片 `docs/orchestration/tasks/P4-11.md`。

---

## Important-1 —— §10.2 的 `unsupported_n` 这一行是错的

### 改前(原文)

```
| `400` | `invalid_request_error` | `unsupported_n` | `n=11 超出上限(最多 10 张)` | `n` 超上限 |
| `400` | `invalid_request_error` | — | `prompt 不能为空` / `请求体不是合法的 JSON` / `不支持的 model: "xxx"` | 请求本身不合法 |
```

### 改后(原文)

```
| `400` | `invalid_request_error` | `null` | `n=11 超出上限(最多 10 张)` | `n` 超上限(最多 10 张)。⚠️ **`code` 实际是 `null`** —— `BadRequest.Code`(`unsupported_n`)在这条路径上**没被写出去**:`server.go` 走 `writeError`,它只填 `Message` 与 `Type` ⇒ 写匹配逻辑时**不能**指望这个 code |
| `400` | `invalid_request_error` | `null` | `prompt 不能为空` / `请求体不是合法的 JSON` / `不支持的 model: "xxx"` / `不支持的 response_format: "url"(只支持 b64_json)` | 请求本身不合法。同上,走 `writeError` ⇒ **`code` 是 `null`**(`BadRequest.Code` 没被写出去) |
```

表下**新增**一段(原文):

> ⚠️ **`code` 列有两种来源,别混。**
>
> - **走 `writeError` 的**(请求参数类 `400`)**一律是 `null`** ——
>   `BadRequest.Code`(`unsupported_n` / `unsupported_response_format`)
>   在这条路径上**没被写出去**(`server.go` 走 `writeError`,它只填 `Message` 与 `Type`),
>   `Code` 是 `any` 的零值 `nil` ⇒ 序列化成 `"code":null`。
> - **走 `writeOutward` / `writeJSON` 的**才可能带**真实的 code**:
>   401 / 403 / 429(网关自己限流)走 `writeJSON` ⇒ code 是真的;
>   429(额度用尽)走 `writeOutward` ⇒ code 是 `upstream_quota_exhausted`;
>   而 502 / 503 / 500 也走 `writeOutward`,但那三行的 code 本来就是空串
>   ⇒ 同样序列化成 `null`。
>
> ⇒ **写客户端的匹配逻辑时:只认 `type` + 状态码最稳**;`code` 只有
> `invalid_api_key` / `ip_not_allowed` / `rate_limit_exceeded` /
> `upstream_quota_exhausted` / `content_policy_rejected` 这五个是真会出现的。

### 怎么核实的

**① 代码路径复核**(与评审者一致):

- `internal/gateway/openai.go:171` 构造 `BadRequest{Message, Type, Code: "unsupported_n"}`;
- `internal/gateway/server.go:194-203`:`ParseImageRequest` 出错时走
  `writeError(w, http.StatusBadRequest, bad.Type, bad.Message)`
  ⇒ **`bad.Code` 没有被传进去**;
- `internal/gateway/openai.go:235` 的 `writeError` 只填 `Message` 与 `Type`,
  `Code any` 留零值 `nil` ⇒ 序列化成 `"code":null`。
- 同一条路径上 `openai.go:180` 的 `unsupported_response_format` **同样被丢掉**。

**② 起真网关实测**(临时目录 `/tmp/gwfix`,跑完已删):

```bash
$ go build -o /tmp/gwfix/gateway ./cmd/gateway
$ cd /tmp/gwfix && ./gateway token create -name ops > ops.token
$ ./gateway serve -addr=127.0.0.1:18123 &

$ curl -sS -X POST http://127.0.0.1:18123/v1/images/generations \
    -H "Authorization: Bearer $SECRET" -H "Content-Type: application/json" -d '{"prompt":"x","n":11}'
{"error":{"message":"n=11 超出上限(最多 10 张)","type":"invalid_request_error","param":null,"code":null}}

$ ... -d '{"prompt":"x","response_format":"url"}'
{"error":{"message":"不支持的 response_format: \"url\"(只支持 b64_json)","type":"invalid_request_error","param":null,"code":null}}

$ ... -d '{"prompt":"  "}'
{"error":{"message":"prompt 不能为空","type":"invalid_request_error","param":null,"code":null}}

$ ... -d '{"prompt":"x","model":"dall-e"}'
{"error":{"message":"不支持的 model: \"dall-e\"","type":"invalid_request_error","param":null,"code":null}}

$ ... -d 'not json'
{"error":{"message":"请求体不是合法的 JSON","type":"invalid_request_error","param":null,"code":null}}

$ ... (不带 Authorization 头)
{"error":{"message":"访问令牌无效","type":"invalid_request_error","param":null,"code":"invalid_api_key"}}
```

⇒ 结论:请求参数类 `400` 的 `code` **全是 `null`**;401 的 `invalid_api_key` 是真的。

**③ 逐行核过 §10.2 全部 10 行的 `code` 列**(不只改一行):

| 行 | 走的写出函数 | `code` 实际值 | 本轮是否改 |
|---|---|---|---|
| 401 | `writeInvalidAPIKey` → `writeJSON` | `invalid_api_key` | 否(本来就对) |
| 403 | `writeIPNotAllowed` → `writeJSON` | `ip_not_allowed` | 否 |
| 429(网关限流) | `writeRateLimited` → `writeJSON` | `rate_limit_exceeded` | 否 |
| 429(额度用尽) | `writeOutward` | `upstream_quota_exhausted` | 否 |
| 400(内容策略) | `writeOutward` | `content_policy_rejected` | 否 |
| **400(n 超上限)** | `writeError` | **`null`** | **是** |
| **400(请求不合法)** | `writeError` | **`null`** | **是** |
| 502 | `writeOutward`(code 本为空串) | `null` | 否 |
| 503 | `writeOutward`(code 本为空串) | `null` | 否 |
| 500 | `writeOutward`(code 本为空串) | `null` | 否 |

⇒ **改动行数:2 行 + 表下 1 段注释。**

---

## Important-2 —— §1.1「`-config` 必须排在子命令前面」是假的

### 改前(原文)

```
- `-config` **必须排在子命令前面** —— 它由 `internal/cliconf` 单独摘出来,
  摘出来之后才知道文件里的参数排在哪。
```

### 改后(原文)

```
(这是常用写法;`-config` 写在子命令后面也一样 —— 见下面的两条。)

- **`-config` 放哪都行** —— 子命令前面、后面都可以:
  `gateway -config local.conf serve` 与 `gateway serve -config local.conf` 等价。
  它由 `internal/cliconf` 单独摘出来(遍历整条 argv 找 `-config`),摘出来之后
  才知道文件里的参数排在哪。
- ⚠️ **但除 `-config` 以外的开关必须写在子命令之后。**
  `parseCommand` 把第一个参数当**子命令名** ⇒ 开关写在前面会被当成子命令:

  ```bash
  gateway -addr=1.2.3.4 serve
  # error: 未知子命令 "-addr=1.2.3.4"(可用:serve / token / import / usage)   ← 退出码 1
  ```

  正确写法:`gateway serve -addr=1.2.3.4`。
```

另外两处同步改:

- **附录 A 的表下注释**:

  ```
  > `-config` **不在** `registerFlags` 里 —— 它由 `internal/cliconf` 单独摘出来处理
  > (遍历整条 argv 找 `-config` ⇒ **放在子命令前 / 后都可以**)。
  > 但**别的开关必须写在子命令之后**(§1.1)。用法见 §1.1 / §2.1。
  ```

- **§10.1 排查表新增一行**:

  ```
  | `error: 未知子命令 "-addr=1.2.3.4"(可用:serve / token / import / usage)` | **开关写在了子命令前面** —— 第一个参数被当成了子命令名 | 改成 `gateway serve -addr=1.2.3.4`;退出码 `1`(§1.1) |
  ```

### 怎么核实的

**① 代码路径复核**:

- `internal/cliconf/cliconf.go:60-78` 的 `SplitConfigArg` 是 `for i := 0; i < len(args); i++`
  **遍历整条 argv** 找 `-config` ⇒ 它的**位置无关**;
- `internal/gateway/main.go:202-244` 的 `parseCommand`:`rest[0]` 被当成**子命令名**
  ⇒ 写在子命令前面的**别的**开关会被当成子命令名。

**② 实测**(临时目录 `/tmp/gwfix`):

```bash
$ ./gateway -addr=1.2.3.4 serve
error: 未知子命令 "-addr=1.2.3.4"(可用:serve / token / import / usage)
exit=1                      # ← 文案与退出码都确认了

$ ./gateway token list -config ok.conf      # -config 在子命令之后
tok_27879d76f5cf3e6f	ops	2026-12-03T12:30:16Z	有效
exit=0

$ ./gateway -config ok.conf token list      # -config 在子命令之前
tok_27879d76f5cf3e6f	ops	2026-12-03T12:30:16Z	有效
exit=0

$ timeout 6 ./gateway serve -config ok.conf > serve2.log 2>&1
exit=124        # 124 = 被 timeout 杀掉 ⇒ 它确实起来在跑
$ cat serve2.log
gateway 2026/12/03 12:30:36 续期巡检: 候选 0 续回 0 判死 0 跳过 0 失败 0
gateway 2026/12/03 12:30:36 到期扫描: 候选 0 恢复 0 跳过 0 失败 0
gateway 2026/12/03 12:30:36 额度巡检: 查了 0 跳过 0 失败 0
网关已启动: 127.0.0.1:18999     # ← ok.conf 里的 -addr 被读到了
```

⇒ `-config` 放前放后都生效(且文件里的 `-addr` 一样被读到)。

**③ 全书自查**:

```bash
$ grep -n "排在子命令" docs/gateway-ops.md
44:- **`-config` 放哪都行** —— 子命令前面、后面都可以:
818:> (遍历整条 argv 找 `-config` ⇒ **放在子命令前 / 后都可以**)。
```

⇒ **已无「必须排在子命令前面」的说法**(改前是 44 行与 790-791 行两处)。

---

## 本轮改动的行

| 文件 | 改动 | 行数 |
|---|---|---|
| `docs/gateway-ops.md` | §1.1 命令形态(3 条 bullet 换成 4 条 + 1 段代码块) | +14 / -2 |
| `docs/gateway-ops.md` | §10.1 排查表:新增「开关写在子命令前面」一行 | +1 |
| `docs/gateway-ops.md` | §10.2 错误体表:2 行的 `code` 列与 message 改写 | +2 / -2 |
| `docs/gateway-ops.md` | §10.2 表下:新增「`code` 列有两种来源」说明段 | +12 |
| `docs/gateway-ops.md` | 附录 A 表下注释:`-config` 位置说明 | +1 / -1 |

`git diff --stat`:**`docs/gateway-ops.md | 41 +++++---`(36 insertions / 5 deletions)** —— **只有这一个文件**。

**5 条 Minor 一条没碰**(对照:① worker 巡检日志与「网关已启动」的竞态;② 白名单两条校验只在 `-whitelist` 非空时执行;
③ §10.2 漏 404/405/`读请求体失败`/`response_format` 四条 —— 其中 `response_format` **只是**把它的 message 并进
已有的 400 行并把 `code` 写对,**没有新增行**;④ §10.1 漏 `未知动作 "xxx"`;⑤ §4.5/§10.1 漏 `第 N 条记录分配代理失败`)。

---

## 测试结果

```bash
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go build ./... && go vet ./... && go test ./... -count=1
```

⇒ **全绿**:**26 个包 `ok` + 2 个包 `[no test files]`**,无 FAIL。
(`cmd/gateway` / `cmd/regtest` / `internal/gateway` / `internal/pool` / `internal/token` / `internal/usage` 等全 ok。)

本轮**未改任何 Go 代码**(`git show --name-only HEAD` ⇒ 只有 `docs/gateway-ops.md`),
这一步只是确认仓库仍能编译、能过测。

**临时探针已删**:`/tmp/gwfix`(二进制、三个 db、`ops.token`、`ok.conf`、两份日志)已 `rm -rf`,
工作区里没有残留;**没有把任何探针产物提交进仓库**。

---

## commit

| 项 | 值 |
|---|---|
| SHA | `d9321e8` |
| 标题 | `docs(gateway): 修评审 2 条 Important(错误码列 / -config 位置)` |
| 文件 | `docs/gateway-ops.md`(+36 / -5)—— **只有这一个文件** |
| 提交方式 | `git add -- docs/gateway-ops.md`(显式 pathspec) |
| 结尾 | `Co-Authored-By: Claude Code <noreply@anthropic.com>` |

---

## 顾虑

1. **`code` 这一列现在是「实测值」,但它是「当前实现的产物」。**
   `BadRequest.Code` 被丢掉看起来像**实现层的 bug**(错误体里有 `code` 字段,
   `BadRequest` 也认真填了值,却在 `writeError` 那条路上被吞掉)——
   手册只能照实写「现在是 `null`」。
   ⇒ 若之后有人修 `writeError` 让它带上 `Code`,手册这一列要跟着改。
   本轮**没有**改代码(纯文档卡),也不建议在本卡里改。

2. **400 那两行的 `message` 现在是「实测出来的原文」,含中文引号与括号**
   (如 `不支持的 response_format: "url"(只支持 b64_json)`)——
   排版上比原来的概括式长一些,是为了让运维能按字符串匹配。

3. **§10.1 新增的那一行**(`未知子命令 "-addr=1.2.3.4"`)严格说与上一行
   (`未知子命令 "xxx"`)是同一个错误类别,只是**成因**不同(一个是名字写错,
   一个是开关写在了子命令前面)。两行都留着,是为了让「开关位置写错」能被一眼认出来。

4. **本报告文件未提交**(与第 1 轮一致):卡片要求「只许提交 `docs/gateway-ops.md` 这一个文件」,
   所以 `docs/orchestration/reports/P4-11-fix1-report.md` 是**未跟踪**状态留在工作区,请协调方处置。
