# P3-13 Task 2 评审 —— 桥包 `internal/pool/authrefresh`

- **评审对象**:`ff01f9d`(代码)+ `46a4cc1`(报告),BASE = `746d534`
- **评审包**:`.superpowers/sdd/2026-12-02-p3-13-refresh-worker/review-746d534..46a4cc1.diff`
- **需求来源**:`.superpowers/sdd/2026-12-02-p3-13-refresh-worker/task-2-brief.md`(含协调方补充说明 9 条)
- **实施者报告**:`docs/orchestration/reports/P3-13-task2-report.md`(状态 `DONE_WITH_CONCERNS`)
- **评审者**:任务评审者(只评审,未改任何代码)

---

## 一、两个裁决

| 项 | 裁决 |
|---|---|
| **规格符合性** | **✅** |
| **代码质量** | **❌** |

**发现计数**:Critical **0** 条,Important **1** 条,Minor **6** 条。

> 结论:**需要进 fix 循环**,但**只需补两条测试**(不动生产代码),见 §四·I-1。

---

## 二、规格符合性逐条核对

### 2.1 Task 2 任务书(产出符号)

| 要求 | 结果 |
|---|---|
| `authrefresh.Refresher`(带 `BaseURL string` 字段) | ✅ `authrefresh.go:22-30` |
| `authrefresh.NewRefresher() *Refresher` | ✅ `authrefresh.go:36` |
| `(*Refresher).RefreshTokens(ctx, pool.Account) (pool.RefreshOutcome, error)` | ✅ `authrefresh.go:62`;另有 `var _ pool.TokenRefresher = (*Refresher)(nil)`(`authrefresh.go:33`)把接口钉死,改名/改签名就编译不过 —— 好做法 |
| `(*Refresher).newClient(pool.Account) (*auth.Client, error)`(唯一映射) | ✅ `authrefresh.go:44-53`,全仓只有这一份 |
| 只建 `internal/pool/authrefresh/` 两个文件 | ✅ `git show --stat ff01f9d` 只有这两个文件 |
| 不改 `internal/pool/**`、`internal/auth/**` | ✅ `grep -rn "gptrgtry/internal/auth" internal/pool/` 只命中桥包自己 |
| 包名 `authrefresh`,测试同包(能调未导出的 `newClient`) | ✅ |

### 2.2 决策条款 L7 / L12 / L13 / L17 / L18

| 条款 | 结果 |
|---|---|
| L12 续期走账号自己的代理与设备 id | ✅ `newClient` 里 `auth.Config{Proxy: acc.ProxyURL, DeviceID: acc.DeviceID}` |
| L13 `err != nil` ⇒ 系统级失败;账号侧终态用 `(Dead=true, err=nil)` | ✅ 判死走 `authrefresh.go:74-76`(err=nil),其余错误一律 `return pool.RefreshOutcome{}, err` |
| L17 分类规则只在桥包里一份(`deadCode`) | ✅ `authrefresh.go:107-125`,池侧不认上游错误码 |
| 只有 400 `refresh_token_invalidated`/`invalid_grant` 与 403 `account_deactivated` 算死 | ✅ 死码集合与 brief 逐字一致;5xx / 网络错 / 解析错 / 其它 4xx / 其它 403 全部落 `("", false)` |
| 「账号没有 refresh_token」不在桥包判(L11) | ✅ 代码里没有这个判断(实测:空 rt ⇒ `err != nil`、不判死) |
| 网络调用在事务外、桥包不碰事务 | ✅ 本包不 import 存储层,无任何事务 |

### 2.3 测试表 T2.1~T2.8

