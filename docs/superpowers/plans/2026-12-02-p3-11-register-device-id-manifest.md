# P3-11 注册结果落盘清单（device_id + 指纹模板 id）—— 实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 注册成功后把**这次注册真正用的** `device_id` 交出去（stdout 一行 + 可选的落盘清单），让 P3-5 导入文件里的 `device_id` 字段不用手填。

**Architecture:** 设备 id 今天是在 `internal/auth.NewClient` 里**自动生成**的（`cfg.DeviceID` 为空 ⇒ `util.NewUUID()`），而 `internal/register.Config` **根本没有 DeviceID 字段** ⇒ 注册流程每次都用一个**新生成、且运营永远看不到**的设备 id。本卡补三截：① `register.Config` 加 `DeviceID` 并一路传到 `auth.Config`；② `register.State` 暴露**生效的**设备 id（`State.DeviceID()`，从 `client.Cfg.DeviceID` 读 —— 不是从 `cfg` 读，因为自动生成时 `cfg` 里是空的）；③ `cmd/regtest` 在**注册**动作下把它打印出来，并可选地追加到一份 JSONL 清单。

**Tech Stack:** Go 1.25、标准库（`encoding/json` / `os`）、`net/http/httptest`（本卡全部离线）。

## Global Constraints

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里不出现真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `test-access-token`）。
- **测试全部离线。** 一律用 `net/http/httptest` 起假服务器，任何测试都不允许访问 `chatgpt.com` 或其它真实域名。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF。**验格式要看索引**：`git show :<file> | gofmt -d`（空 = 干净）。不要对全仓库跑 `gofmt -w`。
- **注释与文档用中文**，代码标识符用英文；注释说「为什么」，不只说「是什么」。Go 注释里的中文句子：**句号用全角 `。`**，而**逗号、冒号、分号、括号一律用半角** `,` `:` `;` `(` `)` —— 这是**仓库既有风格**（账本 **M299**；⚠️ **只有句号是全角**）。
- **错误信息里不回显凭据。** token / cookie / 邮箱一律不进错误文本（账号 **id** 可以）。
- ⚠️ **本卡额外的一条**：**文件路径也可能含凭据**（运营爱用账号名命名文件）⇒ **清单相关的错误文本不许带路径**。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
- **提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`。**
- **协调方提交必须用显式路径**（`git commit -- <路径>`），**绝不 `git add -A`**。
- **测试不要 `time.Sleep`**：需要「等一会儿」的地方一律注入时钟或注入 sleep 函数。

---

## 一、现状（**代码事实**，不是推测）

| 事实 | 位置 |
|---|---|
| `auth.NewClient`：`cfg.DeviceID == ""` ⇒ `cfg.DeviceID = util.NewUUID()`（36 字符，形如 `xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx`） | `internal/auth/auth.go:112-113` |
| 生效的设备 id 放在**导出的** `Client.Cfg` 里 ⇒ 外部**读得到** | `internal/auth/auth.go:98-99`（`Cfg Config`） |
| 设备 id 的三个去处：`oai-did` cookie（`.openai.com` 域）、`authorize` URL 的 `device_id` 查询参数、25 字段的 [14]（chatgpt.com 域） | `internal/auth/auth.go:198-208`、`:212-220`；`internal/imgapi/imgapi.go:52-59` |
| ⚠️ **`register.Config` 没有 `DeviceID` 字段** | `internal/register/register.go:140-163` |
| ⚠️ **`register.newClient` 不传设备 id** ⇒ 注册流程每次都用**新生成**的 UUID | `internal/register/register.go:225-239` |
| `register.Start` / `StartPasswordSet` / `Login` / `LoginWithCode` 各造一个客户端；`ContinuePasswordless` **复用** `st.client` | `internal/register/register.go:282`、`:372`、`:572`、`:696`、`:672` |
| ⚠️ **`startPasswordSetPhase` 会另起一条会话**（`StartPasswordSet(s.cfg)`）⇒ **两段式注册的第二段会生成另一个设备 id** | `internal/register/register.go:533-537` |
| `register.State` 持有一个 `client *auth.Client`（未导出），**没有**任何取设备 id 的出口 | `internal/register/register.go:179-199` |
| ⚠️ **`cmd/regtest` 的 `-device-id` 只被 `-image` 动作使用** —— 注册/登录链路**完全忽略它** | `cmd/regtest/main.go:456`、`:250`；`cmd/regtest/image.go:253` |
| `-device-id` 的默认值来自环境变量 `OPENAI_DEVICE_ID` ⇒ 「每号一个」的约定靠调用方自觉 | `cmd/regtest/main.go:456` |
| 注册动作的输出只有 token 三行（文本）/ token JSON（`-json`） | `cmd/regtest/main.go:936-963` |
| ⚠️ **工具的既有立场：「本工具不把凭据写盘 —— 要留档请自己重定向 stdout」** | `cmd/regtest/main.go:900` |
| 导入文件的一行是 `pool.ImportRecord`（JSONL）：`email` / `access_token` / `refresh_token` / `device_id` / `fingerprint_id` / `proxy_url` / `proxy_identity` | `internal/pool/import.go:23-41` |
| `device_id` 在导入时的口径：「**注册时用过**的设备 id;留空则导入时新生成一个」 | `internal/pool/import.go:33` |
| `.gitignore` 已有 `/accounts*.txt`（邮箱/账号清单不入库） | `.gitignore` |
| `-out` 已被**图片输出目录**占用 ⇒ 清单**不能**复用这个旗标 | `cmd/regtest/main.go:458` |
| 账本 **M145**：本卡的由来（注册流程不输出 device_id ⇒ 导入文件里的字段落不了地） | `docs/orchestration/deferred-minors.md` |

**缺口（就是本卡要做的）：**

1. **运营拿不到「注册那一次真正用的设备 id」** ⇒ P3-5 的 L6（沿用注册时的设备 id）在**流程上**落不了地，只能手填或留空（留空 = 导入时另生成一个 ⇒ 回到「注册一套、生图另一套」的不一致）。
2. ⚠️ **两段式注册（注册 → 设密码）全程用了两个设备 id** —— 第一段一个、第二段（另起的会话）又一个。
3. ⚠️ **`-device-id` 在注册链路里是死的** —— 运营以为指定了设备 id，其实注册时用的是另一个。

---

## 二、决策

| 编号 | 决策 | 理由 |
|---|---|---|
| **L1** | **不动 `internal/auth`。** | `Client.Cfg` 已经导出、里面就是**生效的**设备 id ⇒ 读得到，不该改。 |
| **L2** | **`register.Config` 加 `DeviceID` 字段**，并传进 `auth.Config`。 | 这是「指定了就用指定的那个」的唯一落点；也让 `-device-id` 在注册链路里不再是死的。 |
| **L3** | **`State.DeviceID()` 从 `s.client.Cfg.DeviceID` 读**，**不是**从 `s.cfg.DeviceID` 读。 | 自动生成时 `cfg.DeviceID` 是**空的** ⇒ 从 cfg 读会返回空字符串。设备 id 的事实只存在于客户端里。 |
| **L4** | ⚠️ **两段式注册的设备 id 必须全程同一个** ⇒ `startPasswordSetPhase` 把它**带回**下一段的 `Config.DeviceID`。 | 第二段是**另起的一条会话**（另一个客户端）⇒ 不带过去就会自己生成一个新的 ⇒ 同一个账号两个设备 id，运营手上拿到哪个都不对。 |
| **L5** | **`-device-id` 只在「显式给了」时才进注册链路**（**命令行或配置文件**里给了都算）；`OPENAI_DEVICE_ID` 这个环境变量**不**参与。 | 环境变量是给 `-image` 用的（"账号级唯一的设备 id"）。若注册也读它 ⇒ 批量注册时**所有账号共用一个设备 id** ⇒ 正好违反「每号一个」。⚠️ 用 `fs.Visit` 判断「显式给了」（仓库既有做法见 `mailIndexSet`）—— 配置文件里的开关也是走同一个 flag 包解析的 ⇒ `fs.Visit` 同样看得到 ⇒ **配置文件里写了 `device-id` 也算数**（那是运营明确写的，不是环境变量默认值）。 |
| **L6** | **设备 id 只在**注册**动作下打印**（含「账号已建好但第二段失败」那条分支）。**登录不打印。** | 登录时那个设备 id 是**本次登录新生成**的，**不是**账号注册时的那个 ⇒ 打出来会误导运营去填导入文件。 |
| **L7** | **文本输出多一行 `device_id    : xxx`；JSON 输出多一个 `device_id` 字段**（空则不出现）。 | 设备 id **不是凭据**（不是邮箱/token/口令）⇒ 卡片明文允许打印。 |
| **L8** | ⚠️ **JSON 输出用「内嵌」的方式加字段**（`struct { *auth.TokenResponse; DeviceID string }`）⇒ **顶层字段名不变**。 | 直接换成 `{"tokens":{...}}` 会**破坏**运营已有的 `-json | jq` 脚本。 |
| **L9** | **清单是可选的**（`-manifest <path>`），**追加**模式的 JSONL，每行 `{"email":…,"device_id":…}`。 | 一次注册写一行；批量注册跑 N 次就有 N 行 ⇒ 运营不用从 stdout 里抄。 |
| **L10** | ⚠️ **清单里不放 token。** | 卡片「坑」明文：「同一行里**不要**顺带打印 access_token / refresh token」；且工具的既有立场是「不把凭据写盘」⇒ 清单是**账号标识 + 设备 id**的对照表，不是导入文件本身。 |
| **L11** | **清单的行键是邮箱** —— 清单靠邮箱跟导入文件对上号。 | 运营手上只有「邮箱 + token」和「设备 id」，缺了邮箱就对不上。⚠️ 邮箱在这个项目里被当凭据看（`outlook.txt` 不入库）⇒ **清单文件权限 0600** + 文件名约定 `accounts*.jsonl`（`.gitignore` 已覆盖同款约定）+ 文档写明「别提交」。 |
| **L12** | ⚠️ **清单相关的错误文本**不许带**文件路径**。 | 路径里可能有邮箱（`-manifest alice@example.com.jsonl`）⇒ `*fs.PathError` 自带路径 ⇒ 直接 `%w` 包装就会把邮箱带进错误文本。 |
| **L13** | **`-manifest` 只在注册动作下有效**，其它动作报错。 | 登录动作**不打印**设备 id（L6）⇒ 清单在登录下没有内容可写 ⇒ 报错比静默忽略好。 |
| **L14** | **旗标名用 `-manifest`**，**不复用 `-out`**。 | `-out` 已经是「图片输出目录」（P2-6 定的）⇒ 复用会**静默改变**既有旗标的含义。 |
| **L15** | **清单行预留 `fingerprint_id` 字段（`omitempty`）**，但本卡**不填**。 | 模板 id 的绑定归 **P2-9**（卡片「坑」明写）⇒ 字段先占好位置，P2-9 不用改格式。 |
| **L16** | **测试包名**：Task 1 = `package register`（内部测试包，能读 `st.client`）；Task 2 = `package main`。 | Task 1 要断言「设备 id 真的发到了上游」⇒ 需要读 `client.Cfg` 与假服务器收到的 query。 |

---

## 三、参考实现

> ⚠️ 这几段是**参考实现**，`gofmt` 干净（照抄就能过 `git show :<file> | gofmt -d`）。
> ⚠️ **逐块验过 gofmt**（协调方用 `gofmt -d` 一块一块跑过）。**注释里不要写「缩进续行」** —— Go 1.19+ 的 gofmt 会把缩进的续行重排成代码块（`//` 后面跟 `//\t…`）⇒ 那样就**不是** gofmt 干净的了（账本 **M326**）。
> 但**实现仍要自己写测试** —— 参考实现不是抄写答案之外的唯一来源。

