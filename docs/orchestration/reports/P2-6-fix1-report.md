# P2-6 修复轮 1 · 实现报告 —— 落盘路径、token 交出、出口守卫

- 卡片:`docs/orchestration/tasks/P2-6.md`
- 修复 brief:`.superpowers/sdd/2026-12-01-p2-imgapi-and-fingerprint-templates/p2-6-fix1-brief.md`
- 分支:`feature+p2-imgapi-fingerprint-templates`(worktree 隔离分支)
- 状态:**DONE_WITH_CONCERNS**
- 日期:2026-12-01
- 上一轮报告:`docs/orchestration/reports/P2-6-report.md`

---

## 0. 一句话总结

4 条 Important + 1 条协调方追加 + 3 条搭车 Minor 全部修完,并做了 **3 处变异自证**
(F1 路径逃逸、F2 JSON 输出、M3 的 0 张图)——每一处都确认**变红**、还原后**变绿**。
新增一条**全离线端到端测试**:两个 `httptest` 假服务器(auth 域 + chatgpt 域),
把「换 token → 额度 → 生图 → 落盘」整条链跑通 —— 这是本卡最险的那条路径,
以前在真实域名上没法测。

**真实网络端到端没跑**(消耗额度、要真凭据)—— 留给人,命令见 §6。

---

## 1. F1~F6 逐条对照

### F1（Important）· 上游文件名直接拼进落盘路径 ⇒ 目录穿越 + 写盘失败

**改法**:`cmd/regtest/image.go:115` 新增 `writeImageFiles(outDir string, imgs []imgapi.Image) ([]string, error)`,
`runImage`(`image.go:140`)改成调它。

| 卡片要求 | 落地 |
|---|---|
| 抽可测函数 | `writeImageFiles`,纯函数、无网络,测试直接调 |
| 文件名只取 base | `image.go:121`:`name := filepath.Base(strings.TrimSpace(img.Filename))` |
| Base 之后是 `""` / `"."` / `".."` ⇒ 回退兜底名 | `image.go:123-125`:`fmt.Sprintf("image_%d.png", i+1)` |
| 建目录建到最终路径那一层 | `image.go:128`:`os.MkdirAll(filepath.Dir(path), 0o700)` |
| 4 条测试 | 见 §3 的清单(实到 6 条) |

上一轮我加的 `os.MkdirAll(o.outDir, 0o700)` **删掉了** —— 它救不了「带子目录的名字」
那一类(只建了 outDir 这一层),而且 `filepath.Dir(path)` 那条本来就覆盖了它。

### F2（Important）· 自造的 refresh_token 输出绕过 `emitTokens`

**改法**:

| 卡片要求 | 落地 |
|---|---|
| 抽 `emitRefreshedTokens(o options, resp *auth.RefreshResponse) error` | `cmd/regtest/image.go:98` |
| 内部用 `emitTokens(o, &resp.TokenResponse)`,不自己拼 `fmt.Printf` | `image.go:102` |
| `resp.RefreshToken == ""` ⇒ **什么都不打** | `image.go:99`:`if resp == nil \|\| resp.RefreshToken == "" { return nil }` |
| `resolveImageAccessToken` 里换成调用它 | `image.go:82-84` |
| 图片路径行走 `progress(o, ...)` | `image.go:196-208`(信息行与路径行都改了) |

**「把轮换后的 token 交出去」这个行为原样保留**,只是机制换了 ——
现在 `-json` 下 stdout 是**合法 JSON**(`emitTokens` 的 JSON 分支),
非 `-json` 下 stdout 是 access/refresh/id 三行,与 `refreshTokens` 的输出完全一致。

### F3（Important）· `-image` 在代理池模式下拿到的是轮转出口

**改法**:三条都在 `cmd/regtest/main.go` 的 `validate()` 里。

