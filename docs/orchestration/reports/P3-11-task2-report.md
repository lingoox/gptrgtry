# P3-11 Task 2 实施报告 —— 输出与落盘清单（`cmd/regtest`）

> **状态**：DONE
> **卡片**：P3-11（`docs/orchestration/tasks/P3-11.md`）
> **brief**：`.superpowers/sdd/2026-12-02-p3-11-register-device-id-manifest/task-2-brief.md`
> **上游**：Task 1（`internal/register`，commit `8b7e51b`）已交付 `register.Config.DeviceID` 与 `register.State.DeviceID()`，本 Task **没有碰** `internal/register/` 与 `internal/pool/`。

---

## 一、改了什么

### 1.1 文件与行数（`git diff --cached --numstat`）

| 文件 | 新增 | 删除 | 说明 |
|---|---|---|---|
| `cmd/regtest/main.go` | 84 | 12 | 旗标 / 输出 / 清单调用点 |
| `cmd/regtest/manifest.go` | 75 | 0 | **新建**：清单落盘 |
| `cmd/regtest/main_test.go` | 183 | 0 | 追加 T2.1~T2.3、T2.6~T2.9 |
| `cmd/regtest/manifest_test.go` | 66 | 0 | **新建**：T2.4、T2.5 |
| `.gitignore` | 1 | 0 | 加 `/accounts*.jsonl` |

### 1.2 导出的新符号（`cmd/regtest/manifest.go`）

| 符号 | 签名 | 作用 |
|---|---|---|
| `manifestRecord` | `type manifestRecord struct { Email string; DeviceID string; FingerprintID int }` | 清单的一行。**只有 email 与 device_id**；`fingerprint_id` 用 `omitempty` 预留（归 P2-9，本卡不填）。 |
| `appendManifest` | `func appendManifest(path string, rec manifestRecord) error` | **追加**模式（`O_APPEND\|O_CREATE\|O_WRONLY`）写一行 JSONL，权限 `0600`。 |
| `manifestError` | `func manifestError(msg string, err error) error` | 造一条**不带路径**的错误：`*fs.PathError` 只取里头的裸 `pe.Err`。 |
| `writeManifest` | `func writeManifest(o options, deviceID string) error` | 往清单里追加这个账号的设备 id；`o.manifestPath == ""` 时是空操作。 |

### 1.3 `cmd/regtest/main.go` 的改动点

| 位置 | 改动 |
|---|---|
| `options` 结构体 | 加 `manifestPath string` 与 `deviceIDSet bool` 两个字段（+ 注释说明「为什么要有 `deviceIDSet`」）。 |
| `parseFlags` | 加旗标 `-manifest <path>`；`fs.Visit` 里加一条 `if f.Name == "device-id" { o.deviceIDSet = true }`（**只认命令行/配置文件里显式给了的**）。 |
| `validate` | 加一条：`if o.manifestPath != "" && o.resolveAction() != actionRegister { return errors.New("-manifest only applies to the register action") }`。 |
| 新函数 `registerDeviceID(o options) string` | `deviceIDSet` 为假时返回 `""`；为真时返回 `o.deviceID`。 |
| `run` | 建 `register.Config` 时加 `DeviceID: registerDeviceID(o)`。 |
| `run`（注册成功分支） | `printTokens(st.Tokens(), st.DeviceID(), o.asJSON)` 之后 `writeManifest(o, st.DeviceID())`；**清单写失败 ⇒ 整个动作失败**。 |
| `run`（账号已建好但第二段失败分支） | `printTokensTo(os.Stderr, tok, st.DeviceID())`；清单写失败**只打 warning**（这次动作本来就是失败的，原来的错误更有价值）。 |
| `printTokens` | 签名加 `deviceID string`；JSON 分支改用**内嵌**写法 `struct { *auth.TokenResponse; DeviceID string \`json:"device_id,omitempty"\` }` ⇒ **顶层字段名不变**（运营的 `-json \| jq .access_token` 脚本还能用）。 |
| `printTokensTo` | 签名加 `deviceID string`；非空时先打一行 `device_id    : %s`（字段名对齐到 13 字符）。**保持「只打纯文本、不返回 error」**。 |
| 8 个调用点 | `printTokens`：**672→718**（注册成功）传 `st.DeviceID()`；**640**（登录成功）、**788**（验证码登录成功）、**861**（设密码成功）传 `""`。`printTokensTo`：**701**（注册第二段失败）传 `st.DeviceID()`；**781**（验证码登录失败）、**907**（refresh）、**970**（`emitTokens`）传 `""`。 |

### 1.4 `.gitignore`

```
/accounts*.jsonl
```

（与既有的 `/accounts*.txt` 同一约定 ⇒ 运营用 `accounts-2026-12-02.jsonl` 命名就不会被误提交；清单里有账号邮箱。）

---

## 二、测试清单（9 条，全绿）

