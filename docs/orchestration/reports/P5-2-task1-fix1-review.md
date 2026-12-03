# P5-2 Task 1 · 修复轮 1/5 评审报告（scoped re-review）

> 评审对象：修复轮提交 `c09b0e9`（BASE = `70c9a33`）
> 任务书：`.superpowers/sdd/2026-12-04-p5-2-config-pushdown/task-1-fix1-brief.md`
> 上一轮交付：`1641b61`；上一轮评审：`docs/orchestration/reports/P5-2-task1-review.md`
> 实现者报告：`docs/orchestration/reports/P5-2-task1-fix1-report.md`
> 方案（第五次订正）：`docs/superpowers/plans/2026-12-04-p5-2-config-pushdown.md`
> 评审日期：2026-12-04

---

## 0. 结论摘要（先落盘）

| 闸门 | 结论 |
|---|---|
| **规格符合性** | **✅ 通过** —— 三条 Important 全部按 brief 与方案修好；交付代码与（第五次订正后的）方案**逐字一致** |
| **代码质量** | **Approved** —— **Critical 0 / Important 0 / Minor 7**（Minor 不进修复轮） |

**一句话**：上一轮的三条 Important（删断言 / 开关零护栏 / 字段名拼错静默关限流）
**全部真的修好了**，而且我**用自己另做的探针**证明了它们的护栏**确实有牙**；
本轮**没有引入新问题**，只留下 7 条 Minor（其中 3 条是新的，4 条已在 `deferred-minors.md` 里）。

---

## 1. 三条 Important 的复核结论

| # | 上一轮的判定 | 本轮结论 | 证据（我自己跑的） |
|---|---|---|---|
| **I-1** | `cmd/control/main_test.go` 删掉了既有断言，违反 brief 硬约束；报告还声称「既有断言一条没改」 | ✅ **已修好** | `git diff d6483ff -- cmd/control/main_test.go` = **279 insertions / 0 deletions**；`TestRunMaster_起真服务器` 与基线**逐字相同**（`diff` 空）；该测试 **PASS** |
| **I-2** | `-rules-file` / `-rules-interval` 零测试覆盖（改名后全仓仍全绿） | ✅ **已修好** | 新增 `TestT52_9_命令行开关名与值被认出来`（`cmd/control/main_test.go:905`）**真走 `parseCommand`**；我另做探针 C：把 `-rules-interval` 的**默认值**改成 7s ⇒ **真红**在「不给这两个开关时的默认值」（`rulesInterval 默认 = 7s, 期望 2s`），**只红那一条** |
| **I-3** | 规则文件字段名拼错被静默忽略 ⇒ 静默关掉全局限流 | ✅ **已修好** | `internal/control/master/config.go:64-72` 改成 `json.Decoder` + `DisallowUnknownFields()` + `dec.More()`，**与方案 §3.3 逐字一致**；新增 T52.23（`internal/control/master/config_test.go:260`）断言「报错 + 点名 globalRate + 旧配置原封不动 + 版本号不涨」。**我另做探针 A：只去掉 `dec.More()`（保留 `DisallowUnknownFields`）⇒ 只红「文件里有第二个 JSON」那一条** ⇒ 证明 `dec.More()` 有**自己独立的护栏**（协调方跑的 P52-M12 是把 `DisallowUnknownFields` 整个去掉，那条子用例的红是**连带**的，证不了 `dec.More()` 自己有护栏） |

### 1.1 I-1 的证据（逐字复核）

```bash
$ git diff d6483ff -- cmd/control/main_test.go | grep "^-" | grep -v "^---"
(空 —— 整个文件相对基线没有一行被删或被改)

$ git diff --stat d6483ff -- cmd/control/main_test.go
 cmd/control/main_test.go | 279 +++++++++++++++++++++++++++++++++++++++++++++++
 1 file changed, 279 insertions(+)

$ diff <(git show d6483ff:cmd/control/main_test.go | sed -n '/func TestRunMaster_起真服务器/,/^}/p') \
       <(sed -n '/func TestRunMaster_起真服务器/,/^}/p' cmd/control/main_test.go) \
  && echo IDENTICAL_TO_BASELINE
IDENTICAL_TO_BASELINE
```

被删的那 8 行已原样加回（`cmd/control/main_test.go:262-270`），
且该测试实跑 **PASS**（`--- PASS: TestRunMaster_起真服务器 (0.01s)`）——
不是「加回去就完事」，是**加回去并跑绿**。

