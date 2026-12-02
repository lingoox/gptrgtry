# P4-3 Task 1 —— 修复轮 1 的**范围化复评**（scoped re-review）

- **复评对象**：`10d6396`（修 C-1 / I-1）+ `e25c04c`（修复轮 1 报告）
- **BASE / HEAD**：`31632fa` / `e25c04c`（diff 包 `.superpowers/sdd/2026-12-03-p4-3-rate-limit/review-31632fa..e25c04c.diff`）
- **复评者**：范围化复评者（独立实跑，不采信实施报告的自述）
- **复评范围**：**只复评本轮修复**（两条必修项 + 新用例 + 变异自证 + 范围纪律），不重开第一轮的质量评审。
- **结论**：**两条必修项均已修复**；**新发现 Critical 0 / Important 0 / Minor 3**（均不阻塞本卡）。

---

## 〇、一句话结论

| 项 | 判定 | 关键证据 |
|---|---|---|
| **Critical C-1**（新桶被闲置扫描误删 ⇒ per-key 限流被绕过） | **已修复** | 仓库外副本上的独立探针：桶数达上界后新 key 的桶仍在、同尺寸第二次请求**被拒**；把 `limiter.go` 回退到修复前版本 ⇒ 探针与 T43.16 **同时变红** |
| **Important I-1**（`Retry-After` 只算一层） | **已修复** | 探针实测两层同时不足时 `Retry-After = 10s`（= 两层里更长的那个）；只缺 per-key 时 1s、只缺 global 时 10s（**没有把等待时长拉长成错值**） |
| **T43.16 / T43.17 是否钉住** | **钉住了** | 回退实现 ⇒ 两条**断言失败**变红（不是编译失败、不是 panic） |
| **旧行为是否被改坏** | **没有** | 工作区 `go test ./internal/gateway/ -count=1` **66 条顶层用例全绿**（第一轮 64 + 本轮 2）；`go test ./... -count=1` 22 个包全绿 |
| **`server.go` 本轮是否被动** | **没动** | `git diff 31632fa 10d6396 -- internal/gateway/server.go` = **0 行** |
| **范围纪律** | **合规** | `10d6396` 只含 `limiter.go` + `limiter_test.go` 两个文件（+92 / -7）；评审的 6 条 Minor **一条都没顺手改** |
| **变异自证** | **自洽** | **12/12** 条独立复跑：锚点命中数全 **1**、红因全是**断言失败**、md5 还原逐字节一致、还原后全绿 |

---

## 一、C-1 复评 —— **已修复**

### 1.1 修法核对（与 brief 第五节 / 附录 A 一致）

`internal/gateway/limiter.go` 本轮三处改动（`git diff 31632fa 10d6396 -- internal/gateway/limiter.go`）：

1. 建桶处改成 `l.evictIfNeeded(now, key)`（**protect = 正在服务的 key**）；
2. `evictIfNeeded(now time.Time, protect string)` 的**闲置扫描**与**回收最老**两处都加了 `if k == protect { continue }`；
3. `Allow()` 的拒绝分支改成**两层都算等待时长、取长的那个**。

⇒ 与 brief 附录 A §三·3.1 **逐字一致**（程序化比对：抽 brief 的 ```go 代码块与 `git show :internal/gateway/limiter.go` 对比 ⇒ **IDENTICAL**；`limiter_test.go` 对 §5.4 ⇒ **IDENTICAL**）。

### 1.2 独立探针（**不是**看 diff 得来的结论）

探针写在**仓库外**副本（`D:/tmp/p43rr1/base`，`git archive HEAD | tar -x` 后把行尾归一成 LF），跑完删除、**未提交**。

```
$ go test ./internal/gateway/ -run 'TestProbe' -count=1 -v
=== RUN   TestProbeC1NewKeyPerKeyLimitStillHolds
    zzprobe_test.go:46: 探针 C-1: 桶数=2, c 桶仍在, 第二次同尺寸请求被拒 ✓
--- PASS: TestProbeC1NewKeyPerKeyLimitStillHolds (0.00s)
=== RUN   TestProbeC1bRepeatedNewKeysUnderCap
    zzprobe_test.go:77: 探针 C-1b: 20 个新 key 依次都保住桶且第二次被拒 ✓