### 3.1 `internal/register/register.go` —— 设备 id 贯通 + 生效值出口 + 跨阶段保持

**（a）`Config` 加字段**（加在 `SkipSO` 之前或之后都行，位置不重要）：

```go
type Config struct {
	// Email 是要注册的邮箱。
	Email string
	// Password 非空时,注册成功之后会用它设一次密码(password/add)。
	Password string
	// TOTPSecret 是账号绑定的身份验证器密钥(Base32)。
	TOTPSecret string
	// Name 是建号时填的名字。
	Name string
	// Birthdate 是建号时填的出生日期 YYYY-MM-DD。
	Birthdate string
	// Proxy 是 HTTP 代理。
	Proxy string
	// UserAgent 是浏览器 UA。
	UserAgent string
	// DeviceID 是设备 id。
	//
	// ⚠️ **留空则由 auth 客户端自动生成一个 UUID**(见 internal/auth 的 NewClient)。
	// ⚠️ **一次流程里必须始终是同一个**:两段式注册(注册 → 设密码)会另起一条会话,
	// 那条会话**必须**继承第一段的设备 id —— 否则同一个账号会有两个设备 id,
	// 运营手上拿到哪个都不对。
	DeviceID string
	// SkipSO 为 true 时不发 openai-sentinel-so-token 头。
	SkipSO bool
	// BaseURL 是服务地址,测试时可改写。
	BaseURL string
}
```