### 1.2 I-2 的证据

`cmd/control/main_test.go:905` 新增 `TestT52_9_命令行开关名与值被认出来`，三个子用例：

1. **两个开关名与值** —— `parseCommand([]string{cmdMaster, "-rules-file=/tmp/rules.json", "-rules-interval=5s"}, &buf)`
   ⇒ 断言 `opts.rulesFile == "/tmp/rules.json"`、`opts.rulesInterval == 5*time.Second`。
   ⚠️ **名字与值两条都钉死**（只钉值不钉名，换个名字照样全绿）。
2. **不给这两个开关时的默认值** ⇒ `rulesFile == ""`、`rulesInterval == defaultRulesInterval`。
3. **开关名拼错要被拒** ⇒ `-rulesfiles=…` 必须让 `parseCommand` **报错**。

⚠️ 我核了 `parseCommand` 用的是 `flag.ContinueOnError` + `fs.SetOutput(out)`
（`cmd/control/main.go:128-129`）⇒ **拼错的开关不会 `os.Exit`**，只返回 error 并写进传入的 buffer
⇒ 子用例 3 是安全的、测试进程不会被 flag 包打死。

### 1.3 I-3 的证据

```go
// internal/control/master/config.go:60-72
dec := json.NewDecoder(bytes.NewReader(raw))
dec.DisallowUnknownFields()
var cfg control.NodeConfig
if err := dec.Decode(&cfg); err != nil {
    return false, fmt.Errorf("规则文件 %s 不是合法的 JSON(或含不认识的字段): %w", s.path, err)
}
if dec.More() {
    return false, fmt.Errorf("规则文件 %s 里有多余的内容", s.path)
}
```

⚠️ **没有凭据进错误文本**：错误里只有**规则文件路径** + `encoding/json` 的解析原因
（`json: unknown field "globalRate"` 这类，只带字段名，不带文件内容）。

---

## 2. 方案一致性核对（协调方改方案、没改交付代码）

协调方本轮改了方案（第五次订正）。我核了**交付代码是否仍与方案一致**：

```bash
$ python <把方案 §3.x 的 go 代码块逐个拿去和交付文件做「逐字包含」判定>
3.7 go blocks = 6
  block 1..6 verbatim-in-main.go: True True True True True True
3.1 internal/control/config.go          blocks=1  [True]
3.2 internal/control/protocol.go        blocks=2  [True, True]
3.3 internal/control/master/config.go   blocks=1  [True]
3.4 internal/control/master/server.go   blocks=5  [True, True, True, True, True]
```

⇒ **交付的代码与（第五次订正后的）方案逐字一致**，没有「方案改了、代码没跟上」的漂移。

再核第五次订正本身只动了那三处 `\n` 转义 + §十 的记录：
`git show a24b1c4 -- docs/superpowers/plans/` 的 diff 只有
`"控制面已启动: %s\n"` / `"规则文件有问题(沿用旧配置): %v\n"` / `"规则文件已更新(版本 %d)\n"`
三处从「真换行」改回「`\n` 转义」，**没有别的语义改动**。
卡片内联副本（`docs/orchestration/tasks/P5-2.md:718/762/766`）三处也都是带转义的版本
⇒ 方案 ≡ 卡片内联，**没有「实现者又偷偷改方案」的情况**。

---

## 3. 规格符合性（闸门一）—— ✅