| 编号 | 测试名 | 文件 | 断言了什么 |
|---|---|---|---|
| T2.1 | `TestPrintTokensTextIncludesDeviceID` | `main_test.go` | 文本输出里**有** `device_id    : dev-1` 一行，**且** `access_token : ` / `refresh_token: ` / `id_token     ` 三行同在。 |
| T2.2 | `TestPrintTokensJSONIncludesDeviceID` | `main_test.go` | JSON 输出里**有** `"device_id": "dev-1"`；**顶层**仍有 `access_token` / `refresh_token` / `id_token`（⇒ 内嵌写法没改顶层字段名）。 |
| T2.3 | `TestPrintTokensOmitsDeviceIDWhenEmpty` | `main_test.go` | `deviceID == ""` ⇒ 文本**没有** `device_id` 行、JSON**没有** `device_id` 键。 |
| T2.4 | `TestManifestAppendsJSONLWithoutTokens` | `manifest_test.go` | 追加两次 ⇒ 文件**两行**、每行是合法 JSON、含 `email` 与 `device_id`，且**不含** `access_token` / `refresh_token` / `id_token` 键。 |
| T2.5 | `TestManifestErrorDoesNotLeakPath` | `manifest_test.go` | 清单路径里放 `alice@example.com.jsonl`（父目录不存在 ⇒ 打开必然失败）⇒ 错误文本里**既没有那个邮箱、也没有路径本身**。 |
| T2.6 | `TestParseFlagsDeviceIDExplicit` | `main_test.go` | 给了 `-device-id X` ⇒ `o.deviceIDSet == true` 且 `registerDeviceID()` 返回 X；**没给**（哪怕 `OPENAI_DEVICE_ID` 有值）⇒ `o.deviceIDSet == false` 且 `registerDeviceID()` 返回 `""`。 |
| T2.7 | `TestValidateManifestOnlyWithRegister` | `main_test.go` | `-manifest` 配 `-login` ⇒ `validate()` 报错且错误里提到 `-manifest`；注册动作下 `validate()` 返回 `nil`。 |
| T2.8 | `TestRunPassesDeviceIDToRegister` | `main_test.go` | `run()` 时注册入口收到的 `register.Config.DeviceID == "dev-1"`（命令行给的那个）。 |
| T2.9 | `TestRunIgnoresEnvDeviceIDForRegister` | `main_test.go` | 环境变量 `OPENAI_DEVICE_ID` 有值但**命令行没给** `-device-id` ⇒ 注册入口收到的 `Config.DeviceID == ""`（⇒ 每号一个）。 |

**全部离线**：没有一条测试访问 `chatgpt.com` 或任何真实域名；用到的只有 `net/http/httptest`（既有测试里的假 auth 服务器）与临时目录里的假文件。**没有碰真实账号、没有真注册、没有发真实请求。**

**占位值**：邮箱一律 `alice@example.com` / `bob@example.com` / `user@example.com`，token 一律 `test-access-token` / `test-refresh-token` / `test-id-token`，设备 id 一律 `dev-1` / `dev-2` / `env-device-id`。代码、测试、提交信息里**没有真实邮箱、密码、token、TOTP 密钥、代理口令**。

---

## 三、红 → 绿（Step 2 的真实输出）

### 3.1 红阶段（把实现回退到 HEAD，测试保留）

```
$ git show HEAD:cmd/regtest/main.go > cmd/regtest/main.go
$ mv cmd/regtest/manifest.go /tmp/p3-11-t2-pristine/manifest.go.hidden
$ go test ./cmd/regtest/ -count=1
# gptrgtry/cmd/regtest [gptrgtry/cmd/regtest.test]
cmd\regtest\main_test.go:655:35: too many arguments in call to printTokensTo
	have (*bytes.Buffer, *auth.TokenResponse, string)
	want (io.Writer, *auth.TokenResponse)
cmd\regtest\main_test.go:678:48: too many arguments in call to printTokens
	have (*auth.TokenResponse, string, bool)
	want (*auth.TokenResponse, bool)
cmd\regtest\main_test.go:703:35: too many arguments in call to printTokensTo
	have (*bytes.Buffer, *auth.TokenResponse, string)
	want (io.Writer, *auth.TokenResponse)
cmd\regtest\main_test.go:711:43: too many arguments in call to printTokens
	have (*auth.TokenResponse, string, bool)
	want (*auth.TokenResponse, bool)
cmd\regtest\main_test.go:736:11: opts.deviceIDSet undefined (type *options has no field or method deviceIDSet)
cmd\regtest\main_test.go:742:12: undefined: registerDeviceID
cmd\regtest\main_test.go:751:10: opts.deviceIDSet undefined (type *options has no field or method deviceIDSet)
cmd\regtest\main_test.go:754:12: undefined: registerDeviceID
cmd\regtest\main_test.go:762:57: unknown field manifestPath in struct literal of type options
cmd\regtest\main_test.go:772:41: unknown field manifestPath in struct literal of type options
cmd\regtest\main_test.go:772:41: too many errors
FAIL	gptrgtry/cmd/regtest [build failed]
FAIL
EXIT=1
```

⇒ 红得对：**新 API（`deviceIDSet` / `manifestPath` / `registerDeviceID` / 三参的 `printTokens(To)`）都不存在**。

### 3.2 绿阶段（实现装回去）

```
$ cp /tmp/p3-11-t2-pristine/main.go cmd/regtest/main.go
$ cp /tmp/p3-11-t2-pristine/manifest.go.hidden cmd/regtest/manifest.go
$ md5sum cmd/regtest/main.go cmd/regtest/manifest.go
5b86466988fe9d40a5447b2cf4aa0080 *cmd/regtest/main.go
d8734a333db035b466889cc133cdeb0b *cmd/regtest/manifest.go

$ go test ./cmd/regtest/ -count=1
ok  	gptrgtry/cmd/regtest	0.481s
```

---

## 四、变异自证（M5~M9）

**方法**：变异脚本 `mutate.py` 按**锚点**改坏实现，**先打印「锚点命中次数」，命中数 ≠ 1 就中止**（账本 M234）；每条变异跑完立刻用 **pristine 副本 `cp` 回去 + `md5sum` 校验**。
脚本与 pristine 副本都在 `/tmp/p3-11-t2-pristine/`（**仓库外**，用完即删、未提交）。

**基线 md5**（变异前后必须一致）：

```
5b86466988fe9d40a5447b2cf4aa0080 *cmd/regtest/main.go
d8734a333db035b466889cc133cdeb0b *cmd/regtest/manifest.go
```