| 编号 | 测试函数(文件内行号) | 断言 | 判定 |
|---|---|---|---|
| T2.1 | `TestRefresherUsesAccountDeviceIDAndProxy`(`authrefresh_test.go:74`) | `c.Cfg.DeviceID`/`c.Cfg.Proxy` == 账号的值;cookie jar 里有 `oai-did` 且值 == device id | ✅(按补充说明 1 的口径) |
| T2.2 | `TestRefresherReturnsRotatedTokens`(:114) | 新 token 值、`Dead==false`、`err==nil` | ✅ |
| T2.3 | `TestRefresherMarksDeadOnInvalidatedRefreshToken`(:139) | `Dead==true`、`Reason=="refresh_token_invalidated"`、`err==nil` | ✅ |
| T2.4 | `TestRefresherMarksDeadOnDeactivatedAccount`(:161) | `Dead==true`、`Reason=="account_deactivated"`、`err==nil` | ✅ |
| T2.5 | `TestRefresherTreatsServerErrorAsTransient`(:183) | 500 ⇒ `err!=nil`、`Dead==false`、outcome 无 token | ✅ |
| T2.6 | `TestRefresherTreatsNetworkErrorAsTransient`(:205) | 连不上 ⇒ `err!=nil`、`Dead==false` | ✅ |
| T2.7 | `TestRefresherErrorTextCarriesNoCredentials`(:228) | 断言落在 `err.Error()` 上,不含 `RT1`/`AT2`/`x@example.com` | ✅(比补充说明 5 更严,见 §五·顾虑 1) |
| T2.8 | `TestRefresherHitsFakeServerOnly`(:257) | 假服务器收到 `POST /api/accounts/oauth/token`;body 的 `refresh_token`/`grant_type` 是占位值 | ✅ |

⇒ 8/8 都在,断言都不是空断言(逐条核过:有具体值的等值断言 / `err != nil` / `Dead` 布尔断言,没有「只断言不崩」)。

### 2.4 协调方补充说明 9 条

| # | 要求 | 落地 | 判定 |
|---|---|---|---|
| 1 | T2.1 改成断言 `c.Cfg.DeviceID` / `c.Cfg.Proxy` + cookie jar 里找 `oai-did` | `authrefresh_test.go:82-110` 一字不差照做 | ✅ |
| 2 | 每个用例新建一个 `Refresher` | 8 条用例各自 `r := NewRefresher()` | ✅ |
| 3 | `ctx` 用不上但签名必须带 ctx | `_ = ctx` + 注释说明原因(`authrefresh.go:63-66`) | ✅ |
| 4 | 假服务器按真实形状回错误体 | T2.3 `{"error":"invalid_grant","error_reason":"refresh_token_invalidated"}`;T2.4 `{"error":{"code":"account_deactivated",...}}`;T2.5 `{"error":{"code":"server_error"}}` —— 我逐条核了 `auth.newAPIError`(`internal/auth/errors.go:117-167`):`error_reason` 会覆盖 `error` ⇒ 解析出的 `Code` 与 brief 表格一致 | ✅ |
| 5 | T2.7 断言落在 `err.Error()` 上,不是 `Raw` | ✅ 且明确注释了 `Raw` 是未脱敏原文 | ✅ |
| 6 | `Reason` 只放短标签,不塞上游原文 | ✅ `Reason` 只可能是 `refresh_token_invalidated` / `invalid_grant` / `account_deactivated` 三个字面量(判死分支返回的就是命中字面量本身) | ✅ |
| 7 | `RefreshOutcome` 四字段原样用,不放邮箱 | ✅ | ✅ |
| 8 | 桥包侧也要校验新 rt 非空 ⇒ 系统级失败(不许判死) | ✅ `authrefresh.go:86-88`(**实现有,但没有测试守护** ⇒ 见 §四·I-1) | ⚠️ 实现 ✅ / 测试 ❌ |
| 9 | `pool.RefreshOutcome` 字段名与类型照抄 | ✅ 四个字段原样赋值,没加工 | ✅ |

### 2.5 Global Constraints

