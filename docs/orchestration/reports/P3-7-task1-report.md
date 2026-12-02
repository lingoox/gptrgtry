# P3-7 Task 1 报告 —— 存储层的有界查询 `ListCandidates`

- **卡片**：`docs/orchestration/tasks/P3-7.md`
- **需求书**：`.superpowers/sdd/2026-12-02-p3-7-dynamic-loading/task-1-brief.md`
- **提交 SHA**：`231b88f`（`feat(pool): 存储层加有界候选查询 ListCandidates —— 别再每次取号全量载入`）
- **状态**：DONE

---

## 一、改了哪些文件、每一处改动的**为什么**

### 1. `internal/pool/store.go`（+11 行）

在 `Store` 接口的「账号」那一段、`ListAccounts` **后面**加了 `ListCandidates` 方法 + 契约注释。

**为什么**：
- L2 拍板：存储层要提供一条**有界**查询，把「被用得最少的号先出去」这条轮换规则**下推到 SQL**，
  而不是让调度器把整张表读进内存再排一遍。
- 契约注释必须写清三件事，否则下游（Task 2 的 `Loader`）会用错：
  ① **只返回 fresh**；② 排序 `(used_count ASC, id ASC)`；③ **`limit <= 0` 表示不限**。
- 注释里专门写了「为什么需要它」（调度器以前每次取号都 `ListAccounts` ⇒ **全量载入**），
  按全局约束「注释说『为什么』，不只说『是什么』」。
- ⚠️ **签名不能改**（Task 2 的加载器依赖它）：
  `ListCandidates(ctx context.Context, limit int) ([]Account, error)`。

### 2. `internal/pool/sqlite/sqlite.go`（+32 行）

在 `ListAccounts` 后面实现 `ListCandidates`（照抄 brief §二 的参考实现）。

**为什么这样写**：
- 复用包里现成的 `accountColumns` 与 `scanAccount`（`ListAccounts` 就在用）——
  **不另写一个**，否则列清单与扫描逻辑会漂。
- `LIMIT ?` 只在 `limit > 0` 时拼 ⇒ `limit <= 0` = 不限（这条被 M4 变异钉住）。
- 错误文本只有「列候选账号 / 扫描候选账号行 / 遍历候选账号行」这类**动作名**，
  **不含邮箱、不含 token**（L11）。

### 3. `internal/pool/sqlite/sqlite_test.go`（+209 行）

补 T1.1~T1.6 共 **6 条**测试 + 4 个测试辅助函数。包名仍是 **`package sqlite`**（沿用文件原包名，
见 §五「与方案不一致的地方」）。

**辅助函数**（都是测试内部用，不进生产代码）：
- `insertWithStatus` —— 造**非 fresh** 的号（冷却中/被封禁），T1.1 需要；
- `setUsedCount` —— 靠**公开原语** `IncrementUsed` 累加 `used_count`（不用裸 SQL），
  T1.2 需要能控制「被用过几次」；
- `idsOf` —— 候选列表 ⇒ id 列表，便于断言**顺序**；
- `idsEqual` —— id 列表逐个比较（顺序也要一样）。

### 4. `docs/orchestration/reports/P3-7-task1-report.md`（本文件）

按 brief「回给协调方的东西」的要求写。

---

## 二、每条测试：**测试名 + 断言的是什么**

全部在 `internal/pool/sqlite/sqlite_test.go`，包名 `package sqlite`，全部离线（只用本地临时 SQLite 文件，
不访问任何真实域名）。

| # | 测试名 | 断言的是什么 |
|---|---|---|
| T1.1 | `TestListCandidates_OnlyFresh` | 造 3 个 `fresh` + 1 个 `cooldown` + 1 个 `banned` ⇒ 返回的**只有那 3 个 fresh**（逐个比 id 列表），且返回的每条 `Status == fresh`。**为什么重要**：非 fresh 的号混进候选 ⇒ 调度器拿它去「试领」时被 UPDATE 里的 `status='fresh'` 守卫挡掉 ⇒ 白白浪费一次取号机会。 |
| T1.2 | `TestListCandidates_OrdersByUsedCountThenID` | 插入顺序**刻意**让 `used_count` 最小的号拿到**最大的 id**（used0→id4、used1a→id2、used1b→id3、used3→id1）。期望顺序 `[used0, used1a, used1b, used3]` = `(used_count ASC, id ASC)`。**为什么这么排**：只按 id 排、或只按 `used_count` 排（并列时不排 id）的实现都会被立刻抓出来。 |
| T1.3 | `TestListCandidates_RespectsLimit` | 5 个 fresh、`limit=2` ⇒ **只回 2 条**，且必须是**排序后的前两条**（`used_count` 相同 ⇒ id 小的在前）。这就是「有界」两个字的全部含义。 |
| T1.4 | `TestListCandidates_LimitNonPositiveMeansUnlimited` | 5 个 fresh，分别用 `limit=0` 与 `limit=-1` ⇒ **各回全部 5 条**。**为什么重要**：把 `limit<=0` 当成「返回 0 条」⇒ 调用方一个号都取不到。 |
| T1.5 | `TestListCandidates_EmptyPool` | 空表 ⇒ 返回**空**（`len == 0`）且**不报错**。 |
| T1.6 | `TestListCandidates_ExcludesLeasedAccounts` | 3 个 fresh，先用 `AcquireLease` 真领走一个（⇒ 状态变 `in_use`）⇒ 候选里**不含**被领走的那个 id、每条 `Status == fresh`、条数 == 2。**与 T1.1 的区别**：T1.1 造的是「本来就不是 fresh」，这条造的是「**刚被领走**」的号。 |

