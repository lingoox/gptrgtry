# P3-13 Task 2 复审(fix 轮 1)—— 范围受限复审

- **复审对象**:`1d77d3b`(代码)+ `686e0d9`(报告);BASE `46a4cc1`,HEAD `686e0d9`
- **工作目录**:`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
- **被复审的评审**:`docs/orchestration/reports/P3-13-task2-review.md`(0 Critical / **1 Important**:I-1 / 6 Minor)
- **需求来源**:`.superpowers/sdd/2026-12-02-p3-13-refresh-worker/task-2-brief.md`(含「协调方补充说明」9 条)
- **实施报告**:`docs/orchestration/reports/P3-13-task2-report.md`(文末「fix 轮 1」一节)
- **复审方式**:读本轮 diff + 当前代码;只读探针(`git show :<file> | gofmt -d`、标点扫描、`go build` / `go vet`、
  包的定向 `go test`)+ **一次变异实验**(M-1:把清单里的 `acc.ProxyURL` 删掉)+ 一次临时探针(已删)。
  **没有重跑实施者已经跑过的整套测试**;P313-M9 / P313-M11 的红因是**读代码推导**出来的,不是重跑的。
- **变异还原**:pristine 副本 `cp` 回去 + `md5sum` 校验(`3cbf8ef0fc87a4c1fd44ac805516d08f`),
  **全程没用 `git checkout --`**;还原后 `git status --porcelain` 为空 ✅

---

## 一、结论(先给答案)

| 项 | 结论 |
|---|---|
| **I-1(桥包两条「判死边界」没有测试守护)** | ✅ **已关闭** —— 两条用例都真在守护那两条边界,断言不是空断言,断言的对象也对 |
| **P313-M11 的红因与实现是否自洽** | ✅ **自洽** —— 红因就是「上游没给全被当成成功」,正是那条守卫要挡的东西 |
| **新引入 Critical / Important** | **0 Critical / 0 Important** —— 生产代码本轮只多了脱敏清单里的一项 + 两段注释,没有行为面的新风险 |
| **要不要进 fix 轮 2** | **不需要** —— I-1 已关闭,剩下的两条 Minor 都是**加固建议**,不补也不影响护栏有效性 |
| **本轮 fix 整体** | ✅ **可以收口** |

**一句话**:上一轮评审点名的两条边界(空 token 守卫 / 桥包不判空 rt)现在都有用例钉住,
变异实验也证明 M-1 的护栏**承重**;实施者自报的 6 条顾虑里 5 条属实且处理得当,1 条措辞略有出入。

---

## 二、I-1 的复审(逐条)

### 2.1 T2.9 —— 「上游 200 却没给新 token ⇒ 系统级失败」

**位置**:`internal/pool/authrefresh/authrefresh_test.go:297-323`
(`TestRefresherTreatsMissingRefreshTokenAsSystemFailure`)

断言逐条核过,**没有一条是空断言**,断言的对象也对:

| 断言 | 位置 | 真的在守什么 |
|---|---|---|
| `err != nil` | `:308-310` | 「上游没给全」必须当**系统级失败**,不能当成功 |
| `out.Dead == false` | `:311-313` | 不能把「上游的毛病」升级成「号死了」(判死不可逆) |
| `out.AccessToken == "" && out.RefreshToken == ""` | `:314-316` | 不能把**半截** token 当成功交出去(池侧会拿它覆盖库里那份还有效的 rt) |
| 文本不含 `AT2` / `RT1` / `AT1` / `x@example.com` | `:317-322` | 错误文本不回显任何 token 值 / 邮箱 |

**能抓住哪些回归**(逐条推演,均与实现路径自洽):

- 守卫被删(P313-M11)⇒ 走到 `authrefresh.go:89-92` 返回 `err == nil` ⇒ 第一条断言红;
- 守卫被改成判死(`Dead=true`)⇒ 第二条断言红(无论 `err` 是否为 nil);
- 守卫被改成把半截 token 交出去 ⇒ 第三条断言红;
- 守卫的错误文本里回显了上游 token ⇒ 第四条断言红。

⇒ **I-1 的第一条边界真的被守住了**(上一轮:8 条用例里**一条**都没覆盖它)。

### 2.2 T2.10 —— 「桥包不许替池侧判『账号没有 refresh_token』」

**位置**:`internal/pool/authrefresh/authrefresh_test.go:329-355`
(`TestRefresherDoesNotJudgeEmptyRefreshToken`)

| 断言 | 位置 | 真的在守什么 |
|---|---|---|
| `err != nil` | `:340-342` | 空 rt ⇒ 系统级失败,不是「成功」也不是「死了」 |
| `out.Dead == false` | `:343-345` | **桥包不许越权判死**(那是池侧 L11 的决策) |
| 文本不含邮箱 | `:346-349` | 错误文本不回显邮箱 |
| 文本含 `refresh token` | `:350-354` | 错误来自 `internal/auth` 的 `auth: refresh token is empty`(`internal/auth/refresh.go:50`)⇒ 证明**桥包没有自己去判**,而是把请求交给 auth |
| handler 里的 `t.Error` | `:331` | 请求**根本没发出去** —— auth 在发请求前就拒了 |

**能抓住哪些回归**:

- 桥包把空 rt 判死 ⇒ 返回 `(Dead=true, err=nil)`(池侧契约要求终态用这个形状)⇒ 第一、二条断言**同时**红;
- 桥包把空 rt 当成功 ⇒ 第一条断言红;
- 桥包把空 rt 当成别的终态码 ⇒ 第二条断言红。

⇒ **上一轮评审实测到的「『空 rt 被判死』这个回归从提交的用例里溜过去了」,现在被这条抓住。**

**生产可达性(补充事实)**:池侧 `internal/pool/refresh.go:243-245` 已经先判死
(`acc.RefreshToken == ""` ⇒ `markDead(..., "no_refresh_token")`)⇒ **桥包在生产里根本收不到空 rt**。
⇒ T2.10 是**契约用例**(把「越权判死是池侧的决策」这条边界写死在代码里),不是运行路径的用例。
这不影响它作为护栏的价值,但要知道它的作用位置。

### 2.3 P313-M11 的红因与实现是否自洽

**结论:自洽 ✅**(读代码推导,未重跑):

删掉 `authrefresh.go:86-88` 那三行守卫 ⇒ 200 响应解析出 `{AccessToken:"AT2", RefreshToken:""}`
⇒ 越过守卫直接落到 `authrefresh.go:89-92` ⇒ 返回
`(pool.RefreshOutcome{AccessToken:"AT2", RefreshToken:""}, nil)`
⇒ T2.9 第一条断言红,红因 `RefreshTokens() error = nil, want an error`
⇒ **红因就是「上游没给全被当成了成功」**,与那条守卫要挡的东西一字不差。

- 实施者在报告里如实写明了「outcome 里没有 token」「错误文本不含 AT2」两条断言**随之失效**
  (因为压根没有错误文本)—— 这是**如实记录**,不是掩饰 ✅;
- 顺带核过:删掉守卫后 `errors` 包仍被 `deadCode` 的 `errors.As` 用着 ⇒ **编译得过**,变异自证没有靠编译失败蒙混 ✅;
- 该变异只红 T2.9(其余 9 条不涉及这条守卫)⇒ 与实施者报告一致。

### 2.4 「现在 P313-M9 多红 T2.10」与上一轮的观察是否一致

**一致 ✅**。读代码推导:

- P313-M9 = 把 `deadCode` 的单一兜底出口 `return "", false` 改成返回「死」;
- 空 rt 触发的 `auth: refresh token is empty` **不是** `*auth.APIError` ⇒ `errors.As` 失败 ⇒
  落到那个兜底出口 ⇒ 判死 ⇒ 返回 `(Dead=true, err=nil)` ⇒ **T2.10 红**,红因同为 `err == nil`;
- 上一轮评审的观察正是:「M9 只红了 T2.5 / T2.6 / T2.7,**『空 rt 被判死』这个回归溜过去了**」
  ⇒ 现在多红 T2.10,正是那条溜过去的回归被抓住。**实施者的说法与上一轮的观察对得上。**

---

## 三、问题清单(本轮 fix 引入 / 遗留)

### Critical(0 条)

无。

### Important(0 条)

无。本轮生产代码只多了脱敏清单里的一项(`acc.ProxyURL`)与两段注释,没有改变任何判死判定、
没有改变错误分类、没有改变对外契约。

### Minor(2 条 —— 都是**加固建议**,不补也不影响护栏有效性)

#### M-1' 脱敏清单里的 `acc.ProxyURL` 是**原始**形态,而 `internal/auth` 用的是**规范形态**

- **文件:行**:`internal/pool/authrefresh/authrefresh.go:146`
  (`[]string{acc.Email, acc.RefreshToken, acc.AccessToken, acc.ProxyURL}`)
- **问题**:池侧存的是导入 JSON 里的**原始**串(`internal/pool/import.go:256` 只做 `strings.TrimSpace`),
  而 `internal/auth` 在 `NewClient` 里先 `proxy.Normalize(cfg.Proxy)`(`internal/auth/auth.go:154`)再交给客户端
  ⇒ 库里若存的是四段式(`127.0.0.1:18080:user:pass`)、或口令里带 `@` / `:` / `#`,
  **规范形态与原始形态就不是同一个字符串** ⇒ 错误文本里出现的是**带口令的规范形态**,
  按原始形态去 `ReplaceAll` **抹不掉**。
