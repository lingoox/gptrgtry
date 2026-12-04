# X-10 报告 · 代理错误分支的凭据面收口

- **卡片**：[X-10](../tasks/X-10.md)
- **执行者**：X-10 卡实现者
- **实现提交**：`3bc8dd1` —— `fix(security): 代理错误分支统一脱敏(X-10 / M404 M405 M402 M398)`
- **账本提交**：`482d211` —— `docs(ledger): X-10 的四条(M404/M405/M402/M398)标记为 done`
- **报告提交**：本文件(单独一个提交)
- **状态**：DONE_WITH_CONCERNS(疑虑见 §六 —— 主要是账本状态词表与「拆开回显」这一层的边界)

---

## 一、一句话

**代理凭据(口令)绝不许出现在任何错误文本里。** 本卡把三条会把它带出去的路径收口:
`internal/imgapi` 的代理设置错误分支、`internal/auth` 的代理设置错误分支与
`proxy not applied` 的 `got`、`internal/pool/authrefresh` 的按值脱敏清单(补上**规范形态**)。

---

## 二、交付物清单

| 文件 | 动作 | 做了什么 |
|---|---|---|
| `internal/imgapi/imgapi.go` | 改 | ① `New` 的 `set proxy` 分支:`fmt.Errorf("imgapi: set proxy: %w", err)` → `proxyError("set proxy", cfg.Proxy, err)`(:138);② 新增 `proxyError` / `proxyErr` / `proxyErrText`(:243-306)—— **错误拼装**抽成小而纯的函数,地址只以脱敏形态出现。**`proxy not applied` 那条一个字没动**(X-6 已经脱敏了)。 |
| `internal/imgapi/proxy_test.go` | **新建** | 两条用例:① 纯函数用例(错误拼装的文本里不许有口令、诊断价值要留住);② 端到端用例(`New` 拿着带口令的代理 ⇒ 错误文本里不许有口令)。 |
| `internal/auth/auth.go` | 改 | ① `set proxy` 分支 → `proxySetError(cfg.Proxy, norm, err)`(:164);② `proxy not applied` → `proxyNotAppliedError(norm, got)`,**`got` 也走脱敏**(:167);③ 新增 `proxyNotAppliedError` / `proxySetError` / `proxyErr` / `proxyErrText` / `urlInTextRe`(:202-276)。**`auth: invalid proxy: %w`(:158)一个字没动**(协调方备注:它已经兜住了)。 |
| `internal/auth/proxy_test.go` | **新建** | 三条用例:① `got` 脱敏(纯函数);② `set proxy` 文本里不许有口令(纯函数);③ 端到端(`NewClient` 拿着带口令的非法代理 ⇒ 错误文本里不许有口令)。 |
| `internal/pool/authrefresh/authrefresh.go` | 改 | ① 脱敏清单加上 `normalizedProxy(acc.ProxyURL)`(:152);② 新增 `normalizedProxy`(:165-181)—— `proxy.Normalize` 出错时**跳过**,不把错误文本拼进来。 |
| `internal/pool/authrefresh/proxy_test.go` | **新建** | 四条用例:① 规范形态被抹掉(M402 的正面用例);② 原始形态仍被抹掉(回归护栏);③ `Normalize` 出错时跳过;④ `normalizedProxy` 给出的正是 auth 用的那一串。 |
| `docs/orchestration/deferred-minors.md` | 改 | **只**改 M404 / M405 / M402 / M398 四节的状态行(`todo（…）` → `done（commit 3bc8dd1 —— …）`)。账本里其它条目一个字没动(见 `git diff --stat`:4 insertions / 4 deletions)。 |

**没有碰的文件**(本卡边界外):`internal/util/**`、`internal/cliconf/**`、`internal/proxy/**`、
`internal/httpclient/bogdanfinn/**`、`cmd/**`、`internal/pool/refresh.go`、`internal/pool/expiry.go`、
`internal/pool/{sqlite,postgres,errmap,imgquota}/**`、`internal/gateway/**`。
⇒ `git show --stat 3bc8dd1` 只有 **6 个文件**(三个源码 + 三个测试)。

