# P5-2 Task 1 · 修复轮 1/5 报告 —— I-1 / I-2 / I-3 + D-4 / D-5

> 本报告对应 **Task 1 的修复轮 1/5**
> (任务书:`.superpowers/sdd/2026-12-04-p5-2-config-pushdown/task-1-fix1-brief.md`;
> 上一轮交付:`1641b61`;上一轮报告:`docs/orchestration/reports/P5-2-task1-report.md`)。
> **卡片 `docs/orchestration/tasks/P5-2.md` 未改动**(状态由协调方统一改写)。
> 这一轮**只**修三条 Important + 两处附带项,**没有顺手做别的**。

---

## 1. 状态摘要

| 项 | 值 |
|---|---|
| 状态 | **DONE_WITH_CONCERNS**(顾虑见 §7;要紧的一条是「**大小写**拼错仍然抓不住」,见 §7.1) |
| 改动文件 | 5 个改 + 1 个新建,**全部在 fix1 brief 的允许清单内** —— 详见 §2 |
| 验收命令 | `go build ./... && go vet ./... && go test ./... -count=1` ⇒ **全绿**(29 个包) |
| 格式 | `git show :<file> \| gofmt -d` 对本轮动的 5 个 go 文件逐个查过 ⇒ **全为空** |
| 变异自证 | **P52-M12(新增)+ P52-M1/M2/M3(复跑)** 四条全部按预期变红,每条都用**仓库外**的 pristine 副本 `cp` 回去 + `sha1sum` 复核(见 §5) |
| I-1 校验 | 补回的 8 行与基线 `git show d6483ff:cmd/control/main_test.go` **逐字节相同**(`diff` 空) |
| 凭据卫生 | 只有占位密钥 `test-control-secret`;测试全部离线(`httptest` / 内核临时端口) |
| 第三方依赖 | **零**(只用标准库) |

---

## 2. 改了哪些文件

| 文件 | 位置 | 改动 |
|---|---|---|
| `internal/control/master/config.go` | `internal/control/master/config.go:4` | 新增 import `bytes` |
| | `internal/control/master/config.go:60-73` | **I-3**:`json.Unmarshal` ⇒ `json.Decoder` + `DisallowUnknownFields()` + `dec.More()` 尾部检查 |
| `internal/control/master/config_test.go` | `internal/control/master/config_test.go:260` | **I-3**:新增用例 **T52.23**「字段名拼错时报错并沿用旧配置」(含两个子用例) |
| `cmd/control/main.go` | `cmd/control/main.go:203-224` | **D-4**:`runMaster` 里「控制面已启动」那行提示**挪到预读与 `go reloadRules` 之后** |
| `cmd/control/main_test.go` | `cmd/control/main_test.go:262-270` | **I-1**:把被删掉的 8 行断言**原样**加回 `TestRunMaster_起真服务器` |
| | `cmd/control/main_test.go:736` | 新增辅助 `masterAddrFrom`(D-4 的连带修改,见 §4.2) |
| | `cmd/control/main_test.go:905` | **I-2**:新增用例 `TestT52_9_命令行开关名与值被认出来`(真走 `parseCommand`) |
| `docs/orchestration/reports/P5-2-task1-report.md` | §1 状态摘要 | **D-5**:加一行「修复轮 1/5」索引 |
| | §3.2 / §3.3 | **D-5**:订正「启动时先读一次」的定性(它**本来就在**参考实现 §3.7 里,不是偏离)—— **保留历史痕迹**,原文照留 |
| `docs/orchestration/reports/P5-2-task1-fix1-report.md` | — | 本报告(新建) |

本轮 `git diff --stat`(对 `1641b61`):

```
 cmd/control/main.go                             |  6 +-
 cmd/control/main_test.go                        | 83 +++++++++++++++++++++++++++-
 docs/orchestration/reports/P5-2-task1-report.md | 17 +++++
 internal/control/master/config.go               | 15 ++++-
 internal/control/master/config_test.go          | 48 ++++++++++++
 5 files changed, 164 insertions(+), 5 deletions(-)
```