> ⚠️ **只加 `DeviceID` 这一个字段** —— `TOTPSecret` / `Name` / `Birthdate` / `Proxy` /
> `UserAgent` / `SkipSO` / `BaseURL` **以及它们各自的注释一律原样保留**，
> 别拿这段整体替换掉那个结构体（`TOTPSecret` 上头有四行注释，删了就是文档回退）。

**（b）`newClient` 把设备 id 传下去**：
**（b）`newClient` 把设备 id 传下去**：

```go
// newClient 按配置造一个 auth 客户端,并按需改写服务地址(测试用)。
func newClient(cfg Config) (*auth.Client, error) {
	client, err := auth.NewClient(auth.Config{
		Proxy:     cfg.Proxy,
		UserAgent: cfg.UserAgent,
		SkipSO:    cfg.SkipSO,
		// ⚠️ **设备 id 必须传下去** —— 不传的话 auth 客户端会自己生成一个,
		// 运营指定的设备 id 就被丢掉了(这正是本卡要修的那件事)。
		DeviceID: cfg.DeviceID,
	})
	if err != nil {
		return nil, fmt.Errorf("register: new client: %w", err)
	}
	if cfg.BaseURL != "" {
		client.BaseURL = cfg.BaseURL
		client.Sentinel.ReqURL = cfg.BaseURL + "/backend-api/sentinel/req"
	}
	return client, nil
}
```

**（c）`State` 暴露生效的设备 id**（加在 `Tokens()` 后面）：

```go
// DeviceID 返回本次流程**真正用的**设备 id。
//
// ⚠️ 运营要把它填进导入文件(账本 M145):它进了 oai-did cookie、
// authorize 的 device_id 查询参数,以及 chatgpt.com 域 25 字段的 [14]。
//
// ⚠️ **从 client.Cfg 读,不是从 cfg 读** —— cfg.DeviceID 留空时
// 真正生效的那个是 auth 客户端自动生成的 UUID,cfg 里是空的。
//
// ⚠️ **登录流程也会返回一个设备 id,但那是本次登录新生成的**,
// 不是账号注册时的那个 ⇒ 别拿它填导入文件。
func (s *State) DeviceID() string {
	if s == nil || s.client == nil {
		return ""
	}
	return s.client.Cfg.DeviceID
}
```

**（d）两段式注册把设备 id 带回下一段**（`startPasswordSetPhase`）：

```go
func (s *State) startPasswordSetPhase() (*State, error) {
	cfg := s.cfg
	cfg.Password = s.password
	// ⚠️ **把设备 id 带回下一段**:第二段是**另一条会话**(另一个客户端),
	// 不带的话它会自己生成一个新的 ⇒ 同一个账号两个设备 id,
	// 运营手上拿到哪个都不对(账本 M145 的下半截)。
	cfg.DeviceID = s.DeviceID()
	next, err := StartPasswordSet(cfg)
	if err != nil {
		return s, fmt.Errorf("register: start password set: %w", err)
	}
	// 第一段拿到的 token 先留着:第二段万一失败,这些 token 还能用
	// (账号已经建好了,能用验证码登录)。
	next.tokens = s.tokens
	return next, nil
}
```

> ⚠️ **只加 `cfg.DeviceID = s.DeviceID()` 这一行。**
> `next.tokens = s.tokens` 和 `return next, nil` 是仓库里**原有的**行为，**一个字都不许改** ——
> 返回 `next` 才是对的（第二段那条会话带着**新的 auth_page**）；
> 返回 `s` 会把它丢掉 ⇒ 第二个验证码必然失败（账本 **M356**）。

> ⚠️ **不要**把 `State` 改成新加一个 `deviceID` 字段 —— `client` 本来就跟着 State 走（`ContinuePasswordless` 复用它、`SubmitOTP` 造新 State 时也带着它）⇒ 从 `client.Cfg` 读就是**单一来源**，改动面最小。

### 3.2 `cmd/regtest/main.go` —— 输出与旗标

**（a）`options` 加两个字段**：