### M5 —— `run` 里**无条件**把 `o.deviceID` 传进 `register.Config`

| 项 | 内容 |
|---|---|
| 锚点 | `DeviceID: registerDeviceID(o),` → `DeviceID: o.deviceID,` |
| 文件 | `cmd/regtest/main.go` |
| **命中次数** | **1** |
| 跑哪条 | `TestRunIgnoresEnvDeviceIDForRegister` |
| 红因原文 | `main_test.go:817: register config device id = "env-device-id", want empty (the env var only serves -image)` |
| 与 brief §六 一致？ | ✅ 一致（brief：环境变量里的那个也会被传进去 ⇒ 批量注册所有账号共用一个设备 id） |
| 还原后 md5 | `5b86466988fe9d40a5447b2cf4aa0080 *cmd/regtest/main.go` ✅ 与基线一致 |

### M6 —— `printTokens` / `printTokensTo` 都不打印 device id（文本与 JSON 都不打）

| 项 | 内容 |
|---|---|
| 锚点 1（文本） | 整块 `if deviceID != "" { fmt.Fprintf(w, "device_id    : %s\n", deviceID) }` → 删掉 |
| 锚点 2（JSON） | `DeviceID string \`json:"device_id,omitempty"\`` + `}{TokenResponse: tok, DeviceID: deviceID}, ...` → `}{TokenResponse: tok}, ...` |
| 文件 | `cmd/regtest/main.go` |
| **命中次数** | 锚点 1 = **1**，锚点 2 = **1** |
| 跑哪条 | `TestPrintTokensTextIncludesDeviceID` + `TestPrintTokensJSONIncludesDeviceID` |
| 红因原文 | `main_test.go:659: output = "access_token : test-access-token\nrefresh_token: test-refresh-token\nid_token     : test-id-token\n", want it to contain the device id line`<br>`main_test.go:689: json device_id = <nil>, want "dev-1"` |
| 与 brief §六 一致？ | ✅ 一致（brief：输出里没有设备 id ⇒ 运营拿不到）——**两条测试都红了**，与 brief 预测相同 |
| 还原后 md5 | `5b86466988fe9d40a5447b2cf4aa0080 *cmd/regtest/main.go` ✅ |

### M7 —— 清单记录里塞进 `access_token`

| 项 | 内容 |
|---|---|
| 锚点 | `line, err := json.Marshal(rec)` → `line, err := json.Marshal(struct { manifestRecord; AccessToken string \`json:"access_token"\` }{manifestRecord: rec, AccessToken: "leaked-access-token"})` |
| 文件 | `cmd/regtest/manifest.go` |
| **命中次数** | **1** |
| 跑哪条 | `TestManifestAppendsJSONLWithoutTokens` |
| 红因原文 | `manifest_test.go:42: line 0 = "{\"email\":\"alice@example.com\",\"device_id\":\"dev-1\",\"access_token\":\"leaked-access-token\"}", want no "access_token" in the manifest (tokens must never hit the disk)`<br>`manifest_test.go:42: line 1 = "{\"email\":\"bob@example.com\",\"device_id\":\"dev-2\",\"access_token\":\"leaked-access-token\"}", ...` |
| 与 brief §六 一致？ | ✅ 一致（brief：清单里出现了凭据 ⇒ 违反卡片的「坑」与工具的既有立场） |
| 还原后 md5 | `d8734a333db035b466889cc133cdeb0b *cmd/regtest/manifest.go` ✅ |

### M8 —— 清单用**覆盖**模式（`O_TRUNC`）而不是追加

| 项 | 内容 |
|---|---|
| 锚点 | `os.O_APPEND\|os.O_CREATE\|os.O_WRONLY` → `os.O_TRUNC\|os.O_CREATE\|os.O_WRONLY` |
| 文件 | `cmd/regtest/manifest.go` |
| **命中次数** | **1** |
| 跑哪条 | `TestManifestAppendsJSONLWithoutTokens` |
| 红因原文 | `manifest_test.go:30: manifest has 1 lines, want 2 (append, not overwrite): "{\"email\":\"bob@example.com\",\"device_id\":\"dev-2\"}\n"` |
| 与 brief §六 一致？ | ✅ 一致（brief：第二次追加把第一次冲掉 ⇒ 只剩一行） |
| 还原后 md5 | `d8734a333db035b466889cc133cdeb0b *cmd/regtest/manifest.go` ✅ |

### M9 —— 清单的错误文本里带上**路径**

| 项 | 内容 |
|---|---|
| 锚点 | `return fmt.Errorf("%s: %w", msg, pe.Err)` → `return fmt.Errorf("%s: %w", msg, err)`（`*fs.PathError` 自带路径 ⇒ `%w` 包装 `err` 就把路径带出去了） |
| 文件 | `cmd/regtest/manifest.go` |
| **命中次数** | **1** |
| 跑哪条 | `TestManifestErrorDoesNotLeakPath` |
| 红因原文 | `manifest_test.go:61: error = "打不开清单文件: open C:\\Users\\admin\\AppData\\Local\\Temp\\TestManifestErrorDoesNotLeakPath1743278978\\001\\no-such-dir\\alice@example.com.jsonl: The system cannot find the path specified.", want it to not leak the path (the path may contain an email)`<br>`manifest_test.go:64: error = "...alice@example.com.jsonl: ...", want it to not leak the path at all` |
| 与 brief §六 一致？ | ✅ 一致（brief：路径里那个邮箱进了错误文本 ⇒ 违反「错误信息里不回显凭据」） |
| 还原后 md5 | `d8734a333db035b466889cc133cdeb0b *cmd/regtest/manifest.go` ✅ |

### 4.1 全部还原后的状态