| 约束 | 判定 |
|---|---|
| 测试全部离线(不碰 `auth.openai.com`/`chatgpt.com`) | ✅ 8 条用例的 `BaseURL` 全指向 `httptest`(`127.0.0.1`);`auth.NewClient` 只做本地构造(`browserfp.Generate` / `pkce.New` / `sentinel.NewClient` 都不发网络请求,我核过源码) |
| 代码/测试/文档无真实凭据 | ✅ 只有占位值 `x@example.com` / `RT1` / `RT2` / `AT1` / `AT2` / `device-under-test` / `http://127.0.0.1:18080` |
| 错误信息不回显凭据 | ✅ 比参考实现更强(见 §五·顾虑 1) |
| 不实现短信验证码 | ✅ |
| 临时辅助工具用完即删 | ✅ 提交里只有两个源文件 + 报告 |
| 格式看索引 | ✅ `git show :internal/pool/authrefresh/authrefresh.go \| gofmt -d` 与 `..._test.go \| gofmt -d` 都为空(我自己跑过) |
| 注释中文;句号全角,逗号/冒号/分号/括号半角 | ✅ 两个文件里 `，：；（）` 出现次数均为 0;注释确实在说「为什么」 |
| 不许 `time.Sleep` | ✅ |
| 完工前 build/vet/test 全绿 | ✅ 报告给了证据;我自己跑了 `go vet ./internal/pool/authrefresh/`(通过)与索引版 gofmt(干净) |
| 提交信息带 `Co-Authored-By` | ✅ 两个 commit 都带 |
| 提交用显式路径,绝不 `git add -A` | ✅ `git show --stat` 两个 commit 各只含自己那几个文件 |
| 错误文本只许有账号 id | ✅ 桥包的错误文本里连 id 都没有,只有不含凭据的描述;id 由池侧填(`RefreshFailure.ID`) |

⇒ **规格符合性 ✅**。

---

## 三、代码质量

整体质量是好的:桥包边界干净(池侧不 import auth、本包同时认识两边)、死码表只有一份、判死与系统级失败的分界清楚、`var _ pool.TokenRefresher` 把接口钉死、注释都在讲「为什么」、没有魔法值、没有重复实现包内已有的东西。

扣分点只有一条,但它是**硬要求没有测试守护**:brief 补充说明 8 点名要的「新 token 不全 ⇒ 系统级失败」这条守卫,以及 L11 的边界「桥包不判『账号没有 refresh_token』」,提交的 8 条用例一条都没覆盖(§四·I-1)。

⇒ **代码质量 ❌**。

---

## 四、发现(按严重度)

### Critical(0 条)

无。没有发现功能错误、安全问题或与 brief 硬性要求冲突的地方。

- 判死集合与 brief 逐字一致,没有扩大也没有缩小(5xx / 网络错 / 解析错 / 其它 4xx / 其它 403 一律不判死)。
- 没有把系统级失败误报成账号死亡 —— 这是本卡最贵的错,实现躲开了。
- 错误文本里没有邮箱 / token。
- 测试全部离线,没有真实域名。

### Important(1 条)

#### I-1 桥包侧两条「判死边界」没有测试守护

- **文件:行**:`internal/pool/authrefresh/authrefresh.go:86-88`(空 token 守卫)、`internal/pool/authrefresh/authrefresh.go:72`(空 rt 的落点);`internal/pool/authrefresh/authrefresh_test.go`(**缺对应用例**)
- **问题**:
  1. brief 补充说明 8 明文要求「桥包这一侧也要挡一道」:`resp.AccessToken == "" || resp.RefreshToken == ""` ⇒ 系统级失败。实施者在报告 §一 的行为要点表里也把它列成了已实现的行为。**但 8 条测试里没有任何一条覆盖它** —— 假服务器从来没回过「200 但缺 `refresh_token`」的响应。
  2. L11 的边界「『账号没有 refresh_token』是池的决策,桥包不重复判断」同样没有测试钉住:空 `acc.RefreshToken` 时 `c.Refresh` 会返回 `auth: refresh token is empty`,桥包必须把它当**系统级失败**而不是判死 —— 现在也没有用例守着这条。