⚠️ **`internal/control/master/server.go` 本轮零改动**(变异 P52-M3 复跑后还原,`git diff` 为空)。

---

## 3. 三条 Important

### 3.1 I-1 · 把删掉的断言**原样**加回去

**问题**:上一轮我在 `cmd/control/main_test.go` 的 `TestRunMaster_起真服务器` 里
**删掉**了 8 行(「主控收到取消后干净退出」那段 `cancel()` + `select`),
而 brief 明令该文件「只许**加**断言,别改既有断言」。
⚠️ 偏偏这一轮给 `runMaster` 加了新 goroutine(`reloadRules`)⇒ 这条断言正是最该留住的那条。

**改法**(`cmd/control/main_test.go:262-270`,**逐字节照抄基线**):

```go
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("主控退出时报错: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("超时:主控没有退出")
	}
}
```

**证明它是「原样」的**(不是重写):

```bash
$ git show d6483ff:cmd/control/main_test.go | sed -n '/func TestRunMaster_起真服务器/,/^}/p' > /tmp/base_fn.txt
$ sed -n '/func TestRunMaster_起真服务器/,/^}/p' cmd/control/main_test.go > /tmp/now_fn.txt
$ diff /tmp/base_fn.txt /tmp/now_fn.txt && echo "IDENTICAL_TO_BASELINE"
IDENTICAL_TO_BASELINE
```

⚠️ **整个文件对基线只增不删**:

```bash
$ git diff d6483ff -- cmd/control/main_test.go | grep "^-" | grep -v "^---"
(空)
```

⇒ 整个 `cmd/control/main_test.go` 相对基线**没有一行被删或被改**。

**它真的跑绿**(不是「加回去就完事」):

```
--- PASS: TestRunMaster_起真服务器 (0.01s)
```

⚠️ 顺带说明:`runMaster` 现在多了 `reloadRules` 这个 goroutine,
但它**跟着 ctx 走**(`select { case <-ctx.Done(): return ... }`)⇒
`cancel()` 之后主控干净退出、`runMaster` 返回 `nil` ⇒ 这条断言守的就是这件事。

### 3.2 I-2 · 补一条**走 `parseCommand`** 的用例

**问题**:上一轮我新增的 `TestT52_7_…` / `TestT52_8_…` 是**直接构造 `options{…}` 结构体**的
⇒ **命令行解析这条路径一次都没走过** ⇒ 开关名写错了也没人知道。
(协调方实测:把 `-rules-file` 改成 `-rulesfiles`,`cmd/control` 整包仍然全绿。)

**改法**(`cmd/control/main_test.go:905`):新增 `TestT52_9_命令行开关名与值被认出来`,
**真的调 `parseCommand`**(flag 解析跑一遍),三个子用例:

1. **`两个开关名与值`**:`parseCommand([]string{"master", "-rules-file=/tmp/rules.json", "-rules-interval=5s"})`
   ⇒ 断言 `cmd.opts.rulesFile == "/tmp/rules.json"`、`cmd.opts.rulesInterval == 5*time.Second`。
   ⚠️ **名字与值两条都钉死** —— 只钉值不钉名,换个名字照样全绿。
2. **`不给这两个开关时的默认值`**:`rulesFile == ""`(默认不启用下发)、
   `rulesInterval == defaultRulesInterval`(2s)。
3. **`开关名拼错要被拒`**:`-rulesfiles=…` ⇒ `parseCommand` 必须**报错**
   (证明「名字不对 ⇒ 报错」,而不是「安静地什么都不发生」)。

⚠️ flag 的报错输出写到 `bytes.Buffer`,**不打到 `os.Stderr`** ⇒ 测试日志干净。

**实际输出**:

```
--- PASS: TestT52_9_命令行开关名与值被认出来 (0.00s)
    --- PASS: TestT52_9_命令行开关名与值被认出来/两个开关名与值 (0.00s)
    --- PASS: TestT52_9_命令行开关名与值被认出来/不给这两个开关时的默认值 (0.00s)
    --- PASS: TestT52_9_命令行开关名与值被认出来/开关名拼错要被拒 (0.00s)
```

