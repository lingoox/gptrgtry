# P5-1 Task 1 · 修复轮 1/5 复评（范围复评）

- 被复评范围：**仅** 实现提交 `77e43be`（`internal/control/master/server.go` + `server_test.go`，+100/-3）
- 修复轮 brief：`.superpowers/sdd/2026-12-03-p5-1-node-registration-health/task-1-fix1-brief.md`
- 实现者报告：`docs/orchestration/reports/P5-1-task1-fix1-report.md`
- 上一轮评审：`docs/orchestration/reports/P5-1-task1-review.md`（提交 `3143b25`，0 Critical / 2 Important / 8 Minor）
- 复评时间：2026-12-03

---

### Fix Round 1 复评

- **I-1（心跳路径 `node_id != caller ⇒ 403` 零覆盖）：修掉 ✅**
  - 依据：新增子用例 `internal/control/master/server_test.go:126`（「正确密钥 + 别的 node_id(心跳) ⇒ 403」），配套 `server_test.go:21`（占位密钥 `testSecretB`）、`:92`（假主控多给一个 node-b）。
  - **测法有牙**：子用例先用 **node-b 自己的密钥**把它注册成活的（`:127`），再用 **node-a 的密钥**冒充 node-b 发心跳（session_id 也对得上）⇒ 护栏一旦失效，心跳会**真的成功（200，node-b 状态被刷新）**，而不是「碰巧因为节点不存在而拿到 404」。这个设计正确 —— 我上一轮特意比较过两种测法的证明力差别。
  - **我自己的实测**（仓库外副本，全链路可编译，无假红）：
    - 变异 A（把心跳那处短接成 `if req.NodeID != caller && false {`，保留 `caller` 的使用 ⇒ 避开协调方点名的「declared and not used」编译失败坑）⇒
      ```
      --- FAIL: TestServerAuth/正确密钥_+_别的_node_id(心跳)_⇒_403 (0.00s)
          server_test.go:134: 状态码 = 200, 期望 403(响应体={"ok":true,"heartbeat_interval_seconds":10} )
      ```
      **整包只有这一条子用例红**，其余全绿 ⇒ 断言精确、无连带误伤。
    - 变异 C（按协调方提醒的「整块删掉 4 行」形态，`caller` 不动）⇒ `server.go:106:2: declared and not used: caller` ⇒ **build failed**，确认那是假红，实现者选的形态是对的。

- **I-2（请求体无大小上限）：修掉 ✅（对「主控被打爆内存」这个威胁而言）**
  - 依据：`server.go:13-18`（`const maxBodyBytes = 1 << 20` + 说明「为什么」的注释）、`server.go:82`（注册路径）、`server.go:112`（心跳路径）两处 `http.MaxBytesReader(w, r.Body, maxBodyBytes)`，均在**解码前**、**鉴权后**。
  - **交付的 `server.go` 与协调方订正后的方案 §3.3 逐字一致**（我独立核对：brief 订正片段 sha1 = `1e3fe99fa25b0af3f38bc963269ed30c76a59548` = 交付文件 sha1），且订正后的片段本身 gofmt 干净。
  - **我的实测**：
    - 变异 B（删掉两处 `MaxBytesReader`）⇒ `TestServerBodyTooLarge` 的两条 400 子用例**立刻红**，红字是「状态码 = 200, 期望 400」⇒ 断言有牙（超大 body 用的是**合法 JSON**，去掉上限就真的被接受，不是假绿）。
    - 探针（我临时写在仓库外副本上的 probe，用完已删）：**超限 body ⇒ 400**，响应体是固定文案 `{"error":"请求体不是合法的 JSON 或超过大小上限"}`，**不含密钥**（注册路径与心跳路径都不含）⇒ 凭据卫生没破。
  - ⚠️ **一个需要说清的语义**：这个上限是「**读到的字节数**上限」，不是「请求体总长上限」。`json.Decoder.Decode` 只读到第一个完整 JSON 值就停 ⇒
    - 「小 JSON + 10 MiB 尾巴」⇒ **200**（尾部从未进内存，主控内存仍被限住，OOM 威胁确实被消除）；
    - 「恰好 1 MiB 的合法 JSON」⇒ 200（上限是含端点的）；
    - 「1 MiB + 1 字节的合法 JSON」⇒ **200**（多的那 1 字节没被读）。
    ⇒ **「body > 1 MiB 必 400」不严格成立**，但**「进主控内存的字节 ≤ 1 MiB」成立**。残留风险是「请求体总长不限」（连接占用时间），归 Task 3 给主控 `http.Server` 设 `ReadTimeout`/`IdleTimeout` 解决 ⇒ 见 Minor-1。