```
########## 全部还原后的 md5 ##########
5b86466988fe9d40a5447b2cf4aa0080 *cmd/regtest/main.go
d8734a333db035b466889cc133cdeb0b *cmd/regtest/manifest.go
########## 还原后重跑全量 ##########
ok  	gptrgtry/cmd/regtest	0.450s
```

⇒ **两条被变异的文件都回到了基线 md5**，且 `git status` 里没有改坏的文件。

### 4.2 一个插曲（记录在案）

第一次跑 M6 时，锚点命中次数是 **0**，脚本按规则**中止**（没写文件）。原因是锚点文本里少了一个 `}`（`}{TokenResponse: ...` 被我写成了 `{TokenResponse: ...`）。**这正是「锚点命中次数 ≠ 1 就中止」这条护栏救了一次场** —— 如果当时是「命中 0 就静默跳过」，M6 就会被漏掉。修正锚点后 M6 两个锚点都命中 1 次。

---

## 五、全仓自检（Step 8）

```
$ go build ./...
build OK

$ go vet ./...
vet OK

$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.559s
ok  	gptrgtry/internal/auth	0.244s
ok  	gptrgtry/internal/browserfp	0.650s
ok  	gptrgtry/internal/fingerprint	0.642s
ok  	gptrgtry/internal/httpclient	0.900s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.439s
ok  	gptrgtry/internal/mailbox	1.805s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.608s
ok  	gptrgtry/internal/pool	4.046s
ok  	gptrgtry/internal/pool/errmap	0.591s
ok  	gptrgtry/internal/pool/imgquota	0.218s
ok  	gptrgtry/internal/pool/sqlite	2.852s
ok  	gptrgtry/internal/prooftoken	0.842s
ok  	gptrgtry/internal/proxy	0.236s
ok  	gptrgtry/internal/register	0.305s
ok  	gptrgtry/internal/sentinel	0.348s
ok  	gptrgtry/internal/so	0.534s
ok  	gptrgtry/internal/totp	0.477s
ok  	gptrgtry/internal/turnstile	0.756s
ok  	gptrgtry/internal/util	0.585s
```

⇒ **全绿**（`internal/register` 的 T1.1~T1.5 也仍然全绿 ⇒ Task 1 的接口没被本卡碰坏）。

### 5.1 索引版 gofmt 检查（`core.autocrlf=true` ⇒ **验索引，不验工作区**）

```
$ git show :cmd/regtest/main.go       | gofmt -d
$ git show :cmd/regtest/main_test.go  | gofmt -d
$ git show :cmd/regtest/manifest.go   | gofmt -d
$ git show :cmd/regtest/manifest_test.go | gofmt -d
（以上四个均无输出 = 干净）
```

---

## 六、顾虑清单

1. **`-manifest` 配 `-list-proxies` 不报错、也不写清单。**
   `validate()` 里的判定是 `o.resolveAction() != actionRegister`（**照抄 brief §3.2(c) 的原文**），而 `listProxies` 时 `resolveAction()` 落到默认的 `actionRegister` ⇒ 校验放行；`run()` 里 `-list-proxies` 又是**最先**返回的分支 ⇒ 清单永远不会被写。
   影响很小（`-list-proxies` 本来就不跑账号，没有设备 id 可写），但「给了 `-manifest` 却什么都没发生」是个静默行为。**没改**，因为 brief 明确给了这段参考实现；建议评审时决定是否要额外排除 `listProxies`。

2. **清单文件权限 0600 在 Windows 上不生效。**
   `os.OpenFile(..., 0o600)` 在 Windows 上只映射到只读属性，NTFS 的 ACL 不受这个 mode 控制。仓库本来就以 Windows 为主，Linux/WSL 下才有实际效果。**没有为此另加 ACL 处理**（超出本卡范围）。

3. **清单文件权限只在**创建**时是 0600。**
   `os.OpenFile` 的 mode 只在 `O_CREATE` 真正新建文件时生效；文件已存在时沿用旧权限。若运营先用别的方式建好了一个 0644 的清单，本卡不会去纠正它的权限。**未改**（brief 的参考实现如此）。

4. **注册成功但清单写失败 ⇒ 整个动作返回非零退出码。**
   这是 brief §3.3 明确要求的（「运营拿到『注册成功』的信号却没拿到设备 id ⇒ 与本卡要解决的问题一模一样」）。但要注意：**token 已经打到 stdout 上了**，所以 stdout 重定向里是有 token 的、退出码却是 1 —— 脚本化调用方要注意区分「注册失败」和「清单写失败」。清单的错误文本**不带路径**，所以退出信息里看不到是哪个文件写不进去（这是 L12 的直接后果，属于有意为之）。

5. **`writeManifest` 写的是 `o.email`，不是邮箱清单里解析出来的邮箱。**
   两者在正常路径下是同一个（`run` 里已经校验过「清单邮箱必须与 `-email` 一致」），但如果 `-mail-file` 没给、只有 `-email`，写进清单的就是命令行给的那个字符串。**没有做邮箱大小写归一**（`run` 里比对时用的是 `strings.EqualFold`）—— 清单里的行键是「运营当时打的那个字符串」。

6. **`fingerprint_id` 是预留字段，本卡不填。**
   `manifestRecord.FingerprintID int` 带 `omitempty` ⇒ 现在**不会出现**在清单行里。P2-9 填它时不用改格式，但那时**清单的行就不再是「只有邮箱与设备 id」**了 —— 那时候要重新确认「指纹模板 id 算不算凭据、要不要改文件名约定」。

7. **`printTokens` 的 JSON 分支现在会带上 `device_id`（非空时）。**
   这是 brief L7/L8 明确要的（顶层字段名不变，只多一个 `device_id`）。对运营已有的 `jq .access_token` 脚本无影响；但**如果**有脚本做「顶层字段全集合相等」的断言，会多出一个键。