--- PASS: TestProbeC1bRepeatedNewKeysUnderCap (0.00s)
=== RUN   TestProbeI1RetryAfterTakesLongerOfBothLayers
    zzprobe_test.go:105: 探针 I-1: Retry-After = 10s (>= 10s) ✓
--- PASS: TestProbeI1RetryAfterTakesLongerOfBothLayers (0.00s)
=== RUN   TestProbeI1bPerKeyOnlyShort
    zzprobe_test.go:130: 探针 I-1b: Retry-After = 1s (~1s) ✓
--- PASS: TestProbeI1bPerKeyOnlyShort (0.00s)
=== RUN   TestProbeI1cGlobalOnlyShort
    zzprobe_test.go:155: 探针 I-1c: Retry-After = 10s (>= 10s) ✓
--- PASS: TestProbeI1cGlobalOnlyShort (0.00s)
PASS
ok  	gptrgtry/internal/gateway  0.234s
```

- **C-1 探针**：`MaxBuckets=2`，先用 `a` / `b` 把桶数填到上界 ⇒ 新 key `c` 的请求触发回收 ⇒
  断言 ① `l.buckets["c"]` **仍在**；② **同一个 key 的第二次同尺寸请求（cost=10）被拒**；③ 桶数 ≤ 上界。**全过**。
- **C-1b 探针（加强版）**：`MaxBuckets=1`，**连续 20 个新 key** 依次冲击 ⇒ 每个新 key 都保住自己的桶、
  第二次同尺寸请求都被拒、桶数始终 ≤ 1。**全过** ⇒ 评审报告里「桶容量 10 却放行 30/30」的现象**不再复现**。

### 1.3 反向验证（把修复改回去 ⇒ 必须变红）

把副本里的 `limiter.go` 换回**修复前**的版本（`git show 31632fa:internal/gateway/limiter.go`，md5 `64c0fc8f…`）：

```
=== RUN   TestLimiterNewBucketSurvivesEviction
    limiter_test.go:470: b 的桶被回收掉了 => 它的 per-key 限流会被绕过
--- FAIL: TestLimiterNewBucketSurvivesEviction (0.00s)
=== RUN   TestLimiterRetryAfterCoversBothLayers
    limiter_test.go:507: Retry-After = 1s,想要 >= 10s(global 速率 0.1)
--- FAIL: TestLimiterRetryAfterCoversBothLayers (0.00s)
=== RUN   TestProbeC1NewKeyPerKeyLimitStillHolds
    zzprobe_test.go:35: C-1 未修复: c 的桶被回收掉了
--- FAIL: TestProbeC1NewKeyPerKeyLimitStillHolds (0.00s)
=== RUN   TestProbeC1bRepeatedNewKeysUnderCap
    zzprobe_test.go:68: C-1 未修复: b 的桶被回收掉了
--- FAIL: TestProbeC1bRepeatedNewKeysUnderCap (0.00s)
=== RUN   TestProbeI1RetryAfterTakesLongerOfBothLayers
    zzprobe_test.go:103: I-1 未修复: Retry-After = 1s, 想要 >= 10s
