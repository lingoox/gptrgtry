# P2-6 修复轮 3 报告

**分支**：`feature+p2-imgapi-fingerprint-templates`（worktree）
**commit**：`08f9972` `fix(regtest): 设备名判定的大小写与多点名漏网,补上落盘断言`
**范围**：只改 `cmd/regtest/image.go`、`cmd/regtest/image_test.go`（本轮**未动** `internal/imgapi` / `internal/auth`）。

---

## 0. 先说协调方上一轮那个「写错的实测」——本轮独立复核过了

协调方承认修复轮 1 复核时用 `os.Stat` 判断「CON/NUL 是不是写成了真文件」，
得出「没问题」的结论是错的：**对 Windows 设备名，`os.Stat` 也返回成功**（stat 的是设备，不是磁盘上的文件）。

我**没有直接采信这句话**，用一次性探针自己重测了一遍（探针跑完已删、未提交）：

```
"CON"        write_err=<nil>  stat_err=<nil>  landed_in_dir=false
"con"        write_err=<nil>  stat_err=<nil>  landed_in_dir=false
"NUL"        write_err=<nil>  stat_err=<nil>  landed_in_dir=false
"AUX"        write_err=<nil>  stat_err=<nil>  landed_in_dir=false
"COM1"       write_err=<nil>  stat_err=<nil>  landed_in_dir=false
"com1"       write_err=<nil>  stat_err=<nil>  landed_in_dir=false
"CON.tar.gz" write_err=<nil>  stat_err=<nil>  landed_in_dir=false
"NUL.txt"    write_err=<nil>  stat_err=<nil>  landed_in_dir=false
"COM1.png"   write_err=<nil>  stat_err=<nil>  landed_in_dir=false
```

⇒ 确认协调方的纠正是对的：**写盘不报错、文件却没落盘 ⇒ 图无声无息地丢了**。
⇒ 结论：**只能断言副作用本身（列目录 `os.ReadDir`），不能断言「没报错」**。
这一条决定了本轮测试的写法（见 I3）。

---

## 1. I1~I5 逐条对照

### I1（Important）· COM/LPT 分支大小写敏感 —— 已修

**位置**：`cmd/regtest/image.go` 的 `isWindowsDeviceName`。

**原来**：`base[:3]` 与 `"COM"`/`"LPT"` 是大小写敏感比较 ⇒ 小写 `com1`…`com9`/`lpt1`…`lpt9` 全部漏网
（`CON`/`PRN`/`AUX`/`NUL` 那条 switch 已经有 `ToUpper`，所以 `con` 挡得住、`com1` 挡不住）。

**改法**：`switch strings.ToUpper(base[:3])`。

**现在**：

```go
if len(base) == 4 {
	switch strings.ToUpper(base[:3]) {
	case "COM", "LPT":
		if base[3] >= '1' && base[3] <= '9' {
			return true
		}
	}
}
```

**效果**：`sanitize("com1") == "_com1"`、`sanitize("lpt9") == "_lpt9"`。

### I2（Important）· 设备名判定用了「最后一个扩展名」，多点名漏网 —— 已修

**位置**：同一个函数。

**原来**：`base := strings.TrimSuffix(name, filepath.Ext(name))`
⇒ `filepath.Ext("CON.tar.gz")` 是 `.gz`，TrimSuffix 后剩 `CON.tar` ≠ `CON` ⇒ **不命中**。

**改法**：改用「第一个点之前」：

```go
base := strings.SplitN(name, ".", 2)[0]
```

**效果**：`sanitize("CON.tar.gz") == "_CON.tar.gz"`、`sanitize("NUL.tar.gz") == "_NUL.tar.gz"`。
**未误伤**：`SplitN` 给 `auxiliary.txt` → `auxiliary`（≠ `AUX`）⇒ 原样保留；
`COM10`/`COM0`/`LPT0` 的 `base` 长度或末位数字不满足 ⇒ 原样保留。

按 brief 要求，`sanitizeImageName` 里调用 `isWindowsDeviceName` 的**位置没动**。

### I3（测试）· 补上「真的能抓住 I1/I2」的测试 —— 已补