| 卡片要求 | 落地 |
|---|---|
| `-image` 拒绝 `-proxy-file`/`-proxy-api` | `main.go:266-269` |
| `-image` + `-proxy-sticky` 必须有身份 | `main.go:273-275` |
| `-image` 给了 `-email` 时在 `runImage` 开头打 notice | `cmd/regtest/image.go:142-145` |

### F4（Important）· `-fingerprint-id` 的静默默认值 1

**改法**:

- `cmd/regtest/main.go:435`:flag 默认值 `"1"` → `""`,flag 说明改成「`-image` 时必填(指纹按账号绑定)」。
- `cmd/regtest/main.go:257-260`:`validate()` 里与 `-device-id` 同级校验。

### F5（协调方追加）· 补上离线注入点

| 卡片要求 | 落地 |
|---|---|
| `imgapi.Config` 加 `BaseURL`(空=默认) | `internal/imgapi/imgapi.go:64-65`(字段)+ `:113-116`(取值)+ `:136`(传进 Client) |
| `auth.Config` 加同款字段(空=`Base`) | `internal/auth/auth.go:82-83` + `:134-137` + `:174` |
| `cmd/regtest` 加两个**只在测试里用**的字段、**不加 flag** | `cmd/regtest/main.go:230-235`(`authBaseURL` / `imgBaseURL`) |
| `runImage` 把它们传下去 | `image.go:68`(`auth.Config.BaseURL`)、`image.go:170`(`cfg.BaseURL = o.imgBaseURL`) |
| 一条端到端离线测试(两个假服务器) | `cmd/regtest/image_test.go` 的 `TestRunImage_EndToEndOffline` + 辅助 `imageTestEnv` |

`internal/auth/refresh.go` **没动** —— 它本来就用 `c.BaseURL` 拼 URL。

### F6（搭车 Minor）· 三条小修

| # | 落地 |
|---|---|
| **M1** 删掉没用的 `ctx` 形参 | `image.go:56`:`func resolveImageAccessToken(o options, proxyURL string) (string, error)`;注释里说明了「这一跳没有取消能力,别加一个假的 ctx」(`image.go:52-55`) |
| **M2** 形参 `proxy` → `proxyURL` | `image.go:22`:`buildImageConfig(fingerprintID, deviceID, accessToken, proxyURL string)` |
| **M3** 0 张图返回错误 | `image.go:191-193`:`if len(res.Images) == 0 { return errors.New("上游没有返回任何图片") }` |

### 没做的:M7

`.gitignore` 的 `/cmd/imgprobe/` 规则上一轮已按卡片删掉。将来重建探针目录会被误提交 ——
**按 brief 的裁定接受这个取舍,进账本,不改**。

---

## 2. 改动的文件

| 文件 | 动作 | 规模 |
|---|---|---|
| `cmd/regtest/image.go` | 改 | `writeImageFiles` / `emitRefreshedTokens` 新增,`runImage` 与 `resolveImageAccessToken` 重写 |
| `cmd/regtest/image_test.go` | 改 | 22 个测试(13 新增)+ 2 个辅助(`captureStdout` / `imageTestEnv`) |
| `cmd/regtest/main.go` | 改 | `options` 加 2 个字段、`-fingerprint-id` 默认值、`validate()` 加 3 条规则 |
| `internal/imgapi/imgapi.go` | 改 | `Config.BaseURL` 字段 + 3 行(只做加法) |
| `internal/auth/auth.go` | 改 | `Config.BaseURL` 字段 + 3 行(只做加法) |

```
$ git show --stat 4d8154d | tail -4
 internal/auth/auth.go     | 9 ++++++++-
 internal/imgapi/imgapi.go | 9 ++++++++-
 2 files changed, 16 insertions(+), 2 deletions(-)
$ git show --stat 06731f1 | tail -5
 cmd/regtest/image.go      | 125 ++++++++++++++----
 cmd/regtest/image_test.go | 409 ++++++++++++++++++++++++++++++++++++++++++++++-
 cmd/regtest/main.go       |  32 +++-
 3 files changed, 527 insertions(+), 39 deletions(-)
```

