# P4-11 修复轮 1/5 复评报告(scoped re-review)

**评审对象**:`d9321e8`(基线 `7920ab4`)—— 只修上轮报出的 **2 条 Important**
**评审范围**:① 两条 Important 是否真修掉;② 本轮有没有引入新的事实错误 / 自相矛盾 / 越界改动;③ 有没有顺手改了不该改的
**评审人**:代码评审者(只读;除本报告外未改动任何文件)
**日期**:2026-12-03

---

## 一、两条 Important 的逐条结论

### Important-1(§10.2 的 `code` 列)—— ✅ **真修掉了**

**改了什么**:两行 `400` 的 `code` 从 `unsupported_n` / `—` 改成 `null`;处置列补上 `response_format` 的 message;表下新增「`code` 列有两种来源」说明段。

**核验方式**:代码路径 + 真二进制 + curl 实测。

| 手册现在的写法(改后) | 代码里实际 | 实测 | 结论 |
|---|---|---|---|
| 400(`n` 超上限)`code` = `null` | `openai.go:171` 设了 `Code:"unsupported_n"`,但 `server.go:198` 走 `writeError(w,400,bad.Type,bad.Message)`,而 `openai.go:235-243` 的 `writeError` 只填 `Message`/`Type` ⇒ `Code any` 留零值 `nil` | `{"error":{"message":"n=11 超出上限(最多 10 张)","type":"invalid_request_error","param":null,"code":null}}` | ✅ 一致 |
| 400(请求不合法)`code` = `null`,message 含 `不支持的 response_format: "url"(只支持 b64_json)` | `openai.go:176-182` 的 `badRequest` 路径,同样丢 `Code` | `{"error":{"message":"不支持的 response_format: \"url\"(只支持 b64_json)",…,"code":null}}` | ✅ 一致 |
| 400(内容策略)`code` = `content_policy_rejected` | `errors.go:66` `codeContentPolicyRejected`;`images.go:227` 把 `oc.code` 带进 `gatewayError`;`server.go:225` `writeOutward` 写出 | 代码路径成立(未起真上游) | ✅ |
| 401 `invalid_api_key` / 403 `ip_not_allowed` / 429 `rate_limit_exceeded` / 429 `upstream_quota_exhausted` / 502 / 503 / 500 `null` | `token.go:158` / `whitelist.go:249` / `limiter.go:44` / `errors.go:68` / `errors.go:137,143,149`(`code:""` ⇒ `writeOutward` 转成 `nil`) | 401/403/429×2/503 实测逐字一致;502/500 代码路径成立 | ✅ |
| 新增说明段:「`code` 只有 `invalid_api_key` / `ip_not_allowed` / `rate_limit_exceeded` / `upstream_quota_exhausted` / `content_policy_rejected` 这五个是真会出现的」 | 全仓 `grep` 确认:这五个是**唯一**会被序列化成非 null 的 code;`unsupported_n` / `unsupported_response_format` 是死字段(设了但没人写) | — | ✅ 与代码完全对得上 |

**结论**:§10.2 的 `code` 列现在与代码/实测**逐行一致**,上轮 I-1 **已修掉**。

**遗留小瑕(新引入,归 Minor-1)**:
新增说明段的分路径枚举里**漏了 `400(内容策略拒绝)` 这一行**——它也走 `writeOutward`、也带真 code(`content_policy_rejected`),但两个 bullet 都没提到它(只枚举了 401/403/429×1 与 429 额度、502/503/500)。**结论句本身是对的**(五个 code 的清单含 `content_policy_rejected`),所以是**枚举不全**、不是结论错。

---

### Important-2(§1.1 的 `-config` 位置)—— ✅ **真修掉了**(新写的约束有一处不完整,见 Minor-2)

**改了什么**:删掉「必须排在子命令前面」,改成「`-config` 放哪都行」;补上「除 `-config` 以外的开关必须写在子命令之后」;附录 A 表下注释同步;§10.1 补一行排查条目。

**核验方式**:读 `internal/cliconf/cliconf.go:60-78` + 真二进制实测四种写法。

| 场景 | 实测 | 手册改后的写法 | 结论 |
|---|---|---|---|
| `gateway -config ok.conf token list` | 正常输出令牌行,exit 0 | 「`-config` 放哪都行 —— 子命令前面、后面都可以」 | ✅ |
| `gateway token list -config ok.conf` | 同上,exit 0 | 同上 | ✅ |
| `gateway token list -config=ok.conf` | 同上,exit 0 | — | ✅(`cliconf.go:71` 也认 `=` 形式) |
| `gateway token list --config ok.conf` | 同上,exit 0 | — | ✅(`cliconf.go:65` 也认 `--config`) |
| `gateway -addr=1.2.3.4 serve` | `error: 未知子命令 "-addr=1.2.3.4"(可用:serve / token / import / usage)`,**exit 1** | §1.1 代码块里逐字写了这行 + `← 退出码 1`;§10.1 新增行也逐字一致 | ✅ |
| 附录 A 表下注释 | — | 「遍历整条 argv 找 `-config` ⇒ **放在子命令前 / 后都可以**。但**别的开关必须写在子命令之后**(§1.1)」 | ✅ 与 `cliconf.go:60-78` / `main.go:202-244` 一致 |

