# P4-9 · Task 2 · 修复轮次 1/5 报告 —— I-1：`runServe` 用真的 `workerDepsFactory` ⇒ 测试离线的**隐式前提**

- **状态**：完成（**DONE** —— 无顾虑）
- **分支 / worktree**：`feature+p2-imgapi-fingerprint-templates`（worktree `worktree-feature+p2-imgapi-fingerprint-templates`）
- **commit**：**就是包含本报告的那一次提交**（`git log -1 --format=%H` 可查；本报告与代码一起提交 ⇒ sha 自指）
- **一句话测试摘要**：`go build ./... && go vet ./... && go test ./... -count=1` **全绿**（26 个包）；改动范围 = **恰好 `cmd/gateway/main_test.go` 一个文件**（+25 行）；`git show :cmd/gateway/main_test.go | gofmt -d` **空**。

---

## 一、要修的发现（Task 2 评审的 Important-1，逐字）

> **Important-1**：`cmd/gateway/main.go:423` + `cmd/gateway/main_test.go:705` ——
> `runServe` 无条件用真的 `workerDepsFactory`，而 T48.17 只换了 `clientFactory` 没换它 ⇒
> 网关一起来 worker 就自动开跑扫真账号库；当前仅因那条用例的账号库是空的才仍离线，
> 将来一次「插个号」的改动就会让测试真的打到 `auth.openai.com`/`chatgpt.com`
> （轮换运营号 token 的同款事故）。非规格违规，建议测试侧 3 行修掉。

**协调方已拍板**：取评审者第 2 条（给 T48.17 补一个与 `useFakeClient(t)` 同款的 `t.Cleanup` 假工厂）；
第 1 条（`TestMain` 全局兜底）与第 3 条（守卫用例）**不做**。

**本轮范围**：**只许改 `cmd/gateway/main_test.go`** ⇒ 已守住（见 §二）。

---

## 二、改动逐行说明（**只有这一个文件**）

`git diff --cached --stat`：

```
 cmd/gateway/main_test.go | 25 +++++++++++++++++++++++++
 1 file changed, 25 insertions(+)
```

**三处改动**，其余一个字没动：

### 2.1 import 块加一行 `"errors"`

```go
 import (
 	"bytes"
 	"context"
+	"errors"
 	"io"
```

> ⚠️ `main_test.go` 的 import 块原先没有 `"errors"` ⇒ 方案允许加这一行。

### 2.2 新增 `useFakeWorkerDeps(t)`（放在 `useFakeClient` 之后，「测试替身」那一节里）

```go
// useFakeWorkerDeps 把 workerDepsFactory 换成**永不联网**的假依赖,测试结束自动还原。
//
// ⚠️ **为什么要有它**:runServe 无条件用真的 workerDepsFactory
// ⇒ 网关一起来,三个 worker 就立刻开跑,扫的是**真账号库**
// ⇒ 测试一旦往那条用例的库里插一个号,就会真的打到 auth.openai.com / chatgpt.com
// ⇒ 续期是**轮换操作** ⇒ 运营的号会被轮换掉(不可逆)。
//
// ⚠️ **假实现复用 worker_test.go 里已有的那两个** —— 同一个 package main。
func useFakeWorkerDeps(t *testing.T) {
	t.Helper()
	old := workerDepsFactory
	workerDepsFactory = func(store pool.Store) workerDeps {
		return workerDeps{
			store:     store,
			refresher: &fakeRefresher{err: errors.New("占位续期失败:测试不许联网")},
			prober:    &fakeProber{err: errors.New("占位额度失败:测试不许联网")},
		}
	}
	t.Cleanup(func() { workerDepsFactory = old })
}
```

- **套路与 `useFakeClient(t)` 完全同款**：换掉全局接线点 + `t.Cleanup` 还原 ⇒ 测试之间不串味；
- **假实现复用** `worker_test.go` 里已有的 `fakeRefresher` / `fakeProber`（同一个 package `main`）⇒ **没有另抄一份**；
- 两个假实现**恒失败** ⇒ 不改任何账号的状态，也不发任何网络请求；
- 凭据/错误文本里**没有任何真实邮箱 / token**（`占位续期失败:测试不许联网`）。

### 2.3 `TestRunServeShutsDownGracefully`（T48.17）里加一行

```go
 func TestRunServeShutsDownGracefully(t *testing.T) {
 	useFakeClient(t)
+	// ⚠️ **后台 worker 也得换假的** —— 否则 worker 一起来就扫真账号库
+	// ⇒ 一旦那条用例的库里插了号,测试就会真的打到上游(续期是轮换操作,不可逆)。
+	useFakeWorkerDeps(t)
 	ts := newTestStores(t)
```

⇒ **紧挨 `useFakeClient(t)`**，与方案第七轮订正后的原文一致。

### 2.4 没碰的东西（逐条核过）

| 文件 | 状态 |
|---|---|
| `cmd/gateway/worker.go` | **一个字没动**（Task 1 的交付物） |
| `cmd/gateway/main.go` | **一个字没动**（生产代码不许动） |
| `cmd/gateway/worker_test.go` | **一个字没动**（只**复用**它的 `fakeRefresher` / `fakeProber`，没有抄、没有改） |
| `internal/**`、`go.mod` / `go.sum`、`config/**` | **一个字没动** |
| `docs/orchestration/tasks/P4-9.md`（卡片状态） | **一个字没动**（由协调方统一改写） |