`internal/imgapi` 与 `internal/auth` **只加了字段与一行默认值**,没顺手重构任何东西。

---

## 3. 测试证据

### 3.1 完工前全量检查(提交前最后跑的一次)

```
$ go build ./...
BUILD_OK
$ go vet ./...
VET_OK
$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.376s
ok  	gptrgtry/internal/auth	0.226s
ok  	gptrgtry/internal/browserfp	0.557s
ok  	gptrgtry/internal/fingerprint	0.565s
ok  	gptrgtry/internal/httpclient	0.779s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.375s
ok  	gptrgtry/internal/mailbox	1.671s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.514s
ok  	gptrgtry/internal/prooftoken	0.766s
ok  	gptrgtry/internal/proxy	0.215s
ok  	gptrgtry/internal/register	0.292s
ok  	gptrgtry/internal/sentinel	0.341s
ok  	gptrgtry/internal/so	0.558s
ok  	gptrgtry/internal/totp	0.557s
ok  	gptrgtry/internal/turnstile	0.961s
ok  	gptrgtry/internal/util	0.668s
```

**全绿。** 本轮新增的测试全是离线的:假服务器是 `net/http/httptest` 起在 `127.0.0.1` 上,
**没有一条测试访问 `chatgpt.com` / `auth.openai.com` 或任何真实域名**。

格式检查(`core.autocrlf=true`,工作区 CRLF ⇒ `gofmt -d` 直接跑会满屏行尾噪声,
按规矩从 LF 副本看):`cmd/regtest/image.go` / `image_test.go` / `main.go` 三个文件
`gofmt -d` **均无输出**。全程没跑过 `gofmt -w`,也没对全仓库跑。

### 3.2 测试名清单

**新增(13 个)**:

| 测试 | 对应 |
|---|---|
| `TestValidate_ImageNeedsFingerprintID` | F4 |
| `TestValidate_ImageWithFingerprintID` | F4 |
| `TestValidate_ImageRejectsProxyPool` | F3(池子模式,含 `-proxy-file` 与 `-proxy-api` 两种) |
| `TestValidate_ImageStickyNeedsIdentity` | F3(粘性网关无身份) |
| `TestValidate_ImageStickyWithIdentity` | F3(有 `-proxy-account` 或有 `-email` 都不报错) |
| `TestWriteImageFiles_TraversalStaysInOutDir` | F1(`../../evil.png`) |
| `TestWriteImageFiles_SubDirFilenameDoesNotFail` | F1(`sub/evil.png` 不报错) |
| `TestWriteImageFiles_AbsolutePathStaysInOutDir` | F1(`/etc/passwd`) |
| `TestWriteImageFiles_EmptyNameFallsBack` | F1(空名 → `image_1.png`) |
| `TestWriteImageFiles_CreatesOutDir` | F1(outDir 不存在时建出来) |
| `TestWriteImageFiles_RejectsEmptyOutDir` | F1(空 outDir 报错,不写到当前目录) |
| `TestEmitRefreshedTokens_JSON` | F2(`-json` ⇒ stdout 是合法 JSON 且含新 rt) |
| `TestEmitRefreshedTokens_Text` | F2(非 `-json` ⇒ stdout 含新 rt) |
| `TestEmitRefreshedTokens_EmptyRefreshTokenPrintsNothing` | F2(服务端没轮换 ⇒ stdout 为空) |
| `TestRunImage_EndToEndOffline` | F5 + F1(全链路离线端到端) |
| `TestRunImage_NoImagesIsError` | M3 |

**改动(4 个)**:上一轮的 `TestValidate_ImageNeedsNoEmail` / `TestValidate_ImageNeedsDeviceID` /
`TestValidate_ImageAndWatchMutuallyExclusive` / `TestValidate_ImageAndLoginMutuallyExclusive`
各加了一个 `fingerprintID: "1"` —— **F4 让 `-fingerprint-id` 变成必填**,
不加的话它们会因为「缺 fingerprint-id」而报错,测的就不是原来那条规则了。