**结论**:上轮 I-2 **已修掉**。全文再无「必须排在子命令前面」的说法(`grep "排在子命令"` 只剩新写的正确表述)。

**遗留小瑕(新引入,归 Minor-2)**:
新写的约束「**除 `-config` 以外的开关必须写在子命令之后**」**对 `token` 子命令不完整**——`token` 还有**二级动作**,它必须**紧跟在 `token` 后面、且在任何开关之前**:

```
$ gateway token -name ops create
error: 未知动作 "-name"(可用:create / list / revoke)      # exit 1
```

按新写的约束字面理解(`-name` 写在子命令 `token` 之后),这种写法像是允许的,但它会失败。⇒ 约束应改成「开关必须写在**子命令(及二级动作)**之后」。

---

## 二、本轮有没有引入新的事实错误 / 自相矛盾 / 越界改动

**结论:没有引入新的事实错误;没有自相矛盾;改动范围在允许范围内。**

### 1. 改动范围核对(`git show d9321e8` = **4 个 hunk,36 insertions / 5 deletions,只有 `docs/gateway-ops.md`**)

| hunk | 位置 | 是否在允许范围 |
|---|---|---|
| `-41,8 +41,21` | §1.1 命令形态(删 2 行、加 14 行) | ✅ 在范围(Important-2) |
| `-683,6 +696,7` | §10.1 新增 1 行排查条目 | ✅ 在范围(Important-2) |
| `-720,12 +734,28` | §10.2 两行 `code`/`message` + 表下新增说明段 | ✅ 在范围(Important-1) |
| `-788,7 +818,8` | 附录 A 表下注释 | ✅ 在范围(Important-2) |

⇒ **没有动 `cmd/**`、`internal/**`、卡片;没有动 §5/§6/§7/§8/§9 等其它章节。**

### 2. 有没有「顺手改了不该改的」

| 上轮的 5 条 Minor | 本轮状态 | 判定 |
|---|---|---|
| M-1(§5.1 把 worker 巡检日志与「网关已启动」的**竞态**说成确定顺序) | **未动** | ✅ 未越界(**仍未闭合**) |
| M-2(§6.2/§10.1 两条白名单校验实际**只在 `-whitelist` 非空时**才执行,手册写成无条件) | **未动** | ✅ 未越界(**仍未闭合**) |
| M-3(§10.2 漏 404 / 405 / `读请求体失败` / `response_format` 四条) | **部分修复**:`response_format` 的 message 被并进已有的 400 行(事实正确、已在修复报告里披露);**404 / 405 / `读请求体失败` 三行仍未进表** | ⚠️ 属于「顺手做的一点正确改进」,**不判为越界**;但 M-3 **未闭合** |
| M-4(§10.1 漏 `error: 未知动作 "xxx"(可用:create / list / revoke)`) | **未动** | ✅ 未越界(**仍未闭合**)—— 讽刺的是,Minor-2 指出的 `gateway token -name ops create` 失败,报的就是这条不在表里的文案 |
| M-5(§4.5/§10.1 漏 `第 N 条记录分配代理失败: ...`) | **未动** | ✅ 未越界(**仍未闭合**) |

⇒ **5 条 Minor 一条没被「顺手改掉」**;唯一搭带的改动(M-3 的一部分)是事实正确的,且已在修复报告第 209-211 行主动披露。

### 3. 自相矛盾扫描

- 全文 `-config` 出现 30 处(`grep -n '\-config'`),逐处看过:§1.1 / §2.x / §3 / §4 / §5 / §8 / §10.1 / 附录 A / 附录 B **口径一致**,没有残留「必须排在子命令前面」的说法。
- 附录 A 表下注释与 §1.1 表述一致(都写「前 / 后都可以」+「别的开关必须写在子命令之后」)。
- §10.2 表内两行 400 的 `code` 都是 `null`,与新增说明段「走 `writeError` 的一律是 `null`」自洽。
- §10.1 新增行与 §1.1 代码块的示例文案**逐字相同**,且与实测相同。

---

## 三、规格符合性 / 质量结论 / 条数

### 规格符合性:**✅**

- 交付物仍是 `docs/gateway-ops.md` 一个文件;`git show --name-only --format= d9321e8` ⇒ **只有 `docs/gateway-ops.md`**;纯文档卡约束满足。
- 卡片的「坑」清单本轮未触及,**没有回退**;上轮已落实的 11 条坑(§4 JSONL 字段表、§4.6 导完删掉、§2.2 `${NAME}`、§3.1 明文只出现一次、§7 worker 八开关、§8.1 三条口径、§9.1/§9.2 停机语义、§7.2 drain 不变量 + 建议值 +「调小会吃号」、凭据卫生)全部仍在原位。
- 验收两条仍然成立:开关 31/31 机器 diff 无差异(本轮未动附录 A 的表体);子命令表齐全。
- 仓库仍可编译、可过测:
  ```bash
  env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go build ./... && go vet ./... && go test ./... -count=1
  ```
  ⇒ **无 FAIL / 无非 ok 输出**(26 包 ok + 2 包无测试文件)。

