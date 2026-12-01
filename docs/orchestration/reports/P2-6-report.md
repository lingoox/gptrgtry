# P2-6 · 实现报告 —— `-image` 动作(纯协议生图的 CLI 入口)

- 卡片:`docs/orchestration/tasks/P2-6.md`
- 分支:`feature+p2-imgapi-fingerprint-templates`(worktree 隔离分支)
- 状态:**DONE_WITH_CONCERNS**
- 日期:2026-12-01
- 代码提交:见本报告末尾「提交清单」

---

## 0. 一句话总结

给 `cmd/regtest` 加了 `-image` 动作:用 refresh token 换 access token(**不重新登录**),
按指纹模板 + device id 组出 `imgapi.Config`,跑一次生图并把图片落盘。
新增 `cmd/regtest/image.go` + `cmd/regtest/image_test.go`,
`cmd/regtest/main.go` 挂 flag / 动作 / 互斥校验,
`.gitignore` 里删掉 `/cmd/imgprobe/` 规则(连同它上面那行注释)。

**代理只解析一次**:`runImage` 调一次 `resolveProxy(ctx, o, false)`,
把 `chosen.URL` 同时交给 `resolveImageAccessToken`(换 token)与
`buildImageConfig`(生图)—— 换 token 走 A 出口、生图走 B 出口会让上游看到两个出口 IP,
而「账号的指纹/出口绑定」是本项目的核心假设。

---

## 1. 交付物:改了哪些文件