- **为什么值得记一笔**:M-1 的目标就是「代理口令不进巡检报告」,而池侧契约
  (`internal/pool/refresh.go:52-53`)要求实现方保证返回的 error 里不含凭据。
- **现实影响:小**(见 §五·Obs-1)—— 我实测过 Go 的代理拨号错**只带 host:port**、不带 userinfo,
  `internal/auth` 那条 `proxy not applied` 的 `want` 也已经过 `proxy.Redact`(口令 → `xxxxx`)
  ⇒ 这条是**加固**,不是「堵住了真实泄漏」。
- **具体修法**:清单里补上规范形态(空串守卫已有;`internal/proxy` 不是 `internal/auth`,不违反 L2):

  ```go
  secrets := []string{acc.Email, acc.RefreshToken, acc.AccessToken, acc.ProxyURL}
  if norm, err := proxy.Normalize(acc.ProxyURL); err == nil {
      secrets = append(secrets, norm)
  }
  ```

#### M-2' T2.10 的抓手是「文本含 `refresh token`」,分不出「错误来自 auth」与「桥包自己短路」

- **文件:行**:`internal/pool/authrefresh/authrefresh_test.go:350-354`
- **问题**:若有人把桥包改成
  `if acc.RefreshToken == "" { return pool.RefreshOutcome{}, errors.New("refresh token is empty") }`
  ⇒ 这条用例**照样绿**(`err != nil` ✅、`Dead == false` ✅、文本不含邮箱 ✅、文本含 `refresh token` ✅)
  ⇒ 「『账号没有 refresh_token』由**池侧**决策」这条边界在桥包内部被越过,却没有测试抓住。