**把协调方的实测场景原样复现一遍(额外证据)**:把实现里的开关名改成 `-rulesfiles`
⇒ `cmd/control` **整包变红**:

```
$ python - <<'EOF'   # 把 "rules-file" 改成 "rulesfiles"
EOF
$ go test ./cmd/control/ -count=1
--- FAIL: TestT52_9_命令行开关名与值被认出来 (0.00s)
FAIL
FAIL	gptrgtry/cmd/control	2.762s
```

⇒ 上一轮「改名也全绿」的那个洞**已经堵上**。还原后 sha1 与变异前一致
(`2855e11448835da9c00d69af4c008c11f99656e0`)。

### 3.3 I-3 · 字段名拼错必须报错

**问题**:`internal/control/master/config.go` 用普通 `json.Unmarshal`
⇒ 它**静默忽略**不认识的字段 ⇒ 运维把 `global_rate` 写成 `globalRate`
⇒ **全局限流被静默关掉,不报错、不留痕迹**。

**改法**(`internal/control/master/config.go:60-73`,**照方案 §3.3 的新参考实现逐字抄**):

```go
	// ⚠️ **不许静默忽略拼错的字段名** —— `json.Unmarshal` 遇到 `globalRate`
	// (json tag 是 `global_rate`)**照单全收地忽略掉** ⇒ 全局限流被静默关掉,
	// 而且**不报错、不留痕迹** ⇒ 运维以为限流开着,其实没开。
	// ⇒ 用 `DisallowUnknownFields` 让它**报错** ⇒ 沿用旧配置 + 日志里看得见。
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var cfg control.NodeConfig
	if err := dec.Decode(&cfg); err != nil {
		return false, fmt.Errorf("规则文件 %s 不是合法的 JSON(或含不认识的字段): %w", s.path, err)
	}
	// ⚠️ **不许有第二个 JSON** —— `Decode` 只读第一个,后面的会被静默忽略。
	if dec.More() {
		return false, fmt.Errorf("规则文件 %s 里有多余的内容", s.path)
	}
```

⚠️ `dec.More()` 这一条**不是为了「字段名」**,是为了堵「文件里有第二个 JSON」
(`Decode` 只读第一个,后面的被静默忽略)。

**配套用例 T52.23**(`internal/control/master/config_test.go:260`):

```go
func TestConfigStore_字段名拼错时报错并沿用旧配置(t *testing.T) {
	…
	t.Run("字段名拼错(globalRate)", func(t *testing.T) {
		writeRules(t, path, `{"concurrency":4,"globalRate":5,"RATE":9}`)
		changed, err := cs.Reload()
		if err == nil { t.Fatal("字段名拼错时应当报错(否则限流会被静默关掉)") }
		if changed { t.Fatal("字段名拼错时 changed 应当是 false") }
		if !strings.Contains(err.Error(), "globalRate") {
			t.Fatalf("错误文本里应当点名 globalRate,实际: %v", err)
		}
		assertSnapshot(t, cs.Snapshot(), 1, want)   // 旧配置原封不动、版本号不涨
	})

	t.Run("文件里有第二个 JSON", func(t *testing.T) {
		writeRules(t, path, `{"concurrency":4} {"concurrency":9}`)
		…
		assertSnapshot(t, cs.Snapshot(), 1, want)
	})
}
```

⚠️ 用的就是**协调方实测里那份文件**(`{"concurrency":4,"globalRate":5,"RATE":9}`)。

**实际输出**:

```
--- PASS: TestConfigStore_字段名拼错时报错并沿用旧配置 (0.01s)
    --- PASS: TestConfigStore_字段名拼错时报错并沿用旧配置/字段名拼错(globalRate) (0.00s)
    --- PASS: TestConfigStore_字段名拼错时报错并沿用旧配置/文件里有第二个_JSON (0.00s)
```