--- FAIL: TestProbeI1RetryAfterTakesLongerOfBothLayers (0.00s)
FAIL
```

⇒ **C-1 由「红」转「绿」属实**；实现者的 T43.16 / T43.17 **真的钉住了这两个缺陷**（红因是**断言失败**，不是编译失败、不是 panic）。

---

## 二、I-1 复评 —— **已修复**

### 2.1 语义核对

修复后的拒绝分支：

```go
if kb.tokens < float64(cost) || l.global.tokens < float64(cost) {
    waitDur := waitFor(kb, cost, l.cfg.PerKeyRate)
    if l.global.tokens < float64(cost) {
        if globalWait := waitFor(l.global, cost, l.cfg.GlobalRate); globalWait > waitDur {
            waitDur = globalWait
        }
    }
    return false, waitDur
}
```

- 两层**同时**不足 ⇒ 取**更长**的那个 ✓（探针实测 10s）；
- 只有 per-key 不足 ⇒ `waitFor(kb, …)`，`waitFor` 的 deficit ≤ 0 分支返回 0，global 那段被 `if` 挡住 ⇒ **不会被 global 拉长** ✓（探针 I-1b 实测 1s）；
- 只有 global 不足 ⇒ `waitFor(kb, …)` = 0，取 global 的等待 ✓（探针 I-1c 实测 10s）；
- 拒绝时**不扣任何令牌**（L8）仍然成立：两层的扣减都在判断之后 ✓（T43.5 白盒用例仍绿）。

⇒ **`Retry-After` 现在是「等完之后两层都够」的时长**，不再是偏乐观值。

---

## 三、新用例是否钉住 —— **钉住了**

- **T43.16**（`TestLimiterNewBucketSurvivesEviction`）：回退实现 ⇒ 红在 `b 的桶被回收掉了`（断言失败）；
  变异 **P43-M10**（删闲置扫描的 protect）与 **P43-M12**（删回收最老的 protect）⇒ 各红一次，**同一断言**。
- **T43.17**（`TestLimiterRetryAfterCoversBothLayers`）：回退实现 ⇒ 红在 `Retry-After = 1s,想要 >= 10s`；
  变异 **P43-M11** ⇒ 同样红在这条断言。

⚠️ 一个**测试强度上的小观察**（见 §七 Minor-3）：T43.16 的**白盒**断言先于「第二次请求竟然放行了」那条语义断言触发，
所以那条语义断言本身在 M10 / M12 下没被单独证明是「有鉴别力的」—— 但两条断言合起来仍然把 C-1 的两种成因（闲置扫描 / 回收最老）都钉住了。

---

## 四、旧行为有没有被改坏 —— **没有**

工作区（未改动任何文件，只跑测试）：

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN go build ./...      # BUILD_EXIT=0
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN go vet ./...        # VET_EXIT=0
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN go test ./... -count=1
ok  gptrgtry/cmd/regtest 0.586s / internal/auth 0.346s / internal/browserfp 0.705s
ok  gptrgtry/internal/fingerprint 0.668s / internal/gateway 0.396s / internal/httpclient 0.816s
ok  gptrgtry/internal/imgapi 0.456s / internal/mailbox 1.887s / internal/pkce 0.645s
ok  gptrgtry/internal/pool 5.002s / internal/pool/authrefresh 0.230s / internal/pool/errmap 0.547s
ok  gptrgtry/internal/pool/imgquota 0.227s / internal/pool/sqlite 2.960s / internal/prooftoken 0.749s
ok  gptrgtry/internal/proxy 0.267s / internal/register 0.289s / internal/sentinel 0.358s
ok  gptrgtry/internal/so 0.537s / internal/totp 0.588s / internal/turnstile 0.737s / internal/util 0.597s
TEST_EXIT=0

$ go test ./internal/gateway/ -count=1 -v | grep -c '^--- PASS'
66
```

- **T43.1~T43.15 全绿**，其中 **T43.6**（桶数有上界）与 **T43.7**（闲置桶被回收）**仍然绿** ——
  本轮改的是回收的**保护**，不是回收的**语义** ✓；
- **P4-1 / P4-2 的既有用例原样绿**（`server_test.go` / `images_test.go` / `openai*` / `images.go` 本轮**一字未改**）；
- `server.go` **本轮未动** ⇒ 端到端语义（T43.9 / T43.10 / T43.12 / T43.13 / T43.15）未被扰动。

---

## 五、范围纪律 —— **合规**

| 检查 | 命令 | 结果 |
|---|---|---|
| `10d6396` 只含两个文件 | `git show --stat 10d6396` | `internal/gateway/limiter.go` (+34/-7) + `internal/gateway/limiter_test.go` (+65) ⇒ **只两个** ✓ |
| `server.go` 本轮没被动 | `git diff 31632fa 10d6396 -- internal/gateway/server.go \| wc -l` | **0** ✓ |
| `go.mod` / `go.sum` 没被动（不许新依赖） | `git diff 31632fa 10d6396 -- go.mod go.sum \| wc -l` | **0** ✓ |
| 卡片 / `status.json` / `README.md` 没被动 | `git diff --stat 31632fa e25c04c -- docs/orchestration/tasks/P4-3.md docs/orchestration/status.json docs/orchestration/README.md` | **空** ✓ |
| 禁改的既有文件没被动 | `git diff --stat 31632fa e25c04c -- internal/gateway/server_test.go internal/gateway/images_test.go internal/gateway/openai.go internal/gateway/openai_test.go internal/gateway/images.go internal/pool internal/imgapi internal/auth` | **空** ✓ |
| 6 条 Minor **没顺手改** | 见下 | **一条都没改** ✓ |