| brief 要求 | 实际 | 结论 |
|---|---|---|
| **允许改动清单**（6 个文件） | `git diff --name-only 70c9a33..c09b0e9` = 6 个，全在清单内：`internal/control/master/config.go`、`internal/control/master/config_test.go`、`cmd/control/main.go`、`cmd/control/main_test.go`、`docs/orchestration/reports/P5-2-task1-report.md`、新建的 `P5-2-task1-fix1-report.md` | ✅ |
| **不许碰**的清单 | `internal/control/{config.go,config_test.go,protocol.go}`、`internal/control/master/{server.go,server_test.go}`、`internal/control/agent/**`、`internal/gateway/**`、`cmd/gateway/**`、`internal/pool/**`、`config/**`、`docs/orchestration/tasks/P5-2.md`、`docs/orchestration/deferred-minors.md`、`docs/superpowers/plans/**` —— **一个都没出现在本轮 diff 里**（`server.go` 本轮**零改动**，与实现者报告 §2 的声明一致） | ✅ |
| **I-1 原样加回** | 逐字与基线相同（§1.1） | ✅ |
| **I-2 补走 `parseCommand` 的用例** | 已补（§1.2） | ✅ |
| **I-3 按方案 §3.3 改 + 补 T52.23** | 逐字一致（§2）+ 用例已补 | ✅ |
| **D-4 「已启动」提示挪到预读之后** | `cmd/control/main.go:224`（在 `:213-214` 的预读与 `:220` 的 `go reloadRules` 之后） | ✅ |
| **D-5 订正报告** | `docs/orchestration/reports/P5-2-task1-report.md` §3.2 顶部加了「【修复轮 1/5 订正 · D-5】」块，**原文照留、痕迹不删**，并把「真正的偏离只剩 §3.1 与 §3.3」写清楚；§3.3 加了配套订正 | ✅ |
| **变异 P52-M12 + 复跑 M1/M2/M3** | 协调方已独立复核（锚点命中 1、全真红、各自只红在指定用例、还原后 sha1 一致）；我另做的探针 A 补上了 `dec.More()` 自己的护栏证明 | ✅ |
| **全局约束**：凭据 / 离线 / 第三方依赖 / 裸 `time.Sleep` / 中文注释 / 错误不回显凭据 / 索引版 gofmt / `Co-Authored-By` 尾行 | 全部满足（见 §4.2） | ✅ |

**结论：✅**

---

## 4. 我自己跑的验证（真实输出）

### 4.1 全仓验收（剥掉 `OPENAI_*`）

```bash
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go build ./... && go vet ./... && go test ./... -count=1
BUILD OK
VET OK
（30 个 ok 包 + 2 个 [no test files]，无一行 FAIL）
```

包清单（30 ok + 2 no-test）：
`cmd/control`、`cmd/gateway`、`cmd/regtest`、`internal/auth`、`internal/browserfp`、
`internal/cliconf`、`internal/control`、`internal/control/agent`、`internal/control/master`、
`internal/fingerprint`、`internal/gateway`、`internal/httpclient`、`internal/imgapi`、
`internal/mailbox`、`internal/pkce`、`internal/pool`、`internal/pool/authrefresh`、
`internal/pool/errmap`、`internal/pool/imgquota`、`internal/pool/sqlite`、`internal/prooftoken`、
`internal/proxy`、`internal/register`、`internal/sentinel`、`internal/so`、`internal/token`、
`internal/totp`、`internal/turnstile`、`internal/usage`、`internal/util`。

> ⚠️ 实现者报告 §1 / §6 写的是「29 个包」，**实测是 30 个 ok 包**（32 行，含 2 个 `[no test files]`）。
> 纯计数笔误，见 Minor 7。

### 4.2 格式 / 凭据 / 依赖 / 时间

```bash
$ for f in internal/control/master/config.go internal/control/master/config_test.go \
           cmd/control/main.go cmd/control/main_test.go; do
      out=$(git show ":$f" | gofmt -d); [ -n "$out" ] && echo "DIRTY: $f" || echo "CLEAN: $f"; done
CLEAN: internal/control/master/config.go
CLEAN: internal/control/master/config_test.go
CLEAN: cmd/control/main.go
CLEAN: cmd/control/main_test.go

$ git diff 70c9a33..c09b0e9 | grep "^+" | grep -inE "password|token=|secret=|cookie|@outlook|@qq|sk-[A-Za-z0-9]|Bearer [A-Za-z0-9]"
（只有两行：任务书路径、报告里的 `env -u OPENAI_*` 命令行 —— 都不是凭据）

$ git diff --name-only 70c9a33..c09b0e9 | grep -E "go.mod|go.sum"
（无 ⇒ 第三方依赖零）

$ git diff 70c9a33..c09b0e9 | grep "^+" | grep "time.Sleep"
（零命中）

$ git show c09b0e9 --format="%B" -s | tail -3
（末行）Co-Authored-By: Claude Code <noreply@anthropic.com>
```

### 4.3 本轮 diff 里被删除的行（逐行核对，全是预期内）

```
-	fmt.Fprintf(stdout, "控制面已启动: %s\n", ln.Addr())     ← D-4：挪位置（同一行内容，没改）
-	addr := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(out), "控制面已启动:"))
-	if addr == "" || !strings.Contains(addr, ":") {          ← startMaster 辅助函数改用 masterAddrFrom
-	if err := json.Unmarshal(raw, &cfg); err != nil {         ← I-3：改用 json.Decoder
-		return false, fmt.Errorf("规则文件 %s 不是合法的 JSON: %w", s.path, err)
```