---

## 三、四条各一条:改前的事实 → 改后的做法 → 对应用例

> 「改前的事实」引自 **改前**的提交 `ffab238`(本卡开工时的 HEAD),`git show ffab238:<path>` 可复核。

### ① M404 · `internal/imgapi` 的 `set proxy` 分支没有脱敏

- **改前**(`git show ffab238:internal/imgapi/imgapi.go`,第 133-136 行):
  ```go
  if err := httpClient.SetProxy(cfg.Proxy); err != nil {
      return nil, fmt.Errorf("imgapi: set proxy: %w", err)
  }
  ```
  ⇒ 上游的报错**原样**进错误文本。上游(tls-client v1.15.1)的报错里**带着原始代理地址**
  (实测见 §四):`invalid url `<地址>`, make sure to specify full url like …`
  ⇒ 那是**带 `user:pass@` 的代理口令**的形态。
- **改后**(`internal/imgapi/imgapi.go:138`):改走 `proxyError("set proxy", cfg.Proxy, err)`。
  地址经 `redactProxy`(= `util.RedactProxy`,全仓唯一实现)脱敏后单独成句;
  底层理由经 `proxyErrText`(:297)抹过 —— ① 原始地址**逐字**换成占位符;
  ② 文本里夹带的 URL 抹掉 userinfo(复用包内 `redactURL`/`urlInTextRe`);
  ③ 再过一遍包内 `redactSecrets`(token= / password= / 邮箱 / JWT / cookie)。
  `proxyErr.Unwrap()` 交回原错误 ⇒ `errors.Is` / `errors.As` 的语义不变。
- **用例**:`internal/imgapi/proxy_test.go:49` `TestProxyErrorTextCarriesNoProxyPassword`
  (纯函数)—— 断言「占位口令**不出现**」+「脱敏后的地址(host:port)还在」+「上游的理由还在」。
- **端到端**:`internal/imgapi/proxy_test.go:78` `TestNew_ProxyErrorCarriesNoProxyPassword`
  —— `New` 拿着 `ftp://testuser:not-a-real-pw-4821@127.0.0.1:18080`
  ⇒ 走「proxy not applied」分支 ⇒ 错误文本里不许有那个口令。

### ② M405 · `internal/auth` 的两条代理错误分支

- **改前**(`git show ffab238:internal/auth/auth.go`,第 158-163 行):
  ```go
  if err := httpClient.SetProxy(norm); err != nil {
      return nil, fmt.Errorf("auth: set proxy: %w", err)
  }
  if got := httpClient.GetProxy(); got != norm {
      return nil, fmt.Errorf("auth: proxy not applied (want %s, got %q)", proxy.Redact(norm), got)
  }
  ```
  ⇒ `want` 走 `proxy.Redact`,**`got` 是未脱敏的原始地址** ⇒ 口径不一致。
- **改后**:
  - `internal/auth/auth.go:167` → `proxyNotAppliedError(norm, got)`(:207),
    **`want` 与 `got` 都走 `proxy.Redact`** ⇒ 口径一致。
  - `internal/auth/auth.go:164` → `proxySetError(cfg.Proxy, norm, err)`(:218):
    地址走 `proxy.Redact(norm)`;理由经 `proxyErrText`(:255)抹过 ——
    ① 原始地址**逐字**换成占位符(两种形态都换:`cfg.Proxy` 的原始写法与 `norm` 的规范形态,
    上游拿到的是后者);② 文本里夹带的 URL 走 `util.RedactProxy` 脱敏。
  - ⚠️ **`auth: invalid proxy: %w`(:158)一个字没动** —— 协调方备注:它已经兜住了。
- **用例**:`internal/auth/proxy_test.go:44` `TestProxyNotAppliedErrorRedactsBothSides`(纯函数);
  `internal/auth/proxy_test.go:72` `TestProxySetErrorCarriesNoProxyPassword`(纯函数);
  `internal/auth/proxy_test.go:98` `TestNewClient_ProxyErrorCarriesNoProxyPassword`(端到端,回归护栏)。