- **新引入的问题：无 Critical、无 Important。**（两条 Minor，均不阻塞）
  - **Minor-1 · 上限的语义是「读字节上限」，且错误文本把「过大」与「格式错」合并了**
    - 位置：`server.go:82` / `:112`（`http.MaxBytesReader`）、`server.go:85` / `:115`（合并后的错误文本）。
    - 证据：探针实测「小 JSON + 10 MiB 尾巴」「1 MiB + 1 字节合法 JSON」都返回 **200**；超限时错误文本恒为固定短语，客户端**无法区分**「payload 过大」和「payload 格式错」。
    - 为什么重要（有限）：**内存威胁已被消除**（尾部从不进内存），残留只是连接占用时长与错误码语义。真正兜底要靠 Task 3 的 `http.Server` 超时（`ReadTimeout`/`IdleTimeout`/`MaxHeaderBytes`）。
    - 怎么改：本轮不必改。将来可用 `errors.As(err, &mbe)` 判 `*http.MaxBytesError` ⇒ 回 **413**（并保留 400 给真·非法 JSON）；或把两种错误的文案分开。
  - **Minor-2 · 1 MiB 是写死常量，且 1 MiB 的 JSON 解码成 map 后有内存放大、并被长期保留在目录里**
    - 位置：`server.go:18`（`const`）；`protocol.go:75`（`Metrics map[string]int64`）；`registry.go:110`（目录存的是 `req.Metrics` 的引用）。
    - 说明：上限管的是**线上字节**；解码后的 map/字符串有额外开销（放大幅度是几倍量级，不是几十倍），且这份放大的结构会被**长期留在目录里**（直到下次注册覆盖）。⇒ 单节点仍能常驻占用几 MB。
    - 为什么重要（有限）：放大有界、且要占住内存必须持续发 1 MiB 的请求；要真正封死得在协议层限制 `metrics` 的**条目数**（加字段或加校验）⇒ **超出本卡边界**（协议在 `protocol.go`，本轮不许动）。
    - 怎么改：留给 P5-2（agent 侧上报什么）/ P5-4（运维侧）拍板；实现者已在顾虑 2 主动提出 ✅，与我的判断一致。

- **8 条 Minor 是否被越界改动：否 ✅**
  - 依据（不是我信报告，是查出来的）：
    - `git diff --stat 14214ee 77e43be -- internal/` ⇒ **只有** `server.go`(+15/-3) 与 `server_test.go`(+88/-2)；
    - `git diff --stat 14214ee 77e43be -- internal/control/protocol.go internal/control/master/registry.go internal/control/master/registry_test.go` ⇒ **输出为空**（M-2 / M-4 / M-6 / M-7 涉及的文件零改动）；
    - `server.go` 的改动只有 4 处：`maxBodyBytes` 常量块、注册处 `MaxBytesReader`、心跳处 `MaxBytesReader`、两处错误文本 ⇒ **M-3（`handleHealth` 走完整 `List()`，`server.go:140`）、M-5（`authenticate` 常量时间注释，`server.go:33-35`/`:46-50`）、M-1 相关（`handleList`/`NodeInfo.SessionID`）逐字未动**；
    - `server_test.go` 的改动只有 4 处：`testSecretB` 常量、`TestServerAuth` 的 secrets map、新增心跳子用例、`postRaw` + `TestServerBodyTooLarge` ⇒ **`TestProtocolJSONContract`（M-6）未动**；
    - M-8 是 brief 附六写反（协调方自己修），实现者**没动上轮报告**：`git show --stat 2165ca2` ⇒ 只新增 `P5-1-task1-fix1-report.md` 一个文件。

### Spec Compliance: ✅

- 修复轮 brief 要求的两件事都做到了，且**没有多改**：
  - I-2：照**协调方订正后的 §3.3** 逐字抄（sha1 与订正片段一致，我独立核对）+ 补 `TestServerBodyTooLarge`（`server_test.go:413`，三个子用例：注册 400 / 心跳 400 / 正常 200）⇒ 符合 brief「断言 400（不是 500、不是连接被掐断、不是读超时）」的要求 ✅。
  - I-1：在 `TestServerAuth` 里补**心跳**路径的子用例（`server_test.go:126`），且**验证了「去掉分支 ⇒ 红」**（我复现：红在新增子用例上，形态是 200 冒充成功，非编译失败、非 panic）✅。
  - brief 要求新增的变异 **P51-M10** 已做且形态正确（`&& false` 短接，避开编译失败坑）✅；实现者额外做的 P51-M11 也成立（我复现：红在 `TestServerBodyTooLarge` 的两条 400 子用例）✅。
- 边界：**只动 `server.go` + `server_test.go`** ✅（brief 允许的两个文件）；报告只新增一个文件 ✅；没碰卡片、没碰协议/registry、没引第三方依赖 ✅。
- 全局约束：占位密钥（`test-control-secret` / `test-control-secret-2`）✅；测试全离线（httptest）✅；错误文本零凭据（探针实测 400 响应体不含密钥）✅；无裸 `time.Sleep` ✅；注释中文、说「为什么」✅（新增的三处注释都解释了理由）；索引版 gofmt 干净（我核对订正片段 `gofmt -d` 为空）✅。

### Assessment

**Task quality:** Approved

**Reasoning:** 两条 Important 都真修掉了 —— 我在仓库外副本上亲自打坏验证：短接心跳护栏后**只有**新增子用例红（形态是「冒充成功 200」，证明力强），删掉两处 `MaxBytesReader` 后超大 body 立刻从 400 变 200（合法 JSON 构造，无假绿），且无编译失败/panic 的假红；上限对「进主控内存的字节 ≤ 1 MiB」这一威胁确实成立，交付的 `server.go` 与订正后的 §3.3 逐字一致。本轮**没有引入新缺陷**（仅两条不阻塞的 Minor：上限语义是「读字节」而非「体长」、以及 metrics 解码后的内存放大，二者都属协议/Task 3 层面），且 8 条 Minor **一条都没被顺手改**（protocol.go / registry.go / registry_test.go 三个文件 diff 为空，server.go 的改动只有 4 处，与 brief 允许范围严丝合缝）。
