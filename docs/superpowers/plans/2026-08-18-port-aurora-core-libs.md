# Port Aurora Core Libs Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 把 `aurora_upstream` 的 7 个基础库（browserfp / fingerprint / prooftoken / so / turnstile / httpclient / util）复制落地到 gptrgtry，改写 import 路径，`go build ./...` 与 `go test ./...` 全绿。

**Architecture:** gptrgtry 是独立 Go 模块（module `gptrgtry`）。7 个库以原样复制进 `internal/`（只改 `aurora/...` → `gptrgtry/internal/...` 的 import 路径），外部依赖（bogdanfinn/tls-client 生态）从 aurora 的 go.mod/go.sum 继承并按需 tidy 剪枝。`internal/solver` 挑战库**不在本计划范围**（已推迟）。

**Tech Stack:** Go 1.25（本机 `go1.25.0`）、`github.com/bogdanfinn/tls-client`、`github.com/bogdanfinn/fhttp`、`github.com/pkoukk/tiktoken-go`。Windows + Git Bash。

## Global Constraints

- 模块路径：`gptrgtry`；go.mod `go` 指令：`1.25.0`（本机工具链 go1.25.0；aurora 的 `go 1.26.0` 必须降下来，否则无法编译）。
- 复制范围（7 个）：`internal/browserfp`、`internal/fingerprint`、`internal/prooftoken`、`internal/so`、`internal/turnstile`、`internal/httpclient`（含 `bogdanfinn`）、`internal/util`。
- 复制原则：**原样复制，只改 import 路径**；不改任何库逻辑。库的改进回 aurora_upstream 做。
- 跳过 `httpclient/bogdanfinn/tls_client_test.go`（真实站点冒烟测试，依赖 `aurora/typings/chatgpt` + godotenv + 本地代理，超出复制范围）。
- `internal/solver`、流程编排、服务壳、抓包校准：**不在本计划范围**。
- 源目录：`D:/lingoox_workspace/aurora_upstream`；目标：`D:/lingoox_workspace/gptrgtry`。本计划缩写 `SRC` / `DST`。
- 验证命令（Git Bash）：`go build ./...`、`go test ./...`、`go vet ./...`、`gofmt -l .`。
- 每个任务结束提交一次；提交信息末尾附 `Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>`。

---

### Task 1: 模块脚手架 + 复制 `browserfp` + `util`

**Files:**
- Create: `DST/go.mod`、`DST/go.sum`（从 aurora 复制并改写头部）
- Create: `DST/internal/browserfp/browserfp.go`、`DST/internal/browserfp/data.go`
- Create: `DST/internal/util/useragent.go`、`DST/internal/util/util.go`、`DST/internal/util/useragent_test.go`、`DST/internal/util/utils_test.go`

**Interfaces:**
- Consumes: 无 aurora 内部依赖（`browserfp` 仅 stdlib；`util` 依赖外部 `tiktoken-go`）。
- Produces: 包 `gptrgtry/internal/browserfp`（`Init()`/`Get()`/`Generate()`/`UserAgents` 等）、包 `gptrgtry/internal/util`（`FixedUserAgent` 等）。后续 fingerprint/prooftoken/so/turnstile 依赖它们。

- [ ] **Step 1: 复制 go.mod / go.sum 并改写头部**

```bash
SRC=D:/lingoox_workspace/aurora_upstream
DST=D:/lingoox_workspace/gptrgtry
cp "$SRC/go.mod" "$SRC/go.sum" "$DST/"
cd "$DST"
# module aurora → gptrgtry；go 1.26.0 → go 1.25.0（本机工具链）
sed -i 's|^module aurora$|module gptrgtry|' go.mod
sed -i 's|^go 1.26.0$|go 1.25.0|' go.mod
head -3 go.mod
```
Expected: 前 3 行为 `module gptrgtry`、空行、`go 1.25.0`。

- [ ] **Step 2: 复制 browserfp 与 util 生产文件**