**位置**：`cmd/regtest/image_test.go` 的 `TestWriteImageFiles_SanitizesBadNames`。

**原来**：只断言「文件名长这样」（`filepath.Base(paths[0]) == tc.want`），
**没有断言文件真的落盘了** ⇒ 天然抓不住「err=nil 但没落盘」这一族。

**改了三处**：

1. **加列目录断言**（这是关键的一条）：

```go
entries, err := os.ReadDir(outDir)
if err != nil {
	t.Fatalf("列目录: %v", err)
}
if len(entries) != 1 {
	t.Fatalf("目录里有 %d 项,想要 1 项:%v", len(entries), entryNames(entries))
}
if entries[0].Name() != tc.want {
	t.Errorf("目录里的文件 = %q,想要 %q", entries[0].Name(), tc.want)
}
```

2. **加内容断言**（落盘了还不够，内容也得对）：

```go
got, err := os.ReadFile(filepath.Join(outDir, tc.want))
if err != nil {
	t.Fatalf("读 %s: %v", tc.want, err)
}
if string(got) != string(payload) {
	t.Errorf("%s 的内容 = %q,想要 %q", tc.want, got, payload)
}
```

3. **补子用例**：子例从 7 个扩到 **21 个**，新增
   `com1` / `com9` / `lpt1` / `lpt9` / `com1.png` / `CON.tar.gz` / `NUL.tar.gz` / `aux` / `con`
   （设备名，大小写与多点名各一组），
   以及合法名**不被误伤**的 `auxiliary.txt` / `COM10` / `COM0` / `LPT0` /
   `普通名字.png` / `with space.png` / `a..b.png` / `image.1.png`。

   每个子例**都同时断言**：名字对、`os.ReadDir` 里真的有它、内容一致。

**新增辅助函数** `entryNames([]os.DirEntry) []string`（只用于报错信息里把目录项列出来）。

### I4（Minor·搭车）· `captureStdout`/`captureStderr` 的恢复没进 `defer` —— 已修

**位置**：`cmd/regtest/image_test.go`。

**问题**：`fn` panic 时不会恢复 `os.Stdout`/`os.Stderr`
⇒ 后续测试的输出漏进管道，**而且 panic 会把整个测试进程带走**。

**改法**：把恢复动作放进 `defer`（两个函数都改了）：

```go
defer func() {
	os.Stdout = orig
	_ = w.Close()
}()
```

（`captureStderr` 同形，恢复 `os.Stderr`。）

### I5（Minor·搭车）· N2 的 stdout 断言依赖上游文件名 —— 已修

**位置**：`cmd/regtest/image_test.go` 的 `TestRunImage_EndToEndOfflineJSON`。

**原来**：断言「stdout 不含 `evil.png`」—— 依赖了上游恰好返回这个文件名。

**改法**：改成断言 stdout **不含 `o.outDir` 这个路径前缀**：

```go
if strings.Contains(stdout, o.outDir) {
	t.Errorf("stdout 里不该有图片路径:%q", stdout)
}
```

更稳，也更贴近要证明的东西（「图片路径没进 stdout」）。

---

## 2. 测试证据

### 全量

```
$ go build ./... && go vet ./... && go test ./... -count=1
BUILD OK
VET OK
ok  	gptrgtry/cmd/regtest	0.487s
ok  	gptrgtry/internal/auth	0.243s
ok  	gptrgtry/internal/browserfp	0.595s
ok  	gptrgtry/internal/fingerprint	0.604s
ok  	gptrgtry/internal/httpclient	0.847s
ok  	gptrgtry/internal/imgapi	0.397s
ok  	gptrgtry/internal/mailbox	1.658s
ok  	gptrgtry/internal/pkce	0.560s
ok  	gptrgtry/internal/prooftoken	0.850s
ok  	gptrgtry/internal/proxy	0.213s
ok  	gptrgtry/internal/register	0.297s
ok  	gptrgtry/internal/sentinel	0.343s
ok  	gptrgtry/internal/so	0.572s
ok  	gptrgtry/internal/totp	0.559s
ok  	gptrgtry/internal/turnstile	0.963s
ok  	gptrgtry/internal/util	0.728s
```