**辅助断言**：所有测试都不 `time.Sleep`；租约到期用固定时钟（`baseTime` / `newStoreClocked`），
符合全局约束「测试不要 `time.Sleep`」。

**结果**：6 条全绿。

---

## 三、变异自证（M1~M4）—— 逐条证据

### 做法（照 brief §六 的坑位）

- **还原不用 `git checkout --`**：本卡这三个文件本次都改过，`git checkout --` 会把本次改动一起退掉。
  ⇒ 动手前先 `cp` 出 pristine 副本（`C:\Users\admin\AppData\Local\Temp\p3-7-task1\*.pristine`），
  改完 `cp` 回去，**用 `md5sum` 校验还原到位**。
- **变异脚本打印 anchor 命中次数，≠1 时中止**（账本 M234）：
  ⚠️ 本仓 `core.autocrlf=true`，工作区是 CRLF、索引是 LF。
  ⇒ 变异脚本把 anchor 编成**与行尾无关**的正则（`\r?\n` 连接各行），**anchor 不带行尾**，
  并在每次替换前 `re.findall` 数命中次数、打印、≠1 立即 `exit(1)`。
- 每条变异都**从 pristine 副本出发**（脚本内部先读 pristine 再写目标）⇒ 变异之间互不污染。
- 每条变异除了跑「期望变红的那条测试」，还跑了**整个 `internal/pool/sqlite` 包的全量测试**，
  用来证明这条变异**只**打红该打红的那条（判别力够、没把无关测试卷进来）。

### pristine 副本的 md5（还原基准）

```
deed25b1a46b5b993bc7e17bca65d5ad *internal/pool/store.go
deed25b1a46b5b993bc7e17bca65d5ad */c/Users/admin/AppData/Local/Temp/p3-7-task1/store.go.pristine
58a724c2c90cb300dd1e986282d0e8c1 *internal/pool/sqlite/sqlite.go
58a724c2c90cb300dd1e986282d0e8c1 */c/Users/admin/AppData/Local/Temp/p3-7-task1/sqlite.go.pristine
aeff524a2e300dc4e38fb37becf2bfa1 *internal/pool/sqlite/sqlite_test.go
aeff524a2e300dc4e38fb37becf2bfa1 */c/Users/admin/AppData/Local/Temp/p3-7-task1/sqlite_test.go.pristine
```

---

### M1 —— 去掉 `WHERE status='fresh'`

**怎么改的**：把 SQL 里的
`FROM accounts WHERE status = 'fresh' ORDER BY used_count ASC, id ASC`
改成
`FROM accounts ORDER BY used_count ASC, id ASC`。

```
[M1] anchor = "FROM accounts WHERE status = 'fresh' ORDER BY used_count ASC, id ASC"
[M1] anchor 命中次数 = 1
[M1] 已写入变异实现: ...\internal\pool\sqlite\sqlite.go
```

**哪个测试红了**：`TestListCandidates_OnlyFresh`、`TestListCandidates_ExcludesLeasedAccounts`（两条都红）。

**红因**（非 fresh 的号出现在结果里）：

```
=== RUN   TestListCandidates_OnlyFresh
    sqlite_test.go:1893: 候选 id = [1 2 3 4 5],想要 [1 2 3]
    sqlite_test.go:1897: 候选里的账号 id=4 status = "cooldown",想要 "fresh"
    sqlite_test.go:1897: 候选里的账号 id=5 status = "banned",想要 "fresh"
--- FAIL: TestListCandidates_OnlyFresh (0.07s)
=== RUN   TestListCandidates_ExcludesLeasedAccounts
    sqlite_test.go:2014: 已领走的账号 id=1 出现在候选里
    sqlite_test.go:2017: 候选里的账号 id=1 status = "in_use",想要 "fresh"
    sqlite_test.go:2021: 候选数 = 3,想要 2(领走了一个)
--- FAIL: TestListCandidates_ExcludesLeasedAccounts (0.07s)
FAIL	gptrgtry/internal/pool/sqlite	1.292s
```

**整包全量**（证明只打红该打红的）：

```
--- FAIL: TestListCandidates_OnlyFresh (0.08s)
--- PASS: TestListCandidates_OrdersByUsedCountThenID (0.09s)
--- PASS: TestListCandidates_RespectsLimit (0.08s)
--- PASS: TestListCandidates_LimitNonPositiveMeansUnlimited (0.08s)
--- PASS: TestListCandidates_EmptyPool (0.06s)
--- FAIL: TestListCandidates_ExcludesLeasedAccounts (0.12s)
FAIL	gptrgtry/internal/pool/sqlite	5.324s
```

**怎么确认还原到位**：

```
[restore] internal/pool/store.go                   pristine=deed25b1a46b5b993bc7e17bca65d5ad worktree=deed25b1a46b5b993bc7e17bca65d5ad OK
[restore] internal/pool/sqlite/sqlite.go           pristine=58a724c2c90cb300dd1e986282d0e8c1 worktree=58a724c2c90cb300dd1e986282d0e8c1 OK
[restore] internal/pool/sqlite/sqlite_test.go      pristine=aeff524a2e300dc4e38fb37becf2bfa1 worktree=aeff524a2e300dc4e38fb37becf2bfa1 OK
[restore] 全部还原到位(md5 一致)
```

