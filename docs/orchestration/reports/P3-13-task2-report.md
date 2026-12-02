# P3-13 Task 2 报告 —— 桥包 `internal/pool/authrefresh`

- **卡片**:`docs/orchestration/tasks/P3-13.md`(状态字段**未改**,由协调方统一改写)
- **Task**:Task 2(桥包)。Task 1(池侧)已完成并通过评审(BASE = `746d534`),**未改动 Task 1 的任何文件**。
- **brief**:`.superpowers/sdd/2026-12-02-p3-13-refresh-worker/task-2-brief.md`
- **commit**:`ff01f9d` —— `feat(pool): 桥包 internal/pool/authrefresh —— 把 auth 的续期接到账号池上`
  (报告文件本身是紧随其后的那一个提交,见 `git log --oneline -2`)
- **工作目录**:`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
- **状态**:`DONE_WITH_CONCERNS`
  —— 实现与 brief 一致、测试全绿、变异自证通过;
  **顾虑集中在「相对参考实现做了两处改动」**(见 §九·1 与 §九·2),请协调方裁决。

> ⚠️ **fix 轮 1 已完成**(评审 I-1 / M-1 / M-3 / M-4),见文末「fix 轮 1」一节;
> 评审对 §九·1 / §九·2 的裁决都是「保留」⇒ 这两处未改。

---

## 一、改了什么

只动了 brief 允许的三个文件(报告文件本身除外):

| 文件 | 改动 | 为什么 |
|---|---|---|
| `internal/pool/authrefresh/authrefresh.go`(**新建,+165**) | `Refresher` / `NewRefresher` / `(*Refresher).RefreshTokens` / `(*Refresher).newClient` / `deadCode` / `redactCredentials` / `redactedError` | 这是全仓的**第三个桥包**(另两个是 `internal/pool/errmap` 与 `internal/pool/imgquota`)。`internal/pool` 是「契约 + 状态机」,**不许** import `internal/auth`(L2)⇒ 必须有一个同时认识两边的包来实现 `pool.TokenRefresher` |
| `internal/pool/authrefresh/authrefresh_test.go`(**新建,+286**) | 8 条测试(T2.1~T2.8),包名 **`authrefresh`**(同包 ⇒ 能调未导出的 `newClient`) | brief §五 的测试表逐条落地;**全部指向 httptest 假服务器**,不碰 `auth.openai.com` / `chatgpt.com` |
| `docs/orchestration/reports/P3-13-task2-report.md`(**新建**) | 本报告 | 执行契约要求 |

**没有改**:`internal/pool/**`、`internal/auth/**`、`docs/orchestration/tasks/P3-13.md`、其它任何文件。
(`git show --stat ff01f9d` 只有上面那两个源文件。)

### 产出的符号

```go
// internal/pool/authrefresh

type Refresher struct {
    BaseURL string // 覆盖 auth 域根;留空用 auth.Base。测试必须指向 httptest 假服务器
}

func NewRefresher() *Refresher

func (r *Refresher) RefreshTokens(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error)
// ⚠️ 方法名与签名与 pool.TokenRefresher **完全一致**;
//    编译期用 `var _ pool.TokenRefresher = (*Refresher)(nil)` 钉住(改了就编译不过)。

func (r *Refresher) newClient(acc pool.Account) (*auth.Client, error)
// 「账号 → auth 客户端」的**唯一**映射(不复制第二份)。
```

### 行为要点(逐条对应 brief)

| brief 的条款 | 落在哪 | 怎么落的 |
|---|---|---|
| L12 续期走账号自己的代理与设备 id | `newClient` | `auth.Config{Proxy: acc.ProxyURL, DeviceID: acc.DeviceID}` |
| L13 `err != nil` ⇒ 系统级失败;账号侧终态用 `(Dead=true, err=nil)` | `RefreshTokens` | 判死走 `pool.RefreshOutcome{Dead: true, Reason: code}, nil`;其余错误一律 `return pool.RefreshOutcome{}, err` |
| L17 分类规则只在桥包里一份 | `deadCode` | 只有 400 `refresh_token_invalidated` / `invalid_grant` 与 403 `account_deactivated` 算死 |
| 协调方补充说明 8 桥包侧也要校验新 rt 非空 | `RefreshTokens` | `resp.AccessToken == "" \|\| resp.RefreshToken == ""` ⇒ **系统级失败**(不是 `Dead`),错误文本不带 token 值 |
| 「账号没有 refresh_token」**不在桥包判** | —— | 桥包只管「拿着凭据去换」;空 rt 的判死在池侧(L11) |
| 错误信息里不回显凭据 | `redactCredentials` | 见 §九·1(**这是相对参考实现的新增**) |

---

## 二、测试(T2.1~T2.8)

全部 `go test ./internal/pool/authrefresh/ -count=1` 通过;**没有 `time.Sleep`**;
**没有任何一个测试访问真实域名**(假服务器是 `httptest`,host 是 `127.0.0.1`)。

| 编号 | 测试函数 | 断言的是什么 | 结果 |
|---|---|---|---|
| T2.1 | `TestRefresherUsesAccountDeviceIDAndProxy` | ① `c.Cfg.DeviceID == acc.DeviceID`;② `c.Cfg.Proxy == acc.ProxyURL`(假代理 `http://127.0.0.1:18080`,语法合法但不可达 —— `auth.NewClient` 只做 `Normalize`+`SetProxy`+`GetProxy` 核对,**不会**去连它);③ `c.HTTP.GetCookies("https://auth.openai.com")` 里能找到 `oai-did`,且 `Value == acc.DeviceID` | ✅ PASS |
| T2.2 | `TestRefresherReturnsRotatedTokens` | 假服务器回 `{"access_token":"AT2","refresh_token":"RT2"}` ⇒ `outcome.AccessToken == "AT2"`、`outcome.RefreshToken == "RT2"`(是**新值**)、`Dead == false`、`err == nil` | ✅ PASS |
| T2.3 | `TestRefresherMarksDeadOnInvalidatedRefreshToken` | 400 + `{"error":"invalid_grant","error_reason":"refresh_token_invalidated"}` ⇒ `Dead == true`、`Reason == "refresh_token_invalidated"`、**`err == nil`**(不是系统级失败) | ✅ PASS |
| T2.4 | `TestRefresherMarksDeadOnDeactivatedAccount` | 403 + `{"error":{"code":"account_deactivated","message":"..."}}` ⇒ `Dead == true`、`Reason == "account_deactivated"`、`err == nil` | ✅ PASS |
| T2.5 | `TestRefresherTreatsServerErrorAsTransient` | 500 + `{"error":{"code":"server_error"}}` ⇒ **`err != nil`**、`Dead == false`、outcome 里没有 token | ✅ PASS |
| T2.6 | `TestRefresherTreatsNetworkErrorAsTransient` | 先起 httptest 再 `Close()` ⇒ 连不上 ⇒ **`err != nil`**、`Dead == false` | ✅ PASS |
| T2.7 | `TestRefresherErrorTextCarriesNoCredentials` | 假服务器**把凭据原样回显**在响应体里(`refresh_token` / `access_token` 具名字段 + `error_description` 里的自由文本 `RT1` + `email`)⇒ 断言 **`err.Error()`** 里不含 `RT1` / `AT2` / `x@example.com`。断言落在 `err.Error()` 上,不是 `Raw`(`Raw` 是未脱敏的原始体,那里出现 token 是对的) | ✅ PASS |
| T2.8 | `TestRefresherHitsFakeServerOnly` | 假服务器**确实**收到 `POST /api/accounts/oauth/token`(证明 `BaseURL` 覆盖生效 ⇒ 测不到真服务器);请求体里 `refresh_token == "RT1"`、`grant_type == "refresh_token"` | ✅ PASS |

### 假服务器的错误体形状(协调方补充说明 4)

按真实形状回,`auth.APIError.Code` 的取值顺序(`error` → `error_reason`/`error_detail`/`reason` 覆盖)已核对:

| 场景 | HTTP | 响应体 | 解析出的 `Code` | 用在 |
|---|---|---|---|---|
| 凭据被作废 | 400 | `{"error":"invalid_grant","error_reason":"refresh_token_invalidated"}` | `refresh_token_invalidated` | T2.3 |
| 账号被停用 | 403 | `{"error":{"code":"account_deactivated","message":"..."}}` | `account_deactivated` | T2.4 |
| 服务端抖了 | 500 | `{"error":{"code":"server_error"}}` | `server_error`(**不判死**) | T2.5 |
| 凭据回显 | 400 | `{"error":"unsupported_grant_type","error_description":"upstream echoed RT1",...}` | `unsupported_grant_type`(不在死码表里 ⇒ 系统级失败) | T2.7 |

### 完工前的全仓验证

```
go build ./...      # ✅
go vet ./...        # ✅
go test ./... -count=1   # ✅ 23 个包全绿(internal/pool/authrefresh 0.2s)
```

### 格式(验格式看索引)

```
git show :internal/pool/authrefresh/authrefresh.go     | gofmt -d   # 空
git show :internal/pool/authrefresh/authrefresh_test.go | gofmt -d   # 空
```

### 提交

`git add internal/pool/authrefresh/authrefresh.go internal/pool/authrefresh/authrefresh_test.go`
+ `git commit -F <msgfile> -- <两个显式路径>` ⇒ **没有用 `git add -A`**;提交信息末尾带
`Co-Authored-By: Claude Code <noreply@anthropic.com>`。

---

## 三、变异自证

⚠️ **全程没用 `git checkout --`**。还原方式:`cp` 一份 pristine 副本回去 + `md5sum` 校验。
每条变异**先打印锚点命中次数**,命中数 ≠ 1 立即中止(两条都是 1)。

pristine 副本:`/tmp/p313/authrefresh.go.pristine`,md5 = `10766a36067ca5b36af7f7cbd62ff8e6`
(与工作区文件在变异前一致)。

### P313-M8 —— 桥包里把 5xx 也当成 dead

- **变异描述**:在 `deadCode` 的 `switch e.Status` 里给 5xx 加一条判死的分支
  (`case 400:` 之前插入 `case 500: return "server_error", true`)。
- **锚点**:`\tcase 400:` —— **命中次数 = 1**(先打印,再改)。
- **变红的测试**:`TestRefresherTreatsServerErrorAsTransient`(**T2.5**)。
- **红因**:`500 server_error` 被判成账号侧终态 ⇒ `RefreshTokens` 返回 `(Dead=true, err=nil)`;
  而 T2.5 断言的是 **`err != nil`** ⇒ 报 `RefreshTokens() error = nil, want an error`。
  **这正是「系统故障被当成账号死亡」** —— 一个好号被误判死是不可逆的损失。
- **还原**:`cp /tmp/p313/authrefresh.go.pristine internal/pool/authrefresh/authrefresh.go`;
  还原后 `md5sum` = `10766a36067ca5b36af7f7cbd62ff8e6`,与 pristine 一致 ✅。

### P313-M9 —— `deadCode` 的 default 分支返回「死」

- **变异描述**:把 `deadCode` 末尾的兜底 `return "", false` 改成 `return "unknown_error", true`
  ⇒ **分不出来的错一律当死**。
- **锚点**:`return "", false` —— **命中次数 = 1**(先打印,再改)。
  ⚠️ 为了让这一条变异**一处**改完就能同时覆盖「不是 APIError 的错」与「码不在表里的 APIError」,
  `deadCode` 的结构写成了**单一兜底出口**(见 §九·2,语义与参考实现完全相同)。
- **变红的测试**:`TestRefresherTreatsServerErrorAsTransient`(**T2.5**)、
  `TestRefresherTreatsNetworkErrorAsTransient`(**T2.6**)、`TestRefresherErrorTextCarriesNoCredentials`(**T2.7**)。
  - T2.5 / T2.6 红因:500 与「连不上」都被判成账号侧终态 ⇒ `err == nil`,而两条用例都断言 `err != nil`。
    **网络抖一下就把好号打死** —— 与 brief 的预期红因一致。
  - T2.7 红因:**比 brief 预期多红一条**。T2.7 用的是 400 `unsupported_grant_type`
    (不在死码表里 ⇒ 本该是系统级失败),在这条变异下也被判死 ⇒ `err == nil`。
    这是**变异更强**的体现,不是用例写错了。
- **还原**:同上(`cp` pristine + `md5sum` 校验)✅。

### 额外交的一条变异(不是 brief 要求的,用来证明 §九·1 的守卫是**承重**的)

- **变异描述**:把 `redactCredentials` 里的凭据清单清空(`[]string{acc.Email, acc.RefreshToken, acc.AccessToken}`
  ⇒ `[]string{}`),等于**不做**桥包侧的脱敏。
- **锚点**:`for _, secret := range []string{acc.Email, acc.RefreshToken, acc.AccessToken}` —— **命中次数 = 1**。
- **变红的测试**:`TestRefresherErrorTextCarriesNoCredentials`(**T2.7**)。
- **红因**:错误文本里漏出了自由文本中的 token 值:
  `error text leaks "RT1": auth: /api/accounts/oauth/token status 400: unsupported_grant_type: {"error":"unsupported_grant_type","error_description":"upstream echoed RT1","refresh_token":"***","access_token":"***","email":"x@example.com"}`
  —— 注意 `"refresh_token":"***"` 是 `internal/auth` 的具名字段脱敏做的,
  而 `error_description` 里的 `RT1` 与 `email` 字段**只有桥包侧能挡**。
- **还原**:`cp` pristine + `md5sum` 校验 ✅。

---

## 四、端到端链路里的位置

Task 1 已经把 1/2/4/5/6 步做完了,本卡只提供第 3 步里的 `refresher`:

1. 上游 401 ⇒ `errmap.Map` ⇒ `need_refresh`(P3-8,不在本卡)。
2. `RefreshWorker.Sweep` ⇒ `store.ListByStatus(ctx, [need_refresh], limit)`(Task 1)。
3. **本卡**:`refresher.RefreshTokens(ctx, acc)`(事务外发网络请求)——
   - 空 `refresh_token` ⇒ 池侧直接判死(不调 refresher,L11);
   - 成功 ⇒ 返回新的 access / refresh token;
   - 账号侧终态 ⇒ `Dead = true`;
   - 系统级失败 ⇒ `err != nil` ⇒ **状态不动**,记 `Failures`,继续下一个。
4~6. 池侧事务内:重读 → 确认还是 `need_refresh` → `SetTokens` + `TriggerRefreshSucceeded` + `SetStatus(fresh)`
   / `TriggerRefreshFailed` + `SetStatus(dead)`(Task 1,本卡没碰)。

**接线不在本卡**:P4-1 要 `go worker.Run(ctx, report)` 把工作者挂起来。

---

## 五、下游义务(brief §七,本卡没有改变任何一条)

1. **P4-1(网关)**:`go worker.Run(ctx, report)` 挂起来 —— 本卡只交付库。
2. **P5(分布式)**:多节点并发续期同一个号要用**租约 / CAS 认领**;
   本卡的守卫(L8)只挡得住「另一个 worker 已经改完状态」这一种。
3. `access_token` 的到期时刻没落库 ⇒ 想做「提前续期」得先加列(另开一张卡)。
4. ⚠️ **续期请求不可取消**:`internal/auth` 的 `Refresh` 不吃 ctx ⇒
   `RefreshTokens` 收下 `ctx` 但**用不上**(代码里写明了 `_ = ctx` 与原因)。
   要可取消得给 `internal/auth` 加一个带 ctx 的入口(另开一张卡)。
5. 每个号每次续期都**新建一个 auth 客户端**(TLS 客户端 + PKCE + sentinel)⇒ 批量大时浪费。

---

## 六、池侧接口够不够用

**够用,不需要改 `internal/pool`。** 本卡从池侧只用到:
`pool.Account` 的 `ProxyURL` / `DeviceID` / `RefreshToken` / `Email` / `AccessToken`,
`pool.TokenRefresher` 与 `pool.RefreshOutcome`(两个都已导出)。
⇒ **没有「池侧接口不够用」需要交协调方裁决的事项。**

---

## 七、没做的事(brief「明确不做」)

- **不重新登录**(二次登录会吊销该账号其它会话的 token)。
- **不判「账号没有 refresh_token」**(池侧的决策,L11)。
- **不改 `internal/auth`**(不给 `Refresh` 加 ctx、不加客户端缓存)。
- **不做提前续期**(没有 token 到期时刻可依据)。
- **不接线到 `cmd/regtest` / 网关**(P4-1 的活)。
- **不实现手机短信验证码**。
- **不改 `internal/pool` 的任何文件**。

---

## 八、凭据卫生自查

| 检查项 | 结果 |
|---|---|
| 代码 / 测试 / 文档里有真实邮箱、密码、token 吗 | **没有**。占位值只有 `x@example.com` / `RT1` / `RT2` / `AT1` / `AT2` / `device-under-test` / `http://127.0.0.1:18080` |
| 测试会打到真实域名吗 | **不会**。8 条测试全部指向 `httptest` 假服务器(`127.0.0.1`) |
| 错误文本里会回显凭据吗 | 不会 —— `internal/auth` 的具名字段脱敏 + 桥包侧按「账号自己的凭据」抹值(§九·1) |
| `pool.RefreshOutcome` 里有邮箱吗 | 没有 —— 四个字段原样用(`AccessToken` / `RefreshToken` / `Dead` / `Reason`) |
| `Reason` 里塞上游原文了吗 | 没有 —— `Reason` 只放短标签(`refresh_token_invalidated` / `account_deactivated`) |
| 测试里有 `time.Sleep` 吗 | 没有 |
| 注释风格 | 中文;句号全角 `。`,逗号 / 冒号 / 分号 / 括号半角 |
| 临时辅助工具提交了吗 | 没有。变异用的 pristine 副本与提交信息文件都在仓库外,已删 |

---

## 九、顾虑

1. **【要裁决】桥包侧新增了 `redactCredentials`(参考实现里没有)。**
   理由:brief 的硬要求是「错误信息里不回显凭据(token / cookie / 邮箱一律不进错误文本)」,
   而 `internal/auth` 的 `sanitizeBody` **只对具名字段**脱敏 ——
   上游把邮箱或 token 值塞进 `message` / `error_description` 这类自由文本时会原样漏出去
   (T2.7 的红因证据见 §三第三条变异)。
   影响面很小:① 只抹**这个账号自己的**三个值(邮箱 / refresh_token / access_token);
   ② **没有要抹的东西时原样返回原错误**(保住 `errors.As` 拿到 `*auth.APIError`);
   ③ 需要抹时返回一个带 `Unwrap` 的包装错误 ⇒ **错误链不丢**。
   如果协调方认为「不该在桥包里做这层」,删掉 `redactCredentials` 与它的两个调用点即可,
   T2.7 的断言要相应改成「只断言具名字段那一路」(即 §三第三条变异会变绿)。

2. **【要裁决】`deadCode` 的结构与参考实现有一处形状差异(语义完全相同)。**
   参考实现是「`errors.As` 失败 ⇒ 提前 `return "", false`」+「末尾 `return "", false`」两处兜底;
   本实现写成**单一兜底出口**(把 `errors.As` 成功与否都汇到末尾那一个 `return "", false`)。
   原因:P313-M9 要求「default 分支返回死」**一条**变异同时打红 T2.6 与 T2.5 ——
   而 T2.6 的网络错**根本不是 `APIError`**,只有单一出口才能一处改完覆盖两条路径。
   行为逐条等价(400/403 的判死规则、`invalid_grant` 算死、5xx 不算死,全部照抄)。

3. **T2.1 的 `oai-did` 断言按协调方补充说明 1 改了断言方式**:
   cookie 的 Domain 是 `.openai.com`,假服务器(host `127.0.0.1`)**收不到**它
   ⇒ 断言落在 `c.HTTP.GetCookies("https://auth.openai.com")` 上(从 cookie jar 里取)。
   这意味着**「假服务器真的带上了 oai-did」这件事没有被端到端验证** ——
   要验它得让假服务器挂在 `*.openai.com` 的域名下(离线做不了)。

4. **`ctx` 目前不生效**:`internal/auth` 的 `Refresh` 不吃 ctx(下游义务 §七·4)⇒
   批量大时**没法中途取消**。本卡照实现,已在代码注释与 §五 里写明。

5. **每个号每次续期都新建一个 auth 客户端**(TLS 指纹客户端 + PKCE 对 + sentinel 客户端)
   ⇒ 批量 20 时开销明显(下游义务 §七·5)。本卡按 brief「每个用例新建一个 Refresher」的要求做。

6. **`invalid_grant` 算死 ⇒ 有一个已知缺口**:两个 worker 并发续期同一个号时,
   后到的那个必然拿到 400 `invalid_grant`。池侧的事务内重读(L8)能挡住「前一个已经写库成功」的情况;
   但**若前一个写库失败**(下游义务 §七·2),号会带着一份**已被作废**的 refresh_token 留在 `need_refresh`
   ⇒ 下一轮会被判死。这属于 P5 的分布式认领问题,本卡无法解决,在此留痕。

7. **池侧的状态机不区分「400 凭据被作废」与「403 账号被停用」**:
   `TriggerRefreshFailed` 只落 `refresh_failed` 这个短标签,具体错误码只在报告的 `Deaths` 里
   (L14 / L18)。⇒ 从 `last_error` 看不出是「被作废」还是「被停用」,排查时要查巡检报告。

8. **`redactCredentials` 是按「值」抹的**:如果上游把凭据**拆开**回显(例如中间插一个空格),
   按值抹就挡不住。这是「不完美的兜底」,不是「完备的脱敏」——
   真正的完备脱敏得在 `internal/auth` 那一层做(本卡不改 `internal/auth`)。

9. **桥包与池侧的空 token 守卫是**两道**,不是一道**:池侧 `internal/pool/refresh.go` 有一道
   (`outcome.AccessToken == "" || outcome.RefreshToken == ""` ⇒ 系统级失败),
   桥包按协调方补充说明 8 又加了一道。两道的文案不同
   (池侧「续期结果里没有新 token」/ 桥包「续期响应里没有新 token」)
   ⇒ 报告里看到哪一句,就知道是哪一道守卫拦住的。

10. **本报告的 commit** 按仓库惯例没有写进正文(它自己写不出自己的 SHA) ——
    代码 commit 是 `ff01f9d`,报告 commit 是紧随其后的那一个(`git log --oneline -2` 的第二条)。

---

## 十、验收自查表

| brief 的硬要求 | 结果 |
|---|---|
| 测试全部离线(指向 httptest) | ✅ 8/8 |
| 真实凭据只走环境变量 / 命令行参数 | ✅ 代码 / 测试 / 文档里只有占位值 |
| 错误信息里不回显凭据 | ✅(具名字段由 `internal/auth` 脱敏,自由文本由桥包按值抹) |
| 注释中文;句号全角,逗号 / 冒号 / 分号 / 括号半角 | ✅ |
| 测试不许 `time.Sleep` | ✅ |
| `go build ./... && go vet ./... && go test ./... -count=1` 全绿 | ✅ |
| 格式看索引(`git show :<file> \| gofmt -d` 为空) | ✅ 两个文件都为空 |
| 提交用显式路径,绝不 `git add -A` | ✅ |
| 提交信息带 `Co-Authored-By` | ✅ |
| 临时辅助工具用完即删、不提交 | ✅(pristine 副本与提交信息文件在仓库外,已删) |
| 变异还原用 pristine 副本 + md5sum,全程不用 `git checkout --` | ✅ 三条变异都是 `cp` + `md5sum` 校验 |
| 每条变异先打印锚点命中次数,≠1 立即中止 | ✅ 三条都是 1 |
| 只改允许的三个文件 | ✅ |
| 卡片 `docs/orchestration/tasks/P3-13.md` 没动 | ✅ |

---

# fix 轮 1(任务评审后的修改)

- **评审**:`docs/orchestration/reports/P3-13-task2-review.md`(规格符合性 ✅ / 代码质量 ❌;
  Critical **0**、Important **1**、Minor **6**)
- **协调方的裁决**:顾虑 1(`redactCredentials`)**保留**、顾虑 2(`deadCode` 单一兜底)**保留**
  ⇒ 这两处**未改**。
- **fix 轮 1 的 commit**:`1d77d3b` —— `fix(pool): 补两条判死边界用例 + 代理口令脱敏(M-1 / M-3 / M-4)`
  (本节所在的报告提交是紧随其后的那一个,见 `git log --oneline -3`)
- **状态**:`DONE`

## 十一、fix 轮 1 改了什么

| 项 | 改法 | 改完后的位置 |
|---|---|---|
| **I-1(a)** 新增用例「上游 200 但没给 refresh_token ⇒ 系统级失败」 | 假服务器回 200 + `{"access_token":"AT2","token_type":"Bearer","expires_in":3600}`(真实上游形状,**故意没有** `refresh_token`)⇒ 断言 `err != nil`、`Dead == false`、`outcome.AccessToken == ""` 且 `outcome.RefreshToken == ""`、**错误文本里不含 `AT2` / `RT1` / `AT1` / 邮箱** | `internal/pool/authrefresh/authrefresh_test.go:292-324`(`TestRefresherTreatsMissingRefreshTokenAsSystemFailure`) |
| **I-1(b)** 新增用例「桥包**不判**『账号没有 refresh_token』」 | `acc.RefreshToken = ""` ⇒ 断言 `err != nil`、`Dead == false`、**错误文本里不含邮箱**、且错误文本含 `refresh token` 这个短语 ⇒ 证明错误来自 `internal/auth` 的 `auth: refresh token is empty`,**桥包没有自己去判死**(判死是池侧的 L11) | `internal/pool/authrefresh/authrefresh_test.go:325-356`(`TestRefresherDoesNotJudgeEmptyRefreshToken`) |
| **M-1** 代理口令可能进巡检报告 | `redactCredentials` 的凭据清单加上 `acc.ProxyURL` | `internal/pool/authrefresh/authrefresh.go:146` |
| **M-4** 耦合点没写进代码 | 在 `redactCredentials` 的注释里写明「**T2.7 断言了邮箱也不在错误文本里** —— `internal/auth` 的 `sanitizeBody` 不脱敏 `email` 字段,这一层是唯一的兜底 ⇒ 删本函数必须同步放宽 T2.7」;另补一句「代理地址也在清单里」 | `internal/pool/authrefresh/authrefresh.go:133-137` |
| **M-3** `cap` 遮蔽内置函数 | 测试里的 `cap := &captured{}` ⇒ `rec := &captured{}`,`cap.record` / `cap.snapshot()` 一并改名 | `internal/pool/authrefresh/authrefresh_test.go:359`、`:374` |

**没有改**:顾虑 1 / 顾虑 2(评审裁决保留)、M-2 / M-5 / M-6(协调方记进账本,明确不改代码)、
`internal/pool/**`、`internal/auth/**`、`docs/orchestration/tasks/P3-13.md`、brief 与方案文件。

### T2.7 顺带加的两条代理断言(M-1 的落地)

`TestRefresherErrorTextCarriesNoCredentials`(`authrefresh_test.go:229-290`)现在有三段:

1. **原有一段**(不变):假服务器把凭据原样回显 ⇒ `err.Error()` 里不含 `RT1` / `AT2` / 邮箱;
2. **新增一段**:账号带一个**带口令**的不可达代理 `http://user:pass@127.0.0.1:18080`
   ⇒ 请求在代理这一步就失败 ⇒ 断言错误文本里既没有 `user:pass`,也没有完整的代理地址;
3. **再新增一段**:直接调 `redactCredentials`(同包才调得到),喂一条**形状与 `internal/auth`
   那条 `proxy not applied (want %s, got %q)` 一致**的错误(`got` 是**未脱敏**的代理地址)
   ⇒ 断言出口处没有 `user:pass`、也没有代理地址。

⚠️ **为什么第 2 段不够**:实测(临时探针,已删)Go 的代理拨号错**只报 host:port**
(`dial tcp 127.0.0.1:18080: connectex: ...`),**本来就不带口令**
⇒ 光靠第 2 段,「把 `acc.ProxyURL` 从清单里删掉」这条改动**不会让测试变红**。
⇒ 第 3 段才是这条改动**承重**的地方:它把「错误文本里真的出现了代理地址」这个前提
直接造出来,清单里少一项就红。

## 十二、fix 轮 1 的变异自证

⚠️ 与上一轮一样:**全程没用 `git checkout --`**;还原用 **pristine 副本 `cp` 回去 + `md5sum` 校验**;
每条变异**先打印锚点命中次数**,命中数 ≠ 1 立即中止。

fix 轮 1 的 pristine 副本 md5 = `3cbf8ef0fc87a4c1fd44ac805516d08f`(变异前的工作区文件)。

### P313-M11 —— 把桥包侧的空 token 守卫整段删掉

- **变异描述**:删掉 `authrefresh.go` 里那三行
  (`if resp.AccessToken == "" || resp.RefreshToken == "" { return pool.RefreshOutcome{}, errors.New("续期响应里没有新 token") }`)。
- **锚点**:`\tif resp.AccessToken == "" || resp.RefreshToken == "" {` —— **命中次数 = 1**(先打印,再改)。
- **变红的测试**:`TestRefresherTreatsMissingRefreshTokenAsSystemFailure`(**T2.9**),**只有这一条**。
- **红因**:守卫没了 ⇒ 桥包把「上游 200 却没给 refresh_token」**当成功返回**
  ⇒ `RefreshTokens` 返回 `(outcome{AccessToken:"AT2", RefreshToken:""}, nil)`
  ⇒ 用例要的 `err != nil` 断言失败,报:
  `RefreshTokens() error = nil, want an error`
  (用例里「outcome 里没有 token」「错误文本不含 AT2」两条断言也随之失效 —— 因为压根没有错误文本。)
  ⇒ **红因就是「缺 refresh_token 被当成了成功」**,与 brief 要求的那条守卫直接对应。
- **还原**:`cp /tmp/p313f/authrefresh.go.pristine internal/pool/authrefresh/authrefresh.go`;
  还原后 `md5sum` = `3cbf8ef0fc87a4c1fd44ac805516d08f`,与 pristine 一致 ✅。

### 复跑 P313-M9(证明「空 rt 被判死」这个回归现在被守住了)

评审指出:上一轮跑 M9 时,「空 rt 被判死」这个回归**从提交的用例里溜过去了**
(只有临时探针抓住)。⇒ 本轮**用补完的用例集复跑同一条 M9**:

- **锚点**:`return "", false` —— **命中次数 = 1**。
- **变红的测试**:`TestRefresherTreatsServerErrorAsTransient`(T2.5)、
  `TestRefresherTreatsNetworkErrorAsTransient`(T2.6)、
  `TestRefresherErrorTextCarriesNoCredentials`(T2.7)、
  **`TestRefresherDoesNotJudgeEmptyRefreshToken`(T2.10)← 本轮新增的那条**。
- **红因**:M9 让「分不出来的错一律当死」⇒ 空 refresh_token 触发的
  `auth: refresh token is empty`(它**不是** `APIError`)也被归到「当死」
  ⇒ `RefreshTokens` 返回 `(Dead=true, err=nil)` ⇒ T2.10 断言的
  `err != nil` 与 `Dead == false` 双双失败,报 `RefreshTokens() error = nil, want an error`。
  ⇒ **这条正是评审说的「溜过去的那个回归」,现在被 T2.10 抓住了。**
- **还原**:`cp` pristine + `md5sum` 校验 ✅。

## 十三、fix 轮 1 的测试与验证

| 项 | 结果 |
|---|---|
| 用例总数 | **10 条**(原 8 条 + 新增 T2.9 / T2.10) |
| `go build ./...` | ✅ |
| `go vet ./...` | ✅ |
| `go test ./... -count=1` | ✅ 23 个包全绿(`internal/pool/authrefresh` 0.2s) |
| 索引格式 `git show :<file> \| gofmt -d` | ✅ 两个文件都为空 |
| 全角标点扫描(逗号 / 冒号 / 分号 / 圆括号) | ✅ 两个文件都是 0 次 |
| 测试离线 | ✅ 全部指向 httptest;新加的两条用例**连假服务器都不碰**(T2.10 的请求根本不发,T2.9 的假服务器只回一个 200) |
| `time.Sleep` | ✅ 没有 |
| 真实凭据 | ✅ 只有占位值(`x@example.com` / `RT1` / `RT2` / `AT1` / `AT2` / `device-under-test` / `http://user:pass@127.0.0.1:18080`) |
| 提交 | `git add <两个显式路径>` + `git commit -F <msgfile> -- <两个显式路径>`;**没有 `git add -A`**;带 `Co-Authored-By` |

### 新用例逐条对照

| 编号 | 测试函数 | 断言 |
|---|---|---|
| **T2.9** | `TestRefresherTreatsMissingRefreshTokenAsSystemFailure` | ① `err != nil`;② `Dead == false`;③ `outcome.AccessToken == ""` 且 `outcome.RefreshToken == ""`;④ 错误文本里不含 `AT2` / `RT1` / `AT1` / `x@example.com` |
| **T2.10** | `TestRefresherDoesNotJudgeEmptyRefreshToken` | ① `err != nil`;② `Dead == false`(**不许**替池侧判死);③ 错误文本里不含邮箱;④ 错误文本含 `refresh token` ⇒ 错误来自 `internal/auth` 的「refresh token is empty」;⑤(隐含)假服务器**没收到请求** —— handler 里 `t.Error` 会让用例失败 |

## 十四、fix 轮 1 的顾虑

1. **T2.10 断言「错误文本含 `refresh token`」依赖 `internal/auth` 的英文文案**
   (`auth: refresh token is empty`)。若将来 `internal/auth` 改了文案,这条断言会红
   ⇒ 那时该改的是断言的短语,不是桥包的行为(桥包只是把 auth 的错误原样交出去)。
2. **T2.9 与 T2.10 的红因都是「`err == nil`」** —— 因为坏掉的实现会把空 token 当成功。
   ⇒ 这两条用例守的是「**不许把上游没给全当成成功**」与「**不许越权判死**」两条边界,
   而**不是**某个具体错误文案。
3. **M-1 的第 2 段断言目前是「预防性」的**(Go 的代理拨号错本来就不带口令,见 §十一·T2.7 的说明)
   ⇒ 真正承重的是第 3 段(直接喂一条含代理地址的错误)。这是**已知**的测试强度分布,写在这里免得
   后人以为第 2 段能抓住「清单里少了 `acc.ProxyURL`」。
4. **`acc.ProxyURL` 现在也进脱敏清单**:如果上游错误文本里**恰好**出现了与代理地址相同的字符串,
   它会被抹成 `***` —— 这是有意的(宁可多抹),但要知道它不是「只抹代理口令」。
5. **M-2 / M-5 / M-6 仍未处理**(协调方明确记进账本、不在本轮范围)——
   特别是 M-2:脱敏仍是「按值抹」,上游把凭据拆开回显仍挡不住,权威修法在 `internal/auth` 那一层(另开一张卡)。