```bash
mkdir -p "$DST/internal/browserfp" "$DST/internal/util"
cp "$SRC/internal/browserfp/browserfp.go" "$SRC/internal/browserfp/data.go" "$DST/internal/browserfp/"
cp "$SRC/util/useragent.go" "$SRC/util/util.go" "$SRC/util/useragent_test.go" "$SRC/util/utils_test.go" "$DST/internal/util/"
ls "$DST/internal/browserfp" "$DST/internal/util"
```
Expected: browserfp 2 个文件、util 4 个文件。这两个包无 `aurora/` import，无需改写。

- [ ] **Step 3: go mod tidy 剪枝依赖**

```bash
cd "$DST" && go mod tidy
```
Expected: 成功；go.mod 只剩被实际 import 的依赖（fhttp、tls-client、tiktoken-go 及其传递依赖），gin/goquery/endless 等被移除。

> **已知风险**：若某个传递依赖声明了 `go >= 1.26`（aurora 以 go 1.26.0 构建，个别新依赖可能要求更高），`go mod tidy` 会报 "module requires go >= 1.26.x"。此时把该依赖降级到支持 go 1.25 的版本（如 `go mod edit -require <dep>@<旧版本>`），再重跑 tidy。不要上调 go.mod 的 `go` 指令（本机工具链是 1.25，无法编译更高）。

- [ ] **Step 4: 构建 + 跑 util 测试**

```bash
cd "$DST" && go build ./... && go test ./internal/util/
```
Expected: `go test` 输出 `ok  gptrgtry/internal/util`（useragent/utils 测试通过）。

- [ ] **Step 5: 提交**

```bash
cd "$DST" && git add go.mod go.sum internal/ && git commit -m "$(cat <<'EOF'
feat: scaffold gptrgtry module, port browserfp + util from aurora

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>
EOF
)"
```

---

### Task 2: 复制 `fingerprint` + `so` + `turnstile`

**Files:**
- Create: `DST/internal/fingerprint/fingerprint.go`、`DST/internal/fingerprint/fingerprint_test.go`
- Create: `DST/internal/so/so.go`
- Create: `DST/internal/turnstile/turnstile.go`

**Interfaces:**
- Consumes: `gptrgtry/internal/browserfp`（三个包都依赖它）。
- Produces: 包 `gptrgtry/internal/fingerprint`（`Options`、`Build25(opts) []any`）、包 `gptrgtry/internal/so`（`NewSession`/`Start`/`Snapshot`/`BuildToken`）、包 `gptrgtry/internal/turnstile`（`SolveDX`）。Task 3 的 prooftoken 依赖 fingerprint。

- [ ] **Step 1: 复制三个包**

```bash
SRC=D:/lingoox_workspace/aurora_upstream
DST=D:/lingoox_workspace/gptrgtry
mkdir -p "$DST/internal/fingerprint" "$DST/internal/so" "$DST/internal/turnstile"
cp "$SRC/internal/fingerprint/fingerprint.go" "$SRC/internal/fingerprint/fingerprint_test.go" "$DST/internal/fingerprint/"
cp "$SRC/internal/so/so.go" "$DST/internal/so/"
cp "$SRC/internal/turnstile/turnstile.go" "$DST/internal/turnstile/"
```
Expected: 每包对应文件就位。

- [ ] **Step 2: 改写 `aurora/internal/browserfp` import**

```bash
cd "$DST"
sed -i 's|"aurora/internal/browserfp"|"gptrgtry/internal/browserfp"|g' \
  internal/fingerprint/fingerprint.go internal/fingerprint/fingerprint_test.go \
  internal/so/so.go internal/turnstile/turnstile.go
grep -rn '"aurora/' internal/ || echo "no aurora imports left"
```
Expected: grep 无输出（无残留 aurora import）。

- [ ] **Step 3: 构建 + 跑 fingerprint 测试**

```bash
cd "$DST" && go build ./... && go test ./internal/fingerprint/
```
Expected: `go test` 输出 `ok  gptrgtry/internal/fingerprint`（so/turnstile 无测试文件，仅参与编译）。

- [ ] **Step 4: 提交**