⚠️ **唯一被「削弱」的一处是第三行**（丢了 `!strings.Contains(addr, ":")` 那个断言）——见 Minor 3。

### 4.4 我自己做的三条新探针（**不重复**协调方跑过的那 5 条）

| 探针 | 改法 | 实测 | 判定 |
|---|---|---|---|
| **A** | **只**去掉 `if dec.More() { … }`（保留 `DisallowUnknownFields`） | `--- FAIL: …/文件里有第二个_JSON`（`config_test.go:292: 文件里有第二个 JSON 时应当报错`），而「字段名拼错」那条**仍 PASS** | ✅ **`dec.More()` 有自己独立的护栏**（协调方的 P52-M12 证不了这一点） |
| **B** | 把 D-4 的行序改回去（「已启动」打印挪回预读之前） | `cmd/control` 连跑 **8 次全绿** | ⚠️ **D-4 的行序没有回归护栏** —— 见 Minor 2 |
| **C** | 把 `-rules-interval` 的**默认值**从 `defaultRulesInterval` 改成 `7*time.Second` | `main_test.go:936: rulesInterval 默认 = 7s, 期望 2s`，**只红「不给这两个开关时的默认值」** | ✅ I-2 的默认值断言有牙 |

另有**仓库外小程序**（`/tmp/probejson`，不碰仓库）验证 `dec.More()` 的边界行为：

```
正常                                 More()=false => 静默接受 cfg={Concurrency:4 …}
尾部多一个 }                            More()=false => **静默接受** cfg={Concurrency:4 …}
尾部多一个 ]                            More()=false => **静默接受** cfg={Concurrency:4 …}
第二个 JSON                           More()=true  => 报「有多余的内容」
尾部垃圾                               More()=true  => 报「有多余的内容」
大小写 Global_Rate                    More()=false => 静默接受 cfg={… GlobalRate:5 …}
大小写 RATE                           More()=false => 静默接受 cfg={… Rate:9 …}
拼错 globalRate                       Decode err = json: unknown field "globalRate"
```

### 4.5 未能完成的验证（如实记录）

- `go test -race` —— 本机无 gcc / cgo 不可用，跑不了。
  并发正确性改用人工核对：本轮**没有改动任何并发结构**
  （`ConfigStore` 的 `cfg`/`version`/`has` 读写仍全在 `s.mu` 内；
  `bytes.NewReader(raw)` 只在 `Reload` 的局部变量里用，不共享）⇒ 未引入新的数据竞争面。

---

## 5. 质量（闸门二）—— Approved

### 5.1 Critical —— 0 条

没有功能错、安全问题、数据损坏、必然 panic/deadlock。
`DisallowUnknownFields` 的引入**不会**导致 panic（`dec.Decode` 对非法输入返回 error）；
`dec.More()` 在 EOF 上返回 false，不会越界。

### 5.2 Important —— 0 条

上一轮的三条 Important 全部修好，且**护栏确实有牙**（我用自己的探针 A/B/C 独立证明）。
本轮**没有引入新的 Important**。

### 5.3 Minor —— 7 条（**不进修复轮**）