⚠️ **既有用例没被这次改动打坏**:`TestConfigStore_规则文件不是合法JSON时旧配置不变`
(`{"concurrency": 4, 这不是 JSON`)在新解码器下**照样报错**(`json.Decoder` 一样报语法错),
`TestConfigStore_*` 其余六条全部 PASS(见 §4)。

---

## 4. 两处附带项

### 4.1 D-4 · 「控制面已启动」提示挪到预读之后

**改法**(`cmd/control/main.go:203-224`),顺序改成
**监听 → 预读 → 起重读 goroutine → 打「已启动」**:

```go
	ln, err := net.Listen("tcp", cmd.opts.addr)
	if err != nil {
		return err
	}

	// ⚠️ **启动时先读一次规则文件** —— 主控从这一刻起就有配置可下发:
	// 节点注册/心跳立刻就能拿到快照,不用干等一个心跳周期(默认 10 秒)。
	// ⚠️ **必须在 Serve 之前读** —— 否则主控刚起来的这一小段时间里,
	// 节点会注册到一个「手上没有配置」的主控。
	if configs.Path() != "" {
		reportReload(configs, stdout)
	}

	// ⚠️ **规则文件是「配置的唯一真源」** —— 主控定期重读,变了才换版本。
	// ⚠️ **读失败只记日志、不崩** —— 运维把文件写坏了不该把主控带走
	// (主控一挂,全部节点的心跳都拿到 404 ⇒ 重新注册风暴)。
	go reloadRules(ctx, configs, cmd.opts.rulesInterval, stdout)

	// ⚠️ **「已启动」这行提示必须打在预读之后** —— 它是运维的「我起来了」信号,
	// 也是测试等「可以发请求了」的信号 ⇒ 打在预读之前 ⇒ 有一段窗口里
	// 主控「已启动」却**手上没有配置** ⇒ 这段时间注册进来的节点拿不到配置。
	fmt.Fprintf(stdout, "控制面已启动: %s\n", ln.Addr())
```

⇒ **「看到已启动」⇒「主控手上已经有配置」** 变成了一条**确定**的因果,
测试不再有偶发窗口(原来那一段是真实的 flaky 源)。

### 4.2 D-4 的**连带修改**(必须做,否则测试直接崩)

⚠️ **stdout 的行序变了**:给了 `-rules-file` 时,「控制面: 规则文件已更新(版本 N)」
现在打在「控制面已启动」**之前** ⇒ 上一轮我那个 `startMaster` 辅助函数
用「整段输出 TrimPrefix」抠地址会**抠不出来**(整段开头不是「控制面已启动:」)。

**改法**(`cmd/control/main_test.go:736`):抽出 `masterAddrFrom(out)`,按「标记 → 换行」取地址:

```go
func masterAddrFrom(out string) string {
	const mark = "控制面已启动:"
	idx := strings.Index(out, mark)
	if idx < 0 {
		return ""
	}
	rest := out[idx+len(mark):]
	if nl := strings.IndexAny(rest, "\r\n"); nl >= 0 {
		rest = rest[:nl]
	}
	return strings.TrimSpace(rest)
}
```

⚠️ **既有那条基线测试没动**:`TestRunMaster_起真服务器` 里
「整段输出 TrimPrefix」的写法**原样保留**(不许改既有断言);
它那条路径**没有 `-rules-file`** ⇒ stdout 里没有预读那行 ⇒ 照常工作
(实测 PASS)。

### 4.3 D-5 · 订正上一轮报告的定性

**改法**(`docs/orchestration/reports/P5-2-task1-report.md`):

- **§1 状态摘要**:加一行「**修复轮 1/5**」,列出这一轮的五件事并指向本报告。
- **§3.2**:加了一段 **【修复轮 1/5 订正 · D-5】** 的说明 ——
  ⚠️ 「启动时先读一次」**本来就在参考实现里**(方案 §3.7 的 `runMaster` 尾部
  `if configs.Path() != "" { reportReload(configs, stdout) }`)⇒
  **它不是偏离**,原文里把它写成「偏离」是**定性错误**;
  真正的偏离只剩 §3.1(版本号自增拆两支)与 §3.3(`reloadRules` 里不重复首读)。
  ⚠️ **原文照留、痕迹不删**(只在上面加订正块)。