8. **`internal/register` 与 `internal/pool` 一行没动。**
   `git diff --cached --numstat` 里只有 `cmd/regtest/*` 与 `.gitignore` ⇒ 符合「不许动 `internal/register/`」的约束。

9. **「两段式注册全程同一个设备 id」这一条本卡**没有自己的测试**。**
   它的保证来自 Task 1（`startPasswordSetPhase` 把 `cfg.DeviceID = s.DeviceID()` 带走，T1.3 已覆盖），本卡只是**把最终那个 `st.DeviceID()` 交出去**。已核对 `internal/register` 的 `SubmitOTP` 是**就地**用 `s.client`（不另起客户端）⇒ 第二段结束时的 `st.DeviceID()` 就是第一段那一个。**若评审要求本卡也加一条端到端的两段式测试，请指出** —— 那需要在 `cmd/regtest` 里搭一条能跑完两段的假 auth 服务器（Task 1 的 `fakeServer` 在 `internal/register` 的测试包里，`cmd/regtest` 复用不了）。

---

## 七、提交

```
git add cmd/regtest/main.go cmd/regtest/main_test.go cmd/regtest/manifest.go cmd/regtest/manifest_test.go .gitignore
git commit -- cmd/regtest/main.go cmd/regtest/main_test.go cmd/regtest/manifest.go cmd/regtest/manifest_test.go .gitignore
```

**没有用 `git add -A` / `git add .`。**
**没有改** `docs/orchestration/tasks/P3-11.md`、`docs/orchestration/status.json`、`docs/orchestration/README.md`、`docs/orchestration/deferred-minors.md`（卡片状态由协调方统一改写）。

---

# 修复轮 1（评审回来：规格 X / 质量 不通过）

> **评审结论**：1 条 Critical + 1 条 Important（评审者判的），
> 外加协调方把 2 条 Minor 升级成 Important 一并要修。
> 本轮**没有碰** `internal/register/` 与 `internal/pool/`。

## 0. 本轮改动一览

| 文件 | 新增 | 删除 | 说明 |
|---|---|---|---|
| `cmd/regtest/main.go` | 13 | 2 | 包注释订正（I2）+ `validate` 补 `-list-proxies` 检查（I1）+ `-manifest` 旗标帮助文本 |
| `cmd/regtest/main_test.go` | 142 | 18 | 环境隔离辅助函数 + T2.6/T2.8/T2.9 改写 + 新增 T2.10 / T2.12 + 既有 `parseFlags` 测试去环境化 |
| `cmd/regtest/manifest_test.go` | 54 | 0 | 新增 T2.11（`writeManifest` 自己的测试） |
| `cmd/regtest/proxy_test.go` | 5 | 0 | 超出本轮给的文件清单（见 §5 说明）：审计发现的同类暴露 |

`cmd/regtest/manifest.go` **一行没动**（`git diff --cached HEAD -- cmd/regtest/manifest.go` 为空）。

---

## 1. C1（Critical）—— 测试在运营机器上会真的打到 `auth.openai.com`

### 1.1 成因复现（修复前，HEAD 版测试文件）

```
$ git show HEAD:cmd/regtest/main_test.go > cmd/regtest/main_test.go
$ git show HEAD:cmd/regtest/proxy_test.go > cmd/regtest/proxy_test.go
$ OPENAI_REFRESH_TOKEN=rt-fake-from-operator-env \
  OPENAI_PROXY_FILE=/tmp/no-such-pool.txt \
  OPENAI_PROXY_API=http://127.0.0.1:1/api \
  OPENAI_PROXY_STICKY=http://127.0.0.1:1/ \
  go test ./cmd/regtest/ -count=1
--- FAIL: TestParseFlags_Defaults (0.00s)
    main_test.go:576: resolveAction() = 2, want actionRegister
--- FAIL: TestRunPassesDeviceIDToRegister (0.00s)
    main_test.go:792: register.Start called 0 times, want 1
--- FAIL: TestRunIgnoresEnvDeviceIDForRegister (0.00s)
    main_test.go:814: register.Start called 0 times, want 1
--- FAIL: TestListProxies_DoesNotRunRefresh (0.00s)
    proxy_test.go:226: stderr = "error: -proxy-file and -proxy-api are mutually exclusive\n", want 提到代理
FAIL	gptrgtry/cmd/regtest	0.513s
```

⇒ **评审者说的那条链被实测坐实**：`resolveAction() = 2` 就是 `actionRefresh`
⇒ `run()` 走 refresh 分支，**根本没进注册链路**（`register.Start called 0 times`）
⇒ 它拿 `OPENAI_REFRESH_TOKEN` 去 `auth.openai.com` **真的**换 token
⇒ 服务端会**轮换并作废**旧的 refresh_token ⇒ 运营的号就废了。
（本机跑的时候这一步因为网络不通而快速失败返回，但**请求已经发出去了**。）

### 1.2 修法

在 `cmd/regtest/main_test.go` 里加两个辅助函数：

- `networkEnvVars` —— 一张**会让 `run()` 发出真实网络请求**的环境变量表
  （`OPENAI_REFRESH_TOKEN` / `OPENAI_ACCESS_TOKEN` / `OPENAI_PROXY` / `OPENAI_MAIL_PROXY` /
  `OPENAI_PROXY_FILE` / `OPENAI_PROXY_API` / `OPENAI_PROXY_API_TOKEN` /
  `OPENAI_PROXY_STICKY` / `OPENAI_PROXY_TOKEN` / `OPENAI_PASSWORD` / `OPENAI_TOTP_SECRET`）。
  `OPENAI_DEVICE_ID` **不在表里** —— 它是 T2.9 要测的对象，而且它只服务 `-image`。