6 条 Minor 的现状（逐条核对，**与第一轮完全一致**）：

| Minor | 现状 | 判定 |
|---|---|---|
| m-1 被拒也刷新 `lastUsed` | `kb.lastUsed = now` 仍在判断**之前**（`limiter.go:183`） | 未改 ✓ |
| m-2 `lastUsed` 相同时回收对象任意 | 回收逻辑未改 | 未改 ✓ |
| m-3 桶被回收 ⇒ 该 key 白拿一整个新桶 | **正是 C-1 的根因** ⇒ 本轮由必修项解决 | 按计划修 ✓ |
| m-4 `SetConfig` 整份覆盖、未提字段被静默重置 | `SetConfig` **在 diff 里 0 次出现** | 未改 ✓ |
| m-5 `validate()` 不校验速率 | `validate()` 两行仍是「只校验 burst」 | 未改 ✓ |
| m-6 报告里的 `REPORT_COMMIT_SHA_PLACEHOLDER` | 占位符**仍在**（报告第 547 行） | 未改（按卡片要求由协调方补填） ✓ |

其它硬约束：

- **真实凭据**：两个文件 + 报告里 `grep -Ei "password|@outlook|@gmail|access_token *= *\"[A-Za-z0-9]|bearer [A-Za-z0-9]{10}|totp.*secret"` **无命中** ✓；
  错误文案是固定中文（「请求过于频繁,请稍后再试」），**不回显任何凭据** ✓；
- **测试离线**：两个文件里 `chatgpt.com` / `auth.openai.com` **零命中** ✓；测试全部用注入的假时钟，**零 `time.Sleep`** ✓；
- **索引版 gofmt**（`core.autocrlf=true`，只看索引）：
  `git show :internal/gateway/limiter.go | gofmt -d` → **空**；
  `git show :internal/gateway/limiter_test.go | gofmt -d` → **空**；
  `git show :internal/gateway/server.go | gofmt -d` → **空** ✓；
- **注释风格**：中文注释、英文标识符；句号全角 `。`、逗号/冒号/分号/括号半角 ✓（新增注释逐条核对过）。

---

## 六、变异自证 —— **12/12 独立复跑，自洽**

### 6.1 执行协议（复评自己的，不采信实施报告）

- 副本：`D:/tmp/p43rr1/base`（`git archive HEAD | tar -x -C`，**仓库外**、**不在 `%TEMP%` 底下**；`git archive` 会按 `core.autocrlf` 转成 CRLF，
  故先把副本里的行尾归一成 LF，避免假警报）；
- pristine 副本：`D:/tmp/p43rr1/pristine/`（**仓库外**）⇒ 还原一律 `cp` 回去 + **md5 比对**，**全程没用 `git checkout --`**；
- 每条：打印**锚点命中次数**（≠ 1 立即中止）⇒ 打上变异 ⇒ `go test ./internal/gateway/ -count=1` ⇒ 判定红因 ⇒ `cp` 还原 + md5 ⇒ 再跑一次确认全绿；
- 测试前 `env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN`（本机 `env | grep -i openai` **无输出**）。

pristine 基线 md5（LF 归一后的副本，与实施报告 R-3 里给的三个 md5 **逐个相同**）：

```
0fe17cd06bfd6d911df1b16c933f1404  limiter.go
23fbac0aff933659715b816d670ec232  limiter_test.go
1d827b8ec88430d0fc719d6f582314d7  server.go
```

### 6.2 十二条的实跑结果