```go
	// manifestPath 是落盘清单的路径(JSONL);留空 = 不落盘。
	//
	// ⚠️ **清单里不放 token** —— 它只有邮箱与设备 id(见 manifest.go)。
	manifestPath string
	// deviceIDSet 记录 -device-id 是不是**命令行显式给了**。
	//
	// ⚠️ 为什么要有这个标志:-device-id 的默认值来自环境变量 OPENAI_DEVICE_ID,
	// 而那个环境变量是给 -image 用的。若注册也读它 ⇒ 批量注册时
	// **所有账号共用一个设备 id** ⇒ 正好违反「每号一个」。
	deviceIDSet bool
```

**（b）`parseFlags` 加旗标并记录显式设置**：

```go
	fs.StringVar(&o.manifestPath, "manifest", "", "注册结果清单(JSONL,每行一个账号的 email 与 device_id);留空不落盘")
```

在已有的 `fs.Visit` 里加一条：

```go
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "mail-index" {
			o.mailIndexSet = true
		}
		// ⚠️ 只有**命令行/配置文件里显式给了**才算数:
		// -device-id 的默认值来自环境变量 OPENAI_DEVICE_ID,
		// 那个是给 -image 用的,注册不能跟着它走(每号一个)。
		if f.Name == "device-id" {
			o.deviceIDSet = true
		}
	})
```

**（c）`validate` 拒绝无意义的组合**（加在已有的 `if o.doImage && (o.doLogin || o.doRegister || o.doSetPassword)` 那段附近）：

```go
	// ⚠️ **清单只在注册动作下有意义** —— 登录时打印的设备 id 是
	// 「本次登录新生成」的那个,不是账号注册时的那个 ⇒ 写进清单会误导。
	if o.manifestPath != "" && o.resolveAction() != actionRegister {
		return errors.New("-manifest only applies to the register action")
	}
	// ⚠️ **-list-proxies 要单独拒** —— 它落到 resolveAction() 的默认分支
	// (actionRegister),但 run() 里它是**最先返回**的分支 ⇒ 清单永远不会被写
	// ⇒ 给了 -manifest 却什么都没发生,正是 L13 要避免的「静默忽略」。
	if o.manifestPath != "" && o.listProxies {
		return errors.New("-manifest does not apply to -list-proxies")
	}
```

**（d）`run` 把设备 id 传进注册链路**（改 `cfg := register.Config{…}` 那一处）：

```go
	cfg := register.Config{
		Email:      o.email,
		Password:   o.password,
		TOTPSecret: o.totpSecret,
		Proxy:      proxyURL,
		Name:       o.name,
		Birthdate:  o.birthdate,
		SkipSO:     o.skipSO,
		// ⚠️ **只在显式给了 -device-id 时才传** —— 环境变量里的那个
		// 是给 -image 用的,注册跟着它走会让所有账号共用一个设备 id。
		DeviceID: registerDeviceID(o),
	}
```

配套一个小函数：

```go
// registerDeviceID 返回**注册动作**要用的设备 id。
//
// ⚠️ 只有命令行显式给了 -device-id 才用它 ——
// 环境变量 OPENAI_DEVICE_ID 是给 -image 用的(那个动作要的就是
// 「这个账号的设备 id」),注册跟着它走会让批量注册的所有账号共用一个。
func registerDeviceID(o options) string {
	if !o.deviceIDSet {
		return ""
	}
	return o.deviceID
}
```

**（e）打印：文本多一行、JSON 多一个字段**（给 `printTokens` / `printTokensTo` **各加一个 `deviceID` 参数**）：

```go
// printTokens 把 token 打到标准输出;-json 时输出 JSON。
//
// deviceID 是**注册那一次真正用的**设备 id;空 = 不打印
// (登录/刷新动作拿不到「账号注册时的那个设备 id」,别误导)。
func printTokens(tok *auth.TokenResponse, deviceID string, asJSON bool) error {
	if tok == nil {
		return errors.New("no tokens returned")
	}
	if asJSON {
		// ⚠️ **用内嵌的方式加字段**:直接改成 {"tokens":{...}} 会破坏
		// 运营已有的 `-json | jq .access_token` 脚本 ⇒ 顶层字段名必须不变。
		out, err := json.MarshalIndent(struct {
			*auth.TokenResponse
			DeviceID string `json:"device_id,omitempty"`
		}{TokenResponse: tok, DeviceID: deviceID}, "", "  ")
		if err != nil {
			return fmt.Errorf("marshal tokens: %w", err)
		}
		fmt.Println(string(out))
		return nil
	}
	printTokensTo(os.Stdout, tok, deviceID)
	return nil
}

// printTokensTo 把 token 打到指定流(纯文本格式)。
//
// deviceID 非空时先打一行设备 id —— 它不是凭据(不是邮箱/token/口令),
// 但运营要靠它把导入文件里的 device_id 原样填回去。
//
// ⚠️ **不要给它加 error 返回值**:失败路径上(账号已经建好、后一步失败)
// 它只是「把已经拿到的 token 交给用户」,那里拿不到错误。
func printTokensTo(w io.Writer, tok *auth.TokenResponse, deviceID string) {
	if tok == nil {
		return
	}
	// ⚠️ **字段名对齐到 13 字符**(与 access_token / refresh_token / id_token 同一列)。
	if deviceID != "" {
		fmt.Fprintf(w, "device_id    : %s\n", deviceID)
	}
	fmt.Fprintf(w, "access_token : %s\n", tok.AccessToken)
	fmt.Fprintf(w, "refresh_token: %s\n", tok.RefreshToken)
	fmt.Fprintf(w, "id_token     : %s\n", tok.IDToken)
}
```

