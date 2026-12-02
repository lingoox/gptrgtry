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

4. **`internal/pool/deferred-minors.md`（账本）我没动。**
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