---

### M2 —— `ORDER BY used_count ASC, id ASC` 改成 `ORDER BY id`

**怎么改的**：把排序子句改成 `ORDER BY id`。

```
[M2] anchor = 'ORDER BY used_count ASC, id ASC'
[M2] anchor 命中次数 = 1
[M2] 已写入变异实现: ...\internal\pool\sqlite\sqlite.go
```

**哪个测试红了**：`TestListCandidates_OrdersByUsedCountThenID`。

**红因**（顺序不对 —— 被用得多的排到前面去了）：

```
=== RUN   TestListCandidates_OrdersByUsedCountThenID
    sqlite_test.go:1927: 候选 id = [1 2 3 4],想要 [4 2 3 1]
--- FAIL: TestListCandidates_OrdersByUsedCountThenID (0.06s)
FAIL	gptrgtry/internal/pool/sqlite	1.220s
```

**整包全量**：

```
--- PASS: TestListCandidates_OnlyFresh (0.02s)
--- FAIL: TestListCandidates_OrdersByUsedCountThenID (0.03s)
--- PASS: TestListCandidates_RespectsLimit (0.02s)
--- PASS: TestListCandidates_LimitNonPositiveMeansUnlimited (0.02s)
--- PASS: TestListCandidates_EmptyPool (0.02s)
--- PASS: TestListCandidates_ExcludesLeasedAccounts (0.02s)
FAIL	gptrgtry/internal/pool/sqlite	3.984s
```

**怎么确认还原到位**：同 M1 的 `[restore]` 输出，三个文件 md5 全部 `OK`（`sqlite.go` = `58a724c2…`）。

---

### M3 —— `ListCandidates` 忽略 `limit`（不拼 `LIMIT`）

**怎么改的**：删掉整块「拼 `LIMIT ?`」的代码（`if limit > 0 { query += …; args = append(…) }`）。
anchor 是**多行**的 ⇒ 脚本用 `\r?\n` 连接各行做匹配（CRLF 工作区照样命中 1 次）。

```
[M3] anchor = '\tif limit > 0 {\n\t\tquery += ` LIMIT ?`\n\t\targs = append(args, limit)\n\t}'
[M3] anchor 命中次数 = 1
[M3] 已写入变异实现: ...\internal\pool\sqlite\sqlite.go
```

**哪个测试红了**：`TestListCandidates_RespectsLimit`。

**红因**（返回条数超过 limit —— 把整表拉回来了）：

```
=== RUN   TestListCandidates_RespectsLimit
    sqlite_test.go:1946: 候选数 = 5,想要 2(limit=2)
--- FAIL: TestListCandidates_RespectsLimit (0.07s)
FAIL	gptrgtry/internal/pool/sqlite	1.205s
```

**整包全量**：

```
--- PASS: TestListCandidates_OnlyFresh (0.08s)
--- PASS: TestListCandidates_OrdersByUsedCountThenID (0.10s)
--- FAIL: TestListCandidates_RespectsLimit (0.07s)
--- PASS: TestListCandidates_LimitNonPositiveMeansUnlimited (0.08s)
--- PASS: TestListCandidates_EmptyPool (0.05s)
--- PASS: TestListCandidates_ExcludesLeasedAccounts (0.07s)
FAIL	gptrgtry/internal/pool/sqlite	5.435s
```

**怎么确认还原到位**：同 M1 的 `[restore]` 输出，三个文件 md5 全部 `OK`。

---

### M4 —— `limit > 0` 改成 `limit >= 0`

**怎么改的**：把 `if limit > 0 {` 改成 `if limit >= 0 {`。

```
[M4] anchor = 'if limit > 0 {'
[M4] anchor 命中次数 = 1
[M4] 已写入变异实现: ...\internal\pool\sqlite\sqlite.go
```

**哪个测试红了**：`TestListCandidates_LimitNonPositiveMeansUnlimited`。

**红因**（`limit=0` 时返回 0 条，而不是全部）：

```
=== RUN   TestListCandidates_LimitNonPositiveMeansUnlimited
    sqlite_test.go:1973: limit=0 时候选数 = 0,想要 5(<=0 表示不限)
--- FAIL: TestListCandidates_LimitNonPositiveMeansUnlimited (0.08s)
FAIL	gptrgtry/internal/pool/sqlite	1.405s
```

**整包全量**：

```
--- PASS: TestListCandidates_OnlyFresh (0.08s)
--- PASS: TestListCandidates_OrdersByUsedCountThenID (0.10s)
--- PASS: TestListCandidates_RespectsLimit (0.08s)
--- FAIL: TestListCandidates_LimitNonPositiveMeansUnlimited (0.08s)
--- PASS: TestListCandidates_EmptyPool (0.05s)
--- PASS: TestListCandidates_ExcludesLeasedAccounts (0.07s)
FAIL	gptrgtry/internal/pool/sqlite	5.491s
```

**怎么确认还原到位**：同 M1 的 `[restore]` 输出，三个文件 md5 全部 `OK`。

---

### 变异自证小结