**辅助(2 个)**:`captureStdout`(把 `os.Stdout` 换成管道)、`imageTestEnv`(起两个假服务器)。

### 3.3 变异自证(3 处)

每一处都是「改坏 → 确认变红 → 还原 → 确认变绿」。临时改法与备份文件都在仓库外(`/tmp`),
**跑完已删**(`rm -f /tmp/image.go.bak /tmp/f*.go`),仓库里 `grep -rn MUTATION` 无输出。

**变异 1 —— F1:去掉 `filepath.Base`**

```go
-		name := filepath.Base(strings.TrimSpace(img.Filename))
+		name := strings.TrimSpace(img.Filename) // MUTATION-F1
```

```
--- FAIL: TestWriteImageFiles_TraversalStaysInOutDir (0.00s)
    image_test.go:173: 路径 "...\TestWriteImageFiles_TraversalStaysInOutDir1736535588\evil.png" 跑出 outDir "...\001\out" 了
--- FAIL: TestWriteImageFiles_SubDirFilenameDoesNotFail (0.00s)
    image_test.go:197: 路径 "...\001\out\sub\evil.png" 不在 outDir "...\001\out" 的直接下一层
--- FAIL: TestWriteImageFiles_AbsolutePathStaysInOutDir (0.00s)
    image_test.go:216: 路径 "...\001\out\etc\passwd" 不在 outDir "...\001\out" 的直接下一层
--- FAIL: TestRunImage_EndToEndOffline (0.01s)
    image_test.go:404: 读图片: open ...\001\out\evil.png: The system cannot find the path specified.
FAIL	gptrgtry/cmd/regtest	0.252s
```

**变异 2 —— F2:退回自造的 `fmt.Printf`(无视 `-json`)**

```go
-	return emitTokens(o, &resp.TokenResponse)
+	fmt.Printf("refresh_token: %s\n", resp.RefreshToken) // MUTATION-F2
+	return nil
```

```
--- FAIL: TestEmitRefreshedTokens_JSON (0.00s)
    image_test.go:268: stdout 不是合法 JSON: invalid character 'r' looking for beginning of value ("refresh_token: RT-NEW\n")
FAIL	gptrgtry/cmd/regtest	0.247s
```

> 报出来的正是评审者看到的那个错(`invalid character 'r'`)—— 变异确实复现了原问题。

**变异 3 —— M3:去掉 0 张图的检查**

```
--- FAIL: TestRunImage_NoImagesIsError (0.01s)
    image_test.go:459: 上游出 0 张图应该报错,却成功退出了
FAIL	gptrgtry/cmd/regtest	0.223s
```

还原后:`ok  	gptrgtry/cmd/regtest	0.390s`(绿)。

---

## 4. 顾虑(concerns)

1. **`-fingerprint-id` 改成必填,是个**破坏性**的 CLI 变更** —— 上一轮的命令示例里没给
   `-fingerprint-id`(靠默认值 1)现在会报错。卡片 Step 7 的命令**本来就带 `-fingerprint-id 1`**,
   所以人工验收那条命令不受影响;但上一轮报告里给过人的、不带这个 flag 的命令会失效。
   ⇒ 需要在卡片更新时同步(卡片由协调方管,我没动)。
2. **F3 让 `-image` 在池子模式下直接不可用** —— 这是有意为之(池子的出口不与账号绑定),
   但意味着**批量生图暂时没有可用路径**:`-image` 现在只支持「显式 `-proxy`」或
   「`-proxy-sticky` + 身份」两种单号用法。账号→出口的映射是 P3 的活。
   如果 P3 之前就想要批量生图,需要协调方另给一条路(比如给号池加一个「按账号查出口」的查询)。
3. **F2 的 `-json` 语义要人确认**:`-image -json` 时 stdout 是**token 的 JSON**,
   而图片路径进了 stderr。也就是说 `-json` 下 stdout 里**没有**图片信息 ——
   这是 brief 明确要的(stdout 只剩 JSON),但用起来跟别的动作不太一样:
   `regtest -json` 的 stdout 是 token JSON,`-image -json` 的 stdout 也是 token JSON,一致。