- **§3.3**:同样加了一行订正(它**仍然是**偏离)。

---

## 5. 变异自证

**流程**(每条都一样):

1. 把被改的文件 `cp` 到**仓库外**的 pristine 目录(`mktemp -d` ⇒ **不在 worktree 里**);
2. 记下变异前的 `sha1sum`;
3. 打上锚点(**逐字、命中数必须 = 1**),跑相关测试 ⇒ **必须真红**(编译失败 / panic 算**假红**);
4. 用 `cp` 从仓库外把 pristine 拷回去(**没有用 `git checkout --` / `git restore`**);
5. `sha1sum` 复核**与变异前一致** + `diff -q` 无差异。

本轮 pristine 目录:`/tmp/tmp.XXXX`(仓库外),内含
`internal/control/master/config.go`、`internal/control/master/server.go`、
`cmd/control/main.go` 的原始副本。**用完已删。**

### 5.1 P52-M12(新增)· 去掉 `dec.DisallowUnknownFields()` ⇒ T52.23 必须变红

| 项 | 值 |
|---|---|
| 文件 | `internal/control/master/config.go` |
| 锚点 | `dec.DisallowUnknownFields()` |
| **命中数** | **1** |
| 改法 | 那一行替换成注释(⇒ 编译得过、行为变坏) |
| 跑的测试 | `go test ./internal/control/master/ -count=1 -run 'TestConfigStore'` |

实际输出:

```
--- FAIL: TestConfigStore_字段名拼错时报错并沿用旧配置 (0.01s)
    --- FAIL: TestConfigStore_字段名拼错时报错并沿用旧配置/字段名拼错(globalRate) (0.00s)
        config_test.go:274: 字段名拼错时应当报错(否则限流会被静默关掉)
    --- FAIL: TestConfigStore_字段名拼错时报错并沿用旧配置/文件里有第二个_JSON (0.00s)
        config_test.go:297: 快照版本 = 2, 期望 1
FAIL
FAIL	gptrgtry/internal/control/master	1.654s
```

**红在 T52.23**(两个子用例都红:第一个「没报错」,第二个因为第一份坏配置被当成好配置应用了 ⇒ 版本号涨了)。

还原后:

```
45988988e513f9d753068d5bac58ff12e0dc1b20 *internal/control/master/config.go
diff -q: 无差异
```

**还原后 sha1 = `45988988e513f9d753068d5bac58ff12e0dc1b20`,与变异前一致。**

### 5.2 P52-M1(复跑)· 内容变了**不** `version++` ⇒ T52.6

| 项 | 值 |
|---|---|
| 锚点 | `s.version++` |
| **命中数** | **1** |
| 改法 | `s.version++` ⇒ `s.version = s.version // 变异：不自增` |
| 跑的测试 | `go test ./internal/control/master/ -count=1` |

```
--- FAIL: TestConfigStore_内容变了时版本号加一并整体替换 (0.01s)
    config_test.go:201: 快照版本 = 1, 期望 2
FAIL
FAIL	gptrgtry/internal/control/master	2.234s
```

**红在 T52.6,且只红在 T52.6**(锚点没被本轮改动影响 —— `s.version++` 仍在 `Reload` 里那唯一一处)。

还原后 sha1 = `45988988e513f9d753068d5bac58ff12e0dc1b20` ✔(与变异前一致)。

### 5.3 P52-M2(复跑)· 读文件失败时把 `has` 置成 `false` ⇒ T52.1

| 项 | 值 |
|---|---|
| 锚点 | `return false, fmt.Errorf("读规则文件 %s 失败: %w", s.path, err)` |
| **命中数** | **1** |
| 改法 | 在这一行**前面**插入 `s.mu.Lock(); s.has = false; s.mu.Unlock()` |
| 跑的测试 | `go test ./internal/control/master/ -count=1` |