| 变异 | anchor 命中次数 | 变红的测试 | 红因 | 还原 |
|---|---|---|---|---|
| M1 | 1 | T1.1、T1.6 | 非 fresh 的号出现在候选里 | md5 一致 ✓ |
| M2 | 1 | T1.2 | 顺序不对（`[1 2 3 4]` vs `[4 2 3 1]`） | md5 一致 ✓ |
| M3 | 1 | T1.3 | 返回 5 条 > limit=2 | md5 一致 ✓ |
| M4 | 1 | T1.4 | `limit=0` 返回 0 条（而不是 5 条） | md5 一致 ✓ |

四条全部**真跑**、全部**真红**、全部**还原到位**（md5 逐文件校验通过）。

---

## 四、验收命令与结果

```
$ go build ./...            # BUILD OK
$ go vet ./...              # VET OK
$ go test ./... -count=1    # 全部 ok（22 个包，无 FAIL）
```

格式（**看索引**，不是工作区）：

```
$ git show :internal/pool/store.go | gofmt -d          # 空
$ git show :internal/pool/sqlite/sqlite.go | gofmt -d  # 空
$ git show :internal/pool/sqlite/sqlite_test.go | gofmt -d  # 空
```

提交（**显式路径**，没有 `git add -A`）：

```
$ git add internal/pool/store.go internal/pool/sqlite/sqlite.go internal/pool/sqlite/sqlite_test.go
$ git commit -m "feat(pool): 存储层加有界候选查询 ListCandidates —— 别再每次取号全量载入

Co-Authored-By: Claude Code <noreply@anthropic.com>" -- internal/pool/store.go internal/pool/sqlite/sqlite.go internal/pool/sqlite/sqlite_test.go
[worktree-feature+p2-imgapi-fingerprint-templates 231b88f] ...
 3 files changed, 252 insertions(+)
```