**全绿。**

### 改动 / 新增的测试

| 测试 | 本轮改动 |
|---|---|
| `TestWriteImageFiles_SanitizesBadNames` | **改动**：加 `os.ReadDir` 列目录断言 + 内容断言；子例 7 → 21 |
| `entryNames` | **新增**（辅助函数，报错信息用） |
| `TestRunImage_EndToEndOfflineJSON` | **改动**：stdout 断言改用 `o.outDir` 前缀（I5） |
| `captureStdout` / `captureStderr` | **改动**：恢复放进 `defer`（I4，非独立测试） |

### 21 个子例逐个跑过（`-v`）

```
--- PASS: TestWriteImageFiles_SanitizesBadNames (0.09s)
    --- PASS: .../a<b.png          --- PASS: .../CON
    --- PASS: .../con              --- PASS: .../NUL.png
    --- PASS: .../aux              --- PASS: .../com1
    --- PASS: .../com9             --- PASS: .../lpt1
    --- PASS: .../lpt9             --- PASS: .../com1.png
    --- PASS: .../CON.tar.gz       --- PASS: .../NUL.tar.gz
    --- PASS: .../..               --- PASS: .../trailing.
    --- PASS: .../auxiliary.txt    --- PASS: .../COM10
    --- PASS: .../COM0             --- PASS: .../LPT0
    --- PASS: .../普通名字.png      --- PASS: .../with_space.png
    --- PASS: .../a..b.png         --- PASS: .../image.1.png
```

### 格式检查（CRLF 环境下按索引里的 LF 版看）

```
$ sed 's/\r$//' cmd/regtest/image.go > /tmp/chk1.go
$ sed 's/\r$//' cmd/regtest/image_test.go > /tmp/chk2.go
$ gofmt -d /tmp/chk1.go /tmp/chk2.go
（无输出 = 干净）
```

---

## 3. 变异验证（我自己在本机跑过的）

> 方法：把代码改回漏洞形态 → 确认测试变红 → 还原 → 确认变绿。
> 临时探针/备份跑完已删，**未提交**。

### 变异 1 —— I1：把 COM/LPT 的比较改回大小写敏感

```go
switch base[:3] {   // 去掉 strings.ToUpper
```

**结果：RED**，红的是这些子例：
`com1` / `com9` / `lpt1` / `lpt9` / `com1.png`，
报错行是标志性的 **`目录里有 0 项,想要 1 项:[]`** ——
即「写盘 err=nil，但目录里一个文件都没有」，正是本轮要抓的那一族。

### 变异 2 —— I2：把 `base` 改回「最后一个扩展名」

```go
base := strings.TrimSuffix(name, filepath.Ext(name))
```

**结果：RED**，红的是 `CON.tar.gz` / `NUL.tar.gz`，
同样报 **`目录里有 0 项,想要 1 项:[]`**。

### 变异 3（决定性 A/B）—— I3：把「列目录断言」去掉

**A) 保留列目录断言**，把 `writeImageFiles` 的写盘目标改成一个设备名
（模拟「文件没落到我们说的地方」，`err=nil` 但图丢了）：

```go
if err := os.WriteFile(filepath.Join(outDir, "CON"), img.Data, 0o600); err != nil {
```

→ **RED**：

```
--- FAIL: TestWriteImageFiles_SanitizesBadNames
    image_test.go:627: 目录里有 0 项,想要 1 项:[]
```

**B) 去掉列目录断言**（只留原来的「名字长这样」断言），同一个变异：

→ **GREEN**：

```
### B) 去掉列目录断言(只留名字断言): ok  	gptrgtry/cmd/regtest	0.238s
```

⇒ 这一对 A/B 直接证明：**新增的列目录断言正是唯一能抓住「err=nil 但没落盘」的东西**，
原来的名字断言对它**完全无感**（文件没落盘时，`paths[0]` 里的名字照样是「对」的）。

三条变异全部确认「红 → 还原 → 绿」。

---

## 4. 顾虑