```
--- FAIL: TestConfigStore_规则文件读不到时旧配置不变 (0.01s)
    config_test.go:71: 快照是 nil,期望版本 1 的配置 {Concurrency:4 Rate:2 Burst:8 GlobalRate:10 GlobalBurst:20}
FAIL
FAIL	gptrgtry/internal/control/master	2.358s
```

**红在 T52.1**,只红在 T52.1。

还原后 sha1 = `45988988e513f9d753068d5bac58ff12e0dc1b20` ✔。

### 5.4 P52-M3(复跑)· `handleHeartbeat` 的响应里**不带** `Config` ⇒ T52.8

| 项 | 值 |
|---|---|
| 文件 | `internal/control/master/server.go`(**本轮零改动**) |
| 锚点 | 两行块:「// ⚠️ **心跳响应是配置的主通道** —— 每次心跳比一次版本,大的才应用。」+ `resp.Config = s.configs.Snapshot()` |
| **命中数** | **1**(两行块整体;单看 `resp.Config = s.configs.Snapshot()` 会命中 2 次 —— 注册那处也有) |
| 改法 | 删掉代码行、只留注释 |
| 跑的测试 | `go test ./internal/control/master/ -count=1` |

```
--- FAIL: TestServer_心跳响应带配置快照 (0.01s)
    server_test.go:570: 心跳响应里没有配置快照(体={"ok":true,"heartbeat_interval_seconds":10}
        )
FAIL
FAIL	gptrgtry/internal/control/master	2.202s
```

**红在 T52.8**,只红在 T52.8。

还原后 sha1 = `54dfe402f3eb348195ed1711984b8fd7ebce8af8` ✔(与变异前一致;
`git diff` 显示 `server.go` 本轮**零改动**)。

### 5.5 额外证据(I-2)· 把开关名改成 `-rulesfiles` ⇒ `cmd/control` 整包变红

见 §3.2 的实测输出。锚点 `"rules-file"`(命中数 1),
还原后 sha1 = `2855e11448835da9c00d69af4c008c11f99656e0` ✔。

### 5.6 汇总

| 变异 | 锚点命中数 | 红在 | 真红? | 还原后 sha1 |
|---|---|---|---|---|
| **P52-M12** | 1 | **T52.23** | 是(断言失败) | `45988988e513f9d753068d5bac58ff12e0dc1b20` ✔ |
| P52-M1(复跑) | 1 | T52.6 | 是(断言失败) | `45988988e513f9d753068d5bac58ff12e0dc1b20` ✔ |
| P52-M2(复跑) | 1 | T52.1 | 是(断言失败) | `45988988e513f9d753068d5bac58ff12e0dc1b20` ✔ |
| P52-M3(复跑) | 1(两行块) | T52.8 | 是(断言失败) | `54dfe402f3eb348195ed1711984b8fd7ebce8af8` ✔ |
| (额外)I-2 | 1 | `TestT52_9` | 是(断言失败) | `2855e11448835da9c00d69af4c008c11f99656e0` ✔ |

⚠️ 四条(加额外那条)**没有一条是编译失败或 panic** —— 全是断言不成立。
⚠️ 变异期间工作区里是**故意改坏的代码**,**没有提交进去**
(提交前 `git diff` 与索引一致 ⇒ 工作区 == 索引 == pristine)。

---

## 6. 验收命令与格式

```bash
env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
  go build ./... && go vet ./... && go test ./... -count=1
```