⚠️ 临时辅助工具（`mutate.py` / `restore.py` / pristine 副本）**全部放在仓库外**
（`C:\Users\admin\AppData\Local\Temp\p3-7-task1\`），**没有进仓库、没有提交**。
另有一个临时查查询计划的测试文件（`zz_tmp_explain_test.go`），**已删除**，`git status` 干净。

---

## 五、与方案**不一致**的地方（请协调方裁定）

1. **§五 说 Task 1 的测试文件包名是 `sqlite`，而「Global Constraints」那条写的是「本卡的测试文件必须是 `package pool_test`」。**
   - 我的处理：**按 §五 写 `package sqlite`**（该文件原本就是 `package sqlite`；brief §五 表格里明确标注
     「`internal/pool/sqlite/sqlite_test.go`（**包名 `sqlite`**）」）。
   - 理由：`package pool_test` 那条约束针对的是 **`internal/pool` 包**的测试（同包测试再 import sqlite ⇒ import cycle）。
     Task 1 的测试文件在 `internal/pool/sqlite` 包内、**不 import sqlite 自身**，不存在 import cycle。
   - 结论：**不是真的冲突**，是 Global Constraints 那句话的适用范围写宽了。**没有偷偷改方案。**

2. **brief §六 的标题写「**九条**都要自己跑」，但表里实际列了 **M1~M12 十二条**。**
   - 我的处理：**只跑 M1~M4**（brief 明写「本 Task 的变异自证是 **M1、M2、M3、M4** 四条」；M5~M12 属 Task 2）。

3. **实现注释里「内存与 I/O 都与账号总数无关」这句话，**只在 Go 侧成立**，DB 侧不成立**（见 §六-1）。
   - 我**照抄了 brief §二 的原注释**，没有自行改写；这里如实登记，由协调方裁定要不要改文案或补索引。

4. **`docs/orchestration/deferred-minors.md`（账本）我没动。**
   - 理由：账本 M181 的裁定写明「**账本是协调方的职责，实施者不该去改**」；
     brief §七 第 4 条也把登记放在「交给下游的义务」里，且 Task 1 的 Files 只列了三个代码文件。
   - 本 Task **没有发现新的 Minor**（没有踩到 brief 之外的坑），所以也没有可登记项。
     账本里两条「P3-7 / P4-1 要认」的条目（M182 的 `proxy_identity` 为空串、另一条在 3622 行）
     讲的是**建客户端/代理分配器**的事，与 Task 1 的存储层无关，我没有认领。

---

## 六、我**没有验证**、但觉得有风险的地方

1. **⚠️ DB 侧的 I/O 仍然是 O(账号数)，只有 Go 侧内存被有界化了。**
   用 `EXPLAIN QUERY PLAN` 实测（临时测试已删）：

   ```
   SEARCH accounts USING INDEX idx_accounts_status (status=?)
   USE TEMP B-TREE FOR ORDER BY
   ```

   ⇒ SQLite 仍然把**所有 fresh 行**取出来做临时 B 树排序，**然后**才截 `LIMIT`。
   `internal/pool/sqlite/schema_index.sql` 里只有 `idx_accounts_status ON accounts(status)`，
   **没有** `(status, used_count, id)` 这样的复合索引。

   - 本卡的目标（规格 §7「**单次取号加载进内存的账号数上界**」）**是达到了**：
     Go 侧只拿到 N 行、只占 N 个 `pool.Account` 的内存。
   - 但 brief §二 注释里那句「**内存与 I/O 都与账号总数无关**」**只在 Go 侧成立**；
     DB 侧的扫描/排序代价仍随账号总数增长（账号池上千个号时，一次取号的 SQLite 侧开销不会明显变小）。
   - **建议**（**未实现，超出本 Task 范围**）：给 `schema_index.sql` 加一条复合索引
     `CREATE INDEX IF NOT EXISTS idx_accounts_status_used ON accounts(status, used_count, id);`
     —— 那样 ORDER BY 就能直接走索引、临时 B 树也可以省掉。
     **是否要做、放在哪张卡，请协调方裁定**（改 schema 属于存储层变更，可能影响 P3-5 的导入与 P5-1 的 Postgres 迁移）。

2. **没有并发压测。** T1.x 全是单线程；`ListCandidates` 在事务内（Task 2 的 `Loader` 会在
   `WithTx` 回调里调它）能不能**不挂死**，本卡没验 —— 那正是 Task 2 的 L4 硬约束，
   要在 Task 2 里验（brief §五 T2.10 附近已经写了「跑一次接上 `Loader` 的取号，不能挂住」）。

3. **（已核实，无风险）`ORDER BY used_count` 的 NULL 语义。**
   读 `internal/pool/sqlite/schema.sql` 确认：`used_count INTEGER NOT NULL DEFAULT 0`、
   `status TEXT NOT NULL` ⇒ `used_count` **不可能是 NULL**，
   SQLite 的「NULL 排最前」那个坑**不存在**。（此项已核实，不是风险项。）

4. **`status = 'fresh'` 用的是字面量而不是 `pool.StatusFresh` 常量。**
   这是**沿用包里既有写法**（`candidateIDs` / `claimAccount` 也是字面量），保持一致；
   但也意味着 `pool.StatusFresh` 哪天改名、SQL 里的字面量不会跟着变。
   本卡**没有**改这个（属于存储层一致性重构，超出范围）。

5. **没有测 `limit` 极大值（比如 `limit = math.MaxInt`）** —— SQLite 的 `LIMIT ?` 传一个超大整数不报错，
   但没专门测过。

---

## 七、交给下游的提醒

- **Task 2 依赖的签名**（**不能改**）：
  ```go
  ListCandidates(ctx context.Context, limit int) ([]pool.Account, error)  // 实现侧
  // 接口侧
  ListCandidates(ctx context.Context, limit int) ([]Account, error)          // pool.Store
  ```
- 语义备忘：`limit <= 0` ⇒ **不限**（不是「不要」）；返回**只有 fresh**；按 `(used_count ASC, id ASC)` 排。
- Task 2 的 `Loader` 只取结果里的 `a.ID`；候选顺序即领用顺序（被用得最少的先出去）。

---
---

# 修复轮 1（评审 5 条 + 新要求 2 条）

- **提交 SHA**：`9ff4fb6`（`fix(pool): 候选查询补复合索引 + 扫描代码去重 —— DB 侧才真正有界`）
- **改动文件**：`internal/pool/sqlite/sqlite.go`、`internal/pool/sqlite/sqlite_test.go`、
  `internal/pool/sqlite/schema_index.sql`
  ⚠️ **`internal/pool/store.go` 本轮一个字没动**（接口签名不变，Task 2 依赖它）。
- **未碰**：`internal/pool/loader.go`、`internal/pool/lease.go`、`internal/pool/quota.go`、`internal/pool/import.go`。

---

## 一、M237 —— 补复合索引（**最重要的一条**）

**位置**：`internal/pool/sqlite/schema_index.sql`

**怎么改的**：在原有的 `idx_accounts_status` 之后**追加**（照抄 brief §2.1 的原文，含注释）：

```sql
-- 取号时按 status 过滤 —— 没有这个索引,账号池一大就退化成全表扫。
CREATE INDEX IF NOT EXISTS idx_accounts_status ON accounts(status);