- **为什么是问题**:这两条都是「**判死与否**」的边界,而判死是不可逆的损失(好号打死要人工复活)。现在的测试集里,任何把「空 token」或「空 rt」挪进判死分支的改动,**一条测试都不会红**。我实测过:把 `deadCode` 的兜底改成「一律当死」(brief 的 P313-M9 那条变异)时,提交的 8 条用例只红了 T2.5/T2.6/T2.7(与 brief 一致),**「空 rt 被判死」这个回归是从提交的用例里溜过去的**,只有我临时写的探针用例抓住了它。也就是说,当前测试集没有覆盖「桥包不判死的那几条路径」。
  - 影响面不是零:池侧 `internal/pool/refresh.go:267` 还有一道同样的空 token 守卫,所以即使桥包这道被改坏,现实里也只是变成「系统级失败」而不是把号打死 ⇒ 不到 Critical。但 brief 点名要的守卫没有测试守护,就是测试守护缺口。
- **建议修法**(只加测试,不动生产代码):在 `internal/pool/authrefresh/authrefresh_test.go` 里加两条用例 ——
  1. `TestRefresherTreatsMissingRefreshTokenAsSystemFailure`:假服务器回 200 + `{"access_token":"AT2"}`(故意不给 `refresh_token`)⇒ 断言 `err != nil`、`out.Dead == false`、`out.AccessToken == "" && out.RefreshToken == ""`;
  2. `TestRefresherDoesNotJudgeEmptyRefreshToken`:`acc.RefreshToken = ""` ⇒ 断言 `err != nil` 且 `out.Dead == false`(桥包**不**判死,这是池侧的决策)。
  - 顺带补一条变异自证:把 `authrefresh.go:86` 的条件改成恒假(`if false`)⇒ 第 1 条用例必须红(锚点 `\tif resp.AccessToken == "" || resp.RefreshToken == "" {` 命中次数必须 = 1)。

### Minor(6 条,可进账本)

#### M-1 `redactCredentials` 没抹代理 URL,代理口令可能进巡检报告

- **文件:行**:`internal/pool/authrefresh/authrefresh.go:140`(`[]string{acc.Email, acc.RefreshToken, acc.AccessToken}`)
- **问题**:`acc.ProxyURL` 里可能带代理口令(见 `internal/pool/store.go:143-146` 的告诫),而桥包的 `newClient` 失败路径会把 `internal/auth` 的错误原样交给 `redactCredentials`(`authrefresh.go:70`);`internal/auth/auth.go` 的代理错误分支里有一处 `got %q` 是**未脱敏**的代理地址(`auth: proxy not applied (want %s, got %q)`)⇒ 代理口令有可能经错误文本进到 `pool.RefreshFailure.Reason` → 巡检报告。
- **为什么是问题**:项目全局约束明写「代理口令」也是凭据,不进代码/文档/日志。池侧契约(`internal/pool/refresh.go:52-53`)也要求实现方保证返回的 error 里不含凭据。
- **建议改法**:`authrefresh.go:140` 改成
  `for _, secret := range []string{acc.Email, acc.RefreshToken, acc.AccessToken, acc.ProxyURL} {`
  (空串已有跳过守卫,不会误伤)。

#### M-2 脱敏是「按值抹」,不是完备脱敏

- **文件:行**:`internal/pool/authrefresh/authrefresh.go:134-151`
- **问题**:上游把凭据拆开回显(中间插空格/换行/转义)就挡不住;`APIError.Raw` 仍可通过 `errors.As` 拿到未脱敏原文(这符合 `internal/auth` 自己的契约 —— `Raw` 是给排查用的)。
- **建议**:作为已知限制入账本;权威修法在 `internal/auth` 那一层(给 `sanitizeBody` 加自由文本的兜底脱敏),建议另开一张卡,本卡不改 `internal/auth`(brief 明令)。