```
ok  	gptrgtry/cmd/control	3.698s
ok  	gptrgtry/cmd/gateway	4.775s
ok  	gptrgtry/cmd/regtest	0.673s
ok  	gptrgtry/internal/auth	0.268s
ok  	gptrgtry/internal/browserfp	0.715s
ok  	gptrgtry/internal/cliconf	0.721s
ok  	gptrgtry/internal/control	0.743s
ok  	gptrgtry/internal/control/agent	2.506s
ok  	gptrgtry/internal/control/master	3.088s
ok  	gptrgtry/internal/fingerprint	0.698s
ok  	gptrgtry/internal/gateway	0.487s
ok  	gptrgtry/internal/httpclient	0.948s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	1.059s
ok  	gptrgtry/internal/mailbox	2.273s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.684s
ok  	gptrgtry/internal/pool	5.480s
ok  	gptrgtry/internal/pool/authrefresh	0.240s
ok  	gptrgtry/internal/pool/errmap	1.061s
ok  	gptrgtry/internal/pool/imgquota	0.216s
ok  	gptrgtry/internal/pool/sqlite	3.551s
ok  	gptrgtry/internal/prooftoken	1.005s
ok  	gptrgtry/internal/proxy	0.267s
ok  	gptrgtry/internal/register	0.359s
ok  	gptrgtry/internal/sentinel	0.346s
ok  	gptrgtry/internal/so	0.636s
ok  	gptrgtry/internal/token	1.646s
ok  	gptrgtry/internal/totp	0.509s
ok  	gptrgtry/internal/turnstile	0.883s
ok  	gptrgtry/internal/usage	1.585s
ok  	gptrgtry/internal/util	0.648s
```

(29 个包,全绿。)

**本轮涉及的包的逐条输出**:

```
--- PASS: TestConfigStore_规则文件读不到时旧配置不变 (0.00s)
--- PASS: TestConfigStore_规则文件不是合法JSON时旧配置不变 (0.00s)
--- PASS: TestConfigStore_规则文件内容非法时旧配置不变 (0.01s)
    --- PASS: TestConfigStore_规则文件内容非法时旧配置不变/并发数为负 (0.00s)
    --- PASS: TestConfigStore_规则文件内容非法时旧配置不变/速率为负 (0.00s)
    --- PASS: TestConfigStore_规则文件内容非法时旧配置不变/桶容量为负 (0.00s)
    --- PASS: TestConfigStore_规则文件内容非法时旧配置不变/全局速率为负 (0.00s)
    --- PASS: TestConfigStore_规则文件内容非法时旧配置不变/全局桶容量为负 (0.00s)
--- PASS: TestConfigStore_首次读到有效配置 (0.00s)
--- PASS: TestConfigStore_内容没变时版本号不变 (0.00s)
--- PASS: TestConfigStore_内容变了时版本号加一并整体替换 (0.00s)
--- PASS: TestConfigStore_没配置文件时不下发 (0.00s)
--- PASS: TestConfigStore_字段名拼错时报错并沿用旧配置 (0.01s)
    --- PASS: TestConfigStore_字段名拼错时报错并沿用旧配置/字段名拼错(globalRate) (0.00s)
    --- PASS: TestConfigStore_字段名拼错时报错并沿用旧配置/文件里有第二个_JSON (0.00s)
--- PASS: TestServer_心跳响应带配置快照 (0.01s)
--- PASS: TestServer_注册响应带配置快照 (0.01s)
--- PASS: TestServer_没挂配置仓库时响应里不带配置 (0.00s)
ok  	gptrgtry/internal/control/master	1.854s
--- PASS: TestRunMaster_起真服务器 (0.01s)
--- PASS: TestT52_7_主控没给规则文件就不下发 (0.01s)
--- PASS: TestT52_8_主控按规则文件下发并热更新 (0.03s)
--- PASS: TestT52_8_规则文件写坏了只记日志不崩 (0.03s)
--- PASS: TestT52_9_命令行开关名与值被认出来 (0.00s)
    --- PASS: TestT52_9_命令行开关名与值被认出来/两个开关名与值 (0.00s)
    --- PASS: TestT52_9_命令行开关名与值被认出来/不给这两个开关时的默认值 (0.00s)
    --- PASS: TestT52_9_命令行开关名与值被认出来/开关名拼错要被拒 (0.00s)
ok  	gptrgtry/cmd/control	1.760s
```