-- 候选查询要「按 (used_count, id) 排」—— 光有 idx_accounts_status 仍要先把所有 fresh 行
-- 排一遍(temp b-tree)再截 LIMIT,DB 侧还是 O(账号数)。
CREATE INDEX IF NOT EXISTS idx_accounts_status_used ON accounts(status, used_count, id);
```

**为什么这样就够**：`CREATE INDEX IF NOT EXISTS` 是**幂等**的，而 `Open` **每次都会执行** `schema_index.sql`
⇒ **既有库下次 `Open` 就自动补上索引**，不需要迁移脚本。

### 验证：`EXPLAIN QUERY PLAN`（**证据，不是断言**）

用**临时**测试跑一次，跑完即删（文件不进仓库）。查询就是 `ListCandidates` 的那条 SQL：

```sql
EXPLAIN QUERY PLAN
SELECT id FROM accounts WHERE status = 'fresh' ORDER BY used_count ASC, id ASC LIMIT 5
```

**改之前**（只有 `idx_accounts_status`）：

```
plan: SEARCH accounts USING INDEX idx_accounts_status (status=?)
plan: USE TEMP B-TREE FOR ORDER BY
```

**改之后**（补了复合索引）：

```
plan: SEARCH accounts USING COVERING INDEX idx_accounts_status_used (status=?)
```

⇒ **`USE TEMP B-TREE FOR ORDER BY` 不再出现**，而且变成了 **COVERING INDEX**
（索引自带 `(status, used_count, id)` 的顺序 ⇒ ORDER BY 直接走索引，SQLite 连临时 B 树都不用建）。
这正是原报告 §六-1 指出的风险点，本轮**已修掉**。

⚠️ 按 brief §2.1，这条**没有写成断言**（SQLite 各版本的查询计划文本会变）——
只当**证据**贴在这里；测试里只断言「索引存在且列顺序对」（T1.7）。

---

## 二、M238 —— 改准那句**不实**的注释

**位置**：`internal/pool/sqlite/sqlite.go` 的 `ListCandidates` 注释。

**怎么改的**：照抄 brief §二 的**新代码块**里的注释，把「Go 侧」与「DB 侧」分开，并写明**依赖复合索引**：

```go
// ⚠️ **有界**:limit > 0 时 SQL 里带 LIMIT ⇒ **Go 侧**只有 limit 行进内存,
// 与账号总数无关。
//
// ⚠️ **DB 侧要靠索引**:只有 `idx_accounts_status(status)` 的话,SQLite 会把
// **所有 fresh 行**取出来做**临时 B 树排序**再截 LIMIT ⇒ DB 侧仍是 O(账号数)。
// 所以 schema_index.sql 里必须有复合索引 **(status, used_count, id)** ——
// 有了它,ORDER BY 直接走索引,不用临时 B 树,读取量也只到 limit 行。
// (实测证据:EXPLAIN QUERY PLAN 里 **不该再出现** `USE TEMP B-TREE FOR ORDER BY`)
```

**为什么**：原注释写的是「**内存与 I/O 都与账号总数无关**」——
「I/O」那半句在 DB 侧是**假的**（SQLite 仍要把所有 fresh 行取出来排），
会误导后来人以为加个 `LIMIT` 就够了。

---

## 三、M239 —— 扫描代码去重（抽 `scanAccountRows`）

**位置**：`internal/pool/sqlite/sqlite.go`

**怎么改的**：`ListAccounts` 与 `ListCandidates` 里那段
`rows.Next() → scanAccount → rows.Err() → append` **逐字相同** ⇒ 抽成包内 helper
（照抄 brief §二 的新代码块）：

```go
func scanAccountRows(rows *sql.Rows, errPrefix string) ([]pool.Account, error) {
	out := make([]pool.Account, 0, 8)
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, fmt.Errorf("扫描%s行: %w", errPrefix, err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历%s行: %w", errPrefix, err)
	}
	return out, nil
}
```

两个方法共用，`defer rows.Close()` **留在调用方**：

```go
// ListAccounts
	defer rows.Close()
	return scanAccountRows(rows, "账号")

// ListCandidates
	defer rows.Close()
	return scanAccountRows(rows, "候选账号")
```

**错误文案与改之前**逐字一致（`fmt.Errorf("扫描%s行: %w", errPrefix, err)` 正好还原它们）：

| 调用方 | errPrefix | 扫描失败文案 | 遍历失败文案 | 查询失败文案 |
|---|---|---|---|---|
| `ListAccounts` | 「账号」 | `扫描账号行: …` | `遍历账号行: …` | `列账号: …` |
| `ListCandidates` | 「候选账号」 | `扫描候选账号行: …` | `遍历候选账号行: …` | `列候选账号: …` |

⇒ **错误文本里仍然只有动作名，没有邮箱/token/任何行内容**（L11 不变）。

---

## 四、M240 —— 测试里两个插号 helper 重复

**位置**：`internal/pool/sqlite/sqlite_test.go`

**问题**：`insertFresh` 与 `insertWithStatus` 除了 `Status` 之外**逐字相同**。

**怎么改的**：**只留一个插号 helper** —— 删掉 `insertFresh`，
保留 `insertWithStatus(t, st, email string, status pool.Status)`（状态是**参数**），
并把文件里**全部 58 个** `insertFresh(t, st, X)` 调用点改成
`insertWithStatus(t, st, X, pool.StatusFresh)`。

- 脚本化替换（正则 `insertFresh\(t, st, ([^)]*)\)`），命中 58 处、替换后残留 0 处；
- 替换完 `go build` / `go vet` / `go test ./... -count=1` **全绿**（全文件 58 个调用点都验过）。

**顺带自查发现并修掉的同类问题**（本轮我自己引入的）：
我先前为 T1.7 写了 `idsEqualStrings`，它与已有的 `idsEqual` **又是逐字重复** ⇒
一并删掉两个 helper，改用**标准库** `slices.Equal`（Go 1.21+），零重复。

---

## 五、M241 —— 报告里的账本路径写错了

**位置**：本报告 §五-4

**怎么改的**：`internal/pool/deferred-minors.md` ⇒ **`docs/orchestration/deferred-minors.md`**（只改这一处）。

---

## 六、新要求：T1.7 `TestListCandidates_CompositeIndexExists`

**断言的是什么**：

1. `sqlite_master` 里存在 `type='index' AND name='idx_accounts_status_used'` 的索引；
2. 该索引的**列顺序**是 `(status, used_count, id)`（用 `PRAGMA index_info` 查）。

**为什么要有这条**：索引一没，**DB 侧就退回 O(账号数)**，而**查询结果完全一样**
（只是慢一点）⇒ 索引没了**不会**让任何现有测试变红 ⇒ 必须有这条**专门**钉住它。
列顺序也一起钉：顺序错了 `ORDER BY` 就走不上索引（名字对、列错 ⇒ 等于没建）。

⚠️ 按 brief §2.1，**不断言查询计划**（版本间文本会变）—— 只断言「索引存在且列对」。

**结果**：绿。

---

## 七、新要求：M4b 变异（删掉复合索引 ⇒ T1.7 必须红）

**怎么改的**：把 `schema_index.sql` 里的
`CREATE INDEX IF NOT EXISTS idx_accounts_status_used ON accounts(status, used_count, id);`
整行删掉。

```
[M4b] M4b 删掉 schema_index.sql 里的复合索引 idx_accounts_status_used
[M4b] target = ...\internal\pool\sqlite\schema_index.sql
[M4b] anchor = 'CREATE INDEX IF NOT EXISTS idx_accounts_status_used ON accounts(status, used_count, id);'
[M4b] anchor hit count = 1
[M4b] mutation written: ...\internal\pool\sqlite\schema_index.sql
```

**哪个测试红了**：`TestListCandidates_CompositeIndexExists`（**只有它**红）。

**红因**（索引不存在）：

```
    sqlite_test.go:2034: 查 sqlite_master 里的复合索引 idx_accounts_status_used: sql: no rows in result set