#### M-3 T2.8 里 `cap` 遮蔽内置函数

- **文件:行**:`internal/pool/authrefresh/authrefresh_test.go:258`(`cap := &captured{}`)
- **问题**:遮蔽内置函数 `cap`,后人在这条用例里想用 `cap(...)` 会踩坑。
- **建议改法**:`cap := &captured{}` ⇒ `rec := &captured{}`,并把下面 `cap.record(r)` / `cap.snapshot()` 一并改名。

#### M-4 T2.7 依赖了「参考实现之外」的额外行为,耦合点没写进代码

- **文件:行**:`internal/pool/authrefresh/authrefresh_test.go:228-254`;`internal/pool/authrefresh/authrefresh.go:127-133`
- **问题**:这条用例断言 `err.Error()` 里不含 `x@example.com`,而 `internal/auth` 的 `sanitizeBody`(`internal/auth/errors.go:19-20`)**不脱敏 `email` 字段** ⇒ 这条断言只有靠桥包这一层才成立(实施者在报告 §三 用第三条变异证明了这点,证据成立)。但代码里没写明「T2.7 依赖 `redactCredentials`」,将来若有人按顾虑 1 的说法删掉 `redactCredentials`,会只删一半 ⇒ T2.7 变红,容易被误当成「测试写错了」而去改断言。
- **建议改法**:在 `redactCredentials` 的注释里加一句「⚠️ T2.7 断言了邮箱也不在错误文本里 —— `internal/auth` 的 `sanitizeBody` 不脱敏 `email` 字段,这一层是唯一的兜底 ⇒ 删本函数必须同步放宽 T2.7」。

#### M-5 空 token 的错误文案不区分缺哪一个

- **文件:行**:`internal/pool/authrefresh/authrefresh.go:87`(`errors.New("续期响应里没有新 token")`)
- **问题**:池侧那道守卫的文案是「续期结果里没有新 token」(`internal/pool/refresh.go:268`),两条文案不同是对的(报告 §九·9 靠这个分辨是哪一道拦的)。但桥包这道不说是缺 access 还是缺 refresh,排查时要多读一层。
- **建议改法**(可选):`authrefresh.go:87` 改成 `fmt.Errorf("续期响应里没有新 token(access=%t refresh=%t)", resp.AccessToken != "", resp.RefreshToken != "")` —— 只带布尔,不带值。

#### M-6 空 device id / 空 proxy 的情况桥包不校验(实际不可达,记一笔)

- **文件:行**:`internal/pool/authrefresh/authrefresh.go:44-53`
- **问题**:`acc.DeviceID` 为空时 `internal/auth` 会**每次生成一个新 UUID**(`internal/auth/auth.go:105-107`)⇒ 等于「换设备 id」;`acc.ProxyURL` 为空则直连 ⇒ 出口 IP 变了。L12 说「换设备 id 等于换了一台设备登这个号」。
- **为什么只是 Minor**:存储层已经挡住了空 device_id(`internal/pool/sqlite/sqlite.go:282` 与 `:366` 都直接报错「设备 id 不能为空」)⇒ 库里的账号不可能为空。
- **建议**:入账本即可(将来若允许手工导入空 device id 的账号,这里要补守卫)。

---

## 五、实施者的三条顾虑 —— 逐条裁决

### 顾虑 1:桥包侧新增 `redactCredentials`(参考实现没有)—— **裁决:保留**