**格式(看索引)**:

```bash
git show :cmd/control/main.go | gofmt -d            # 空
git show :cmd/control/main_test.go | gofmt -d       # 空
git show :internal/control/master/config.go | gofmt -d        # 空
git show :internal/control/master/config_test.go | gofmt -d   # 空
```

**没有对全仓库跑 `gofmt -w`**。

---

## 7. 顾虑

1. **【要紧·I-3 的边界】`DisallowUnknownFields` 抓得住「拼错」,抓不住「大小写」。**
   Go 的 JSON 字段匹配**大小写不敏感**(精确匹配优先,否则不区分大小写地匹配)⇒
   实测(仓库外小程序):

   ```
   {"RATE":9}        => cfg={Rate:9}                err=<nil>     ← 被当成 rate 收下了
   {"rate":9}        => cfg={Rate:9}                err=<nil>
   {"globalRate":5}  => cfg={GlobalRate:0}          err=unknown field "globalRate"   ← 抓到了
   {"Global_Rate":5} => cfg={GlobalRate:5}          err=<nil>     ← 被当成 global_rate 收下了
   ```

   ⇒ **`global_rate` 写成 `globalRate` 会报错(这是 I-3 的目标,已达成)**,
   但**写成 `GLOBAL_RATE` / `Global_Rate` 仍然被静默接受**。
   这是 `encoding/json` 的既定语义,`DisallowUnknownFields` 管不了。
   ⇒ **建议运维手册里写死字段名必须全小写 + 下划线**,
   或者将来给规则文件加一层「严格字段名白名单」校验(超出本卡范围)。
   ⚠️ 另外提醒:这意味着**规则文件的字段名现在是一份「写错就报错」的契约** ——
   将来若从 `NodeConfig` 里删掉某个字段,老规则文件里的那个字段会**开始报错**
   (⇒ 沿用旧配置 + 日志报错),发版说明里要写清楚。
2. **【连带】D-4 改了 stdout 的行序** ⇒ 任何「把 `control master` 的 stdout 第一行
   当成『控制面已启动』来解析」的运维脚本会受影响
   (给了 `-rules-file` 时第一行变成「控制面: 规则文件已更新(版本 N)」)。
   `cmd/control` 的 stdout 不是稳定契约,但 P5-2 下游要写 `control` 的运维手册 ⇒
   **手册里别假设行序**。
   ⚠️ 同理,**基线那条 `TestRunMaster_起真服务器` 里的地址解析写法**
   (整段输出 `TrimPrefix`)只在「没有 `-rules-file`」时成立 ——
   我**没有改它**(不许改既有断言),但如果将来有人给那条测试加上 `-rules-file`,
   它会解析失败 ⇒ 那时应该改用 `masterAddrFrom`(本轮已备好)。
3. **【遗留·上一轮的顾虑仍然成立】主控重启后版本号从 1 重来,而节点本地版本可能更大**
   ⇒ 节点会静默不应用配置,除非 **Task 2 先实现「404 ⇒ 本地版本归零」**(T52.15)。
   本轮没有碰这块(Task 2 的地盘),但它是整条链路能不能闭环的关键。
4. **【遗留】全量替换 + 零值语义**:规则文件漏写一个字段 = 该项限流被关掉且不报错。
   I-3 把「字段名写错」这一类堵住了,但「**字段名对、值漏写**」这一类仍然静默。
5. **【小】`dec.More()` 的错误文案是「规则文件 %s 里有多余的内容」** ——
   不点名是哪个字段/哪一段;真要定位得看文件本身。够用,但不够友好。
6. **【小】I-2 的护栏只覆盖 `master` 子命令的两个开关** ——
   `agent` 子命令没有这两个开关(设计如此),也没必要有。
   `master` 的其余开关(`-addr` / `-secrets-file` / `-heartbeat-interval` / `-ttl` / `-grace`)
   在上一轮之前就有既有用例守着(`TestParseCommand_读配置文件` 等)⇒ 本轮没重复补。
