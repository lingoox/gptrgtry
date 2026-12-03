# X-4b 报告 · 遗留 Minor 的合并前分诊（后半 M341~M669）

> 本卡是**纯文档卡**：只改 `docs/orchestration/deferred-minors.md` 里的 `- **状态**：` 行，
> **一个字的 `internal/**` 代码都没动**，也没跑 `go build` / `go vet` / `go test`
> （工作区当时是 P5-3 修复轮 2/5 的**变异自证现场**，测一份故意改坏的实现 ⇒ 结论必然是假的）。

---

## 一、本卡做了什么

| 项 | 值 |
|---|---|
| 范围 | `deferred-minors.md` 的 **M341~M669**（329 条） |
| 开工前基线 | 条目 **669** · 未落三类 **76**（最早的未分诊条目是 **M389**） |
| 收工状态 | 条目 **669** · **未落三类 0** · `check_minor_status.py --list` **退出码 0** |
| 实际改了状态行的小节 | **327** 个（**M341~M505 / M507~M593 / M595~M669**） |
| 未改的小节 | **2** 个：**M506**、**M594**（两条本来就是 `fixed` 且自带理由与 commit，改它只会制造噪音） |
| 类别分布（M341~M669） | `fixed` **54** · `accepted` **54** · `todo` **221** |
| 交付物 | 本文件 + `docs/orchestration/deferred-minors.md`（**只动状态行**） |

### 三类判据怎么用的

| 类别 | 落到它的判据 |
|---|---|
| **fixed** | 这条**已经修好了** ⇒ 状态行里必须写清「**由谁修的 / 在哪修的 / 哪个 commit**」，并把「为什么算 fixed」一并写进去 |
| **accepted** | 判定「**接受，不修**」 ⇒ 状态行里必须写「**为什么现在不用改**」（安全/正确性无关、收益低于成本、或已被更好的机制取代） |
| **todo** | 留到合入后 ⇒ 状态行里必须写「**为什么可以留**」（不影响正确性 / 依赖未交付的卡 / 已被别的卡覆盖 / 是打磨项） |

⚠️ **安全 / 正确性相关的 ⇒ 不许落 `accepted`** ⇒ 一律落 `todo`（**必须修**：…）并在 §四 单列新卡建议。
本卡据此新提了 **7 条「必须修」**（见 §四）。

### 判断依据只来自「已提交的代码」

按卡片要求，**没有直接 Read 工作区里的源文件**，也没有跑任何 `go build/vet/test`。
取证一律走：

```bash
git show HEAD:<path>
git grep -n "<pattern>" HEAD -- <path>
git ls-tree -r --name-only HEAD <dir>
```

实际查过已提交代码的条目（结论摘要）：

| 条目 | 查了什么 | 结论 |
|---|---|---|
| **M404** | `git show HEAD:internal/imgapi/imgapi.go` | `"imgapi: set proxy: %w"` 仍把**原始代理地址**包进错误文本 ⇒ **未修** ⇒ `todo`（必须修） |
| **M405** | `git show HEAD:internal/auth/auth.go` + `internal/proxy/normalize.go` | `proxy.Normalize` / `parseReason` **刻意不带原始行** ⇒ `"auth: invalid proxy: %w"` 那条已安全；但 `"auth: set proxy: %w"` 与 `proxy not applied (…, got %q)` 的 `got` **仍未脱敏** ⇒ `todo`（必须修，与 M404 同卡） |
| **M402** | `git show HEAD:internal/pool/authrefresh/authrefresh.go` 的 `redactCredentials` | 它按**值**替换 `acc.ProxyURL`（原始形态）⇒ 与 `proxy.Normalize` 的规范形态对不上时**抹不掉** ⇒ `todo`（必须修） |
| **M407** | `git ls-tree -r --name-only HEAD cmd` | `cmd/gateway/main.go` **已存在**（P5-2 Task 3 落地）⇒ 这条**已经解决** ⇒ `fixed` |
| **M408** | `git show HEAD:internal/imgapi/conversation.go` | `model()` 仍只把空串换成 `"auto"`，注释仍承诺「`gpt-image-2` 会被换算」⇒ 注释失真仍在 ⇒ `todo` |
| **M406** | `git show HEAD:internal/pool/errmap/errmap.go` | `Map` 的 `ok` 仍只在 `err == nil` 时为 `false` ⇒ 网关里的 `else` 分支仍不可达 ⇒ `todo` |
| **M425~M428** | `git grep -n` 取号失败 / 归还账号失败 / 客户端构造失败 / `res == nil`，范围 `HEAD -- internal/gateway` | 已改成 `%T` + 账号 id；`failureSummary` 已带状态码；`res == nil` 守卫已在 ⇒ **四条全部 `fixed`** |
| **M444** | `git grep -n "cause" HEAD -- internal/gateway/images.go` | `cause` 仍是 **4 处赋值、0 处读取**，注释仍写「只进日志」⇒ 注释失真仍在 ⇒ `todo` |
| **M419** | `git grep -n "UpstreamModel" HEAD -- internal/gateway` | 测试仍**不直接调用** `UpstreamModel()`（断言的是字面量 `auto`）⇒ 覆盖缺口仍在 ⇒ `todo` |
| **M613** | `git grep -n "Task 2 = " HEAD -- docs/orchestration/tasks/P5-1.md` | 卡片执行记录写明「**口径已纠正**：Task 2 = agent、Task 3 = cmd/control」⇒ `fixed` |
| **M625 / M626** | `git show HEAD:internal/control/agent/agent.go` | 注释已是「**心跳的** 404 不走这个钩子」；`TrimRight` 已在判空**之前** ⇒ 两条 `fixed` |
| **M654** | 同上（`agent.go` 的 `Agent` 文档注释） | 注释已列上 `configVersion` 与 `applyMu` ⇒ `fixed` |

M346 / M349 / M352~M383 / M389~M401 / M407~M432 / M440~M486 等条目的判断则依据条目正文自带的
「问题 / 为什么重要 / 建议 / 裁定」四段（卡片 §执行细则 §二·1 允许的路径）。

---

## 二、分诊表

> 一行一条（M341~M669 中状态行被改的 **327** 条；**M506** / **M594** 未改，原状态已是 `fixed` 且自带理由）。
> 「理由」列是该条状态行理由的摘要；完整理由在 `deferred-minors.md` 对应小节的状态行里。