| # | 位置 | 事实 | 为什么是 Minor | 建议 |
|---|---|---|---|---|
| **m1（新）** | `internal/control/master/config.go:71` | `dec.More()` 对「尾部多一个 `}` 或 `]`」**不生效** —— Go 的 `Decoder.More` 遇到 `}`/`]` 就返回 false ⇒ `{"concurrency":4}}` 被**静默接受**（探针实证） | 值仍然正确（`Concurrency=4`）⇒ **不会**静默关掉限流；只是「不许有多余内容」这句承诺有一个小洞 | 记一条 Minor（建议 M648）；若要补，改成「解码后再 `dec.Token()` 判是否 EOF」或直接用 `json.Unmarshal` + 单独判尾 |
| **m2（新）** | `cmd/control/main.go:213-224` | **D-4 的行序没有回归护栏** —— 把「已启动」打印挪回预读之前，`cmd/control` **8/8 全绿**（探针 B） | 语义现在由**代码顺序**保证（正确），只是将来可能被无声改回去；没有当下的失败场景 | 记一条 Minor（建议 M649）；要在 `runMaster` 里加一句「预读必须在提示之前」的注释断言，或让 `startMaster` 断言「提示行之前没有别的行」 |
| **m3（新）** | `cmd/control/main_test.go:721-727` | `startMaster` 的地址解析从「整段 TrimPrefix + **必须含 `:`**」换成 `masterAddrFrom`，**丢掉了「必须含 `:`」的断言** | 地址错了会在随后的 HTTP 请求处炸出来 ⇒ 影响极小；且 `startMaster` 是实现者**自己上一轮新增的辅助函数**，不是基线断言，改它不违反 brief | 记一条 Minor（建议 M650）；`masterAddrFrom` 里补一句 `strings.Contains(addr, ":")` 即可 |
| **m4（已在 M644）** | `internal/control/master/config.go:65` | 字段名**大小写不敏感**（Go `encoding/json` 的既定语义）⇒ `{"Global_Rate":5}` / `{"RATE":9}` 仍被接受 | ⚠️ **我复核后认为影响比 M644 记的更低**：`Global_Rate` 会把 `GlobalRate` **正确设成 5** ⇒ **不会**「配成另一个语义」、也**不会**静默关掉限流，只是**不报错** | M644 里补一句影响评估；手册里写死「字段名全小写 + 下划线」仍然是对的 |
| **m5（已在 M644 附带）** | `internal/control/master/config.go:65` | `DisallowUnknownFields` 让规则文件成为一份**「字段名写错就报错」的破坏性契约** ⇒ 将来 `NodeConfig` 删字段，老规则文件会**开始报错** ⇒ 主控沿用旧配置 | 有报错、有日志 ⇒ **不是静默故障**；只是发版注意事项 | 发版说明里写清楚 |
| **m6（已在 M645）** | `cmd/control/main.go:220-224` | D-4 改了 `control master` 的 **stdout 行序**（给了 `-rules-file` 时第一行变成「控制面: 规则文件已更新(版本 1)」） | `cmd/control` 的 stdout 不是稳定契约 | 下游写 `control` 运维手册时**不许假设行序** |
| **m7（新·纯笔误）** | `docs/orchestration/reports/P5-2-task1-fix1-report.md` §1 / §6 | 写「29 个包」，实测是 **30 个 ok 包**（32 行含 2 个 `[no test files]`） | 纯计数笔误，不影响任何结论 | 下次写报告时按 `go test ./... \| grep -c '^ok'` 数一遍 |

---

## 6. 跨任务提醒（**不是本轮的 finding**，但仍未闭环）

上一轮 §3.5 提的两条**依然成立**，请协调方在 Task 2 的 brief 里写死：

1. **主控重启 ⇒ 版本号从 1 重来**：节点本地版本可能是 37 ⇒ `Newer(1, 37) == false` ⇒
   节点静默不应用配置 ⇒ **必须**实现 Task 2 的 T52.15「404 ⇒ 本地版本归零」，
   且**归零必须发生在重新注册之前**（`Newer(1, 0) == true` 这条已被
   `internal/control/config_test.go:64` 覆盖 ⇒ 链路是通的）。
2. **`config_version` 指标必须做**（T52.16）：否则节点侧语义校验把配置拒了（桶容量 < `MaxImages`）
   这件事，主控侧**完全看不出来**。

---

## 7. 评审过程说明（诚实记录）

- 本轮**没有重复**协调方已跑过的那 5 条变异（P52-M1 / M2 / M3 / M12 + I-2 开关名）；
  我另做了 **3 条自己的探针**（A：`dec.More()` 独立护栏；B：D-4 行序无护栏；
  C：I-2 默认值断言有牙）+ 1 个**仓库外**小程序（`dec.More()` 的边界行为）。
- 改坏实现后**全部用仓库外 pristine 副本**（`/tmp/pristine_fix1`）`cp` 回去，
  **没有用过** `git checkout --` / `git restore`；每次还原后复核了 sha1：
  `internal/control/master/config.go` = `45988988e513f9d753068d5bac58ff12e0dc1b20`、
  `cmd/control/main.go` = `2855e11448835da9c00d69af4c008c11f99656e0`
  （与实现者报告 §5 里写的**完全一致**）。
- 探针与 pristine 目录**已删除**，**没有提交**任何探针改动；
  本轮**没有修改任何实现代码**，只新建了本报告。
- 评审结束时的 `git status --porcelain`：**空**（除本报告这一个待提交文件外）。
- 上一轮的 5 条 Minor 已被协调方记入 `docs/orchestration/deferred-minors.md`（M640~M643），
  本轮的 4 条已记入 M644~M647，**本报告新提的 m1 / m2 / m3 建议补记为 M648~M650**。