### ③ M402 · `internal/pool/authrefresh` 的脱敏清单只有原始形态

- **改前**(`git show ffab238:internal/pool/authrefresh/authrefresh.go`,第 146 行):
  ```go
  for _, secret := range []string{acc.Email, acc.RefreshToken, acc.AccessToken, acc.ProxyURL} {
  ```
  ⇒ `internal/auth` 走的是 `proxy.Normalize` 的**规范形态**
  (`host:port:user:pass` → `http://user:pass@host:port`),那与 `acc.ProxyURL`
  **不是同一串** ⇒ 只抹原始形态,规范形态里的**代理口令**抹不掉 ⇒ 留在巡检报告里。
- **改后**:`internal/pool/authrefresh/authrefresh.go:152` 清单加上 `normalizedProxy(acc.ProxyURL)`;
  `normalizedProxy`(:165-181)调 `proxy.Normalize`,
  **Normalize 出错时返回空串**(跳过)—— `proxy.Normalize` 刻意不把原始行拼进错误
  (那正是 `auth: invalid proxy` 已经安全的唯一原因)⇒ 这里也不要把错误文本拼进来。
  ⚠️ 成环检查:`internal/proxy` 只 import `internal/util` / `internal/httpclient` /
  `internal/httpclient/bogdanfinn`,**不 import 任何 `internal/pool/*`** ⇒ 不成环(实测编译通过)。
- **用例**:`internal/pool/authrefresh/proxy_test.go:20` `TestRedactCredentialsRemovesNormalizedProxyForm`
  (四段式代理 ⇒ 错误文本里带的是规范形态 ⇒ 抹掉);
  `:34` `TestRedactCredentialsRemovesRawProxyForm`(原始形态仍被抹);
  `:48` `TestNormalizedProxySkipsInvalidAddress`;`:58` `TestNormalizedProxyMatchesAuthForm`。

### ④ M398 · 「按值抹」挡不住上游把凭据拆开回显

- **改前**:同上那个按值替换的清单 ⇒ 上游把凭据**拆开**(片段化 / 换种编码)回显就抹不掉。
- **改后**:**权威修法在 `internal/auth` 那一层统一脱敏** —— 本卡把 ①②
  (`internal/auth` / `internal/imgapi` 的代理错误分支)统一脱敏,就是这条的正解:
  地址**不再以原始形态**进错误文本,只剩脱敏形态。
  ⇒ 「上游把地址换种写法回显」这一类,现在由 `proxyErrText` 的**逐字替换 + URL userinfo 抹除**
  兜底(见 §六 的边界说明)。
- **用例**:同 ①② 的纯函数用例(它们钉的正是「原始地址不进错误文本」这条性质)。

---

## 四、§3.1 前提复核(实测)

### 4.1 上游 `SetProxy` 会把错误**吞掉**、并静默回滚

探针(临时文件,跑完即删,**不在仓库里**;在**仓库外**的干净拷贝上跑):

```go
// 探针要点:给 tls_client 装一个**会捕获输出**的 logger
// (我们的封装用的是 NewNoopLogger,抓不到)—— 目的是把上游被吞掉的那条错误原样抓出来。
setErr := c.SetProxy("http://testuser:not-a-real-pw-4821@127.0.0.1:notaport")
fmt.Printf("SetProxy() 返回 err = %v\n", setErr)
fmt.Printf("GetProxy() 回滚后  = %q\n", c.GetProxy())
```

真实输出:

```
== ① url.Parse 失败(端口不是数字)
   SetProxy() 返回 err = <nil>
   GetProxy() 回滚后  = ""
   logger: failed to create proxy connect dialer: parse "http://testuser:not-a-real-pw-4821@127.0.0.1:notaport": invalid port ":notaport" after host
   logger: failed to apply new proxy. rolling back to previous used proxy: parse "http://testuser:not-a-real-pw-4821@127.0.0.1:notaport": invalid port ":notaport" after host
== ② url.Parse 成功但没有 host
   SetProxy() 返回 err = <nil>
   GetProxy() 回滚后  = ""
   logger: failed to create proxy connect dialer: invalid url `http://testuser:not-a-real-pw-4821@`, make sure to specify full url like https://username:password@hostname.com:443/
   logger: failed to apply new proxy. rolling back to previous used proxy: invalid url `http://testuser:not-a-real-pw-4821@`, make sure to specify full url like https://username:password@hostname.com:443/
```

⇒ **三条结论都成立**:

1. **`SetProxy` 返回 `nil`**(原始错误被吞掉)⇒ `imgapi: set proxy` / `auth: set proxy`
   这两条分支**今天拿不到错误** ⇒ 它们是**纵深防御**(把形状堵死),不是今天能触发的活漏洞;
2. **`GetProxy()` 回滚后是空串** ⇒ 真正会触发的是 `proxy not applied` 那条
   ⇒ `internal/imgapi` 那条已经脱敏(X-6)✔;`internal/auth` 的 `got` 没脱敏 ⇒ 本卡改的就是它;
3. ⚠️ **上游的报错里确实带着原始代理地址(含口令)** —— 这是本卡「不许 `%w` 直拼」的**直接依据**:
   两种形状(`parse "<地址>": …` 与 `invalid url `<地址>`, …`)都**原样回显**。

### 4.2 stdout 那条通道**已经关掉**(不在本卡范围)

```
$ grep -n "NewNoopLogger" internal/httpclient/bogdanfinn/tls_client.go
29:	client, err := tls_client.NewHttpClient(tls_client.NewNoopLogger(), []tls_client.HttpClientOption{
```

上游 `logger.go` 的 `noopLogger.Error(_ string, _ ...any) {}` 是**空实现**
⇒ 上游 `c.logger.Error("failed to apply new proxy …: %v", err)` **不会打到 stdout**。
⇒ **不在本卡范围**(报告写清楚,免得后来人以为漏了)。

### 4.3 净结果(改完之后)

| 分支 | 改前 | 改后 | 今天可达? |
|---|---|---|---|
| `imgapi: set proxy` | 原始地址原样进文本 | 地址只以**脱敏形态**出现 | ❌ 拿不到错误(纵深防御) |
| `imgapi: proxy not applied` | want/got 都脱敏 | **没动**(X-6 已经做了) | ✅ 可达 |
| `auth: set proxy` | 原始地址原样进文本 | 地址只以**脱敏形态**出现 | ❌ 拿不到错误(纵深防御) |
| `auth: proxy not applied` | want 脱敏、**got 没脱敏** | **want/got 都脱敏** | ⚠️ 实践中 got 是空串 ⇒ 纵深防御(口径不一致是真的) |
| `auth: invalid proxy` | 已被 `proxy.Normalize` 兜住 | **一个字没动** | ✅ 可达 |

---

## 五、变异自证(证据)

**在仓库外的干净拷贝上做**(`git archive HEAD | tar -x -C $TMP/repo`,`$TMP=/tmp/x10-mut`):

```bash
cd <仓库根> && git archive HEAD | tar -x -C /tmp/x10-mut/repo
cd /tmp/x10-mut/repo && go build ./...     # BUILD OK
```

⚠️ 本机 `core.autocrlf=true` ⇒ **`git archive` 导出的文件全是 CRLF**
(实测:`internal/imgapi/imgapi.go crlf= 343 lone_lf= 0`)⇒ 变异脚本按目标文件的行尾
自动转换锚点(脚本 `/tmp/x10-mut/mutate.py`,**用完即删**,不在仓库里),
并**断言锚点命中次数 == 1**(不唯一就拒绝写入)。

原始 sha1(干净拷贝):

```
7f267632dba50fc6385bf9141867d3d202a67553 *internal/imgapi/imgapi.go
98117965b51912a1e948669f3a45c14fa7c49c61 *internal/auth/auth.go
691915971cbf5103d7ef343a841c535e9f292432 *internal/pool/authrefresh/authrefresh.go
```

### 变异 ① —— `internal/imgapi` 的代理错误分支改回原样(带回原始地址)

- **改了什么**(两处,合成「恢复原样」这一个变异):
  - `New` 的分支:`proxyError("set proxy", cfg.Proxy, err)` → `fmt.Errorf("imgapi: set proxy: %w", err)`;
  - `proxyError`:`addr: redactProxy(rawProxy)` → `addr: rawProxy`,`text: proxyErrText(rawProxy, err)` → `text: err.Error()`。
- **编译**:`go build ./...` ⇒ `BUILD OK`。
- **红了哪条**:`go test ./internal/imgapi/... -run "Proxy" -count=1` ⇒

  ```
  --- FAIL: TestProxyErrorTextCarriesNoProxyPassword (0.00s)
      proxy_test.go:59: 错误文本里出现了代理口令:"imgapi: set proxy: http://testuser:not-a-real-pw-4821@127.0.0.1:18080: invalid url `http://testuser:not-a-real-pw-4821@127.0.0.1:18080`, make sure to specify full url like https://username:password@hostname.com:443/"
  FAIL	gptrgtry/internal/imgapi	0.209s
  ```

  ⇒ **真红**(断言失败,不是编译错、不是 panic)。
- **还原**(逐字节 `cp` 回备份)+ **sha1 校验**:
  `7f267632dba50fc6385bf9141867d3d202a67553` == 原始值 ✔
- **还原后全量**:`go build ./... && go vet ./... && go test ./... -count=1` ⇒ **全绿**(无一条非 `ok`)。

### 变异 ② —— `internal/auth` 的 `got` 改回原样

- **改了什么**:`proxyNotAppliedError` 里 `proxy.Redact(got)` → `got`。
- **编译**:`go build ./...` ⇒ `BUILD OK`。
- **红了哪条**:`go test ./internal/auth/... -run "Proxy" -count=1` ⇒

  ```
  --- FAIL: TestProxyNotAppliedErrorRedactsBothSides (0.00s)
      proxy_test.go:51: 错误文本里出现了代理口令:"auth: proxy not applied (want http://testuser:xxxxx@127.0.0.1:18080, got \"http://testuser:not-a-real-pw-4821@127.0.0.1:18081\")"
  FAIL	gptrgtry/internal/auth	0.196s
  ```

- **还原 + sha1**:`98117965b51912a1e948669f3a45c14fa7c49c61` == 原始值 ✔
- **还原后全量**:`go build ./... && go vet ./... && go test ./... -count=1` ⇒ **全绿**。

### 变异 ③ —— `internal/pool/authrefresh` 清单里**规范形态**那一项删掉

- **改了什么**:清单 `{acc.Email, acc.RefreshToken, acc.AccessToken, acc.ProxyURL, normalizedProxy(acc.ProxyURL)}`
  → `{acc.Email, acc.RefreshToken, acc.AccessToken, acc.ProxyURL}`。
- **编译**:`go build ./...` ⇒ `BUILD OK`(`normalizedProxy` 变成未使用的函数,但 `internal/proxy` 的 import 仍被它用着 ⇒ 不报未用 import)。
- **红了哪条**:`go test ./internal/pool/authrefresh/... -count=1` ⇒

  ```
  --- FAIL: TestRedactCredentialsRemovesNormalizedProxyForm (0.00s)
      proxy_test.go:29: 错误文本里出现了代理口令:auth: proxy not applied (want http://testuser:not-a-real-pw-4821@127.0.0.1:18080, got "")
  FAIL	gptrgtry/internal/pool/authrefresh	0.205s
  ```

- **还原 + sha1**:`691915971cbf5103d7ef343a841c535e9f292432` == 原始值 ✔
- **还原后全量**:`go build ./... && go vet ./... && go test ./... -count=1` ⇒ **全绿**(每个包都是 `ok`)。

### 断言为什么不是恒真(占位口令的选择)

- 占位口令 `not-a-real-pw-4821` **不带任何凭据词**(password / token / secret / key …)
  ⇒ 不会被 `redactSecrets` 的「标签=值」规则顺手抹掉;
- 主机用 **127.0.0.1** 而不是域名 ⇒ `口令@127.0.0.1` **匹配不上**邮箱规则
  (`emailRe` 要求 TLD 是 2 个以上字母)⇒ 不会被邮箱规则顺手抹掉;
- 断言只查「**真实值不出现**」与「**该保留的还在**」(host:port / 上游理由),
  **不**断言「`***` 出现没出现」(恒真)。

---

## 六、范围边界与遗留疑虑

### 6.1 边界确认(没碰)

`internal/util`(**没碰** —— 它是 stdlib-only 叶子包 + 代理形状的唯一 owner),
`internal/cliconf`(**没碰** —— P5-3 的地盘),
`internal/proxy`(**没碰** —— 只 import 它,不改它),
`internal/httpclient/bogdanfinn`(**没碰**),
`cmd/**`(**没碰**),`internal/pool/refresh.go` / `internal/pool/expiry.go`(**没碰**),
以及 `docs/orchestration/tasks/X-10.md` 的 frontmatter(**没碰** —— 状态由协调方改)。

⇒ `git show --stat 3bc8dd1` = **6 个文件**;账本那个提交 = **1 个文件、4 行**。

### 6.2 遗留疑虑

1. ⚠️ **账本状态值用了 `done`,但账本自己的词表是 `todo` / `fixed` / `accepted`**
   (文件头第 7 行写着这三个)。协调方简报明确要求「改成 `done`」,本卡照办并把 commit 记在括号里;
   同批的 X-6 用的是 `fixed（commit ffd9e7d）`。
   ⇒ **要改回 `fixed` 只是一处替换**(四处 `done（commit `3bc8dd1` —— ` → `fixed（commit `3bc8dd1`）—— `),
   请协调方拍板。
2. ⚠️ **「拆开回显 / 换种编码」这一层的边界(卡片要求如实写清)**:
   - **挡得住**:上游**原样回显**代理地址(实测的两种形状)—— 逐字替换命中;
     上游把地址放在 **URL 形态**里(`scheme://…`)—— `util.RedactProxy` 抹 userinfo;
     上游回显 `token=` / `password=` / 邮箱 / JWT / cookie —— `internal/imgapi` 的 `redactSecrets` 兜住
     (**`internal/auth` 这一层没有 `redactSecrets`**,它只有响应体那条 `sanitizeBody`)。
   - **挡不住**:上游把口令**拆成碎片**回显(比如中间插空格 / 换行 / 分成两段),
     或换成**别的编码**(base64 / hex / 自定义)—— 本卡**不做**识别(那是无限战线),
     `internal/auth` 的 `sanitizeBody` 也只认**具名字段**。
     ⇒ 这类形状的**权威兜底**仍然在 `internal/auth` 那一层的自由文本脱敏(另开卡),
     本卡只保证「**原始代理地址**与**它的常见变体**不进错误文本」。
3. ⚠️ **`internal/imgapi` 与 `internal/auth` 各有一份 `proxyErrText` / `urlInTextRe`**
   —— 因为 `internal/imgapi` **不许** import `internal/proxy`(纯协议库),
   `internal/auth` 也不许 import `internal/imgapi` ⇒ 两边只能各有一份。
   **代理形状的知识仍然只有一份**(`internal/util.RedactProxy`),
   两份里动的只是「**文本里怎么找 URL / 怎么逐字替换**」这类**文本级**逻辑。
   ⇒ 以后加新写法,改 `internal/util` 一处即可,两边都会跟着变。
4. ⚠️ **`internal/imgapi` 的 `proxy not applied` 那条**一个字没动**(X-6 已经脱敏了)——
   它不在本卡的变异清单里(改它会与 X-6 的用例打架)。
5. ⚠️ **`internal/auth` 的 `auth: invalid proxy: %w`** 一个字没动(协调方备注要求)。
6. **测试的取舍**:协调方要求「不许写『必须能自然触发那条错误』的用例」⇒
   `set proxy` 两条分支**今天不可达** ⇒ 只能用**纯函数用例**钉「拼装出来的那条错误长什么样」,
   再补一条端到端用例(走**可达**的那条分支)做护栏。
   ⇒ 这两条分支要真正被钉住,得等上游 `tls-client` 改行为(或者我们改用能报错的 HTTP 客户端)——
   本卡**没有**伪造上游行为。

---

## 七、验收命令与结论

```bash
cd "D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates"
unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN
go build ./... && go vet ./... \
  && go test ./internal/imgapi/... ./internal/auth/... ./internal/pool/... -count=1
```

⇒ **全绿**(`internal/imgapi` / `internal/auth` / `internal/pool` 及其子包全部 `ok`);
全仓 `go build ./... && go vet ./... && go test ./... -count=1` 也是**全绿**。

- **测试全部离线**:新用例只起 `httptest` 假服务器 / 纯函数调用,**不碰任何真实域名**;
- **不许继承 `OPENAI_*`**:新用例显式 `t.Setenv(..., "")` 清掉
  `OPENAI_API_KEY` / `OPENAI_ACCESS_TOKEN` / `OPENAI_BASE_URL` / `OPENAI_SESSION_TOKEN`;
- **测试里没有真实凭据**:占位口令 `not-a-real-pw-4821`、占位账号 `testuser`、
  主机 `127.0.0.1`、邮箱 `x@example.com`(沿用既有 `testAccount()`)。

---

## 八、提交清单

| 提交 | 内容 |
|---|---|
| `3bc8dd1` | `fix(security): 代理错误分支统一脱敏(X-10 / M404 M405 M402 M398)` —— 三个源码 + 三个测试文件 |
| `482d211` | `docs(ledger): X-10 的四条(M404/M405/M402/M398)标记为 done` —— 只改账本那四行状态 |
| `（本次）` | `docs(report): X-10 报告` —— 本文件 |

---

## 修复轮 1/5（2026-12-04）

**独立评审**（[X-10-review.md](X-10-review.md)）结论：不能归档 —— 2 条 Important + 4 条 Minor。
⇒ **完整细节见 [X-10-fix1-report.md](X-10-fix1-report.md)**，本节只给摘要。

- **I-1（Important）错误链里仍留着原始代理地址** —— **已修**（提交 `c14c575`）：
  `internal/imgapi` 与 `internal/auth` 的 `proxyErr.Unwrap` 改成**交回脱敏副本**，
  绝不交回原错误（`*url.Error` ⇒ 副本；不是 ⇒ 原文本干净才交回，否则交回「脱敏文本、不再往下 Unwrap」的包装）。
- **I-2（Important）账本四行用了词表外的 `done`** —— **已修**（提交 `5b6d4ed`）：
  M398 / M402 / M404 / M405 改回 `fixed（commit `3bc8dd1`）` ⇒ 检查器「状态未落三类: 0」。
- **M-a（Minor，同一个洞的第三处）`internal/pool/authrefresh` 的 `redactedError.Unwrap`** —— **已修**：
  交回 `*auth.APIError` 的**副本**（`Status` / `Code` 留着 ⇒ `errors.As` 语义保住，未脱敏的 `Raw` 清空）。
- **协调方特批并入**：`internal/proxy/probe.go` 的 `set proxy: %w` 直拼（第四处）—— **已修**。
- **M723 / M724 / M725 / M726** —— **已登记进账本**（状态 `todo`）。
- **变异自证**：本轮 **7 条**变异（4 条「摘掉 Unwrap 的脱敏」+ 上一轮那 3 条）全部
  **编译过 → 对应用例真红 → 逐字节还原（sha1 一致）→ 还原后全量绿**。