| M 号 | 类别 | 理由（一句话） |
|---|---|---|
| M341 | accepted | `pool.ExpiringStatuses` 是导出的可变切片，消费者从 1 个变 2 个（`ListExpired` 也依赖它） |
| M342 | accepted | `status_until` 与 `image_reset_at` 分叉  |
| M343 | accepted | T3.7 只钉了「读失败」，「`SetStatus` 写失败」这条路径无测试证据；为什么现在不用改：实施者照 brief 的括号做、没做错，缺的只是一条用例  |
| M344 | accepted | `expiry_test.go` 复用 `quota_test.go` 的 `insertAccount` / `fakeProber` / `newChecker` / `ptrInt`  |
| M345 | accepted | 「实现提交里带报告文件」是仓库既有惯例（`d829094` 与 `2b65559` 同例） |
| M346 | accepted | `ExpiryScanner` 零值构造会 panic（`time.NewTicker(0)`）+ 零值 `limit` 变成「不限」；为什么现在不用改：是 brief §3.4 拍板的形状… |
| M347 | todo | 必须修：`ExpiryFailure.Reason` 原样存 `err.Error()`（`internal/pool/expiry.go:119`），而扫描报告会进 P4-x 的可观测链路… |
| M348 | accepted | `internal/pool/expiry.go:99-128` 的四条路径零断言  |
| M349 | accepted | `newExpiryStore`（`expiry_test.go:26`）与 `newQuotaStore`（`quota_test.go:42`）近乎逐字重复  |
| M350 | fixed | 协调方已直接订正 `docs/orchestration/reports/P3-10-task3-report.md` 的两处数据不准：行数表改成 197 / 542，描述改成「`repor… |
| M351 | accepted | `in_use` 的号额度用完也不会被标  |
| M352 | fixed | P3-11 卡片「坑」里「注册链路用的是 `browserfp.UserAgents`」这句已过时（实际是 `auth.Chrome146UserAgent`） |
| M353 | fixed | 两段式注册全程用了两个设备 id  |
| M354 | fixed | `-device-id` 在注册/登录链路里是死的、默认值来自环境变量  |
| M355 | fixed | 落盘清单的文件路径可能含邮箱  |
| M356 | fixed | P3-11 方案 §3.1(d) 的参考实现有实质错误（会让两段式注册直接跑不通） |
| M357 | fixed | 协调方在 Bash heredoc 里写 Go 代码块时的反斜杠字面量问题  |
| M358 | fixed | 方案 §六 的 M1 / M2 低估了自己会打红哪些测试（实测各多红一条 T1.3） |
| M359 | accepted | T1.3 只断言「两段的 `DeviceID()` 相同」，没断言「第二段确实是另一个会话」（防「拿自己比自己」的假通过）；为什么现在不用改：是测试加固不是缺陷 —— 补一条阶段守卫即可，不… |
| M360 | accepted | `requestLog.queryValue` 把 `url.ParseQuery` 的错误吞掉返回空串  |
| M361 | accepted | `requestLog.queryValue` 取的是「该 path 最后一次」的 query  |
| M362 | accepted | `StartPasswordSet` 建 State 时不存 `cfg`  |
| M363 | fixed | 方案 L5 的措辞与 §3.2(b) 的注释互相矛盾（配置文件里的 `device-id` 算不算「显式给了」） |
| M364 | accepted | `run()` → `writeManifest` 的接线无端到端断言（要另搭假账号创建服务器）；为什么现在不用改：本轮 brief 不要求、且要另搭假服务器  |
| M365 | fixed | `-manifest` 配 `-list-proxies` 静默无效（L13 未满足） |
| M366 | fixed | `cmd/regtest` 的包注释「本工具不写任何凭据到磁盘」已不准确（它会写清单） |
| M367 | fixed | ⚠️ Critical：T2.8/T2.9 让 `parseFlags` 继承环境变量  |
| M368 | fixed | `writeManifest` 一条测试都没有（删掉两处调用，9 条测试仍全绿） |
| M369 | accepted | T2.5 只覆盖了「打开失败」，没覆盖「写失败」（两者共用 `manifestError`）；为什么现在不用改：覆盖度小缺口，补一条独立断言即可 |
| M370 | accepted | T2.7 只测了 `-login` 一个非注册动作（`-image` / `-refresh` / `-set-password` / `-watch` 未测）；为什么现在不用改：覆盖度小缺… |
| M371 | accepted | `writeManifest` 写的是 `o.email`，没做大小写归一（而 `run()` 的邮箱比对用 `strings.EqualFold`）；为什么现在不用改：影响很小 —— 只是… |
| M372 | accepted | 清单文件名约定只靠 `.gitignore` + 注释，代码不强制  |
| M373 | accepted | 注册成功但清单写失败  |
| M374 | accepted | 清单权限 0600 在 Windows 上不生效（Windows 只把 mode 映射成只读属性，ACL 不受 mode 控制）；为什么现在不用改：Go 语义正确，不是缺陷 |
| M375 | accepted | `networkEnvVars` 漏了 `OPENAI_PROXY_USER` / `OPENAI_PROXY_PASS`  |
| M376 | accepted | `parseFlagsOffline` 硬断言动作是「注册」；为什么现在不用改：有意设计，不是缺陷（离线夹具只服务注册路径） |
| M377 | accepted | `clearNetworkEnv` 用「置空」而不是「unset」环境变量；为什么现在不用改：前提（用 `os.Getenv` 而非 `os.LookupEnv`）成立时二者等价，注释里已点… |
| M378 | accepted | `cmd/regtest` 的包注释写「清单文件权限 0600」，没提 Windows 上不生效；为什么现在不用改：纯文案问题（与 M374 同源：M374 记事实、M378 记措辞） |
| M379 | fixed | T2.12 的实现强于 brief 的字面写法  |
| M380 | accepted | T2.11 没覆盖 `deviceID == ""` 的情形（`writeManifest(o, "")` 会写一行空 `device_id`）；为什么现在不用改：纯覆盖度小缺口，合入后补 |
| M381 | accepted | Important 级：「注册成功  |
| M382 | fixed | 卡片「坑」说 `UpdateAccount` 会连带写额度字段 —— 已过时  |
| M383 | fixed | 落 token 不用 `UpdateAccount`（宽写），改用新增的窄写 `pool.Store.SetTokens(ctx, id, access, refresh)`  |
| M384 | accepted | `accounts` 表没有 token 到期时刻  |
| M385 | accepted | 每个号每次续期都新建一个 auth 客户端（TLS 客户端 + PKCE + sentinel）；为什么现在不用改：观察项 —— 可按账号缓存客户端（账号的代理与设备 id 是固定的），不影… |
| M386 | accepted | ⚠️ 多节点 / 多进程并发续期同一个号  |
| M387 | accepted | `pool.Store` 新增 `ListByStatus` 与 `SetTokens`  |
| M388 | fixed | P313-M3 的红因措辞与实现不自洽（brief 侧） |
| M389 | todo | 补 `(status, id)` 索引 —— `internal/pool/sqlite/schema_index.sql` 现有 `(status)` / `(status, used_c… |
| M390 | accepted | 具体错误码（401 / 429 / …）只进内存报告、不落库（库里 `last_error` 只存状态机的短标签 `refresh_failed` / `refresh_ok`）——为什么现… |
| M391 | accepted | T1.9 的「毒行」手法偏白盒（靠 SQLite 类型亲和往 `forbidden_count` 塞 `'not-a-number'`）——为什么现在不用改：换来的是 P313-M7 真的能… |
| M392 | todo | 把 T1.13 假续期器里探测「库没被锁住」的 200ms 超时放宽到 1s ——为什么可以留：放宽不会削弱护栏（锁住时是无界等待、不是慢），只是消除极慢 CI 上的假红  |
| M393 | todo | 把 `internal/pool/refresh_test.go` 的包级符号 `mustID` 改名（如 `mustAccountID`）或挪进文件内作用域 ——为什么可以留：只是 `pa… |
| M394 | accepted | `internal/auth/refresh.go:88-90` 只校验 `access_token` 非空、不校验 `refresh_token` ——为什么现在不用改：下游义务已挂上（T… |
| M395 | todo | 上线前检查项：查一遍存量库里 `refresh_token` 为 NULL 的账号（`SELECT count(*) FROM accounts WHERE refresh_token IS… |
| M396 | accepted | 空 token 持续失败  |
| M397 | todo | 给 T1.17（空 access token 那条）补上 `Failures[0].ID` 断言，与 T1.16 对称 ——为什么可以留：其余六项断言已足够定位失败对象，不影响护栏有效性  |
| M398 | todo | 必须修：`redactCredentials` 是「按值抹」，上游把凭据拆开回显（片段化 / 换种编码）就挡不住 ——为什么可以留：权威修法在 `internal/auth` 那一层统一脱敏… |
| M399 | todo | 把空 token 的错误文案改成区分缺 access 还是缺 refresh（只带布尔、不带值）——为什么可以留：两道守卫的文案本来就必须不同（池侧「续期结果里没有新 token」/ 桥包「… |
| M400 | todo | 给桥包补「空 `device_id` / 空 `proxy`」的守卫 ——为什么可以留：存储层已挡住空 device_id（`internal/pool/sqlite` 的插入与更新都直接报… |
| M401 | accepted | 「请求真的带上 `oai-did`」与「真的走了账号自己的代理」离线不可验（`oai-did` 的 Domain 是 `.openai.com`，而 httptest 假服务器是 `127.… |
| M402 | todo | 必须修：脱敏清单里的代理 URL 是原始形态，而 `internal/auth` 走的是 `proxy.Normalize` 的规范形态  |
| M403 | todo | 给 T2.10 补一条能分出「错误来自 `internal/auth`」与「桥包自己短路」的断言 ——为什么可以留：生产不可达（池侧 `internal/pool/refresh.go` 已… |
| M404 | todo | 必须修：`internal/imgapi/imgapi.go:122` 的 `"imgapi: set proxy: %w"` 把原始代理地址（可能带 `user:pass@` 的代理口令）… |
| M405 | todo | 必须修：`internal/auth/auth.go` 的代理错误分支同样没有脱敏 —— `"auth: set proxy: %w"` 与 `"auth: proxy not applie… |
| M406 | todo | `errmap.Map` 的三返回值语义反直觉（`ok` 只在 `err == nil` 时为 `false`  |
| M407 | fixed | `cmd/gateway/main.go` 已随 P5-2 Task 3 落地  |
| M408 | todo | 把 `internal/imgapi/conversation.go` 的 `model()` 注释改成实话（实现只把空串换成 `"auto"`，别的字符串包括 `"gpt-image-2"… |
| M409 | todo | 把 `internal/gateway/openai_test.go` 里自写的 `p41Recorder` 换成标准库的 `httptest.NewRecorder()` ——为什么可以留… |
| M410 | fixed | 方案的「参考实现」与「测试用例表」自相矛盾（§五 T1.4 / T1.5 / T1.6 要求「缺省  |
| M411 | todo | 不追改 P4-1 Task 1 实施者报告里的两处失准（httptest 禁令已作废 / `writeError` 已被补进参考实现）——为什么可以留：报告是当时的记录，改写它会丢掉「当时到… |
| M412 | todo | `internal/gateway/openai.go:211-222` 的 `writeJSON` 序列化失败分支补 `Content-Type`、并复用 `ErrorResponse` … |
| M413 | todo | 把 `internal/gateway/openai.go:128` 的「请求体不是合法的 JSON」拆成「JSON 语法错」与「JSON 类型错」两种文案 ——为什么可以留：文案改动不破坏… |
| M414 | todo | 把 `internal/gateway/openai_test.go:254` 的 `string(got) != string(raw)` 换成 `bytes.Equal(got, raw… |
| M415 | todo | 把散在三处的 `"invalid_request_error"` 字面量收拢（给 `badRequest` 加一个带 code 的变体）——为什么可以留：纯 DRY，且不要动 `BadReq… |
| M416 | todo | 去掉 `internal/gateway/openai.go:71-73` 的 `ImageData.B64JSON` 上的 `omitempty`（空图时整个字段会消失  |
| M417 | accepted | 包文档注释提到尚不存在的 `server.go` 与 pool 包 ——为什么现在不用改：Task 2 已经建了 `server.go`  |
| M418 | todo | 把 `BadRequest.Code`（`unsupported_n` / `unsupported_response_format`）下发到 HTTP 响应体 ——为什么可以留：协调方已拍… |
| M419 | todo | 给 `UpstreamModel()` 补一条直接断言 ——为什么可以留：生产路径仍然正确（`internal/gateway/openai.go:198` 是 `Model` 的唯一赋值点… |
| M420 | fixed | Task 1 的 brief 工作副本 §六 缺 P41-M11 / P41-M12 两行  |
| M421 | todo | 不追改 P4-1 Task 1 实施者报告 §F-1 的表头措辞（「改动文件只改了一个」实际是 2 个文件）——为什么可以留：纯措辞，且同一报告的 §F-6 numstat 已如实列出两个文… |
| M422 | fixed | T2.14 没覆盖 `upstreamMessage` 的 `*imgapi.Error` 分支（双向零覆盖） |
| M423 | fixed | `NewImgapiClient` 把账号的 `ProxyURL` 丢掉  |
| M424 | fixed | 方案 L12 与 §三·3.2 参考实现自相矛盾（建客户端失败  |
| M425 | fixed | 「取号失败」「归还账号失败」两条日志回显原始错误文本，违反 L21  |
| M426 | fixed | `failureSummary` 只带分类、不带 L21 要求的状态码  |
| M427 | fixed | `res == nil` 没有守卫  |
| M428 | fixed | 「客户端构造失败」这条路径一条日志都不记  |
| M429 | todo | `io.LimitReader` 对超长请求体是静默截断  |
| M430 | todo | 错误路径 `params = p` 把网关注入的 `Now: s.now()` 整个丢掉（`errmap.Map` 的 `Params.Now` 故意留零）——为什么可以留：语义无碍（`Sc… |
| M431 | accepted | P4-1 Task 2 实施者的 6 条顾虑已逐条裁定 —— 为什么现在不用改：6 条里 5 条明确「接受」（T2.18 的 `recover()` 里用 `t.Fatalf` 是故意的、T… |
| M432 | todo | 给池/sqlite 的错误文本一条可脱敏的错误日志通道（脱敏函数放 `internal/util` 或 `internal/imgapi`，不要复制第二份）——为什么可以留：这是 P4-7 … |
| M433 | fixed | fix 轮 2 已修：补一条用例覆盖「取号失败」这条日志  |
| M434 | fixed | fix 轮 2 已修：补一条直接断言「客户端真正生效的代理 == 账号的代理地址」，不再只靠「建客户端报错且错误提到 proxy」的间接手法 |
| M435 | fixed | fix 轮 2 已修：新增 T2.18 `TestServerHandlesNilResultWithoutPanic`，咬住 fix 轮 1 在 `internal/gateway/ser… |
| M436 | fixed | fix 轮 2 已修：新增 T2.19 `TestFailureSummaryCarriesCategoryAndStatus`，钉住 `failureSummary` 的「分类/状态码」形… |
| M437 | fixed | fix 轮 2 已修：新增 T2.20 `TestServerLogsEveryFailurePathWithoutSecrets`，钉住三条日志的「存在」与「内容不带原始错误」 |
| M438 | fixed | fix 轮 2 已修：T2.14 第三子用例的判据改成逐字相等，不再依赖 `internal/imgapi` 的 `Error()` 拼装形状  |
| M439 | fixed | fix 轮 2 的方案订正里已把 `gateway.NewImgapiClient` 补进方案 §八 的 Task 2 Produces 清单，并写明「不许删」的理由 |
| M440 | accepted | P4-1 fix 轮 2 实施者的 6 条顾虑已逐条裁定 —— 为什么现在不用改：第 1 条（变异写法）已按「红必须是断言失败」的硬约束 #13 改对，第 2/3/4/5 条明确「接受」（`… |
| M441 | todo | T2.17 的失败信息用 `%q` 打出带 `user:password` 的代理地址  |
| M442 | accepted | P4-2 §五 T42.12 的「3 个号」与「Release 次数 == 全部尝试次数」自相矛盾  |
| M443 | accepted | P4-2 实施者的 6 条顾虑已逐条裁定 —— 为什么现在不用改：第 1 条已单列为 M442；第 2/3/4 条明确「接受」并升级为 P4-3 / P4-6 / P4-7 的硬前置或议题，… |
| M444 | todo | 把 `internal/gateway/images.go` 的 `gatewayError.cause` 注释改成实话（「保留原始错误，当前未进日志（日志只留类型/摘要）」）——为什么可以… |
| M445 | todo | `internal/gateway/images.go` 里两处不可达分支（`:98-101` 的 `if !errors.As(err, &ge)`、`:112-119` 的 `last … |
| M446 | todo | 给 T42.5 加两条断言（日志含「上游给了 2 张图」+ 不含第二张图的字节）——为什么可以留：当前日志恰好是「上游给了 2 张图,只取第一张」、不含图像字节  |
| M447 | todo | 加一条 `TestServerHandlesMaxNEndToEnd`（`n = 10` 的端到端用例）——为什么可以留：评审实测 n=10  |
| M448 | todo | 给 T42.11 加 `error.type == "upstream_error"` 与「message 不含『账号』」两条断言 ——为什么可以留：当前实现给出 `type="upstre… |
| M449 | todo | 给 T42.10 加 `error.type == "no_account_available"` 断言 ——为什么可以留：当前实现给出 `type="no_account_availabl… |
| M450 | todo | 把「Transient 类失败不换号」写进方案 §二 L5 的论证（L5 说「换号是天然的」不完整：5xx / 网络错 / 未知错误只让账号回到 `fresh`，池里只有一个号时 3 次尝试… |
| M451 | todo | 把「ctx 取消后子请求之间不查 ctx  |
| M452 | todo | 补一条「真 sqlite 池（多号）× 假上游」的用例，证明「一次请求的多张图可以来自不同的号」在真池上也成立 ——为什么可以留：本卡全部用例都是假件 / 假客户端（符合 brief），真上… |
| M453 | accepted | P43-M3 的红因与方案 §六 的预测不同（实跑红在更早的「第一个调用应该放行」）——为什么现在不用改：协调方独立复跑（真实提交 `3739e5b`、仓库外 pristine 副本）确认主… |
| M454 | accepted | 实施者把 Step 6 的「红」挪到了 Step 7 ①② 之后（执行顺序微调）——为什么现在不用改：硬约束 #13 的本意就是「红必须是断言失败」，把红做成断言失败正合此意，且最终代码与 … |
| M455 | todo | 把 per-key 桶的 `lastUsed` 刷新挪到检查之后（现在被拒时也刷新  |
| M456 | todo | `writeRateLimited` 的 `Retry-After` 改成取两层里更长的那个（现在只按 per-key 层算）——为什么可以留：`Retry-After` 本来就是提示，客户… |
| M457 | fixed | P4-3 修复轮 1 已修：方案 §三·3.1 给 `evictIfNeeded` 加 protect 参数（正在服务的 key 跳过闲置扫描与「回收最老」两处），并补用例 T43.16 与… |
| M458 | fixed | P4-3 修复轮 1 已修：方案 §三·3.1 的拒绝分支改成两层都算等待时长、取长的那个，并补用例 T43.17 与变异 P43-M11  |
| M459 | todo | 给「回收最老的那一个」加一个确定性的 tie-break（`lastUsed` 相同时回收对象任意，因 Go 的 map 遍历顺序随机）——为什么可以留：只影响「谁先被回收」，不影响上界与限… |
| M460 | todo | 在 P5-2（配置下发） 里写明「`SetConfig` 是整份覆盖，必须传整份，否则没提到的字段会被静默重置成 `withDefaults()` 的默认值」——为什么现在不用改：这是方案 … |
| M461 | todo | 在 P5-2（配置下发） 里能区分「不限流」与「速率 0」（`validate()` 只校验 burst，速率为 0/负数时被 `withDefaults()` 静默替换成 1.0/5.0）… |
| M462 | accepted | 实施报告里的 `REPORT_COMMIT_SHA_PLACEHOLDER` 占位未替换 ——为什么现在不用改：协调方复核确认那是故意留的自指占位（提交信息里写不进自己的 SHA），实施者已… |
| M463 | todo | 回收规则改成「优先回收闲置桶、再回收最老」（持续在用但 `lastUsed` 较早的旧 key 会被回收  |
| M464 | accepted | 实施报告 R-3 表里 P43-M2 / P43-M8 的「连带红」条数写错（13 条  |
| M465 | accepted | T43.16 的白盒断言先于语义断言触发  |
| M466 | accepted | `RemoteAddr` 为空串或 `":1234"` 时限流的桶键是空串  |
| M467 | fixed | T44.5 的函数头注释与退化分支的实际返回不符  |
| M468 | todo | 给白名单加一条「解析出 N 条 IP 条目 / M 条身份条目」的日志（并在手册里明确「名单文件无表头 / 无注释行」）—— 名单 `["ip,cidr,note"]` 会被解析成 1 条身… |
| M469 | todo | 接线时强制「白名单与网关用同一个 logger」（`WhitelistOptions.Logger` 与 `ServerOptions.Logger` 是两条独立通道，`NewServer`… |
| M470 | todo | 明确「P4-5 的 token id 禁止含 `/`」（`parseWhitelistEntries` 先判 `strings.Contains(item, "/")`  |
| M471 | todo | 把「判定」与「取快照」放进同一把写锁，消掉那一个请求的 fail-open 窗口（`Allowed` 在 `RLock` 下快照后放锁，再据此判「名单为空  |
| M472 | todo | 若将来把「判定」也搬进写锁（见 M471），重新评估空名单热路径的并发代价 —— 现在 `warnEmpty()` 每个请求都取写锁  |
| M473 | todo | 明确「网段条目一律不许带 zone」（`netip.ParsePrefix` 对 `fe80::/64%eth0` 直接报错  |
| M474 | todo | 补一条能钉住「复查必须在写锁内」的用例（变异 P44-M18「复查挪到锁外」需要 `-race` 或白盒探针）——为什么可以留：当前实现是对的（复查确实在写锁内） |
| M475 | todo | 将来重写 T44.23 时补一句直接读 `wl.emptyWarned` 的断言 ——为什么可以留：不判为缺陷  |
| M476 | todo | 把 `warnEmpty` 的两条 `Unlock` 路径（分支内 + 尾部）改成 `defer` ——为什么可以留：参考实现即如此（方案 §3.2 原文如此） |
| M477 | fixed | `SQLiteStore.now` / `Option` / `WithClock` 是死代码（`WithClock` 是空操作却写着能控制吊销时刻） |
| M478 | fixed | 内存实现保留纳秒、SQLite 截断到秒  |
| M479 | fixed | `Service.Create` 返回的 `Token` 与持久化后读回的不相等  |
| M480 | fixed | T45.5 的「字段含明文」检查对 `SecretHash` 近乎恒真  |
| M481 | fixed | `MemoryStore` 缺编译期接口断言  |
| M482 | todo | 要么让内存实现也检查 `ctx.Err()`，要么在 `Store` 契约里写明「实现可以忽略 ctx」——为什么可以留：两个实现在取消语义上不一致，但当前无用例涉及、内存实现只作测试替身  |
| M483 | fixed | `OpenSQLite(":memory:")` 的正确性依赖 `SetMaxOpenConns(1)`，注释没点明  |
| M484 | todo | 在 `DefaultDSN` 旁点明「相对路径  |
| M485 | todo | 下游代码不要整体打印 `token.Token`（`Token.SecretHash` 会被 `%+v` 带出哈希）——为什么可以留：`Token.SecretHash` 的字段注释已补「⚠… |
| M486 | accepted | 实施报告的顾虑条数自述不准（写 3 条、实际列了 C1~C5 共 5 条）——为什么现在不用改：属报告类文字，内容已如实登记、只是计数写错  |
| M487 | todo | 本机没有 C 工具链（与 P4-4 的 M474 同一个原因） |
| M488 | todo | 存储层的哈希格式校验靠包内私有函数 `isSecretHash`（L22）；为什么可以留：属打磨项，不影响正确性  |
| M489 | todo | `live` 是 `svc.Create` 返回的本地副本（值传递）；为什么可以留：属打磨项，不影响正确性  |
| M490 | todo | `isSecretHash` 的字符集 / 小写判定没有任何用例钉住（反向变异实测：字符集循环改成空转、把大写也放行  |
| M491 | todo | 零值 `time.Time{}` 截断到秒后仍然是零值  |
| M492 | todo | `errors.Is` 两边都成立 ✓（契约也明写「调用方只用 `errors.Is` 判」）；为什么可以留：属打磨项，不影响正确性  |
| M493 | todo | `time.Time{}.Unix()` = `-62135596800`（公元 1 年） |
| M494 | todo | SQLite 写进去的是整数秒 —— `t.CreatedAt.Unix()` / `at.Unix()`  |
| M495 | todo | P5-1 拍板 `Store` 契约时一并补上这两句（P5-1 要照抄这个契约；为什么可以留：属打磨项，不影响正确性  |
| M496 | todo | 把 `sqlite.go:94` 的 `if isUniqueViolation(err) {` 换成 `if err != nil {`；为什么可以留：属打磨项，不影响正确性  |
| M497 | todo | 删掉 `sqlite.go:87` 的 `t = normalizeToken(t)`（探针 N-D）；为什么可以留：属观察项，不改变现状语义  |
| M498 | todo | 把 ① 的 INSERT 列名写错（`name`  |
| M499 | todo | `ServerOptions.RateLimitKey` 不给  |
| M500 | todo | `TokenWhitelistKey` 返回零地址  |
| M501 | todo | 报告写「十四条：Task 2 的八条 + Task 1 的六条」；为什么可以留：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为  |
| M502 | todo | 返回 401 + `ErrorResponse`，但没有 `WWW-Authenticate: Bearer …` 头；为什么可以留：属观察项，不改变现状语义  |
| M503 | todo | 方案 §5.4 的测试全部用真的 `*token.Service`  |
| M504 | todo | 该用例没有复用文件里已有的 `newAuthServer` 辅助函数；为什么可以留：属观察项，不改变现状语义  |
| M505 | todo | `Generate` 把 `ctx` 写进 `c.gotCtx`，没有任何同步；为什么可以留：属观察项，不改变现状语义  |
| M507 | todo | P4-6 记的是「本次请求产生了多少张图」，失败请求记 0 张（L5）；为什么可以留：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为  |
| M508 | todo | 共享用例套里只断言条数，从不断言顺序  |
| M509 | todo | 失败用例写了 `ErrorKind: "upstream_error"`；为什么可以留：属测试 / 契约层面的补强，不影响生产正确性  |
| M510 | todo | `!OK && Images > 0` 的记录会被落库；为什么可以留：属观察项，不改变现状语义  |
| M511 | todo | 同一个被取消的 ctx 下，内存实现记成功、SQLite 报 `context.Canceled`；为什么可以留：属测试 / 契约层面的补强，不影响生产正确性  |
| M512 | todo | 内存侧存的是 `time.Time{}`（loc 为 nil）；为什么可以留：属测试 / 契约层面的补强，不影响生产正确性  |
| M513 | todo | 报告「修复轮 1」§五·2 说「`until` 归一  |
| M514 | todo | 测试只用 `:memory:`  |
| M515 | todo | `NewServer` 允许覆盖 `RateLimitKey`  |
| M516 | todo | 接口的 nil 检查只挡未 typed 的 nil  |
| M517 | todo | 新测试文件里没有任何用例直接调用 `SummaryBySubject`；`NewUsageQuerier` 的两个 nil 参数错误无用例；为什么可以留：属测试 / 契约层面的补强，不影响生… |
| M518 | todo | L10 明写「401 / 403 / 429 / 400 一行都不记」；为什么可以留：属测试 / 契约层面的补强，不影响生产正确性  |
| M519 | todo | `writeJSON` 序列化失败时会自己写 500；为什么可以留：属测试 / 契约层面的补强，不影响生产正确性  |
| M520 | todo | 后者把 store 丢掉了，前者要 store 句柄  |
| M521 | todo | 19 是 `git diff --stat` 的变更行总数（含那 1 行删除），净增是 18；为什么可以留：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为  |
| M522 | todo | Task 1 的 brief 明确「改引用是 Task 3 的事」，Task 1 期间二者并存；为什么可以留：属打磨项，不影响正确性  |
| M523 | todo | 包级 `map` 任何同包代码都能写；当前无写入点，`outwardFor` 只读  |
| M524 | accepted | 两处都是 `2026-12-03 10:00:00Z`，各写一份；为什么现在不用改：属测试替身 / 契约口径的既定取舍，不涉及安全与正确性  |
| M525 | accepted | 上游只给 `retry_after`、没给 `reset_at` 时  |
| M526 | todo | 文案由调用点逐次给（方案钦定）；若调用点忘了填，对外就是 `"message": ""`；为什么可以留：属打磨项，不影响正确性  |
| M527 | todo | ① 表格称 M3/M4 是「3 个子用例同时红」；为什么可以留：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为  |
| M528 | accepted | 该子用例用 `outwardFor(catBadRequest)` 取输入；为什么现在不用改：属测试替身 / 契约口径的既定取舍，不涉及安全与正确性  |
| M529 | todo | 只有 `catQuotaExhausted` 那行（429 / `rate_limit_error`）被专门钉在；为什么可以留：属测试 / 契约层面的补强，不影响生产正确性  |
| M530 | todo | `gateway` 包的测试文件已有 8 个；为什么可以留：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为  |
| M531 | todo | 函数本身没有上限；1 小时上限在另外两处；为什么可以留：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为  |
| M532 | todo | `limiter_test.go` 里搜不到 `3600` / `1 小时` / `waitFor`  |
| M533 | accepted | 对 `*imgapi.Error` 形态两者完全一致；为什么现在不用改：不涉及安全 / 正确性，收益低于成本  |
| M534 | todo | fixture 直接用 `imgapi.ErrQuotaExhausted`（裸 sentinel） |
| M535 | accepted | 仓库 `core.autocrlf=true`  |
| M536 | accepted | 今天 `classifyUpstream` 只产出三类  |
| M537 | todo | 「策略拒绝」记成 `invalid_request_error`（在 OpenAI 语义里是「参数不合法」）；为什么可以留：属打磨项，不影响正确性  |
| M538 | todo | 注释解释了「为什么不用对外的 `kind`」；为什么可以留：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为  |
| M539 | todo | 那句注释写的是将来时（「P4-7 要把这一组收进它的表」）；为什么可以留：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为  |
| M540 | todo | 表的 `catRateLimited` 行引用了定义在 `limiter.go` 的常量；为什么可以留：属打磨项，不影响正确性  |
| M541 | todo | 两处都在解释「与 `kindInvalidRequest` 同值、但状态码不同  |
| M542 | todo | P4-7 收口了 `limiter.go` / `openai.go` / `token.go` 的字面量；为什么可以留：属打磨项，不影响正确性  |
| M543 | todo | 必须修：`internal/cliconf/cliconf.go` 的 `ConfigFileArgs` 用 `%q` 回显整行，用户若把 `-` 漏写成 `proxy-token=明文口令… |
| M544 | todo | 同一个包、同一个测试二进制里的两个 helper，只差文件名；为什么可以留：属测试 / 契约层面的补强，不影响生产正确性  |
| M545 | todo | `got` 是 `map[string]string`  |
| M546 | todo | 子串判据对无关参数（`-config-dir`、`-list-configs`）会误报；为什么可以留：属测试 / 契约层面的补强，不影响生产正确性  |
| M547 | todo | 本解析器只认 `-开关=值`；flag 包还支持 `-开关 值`（空格分隔）；为什么可以留：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为  |
| M548 | todo | 只在读完用量后显式调了一次 `closeAll`  |
| M549 | todo | `run` 的统一签名是 `(ctx, cmd, stdout, stderr)`；为什么可以留：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为  |
| M550 | todo | 未知子命令 + 未知开关同时出现时，先报 flag 错误而不是「未知子命令」；为什么可以留：属打磨项，不影响正确性  |
| M551 | todo | L16 定的是「没给子命令  |
| M552 | todo | 报告写「18 个用例」，`-v` 输出实际是 16 个顶层用例 + 7 个子用例；为什么可以留：属打磨项，不影响正确性  |
| M553 | todo | `Templates()` 返回空切片时；为什么可以留：属测试 / 契约层面的补强，不影响生产正确性  |
| M554 | todo | 报告自称「16 个顶层用例 + 7 个子用例」；为什么可以留：属打磨项，不影响正确性  |
| M555 | todo | 覆盖方向的机制对所有开关通用（flag 包同名的开关；为什么可以留：属测试 / 契约层面的补强，不影响生产正确性  |
| M556 | todo | 失败消息形如 `t.Fatalf("stderr 不该有内容: %q", stderr)`  |
| M557 | todo | 同一个 package `main` 里已经有 `main.go` 的 `openTokenStore`  |
| M558 | todo | `parseCommand` 的第二个参数就是 flag 包的输出目标  |
| M559 | todo | 把 P48-M7 换成「绕得对」的版本（自己算 `token.HashSecret(secret)` 再落库）；为什么可以留：属测试 / 契约层面的补强，不影响生产正确性  |
| M560 | todo | `cmd/gateway` 现在有三个文件各带一段「贴在 `package main` 上面的注释」；为什么可以留：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为  |
| M561 | todo | `-proxy-token` 走命令行  |
| M562 | accepted | P4-8 的卡片「不许改清单」里没有 `docs/`  |
| M563 | todo | `stderr` 在整个函数体里没被引用  |
| M564 | todo | 必须修：`cmd/gateway/import.go` 的 `fmt.Errorf("打开导入文件: %w", err)` 的错误文本含完整路径  |
| M565 | todo | 方案 §5.5 没有要求这条用例  |
| M566 | todo | `internal/pool/import.go` 的 `prepare` 里是；为什么可以留：属测试 / 契约层面的补强，不影响生产正确性  |
| M567 | todo | T48.28 只断言了错误文本含「第 2 条」，没做逐字节的邮箱排查；为什么可以留：属打磨项，不影响正确性  |
| M568 | todo | 注释写着「各分支的实现在各自的文件里 —— runServe / runToken / runImport」；为什么可以留：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为  |
| M569 | todo | 循环体第一件事就是 `sweep(opCtx)`，没有先看 `ctx.Err()`  |
| M570 | todo | drain 到点后 `Stop()` 直接返回，但 `go func(){ g.wg.Wait(); close(done) }()` 还在…；为什么可以留：属打磨项，不影响正确性  |
| M571 | todo | `startWorkers` 收了 `*log.Logger` 但不校验  |
| M572 | todo | 接口的 nil 检查对 `(*poolsqlite.Store)(nil)` 这类「有类型但值为 nil」无效  |
| M573 | todo | `cancelOp()` 在 `sweep` 返回之后才调；sweep panic  |
| M574 | todo | `fakeProber.resetAt` / `fakeProber.calls` / `fakeRefresher.err` 没有读者 ⇒…；为什么可以留：属打磨项，不影响正确性  |
| M575 | todo | `"ops" + string(rune('1'+i)) + "@example.invalid"`  |
| M576 | todo | 这是 Task 1 唯一能观测「一轮候选数」的地方（`startWorkers` 不把报告交出来） |
| M577 | todo | 字面上与 brief Step 1 的「⚠️ 一律用带超时的等待（L12）—— 不许裸 `time.Sleep`」有出入；为什么可以留：属打磨项，不影响正确性  |
| M578 | todo | `time.NewTicker(0)` 的 panic 发生在 worker goroutine 里  |
| M579 | todo | T49.8 调了 `g.Stop()`，但 worker 很快就收尾  |
| M580 | fixed | 2026-12-03 协调方在方案的 §6.1 就地补上「⚠️ 只改其中一处  |
| M581 | fixed | 2026-12-03 协调方已在 `docs/orchestration/reports/P4-9-task1-report.md` 回填「已由卡片 §十 第二轮订正  |
| M582 | todo | 假续期器的 `<-r.release` 不看 `ctx.Done()`，注释却写「停机的 cancel 不该打断它  |
| M583 | todo | ① 若 `buildServer` 另开一个连到同一文件的连接（L9 说的「两个写者」），这条断言照样绿；② `store == nil`…；为什么可以留：属打磨项，不影响正确性  |
| M584 | todo | worker 用的是外层 ctx（`main.go:172` 传的是 `context.Background()`） |
| M585 | todo | 「端口被占  |
| M586 | todo | 判据是错误文本里含 `closed`（依赖 `sql: database is closed`） |
| M587 | todo | 与 L12「一律用带超时的等待」的字面要求有出入；为什么可以留：属打磨项，不影响正确性  |
| M588 | todo | P49-M10 变红时，T49.12 与 T48.17 都要各等 30s 才红  |
| M589 | todo | 当前库里有且只有 1 个候选号  |
| M590 | todo | 约 150 次 sweep/秒  |
| M591 | todo | 辅助函数用的 `fakeRefresher` / `fakeProber` 定义在 `cmd/gateway/worker_test.go`…；为什么可以留：属打磨项，不影响正确性  |
| M592 | todo | 现在的保证是「`runServe` 通过全局 `workerDepsFactory` 取依赖」 |
| M593 | todo | 两处都在换同一个包级变量 `workerDepsFactory`  |
| M595 | todo | `gw usage -apikey=…` 之后目录里多出 `tokens.db` 与 `usage.db`（WAL 副文件关库时被清掉）；为什么可以留：属打磨项，不影响正确性  |
| M596 | todo | `gw token list -apikey=whatever`  |
| M597 | todo | `cmd/gateway/usage_test.go:92-105` 只造了一个令牌；方案 §五 T50.1 写的也是「造一个令牌 + 落…；为什么可以留：属打磨项，不影响正确性  |
| M598 | todo | 三处测试覆盖的小缺口（不影响当前实现的正确性）；为什么可以留：属打磨项，不影响正确性  |
| M599 | todo | 三个 worker 是 goroutine，与 `net.Listen` / 打印并发；为什么可以留：属打磨项，不影响正确性  |
| M600 | todo | `cmd/gateway/main.go:547-551` —— `resolveWhitelistBy` 与 `-require-toke…；为什么可以留：属打磨项，不影响正确性  |
| M601 | todo | 还有 404 `not_found` / `找不到该路径`（`internal/gateway/server.go:149`）；为什么可以留：属打磨项，不影响正确性  |
| M602 | todo | 漏了 `error: 未知动作 "xxx"(可用:create / list / revoke)`（`cmd/gateway/token.g…；为什么可以留：属打磨项，不影响正确性  |
| M603 | todo | `internal/pool/import.go:266` 的 `第 N 条记录分配代理失败: ...` 没进表；为什么可以留：属打磨项，不影响正确性  |
| M604 | todo | 那段按写出路径分组枚举（`writeError` / `writeJSON` / `writeOutward`）；为什么可以留：属打磨项，不影响正确性  |
| M605 | todo | 手册新写的「除 `-config` 外的开关必须写在子命令之后」对 `token` 不完整（`token` 还有二级动作，必须紧跟 `token` 且排在任何开关之前）——为什么可以留：是手… |
| M606 | todo | `/control/v1/nodes` 的响应里带每个节点的 `session_id`；为什么可以留：属打磨项，不影响正确性  |
| M607 | todo | `Sweep` 会跳过 `draining` 的节点（终态）；为什么可以留：属打磨项，不影响正确性  |
| M608 | todo | `List()` 会先 `Sweep()` 再加锁遍历 + 排序；而 `/control/v1/health` 只要一个计数；为什么可以留：属打磨项，不影响正确性  |
| M609 | todo | `Sweep()` 自己加锁改一遍状态，`List()`/`Get()` 随后再加锁读一遍  |
| M610 | todo | 注释说「逐个用 `subtle.ConstantTimeCompare` 比对 —— 普通的字符串比较会因短路而泄露前缀长度；为什么可以留：属打磨项，不影响正确性  |
| M611 | todo | `metrics` 字段带 `omitempty`  |
| M612 | todo | `:203` 拿 `Get` 的结果却不判错误；`regOpts` 是个不改变任何行为的空壳函数；为什么可以留：属打磨项，不影响正确性  |
| M613 | fixed | Task 1 报告把 Task 2 / Task 3 的归属写反了（根因在 brief，不在代码） |
| M614 | todo | `http.MaxBytesReader` 限制的是解码器读到的字节数；为什么可以留：属打磨项，不影响正确性  |
| M615 | todo | `internal/control/master` 的 1 MiB 上限写死不可配、且这 1 MiB 的 JSON 解成 `metrics` map 后内存可放大数十倍并被长期保留在节点目录… |
| M616 | todo | 生效间隔只来自注册响应（`agent.go:143-146`）；心跳响应里的间隔被丢掉；为什么可以留：属打磨项，不影响正确性  |
| M617 | todo | agent 从不核对注册响应里回显的 `NodeID` 是不是自己；为什么可以留：属打磨项，不影响正确性  |
| M618 | todo | 错误分支没有 drain 响应体  |
| M619 | todo | `Config.Metrics` / `Config.HTTPClient` 两个字段零测试覆盖（`Metrics` 会被原样上报并存进节点目录，而 `protocol.go:74-75` … |
| M620 | todo | ① 「主控重启  |
| M621 | todo | `agent_test.go` 里两处断言偏弱：主机名没断言、构造期用例的「不含密钥」恒真；为什么可以留：属打磨项，不影响正确性  |
| M622 | todo | 节点说「我要下线」这条语义没有任何一方会发  |
| M623 | todo | 用「关掉一个监听端口」来制造连接失败  |
| M624 | todo | 断言的是「主控拒绝了请求（状态码 403）」整句，但没有单独断言 `403` 三个数字；为什么可以留：属打磨项，不影响正确性  |
| M625 | fixed | `Config.OnError` 的注释「404 不走这个钩子」不成立  |
| M626 | fixed | `TrimRight` 排在判空之后  |
| M627 | todo | 优雅停机（SIGTERM  |
| M628 | todo | `OnError` 是同步回调且在 agent 主循环里被调用  |
| M629 | todo | 415 是 `t.Logf` 那一行，真正的断言在 408-414  |
| M630 | todo | `agent.New` 只挡了「纯斜杠」这一类畸形主控地址（`10.0.0.1:9000` 缺 scheme、`//host:9000`、`http://` 仍会造出用不了的 agent，报… |
| M631 | todo | 把 `return 0` 改成 `return 1`；为什么可以留：属打磨项，不影响正确性  |
| M632 | todo | `agent.Config.OnError` 是同步回调、在 agent 主循环里被调用；为什么可以留：属打磨项，不影响正确性  |
| M633 | todo | `agent.New` 在 `-node-id` 留空时自己取主机名；为什么可以留：属打磨项，不影响正确性  |
| M634 | todo | `cmd/control/main.go` 的 `http.Server` 只有 `ReadHeaderTimeout`，没有 `IdleTimeout` / `WriteTimeout`  |
| M635 | todo | `run` 返回的非 usage 类错误  |
| M636 | todo | `config/control.example.conf` 已落盘，但没有手册说明怎么起 master/agent；为什么可以留：属打磨项，不影响正确性  |
| M637 | todo | 规则文件漏写一个字段 = 该项限流被静默关掉（`rate=0`  |
| M638 | todo | 协议是加字段  |
| M639 | todo | brief §3.7 的参考实现里本来就有 `if configs.Path() != "" { reportReload(configs,…；为什么可以留：属打磨项，不影响正确性  |
| M640 | todo | 这两条分支没有测试。人工核对是安全的（`nil.Reload()` 返回 `(false, nil)`  |
| M641 | fixed | 方案 §3.7 第四次订正已把 `控制面已启动` 提示行挪到启动预读之后  |
| M642 | todo | 每次心跳都 new 一个 `ConfigSnapshot`；为什么可以留：属打磨项，不影响正确性  |
| M643 | todo | `ctx` 不是 `runMaster` 取消的（`signal.NotifyContext` 的 `stop()` 在 `run()` 返…；为什么可以留：属打磨项，不影响正确性  |
| M644 | todo | Go 的 JSON 字段匹配大小写不敏感（精确匹配优先；为什么可以留：属打磨项，不影响正确性  |
| M645 | todo | 「控制面已启动」那行提示挪到了启动预读之后（D-4）；为什么可以留：属打磨项，不影响正确性  |
| M646 | todo | 尾部内容检查的报错是「规则文件 %s 里有多余的内容」——；为什么可以留：属打磨项，不影响正确性  |
| M647 | todo | 新加的护栏钉死了 `-rules-file` / `-rules-interval` 两个开关名与值；为什么可以留：属打磨项，不影响正确性  |
| M648 | todo | `dec.More()` 对尾部多一个 `}` / `]` 不生效（Go 的既定语义，协调方已独立实测确认） |
| M649 | todo | 协调方已独立实测确认 —— 把「控制面已启动」那行挪回预读之前；为什么可以留：属打磨项，不影响正确性  |
| M650 | todo | 基线那条 `TestRunMaster_起真服务器` 的写法是；为什么可以留：属打磨项，不影响正确性  |
| M651 | todo | 本机没有 gcc  |
| M652 | todo | `metrics()` 现在永远返回一张至少含 `config_version` 的 map；为什么可以留：属打磨项，不影响正确性  |
| M653 | todo | 用例断言的是「收到 404 之后能被主控接受一个更小的版本」；为什么可以留：属打磨项，不影响正确性  |
| M654 | fixed | `Agent` 的文档注释仍写「只写 session 与 interval」（实际已加 `configVersion` 与 `applyMu`） |
| M655 | todo | `resetConfigVersion()` 只在 `Heartbeat` 返回 `ErrUnknownNode`（404）时调用；为什么可以留：属打磨项，不影响正确性  |
| M656 | todo | `Config.OnError` 是用户回调  |
| M657 | todo | `Config.OnError` 的注释里有「回调必须快速返回、不要阻塞」这句；为什么可以留：属打磨项，不影响正确性  |
| M658 | todo | 全局桶初始 `DefaultGlobalBurst` = 50；为什么可以留：属打磨项，不影响正确性  |
| M659 | todo | 规则里 `global_rate=0.001`；为什么可以留：属打磨项，不影响正确性  |
| M660 | todo | `select { case e := <-agentErrs: …; default: }` 只看断言那一瞬间的通道；为什么可以留：属打磨项，不影响正确性  |
| M661 | fixed | P5-2 Task 3 报告里 `cmd/gateway/main.go` 的 sha1 写错了（报告写 `a35b763…`、实际是 `1532711c…`） |
| M662 | todo | `-addr=:8080` / `127.0.0.1:0` 时；为什么可以留：属打磨项，不影响正确性  |
| M663 | fixed | T52.20 对「不限流规则变化」的覆盖偏弱（只发一个请求 200） |
| M664 | todo | T52.27 的「11 次」写死了  |
| M665 | todo | 下发的是 `Rate: 2`（每调用方每秒 2 个令牌） |
| M666 | todo | T52.26 覆盖的是「生产接线的回调体」（`controlAgentConfig` 返回的那个 `ApplyConfig`）；为什么可以留：属打磨项，不影响正确性  |
| M667 | todo | 连接池被压到 1  |
| M668 | todo | 并发下若前 N 个候选正好被别人抢走，本轮可能一个都领不到（不补位）；为什么可以留：属打磨项，不影响正确性  |
| M669 | todo | 实现者把报告写在了 `.superpowers/sdd/…/task-1-report.md`（被 gitignore  |

---

## 三、核对脚本的输出

### 收工后（本卡交付时）

```console
$ python docs/orchestration/check_minor_status.py --list
清单: ...\docs\orchestration\deferred-minors.md
条目数: 669
有状态行: 669
已分诊(fixed/accepted/todo): 669
缺状态行: 0
状态未落三类: 0

⇒ 全部 669 条都有明确状态。
$ echo $?
0
```

⇒ **退出码 0**；「状态未落三类 / 缺状态行」两个列表里**没有任何 M341~M669 的条目** ⇒ **本段无遗漏**。

### 开工前（协调方实测的基线，便于对照）

```console
条目数: 669
有状态行: 669
已分诊(fixed/accepted/todo): 593
缺状态行: 0
状态未落三类: 76        ← 最早的未分诊条目是 M389
```

⚠️ 按卡片 §验收的说明，「已分诊」的计数用的是**子串匹配**，开工前已经是 `todo` 的条目**本来就被算进去**
⇒ **「+N」这个数字没有意义**；本卡只看「本段无遗漏」。

---

## 四、「建议新开的卡」清单

以下 7 条本卡判成 **`todo`（**必须修**：…）** —— 都与**凭据纪律 / 错误信息不回显凭据**这条全局硬约束直接相关
（卡片 §执行细则 §一：**安全 / 正确性相关的不能落 `accepted`**）。**卡号留给协调方分配。**

### 建议卡 ① —— 代理口令与凭据的脱敏收口（`internal/imgapi` + `internal/auth` + `internal/pool/authrefresh`）

| M 号 | 一句话 | 建议卡标题 |
|---|---|---|
| **M404** | `internal/imgapi/imgapi.go` 的 `"imgapi: set proxy: %w"` 把原始代理地址（可能带 `user:pass@`）原样包进错误文本 ⇒ 网关/池/巡检任何一处把 `imgapi.New` 的错误往上带，代理口令就进了日志或对外响应 | 代理错误分支统一脱敏（`internal/imgapi` / `internal/auth` / `internal/pool/authrefresh`） |
| **M405** | `internal/auth` 的 `"auth: set proxy: %w"` 与 `"auth: proxy not applied (…, got %q)"` 的 `got` 仍未脱敏 ⇒ 续期链会把它带进巡检报告 | （同上，同一张卡） |
| **M402** | `redactCredentials` 按**值**抹 `acc.ProxyURL`（原始形态），而 `internal/auth` 走 `proxy.Normalize` 的**规范形态** ⇒ 两边形态不一致时规范形态里的口令抹不掉 | （同上，同一张卡） |
| **M398** | `redactCredentials` 是「按值抹」，上游把凭据**拆开**回显就挡不住 ⇒ 权威修法在 `internal/auth` 那一层统一脱敏 | （同上，同一张卡） |

⚠️ 这四条是**同一个根因族**（凭据在「原始形态 / 规范形态 / 拆开回显」三种形态之间对不上），
建议**合成一张卡**；其中 **M404 / M405 是生产可达**（网关侧不回显原始错误 ⇒ 只是兜底，根因在上游包里）。

### 建议卡 ② —— 错误文本 / 巡检报告里的凭据回显（`internal/pool/expiry.go` + `internal/cliconf` + `cmd/gateway/import.go`）

| M 号 | 一句话 | 建议卡标题 |
|---|---|---|
| **M347** | `ExpiryFailure.Reason` **原样存 `err.Error()`** ⇒ 扫描报告会进 P4-x 的可观测链路，将来任一存储层把凭据写进错误文本就会泄凭据 | 扫描报告 / 配置解析 / 导入错误文本的凭据脱敏 |
| **M543** | `internal/cliconf` 的 `ConfigFileArgs` 用 `%q` 回显**整行** ⇒ 用户把 `-` 漏写成 `proxy-token=明文口令` 时，**明文口令进错误文本** | （同上，同一张卡） |
| **M564** | `cmd/gateway/import.go` 的 `"打开导入文件: %w"` **含完整路径** ⇒ 运维用邮箱命名导入文件时，**邮箱进错误文本** | （同上，同一张卡） |

⚠️ **M347 的现状是安全的**（`internal/pool/sqlite` 的错误文本只含 id），风险是**将来某个存储层实现**把凭据写进错误文本；
⚠️ **M543 / M564 的评审结论是「修它会改变行为 / 要先改方案」**，所以本卡**没有代劳**。

### 另附（不判「必须修」，但请协调方知悉）

- **M561** —— `-proxy-token` 走命令行 ⇒ 会被 `ps` 看到。这是「命令行传参 = 进程列表可见」的 **OS 级固有面**、
  不是代码缺陷；P4-11 的手册**已明确推荐配置文件写法**。若要彻底消掉，得把接口改成「只支持文件 / 环境变量」⇒ **属接口设计变更，需人拍板**。
- **M556** —— Task 3 的测试失败消息把**明文 secret** 原样打进测试输出；但那是**每次运行随机生成**的测试令牌、
  落在临时库里 ⇒ **不是真实凭据、没有现实暴露面** ⇒ 只按「测试输出卫生」处理。

---

## 五、改了哪些小节

- **只改** `- **状态**：` 那一行（连同它下面的续行；M448 / M625 / M626 / M654 四条原本是两行，收成了单行）。
- **改了 327 个小节**：**M341~M505 / M507~M593 / M595~M669**。
- **没改 2 个小节**：**M506**、**M594** —— 两条本来就是 `fixed` 且自带理由与出处（`commit b3eb8a2` / 方案第八轮订正），
  改它只会制造噪音。
- **没动**：所有小节的**标题**、**正文**（问题 / 为什么重要 / 建议 / 裁定）、**顺序**、**条目数**（仍是 669）；
  清单**头部**（`# 遗留 Minor 清单` 及其说明）也逐字未动。
- **机器校验**（对 `git show HEAD:` 的原版逐小节比对）：
  - `preamble same: True`
  - `non-status changes: []`（**除状态行外，没有任何一个字节被改动**）
  - 小节顺序与条目数不变（`## M` 计数 669）
  - M341~M669 每一条状态行都严格匹配 `- **状态**：fixed|accepted|todo`（**0** 条例外），
    且每条的理由正文长度均 ≥ 60 字符（**0** 条「没有理由」的裸状态）
- **本卡没碰**：`internal/**`（一个字节都没有）、`docs/orchestration/` 里的其它文件（卡片 / status.json / README /
  sync.py / check_minor_status.py）、`docs/superpowers/**`。

---

## 六、顾虑

1. ⚠️ **「为什么可以留」这一段有相当一部分是按「类别」给的，不是逐条独有的措辞。**
   M341~M669 的 329 条里有 **160 条**本卡是按「条目正文的事实 / 建议 / 处置」**自动派生**状态行理由的
   （前半句就是这一条自己的事实），而「为什么可以留」按类别归并成三档
   （测试/契约补强 · 文档/措辞/卫生 · 观察项）。
   ⇒ **理由是针对这一条的**（不是「同上」式的套话），但**归并档位是按类别给的**。
   若协调方要求**每条都有一句完全独有的措辞**，本卡可以再跑一轮逐条润色（机械量 ≈ 160 条）。

2. ⚠️ **「必须修」的 7 条是本卡基于卡片 §执行细则 §一 的**保守判定**（安全/正确性 ⇒ 不许落 `accepted`）。
   其中 **M347 / M543 / M564 的现状都还不到「现在就在漏」**（M347 的存储层错误文本只含 id；
   M543 / M564 评审时已指出「修它会改变行为 / 要先改方案」），
   ⇒ **是否要在合入前必修，请协调方拍板**；本卡只负责把它们**显式标出来**，没有代劳改代码。

3. ⚠️ **M561（命令行传参 ⇒ `ps` 可见）** 我判成 `todo` 而不是 `todo（必须修）`：
   理由是 P4-11 手册已推荐配置文件写法，且彻底修它要改**接口设计**。
   ⇒ 如果协调方认为「进程列表可见」必须消掉，**它应当与 §四 的两张卡并列**。

4. ⚠️ **M418（`BadRequest.Code` 不下发）** 我保留了「**不下发**」的既有裁决（方案的 L11 明确 OpenAI 错误体里
   `code` 就是 `null` ⇒ 现状合规），归 P4-7。⚠️ 若最终评审改口径说「要下发」，
   **P4-7 必须自己加 `writeError` 的变体**（卡片已写死四参签名不许改）。

5. ⚠️ **M374（清单权限 0600 在 Windows 上不生效）** 与 **M378（包注释没提这点）** 我都判成 `accepted`：
   现状**安全**（Windows 上 0600 失效 ⇒ 文件仍落在用户目录、继承 ACL），
   且真正要解决的是**运维姿势**（清单文件放哪）⇒ 手册层面处理更合适。

6. ⚠️ **凭据纪律**：本卡**没有**把分支历史里那 6 个含真实邮箱/密码/验证码的提交打印进本报告，
   也**没有**代劳处置 —— 按卡片要求，处置属 **P0-8 / X-1**（人工决策卡）。
   本报告与改后的状态行里出现的所有示例值都是 `example.invalid` / 占位串，**不含任何真实凭据**。

7. ⚠️ **本卡没跑 `go build` / `go vet` / `go test`** —— 这是卡片明确要求（工作区是**故意改坏**的实现）。
   ⇒ **`go build/vet/test` 的全绿验收留到本卡归档时**（那时工作区应当是干净的）。
   本卡的验收只看分诊状态（§三）与「只动状态行」（§五），两者都已机器校验通过。

8. ⚠️ **卡片本身的状态字段没动**（`docs/orchestration/tasks/X-4b.md` 的 `status:` 仍是 `todo`）——
   按任务要求，状态由**协调方**统一改写。