> ⚠️ **调用点一共 8 个**（两个函数的签名都变了）：
>
> | 函数 | 位置 | 传什么 |
> |---|---|---|
> | `printTokens` | **672**（注册成功） | `st.DeviceID()` |
> | `printTokens` | 602（登录成功）、734（验证码登录成功）、807（设密码成功） | `""` |
> | `printTokensTo` | **662**（注册第二段失败） | `st.DeviceID()` —— **账号真的建好了**，它的设备 id 正是运营要的那个 |
> | `printTokensTo` | 727（验证码登录失败）、856（refresh）、919（`emitTokens`） | `""` |
>
> ⚠️ **`printTokensTo` 保持「只打纯文本、不返回 error」** —— 不要把 JSON 分支搬进去，
> 也不要给它加 error 返回值（失败路径上拿不到错误）。JSON 分支仍然留在 `printTokens` 里。

**（f）落盘清单**（新建 `cmd/regtest/manifest.go`）：

```go
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// manifestRecord 是落盘清单里的一行。
//
// ⚠️ **只放邮箱与设备 id** —— access_token / refresh_token 是凭据,
// **绝不落盘**(工具的既有立场:「本工具不把凭据写盘」)。
// 清单是「哪个账号用了哪个设备 id」的对照表,不是导入文件本身。
type manifestRecord struct {
	// Email 是账号邮箱 —— 清单靠它跟导入文件对上号。
	Email string `json:"email"`
	// DeviceID 是**注册那一次**真正用的设备 id。
	DeviceID string `json:"device_id"`
	// FingerprintID 是指纹模板 id;本卡不填(归 P2-9),omitempty 让它不出现。
	FingerprintID int `json:"fingerprint_id,omitempty"`
}

// appendManifest 往清单文件追加一行。
//
// ⚠️ **追加**而不是覆盖:一次注册写一行,批量注册跑 N 次就有 N 行。
// ⚠️ 权限 0600:里面有账号邮箱。
//
// ⚠️ **错误文本里不许带路径** —— 运营爱用账号名命名文件
// (alice@example.com.jsonl),路径进了错误文本就是凭据进了错误文本。
func appendManifest(path string, rec manifestRecord) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return manifestError("打不开清单文件", err)
	}
	defer f.Close()
	line, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("序列化清单记录: %w", err)
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		return manifestError("写不进清单文件", err)
	}
	return nil
}

// manifestError 造一条**不带路径**的错误。
//
// ⚠️ os 包的错误是 *fs.PathError —— 它**自带路径** ⇒ 直接 %w 包装
// 就会把路径(可能含邮箱)带进错误文本 ⇒ 这里只取里头的裸 errno。
func manifestError(msg string, err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return fmt.Errorf("%s: %w", msg, pe.Err)
	}
	return fmt.Errorf("%s: %w", msg, err)
}
```

**（g）`.gitignore` 加一条**（与既有的 `/accounts*.txt` 同一约定）：

```
/accounts*.jsonl
```

> ⚠️ 清单文件名**请用 `accounts*.jsonl`**（如 `accounts-2026-12-02.jsonl`）⇒ 已被 `.gitignore` 覆盖 ⇒ 不会被误提交。

### 3.3 `cmd/regtest/manifest.go` 的调用点（在 `run` 的注册分支里）

```go
// writeManifest 往清单里追加这个账号的设备 id。
//
// ⚠️ **清单写失败要不要让整个动作失败,分两种情况**:
//   - 注册**成功** ⇒ 失败就让动作失败(运营拿到「注册成功」的信号却没拿到设备 id,
//     下游导入就会用另一个设备 id ⇒ 与本卡要解决的问题一模一样);
//   - 「账号已建好但第二段失败」⇒ 只打 warning(这次动作**本来就**是失败的,
//     原来的错误更有价值,不能被清单错误盖掉)。
func writeManifest(o options, deviceID string) error {
	if o.manifestPath == "" {
		return nil
	}
	return appendManifest(o.manifestPath, manifestRecord{
		Email:    o.email,
		DeviceID: deviceID,
	})
}
```

---

## 四、端到端链路（本卡要证明的那条）

```
regtest -register -email a@b.com -mail-file outlook.txt -mail-index 7 \
        -device-id D -manifest accounts-1.jsonl
  │
  ├─ parseFlags: -device-id 显式给了 ⇒ o.deviceIDSet = true
  ├─ run: register.Config.DeviceID = "D"
  ├─ register.Start → newClient → auth.NewClient(DeviceID: "D")
  │     ⇒ 生效的设备 id = "D"(没被自动生成顶掉)
  ├─ State.DeviceID() → client.Cfg.DeviceID = "D"
  ├─ (若给了 -password) 第二段:startPasswordSetPhase 把 cfg.DeviceID = "D" 带走
  │     ⇒ 第二段的会话用的还是 "D"
  ├─ stdout:
  │     device_id    : D
  │     access_token : …
  │     refresh_token: …
  │     id_token     : …
  └─ accounts-1.jsonl 追加: {"email":"a@b.com","device_id":"D"}
```

⇒ 运营把这三样（邮箱、token、设备 id）填进 P3-5 的导入文件 ⇒ `device_id` **原样填回** ⇒
「注册一套、生图另一套」的不一致（账本 **M144**）在流程上断掉了。

---

## 五、测试用例表（**逐条都要有**）

### Task 1 的测试（追加到 `internal/register/register_test.go`，**包名 `register`**）

> ⚠️ `internal/register/register_test.go` 是**内部测试包**（`package register`）⇒ 能读 `st.client`。
> ⚠️ `fakeServer` 已经能跑完整的注册/设密码两段流程（见 `TestStart_WithPasswordDefersPasswordToPasswordAdd`）。