4. **`writeImageFiles` 里 `filepath.Base` 之后仍可能拿到 Windows 保留名**
   (`CON`、`NUL`、`aux` 等)—— 那种文件名在 Windows 上写不了,会报「写 …: 系统找不到文件」,
   而图已经生成、额度已经花掉。这属于**上游给名**的极端情况,没做处理(要不要处理留给协调方)。
5. **本次没跑 `-race`** —— 这台机器没有 gcc(`cgo: C compiler "gcc" not found`),
   竞态检测器跑不起来。测试里共享的 `seen` 切片是用 `sync.Mutex` 包的,
   但**没有经过竞态检测器验证**。
6. **`internal/imgapi` 与 `internal/auth` 只加了字段,没加它们自己的单测** ——
   `Config.BaseURL` 的生效由 `cmd/regtest` 的端到端测试间接证明(假服务器确实被访问到了),
   但那两个包本身没有「BaseURL 生效」的直白断言。brief 的 `git add` 清单里也只有
   `internal/imgapi/imgapi.go` 与 `internal/auth/auth.go`(不含它们的 `_test.go`),
   所以我按 brief 走,没动那两个包的测试文件。
7. **卡片有 3 处漏洞** —— brief 说「本轮修完要由协调方更新(你不用改卡片)」,
   我没动 `docs/orchestration/tasks/P2-6.md`。那 3 处大概是:
   ①`-fingerprint-id` 默认值;②`-image` 不许用代理池;③文件名落盘路径。
   协调方更新卡片时可以直接引用本报告 §1。
8. **M7 接受取舍** —— 将来重建 `cmd/imgprobe/` 会被误提交(规则已删)。
   按 brief 的裁定记账本,不改。

---

## 5. 提交清单

| # | sha | 说明 |
|---|---|---|
| 1 | `4d8154d` | `feat(imgapi,auth): Config 加 BaseURL 注入点(空=默认域名)` —— F5 的两个注入点(先落,方便后面写测试) |
| 2 | `06731f1` | `fix(regtest): -image 动作的落盘路径、token 交出与出口守卫` —— F1/F2/F3/F4/F6 + 全部测试 |
| 3 | (本提交) | `docs(orchestration): P2-6 修复轮 1 报告` —— 本报告 |

两个代码提交都用**显式路径** `git add`(没用 `git add -A` / `git add .`),
提交信息末尾都带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`。

---

## 6. 真实网络端到端:**没跑**,留给人

⚠️ 这一步消耗账号的一次生图额度,而且需要真实凭据 —— **实施者不执行**。
本轮的命令行有变化(F4:`-fingerprint-id` 必填;F3:不能用代理池),请用下面这条:

```bash
# 用 refresh token 换 token 并跑一次
go run ./cmd/regtest -image \
  -refresh-token "$OPENAI_REFRESH_TOKEN" \
  -device-id "$OPENAI_DEVICE_ID" \
  -fingerprint-id 1 \
  -proxy http://127.0.0.1:7890 \
  -prompt "a red apple on a wooden table" \
  -out ./out
```

预期:

- stderr:代理信息、`notice: 生图额度 remaining=… reset_at=…`、`notice: conversation=… 图片数=1`;
- stdout:`access_token : …` / `refresh_token: …` / `id_token : …`(轮换后的那组)与图片路径 `./out/xxx.png`;
- `./out/` 下有一张 PNG。

**人工确认图片内容与提示词相符**才算通过。

> ⚠️ 这次 refresh 会**作废** `$OPENAI_REFRESH_TOKEN` 里那个旧值。
> 新的 refresh_token 在 stdout 里 —— 请立刻把它存回你的号池/环境变量。
> (F2 修好之后 stdout 是 access/refresh/id 三行,`-json` 下是一段合法 JSON。)