- `clearNetworkEnv(t)` —— 逐个 `t.Setenv(key, "")`。
  `t.Setenv` 不能用在 parallel 测试里 ⇒ 本包没有一个测试是 parallel 的（已核）。
- `parseFlagsOffline(t, args)` —— **先**清环境变量、**再**调 `parseFlags`
  （旗标的默认值是在**注册旗标那一刻**读的环境变量，清晚了来不及），
  解析完还有一道**自证**：`refreshToken` 必须为空、代理池四项必须全空、
  `resolveAction()` 必须是 `actionRegister` ⇒ 以后有人新加一个 env 默认值忘了清，**当场红**。

**改写的测试**：T2.6 / T2.8 / T2.9 从裸 `parseFlags` 改成 `parseFlagsOffline`。
（`parseFlagsOffline` 里必须**先**清环境变量再调 `parseFlags` —— 旗标的默认值是
在**注册旗标那一刻**读的环境变量。）

### 1.3 新增 T2.12 `TestRunOfflineEnvNeutralized` —— 那道**自证**

断言分两半，**两半都要**：

1. **先证明坑是真的**：裸 `parseFlags` 在 `OPENAI_REFRESH_TOKEN=rt-from-env` 下
   **确实**拿到 `refreshToken == "rt-from-env"`，且 `resolveAction()` **确实**变成
   `actionRefresh`（**不是** `actionRegister`）⇒ 证明这不是假想。
2. **再证明被隔离了**：`parseFlagsOffline` 之后 `refreshToken == ""`、
   `resolveAction() == actionRegister`、代理池四项全空。

### 1.4 修复后的验收（同一个「运营机器」环境）

```
$ OPENAI_REFRESH_TOKEN=rt-fake-from-operator-env \
  OPENAI_PROXY_FILE=/tmp/no-such-pool.txt \
  OPENAI_PROXY_API=http://127.0.0.1:1/api \
  OPENAI_PROXY_STICKY=http://127.0.0.1:1/ \
  OPENAI_PASSWORD=pw-from-env OPENAI_TOTP_SECRET=totp-from-env \
  go test ./cmd/regtest/ -count=1
ok  	gptrgtry/cmd/regtest	0.499s
EXIT=0
```

⇒ **整个测试包在运营环境下全绿，且没有任何一条走 refresh / 代理池**（耗时 0.5s，
若有真实网络往返会是秒级以上的失败）。

---

## 2. I1（Important）—— `-manifest` 配 `-list-proxies` 静默无效（L13）

### 2.1 修法（`cmd/regtest/main.go` 的 `validate()`）

照订正后的方案 §3.2(c) 加了一条：

```go
	// ⚠️ **-list-proxies 要单独拒** —— 它落到 resolveAction() 的默认分支
	// (actionRegister),但 run() 里它是**最先返回**的分支 ⇒ 清单永远不会被写
	// ⇒ 给了 -manifest 却什么都没发生,正是 L13 要避免的「静默忽略」。
	if o.manifestPath != "" && o.listProxies {
		return errors.New("-manifest does not apply to -list-proxies")
	}
```

### 2.2 新增 T2.10 `TestValidateManifestRejectedWithListProxies`

- `-manifest` 配 `-list-proxies` ⇒ `validate()` **报错**，且错误文本里提到 `-manifest`；
- 只给 `-list-proxies`（不给清单）⇒ `validate()` 返回 `nil`（不误伤既有用法）。

---

## 3. I2（Important）—— 包注释不准确（`cmd/regtest/main.go:33`）

**改前**：

```go
// 凭据只从命令行、邮箱清单或环境变量来;本工具不写任何凭据到磁盘。
```

**改后**：

```go
// 凭据只从命令行、邮箱清单或环境变量来;**token / 口令不落盘**。
//
// ⚠️ 但**账号邮箱会落盘**:注册时给了 -manifest,清单里每行是
// 「邮箱 + 这次注册真正用的设备 id」(不含 token)。
// 清单文件权限 0600,文件名建议用 accounts*.jsonl(.gitignore 已覆盖同款约定),
// **别提交** —— 里面有账号邮箱。
```

顺带把 `-manifest` 的旗标帮助文本也订准了（操作者读 `-h` 就能看到）：

```
- 注册结果清单(JSONL,每行一个账号的 email 与 device_id,不含 token);只对 -register 有效,留空不落盘
```

（原文是 `...每行一个账号的 email 与 device_id);留空不落盘` —— 既没说「不含 token」，
也没说「只对 -register 有效」。）

---

## 4. I3（Important）—— `writeManifest` 一条测试都没有

### 4.1 新增 T2.11 `TestWriteManifestWritesOneLineWithoutTokens`（`cmd/regtest/manifest_test.go`）

断言两半：

1. **路径为空** ⇒ `writeManifest` 返回 `nil`，且**一个文件都不建**（断言临时目录仍是空的）；
2. **路径非空** ⇒ 追加**一行** `{"email":"alice@example.com","device_id":"dev-1"}`，
   含 `email` 与 `device_id`，且**不含** `access_token` / `refresh_token` / `id_token` 键。

### 4.2 「`run()` → `writeManifest` 的接线」端到端断言：**本轮不做**

评审者说得对：把 `main.go` 里两处 `writeManifest(...)` 调用删掉，测试仍然全绿。
协调方判定**成本不成比例、本轮不做**（要端到端断言得在 `cmd/regtest` 里另搭一个
能跑完**两段式注册**的假账号创建服务器 —— 现有的 `fakeAuthServer` 只覆盖 passwordless 登录链路），
已登记进账本留给整枝评审。**本轮按协调方要求只补 `writeManifest` 本身。**