| 编号 | 测试名 | 断言 |
|---|---|---|
| T1.1 | `TestDeviceIDGivenIsUsedAsIs` | `Config.DeviceID = "device-fixed-1"` ⇒ `st.DeviceID() == "device-fixed-1"`（**没被自动生成顶掉**） |
| T1.2 | `TestDeviceIDAutoGeneratedWhenEmpty` | `Config.DeviceID = ""` ⇒ `st.DeviceID()` 非空且**形如 UUID**（36 字符、含 4 个 `-`）⇒ 读的是**生效值**不是 `cfg` 里的空串 |
| T1.3 | ⚠️ `TestDeviceIDSameAcrossPasswordPhase` | ⚠️ **本卡最关键的一条**：两段式注册（`Config.Password` 非空）⇒ `Start` 拿到的 state 与 `SubmitOTP` 之后拿到的 state **`DeviceID()` 相同**（⇒ 修复前是**两个**不同的 id） |
| T1.4 | `TestDeviceIDGoesUpstream` | 假服务器收到的 `authorize` 请求的 **`device_id` 查询参数** == `st.DeviceID()` ⇒ 证明「交出去的那个」就是「真的发上去的那个」（⚠️ 需要给 `requestLog` **加**一个记录 query 的字段；是**新增**字段，不改既有 `paths`/`bodies` 的语义） |
| T1.5 | `TestDeviceIDNilState` | `var st *State` ⇒ `st.DeviceID() == ""`（不 panic） |

### Task 2 的测试（追加到 `cmd/regtest/main_test.go` + 新建 `cmd/regtest/manifest_test.go`，**包名 `main`**）

| 编号 | 测试名 | 断言 |
|---|---|---|
| T2.1 | `TestPrintTokensTextIncludesDeviceID` | 文本输出里**有** `device_id    : dev-1` 一行，且与 token 三行同在 |
| T2.2 | `TestPrintTokensJSONIncludesDeviceID` | JSON 输出里**有** `"device_id": "dev-1"`，且**顶层**仍有 `access_token` / `refresh_token` / `id_token`（⇒ 内嵌写法没改顶层字段名） |
| T2.3 | `TestPrintTokensOmitsDeviceIDWhenEmpty` | `deviceID == ""` ⇒ 文本**没有** `device_id` 行、JSON**没有** `device_id` 键 |
| T2.4 | `TestManifestAppendsJSONLWithoutTokens` | 追加两次 ⇒ 文件**两行**、每行是合法 JSON、含 `email` 与 `device_id`，且**不含** `access_token` / `refresh_token` 键 |
| T2.5 | ⚠️ `TestManifestErrorDoesNotLeakPath` | 清单路径里放一个邮箱（`alice@example.com.jsonl`）⇒ 写失败时返回的**错误文本里没有那个邮箱** |
| T2.6 | `TestParseFlagsDeviceIDExplicit` | 给了 `-device-id X` ⇒ `o.deviceIDSet == true`；**没给**（哪怕环境变量 `OPENAI_DEVICE_ID` 有值）⇒ `o.deviceIDSet == false` |
| T2.7 | `TestValidateManifestOnlyWithRegister` | `-manifest` 配 `-login` ⇒ `validate()` 报错 |
| T2.8 | `TestRunPassesDeviceIDToRegister` | `run()` 时注册入口收到的 `register.Config.DeviceID` == 命令行给的那个 |
| T2.9 | ⚠️ `TestRunIgnoresEnvDeviceIDForRegister` | 环境变量 `OPENAI_DEVICE_ID` 有值但**命令行没给** `-device-id` ⇒ 注册入口收到的 `Config.DeviceID == ""`（⇒ 每号一个） |
| T2.10 | ⚠️ `TestValidateManifestRejectedWithListProxies` | `-manifest` 配 `-list-proxies` ⇒ `validate()` **报错**（补 L13 的洞：`resolveAction()` 落到默认的 `actionRegister`，而 `run()` 里 `-list-proxies` 是**最先返回**的分支 ⇒ 只判 `resolveAction()` 会让它**静默无效**） |
| T2.11 | `TestWriteManifestWritesOneLineWithoutTokens` | `writeManifest` 路径为空 ⇒ **不建文件**；非空 ⇒ 追加**一行** `{"email":…,"device_id":…}`，且**不含** `access_token` / `refresh_token` 键（⚠️ T2.4/T2.5 测的是 `appendManifest`，**`writeManifest` 自己一条测试都没有**） |
| T2.12 | ⚠️ `TestRunOfflineEnvNeutralized` | 断言**分两半**：① 裸 `parseFlags` **确实**会继承 `OPENAI_REFRESH_TOKEN`（把动作变成 refresh）⇒ **钉住这个坑的根因**；② **`parseFlagsOffline` 之后** `opts.refreshToken == ""`、`opts.resolveAction() == actionRegister`、代理池来源全空（⇒ 测试**不会**真的打 `auth.openai.com` 换 token） |

---

## 六、变异自证（**每条都要自己跑，交不出证据等于没做**）

> ⚠️ **本表的 M1~M9 是**本卡内部编号**（与账本 `deferred-minors.md` 的全局 M 编号是两套**；
> 账本里已经有 M1~M351 了，别混淆。要引用账本条目就写「账本 M3xx」）。