- **为什么只是 Minor**:① 生产**不可达**(池侧 `internal/pool/refresh.go:243` 已经先判死);
  ② 越权的那一版只是把结果当成系统级失败,**不会把好号打死**(判死的越权版本 `Dead=true` 会被 T2.10 抓住);
  ③ **协调方的原话就是「断言文本含 `refresh token` 这个短语」** ⇒ 实施者是**照办**的,不是偏离。
- **具体修法(可选)**:① 断言错误文本以 `auth: ` 开头(`internal/auth` 的错误统一前缀);
  或 ② 给 `internal/auth` 一个导出的哨兵错误再断言 `errors.Is` —— 要改 `internal/auth` ⇒ **另开卡**。

---

## 四、实施者 6 条顾虑 —— 逐条裁决

| # | 顾虑 | 裁决 |
|---|---|---|
| 1 | T2.10 断言「文本含 `refresh token`」依赖 `internal/auth` 的英文文案,将来改文案会红 | **属实,可接受**。`internal/auth` 用的是 `fmt.Errorf`(`internal/auth/refresh.go:50`),**没有导出的哨兵错误** ⇒ 文本是唯一抓手(要更稳就得改 `internal/auth`,另开卡)。与仓库既有风格一致(池侧 T1.16 / T1.17 也是逐字断言文案)。⇒ 接受,不必改 |
| 2 | T2.9 / T2.10 的红因都是「`err == nil`」,守的是边界不是文案 | **描述准确,裁决:正确**。池侧契约要求「账号侧终态用 `(Dead=true, err=nil)` 表达」⇒ 任何越权判死的实现**必然**返回 `err == nil` ⇒ 两条红因同为 `err == nil` 是**契约决定的**,不是用例偷懒 |
| 3 | M-1 的 T2.7 第 2 段是「预防性」的,承重的是第 3 段 | **属实 —— 我独立跑了这条变异验证**(见 §六):删掉清单里的 `acc.ProxyURL` ⇒ **T2.7 变红**,红因落在**第 3 段**(`authrefresh_test.go:285`);**第 2 段确实不承重**(实测 Go 的代理拨号错只带 `host:port`)。⇒ 裁决:属实;**代码注释里已经写明了这一点**(`:278-280`「上面那段的网络错本来就不带凭据……光靠它守不住」)⇒ **不需要改** |
| 4 | httptest 假服务器不能兼任代理 ⇒「代理 + 响应体断言」不能同条共存 ⇒ T2.7 拆三段 | **属实**。上游 tls-client 的代理是 **CONNECT 隧道**(`connect.go:198` `Method: "CONNECT"`),连 `http://` 目标也走隧道 ⇒ 假服务器拿不到经代理转发的响应体。⇒ 裁决:属实;**拆三段是合理的**,没有更好的做法 |
| 5 | `acc.ProxyURL` 整条进清单 ⇒ 文本里恰好出现同样字符串也会被抹成 `***`(有意为之) | **属实且合理**(宁可多抹;清单里已有空串守卫)。⇒ 但要配一条提醒:清单里是**原始**形态,与 `internal/auth` 用的**规范形态**可能不同 ⇒ 见 §三·M-1' |
| 6 | M-2 / M-5 / M-6 未处理(按指示记账本) | **符合指示**。已核 `docs/orchestration/deferred-minors.md`:M398(M-2)/ M399(M-5)/ M400(M-6)已入账本,
  M401(顾虑 3)也在;代码侧确实没动这三条 ⇒ 裁决:属实,正确 |