| 编号 | 锚点命中 | 红因 | 主钉用例（**在红**） | 连带红 | 还原 md5 | 还原后 |
|---|---|---|---|---|---|---|
| **P43-M1** | **1** | 断言失败 | T43.10 ✓ | — | 一致 ✅ | exit=0 ✅ |
| **P43-M2** | **1** | 断言失败 | T43.4 ✓ | T43.5、T43.17 | 一致 ✅ | exit=0 ✅ |
| **P43-M3** | **1** | 断言失败（`第一个调用应该放行`） | T43.5 ✓ | T43.1/2/3/4、T43.9/10/12、T43.16、T43.17 | 一致 ✅ | exit=0 ✅ |
| **P43-M4** | **1** | 断言失败 | T43.8 ✓ | T43.14 | 一致 ✅ | exit=0 ✅ |
| **P43-M5** | **1** | 断言失败 | T43.2 ✓ | T43.14 | 一致 ✅ | exit=0 ✅ |
| **P43-M6** | **1** | 断言失败 | T43.6、T43.7 ✓ | T43.16 | 一致 ✅ | exit=0 ✅ |
| **P43-M7** | **1** | 断言失败（503 ≠ 429） | T43.9、T43.13 ✓ | T43.10/12/15 | 一致 ✅ | exit=0 ✅ |
| **P43-M8** | **1** | 断言失败 | T43.1 ✓ | T43.2/3、T43.9/10/12/13/14/15、T43.16 | 一致 ✅ | exit=0 ✅ |
| **P43-M9** | **1** | 断言失败（`429 响应没有 Retry-After 头`） | T43.13 ✓ | — | 一致 ✅ | exit=0 ✅ |
| **P43-M10** | **1** | 断言失败（`b 的桶被回收掉了`） | T43.16 ✓ | — | 一致 ✅ | exit=0 ✅ |
| **P43-M11** | **1** | 断言失败（`Retry-After = 1s,想要 >= 10s`） | T43.17 ✓ | — | 一致 ✅ | exit=0 ✅ |
| **P43-M12** | **1** | 断言失败（`b 的桶被回收掉了`） | T43.16 ✓ | — | 一致 ✅ | exit=0 ✅ |

**12/12 全部**：锚点命中数 = 1；红因 = **断言失败**（**无编译失败、无 panic**）；md5 还原**逐字节一致**；还原后**全绿**。
⇒ **§六 的变异表在订正后仍然自洽**；实施报告 R-3 的「12/12 真红」**属实**（本复评独立复现）。

### 6.3 与实施报告的一处出入（不影响判定，见 §七 Minor-2）

- 实施报告 R-3 的表里 **P43-M2 / M8 的「连带红」各写 13 条**；
- 本复评**按 §六 原文**（M2 = 拒绝分支整段换成只有 per-key；M8 = 整段换成只有 global）复跑，
  实测 **M2 红 3 条**（T43.4 主钉 + T43.5 + T43.17）、**M8 红 10 条**（T43.1 主钉 + …）。
- **主钉用例在两种写法下都在红** ⇒ §六 表尾「要核对的是主钉在红」的标准**满足**，判定不受影响；
  但报告那一列的具体数字**复现不出来**，实施者大概率用了与 §六 文字不完全一致的写法。

---

## 七、新发现的问题（**不阻塞本卡**）

### Critical —— **无**

### Important —— **无**

### Minor

- **Minor-1（本轮修复后仍然存在的**残留**，已由协调方落账 M463）**：
  `protect` 只保护「**本次新建的那个桶**」，而 `evictIfNeeded` 只在**新建桶时**被调用 ⇒
  「桶数超上界」只会在新 key 到达的那一刻被处理一次 ⇒ **被回收的永远是「除 protect 外最老」的那个桶** ⇒
  一个**持续在用**的旧 key 可能在某个新 key 到来时被回收，它下次请求等于**额度重置一次**。
  这是 L9「回收最老的那个」的直接推论，本轮**按方案未改**（与实施报告 R-7 顾虑 5 一致）⇒ 建议按 M463 走整体评审裁定。
- **Minor-2（实施报告的一处数字复现不出来）**：R-3 表里 M2 / M8 的「连带红」各写 13 条，
  按 §六 原文复跑实测是 **3 条 / 10 条**（主钉都在红）。**报告的这一列数字存疑**，建议协调方按实际写法订正。
- **Minor-3（T43.16 的断言顺序）**：白盒断言（`b 的桶被回收掉了`）**先于**语义断言（`b 的第二次请求竟然放行了`）触发 ⇒
  M10 / M12 两条变异都死在白盒那条上 ⇒ 那条语义断言**单独看**没被证明是有鉴别力的。
  （不影响钉住 C-1：两种成因都被覆盖；只是若要更严，可把白盒断言挪到语义断言之后。）