**理由**:
1. 它是**池侧契约明写的要求**,不是凭空加的:`internal/pool/refresh.go:52-53`「实现方必须保证返回的 error 里不含 token / cookie / 邮箱 —— 调用方会把它写进巡检报告」;池侧 `internal/pool/refresh.go:177` 正是 `Reason: err.Error()` ⇒ 桥包的错误文本**确实**会落到报告里。参考实现在这一点上**不满足**池侧契约:`internal/auth` 的 `sanitizeBody` 只脱敏具名字段(`password|access_token|refresh_token|token|cookie|totp|otp|...`),**不含 `email`**,自由文本(`message` / `error_description`)里的邮箱与 token 原样漏出。
2. 实现者用证据证明了这一点(报告 §三 第三条变异:清空凭据清单后错误文本里露出 `RT1` 与 `x@example.com`)—— 我复核了这条变异成立(探针三号:清空后 `error_description` 里的 `RT1` 与邮箱确实原样出现)。
3. **它没有引入新问题**:
   - 错误链:`redactedError` 带 `Unwrap` ⇒ `errors.As(err, &apiErr)` 仍能拿到 `*auth.APIError`(我实测过:status=400、code=`unsupported_grant_type` 都能取到);
   - 类型断言:直接 `err.(*auth.APIError)` 会失效,但**全仓没有任何调用方这么断言**(池侧只吃 `err.Error()`),`errors.As` 是仓库既有写法(`internal/auth/errors.go` 自己就是用 `errors.As` 举例);
   - 分类不受影响:`deadCode(err)` 在脱敏**之前**调用(`authrefresh.go:74`),判死集合没变;
   - 性能/复杂度:每账号 3 次 `strings.ReplaceAll`,可忽略。
4. 它是**局部**兜底,不越界:没改 `internal/auth`(brief 明令),没碰事务,没动死码表。

**附带的账本要求**:按 M-1 补上 `acc.ProxyURL`;按 M-2 把「按值抹的局限 + 权威修法在 `internal/auth`」记进账本并建议另开一卡。

### 顾虑 2:`deadCode` 改成单一兜底出口 —— **裁决:保留(而且是 brief 逼出来的必要改动,不是等价性偏好)**

**理由**:
1. **语义逐条等价,我逐条核过**:参考实现是「`errors.As` 失败 ⇒ 提前 `return "", false`」+「末尾 `return "", false`」两处兜底;现在是「`errors.As` 成功 ⇒ 进 switch,不命中就落到底部」+「底部一个 `return "", false`」。**判死集合完全相同**:{400 ∩ (`refresh_token_invalidated`|`invalid_grant`)} ∪ {403 ∩ `account_deactivated`},既没扩大也没缩小。
2. **这个结构恰恰是 brief 的 P313-M9 能落地的前提**:M9 要求「default 分支返回死」**一条**变异同时打红 T2.6 与 T2.5;而 T2.6 的网络错**根本不是 `APIError`**,在参考实现的两出口结构里,只改末尾那处根本碰不到「`errors.As` 失败」的早退路径 ⇒ **参考实现做不到 brief 写的那条变异**。单一出口把两条路径汇到一处,M9 才成立。所以这是**照 brief 走**,不是擅自偏离。
3. **我独立复核了两条变异**(临时改代码 + 跑测试 + 用备份副本还原,已确认工作区回到干净状态,`git status --porcelain` 为空):
   - **P313-M8**(给 5xx 加判死分支,锚点 `\t\tcase 400:` 命中次数 = 1)⇒ **只红 T2.5**,红因 `RefreshTokens() error = nil, want an error` ⇒ 与 brief 写的红因「系统故障被当成账号死亡」逐字对得上 ✅;
   - **P313-M9**(末尾兜底改成返回死,锚点 `return "", false` 命中次数 = 1)⇒ **红 T2.5、T2.6**(红因同为 `error = nil, want an error`,与 brief 一致),**外加 T2.7 也红**。
   - 关于 T2.7 额外变红:**这不是矛盾,也不替它圆场** —— T2.7 用的是 400 `unsupported_grant_type`(不在死码表里 ⇒ 本该是系统级失败),在这条变异下同样被归到「分不出来的错 ⇒ 当死」,**与 brief 给 M9 写的红因是同一类别**。也就是说,实现者的变异比 brief 预期的更强(覆盖集合是 brief 的超集),brief 点名要求的 T2.5/T2.6 两条红因一字不差。**如实记录在此,供协调方知悉**。