### 质量结论:**Approved**(针对本轮这两条 Important 的修复)

两条 Important 都被**真正修掉**(不是把说法改软、不是绕开),而且没有引入新的 Critical / Important。

### 条数

| 档 | 本轮**新引入** | 上轮**仍未闭合**(累计) |
|---|---|---|
| Critical | **0** | 0 |
| Important | **0** | 0(两条已修掉) |
| Minor | **2** | **5**(其中 M-3 部分修复) |

**本轮新引入的 2 条 Minor(一句话清单)**

1. **Minor-1**(`docs/gateway-ops.md:746-757` §10.2 新增说明段)——「`code` 列有两种来源」那段的分路径枚举**漏了 `400(内容策略拒绝)` 这一行**(它也走 `writeOutward`、也带真 code `content_policy_rejected`);结论句里的五个 code 清单是对的,所以是枚举不全、不是结论错。
2. **Minor-2**(`docs/gateway-ops.md:50-56` §1.1)——新写的约束「除 `-config` 以外的开关必须写在子命令之后」**对 `token` 子命令不完整**:二级动作必须**紧跟 `token`、且在任何开关之前**;实测 `gateway token -name ops create` → `error: 未知动作 "-name"(可用:create / list / revoke)`(exit 1)⇒ 约束应改成「开关必须写在**子命令(及二级动作)**之后」。

**上轮仍未闭合的 5 条 Minor(一句话清单,已在 `docs/orchestration/deferred-minors.md` 登记)**

1. M-1 —— §5.1 把 worker 巡检日志与「网关已启动」的**竞态**说成确定顺序。
2. M-2 —— §6.2/§10.1 的两条白名单校验实际**只在 `-whitelist` 非空时**才执行,手册写成无条件。
3. M-3 —— §10.2 仍缺 **404 / 405 / `读请求体失败`** 三行(`response_format` 已并入,本条部分修复)。
4. M-4 —— §10.1 仍缺 `error: 未知动作 "xxx"(可用:create / list / revoke)`。
5. M-5 —— §4.5/§10.1 仍缺 `第 N 条记录分配代理失败: ...`。

---

## 四、我亲自跑过的核对命令

```bash
# 1) 范围:只动了一个文件
git show --stat d9321e8
git show --name-only --format= d9321e8        # ⇒ 只有 docs/gateway-ops.md
git show d9321e8 -- docs/gateway-ops.md       # ⇒ 4 个 hunk / +36 -5

# 2) 仓库仍全绿(已摘掉 OPENAI_*)
env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
  go build ./... && go vet ./... && go test ./... -count=1     # ⇒ 无 FAIL

# 3) 一致性扫描
grep -n '\-config' docs/gateway-ops.md          # 30 处,口径一致
grep -n "排在子命令\|子命令前\|子命令后\|写在子命令" docs/gateway-ops.md

# 4) 真二进制实测(临时目录 /tmp/gw2,跑完已删;未碰仓库、未提交任何产物)
go build -o /tmp/gw2/gateway.exe ./cmd/gateway
# A gateway -addr=1.2.3.4 serve
#     → error: 未知子命令 "-addr=1.2.3.4"(可用:serve / token / import / usage)  exit 1
# B gateway token list -config ok.conf      → 正常, exit 0
# C gateway -config ok.conf token list      → 正常, exit 0
# F gateway token list -config=ok.conf      → 正常, exit 0
# G gateway token list --config ok.conf     → 正常, exit 0
# D gateway token -name ops create          → error: 未知动作 "-name"(可用:create / list / revoke)  exit 1
# E gateway token create -name ops           → id/secret/created_at 三行, exit 0
# 起真网关 + curl:n=11 / prompt 空 / 坏 JSON / 坏 model / 坏 response_format / 无 Authorization
#   → 全部 "code":null,message 与手册逐字一致;401 → "code":"invalid_api_key"
```

**临时探针已清理**:`/tmp/gw2`(二进制 + 3 个 db + 日志)已 `rm -rf`,工作区无残留,未提交任何产物。

---

## 五、边界说明

- 本轮是**范围复评**:只判两条 Important 的修复与本轮改动的副作用;上轮已确认无误的部分不重查(除受影响处)。
- 全程**只读**:未修改 `docs/gateway-ops.md`、`cmd/**`、`internal/**`、卡片与任何既有报告;唯一新增文件是本报告 `docs/orchestration/reports/P4-11-fix1-review.md`。
- 未对「建议加更多内容」类主观扩写提要求;上文只列事实错误 / 约束未落实 / 编造 / 越界改动。