1. **`-race` 跑不了**：本机没有 gcc，`go test -race` 无法执行。本轮改动不涉及并发
   （`captureStdout`/`captureStderr` 是单 goroutine 读管道的老写法，本轮只把恢复挪进 `defer`，
   没改并发结构），但**没跑过 race 这一点要如实记下**。

2. **本轮的正确性高度依赖「运行平台是 Windows」**：设备名静默丢图是 Windows 的行为。
   在 Linux 上 `CON` 就是一个普通文件名，`os.WriteFile` 会真的落盘 ⇒
   `TestWriteImageFiles_SanitizesBadNames` 的设备名子例在 Linux 上**不会因为实现有 bug 而变红**
   （名字断言仍会红，但「落盘」那部分在 Linux 上是天然成立的）。
   ⇒ 这些用例的价值是**在 Windows 上咬住实现**；如果 CI 跑 Linux，
   它们只能守到「名字判定」这一半。**建议这个包的测试固定在 Windows 上跑**（本项目本来也是 Windows 工作流）。

3. **M4（长度上限）仍在账本里**：净化后仍可能超过 Windows `MAX_PATH`(260) 或 ext4 的 255 字节单文件名上限
   ⇒ 写盘失败。这轮按 brief 不处理，但**后果与本轮修的是同一族**：
   `writeImageFiles` 会返回「写 …: 写文件名的名字太长」，而**图已经生成、额度已经花掉了**。
   建议最终整枝评审时把「写盘失败」与「生图失败」在错误文案上彻底区分开（现在是两层不同的报错，人容易看混）。

4. **M5（`.png` 这类以点开头的名字去重后变 `_2.png`）** 仍在账本里，无害，未处理。

5. **M1（`{email}` 校验误伤 `{account}-{email}`）** 按 brief 保持现状，未改；
   卡片里要写明「用了 `{email}` 就要给 `-email`」。

6. **`sanitizeImageName` 的注释我加长了**（把「为什么是 err=nil 但没落盘」写进去了）。
   如果卡片要贴这段代码，注释可能偏长 —— 卡片正文可以只贴函数体，注释留在源码里。

---

## 5. 真实网络端到端：**没跑**，留给人

按 brief 与全局硬约束，**本轮没有执行任何真实网络端到端**（不消耗真实账号额度、不需要真实凭据）。
所有测试都是 `net/http/httptest` 的离线假服务器，**没有访问 `chatgpt.com` 或任何真实域名**。

留给人工执行的那条命令（原样）：

```bash
go run ./cmd/regtest -image \
  -image-token "<真实 access token>" \
  -fingerprint-id 1 \
  -device-id "<该账号绑定的 device id>" \
  -prompt "一只戴帽子的猫" \
  -out-dir ./out
```

（真实凭据只从命令行/环境变量给，**不要**写进脚本或提交里。
如果该账号的 refresh_token 需要轮换，则用 `-refresh-token "<refresh token>"` 代替 `-image-token`，
程序会把轮换后的 token 打到 **stdout**（`-json` 时是 JSON 字段），记得单独重定向留档 —— 旧值这一刷新就作废。）

---

## 6. 交付清单

| 项 | 状态 |
|---|---|
| I1 COM/LPT 大小写敏感 | ✅ 已修（`strings.ToUpper(base[:3])`） |
| I2 多点名漏网 | ✅ 已修（`strings.SplitN(name, ".", 2)[0]`） |
| I3 补「真的落盘」断言 + 9 个设备名子例 + 8 个合法名子例 | ✅ 已补（子例 7 → 21） |
| I4 `captureStdout`/`captureStderr` 恢复进 `defer` | ✅ 已修 |
| I5 stdout 断言改用 `o.outDir` 前缀 | ✅ 已修 |
| 未动 `internal/imgapi` / `internal/auth` | ✅ 本轮 diff 只含 `cmd/regtest/` 两个文件 |
| `go build` / `go vet` / `go test ./... -count=1` | ✅ 全绿 |
| 真实网络端到端 | ⛔ **没跑**，留给人（第 5 节） |
| 临时探针/备份 | ✅ 已删，未提交 |
| 提交路径 | ✅ `git add cmd/regtest`（显式路径，未用 `-A`） |