本轮**没有**用「源码 grep 式」的假断言去凑数 —— 那种断言会在代码挪个位置时误报，
比没有断言更坏。

---

## 5. 审计：整个 `cmd/regtest` 测试包

协调方要求：「还有没有别的测试是『`parseFlags` 造 options 然后喂给 `run()`』的？
（`config_test.go` / `image_test.go` / `main_test.go` 都查一遍）有的话一并处理。」

**判据**：一条测试只要能走到 `run()`（含 `exitCode()` ⇒ `run()`），
它就**必须**与运营的环境无关。

| 文件 | 用到 `parseFlags`？ | 能走到 `run()` 吗？ | 处置 |
|---|---|---|---|
| `main_test.go`（既有） | 是（`:513` / `:543` / `:554` / `:584` / `:593` + 三个 `exitCode`） | `:513` / `:543` / `:554` 只调 `validate()`，**走不到** `run()`；三个 `exitCode` 走得到 | 本轮给 `:513` / `:543` / `:554` 与三个 `exitCode` 测试都加了 `clearNetworkEnv(t)` ⇒ 整个包与运营环境无关 |
| `main_test.go`（本卡的 T2.6 / T2.8 / T2.9） | 是 | **走得到**（T2.8/T2.9 直接 `run(*opts)`） | 改用 `parseFlagsOffline` |
| `proxy_test.go` | 是（`exitCode`） | **走得到** ⇒ `run()` 的 `-list-proxies` 分支 ⇒ `listProxyPool` 会**真的**去拉代理池（`OPENAI_PROXY_API` ⇒ 一次 HTTP 请求；`OPENAI_PROXY_FILE` ⇒ 读本地的凭据文件） | 加了 `clearNetworkEnv(t)` —— **这超出了本轮给的文件清单**，见 §5.1 |
| `config_test.go` | 是（8 处） | **都走不到** `run()`（只 `parseFlags` + 看字段） | **没改**（不在本轮文件清单里）：环境依赖只影响「测试在运营机器上会不会失败」，**不会**发网络请求 |
| `image_test.go` | 是（`:517`，只查 `-fingerprint-id` 的默认值） | 走不到 `run()`；`runImage` 的测试是**手搓 `options{}`**（`imageTestEnv`）⇒ `resolveProxy` 看到四项全空 ⇒ 不探活 | **没改**（同上）：无网络暴露 |

### 5.1 越界的部分：`cmd/regtest/proxy_test.go`（请评审拍板）

本轮给的文件清单是 `main.go` / `main_test.go` / `manifest.go` / `manifest_test.go`。
但审计发现的**那一条同类暴露**在 `proxy_test.go` 里
（`TestListProxies_DoesNotRunRefresh` → `exitCode()` → `parseFlags` → `run()` →
`listProxyPool` ⇒ 运营机器上的 `OPENAI_PROXY_API` 会让 `go test` **真的**发一次 HTTP 请求）。
协调方的原话是「有的话一并处理」，所以**本轮改了它**（+5 行，含注释）：

```go
func TestListProxies_DoesNotRunRefresh(t *testing.T) {
	clearNetworkEnv(t)
	_, stderr := captureStdoutStderr(t, func() {
		exitCode([]string{"-list-proxies", "-refresh-token", "rt-token"}, os.Stderr)
	})
```

**如果评审认为不该越界，请让我把这一处回退**（回退那个文件即可，
其余改动不依赖它 —— `clearNetworkEnv` 定义在 `main_test.go` 里，
`proxy_test.go` 不用它也能编译）。

---

## 6. 本轮的测试清单（新增 3 条 + 改写 3 条 + 去环境化 7 条）

| 编号 | 测试名 | 状态 | 断言了什么 |
|---|---|---|---|
| T2.10 | `TestValidateManifestRejectedWithListProxies` | **新增** | `-manifest` 配 `-list-proxies` ⇒ `validate()` 报错且提到 `-manifest`；只给 `-list-proxies` ⇒ 不报错 |
| T2.11 | `TestWriteManifestWritesOneLineWithoutTokens` | **新增** | `writeManifest` 路径为空 ⇒ 不报错且不建文件；路径非空 ⇒ 一行 `email`+`device_id`，**不含** `access_token`/`refresh_token`/`id_token` |
| T2.12 | `TestRunOfflineEnvNeutralized` | **新增** | 裸 `parseFlags` **确实**继承 `OPENAI_REFRESH_TOKEN` 且动作变成 refresh（证明坑是真的）；`parseFlagsOffline` 之后 refreshToken 为空、动作是注册、代理池全空 |
| T2.6 | `TestParseFlagsDeviceIDExplicit` | **改写** | 换成 `parseFlagsOffline`；断言内容不变 |
| T2.8 | `TestRunPassesDeviceIDToRegister` | **改写** | 换成 `parseFlagsOffline`；断言内容不变（注册入口收到的 `Config.DeviceID == "dev-1"`） |
| T2.9 | `TestRunIgnoresEnvDeviceIDForRegister` | **改写** | 换成 `parseFlagsOffline`；断言内容不变（环境变量里的设备 id **不进**注册链路） |
| — | `TestParseFlags_MailIndexWithoutMailFile` / `TestParseFlags_LoginAndRegisterRejected` / `TestParseFlags_Defaults` / `TestExitCode_UnknownFlagPrintedOnce` / `TestExitCode_HelpExitsWithTwo` / `TestExitCode_ValidationError` | **去环境化** | 各加一行 `clearNetworkEnv(t)`（前三条在运营环境下本来就会失败） |
| — | `TestListProxies_DoesNotRunRefresh` | **去环境化** | 加一行 `clearNetworkEnv(t)`（越界文件，见 §5.1） |