| 文件 | 动作 | 改了什么 |
|---|---|---|
| `cmd/regtest/image.go` | 新建 | `buildImageConfig` / `resolveImageAccessToken` / `runImage` 三个函数(卡片 Step 3 代码块) |
| `cmd/regtest/image_test.go` | 新建 | 卡片 Step 1 的三个测试 + 三个补的互斥/必填测试 |
| `cmd/regtest/main.go` | 改 | ①`options` 加 6 个字段 ②`actionImage` 常量 ③`resolveAction()` 里 `doImage` 排最前 ④`validate()` 豁免邮箱 + 三处互斥 ⑤`parseFlags()` 加 6 个 flag ⑥`run()` 早期派发 `actionImage` ⑦包注释补一行用法 |
| `.gitignore` | 改 | 删掉第 15~16 行(注释「# 临时验证探针：用完即删，但别误提交」+ 规则 `/cmd/imgprobe/`),整段删除不留空行 |

### 1.1 `cmd/regtest/image.go`(新建)

按卡片 Step 3 的代码块**逐字**落地,只做了两处必要的增补(见 §4 偏差 1 与偏差 2):

- `buildImageConfig(fingerprintID, deviceID, accessToken, proxy string) (imgapi.Config, error)`
  —— 四个入参校验齐全:模板 id 必须是数字、模板必须存在、device id 不能空、token 不能空。
  返回的 `imgapi.Config` 里 `Fingerprint` 取 `*tpl`(`browserfp.TemplateByID` 返回**指针**)。
- `resolveImageAccessToken(ctx context.Context, o options, proxyURL string) (string, error)`
  —— 有 `-image-token` 就用它;没有就用 `-refresh-token` 换(**不重新登录**)。
  `proxyURL` 由调用方传入,保证换 token 与生图同一个出口。
- `runImage(ctx context.Context, o options) error`
  —— `resolveProxy(ctx, o, false)` **只调一次**(`fresh=false`:生图不是建号,
  不该要求「出口 IP 没用过」,否则池子用完就起不来);
  额度查询失败只打 notice 不阻断生图;`-out` 留空只打印图片信息,给了就落盘。

### 1.2 `cmd/regtest/main.go`(改)

六个接线点全部按协调方注记落地(注记里的签名逐个对照过当前源码,全部吻合):

| 接线点 | 位置(改后) | 落地内容 |
|---|---|---|
| ① `options` 字段 | `main.go:221-229` | `doImage` / `imageToken` / `fingerprintID` / `deviceID` / `prompt` / `outDir` |
| ② `actionImage` 常量 | `main.go:61-62` | 追加在 `actionSetPassword` 之后 |
| ③ `resolveAction()` | `main.go:293-297` | `if o.doImage { return actionImage }` —— **排在 `doLogin` / `refreshToken` / `doSetPassword` 之前** |
| ④ `validate()` | `main.go:232-241`、`main.go:279-285` | 邮箱豁免加 `&& !o.doImage`;`-image` 与 `-login/-register/-set-password` 互斥;`-image` 必须给 `-device-id`;`-watch` 互斥组加 `-image` |
| ⑤ `parseFlags()` | `main.go:403-408` | `-image` / `-image-token` / `-fingerprint-id` / `-device-id` / `-prompt` / `-out` |
| ⑥ `run()` 派发 | `main.go:456-462` | 在 `-list-proxies` 之后、`actionRefresh` 分支之前 —— 生图不需要邮箱清单/取码/代理池,走到下面那段会先撞上邮箱检查 |

### 1.3 `.gitignore`(改)

```diff
 *.secret
 
-# 临时验证探针：用完即删，但别误提交
-/cmd/imgprobe/
-
 # 代理池：里面是 http://user:pass@host:port 这种带账号密码的地址
```

验收:`! grep -n "imgprobe" .gitignore` → 通过(worktree 里本来就**没有** `cmd/imgprobe/`,
那个目录被 gitignore 挡着、协调方已在主仓库删掉,所以 `test ! -d cmd/imgprobe` 是恒真的假通过,
本报告不拿它当证据)。

---

## 2. 测试证据

### 2.1 红 → 绿

**红**(Step 2,只写测试没写实现):

```
$ go test ./cmd/regtest/ -run "TestBuildImageConfig|TestResolveAction_ImageWins|TestValidate_Image" -v
# gptrgtry/cmd/regtest [gptrgtry/cmd/regtest.test]
cmd\regtest\image_test.go:7:15: undefined: buildImageConfig
cmd\regtest\image_test.go:27:15: unknown field doImage in struct literal of type options
cmd\regtest\image_test.go:28:38: undefined: actionImage
cmd\regtest\image_test.go:35:30: unknown field deviceID in struct literal of type options
FAIL	gptrgtry/cmd/regtest [build failed]
```

**绿**(Step 5):

```
$ go test ./cmd/regtest/ -run "TestBuildImageConfig|TestResolveAction_ImageWins|TestValidate_Image" -v
=== RUN   TestBuildImageConfig
--- PASS: TestBuildImageConfig (0.00s)
=== RUN   TestResolveAction_ImageWins
--- PASS: TestResolveAction_ImageWins (0.00s)
=== RUN   TestValidate_ImageNeedsNoEmail
--- PASS: TestValidate_ImageNeedsNoEmail (0.00s)
=== RUN   TestValidate_ImageNeedsDeviceID
--- PASS: TestValidate_ImageNeedsDeviceID (0.00s)
=== RUN   TestValidate_ImageAndWatchMutuallyExclusive
--- PASS: TestValidate_ImageAndWatchMutuallyExclusive (0.00s)
=== RUN   TestValidate_ImageAndLoginMutuallyExclusive
--- PASS: TestValidate_ImageAndLoginMutuallyExclusive (0.00s)
PASS
ok  	gptrgtry/cmd/regtest	0.241s
```

### 2.2 完工前全量检查(最后一次提交前跑)

```
$ go build ./...
BUILD OK
$ go vet ./...
VET OK
$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.361s
ok  	gptrgtry/internal/auth	0.214s
ok  	gptrgtry/internal/browserfp	0.557s
ok  	gptrgtry/internal/fingerprint	0.565s
ok  	gptrgtry/internal/httpclient	0.694s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.389s
ok  	gptrgtry/internal/mailbox	1.517s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.552s
ok  	gptrgtry/internal/prooftoken	0.795s
ok  	gptrgtry/internal/proxy	0.230s
ok  	gptrgtry/internal/register	0.314s
ok  	gptrgtry/internal/sentinel	0.374s
ok  	gptrgtry/internal/so	0.619s
ok  	gptrgtry/internal/totp	0.557s
ok  	gptrgtry/internal/turnstile	0.838s
ok  	gptrgtry/internal/util	0.679s
```

**全绿。** 本卡的测试全是**纯函数测试**,没有起 `httptest` 服务器,
也没有任何测试访问 `chatgpt.com` 或其它真实域名。

### 2.3 格式检查

`core.autocrlf=true`,`cmd/regtest/main.go` 与 `.gitignore` 是 `w/crlf` 的既有文件
(`git ls-files --eol` → `i/lf w/crlf`),所以直接跑 `gofmt -d` 会把整份文件列成差异 ——
那是行尾噪声,不是格式问题。按规矩**从 LF 副本看**:

```
$ sed 's/\r$//' cmd/regtest/main.go > /tmp/fmtchk_main.go && gofmt -d /tmp/fmtchk_main.go
（无输出 = 干净）
$ gofmt -d cmd/regtest/image.go && gofmt -d cmd/regtest/image_test.go
（无输出 = 干净）
```

**全程没有跑过 `gofmt -w`**,也没有对全仓库跑。diff 规模也反证了没有整文件行尾抖动。

### 2.4 新增测试清单

`cmd/regtest/image_test.go`:

| 测试 | 断言 |
|---|---|
| `TestBuildImageConfig` | 模板 id 不存在 / device id 为空 / token 为空 / 模板 id 非数字 → 报错;正常参数 → 不报错 |
| `TestResolveAction_ImageWins` | `-image` + `-refresh-token` 同时给 → `resolveAction()` 返回 `actionImage` |
| `TestValidate_ImageNeedsNoEmail` | 只给 `-image`(不给 `-email`)不报错 |
| `TestValidate_ImageNeedsDeviceID` | 只给 `-image` 不给 `-device-id` → 报错 |
| `TestValidate_ImageAndWatchMutuallyExclusive` | `-image` + `-watch` → 报错(防「静默忽略」那个坑) |
| `TestValidate_ImageAndLoginMutuallyExclusive` | `-image` + `-login` → 报错 |

前三个是卡片 Step 1 给的,后三个是补的(卡片的自查清单里点名要 `-image`/`-watch` 互斥落地,
补个测试把它钉住)。

---

## 3. Step 1~8 逐条对照

| Step | 内容 | 状态 | 说明 |
|---|---|---|---|
| 1 | 写纯函数测试 | ✅ 完成 | `cmd/regtest/image_test.go`,卡片三个测试逐字落地 + 补三个 |
| 2 | 跑测试确认失败 | ✅ 完成 | 编译失败(`undefined: buildImageConfig` 等),见 §2.1 |
| 3 | 实现 `cmd/regtest/image.go` | ✅ 完成 | 卡片代码块逐字落地,两处必要增补见 §4 |
| 4 | `main.go` 挂 flag 与动作 ①~⑥ | ✅ 完成 | 六个接线点全部落地,位置照协调方注记 |
| 5 | 跑测试 | ✅ 完成 | `go test ./cmd/regtest/ -v` 全 PASS(含既有 `main_test.go` / `proxy_test.go` / `config_test.go`) |
| 6 | 清 `.gitignore` 探针规则 | ✅ 完成 | 规则 + 上面那行注释整段删掉。**目录 `cmd/imgprobe/` 不动** —— 它被 gitignore 挡着、worktree 里从来没有过、协调方已在主仓库删掉,`test ! -d cmd/imgprobe` 是恒真的假通过,不作为证据 |
| 7 | 端到端跑一次(真实网络) | ⏭ **按要求交给人** | 消耗真实账号额度、需要真实凭据,实施者不执行。命令见 §5 |
| 8 | 提交 | ✅ 完成 | 三个提交,见 §6 |

---

## 4. 与卡片的偏差(逐条,含理由)

### 偏差 1 —— `runImage` 里加了 `os.MkdirAll(o.outDir, 0o700)`(建议保留)

卡片 Step 3 的代码块直接 `os.WriteFile(filepath.Join(o.outDir, name), ...)`。
**`-out ./out` 这个目录通常还不存在**,于是写文件会以
`no such file or directory` 失败 —— 而此时**图已经生成、额度已经花掉了**,
报错却长得像「生图没成功」,人会去重跑一次,再烧一次额度。
卡片 Step 7 的预期是「`./out/` 下有一张 PNG」,不加这一行就要人工先 `mkdir -p out`。

补的这一行在写盘之前、且只在 `o.outDir != ""` 时执行,不改变卡片定义的行为。
**如果协调方坚持逐字照抄,把这段删掉即可** —— 功能不受影响,只是要人自己先建目录。

### 偏差 2 —— `resolveImageAccessToken` 成功后把**轮换后的 refresh_token** 交到 stdout(强烈建议保留)

服务端在 refresh 时**轮换 refresh_token**:命令行给的旧值这一刷新就作废了。
卡片给的代码只取 `resp.AccessToken` 就返回,**新的 refresh_token 被丢掉了** ——
跑完 `regtest -image -refresh-token "$RT"` 之后,`$RT` 已死、新值没人知道,
这个号就再也刷不了、也没法巡检了。

这不是理论风险:本仓库的 `watchAccount` 里已经踩过同一个坑,注释写着
「⚠️ 第一轮 refresh 的结果必须**立刻**交出去:这一步已经把命令行的旧 rt 作废了,
新的 rt 只存在于这次响应里。之前这里只打了 "alive" 没带 token —— 进程在第一个间隔里被杀,
这个号的 rt 就彻底没了」。

所以补了两行(非空才打):

```go
if resp.RefreshToken != "" {
    fmt.Fprintf(os.Stderr, "notice: 服务端轮换了 refresh_token,命令行的旧值已失效;新的见 stdout\n")
    fmt.Printf("refresh_token: %s\n", resp.RefreshToken)
}
```

走 stdout 是沿用本 CLI 的既有约定(`refreshTokens` 也是 token 走 stdout、进度走 stderr)。
**这条需要协调方拍板**:如果不想让 `-image` 往 stdout 打凭据,可以改成 stderr,
或者退回卡片的逐字版本(但要接受「跑一次就废掉一个 refresh token」)。

### 偏差 3 —— `-list-proxies` 的 notice 条件加进了 `o.doImage`

`main.go` 里 `-list-proxies` 优先于一切动作返回,notice 条件原本是
`o.doLogin || o.doRegister || o.doSetPassword || o.refreshToken != "" || o.watchMinutes > 0`。
只给 `-image -image-token` 时这个 notice **不会打印** —— `-image` 被静默忽略,
正是卡片反复警告的那个坑。补上 `o.doImage` 后会打出
「notice: -list-proxies 只列代理池,不跑账号;其它动作参数已忽略」。

### 偏差 4 —— 包注释补了一行 `-image` 用法示例

`main.go` 顶部的 `Command regtest` 注释里原来列了注册/登录的用法示例,
补了生图那一行(格式按 gofmt 的 doc 注释规范排过,`gofmt -d` 无输出)。

### 偏差 5 —— 多写了三个测试

卡片 Step 1 只要求三个测试。补了 `TestValidate_ImageNeedsDeviceID` /
`TestValidate_ImageAndWatchMutuallyExclusive` / `TestValidate_ImageAndLoginMutuallyExclusive`,
把卡片自查清单里点名的「`-image` 与 `-watch` 互斥」钉住。纯增量,不改任何既有断言。

---

## 5. 顾虑(concerns)

1. **偏差 2 需要拍板**(轮换后的 refresh_token 交不交出去)。这是本卡唯一一个
   「不改就可能废掉凭据」的点,其余偏差都只是体验/文档层面的。
2. **`-image` 与 `-image-token` 给了、但没给 `-refresh-token` 时,`refresh_token` 是空的**
   —— `resolveImageAccessToken` 直接返回 `-image-token`,没有轮换,不涉及凭据作废。没问题。
3. **`-image` 给了 `-email` 时,邮箱被静默忽略**(没有报错)。卡片没定义这个组合,
   我按「`-image` 不需要邮箱」处理(豁免)。若希望「给了邮箱就报错」以免误用,需要协调方定。
4. **`-image` + `-watch` 现在会报错**(`-watch and -login/-register/-set-password/-image are mutually exclusive`),
   符合卡片要求。但注意 **`-watch` 仍会要求 `-refresh-token`**,
   而 `-image` 也用 `-refresh-token` —— 两者同时给时是 `-watch` 那条先触发报错,信息清楚。
5. **上游返回的图片文件名直接拼进落盘路径**(`filepath.Join(o.outDir, img.Filename)`),
   没做 `filepath.Base`。上游给什么名字就写什么名字 —— 正常情况没问题,
   但严格说这是一个「上游可控的路径分量」。本卡按卡片逐字实现,**没有**加防护,
   留给协调方定夺(加 `filepath.Base` 是一行的事)。
6. **`-image` 的 `-fingerprint-id` 默认是 `1`**,而 `-device-id` 没有默认
   (必须显式给或走 `OPENAI_DEVICE_ID` 环境变量)—— 这是刻意的:
   device id 是「每号唯一、不能复用」的,给默认值等于鼓励复用。
   `-fingerprint-id` 给默认值没问题(指纹模板可以共用,这是 `browserfp` 的设计)。
7. **`resolveImageAccessToken` 的 `ctx` 参数没被用到**(`auth.Client.Refresh` 不吃 ctx)。
   保留是为了签名对称/将来用得上;`go vet` 不报。
8. **`buildImageConfig` 的第四个参数叫 `proxy`,遮住了 `proxy` 包名**。
   该函数内部不用 `proxy` 包,所以编译没问题;卡片代码块就是这个名字,照抄了。
9. **`cmd/imgprobe/` 目录本 worktree 里从头到尾没有过**,本报告只把
   `.gitignore` 的规则删掉。协调方注记里说的「worktree 恒真假通过」已按要求避开。
10. **`docs/orchestration/` 下我只写了本报告这一个文件**,没动卡片 / README / status.json / logs。

---

## 6. 提交清单

| # | sha | 说明 |
|---|---|---|
| 1 | `235b202` | `feat(regtest): -image 动作 —— 用 refresh token 跑一次纯协议生图` —— `cmd/regtest/image.go`(新)+ `cmd/regtest/image_test.go`(新)+ `cmd/regtest/main.go`(改) |
| 2 | `4f1aee5` | `chore(gitignore): 删掉已废弃的 /cmd/imgprobe/ 规则` —— `.gitignore` |
| 3 | (本提交) | `docs(orchestration): P2-6 报告 —— -image 动作的接线与偏差` —— 本报告 |

> 第 3 个提交的 sha 就是包含本文件的那一个(自引用,内容一改 sha 就变),
> 以 `git log --oneline -3` 为准。

三个提交都用**显式路径** `git add`(没用 `git add -A` / `git add .`),
每个提交信息末尾都带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`。

---

## 7. 交给人执行的 Step 7(原样,不要由 agent 执行)

这一步**消耗账号的一次生图额度**,而且需要真实凭据 —— 只能由人手动跑。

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

- stderr 打出代理信息、`notice: 生图额度 remaining=… reset_at=…`、`notice: conversation=… 图片数=1`;
- stdout 打出 **`refresh_token: <新的 refresh_token>`**(如果服务端轮换了 —— 命令行的旧值已作废,
  请立刻把新的那个存回你的号池/环境变量,见 §4 偏差 2)与图片路径;
- `./out/` 下有一张 PNG。

**人工确认图片内容与提示词相符**才算通过。

> ⚠️ 这次 refresh 会作废 `$OPENAI_REFRESH_TOKEN` 里那个旧值。请先把旧值备份到别处,
> 跑完用 stdout 里那个新的替换。