---

## 五、观察项(不是缺陷,只是知悉)

- **Obs-1**:M-1 的**前提**在现实里几乎不可达 —— `internal/auth/auth.go:162` 那条
  `proxy not applied (want %s, got %q)` 的 `want` 已经过 `proxy.Redact`(口令 → `xxxxx`),
  而 `got` 在桥包这条路上**恒为 `""`**(`SetProxy` 失败时回滚到上一个代理,桥包每次新建客户端 ⇒ 上一个是空串);
  Go 的代理拨号错也只带 `host:port`(实测)⇒ 本轮修的是**双保险**,不是「堵住了真实泄漏」。
  **不影响验收**(照办 M-1 是对的),但别把它当成「泄漏已被证实修好」。
- **Obs-2**:P313-M9 现在多红 T2.10 —— **与上一轮评审的观察一致**(见 §2.4)。
- **Obs-3**:账本 M398~M401 已入 `deferred-minors.md`,M-2 / M-5 / M-6 本轮**未进代码** ⇒ 符合协调方指示。
- **Obs-4**:两条用例与池侧已有的两道守卫构成**双保险**(池侧 `internal/pool/refresh.go:267` 一道 + 桥包 `authrefresh.go:86` 一道),
  两道文案刻意不同(「续期结果里没有新 token」/「续期响应里没有新 token」)⇒ 巡检报告里看到哪句就知道是哪一道拦的 —— 保持这个约定。

---

## 六、我跑过的验证(命令与结果)

| 项 | 命令 | 结果 |
|---|---|---|
| 格式(验索引) | `git show :internal/pool/authrefresh/authrefresh.go \| gofmt -d` | **空** ✅ |
| 格式(验索引) | `git show :internal/pool/authrefresh/authrefresh_test.go \| gofmt -d` | **空** ✅ |
| 标点风格 | 逐字符统计:全角 `,` `;` `:` `(` `)` = **0**;全角句号 39 / 32 处 | 合规 ✅ |
| 编译 / 静态检查 | `go build ./...`;`go vet ./internal/pool/authrefresh/` | 通过 ✅ |
| 包的定向测试 | `go test ./internal/pool/authrefresh/ -count=1 -v` | **10 条全绿**(T2.1~T2.8 + T2.9 + T2.10)✅ |
| **变异实验(唯一一次)—— M-1** | 把清单改成 `[]string{acc.Email, acc.RefreshToken, acc.AccessToken}`(锚点命中次数 = **1**) | **T2.7 变红**,红因:`authrefresh_test.go:285: error text leaks proxy password: auth: proxy not applied (want http://user:xxxxx@127.0.0.1:18080, got "http://user:pass@127.0.0.1:18080")` ⇒ **第 3 段承重、第 2 段不承重** ✅(M-1 的护栏成立) |
| 变异还原 | `cp` pristine 副本 + `md5sum` = `3cbf8ef0fc87a4c1fd44ac805516d08f`;`git status --porcelain` | 空 ✅(**没用 `git checkout --`**) |
| 临时探针(已删) | 打印 T2.7 第 2 段的真实错误文本 | `auth: refresh: Post "http://127.0.0.1:56874/api/accounts/oauth/token": dial tcp 127.0.0.1:18080: connectex: ...` ⇒ **不带 userinfo** ✅ |
| 未做 | 重跑实施者已跑过的整套测试;重跑 P313-M8 / M9 / M11 | 按约束不做;M9 / M11 的红因是**读代码推导**的(§2.3 / §2.4) |

---

## 七、结论

- **I-1:✅ 已关闭** —— 两条用例真在守护那两条边界(逐条核过断言对象,没有空断言、没有断言错对象),
  两条变异(P313-M9 多红 T2.10 / P313-M11 红 T2.9)的红因与实现路径**自洽**。
- **新引入 Critical / Important:0 / 0** —— 本轮生产代码只加了脱敏清单里的一项 + 两段注释。
- **Minor 2 条**(M-1' 规范形态的代理 URL、M-2' T2.10 抓手偏弱)—— **加固建议**,可以入账本,
  也可以在归档时顺手改;**不影响本轮验收**。
- **要不要进 fix 轮 2:不需要** —— I-1 已关闭,剩下的都是 Minor。

**本轮 fix 可以收口。**