| 编号 | 变异 | 会让哪条红 | 为什么会红 |
|---|---|---|---|
| **M1** | `newClient` 里不传 `DeviceID`（回到今天的行为） | T1.1、T1.4、**T1.3** | 运营指定的设备 id 被丢掉 ⇒ `auth` 自动生成另一个 ⇒ `st.DeviceID()` 不是指定的那个。⚠️ **实测还会打红 T1.3**（Task 1 实施者证据）：第二段的设备 id 正是靠 `cfg.DeviceID = s.DeviceID()` 带过去的，M1 让 `newClient` 根本收不到它 ⇒ 第二段又自己生成了一个 ⇒ 这**恰恰就是**本卡要修的那个「两段两个设备 id」缺陷本身。⇒ 比表里预测的**更红**，不是更松。 |
| **M2** | `State.DeviceID()` 改成读 `s.cfg.DeviceID` | T1.2、**T1.3** | `cfg.DeviceID` 留空时返回**空串** ⇒ 读不到自动生成的那个。⚠️ **实测还会打红 T1.3**：T1.3 里带一条「第一段的设备 id 必须非空」的守卫 —— 读空的 cfg 时它也是空 ⇒ 顺带红。这是**更严**而不是更松（多带这条守卫才能防止「两个都是空串也算同一个」的假通过）。 |
| **M3** | `startPasswordSetPhase` 里不带走 `cfg.DeviceID` | T1.3 | 第二段另起会话 ⇒ **自己生成一个新设备 id** ⇒ 两段的 `DeviceID()` 不一样 |
| **M4** | `State.DeviceID()` 恒返回 `""` | T1.1~T1.4 | 交出去的是空串 ⇒ 运营拿不到设备 id |
| **M5** | `run` 里**无条件**把 `o.deviceID` 传进 `register.Config` | T2.9 | 环境变量里的那个也会被传进去 ⇒ 批量注册所有账号**共用一个设备 id** |
| **M6** | `printTokens` / `printTokensTo` 都不打印 device id（文本与 JSON 都不打） | T2.1、T2.2 | 输出里没有设备 id ⇒ 运营拿不到 |
| **M7** | 清单记录里塞进 `access_token` | T2.4 | 清单里出现了凭据 ⇒ 违反卡片的「坑」与工具的既有立场 |
| **M8** | 清单用**覆盖**模式（`O_TRUNC`）而不是追加 | T2.4 | 第二次追加把第一次冲掉 ⇒ 只剩一行 |
| **M9** | 清单的错误文本里带上**路径** | T2.5 | 路径里那个邮箱进了错误文本 ⇒ 违反「错误信息里不回显凭据」 |

⚠️ **M7 / M8 / M9 要临时改 `cmd/regtest/manifest.go`** —— 那是本卡自己新建的文件 ⇒ 改完**立刻**用 pristine 副本 `cp` 回去 + `md5sum` 校验，**不许留在提交里**。
⚠️ **M5 要临时改 `cmd/regtest/main.go`** ⇒ 同上。
⚠️ **变异脚本必须打印「锚点命中次数」，命中数 ≠ 1 就中止**（账本 M234）——
否则「改的是哪一行」没人说得清，红得莫名其妙。

---

## 七、交给下游的义务（本卡只拍板，落地在别的卡）

1. **P4-1（网关）**：导入时 `device_id` 用**清单里那个** ⇒ P3-5 的 L6（「记录里给了 `device_id` 就用它」）现在在**流程上**落得了地 ⇒ 网关侧不用改，但**导入文件里这个字段从此不能空**。
2. **P2-9（指纹模板）**：⚠️ **模板 id 的绑定归 P2-9**，本卡**只**交设备 id ⇒ 清单格式里 `fingerprint_id` 已用 `omitempty` **预留**（L15）⇒ P2-9 填它即可，**不用改格式**。
3. ⚠️ **登录动作的设备 id 不是账号注册时的那个** ⇒ 本卡**不打印**它、也**不写**进清单（L6）⇒ 别让「登录一次」把导入文件里的 `device_id` 改掉。
4. ⚠️ **`-device-id` 只在命令行显式给了才进注册链路**（L5）⇒ 批量注册时**不要**复用同一个值；`OPENAI_DEVICE_ID` 只服务 `-image`。
5. ⚠️ **清单文件用 `accounts*.jsonl` 命名**（已在 `.gitignore` 里）⇒ 改了名字就可能被误提交 ⇒ 清单里有账号邮箱。
6. ⚠️ **清单里没有 token** ⇒ 它**不能**直接喂给 `pool.Importer`（缺 `access_token` / `refresh_token`）⇒ 运营仍要把 token 一起填进导入文件；本卡解决的是「`device_id` 不用手填」这一项。

---

## 八、Task 划分

### Task 1: 设备 id 的贯通与生效值出口（`internal/register`）

**Files:**
- Modify: `internal/register/register.go`（`Config` 加 `DeviceID`；`newClient` 传下去；`State.DeviceID()`；`startPasswordSetPhase` 带走）
- Modify: `internal/register/register_test.go`（**追加** T1.1~T1.5；`requestLog` **加**一个记录 query 的字段）

**Interfaces:**
- Consumes: `auth.Client.Cfg`（已导出，P3-1 起就有）、`auth.Config.DeviceID`（已存在）。
- Produces: `register.Config.DeviceID string`、`register.State.DeviceID() string`。

**Notes:**
- ⚠️ **不要**给 `State` 加新的 `deviceID` 字段 —— `client` 本来就跟着 State 走 ⇒ 从 `client.Cfg` 读是单一来源。
- ⚠️ `startPasswordSetPhase` 之外**没有别的**地方会另起客户端（`ContinuePasswordless` 复用 `st.client`）。
- ⚠️ T1.4 要给 `requestLog` **新增**字段（记 query），**不要**改既有 `paths` / `bodies` 的语义 ⇒ 既有用例全不受影响。

- [ ] **Step 1: 写失败的测试**（T1.1~T1.5 追加到 `internal/register/register_test.go`）
- [ ] **Step 2: 跑测试确认失败**：`go test ./internal/register/ -count=1` ⇒ 期望 FAIL（`Config.DeviceID` 还不存在 / `State.DeviceID` 还没有）
- [ ] **Step 3: 实施**（照抄 §3.1 的四段）
- [ ] **Step 4: 跑测试确认通过**：`go test ./internal/register/ -count=1` ⇒ 期望 PASS
- [ ] **Step 5: 跑变异 M1~M4** ⇒ 每条都要**红**，且红因与 §六 表里写的一致；跑完**还原**（pristine 副本 + `cp` 回去 + `md5sum` 校验）
- [ ] **Step 6: 全仓自检**：`go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿；`git show :internal/register/register.go | gofmt -d` 为空
- [ ] **Step 7: 提交**（显式路径）：
  ```bash
  git add internal/register/register.go internal/register/register_test.go
  git commit -m "feat(register): 设备 id 贯通与生效值出口 —— 注册那一次的设备 id 拿得到

  Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