### 6.1 变异自证：**本轮不需要重跑 M5~M9**

协调方说了：「如果你改了 `appendManifest` / `printTokens` / `printTokensTo` 的**行为**，
那就要重跑对应的变异并贴证据。」

**本轮没有改这三个函数的任何一个字节** —— 证据：

```
$ git diff --cached HEAD -- cmd/regtest/manifest.go
（空 = manifest.go 一行没动 ⇒ appendManifest / manifestError / writeManifest 全都没动）
```

`main.go` 的改动只有三处（包注释、一条 `validate` 检查、旗标帮助文本），
**没有一处落在 `printTokens` / `printTokensTo` 上**：

```
$ git diff --cached HEAD -- cmd/regtest/main.go
+ // 凭据只从命令行、邮箱清单或环境变量来;**token / 口令不落盘**。   ← I2 包注释
+ if o.manifestPath != "" && o.listProxies { ... }                  ← I1 validate
- fs.StringVar(&o.manifestPath, "manifest", "", "...;留空不落盘")
+ fs.StringVar(&o.manifestPath, "manifest", "", "...;只对 -register 有效,留空不落盘")
```

⇒ M5（`registerDeviceID` 那一行）、M6（`printTokens`/`printTokensTo` 的打印）、
M7/M8/M9（`manifest.go` 的三个函数）**全部未被触碰** ⇒ 上轮那五条变异的证据继续有效。

---

## 7. 本轮的验收输出

```
$ go build ./...
build OK
$ go vet ./...
vet OK
$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.562s
ok  	gptrgtry/internal/auth	0.278s
ok  	gptrgtry/internal/browserfp	0.644s
ok  	gptrgtry/internal/fingerprint	0.639s
ok  	gptrgtry/internal/httpclient	0.911s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.442s
ok  	gptrgtry/internal/mailbox	1.371s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.637s
ok  	gptrgtry/internal/pool	4.227s
ok  	gptrgtry/internal/pool/errmap	0.625s
ok  	gptrgtry/internal/pool/imgquota	0.226s
ok  	gptrgtry/internal/pool/sqlite	3.430s
ok  	gptrgtry/internal/prooftoken	0.800s
ok  	gptrgtry/internal/proxy	0.255s
ok  	gptrgtry/internal/register	0.333s
ok  	gptrgtry/internal/sentinel	0.340s
ok  	gptrgtry/internal/so	0.552s
ok  	gptrgtry/internal/totp	0.478s
ok  	gptrgtry/internal/turnstile	0.726s
ok  	gptrgtry/internal/util	0.617s
```

### 7.1 索引版 gofmt 检查（`core.autocrlf=true` ⇒ 验索引）

```
$ for f in cmd/regtest/main.go cmd/regtest/main_test.go cmd/regtest/manifest.go \
           cmd/regtest/manifest_test.go cmd/regtest/proxy_test.go; do
      git show ":$f" | gofmt -d
  done
（五个文件均无输出 = 干净）
```

顺带一提：`gofmt -l cmd/regtest/` 在**工作区**会把 `config.go` / `image.go` / `proxy.go`
这些**本轮没碰的**文件也列出来 —— 那是 CRLF 工作区的已知假象（LF 的索引才是准的）。

---

## 8. 修复轮 1 的顾虑

1. **本轮越界改了 `cmd/regtest/proxy_test.go`（+5 行）** —— 见 §5.1。
   理由是它有**同类**的真实网络暴露，且协调方要求「有的话一并处理」。
   **如果评审认为不该越界，请让我回退那一个文件**（其余改动不依赖它）。

2. **`config_test.go` / `image_test.go` 仍然依赖运营的环境**（只是**不会**发网络请求）。
   在运营机器上，`config_test.go` 的 `TestParseFlags_ConfigFile` 等**有可能**因为环境里的
   `OPENAI_PROXY_API` 而拿到非预期的字段值（当前断言只看 `proxyFile`/`proxyPlatform`/`configPath`，
   所以**现在**不会红）。**本轮没改**（不在文件清单里）—— 建议整枝评审时统一处理。

3. **`parseFlagsOffline` 断言「动作必须是 register」** —— 它是个**只适合注册链路**的辅助函数。
   以后要写登录/生图链路的测试，得另开一个（或者把这条断言放宽）。**这是刻意的**：
   宁可让辅助函数用不了，也不要它放过一个会发请求的 options。

4. **`clearNetworkEnv` 把 `OPENAI_PASSWORD` 也清了** —— 它不导致网络请求，
   但清掉能让「两段式 vs 一段式」在测试里是确定的。副作用：将来想测「给了 -password 走两段式」
   的测试**必须显式** `t.Setenv("OPENAI_PASSWORD", ...)`，而 `t.Setenv` 写在
   `clearNetworkEnv` **之后**才会生效 —— **顺序敏感**，已在辅助函数的注释里点明。

5. **T2.12 的第一半断言依赖 `parseFlags` 的默认行为**（环境变量真的会被继承）。
   这是**故意**的：它把「那个坑是真的」钉成了一条断言。
   但如果将来有人把 `parseFlags` 改成**不**读环境变量默认值（那本身是个大改），
   T2.12 会红 —— 那时它是在提醒「C1 的前提变了，请重新评估」。

6. **「`run()` → `writeManifest` 的接线」仍然没有端到端断言**（协调方判定本轮不做）。
   ⇒ **把 `main.go` 里两处 `writeManifest(...)` 调用删掉，测试仍然全绿** ——
   这个洞**还开着**，已登记进账本留给整枝评审。

7. **`-manifest` 与 `-list-proxies` 的组合现在报错**，但 `-list-proxies` **本身**仍然
   会带着「其它动作参数已忽略」的 notice 跑（既有行为，未改）。