- **观察（不计入 Minor）**：本环境 `go test -race` 不可用（`CGO_ENABLED=0` ⇒ `-race requires cgo`），
  所以**没有跑竞态检测**。本轮改动全在 `l.mu` 保护下、且没有改变锁的粒度，风险低，但**未验证**。

---

## 八、无法从 diff 判定的项

1. **实施者是否真的先写测试再改实现（TDD 顺序）** —— 过程性事实，diff 里看不出来。
   本复评用**等价证据**替代：把 `limiter.go` 回退到修复前版本，T43.16 / T43.17 **确实变红** ⇒
   无论当时顺序如何，**测试对缺陷有鉴别力**这一点是成立的。
2. **实施报告 R-2「红」的输出是否来自真实运行** —— 无法直接验证；但本复评**独立复现**了同样的两条红因
   （`b 的桶被回收掉了` / `Retry-After = 1s,想要 >= 10s`），**结论一致**。
3. **竞态**（见上）—— 本环境不具备跑 `-race` 的条件。
4. **6 条 Minor 的原始评审原文**不在本轮 diff 里（只有落账编号 M455 / M459 / M460 / M461 / M462）——
   本复评是按**代码现状**逐条核对的（结论：一条都没被顺手改）。

---

## 九、实跑命令与结果摘要

| 命令 | 结果 |
|---|---|
| `git show --stat 10d6396` | 只含 `limiter.go`(+34/-7) + `limiter_test.go`(+65) ⇒ **2 个文件** ✓ |
| `git diff 31632fa 10d6396 -- internal/gateway/server.go \| wc -l` | `0` ✓ |
| `git diff 31632fa 10d6396 -- go.mod go.sum \| wc -l` | `0` ✓ |
| `git diff --stat 31632fa e25c04c -- <卡片/status.json/README.md/禁改文件>` | 空 ✓ |
| `git show :internal/gateway/limiter.go \| gofmt -d` / `limiter_test.go` / `server.go` | 三处**全空**（干净）✓ |
| `go build ./...` / `go vet ./...` | exit=0 / exit=0 ✓ |
| `go test ./... -count=1`（剥掉 `OPENAI_*`） | 22 个包**全绿**，exit=0 ✓ |
| `go test ./internal/gateway/ -count=1 -v \| grep -c '^--- PASS'` | **66** ✓ |
| 仓库外探针（5 条，C-1 ×2 / I-1 ×3） | 修复后**全绿**；回退实现后 **C-1 / I-1 两条变红** ✓ |
| 仓库外 12 条变异复跑 | **12/12** 锚点=1、断言失败、md5 一致、还原全绿 ✓ |
| brief 附录 A §3.1 / §5.4 与提交内容逐字比对 | `limiter.go` **IDENTICAL**、`limiter_test.go` **IDENTICAL** ✓ |

**卫生**：全部临时副本与脚本放在 `D:/tmp/p43rr1/`（**仓库外**、**不在 `%TEMP%` 底下**），**跑完已删除**、**未提交**；
**全程未使用 `git checkout --`**（还原一律仓库外 pristine 副本 `cp` + md5 比对）；
复评期间**没有修改** `internal/gateway/limiter.go` / `internal/gateway/limiter_test.go` / `internal/gateway/server.go`，
**没有改**卡片 / `status.json` / `README.md`；结束时 `git status` 干净（除本报告）。

---

## 十、复评判定

- **C-1**：**已修复**（有独立探针 + 反向验证 + 变异证据）。
- **I-1**：**已修复**（有独立探针 + 反向验证 + 变异证据）。
- **T43.16 / T43.17**：**钉住了**（回退实现即红，红因是断言失败）。
- **旧行为**：**未被改坏**（66 条全绿，`server.go` 未动）。
- **范围纪律**：**合规**（只两个文件，6 条 Minor 一条没改）。
- **变异自证**：**自洽**（12/12 独立复现）。
- **新问题**：Critical **0** / Important **0** / Minor **3**（M463 残留、报告 M2/M8 连带数对不上、T43.16 断言顺序），**均不阻塞本卡**。

⇒ **本轮修复可以收**；Minor-1（M463 残留）与 Minor-2（报告数字）建议交协调方在整体评审时一并处理。