**任务结果（完成的定义）**：
- 指定的设备 id **真的**被用上（没被自动生成顶掉）；
- ⚠️ **两段式注册全程同一个设备 id**；
- 生效的设备 id **读得到**，且**就是发到上游的那一个**；
- 本任务自己的 5 条测试全绿 + 4 条变异全红。

---

### Task 2: 输出与落盘清单（`cmd/regtest`）

**Files:**
- Modify: `cmd/regtest/main.go`（`options` 加两个字段；`-manifest` 旗标；`fs.Visit` 记 `device-id`；`validate` 拒非法组合；`run` 传 `DeviceID`；`printTokens`/`printTokensTo` 加 `deviceID` 参数并改全部调用点；注册成功与「账号已建好但第二段失败」两条分支写清单）
- Modify: `cmd/regtest/main_test.go`（**追加** T2.1~T2.3、T2.6~T2.9）
- Create: `cmd/regtest/manifest.go`（`manifestRecord` / `appendManifest` / `manifestError` / `writeManifest`）
- Create: `cmd/regtest/manifest_test.go`（T2.4、T2.5）
- Modify: `.gitignore`（加 `/accounts*.jsonl`）

**Interfaces:**
- Consumes: Task 1 的 `register.Config.DeviceID` 与 `register.State.DeviceID()`。
- Produces: `regtest` 的 `-manifest <path>` 旗标；`-device-id` 在注册链路里生效。

**Notes:**
- ⚠️ **旗标名不许叫 `-out`** —— 那是图片输出目录（P2-6 定的），复用会静默改变既有旗标的含义。
- ⚠️ **文本输出的字段名对齐到 13 字符**（`device_id    : `，4 个空格）。
- ⚠️ **JSON 用内嵌写法** ⇒ 顶层字段名不变（L8）。
- ⚠️ **清单的错误不许带路径**（L12）⇒ 用 `manifestError` 剥掉 `*fs.PathError` 的路径。
- ⚠️ **只有注册动作打印/写清单**（L6）⇒ 登录、刷新、巡检、设密码一律传 `""`。
- ⚠️ **`-manifest` 配非注册动作要报错**（L13），不是静默忽略。
- ⚠️ **`-list-proxies` 要单独拒** —— 它落到 `resolveAction()` 的默认分支（`actionRegister`），
  但 `run()` 里它是**最先返回**的分支 ⇒ 只判 `resolveAction()` 会让它**静默无效**（账本 **M365**）。
- ⚠️ **测试不许让 `parseFlags` 继承环境变量。** `parseFlags` 把 `OPENAI_REFRESH_TOKEN`
  当 `-refresh-token` 的默认值 ⇒ `run()` 一看到 refreshToken 非空就走 refresh 分支，
  **真的**拿它去 `auth.openai.com` 换 token（服务端会**轮换并作废**旧 token）
  ⇒ 在运营机器上跑一次 `go test ./...` 就可能把人家的号搞掉；
  同理 `OPENAI_PROXY_FILE` / `OPENAI_PROXY_API` 会让 `resolveProxy` 去**探活**出口 IP。
  ⇒ 测试要么手搓 `options{...}` 字面量（既有测试就是这么干的），
  要么先把相关环境变量清掉（`t.Setenv(..., "")`）。

- [ ] **Step 1: 写失败的测试**（T2.1~T2.9）
- [ ] **Step 2: 跑测试确认失败**：`go test ./cmd/regtest/ -count=1` ⇒ 期望 FAIL
- [ ] **Step 3: 实施 `manifest.go`**（照抄 §3.2 的 (f)）
- [ ] **Step 4: 实施 `main.go` 的改动**（照抄 §3.2 的 (a)~(e) 与 §3.3）
- [ ] **Step 5: 改 `.gitignore`**
- [ ] **Step 6: 跑测试确认通过**：`go test ./cmd/... -count=1` ⇒ 期望 PASS
- [ ] **Step 7: 跑变异 M5~M9** ⇒ 每条都要**红**，且红因与 §六 表里写的一致；跑完**还原**（pristine 副本 + `cp` 回去 + `md5sum` 校验）
- [ ] **Step 8: 全仓自检**：`go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿；`git show :cmd/regtest/manifest.go | gofmt -d` 与 `git show :cmd/regtest/main.go | gofmt -d` 均为空
- [ ] **Step 9: 提交**（显式路径）：
  ```bash
  git add cmd/regtest/main.go cmd/regtest/main_test.go cmd/regtest/manifest.go cmd/regtest/manifest_test.go .gitignore
  git commit -m "feat(regtest): 注册结果落盘清单 —— device_id 交出去,导入文件不用手填

  Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

**任务结果（完成的定义）**：
- 注册成功后 **stdout 上就有**这次注册真正用的设备 id；
- ⚠️ **两段式注册也是同一个**；
- 可选的清单文件里每行一个账号的邮箱与设备 id，**不含 token**；
- ⚠️ **错误文本里没有路径、没有邮箱**；
- 本任务自己的 9 条测试全绿 + 5 条变异全红。

---

## 明确**不做**的事（本卡范围外）

- **不做指纹模板 id 的绑定** —— 归 **P2-9**（本卡只预留字段）。
- **不做导入动作本身** —— `internal/pool` 的导入器不动；本卡只把 `device_id` 交出去。
- **不改 `internal/auth`** —— `Client.Cfg` 已经导出、里面就是生效值。
- **不打印登录动作的设备 id**（L6）—— 它不是账号注册时的那个。
- **不处理「登录时该复用账号原来的设备 id」** —— 那是「注册一套、登录另一套」的问题，**另开一卡**（本卡只解决「注册那一次」）。
- **不改 `internal/pool` 的导入器与 `ImportRecord`**。
- **不碰真实账号、不注册、不发真实请求。**
- **不做短信验证码。**
