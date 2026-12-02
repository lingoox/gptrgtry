# P4-3 Task 1 —— 令牌桶限流 **任务评审**(task-scoped gate)

- **卡片**：`docs/orchestration/tasks/P4-3.md`
- **需求书(brief)**：`.superpowers/sdd/2026-12-03-p4-3-rate-limit/task-1-brief.md`(附录 A = 方案全文)
- **实施报告**：`docs/orchestration/reports/P4-3-task1-report.md`
- **评审包**：`.superpowers/sdd/2026-12-03-p4-3-rate-limit/review-4a8afab..7a22fdc.diff`(BASE=`4a8afab` / HEAD=`7a22fdc`)
- **评审对象提交**：`3739e5b`(三个交付文件) + `7a22fdc`(实施报告)
- **评审者**：Task 1 任务评审者(独立实跑,未采信实施者自述)
- **评审结论**：**规格符合性 ✅** / **质量:Critical 1 / Important 1 / Minor 5** ⇒ **建议进 fix 循环**(Critical 见 §三·1)

> ⚠️ 评审期间协调方又提交了 `d4117b0`(卡片/账本/方案的订正),**不在本评审范围内**;本评审只针对 `4a8afab..7a22fdc`。
> ⚠️ 本评审**没有修改**被评审的三个文件(全程用仓库外 pristine 副本 `cp` 还原 + md5 比对,未用 `git checkout --`)。

---

## 一、规格符合性(逐条 ✅ / ❌)

### 1.1 交付范围 —— ✅

| 检查项 | 结果 | 证据 |
|---|---|---|
| 交付文件**只有**三个 | ✅ | `git show --stat 3739e5b` = `limiter.go`(301 行,新) + `limiter_test.go`(444 行,新) + `server.go`(+35/-5,改) |
| 报告单独一个提交 | ✅ | `7a22fdc` 只含 `docs/orchestration/reports/P4-3-task1-report.md`(549 行) |
| 未夹带别的文件 | ✅ | `git diff --name-only 4a8afab..7a22fdc` = 4 个文件(3 交付 + 1 报告) |
| 提交用显式 pathspec | ✅ | 两个提交的 tree 里只有上述路径(无 `git add -A` 的痕迹) |
| 提交信息带 `Co-Authored-By` | ✅ | `3739e5b` 与 `7a22fdc` 末尾都有 `Co-Authored-By: Claude Code <noreply@anthropic.com>` |
| 临时脚本/副本未提交 | ✅ | 评审者在 `D:/tmp/p43rev/` 复现了实施者的做法(仓库外、不在 `%TEMP%` 底下、跑完删掉);实施报告 §七 自查亦如此 |

### 1.2 四个「不许改」的方向 —— ✅(全部未被动过)

`git diff --name-only 4a8afab..7a22fdc -- <受保护路径>` 输出**为空**:

| 受保护路径 | 结果 |
|---|---|
| `internal/gateway/server_test.go` / `images_test.go` | ✅ 一字未动 |
| `internal/gateway/openai.go` / `openai_test.go` / `images.go` | ✅ 一字未动 |
| `internal/pool/**` / `internal/imgapi/**` / `internal/auth/**` | ✅ 一字未动 |
| `go.mod` / `go.sum` | ✅ 一字未动(`go.mod` 里没有 `golang.org/x/time` ⇒ **未引入新依赖**) |
| 卡片 `P4-3.md` / `status.json` / `README.md` / `.gitignore` | ✅ 在 `4a8afab..7a22fdc` 内未动 |

⇒ P4-1 / P4-2 的既有用例**原样绿**:评审者实跑 `go test ./internal/gateway/ -count=1 -v` ⇒ **64 条顶层用例全 PASS、0 FAIL**(报告 §二 声称 64 条,核对相符)。

⇒ `limiter_test.go` **没有重复定义** `server_test.go` 里已有的假件(`fixedNow`/`okFactory`/`postJSON`/`fakePool`/`fakeImageClient`/`assertNoSecrets`/`newTestServer`),新假件只有 `fakeClock`/`newFakeClock`/`testLimitCfg`/`newLimitedServer`/`postLimit`/`okClient` —— 与 brief §三 一致。