### 顾虑 3:T2.1 的 `oai-did` 只能从 cookie jar 断言 —— **裁决:接受(这是补充说明 1 自己规定的口径),残余风险入账本**

- 补充说明 1 已经明确要求「不要去假服务器那儿找 cookie」,实施者一字不差照做(`authrefresh_test.go:82-110`)。
- 断言的**实际强度**比看上去强:`auth.NewClient` 在 `cfg.DeviceID == ""` 时会**随机生成 UUID**(`internal/auth/auth.go:105-107`)⇒ 若桥包漏传 `acc.DeviceID`,`c.Cfg.DeviceID` 就不会等于账号的 device id,断言必红;而 cookie 的值正是 `c.Cfg.DeviceID` ⇒ 「账号的 device id 一路流到 cookie jar」这件事**是被守住的**。
- **残余风险**:「请求真的带上了这个 cookie」没有端到端验证 —— 根因是 cookie 的 Domain 是 `.openai.com` 而假服务器是 `127.0.0.1`,**离线约束下无解**(要端到端就得让假服务器挂在 `*.openai.com` 下)。这条风险落在 `internal/auth` 的请求构造上(登录那条路另有覆盖),不进本卡的账本主线;作为 Minor 记一笔即可。
- ⚠️ 与之相关的一个真实后果:**桥包侧「假服务器真的带上了 oai-did」不可验证 ⇒ 同理,「假服务器真的收到了账号自己的代理流量」也不可验证**(代理是不可达的假地址)—— 只能验到 `c.Cfg.Proxy`。这一点实施者没单独提,但与顾虑 3 同源,一并记入账本。

### 其余顾虑的处置

| 顾虑 | 裁决 |
|---|---|
| §九·4 `ctx` 用不上 | **已知下游义务**(brief §七·4 原文),本卡照实现且注释写明了原因 ⇒ 无需新账本条目,等 `internal/auth` 加带 ctx 的入口那张卡 |
| §九·5 每号新建客户端 | **已知下游义务**(brief §七·5)⇒ 无需新账本条目 |
| §九·6 并发轮换竞态(前一个写库失败 ⇒ 下一个被判死) | **已知下游义务**(brief §七·2,P5 的租约/CAS 认领)⇒ 无需新账本条目;实施者留痕的做法正确 |
| §九·7 状态机不区分 400/403 | **是设计**(L14/L18:`last_error` 只落 `refresh_failed` 短标签,具体码在报告的 `Deaths` 里)⇒ 不是缺陷,无需账本条目 |
| §九·8 脱敏只按值抹 | **记账本**(见 M-2),并建议另开一卡改 `internal/auth` |
| §九·9 两道空 token 守卫 | **是设计**(双保险),但桥包那道**缺测试** ⇒ 见 I-1 |
| §九·10 报告写不出自己的 SHA | 无异议;协调方可在卡片 `commit:` 字段补 `ff01f9d,46a4cc1` |

---

## 六、⚠️ 无法从 diff 判定(需要跨任务 / 未改动代码的上下文)

以下各点我**读到了未改动的源码**才敢下结论,已逐条核对;列在这里是为了让协调方知道哪些结论依赖 diff 之外的上下文:

1. **`auth.APIError` 的形状与 `Code` 取值顺序** —— `internal/auth/errors.go:117-167`。T2.3/T2.4/T2.5 的假服务器响应体是按这份实现反推的 ⇒ 三个码解析正确(`refresh_token_invalidated` / `account_deactivated` / `server_error`)。
2. **`internal/auth` 只校验 `access_token` 不校验 `refresh_token`**(`internal/auth/refresh.go:90-92`)⇒ 补充说明 8 说的那条链真能走通 ⇒ 桥包那道守卫是必要的(不是重复实现)。
3. **池侧怎么消费桥包的 error** —— `internal/pool/refresh.go:177`(`Reason: err.Error()`)与 `:52-53`(契约要求 error 里不含凭据)⇒ 这是 `redactCredentials` 存在的**直接依据**。
4. **池侧已有同样的空 token 守卫**(`internal/pool/refresh.go:267-269`)⇒ I-1 里我说「影响面不到 Critical」的依据。
5. **`internal/auth.NewClient` 在构造期不发网络请求**(`browserfp.Generate` / `pkce.New` / `sentinel.NewClient` 都是本地)⇒ 「测试全部离线」成立。
6. **cookie jar 的行为**(`internal/httpclient/bogdanfinn/tls_client.go:173-191` + `internal/auth/auth.go:199-209`)⇒ T2.1 的断言方式与「假服务器收不到 oai-did」成立。
7. **存储层挡空 device_id**(`internal/pool/sqlite/sqlite.go:282` / `:366`)⇒ M-6 只是理论风险。
8. **本卡不与池侧形成 import cycle**:`internal/auth` 不 import `internal/pool`;`internal/pool` 不 import `internal/auth`(只有桥包同时 import 两边)⇒ L2 成立。
9. **生产接线不在本卡**:`Refresher.BaseURL` 留空 ⇒ 打 `auth.openai.com`;挂到进程是 P4-1 的活 ⇒ 本卡不背这条。
10. **分布式多节点并发续期**(brief §七·2)—— 本卡无法判定,归 P5。

---

## 七、我做的独立验证(探针)

**没有重跑实施者的测试来代替读代码**;只跑了针对性探针,探针文件已删除,工作区已确认干净(`git status --porcelain` 为空、`git diff --stat` 为空)。

| 探针 | 目的 | 结果 |
|---|---|---|
| `git show :<file> \| gofmt -d`(两个文件) | 索引格式 | 都为空 ✅ |
| 全角标点扫描(两个文件) | 注释标点风格 | `，：；（）` 出现 0 次 ✅ |
| `go vet ./internal/pool/authrefresh/` | 静态检查 | 通过 ✅ |
| 探针 1:假服务器 200 只回 `access_token` | 桥包空 token 守卫是否真生效 | `err="续期响应里没有新 token"`、`Dead=false` ⇒ 生效,但**提交的测试集里没有这条** |
| 探针 2:`acc.RefreshToken=""` | 桥包是否越界判死 | `err="auth: refresh token is empty"`、`Dead=false` ⇒ 不判死 ✅,但**提交的测试集里没有这条** |
| 探针 3:脱敏后 `errors.As` | 错误链是否丢 | 仍拿到 `*auth.APIError`(status=400, code=`unsupported_grant_type`)✅ |
| 变异 P313-M8(自备备份副本改 + 还原) | 独立复核红因 | 只红 T2.5,红因 `error = nil, want an error` ⇒ 与 brief 一致 ✅ |
| 变异 P313-M9(自备备份副本改 + 还原) | 独立复核红因 | 红 T2.5 / T2.6 / T2.7,T2.5·T2.6 红因与 brief 一致,T2.7 为同类超集 ⚠️(已如实记录) |
| `grep` 凭据/域名/`time.Sleep` | 全局约束 | 无真实凭据、无 `time.Sleep`、无真实域名调用 |

---

## 八、总体结论

- **规格符合性 ✅** / **代码质量 ❌**
- Critical **0**,Important **1**,Minor **6**
- **需要进 fix 循环**:但**只需补两条测试**(I-1:`TestRefresherTreatsMissingRefreshTokenAsSystemFailure` 与 `TestRefresherDoesNotJudgeEmptyRefreshToken`,外加一条针对 `authrefresh.go:86` 的变异自证),**生产代码不需要改**;M-1(补 `acc.ProxyURL`)是可选的一行改动。
- 顾虑 1 / 2 的裁决都是「**保留**」;顾虑 3 接受并入账本。