--- FAIL: TestListCandidates_CompositeIndexExists (0.05s)
FAIL	gptrgtry/internal/pool/sqlite	1.386s
```

**整包全量**（证明只打红该打红的）：

```
--- PASS: TestListCandidates_OnlyFresh (0.02s)
--- PASS: TestListCandidates_OrdersByUsedCountThenID (0.03s)
--- PASS: TestListCandidates_RespectsLimit (0.03s)
--- PASS: TestListCandidates_LimitNonPositiveMeansUnlimited (0.03s)
--- PASS: TestListCandidates_EmptyPool (0.02s)
--- PASS: TestListCandidates_ExcludesLeasedAccounts (0.03s)
--- FAIL: TestListCandidates_CompositeIndexExists (0.02s)
FAIL	gptrgtry/internal/pool/sqlite	3.485s
```

**怎么确认还原到位**（pristine 副本 + `cp` 回去 + md5 校验，**不用 `git checkout --`**）：

```
[restore] internal/pool/store.go                   pristine=deed25b1a46b5b993bc7e17bca65d5ad worktree=deed25b1a46b5b993bc7e17bca65d5ad OK
[restore] internal/pool/sqlite/sqlite.go           pristine=bd57dea36988efc592102e35d01ce668 worktree=bd57dea36988efc592102e35d01ce668 OK
[restore] internal/pool/sqlite/sqlite_test.go      pristine=49aeebe4e82fd476d9393efa2e2ed5e5 worktree=49aeebe4e82fd476d9393efa2e2ed5e5 OK
[restore] internal/pool/sqlite/schema_index.sql    pristine=c2a51f0ab44322fc4d0d78bb105d2bab worktree=c2a51f0ab44322fc4d0d78bb105d2bab OK
[restore] all restored (md5 matches)
```

---

## 八、修复轮 1 的变异自证汇总（M1~M4b 五条，**全部重跑**）

⚠️ 本轮 `sqlite.go` 变了（抽了 helper），所以 **M1~M4 全部重跑**，不是沿用上一轮的证据。

| 变异 | anchor 命中次数 | 变红的测试 | 红因（关键输出） | 还原 |
|---|---|---|---|---|
| M1 | 1 | T1.1、T1.6 | `候选 id = [1 2 3 4 5],想要 [1 2 3]`；`已领走的账号 id=1 出现在候选里` | md5 一致 ✓ |
| M2 | 1 | T1.2 | `候选 id = [1 2 3 4],想要 [4 2 3 1]` | md5 一致 ✓ |
| M3 | 1 | T1.3 | `候选数 = 5,想要 2(limit=2)` | md5 一致 ✓ |
| M4 | 1 | T1.4 | `limit=0 时候选数 = 0,想要 5(<=0 表示不限)` | md5 一致 ✓ |
| M4b | 1 | T1.7 | `查 sqlite_master 里的复合索引 idx_accounts_status_used: sql: no rows in result set` | md5 一致 ✓ |

**每条变异的整包全量结果**（证明只打红该打红的那条，其余仍绿）：

- M1：`--- FAIL: TestListCandidates_OnlyFresh` + `--- FAIL: TestListCandidates_ExcludesLeasedAccounts`，其余 5 条 `--- PASS`
- M2：只有 `--- FAIL: TestListCandidates_OrdersByUsedCountThenID`，其余 6 条 `--- PASS`
- M3：只有 `--- FAIL: TestListCandidates_RespectsLimit`，其余 6 条 `--- PASS`
- M4：只有 `--- FAIL: TestListCandidates_LimitNonPositiveMeansUnlimited`，其余 6 条 `--- PASS`
- M4b：只有 `--- FAIL: TestListCandidates_CompositeIndexExists`，其余 6 条 `--- PASS`

**做法与上一轮完全一致**（账本 M234 / M173 的坑位都还在）：
anchor **不带行尾**、用 `\r?\n` 匹配（工作区 CRLF / 索引 LF 都命中 1 次）、
每次都**打印 anchor 命中次数**、≠1 立即中止、
**每条变异都从 pristine 副本出发**（变异之间互不污染）、
还原用 **pristine + `cp` 回去 + `md5sum` 校验**，**绝不用 `git checkout --`**。

---

## 九、修复轮 1 的验收

```
$ go build ./...            # BUILD OK
$ go vet ./...              # VET OK
$ go test ./... -count=1    # 22 个包全 ok，无 FAIL
```

Task 1 自己的 7 条测试：

```
--- PASS: TestListCandidates_OnlyFresh (0.07s)
--- PASS: TestListCandidates_OrdersByUsedCountThenID (0.10s)
--- PASS: TestListCandidates_RespectsLimit (0.07s)
--- PASS: TestListCandidates_LimitNonPositiveMeansUnlimited (0.07s)
--- PASS: TestListCandidates_EmptyPool (0.05s)
--- PASS: TestListCandidates_ExcludesLeasedAccounts (0.07s)
--- PASS: TestListCandidates_CompositeIndexExists (0.06s)
```

格式（**看索引**）：

```
$ git show :internal/pool/sqlite/sqlite.go      | gofmt -d   # 空
$ git show :internal/pool/sqlite/sqlite_test.go | gofmt -d   # 空
```

提交（**显式路径spec**，没有 `git add -A`）：

```
$ git add internal/pool/sqlite/sqlite.go internal/pool/sqlite/sqlite_test.go internal/pool/sqlite/schema_index.sql
$ git commit -m "fix(pool): 候选查询补复合索引 + 扫描代码去重 —— DB 侧才真正有界
...
Co-Authored-By: Claude Code <noreply@anthropic.com>" -- internal/pool/sqlite/sqlite.go internal/pool/sqlite/sqlite_test.go internal/pool/sqlite/schema_index.sql
[worktree-feature+p2-imgapi-fingerprint-templates 9ff4fb6] ...
 3 files changed, 154 insertions(+), 114 deletions(-)