⇒ **没有用 `git checkout --` / `git restore`**；**没有 `git add -A`**（一律显式 pathspec）。

---

## 三、测试证据（命令 + rc）

### 3.1 全仓验收

```bash
env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
  go build ./... && go vet ./... && go test ./... -count=1
```

- `go build ./...` → **rc=0**
- `go vet ./...` → **rc=0**
- `go test ./... -count=1` → **rc=0**，**26 个包全绿**
  （`cmd/gateway` 3.891s、`internal/pool` 5.282s、`internal/pool/sqlite` 3.124s、`internal/auth` 0.290s …）
  ⚠️ **跑测试前已剥掉 `OPENAI_*` 环境变量**（否则 `go test` 会真的去 `auth.openai.com` 换 token）。

### 3.2 索引版 gofmt

```bash
git show :cmd/gateway/main_test.go | gofmt -d
```

→ **空**（干净）。

### 3.3 改动范围

```bash
git diff --cached --stat   # ⇒ 只有 cmd/gateway/main_test.go（+25 行）
```

### 3.4 自查（**仓库外副本** `D:/tmp/p49-fix1`，**用完即删**，**没有** `git checkout --`）

在副本里放了一个**临时**的自查用例（`zz_scratch_test.go`，**只存在于副本里、没有进仓库、已随副本删除**），
用来证明「装了假工厂之后，后台 worker 打到的就是假续期器，而不是真上游」：

- 造一个**有号**的账号库（一个 `need_refresh` 的号，**占位凭据**），
- 把 `workerDepsFactory` 换成持有 `*fakeRefresher` 的假工厂，
- 起 `runServe`（周期 20ms），等假续期器被调用，
- **断言**：`ref.Calls() >= 1`（⇒ worker 真的在跑，且走的是假工厂），
  且账号的 `status` / `access_token` **一个字节没动**（⇒ 假实现恒失败、不改状态）。

实测输出：

```
=== RUN   TestScratchFakeWorkerDepsIsUsed
    zz_scratch_test.go:76: 假续期器被调用 1 次 ⇒ worker 走的是假工厂,没碰上游
--- PASS: TestScratchFakeWorkerDepsIsUsed (0.08s)
PASS
ok  	gptrgtry/cmd/gateway	0.269s
```

⇒ **这条缝确实被关上了**：装了假工厂 ⇒ worker 的续期/额度调用**只落到注入的假实现上**。

**顺带核实「风险是真的」**：`internal/pool/authrefresh` 的 `BaseURL` 留空时用 `auth.Base`，
`internal/pool/imgquota` 留空时用 `imgapi.DefaultBaseURL` ⇒ **真依赖默认就指着真上游**
⇒ 评审 I-1 说的「一旦那条用例的库里插了号就会真打到 `auth.openai.com` / `chatgpt.com`」**成立**，
本轮把它从「隐式前提（库恰好是空的）」变成「**显式的假依赖**」。

---

## 四、自查结论

| 项 | 结论 |
|---|---|
| 改动范围 | ✔ **恰好 `cmd/gateway/main_test.go`**（三处：import + 一个 helper + 一行调用） |
| 有没有动生产代码 | ✔ **没有**（`worker.go` / `main.go` / `worker_test.go` / `internal/**` 一个字没动） |
| 有没有重抄假实现 | ✔ **没有**（复用 `worker_test.go` 的 `fakeRefresher` / `fakeProber`） |
| 有没有碰真上游 | ✔ **没有**（假实现恒失败 ⇒ 不发网络请求；全程离线） |
| 有没有真实凭据 | ✔ **没有**（`ops@example.invalid` / `placeholder-access-token` / `placeholder-refresh-token`） |
| `t.Cleanup` 还原 | ✔ 装了假工厂就一定还原（测试之间不串味） |
| gofmt（索引版） | ✔ 空 |
| 全仓 build/vet/test | ✔ 全绿（26 个包） |
| 还原手法 | ✔ 没有用 `git checkout --` / `git restore`；临时副本用完即删 |

---

## 五、顾虑

**无**（本轮只有一条发现要修，已修完；9 条 Minor 按 SDD 规则不进修复循环，已记进
`docs/orchestration/deferred-minors.md` 的 M582~M590）。

> 一条**记录性**说明（不改代码、供协调方知悉）：本轮把「T48.17 会扫真账号库」这条缝关上了，
> 但**别的**用例若将来要起 `runServe` 且账号库里有号，**同样**必须装 `useFakeWorkerDeps(t)`
> —— 评审的第 1 条（`TestMain` 全局兜底）**不做**，所以这个约定只落在「谁起 runServe 谁负责装」上。
> 当前 `cmd/gateway` 里**只有 T48.17 与 T49.12 两条**会起 `runServe`：**两条都装了假依赖**
> （T49.12 自己换 `workerDepsFactory`）⇒ **当下没有漏网的**。

---

## 六、提交

```bash
git add -- cmd/gateway/main_test.go docs/orchestration/reports/P4-9-task2-fix1-report.md
git commit -m "test(gateway): T48.17 换掉 workerDepsFactory,别让后台 worker 真去扫上游

Co-Authored-By: Claude Code <noreply@anthropic.com>" -- \
  cmd/gateway/main_test.go docs/orchestration/reports/P4-9-task2-fix1-report.md
```

commit sha：**就是包含本报告的那一次提交**（见 §一；`git log -1 --format=%H`）。