```bash
cd "$DST" && git add internal/ && git commit -m "$(cat <<'EOF'
feat: port fingerprint, so, turnstile from aurora

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>
EOF
)"
```

---

### Task 3: 复制 `prooftoken`

**Files:**
- Create: `DST/internal/prooftoken/prooftoken.go`、`DST/internal/prooftoken/prooftoken_test.go`

**Interfaces:**
- Consumes: `gptrgtry/internal/browserfp`、`gptrgtry/internal/fingerprint`、`gptrgtry/internal/util`。
- Produces: 包 `gptrgtry/internal/prooftoken`（`NewConfig`/`GenerateRequirementsToken`/`SolveProofOfWork`/`BuildSentinelRequestBody`/`BuildSentinelTokenHeader` 等）。这是最重依赖的包，放最后确认整链编译。

- [ ] **Step 1: 复制 prooftoken**

```bash
SRC=D:/lingoox_workspace/aurora_upstream
DST=D:/lingoox_workspace/gptrgtry
mkdir -p "$DST/internal/prooftoken"
cp "$SRC/internal/prooftoken/prooftoken.go" "$SRC/internal/prooftoken/prooftoken_test.go" "$DST/internal/prooftoken/"
```
Expected: 两个文件就位。

- [ ] **Step 2: 改写三个 `aurora/` import**

```bash
cd "$DST"
sed -i \
  -e 's|"aurora/internal/browserfp"|"gptrgtry/internal/browserfp"|g' \
  -e 's|"aurora/internal/fingerprint"|"gptrgtry/internal/fingerprint"|g' \
  -e 's|"aurora/util"|"gptrgtry/internal/util"|g' \
  internal/prooftoken/prooftoken.go internal/prooftoken/prooftoken_test.go
grep -rn '"aurora/' internal/ || echo "no aurora imports left"
```
Expected: grep 无输出。

- [ ] **Step 3: 构建 + 跑 prooftoken 测试**

```bash
cd "$DST" && go build ./... && go test ./internal/prooftoken/
```
Expected: `go test` 输出 `ok  gptrgtry/internal/prooftoken`。

- [ ] **Step 4: 提交**

```bash
cd "$DST" && git add internal/ && git commit -m "$(cat <<'EOF'
feat: port prooftoken from aurora

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>
EOF
)"
```

---

### Task 4: 复制 `httpclient`（含 `bogdanfinn` TLS 实现）

**Files:**
- Create: `DST/internal/httpclient/Iaurorahttpclient.go`
- Create: `DST/internal/httpclient/bogdanfinn/tls_client.go`
- Create: `DST/internal/httpclient/headers_test.go`（新增，见 Step 3）
- **不复制** `SRC/httpclient/bogdanfinn/tls_client_test.go`（真实站点冒烟测试，依赖 `aurora/typings/chatgpt` + godotenv + 本地代理，超出范围）。

**Interfaces:**
- Consumes: `github.com/bogdanfinn/tls-client`、`github.com/bogdanfinn/fhttp`（外部）；`aurora/httpclient` 改写的 `gptrgtry/internal/httpclient`。
- Produces: 包 `gptrgtry/internal/httpclient`（`AuroraHttpClient` 接口、`HttpMethod`、`AuroraHeaders`、`AuroraHeaders.Set`）、包 `gptrgtry/internal/httpclient/bogdanfinn`（`NewStdClient() *TlsClient`）。上层流程用 `NewStdClient()` + `SetProxy` + `Request` 发请求。

- [ ] **Step 1: 复制生产文件（跳过冒烟测试）**

```bash
SRC=D:/lingoox_workspace/aurora_upstream
DST=D:/lingoox_workspace/gptrgtry
mkdir -p "$DST/internal/httpclient/bogdanfinn"
cp "$SRC/httpclient/Iaurorahttpclient.go" "$DST/internal/httpclient/"
cp "$SRC/httpclient/bogdanfinn/tls_client.go" "$DST/internal/httpclient/bogdanfinn/"
ls -R "$DST/internal/httpclient"
```
Expected: `Iaurorahttpclient.go` + `bogdanfinn/tls_client.go`。