```

临时工具（`mutate.py` / `restore.py` / pristine 副本 / 查查询计划的临时测试）
**全部放在仓库外或用完即删**，**没有进仓库、没有提交**。

---

## 十、修复轮 1：与方案**不一致**的地方

1. **M240 我按「只留一个插号 helper」的字面执行** ⇒ 删掉 `insertFresh`、
   把文件里**全部 58 个**调用点改成 `insertWithStatus(..., pool.StatusFresh)`。
   - 这是**改动面较大**的一种做法（另一种是保留 `insertFresh` 作一行转发）。
   - 选它的理由：评审意见的原话是「**只留一个插号 helper**」；一行转发仍然算两个 helper。
   - 代价：测试文件里 58 行机械改动（该文件本次 diff `213` 行变更，绝大多数来自这批调用点改名）。
   - **如果协调方更想要「保留 `insertFresh` 作一行转发」的最小改动版**，我可以再改回去（一个 commit 的事）。

2. **T1.7 我比 brief 多断言了一条**：除了「索引存在」，还断言**列顺序**是 `(status, used_count, id)`。
   - 理由：只断言「名字存在」的话，把索引建成 `(id, status, used_count)` 也能过测，
     而那样 `ORDER BY` **依然走不上索引** ⇒ 等于没钉住。
   - brief §五 只写了「存在」，这一条是**加严**，不是放松。若协调方认为超出范围，可去掉列顺序那半段。

3. **`slices.Equal` 取代了我自己写的两个比较 helper**（`idsEqual` / `idsEqualStrings`）。
   - 这两个 helper **逐字重复**，正是评审要清理的那类问题 ⇒ 用标准库 `slices.Equal` 一并清掉。

4. **原报告 §五-3、§六-1 的内容已过时**（说「照抄了 brief 的不实注释」「建议补复合索引」）。
   按评审要求「只改那一处路径」，我**没有回头改**这两段；
   事实以本「修复轮 1」一节为准（M238 已改注释、M237 已补索引）。

---

## 十一、修复轮 1：**没有验证**但仍有风险的地方

1. **复合索引的写入代价没有实测**：多维护一个 `(status, used_count, id)` 索引 ⇒
   INSERT/UPDATE 账号表会慢一点（brief §2.1 判定「账号表写入极少，换来的取号加速值」）。
   我**没有**跑 INSERT/UPDATE 的基准测试 ⇒ 若是「批量导入上千个号」的场景，
   导入时间的变化没有数据。**未验证项。**

2. **`idx_accounts_status` 现在有点冗余**：复合索引 `(status, used_count, id)` 的最左列就是 `status`
   ⇒ 单列索引的很多查询也能走复合索引。删不删属于**取舍**（删了能让写入更便宜），
   本轮**没动**它（brief §2.1 只要求「追加」，没说删）。

3. **EXPLAIN QUERY PLAN 的结论只在本机这版 SQLite（modernc.org/sqlite v1.38.2）上验过**：
   别的 SQLite 版本（尤其是将来换 Postgres 走 P5-1 时）查询计划文本会变 ⇒
   「不再有 TEMP B-TREE」这个结论**不可外推**。

4. **并发场景下的取号没测**：T1.x 全是单线程；`ListCandidates` 在事务里被调
   （Task 2 的 `Loader` 会在 `WithTx` 回调里调它）能不能**不挂死**，仍是 Task 2 的 L4 硬约束。
   **本轮未验。**

5. **`ListCandidates` 用的仍是字面量 `status = 'fresh'`**（沿用包里 `candidateIDs` / `claimAccount` 的写法）。
   与 `pool.StatusFresh` 常量脱钩这件事，本轮仍然**没动**（属于存储层一致性重构，超范围）。