### 1.3 「照抄参考实现」—— ✅(逐字一致)

用脚本从 brief 附录 A 里抽出 §三·3.1 与 §5.4 两段 ```go 代码块,与**索引版**文件逐字节比对:

```
$ diff ref_limiter.go      idx_limiter.go      → IDENTICAL
$ diff ref_limiter_test.go idx_limiter_test.go → IDENTICAL
```

| 文件 | 与 brief 附录 A | 行数 |
|---|---|---|
| `internal/gateway/limiter.go` | ✅ **逐字一致** | 301 |
| `internal/gateway/limiter_test.go` | ✅ **逐字一致** | 444 |

⇒ 实施者没有「顺手优化」参考实现,也没有为了迁就测试改断言。

### 1.4 `server.go` 只有 §三·3.2 那三处 —— ✅

`git diff 4a8afab..7a22fdc -- internal/gateway/server.go` 逐块核对:

| §三·3.2 | 落点 | 结果 |
|---|---|---|
| ① `Server` 加 `limiter` / `rateLimitKey` | `server.go:72` / `server.go:74` | ✅ |
| ② `ServerOptions` 加两个字段 + `NewServer` 抄进 `Server`(`RateLimitKey == nil` ⇒ `defaultRateLimitKey`) | `server.go:88` / `server.go:92` / `server.go:107-109` / `server.go:117-118` | ✅ |
| ③ `handleImages` 在 `s.generateAll`(取号)**之前**插限流判定 | `server.go:157-160` | ✅ |

`git diff` 里另有一段是 gofmt 因新增字段名变长而做的**对齐调整**(`pool:`/`client:` 等),属机械格式化,非语义改动。

### 1.5 三个不对称口径 —— ✅(各有用例钉住)

| 口径 | 钉住它的用例 | 评审者核对 |
|---|---|---|
| ① 两层桶是 **AND**(per-key 与 global 都要放行) | T43.1(per-key 空 ⇒ 拒)+ T43.4(global 空 ⇒ 连「自己桶是满的」新 key 也拒) | ✅ 两个方向都有 ⇒ AND 成立 |
| ② 限流判定**在取号之前**(被限流的请求一个号都不领) | T43.15(`Acquire` 次数不变) | ✅ |
| ③ **拒绝时不扣令牌**(先看够不够,够才扣) | T43.5(白盒查 `l.buckets[key].tokens` 与 `l.global.tokens`) | ✅ |

### 1.6 桶容量校验 —— ✅

`LimiterConfig.validate()`(`limiter.go:144-152`)在 `NewLimiter` 与 `SetConfig` 两处都调用,两个 burst 都必须 `>= MaxImages(10)`;`withDefaults` 保证两个 rate 恒 `> 0`。
T43.8(构造期报错)+ T43.14(`SetConfig` 也拒非法配置)钉住。
⚠️ 机制上「rate > 0」是靠 `withDefaults` 静默填默认值实现的,不是返回 error —— 见 §三·4(Minor)。

### 1.7 T43.13 加严版 —— ✅

`limiter_test.go` 里的 `TestServerRateLimitedResponseHasRetryAfter` **同时**断言:
① 状态码是 `429`;② `Retry-After` 头存在;③ 是 `>= 1` 的整数 —— 即 brief §4.3 要求的**加严后版本**(不是「只查头」的旧版)。

### 1.8 九条变异的自证要求 —— ✅(**评审者独立复现 9/9**)

评审者**没有采信实施者自述**,在**评审者自己的工作区**按锚点重打了九条变异(锚点命中数 ≠ 1 立即中止 ⇒ 九条全是 **1**),
并用**仓库外**的 pristine 副本 `D:/tmp/p43rev/pristine/` `cp` 回去 + md5 比对还原:

| 编号 | 锚点命中 | 红因(评审者实跑) | 编译失败? | panic? | 还原后 md5 | 还原后 |
|---|---|---|---|---|---|---|
| **M1** | 1 | `第 4 次状态码 = 200,想要 429(按请求数收的话它会过)`(T43.10) | 否 | 否 | `73d653d8…` ⇒ 与变异前一致 | ✅ 绿 |
| **M2** | 1 | `global 桶空了还放行 ⇒ 全局层没生效`(T43.4)+ T43.5 | 否 | 否 | `b3fa3499…` ⇒ 一致 | ✅ 绿 |
| **M3** | 1 | `第一个调用应该放行`(T43.5,`limiter_test.go:178`)+ 连带 T43.1/2/3/4/9/10/12 | 否 | 否 | `f7962c20…` ⇒ 一致 | ✅ 绿 |
| **M4** | 1 | `每桶容量 < MaxImages 却造成功了`(T43.8)+ T43.14 | 否 | 否 | `aa875c79…` ⇒ 一致 | ✅ 绿 |
| **M5** | 1 | `过了 1 秒还进不去 ⇒ 令牌没补`(T43.2)+ T43.14 | 否 | 否 | `fe43b278…` ⇒ 一致 | ✅ 绿 |
| **M6** | 1 | `桶的个数 = 3,想要 <= 2`(T43.6)+ `闲置超时的桶 a 没被回收`(T43.7) | 否 | 否 | `befb6e38…` ⇒ 一致 | ✅ 绿 |
| **M7** | 1 | `超限的状态码 = 503,想要 429`(T43.9/T43.10/T43.12/T43.13/T43.15) | 否 | 否 | `c47aeefc…` ⇒ 一致 | ✅ 绿 |
| **M8** | 1 | `桶空了还放行`(T43.1)+ 连带 8 条 | 否 | 否 | `a003921f…` ⇒ 一致 | ✅ 绿 |
| **M9** | 1 | `429 响应没有 Retry-After 头`(T43.13) | 否 | 否 | `83be4447…` ⇒ 一致 | ✅ 绿 |

⇒ **九条全部是「断言失败」变红**(硬约束 #13 满足),**无编译失败、无 panic**;
每条的**主钉用例都在红**;还原后 md5 与变异前逐字节一致;还原后仍全绿。
⇒ 评审者独立跑出的 **9 个 md5 与实施报告 §四 汇总表里的 9 个 md5 逐个相同** —— 实施者的变异证据**可复现**。

### 1.9 全局约束逐条 —— ✅

| 约束 | 结果 | 证据 |
|---|---|---|
| 真实凭据只走环境变量 | ✅ | 三个文件里无邮箱/密码/token/TOTP/代理口令(扫 `password|secret|@gmail|Bearer <token>|eyJ` 等模式,零命中) |
| 测试全部离线 | ✅ | 三个文件里无 `chatgpt.com` / `auth.openai.com`;全部用 `httptest` |
| 不实现手机短信验证码 | ✅ | 未涉及 |
| 临时辅助工具用完即删、不提交 | ✅ | 交付范围里没有 |
| `core.autocrlf=true` ⇒ 验索引 | ✅ | `git show :internal/gateway/{limiter.go,limiter_test.go,server.go} \| gofmt -d` **三个都空**(0 行差异) |
| 注释中文、标识符英文、**句号全角、逗号冒号分号括号半角** | ✅ | 全角 `，：；（）` 在三个文件里**零命中**;全角 `。` 命中 63/33/40 处 |
| 错误信息不回显凭据 | ✅ | 限流文案是固定文案「请求过于频繁,请稍后再试」;`validate()` 的错误里只有数字 |
| 完工前 build/vet/test 全绿 | ✅ | 评审者独立实跑,见 §二 |
| 提交信息带 `Co-Authored-By` | ✅ | 两个提交都有 |
| 测试不许 `time.Sleep` | ✅ | `time.Sleep` 只出现在两处**注释里**;代码零使用(全部注入 `fakeClock`) |
| 变异必须是断言失败、不是编译失败 | ✅ | 9/9,见 §1.8 |
| 本卡不许引入新的第三方依赖 | ✅ | `go.mod` / `go.sum` 未改;令牌桶自己写 |

### 1.10 规格符合性总判定 —— **✅**

交付范围、逐字照抄、三处接线、不许改清单、三个不对称口径、桶容量校验、T43.13 加严版、九条变异自证、全局约束 —— **全部符合**。

---

## 二、评审者自己的实跑输出

### 2.1 基线环境

```
$ env | grep -i openai
EXIT=1 (无任何 OPENAI_* 变量)
```
⇒ 下面的每条命令**额外**显式剥掉 `OPENAI_API_KEY` / `OPENAI_ACCESS_TOKEN` / `OPENAI_BASE_URL` / `OPENAI_ORG_ID` / `OPENAI_ORGANIZATION`。

### 2.2 build / vet / test(评审者独立跑)

```
$ env -u OPENAI_* ... go build ./...
BUILD_EXIT=0
$ env -u OPENAI_* ... go vet ./...
VET_EXIT=0
$ env -u OPENAI_* ... go test ./... -count=1
ok  gptrgtry/cmd/regtest        0.557s
ok  gptrgtry/internal/auth      0.273s
ok  gptrgtry/internal/browserfp 0.669s
ok  gptrgtry/internal/fingerprint 0.654s
ok  gptrgtry/internal/gateway   0.397s
ok  gptrgtry/internal/httpclient 0.812s
?   gptrgtry/internal/httpclient/bogdanfinn [no test files]
ok  gptrgtry/internal/imgapi    0.470s
ok  gptrgtry/internal/mailbox   1.799s
?   gptrgtry/internal/mailbox/mailclient [no test files]
ok  gptrgtry/internal/pkce      0.646s
ok  gptrgtry/internal/pool      4.876s
ok  gptrgtry/internal/pool/authrefresh 0.236s
ok  gptrgtry/internal/pool/errmap 0.609s
ok  gptrgtry/internal/pool/imgquota 0.237s
ok  gptrgtry/internal/pool/sqlite 2.997s
ok  gptrgtry/internal/prooftoken 0.671s
ok  gptrgtry/internal/proxy     0.229s
ok  gptrgtry/internal/register  0.326s
ok  gptrgtry/internal/sentinel  0.334s
ok  gptrgtry/internal/so        0.527s
ok  gptrgtry/internal/totp      0.460s
ok  gptrgtry/internal/turnstile 0.742s
ok  gptrgtry/internal/util      0.571s
TEST_EXIT=0                      (22 个包全绿)
```

`go test ./internal/gateway/ -count=1 -v` ⇒ **64 条顶层用例 `--- PASS`、0 条 `--- FAIL`**(与实施报告 §二 的「64 条」相符)。

### 2.3 索引版 gofmt

```
$ git show :internal/gateway/limiter.go      | gofmt -d   → 空(exit=0)
$ git show :internal/gateway/limiter_test.go | gofmt -d   → 空(exit=0)
$ git show :internal/gateway/server.go       | gofmt -d   → 空(exit=0)
```

### 2.4 评审包与真实提交范围的一致性

```
$ git diff 4a8afab..7a22fdc | grep -E '^[+-]' | grep -vE '^(\+\+\+|---)' | md5sum
ea501d4ae44027407b954bcb01e61d61
$ grep -E '^[+-]' review-4a8afab..7a22fdc.diff | grep -vE '^(\+\+\+|---)' | md5sum
ea501d4ae44027407b954bcb01e61d61
```
⇒ 评审包的内容与真实提交范围**完全一致**(仅 hunk 上下文行数不同)。

### 2.5 还原与收尾

- 还原一律用**仓库外** pristine 副本 `cp` 回去(`D:/tmp/p43rev/pristine/`,不在 `%TEMP%` 底下),**全程未用 `git checkout --`**。
- 临时脚本、pristine 副本、探针仓库**跑完已删除**(`D:/tmp/p43rev/` 已移除)。
- 结束时 `git status --porcelain` **为空**,`git diff --stat HEAD -- internal/` **为空** ⇒ 被评审的三个文件与提交内容逐字节一致,未被评审过程污染。
- 本评审**没有**改卡片 / `status.json` / `README.md`,**没有**改被评审的三个文件。

---

## 三、任务质量

### Critical

#### C-1 `internal/gateway/limiter.go:174-179` + `221-246`(`evictIfNeeded`)—— **桶数到达上限后,新 key 的 per-key 限流被完全绕过**

**现象(评审者在**仓库外**副本上实测,未改动被评审文件):**

```go
// MaxBuckets=2, PerKeyBurst=10, PerKeyRate≈0, GlobalBurst 放开
l.Allow("k1", 1); l.Allow("k2", 1)      // 桶数 = 2 = MaxBuckets
for i := 0; i < 30; i++ { l.Allow("k3", 1) }
// 实测:放行 30 次(桶容量只有 10 ⇒ per-key 层已被绕过)
// 最终:桶数 = 2,k3 的桶**不在** map 里
```

**根因:**

1. `limiter.go:176` 建桶时只设了 `tokens` 与 `last`,**`lastUsed` 还是零值**;
2. `limiter.go:177-178` 立刻把新桶塞进 map 并调用 `evictIfNeeded`;
3. `limiter.go:226-230` 的闲置扫描判据是 `now.Sub(b.lastUsed) >= l.cfg.IdleTTL` —— 对 `lastUsed` 为**零值**的新桶,`now.Sub(零值)` 是「几十年」⇒ **新桶被判成「闲置」并被立刻删掉**;
4. 删掉一个之后 `len(l.buckets) <= MaxBuckets` ⇒ `limiter.go:231-233` 提前返回 ⇒ **「回收最老的那个」分支(`limiter.go:234-245`)永远不可达**(死代码);
5. 被删掉的新桶是个**孤儿**:`limiter.go:190` 照样在它身上扣令牌,扣完就丢弃 ⇒ 调用方**拿不到任何 per-key 记账**。

**影响:**

- 桶数一旦到 `MaxBuckets`(默认 **4096**),**任何新 key 都拿不到 per-key 限制** —— 攻击者先用 4096 个假 key 把 map 填满,之后每个新 key 都可以无限打(实测 30/30 放行,桶容量明明只有 10)。
- ⇒ L1「per-key 层保证公平」在实战中**可被绕过**;L9「超了回收最老的那个」**没有真正实现**。
- 缓解:**global 层仍然有效**(global 桶是独立字段,不进 map)⇒ 上游号池**不会被打空**;受害的是「一个调用方不能独吞网关」这条公平性,以及「per-key 速率」这条配置本身形同虚设。
- 现有测试**抓不到**:T43.6 只断言「桶数 `<= MaxBuckets`」(两种行为都满足)、T43.7 断言的是「闲置桶 a 被回收」(新桶被误删不影响它)⇒ 用例表里**缺一条「回收的是最老的那个 / 新桶不能被当成闲置」**的断言。

**建议改法(最小改动):** 建桶时就把 `lastUsed` 填上,别让它以零值进入闲置扫描:

```go
// limiter.go:176
kb = &bucket{tokens: float64(l.cfg.PerKeyBurst), last: now, lastUsed: now}
```

**评审者已在仓库外副本上验证该改法:**
- 同一探针从「放行 30/30」变成「放行 **10/30**」(= `PerKeyBurst`,per-key 层恢复生效);
- 现有 T43.1~T43.15 **全部仍 PASS**;
- `go build ./... && go vet ./... && go test ./... -count=1` **22 个包全绿**(exit=0)。

⚠️ **注意**:这条缺陷**原样存在于 brief 附录 A 的参考实现里**(brief §三·3.1 就是这么写的),实施者是**照抄**的,责任不在实施者。
⇒ 修它必须**同时改 brief 附录 A / 卡片「执行细则」/ 方案**三处的参考实现,否则下一轮实施者还会照抄出同样的 bug。
⇒ 建议协调方把它记成一条**方案级订正**(类似 M453~M456 的体例),再派 fix 轮。

---

### Important

#### I-1 `internal/gateway/limiter.go:183-189` —— `Retry-After` 在「两层同时不足」时**偏乐观**(协调方 **M456** 的措辞需要订正)

**实测(仓库外副本):**

```
PerKeyRate=1.0, PerKeyBurst=10, GlobalRate=0.1, GlobalBurst=10
两层都抽干后 Allow("a", 1) ⇒ 拒绝,返回的等待时长 = 1s
按这 1s 等下去再试 ⇒ **仍被拒**(还要再等 9s)
```

**根因:** `limiter.go:184-186` 先判 per-key,一失败就 `return`,**根本没去看 global 层够不够**。
而 global 桶是**所有 key 共享**的 —— 别的调用方随时能把它抽干 ⇒ per-key 层的等待时长**不能代表**真正能进的时间。
正确的提示应是 `max(等 per-key 的时间, 等 global 的时间)`。

**影响:** 客户端按 `Retry-After` 回来仍拿到 429 ⇒ 多一轮无效往返;在大规模超限时可能放大重试压力。
(只影响**提示值**,不影响是否放行 ⇒ 不算功能缺陷。)

**建议改法:** 两层都算一遍等待时长,取较大者返回;或至少在 per-key 与 global 都不足时取 `max`。

⚠️ **对协调方 M456 的订正意见:** M456 记的是「`Retry-After` **只按 per-key 层**算」——
**措辞不准**:代码里 global 层挡住时**是**按 global 速率算的(`limiter.go:187-189`)。
真实缺陷是「**两层同时不足时,先判中的 per-key 值胜出,global 的等待时长被漏算**」。
⇒ 建议把 M456 的描述改成这个更准确的说法再入账。

---

### Minor

| # | 位置 | 问题 | 建议 |
|---|---|---|---|
| **m-1** | `limiter.go:181` | **被拒的请求也刷新 `lastUsed`**(协调方 M455)⇒ 一个「持续被拒」的 key 的桶**永远不会被闲置回收**。**评审者独立判断:这确实只是观察,不是缺陷** —— 该 key 并非「闲置」(它一直在发请求),且 `MaxBuckets` 仍然兜住内存;实测闲置回收路径本身工作正常。**同意 M455 不进修复循环。** | 保持现状;若将来要「被拒也算冷启动」,再单独评估 |
| **m-2** | `limiter.go:221-246` | 「回收最老的那个」在 `lastUsed` **相同**时是任意的(map 遍历顺序)(实施者顾虑 #3)。**评审者判断:确实只是观察** —— 但它与 **C-1** 是同一处代码,建议在修 C-1 时顺手把「最老」的判据写死成可测的语义。 | 修 C-1 时一并处理 |
| **m-3** | `limiter.go:174-179` + `221-246` | **桶被回收 ⇒ 该 key 白拿一整个新桶**(实测:被挤掉的 victim 回来直接拿到 `PerKeyBurst` 个令牌)。这是「用回收换内存」的**内在取舍**(L9 就是要丢掉桶),global 层兜底 ⇒ 只是观察。 | 记给 P5-2(集中式计数后自然消失) |
| **m-4** | `limiter.go:119-136`(`withDefaults`)+ `251-271`(`SetConfig`) | `SetConfig` 是**整份覆盖**:`SetConfig(LimiterConfig{PerKeyRate: 10})` 会把没提到的字段**静默重置成默认值**(`GlobalBurst` 回到 50、`PerKeyBurst` 回到 10、`MaxBuckets` 回到 4096、`IdleTTL` 回到 10 分钟),并把已有桶的令牌按新 burst 夹一次。P5-2「配置下发」要改一个字段时**必须把整份配置都带上**,否则会静默重置别的字段。 | 建议在 `SetConfig` 的注释里写明「这是整份覆盖,不是增量合并」,或另加一个 `UpdateConfig` 走合并语义 |
| **m-5** | `limiter.go:144-152`(`validate`) | 方案 §二 L6 写的是「两个 burst 都 `>= MaxImages`;**两个 rate 都 `> 0`**」,但实现里 rate 是靠 `withDefaults` **静默替换**成默认值来保证 `> 0` 的,**不是**返回 error。⇒ 误配 `PerKeyRate: -5` 会被悄悄改成 `1.0` 而不是构造期报错。**意图(恒 `> 0`)达成,但机制与 L6 的措辞不同**。 | 或在 `validate()` 里对「显式给了但 `<= 0`」返回 error(注意要与「零值即可用」区分开) |
| **m-6** | 实施报告 `P4-3-task1-report.md:547` | 报告里留着 `REPORT_COMMIT_SHA_PLACEHOLDER` 占位没换成实值。 | 协调方提交时顺手替换成 `7a22fdc` |

### 3.1 「不是本卡问题、但值得记一笔」

- **生产装配尚未接线:** 全仓库**没有任何非测试代码**调用 `gateway.NewServer`(`cmd/` 下只有 `regtest`)⇒ 限流器目前**只在测试里生效**。
  这**符合**方案 L11「生产装配时再显式传入」,也**不违反** brief 的任何一条;但卡片「完成定义」里的「超过速率的请求被拒」目前只在**库层面**成立。
  ⇒ 记给 **P4-5 / P5-2**(它们要装限流器时才会有真实入口)。

---

## 四、无法从 diff 判定的项(需要协调方知悉)

| 项 | 说明 |
|---|---|
| **实施过程的历史顺序** | §八 Step 2 / Step 6 / Step 10 的「红 → 绿」**时序**无法从最终 diff 判定(实施报告贴的输出是实施者自述)。评审者能独立验证的只有**最终状态**:两文件逐字一致、9/9 变异可复现、最终全绿。⇒ Step 6 的红是否落在断言上(M454)已由协调方裁定为合规,本评审采信。 |
| **「有没有用过 `git add -A` / `git checkout --`」** | 过程性声明,最终 tree 看不出来。评审者只能确认**最终状态无污染**(`git status` 干净、`internal/` 与 HEAD 逐字节一致)。 |
| **Step 0 基线快照** | 历史产物,无法复现;评审者只验证了「当前状态全绿」。 |
| **报告里那些「真实输出」是当时跑的还是事后重跑的** | 从 diff / git 树上不可判定。**但**:评审者独立复跑出的 **9 个变异 md5 与报告里的 9 个逐个相同** ⇒ 报告的变异证据与真实代码状态**自洽**,不存在「贴了假输出」的迹象。 |
| **评审包与真实范围的差异** | 评审包与 `4a8afab..7a22fdc` 的 +/- 行**逐字节相同**(§2.4),只有 hunk 上下文行数不同 —— **不构成**判定缺口,列出仅为留痕。 |

---

## 五、结论

- **规格符合性：✅**(交付范围、逐字照抄、三处接线、不许改清单、三个不对称口径、桶容量校验、T43.13 加严版、9/9 变异自证、全局约束 —— 全部符合;实施者的证据**可复现**。)
- **任务质量：Critical 1 / Important 1 / Minor 6**
  - **C-1** 是**方案级**缺陷(参考实现自带),必须**先订正 brief 附录 A / 卡片 / 方案三处**,再派 fix 轮;否则下一轮会照抄出同一个 bug。
  - **I-1** 顺带订正协调方 **M456** 的措辞。
  - **M455** 评审者独立判断:**确实只是观察**,不进修复循环 —— 同意协调方裁定。
- **建议:进 fix 轮**(C-1 + I-1),其余 Minor 记录即可。

---

## 六、评审者留下的可复现工件(已删除,不复现)

评审期间的临时目录 `D:/tmp/p43rev/`(pristine 副本 + 变异脚本 + 探针仓库)与 `D:/tmp/p43rev/repo/`(探针副本 + C-1 修复验证)**已全部删除**;
被评审的三个文件**一字未改**(`git diff --stat HEAD -- internal/` 为空,`git status` 干净)。
C-1 / I-1 的复现步骤已完整写在本报告里,可按文字复现。