- [ ] **Step 2: 改写 `aurora/httpclient` import**

```bash
cd "$DST"
sed -i 's|"aurora/httpclient"|"gptrgtry/internal/httpclient"|g' internal/httpclient/bogdanfinn/tls_client.go
grep -rn '"aurora/' internal/ || echo "no aurora imports left"
```
Expected: grep 无输出。

- [ ] **Step 3: 新增最小单测（httpclient 无自有单测，冒烟测试已跳过）**

创建 `internal/httpclient/headers_test.go`：

```go
package httpclient

import "testing"

func TestAuroraHeadersSet(t *testing.T) {
	h := AuroraHeaders{}
	h.Set("User-Agent", "x")
	h.Set("User-Agent", "y")
	if got := h["User-Agent"]; got != "y" {
		t.Fatalf("User-Agent = %q, want %q", got, "y")
	}
}
```

- [ ] **Step 4: 构建 + 跑测试**

```bash
cd "$DST" && go build ./... && go test ./internal/httpclient/
```
Expected: `go test` 输出 `ok  gptrgtry/internal/httpclient`。

- [ ] **Step 5: 提交**

```bash
cd "$DST" && git add internal/ && git commit -m "$(cat <<'EOF'
feat: port httpclient (bogdanfinn TLS) from aurora

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>
EOF
)"
```

---

### Task 5: 全量验证 + 收尾

**Files:**
- Verify: 全部 `DST/internal/**`

**Interfaces:**
- Consumes: 7 个复制包全部就位。
- Produces: 交付完成标记——`go build ./...`、`go test ./...`、`go vet ./...` 全绿，`gofmt -l .` 无输出。

- [ ] **Step 1: gofmt / vet / build / test 全量跑**

```bash
cd "D:/lingoox_workspace/gptrgtry"
echo "=== gofmt ==="; gofmt -l .
echo "=== vet ==="; go vet ./...
echo "=== build ==="; go build ./...
echo "=== test ==="; go test ./...
```
Expected: gofmt 无输出；vet 无输出；build 无输出；test 输出所有包 `ok`（`gptrgtry/internal/browserfp`、`.../util`、`.../fingerprint`、`.../prooftoken`、`.../httpclient`、`.../so`、`.../turnstile`）。

- [ ] **Step 2: 核对最终文件树与依赖**

```bash
cd "D:/lingoox_workspace/gptrgtry" && find internal -name "*.go" | sort && echo "=== go.mod require ===" && sed -n '/^require/,/^)/p' go.mod
```
Expected: 7 个包的生产/测试文件齐全；go.mod require 仅含实际用到的直接依赖。

- [ ] **Step 3: 清理 go.mod 未用依赖（如有）并提交**

```bash
cd "D:/lingoox_workspace/gptrgtry" && go mod tidy && git status --short
```
Expected: `git status` 为空，或仅 go.mod/go.sum 有 tidy 调整。若有调整：

```bash
cd "D:/lingoox_workspace/gptrgtry" && git add -A && git commit -m "$(cat <<'EOF'
chore: final verification and go.mod tidy

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>
EOF
)"
```
Expected: 工作区干净，`git log --oneline` 显示 5 个提交。

---

## Self-Review 备注（执行前已核对）

- **Spec 覆盖**：spec「当前里程碑」= 复制 7 库 + import 改写 + go.mod + 单测全绿 → Task 1-5 全覆盖；solver/流程/服务壳明确不在计划内（Global Constraints 已列）。
- **依赖顺序**：browserfp/util（无内部依赖）→ fingerprint/so/turnstile（依赖 browserfp）→ prooftoken（依赖 browserfp+fingerprint+util）→ httpclient（依赖自身根包 + 外部）。每任务构建范围只含已复制包，`./...` 不会因未复制的包失败。
- **跳过文件**：`tls_client_test.go` 因超出范围被明确跳过并记录原因。
- **类型一致性**：所有 import 改写后的包路径固定为 `gptrgtry/internal/{browserfp,fingerprint,prooftoken,so,turnstile,httpclient,util}`，跨任务一致。
