# P5-3 Task 5 报告 —— 接线:三个 DSN 开关 + 端到端

> 任务卡:`docs/orchestration/tasks/P5-3.md` · Task 5
> 简报:`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-5-brief.md`
> 执行者:Task 5 实现者 · 日期:2026-12-04
> 状态:**DONE_WITH_CONCERNS**(实现与测试全绿;Postgres 那一半本机没跑过 ⇒ 见 §7 与 §10)

---

## 0. 一句话

`cmd/gateway` 现在**能开 Postgres 了** —— 三个 DSN 开关(`-accounts-dsn` / `-tokens-dsn` / `-usage-dsn`),
`open*Store` 改返回接口,「DSN 非空 ⇒ Postgres、为空 ⇒ SQLite」;
顺带处置了 M672(归还写库加 10 秒上限)与 M676(巡检日志「候选」→「认领」)。

⚠️ **本机没有 Postgres** ⇒ **T53.23 ② 与 T53.25 是 SKIP** ⇒
「DSN 非空 ⇒ 真的是 Postgres 实现」这条**在本机一次都没跑过**(与 Task 3 / Task 4 同一个缺口 M690)。

⚠️ 但本轮**离线能证明的东西比前几轮多** —— T53.22 / T53.23 ① / T53.24 / T53.35 / T53.36
**五条全是离线可跑、有牙的**,且每条都有变异自证(见 §6)。

---

## 1. 交付物清单

### 1.1 实现

| 文件 | 做了什么 | 为什么 |
|---|---|---|
| `cmd/gateway/main.go` | ① `options` 加 `accountsDSN` / `tokensDSN` / `usageDSN` 三个字段;② `registerFlags` 加三条 `fs.StringVar`(默认 `""`);③ 新增两个**本地接口** `tokenStore` / `usageStore`;④ `openPoolStore` / `openTokenStore` / `openUsageStore` 改签名并改返回接口;⑤ `buildServer` 里三个调用点跟着改 | 「跨节点共享」这条链的最后一步是**接线**:开关 + 双路径。默认留空 ⇒ 单机行为与从前一字不差 |
| `cmd/gateway/import.go` | `openPoolStore(cmd.opts.accountsDB)` → `openPoolStore(cmd.opts.accountsDB, cmd.opts.accountsDSN)` | 调用点跟着签名走 |
| `cmd/gateway/token.go` | `openTokenStore(cmd.opts.tokensDB)` → `openTokenStore(cmd.opts.tokensDB, cmd.opts.tokensDSN)` | 同上 |
| `cmd/gateway/usage.go` | 两处:`openUsageStore(cmd.opts.usageDB, cmd.opts.usageDSN)` 与 `openTokenStore(cmd.opts.tokensDB, cmd.opts.tokensDSN)` | 同上(用量库 + 令牌库两处) |
| `cmd/gateway/worker.go` | **M676**:两行日志的「候选 %d」→「认领 %d」;并各加一段注释说明口径 | 报告字段 `Candidates` 的语义在 Task 2 里从「候选数」变成了「真正认领到的条数」⇒ 运维会读错 |
| `internal/pool/refresh.go` | **M672**:新增 `releaseWriteTimeout = 10 * time.Second`;`releaseClaim` 改成 `context.WithTimeout(context.WithoutCancel(ctx), releaseWriteTimeout)`;`releaseClaims` **内部**给每一条的写库套同一个上限;改掉那句已经**不准确**的旧注释 | 归还是停机路径上的一步 ⇒ 光有 `WithoutCancel` 不够(可能被卡死的写库拖住停机) |
| `internal/pool/expiry.go` | **M672**:到期扫描器那份**同形**的 `releaseClaim` / `releaseClaims` 同样改了 | 两处必须同口径 —— 只改一处等于「改完没人知道对不对」 |

### 1.2 测试

| 文件 | 做了什么 | 为什么 |
|---|---|---|
| `cmd/gateway/main_test.go` | 新增 **T53.22 / T53.23 ① ② / T53.24 / T53.25 / T53.36** 六条用例 + 两个夹具(`badDSN` / `pgDSNOrSkip`) | 本轮的主战场 |
| `cmd/gateway/import_test.go` | **只改调用点**:`openPoolStore(dbPath)` → `openPoolStore(dbPath, "")` | 签名变了 |
| `cmd/gateway/usage_test.go` | **只改调用点与那个测试辅助函数**:`openUsageStoreForTest` 返回类型 `*usage.SQLiteStore` → `usageStore`(本地接口);`openUsageStore(path)` → `openUsageStore(path, "")`;`recordUsage` 的参数类型跟着改成 `usageStore` | 返回接口后写死具体实现就编译不过;那几个用例只用了 `Record` / `Summary` / `Events` / `Close` ⇒ 都在接口里 |
| `internal/pool/maintenance_test.go` | **只加一条用例(T53.35)** + 三个辅助类型(`releaseCtxSample` / `releaseCtxCapture` / `releaseSpyStore` / `cancelOnGuardStore`)与一个断言函数 `assertReleaseCtx` | M672 的钉子 |
| `cmd/gateway/worker_test.go` | ⚠️ **不在简报 §1 的清单里,但必须改** —— `firstRefreshCandidates` 里写死了日志标记 `"续期巡检: 候选 "`,M676 改文案后它会**永远找不到**(⇒ `TestWorkerRespectsRefreshBatchLimit` 超时红)。只改了这一行标记 + 两处注释 | **M676 的直接后果**;不改就是让既有测试红。详见 §10 顾虑 2 |

### 1.3 没有动的(简报 §1「不许改」清单)

`internal/pool/postgres/**`、`internal/token/**`、`internal/usage/**`、`internal/pgdsn/**`、
`internal/pool/store.go`、`internal/pool/sqlite/**`、`internal/pool/pooltest/**`、
`cmd/control/**`、`cmd/regtest/**`、`internal/gateway/**` —— **一个字都没改**。

---

## 2. §3.3 的调用点表(**逐行**)

| # | 文件 | 改动前 | 改动后 | 状态 |
|---|---|---|---|---|
| 1 | `cmd/gateway/main.go` | `openPoolStore(o.accountsDB)` | `openPoolStore(o.accountsDB, o.accountsDSN)` | ✅ 已改 |
| 2 | `cmd/gateway/main.go` | `openTokenStore(o.tokensDB)` | `openTokenStore(o.tokensDB, o.tokensDSN)` | ✅ 已改 |
| 3 | `cmd/gateway/main.go` | `openUsageStore(o.usageDB)` | `openUsageStore(o.usageDB, o.usageDSN)` | ✅ 已改 |
| 4 | `cmd/gateway/import.go` | `openPoolStore(cmd.opts.accountsDB)` | `openPoolStore(cmd.opts.accountsDB, cmd.opts.accountsDSN)` | ✅ 已改 |
| 5 | `cmd/gateway/token.go` | `openTokenStore(cmd.opts.tokensDB)` | `openTokenStore(cmd.opts.tokensDB, cmd.opts.tokensDSN)` | ✅ 已改 |
| 6 | `cmd/gateway/usage.go` | `openUsageStore(cmd.opts.usageDB)` | `openUsageStore(cmd.opts.usageDB, cmd.opts.usageDSN)` | ✅ 已改 |
| 7 | `cmd/gateway/usage.go` | `openTokenStore(cmd.opts.tokensDB)` | `openTokenStore(cmd.opts.tokensDB, cmd.opts.tokensDSN)` | ✅ 已改 |
| 8 | `cmd/gateway/import_test.go` | `openPoolStore(dbPath)` | `openPoolStore(dbPath, "")` | ✅ 已改 |
| 9 | `cmd/gateway/usage_test.go` | `openUsageStore(path)` | `openUsageStore(path, "")` | ✅ 已改 |

**简报之外多改的一处(必要)**:

| # | 文件 | 改动前 | 改动后 | 为什么 |
|---|---|---|---|---|
| 10 | `cmd/gateway/usage_test.go` | `func openUsageStoreForTest(t *testing.T, path string) *usage.SQLiteStore` | `func openUsageStoreForTest(t *testing.T, path string) usageStore` | 简报 §3.3 明确要求(返回类型变了 ⇒ 写死具体实现编译不过) |
| 11 | `cmd/gateway/usage_test.go` | `func recordUsage(t *testing.T, st *usage.SQLiteStore, ...)` | `func recordUsage(t *testing.T, st usageStore, ...)` | 同上 —— `recordUsage` 是 `openUsageStoreForTest` 的下游,参数类型必须跟着变 |
| 12 | `cmd/gateway/worker_test.go` | `const marker = "续期巡检: 候选 "` | `const marker = "续期巡检: 认领 "` | **M676 的直接后果** —— 见 §1.2 与 §10 顾虑 2 |

⚠️ `cmd/gateway/usage_test.go` 里那几处 `openUsageStoreForTest` 的**调用点没改**(返回类型变了但用法没变)—— 与简报一致。

---

## 3. §4 的三个函数(改后原文)

### 3.1 `cmd/gateway/main.go` · `openPoolStore`

```go
// openPoolStore 开账号库。
//
// ⚠️ **DSN 非空 ⇒ Postgres，为空 ⇒ SQLite** —— 两条路径共用同一个 pool.Store 契约。
//
// ⚠️ **DSN 非空但连不上 ⇒ 必须报错，不许悄悄退回 SQLite** ——
//
//	两个节点以为自己在共用一个库、其实各写各的 ⇒ 跨节点保证整个失效。
func openPoolStore(path, dsn string) (pool.Store, error) {
	if strings.TrimSpace(dsn) != "" {
		st, err := poolpostgres.Open(dsn)
		if err != nil {
			// ⚠️ **错误文本里不许出现 DSN / 口令** —— err 已被 pgdsn.Scrub 脱敏，直接包即可。
			return nil, fmt.Errorf("打开账号库: %w", err)
		}
		return st, nil
	}
	sqliteDSN, err := dsnWithPath(poolsqlite.DefaultDSN, path)
	if err != nil {
		return nil, err
	}
	st, err := poolsqlite.Open(sqliteDSN)
	if err != nil {
		return nil, fmt.Errorf("打开账号库: %w", err)
	}
	return st, nil
}
```

### 3.2 `cmd/gateway/main.go` · `openTokenStore`

```go
// openTokenStore 开令牌库。
//
// ⚠️ **DSN 非空 ⇒ Postgres，为空 ⇒ SQLite** —— 同 openPoolStore。
func openTokenStore(path, dsn string) (tokenStore, error) {
	if strings.TrimSpace(dsn) != "" {
		st, err := token.OpenPostgres(dsn)
		if err != nil {
			// ⚠️ **错误文本里不许出现 DSN / 口令** —— err 已被 pgdsn.Scrub 脱敏，直接包即可。
			return nil, fmt.Errorf("打开令牌库: %w", err)
		}
		return st, nil
	}
	sqliteDSN, err := dsnWithPath(token.DefaultDSN, path)
	if err != nil {
		return nil, err
	}
	st, err := token.OpenSQLite(sqliteDSN)
	if err != nil {
		return nil, fmt.Errorf("打开令牌库: %w", err)
	}
	return st, nil
}
```

### 3.3 `cmd/gateway/main.go` · `openUsageStore`

```go
// openUsageStore 开用量库。
//
// ⚠️ **DSN 非空 ⇒ Postgres，为空 ⇒ SQLite** —— 同 openPoolStore。
func openUsageStore(path, dsn string) (usageStore, error) {
	if strings.TrimSpace(dsn) != "" {
		st, err := usage.OpenPostgres(dsn)
		if err != nil {
			// ⚠️ **错误文本里不许出现 DSN / 口令** —— err 已被 pgdsn.Scrub 脱敏，直接包即可。
			return nil, fmt.Errorf("打开用量库: %w", err)
		}
		return st, nil
	}
	sqliteDSN, err := dsnWithPath(usage.DefaultDSN, path)
	if err != nil {
		return nil, err
	}
	st, err := usage.OpenSQLite(sqliteDSN)
	if err != nil {
		return nil, fmt.Errorf("打开用量库: %w", err)
	}
	return st, nil
}
```

### 3.4 导入别名

```go
	poolpostgres "gptrgtry/internal/pool/postgres"
```

⚠️ `token` / `usage` 那两个 Postgres 实现**就在包里**(Task 4)⇒ **没有另起别名**、**没有建子包**、
**没有改那两个文件**。

---

## 4. ⚠️ `tokenStore` / `usageStore` 两个本地接口(改后原文)

```go
// tokenStore 是令牌库句柄 —— Store + Close。
//
// ⚠️ **为什么要本地接口** —— `token.Store` 里**没有** Close(),
// 而收尾那一步要调 Close ⇒ 只返回 Store 就编译不过。
type tokenStore interface {
	token.Store
	Close() error
}

// usageStore 是用量库句柄 —— Store + Close。
//
// ⚠️ **同 tokenStore** —— `usage.Store` 里也没有 Close()。
type usageStore interface {
	usage.Store
	Close() error
}
```

**为什么不能直接返回 `token.Store` / `usage.Store`**:

- `cmd/gateway/main.go` 的 `buildServer` 里有 `closers = append(closers, tokenStore.Close)`,
  而 `closers` 的类型是 `[]func() error` ⇒ **句柄类型上必须有 `Close() error`**。
- `token.Store`(`internal/token/token.go` L89)只有 `Create` / `GetByHash` / `List` / `Revoke` —— **没有 Close**;
  `usage.Store`(`internal/usage/usage.go` L66)只有 `Record` / `Summary` / `Events` —— **也没有 Close**。
- ⇒ 直接返回 `token.Store` ⇒ `tokenStore.Close` **编译不过** ⇒ 只能在本包定义「嵌入 + Close」的本地接口。
- ⚠️ **账号库直接返回 `pool.Store`** —— `pool.Store`(`internal/pool/store.go` L409)**已经有 `Close() error`**
  ⇒ **没有再包一层**。

---

## 5. 六条用例:断言清单 + 真实输出

> ⚠️ **全部离线** —— 唯一的网络目标是 `127.0.0.1:1`(连不上)。
> ⚠️ **凭据一律占位** —— 口令 `placeholder-secret-pw`(假值)、邮箱 `xxx@example.invalid`、
> token `test-access-token` / `test-refresh-token`。

### 5.1 T53.22 · DSN 留空 ⇒ 走 SQLite(离线可跑)

**用例名**:`TestOpenStoresUseSQLiteWhenDSNEmpty`

| 断言 | 有没有牙 |
|---|---|
| `openPoolStore(ts.accounts, "")` 返回的实现是 `*poolsqlite.Store` | 类型断言(只钉住「没走 Postgres」) |
| 往账号库插一个号(`insertAccount` 夹具,邮箱 `t5322@example.invalid`)⇒ `GetAccount` 读回来,**邮箱对得上** | ✅ 真的能用 |
| 同上,**status 对得上**(`fresh`) | ✅ |
| `openTokenStore(ts.tokens, "")` 返回的实现是 `*token.SQLiteStore` | 类型断言 |
| `token.NewService(st, time.Now)` 造一个令牌 ⇒ `st.GetByHash(token.HashSecret(secret))` **读回来的 id 对得上** | ✅ 真的能用 |
| `openUsageStore(ts.usage, "")` 返回的实现是 `*usage.SQLiteStore` | 类型断言 |
| `st.Record(...)` 落一条(`Images=2`)⇒ `st.Summary("t5322")` 的 **requests == 1**、**images == 2** | ✅ 真的能用 |

⚠️ **不许断言「文件路径的具体形式」「DSN 字符串长什么样」** —— 一条都没有断言那些。

**真实输出**:

```
--- PASS: TestOpenStoresUseSQLiteWhenDSNEmpty (0.23s)
```

### 5.2 T53.23 · DSN 非空 ⇒ 不许退回 SQLite

#### ① 离线子用例(本轮真正有牙的那半)

**用例名**:`TestOpenStoresFailWhenDSNNonEmpty`

| 断言 | 有没有牙 |
|---|---|
| `openPoolStore(ts.accounts, badDSN)` **必须返回非 nil 的错误** | ✅ |
| 同上,**返回的实现必须是 nil**(不许返回一个 SQLite 的实现) | ✅ |
| `openTokenStore(ts.tokens, badDSN)` 同两条 | ✅ |
| `openUsageStore(ts.usage, badDSN)` 同两条 | ✅ |

⚠️ **不许依赖「连不上」的具体错误文案** —— 一条都没有断言文案。
`badDSN = "postgres://u:placeholder-secret-pw@127.0.0.1:1/nonexistent?sslmode=disable"`(端口 1 保证连不上)。

**真实输出**:

```
--- PASS: TestOpenStoresFailWhenDSNNonEmpty (0.01s)
```

#### ② Postgres 子用例(本机 SKIP)

**用例名**:`TestOpenStoresUsePostgresWhenDSNSet`
判据:`GOPTRGTRY_TEST_PG_DSN` 没设 ⇒ `t.Skip`(照抄 Task 3 / Task 4 的套件)。

| 断言 | 有没有牙 |
|---|---|
| `openPoolStore` 返回的是 `*poolpostgres.Store` | 类型断言 |
| **真的插一个账号再读回来**,邮箱对得上 | ✅ |
| `openTokenStore` 返回的是 `*token.PostgresStore` | 类型断言 |
| `openUsageStore` 返回的是 `*usage.PostgresStore` | 类型断言 |

**真实输出**:

```
    main_test.go:1490: GOPTRGTRY_TEST_PG_DSN 没设 ⇒ 跳过需要 Postgres 的用例
--- SKIP: TestOpenStoresUsePostgresWhenDSNSet (0.00s)
```

### 5.3 T53.24 · DSN / 口令不许进错误文本(离线可跑 · **本轮最有价值的一条**)

**用例名**:`TestOpenStoreErrorsNeverLeakDSNOrPassword`

**第一段(错误文本)** —— 三个库各来一遍:

| 断言 | 有没有牙 |
|---|---|
| 错误非 nil | ✅ |
| **口令一个字都不许出现**(`strings.Contains(msg, "placeholder-secret-pw")`) | ✅ |
| **DSN 原文一个字都不许出现**(整串 `postgres://u:placeholder-secret-pw@127.0.0.1:1/nonexistent?sslmode=disable`) | ✅ |
| **原始信息不许被抹光** —— 错误文本里要含 `账号库` / `令牌库` / `用量库` 之一 | ✅ |

**第二段(日志)** —— 三个库各起一次**真的进程入口**(`exitCode`),把 stderr 收进 `syncBuffer`:

| 断言 | 有没有牙 |
|---|---|
| 退出码非 0(DSN 非空 ⇒ 启动失败) | ✅ |
| 日志里**没有**口令 | ✅ |
| 日志里**没有** DSN 原文 | ✅ |

⚠️ **不许断言具体措辞**(例如「一定出现 `[口令已隐藏]`」)—— 一条都没有断言那种措辞。
⚠️ **第二段必须走 `exitCode` 而不是 `run()`** —— `run()` 只是把错误**返回**给调用方,
一个字都不写进 stderr ⇒ 那样查日志就是**空的**;`exitCode` 才会把 `error: …` 打到 stderr ⇒
那才是 DSN 真正会漏出去的地方。(这一条是本轮**自查发现并补上**的 —— 最初那版走 `run()`,日志检查是**假牙**;
补强单独提交为 `f02364e`,见 §9。)

**真实输出**:

```
--- PASS: TestOpenStoreErrorsNeverLeakDSNOrPassword (0.17s)
```

### 5.4 T53.25 · 端到端 · 两个调度器共用一个 Postgres(本机 SKIP)

**用例名**:`TestTwoSchedulersShareOnePostgresAccount`
判据:`GOPTRGTRY_TEST_PG_DSN` 没设 ⇒ `t.Skip`。

| 断言 | 有没有牙 |
|---|---|
| **两个独立的** `poolpostgres.Open(dsn)`(两个连接,不共用一个 Store) | — |
| 两个 `pool.NewScheduler(store, pool.SchedulerOptions{})` | — |
| 插**一个** `fresh` 账号 | — |
| **两个 goroutine 同时** `Acquire(ctx, nil)` —— 用 `close(start)` 这个 channel 做同步点,**不用 `time.Sleep`** | ✅ |
| **恰好一个**拿到租约(`acquired != 1` ⇒ 失败) | ✅ |
| 另一个拿到 `pool.ErrNoAvailableAccount`(`noAccount != 1` ⇒ 失败) | ✅ |

⚠️ 断言写的是「**恰好一个**」,不是「至少一个」。

**真实输出**:

```
    main_test.go:1650: GOPTRGTRY_TEST_PG_DSN 没设 ⇒ 跳过需要 Postgres 的用例
--- SKIP: TestTwoSchedulersShareOnePostgresAccount (0.00s)
```

### 5.5 T53.36 · 巡检日志的口径是「认领」不是「候选」(离线可跑)

**用例名**:`TestWorkerReportsClaimedNotCandidate`

| 断言 | 有没有牙 |
|---|---|
| `refreshReport(logger)(pool.RefreshSweepReport{Candidates: 3}, nil)` 的输出**含「认领」** | ✅ |
| 同一条输出**不含「候选」** | ✅ |
| `expiryReport(logger)(pool.ExpirySweepReport{Candidates: 3}, nil)` 的输出**含「认领」** | ✅ |
| 同一条输出**不含「候选」** | ✅ |

⚠️ **不许把整行格式逐字断言** —— 只断这两个词(实现里输出的是 `续期巡检: 认领 3 …`)。

**真实输出**:

```
--- PASS: TestWorkerReportsClaimedNotCandidate (0.00s)
```

### 5.6 T53.35 · 归还写库有 10 秒上限(离线可跑)

**用例名**:`TestRefreshWorkerReleaseWriteHasTimeout`(续期 worker)
与 `TestExpiryScannerReleaseWriteHasTimeout`(到期扫描器同款)

| 断言 | 有没有牙 |
|---|---|
| 造一个**假 Store**(内嵌 `pool.Store`,只覆写 `ReleaseMaintenance`)**把 ctx 记下来**再返回 nil | — |
| 触发**单条**归还路径(续期 worker 的 `releaseClaim` / 到期扫描器那份同形) | — |
| **场景 A**:传入的 ctx 已被取消 ⇒ 归还用的 ctx **必须仍是活的**(`ctx.Err() == nil`) | ✅ 钉住 `context.WithoutCancel` |
| **场景 B**:那个 ctx **必须有 deadline**,且**在 10 秒左右**(`left > 0` 且 `left <= 15s`) | ✅ 钉住 `context.WithTimeout` |
| 归还写库**恰好发生 1 次**(钉住「这条要验的是**单条**归还路径」) | ✅ |

⚠️ **不许用 `time.Sleep` 等那 10 秒** —— 只看 ctx 上有没有 deadline。
⚠️ **不许依赖真实数据库** —— 用假 Store。

⚠️ **一个实现上的坑(自查发现)** —— 归还路径上是 `defer cancel()` ⇒
函数一返回,派生出来的那个 ctx 就被取消了 ⇒ **事后**看它永远是「已取消」⇒ 场景 A 会**永远红**(假红)。
⇒ 用例改成**在写库那一刻把 ctx 的形状快照下来**(`err` / `hasDeadline` / `left`),而不是事后看 ctx 本身。

**真实输出**:

```
--- PASS: TestRefreshWorkerReleaseWriteHasTimeout (0.07s)
--- PASS: TestExpiryScannerReleaseWriteHasTimeout (0.09s)
```

### 5.7 六条用例汇总

| 编号 | 用例名 | 本机结果 |
|---|---|---|
| T53.22 | `TestOpenStoresUseSQLiteWhenDSNEmpty` | **PASS** |
| T53.23 ① | `TestOpenStoresFailWhenDSNNonEmpty` | **PASS** |
| T53.23 ② | `TestOpenStoresUsePostgresWhenDSNSet` | **SKIP**(无 Postgres) |
| T53.24 | `TestOpenStoreErrorsNeverLeakDSNOrPassword` | **PASS** |
| T53.25 | `TestTwoSchedulersShareOnePostgresAccount` | **SKIP**(无 Postgres) |
| T53.36 | `TestWorkerReportsClaimedNotCandidate` | **PASS** |
| T53.35 | `TestRefreshWorkerReleaseWriteHasTimeout` / `TestExpiryScannerReleaseWriteHasTimeout` | **PASS** / **PASS** |

---

## 6. 六条变异(P53-M30 ~ P53-M35)的证据

> ⚠️ **纪律**:
> - 变异在**仓库外的干净拷贝**上做(`git archive HEAD | tar -x -C /tmp/p53mut`)⇒ **绝对没有** `git checkout --` / `git restore` 覆盖工作区;
> - 每条变异都**先跑 `go build ./...`** ⇒ 编译必须过(编译失败 = 假红,已全部避开);
> - **锚点命中数必须 = 1**(下面逐条列出;≠ 1 就中止,没有靠猜);
> - 还原后**核对 sha1 一致**(下面逐条列出);临时目录用完就删(已删)。

### 6.1 P53-M30 · `openPoolStore` 的 DSN 分支去掉

| 项 | 内容 |
|---|---|
| 文件 | `cmd/gateway/main.go` 第 381~388 行 |
| **锚点原文** | `	if strings.TrimSpace(dsn) != "" {`<br>`		st, err := poolpostgres.Open(dsn)`<br>`		if err != nil {`<br>`			// ⚠️ **错误文本里不许出现 DSN / 口令** —— err 已被 pgdsn.Scrub 脱敏，直接包即可。`<br>`			return nil, fmt.Errorf("打开账号库: %w", err)`<br>`		}`<br>`		return st, nil`<br>`	}` |
| **命中数** | **1** |
| 改成了什么 | 整块删掉,换成 `// ⚠️ **变异 P53-M30** —— DSN 分支去掉:永远走 SQLite,DSN 非空也不报错。` + `_ = dsn` + `_ = poolpostgres.Open`(后两行是为了**保住 import 不变成未使用** ⇒ 保证编译得过) |
| `go build ./...` | **退出码 0**(编译得过) |
| **红在** | **T53.23 ①**(`TestOpenStoresFailWhenDSNNonEmpty`) |
| 失败输出行 | `main_test.go:1455: 账号库: DSN 非空却没报错 —— 不许悄悄退回 SQLite` |
| 还原后 sha1 | 前 `adb5ccfa9867e88b47fbe4f95bb62ce55dfa707c` → 后 `adb5ccfa9867e88b47fbe4f95bb62ce55dfa707c` ⇒ **一致** |

### 6.2 P53-M31 · `openTokenStore` 的 DSN 分支去掉

| 项 | 内容 |
|---|---|
| 文件 | `cmd/gateway/main.go` 第 404~411 行 |
| **锚点原文** | `	if strings.TrimSpace(dsn) != "" {`<br>`		st, err := token.OpenPostgres(dsn)`<br>`		if err != nil {`<br>`			// ⚠️ **错误文本里不许出现 DSN / 口令** —— err 已被 pgdsn.Scrub 脱敏，直接包即可。`<br>`			return nil, fmt.Errorf("打开令牌库: %w", err)`<br>`		}`<br>`		return st, nil`<br>`	}` |
| **命中数** | **1** |
| 改成了什么 | 整块删掉,换成 `// ⚠️ **变异 P53-M31** ……` + `_ = dsn` |
| `go build ./...` | **退出码 0** |
| **红在** | **T53.23 ①**(`TestOpenStoresFailWhenDSNNonEmpty`) |
| 失败输出行 | `main_test.go:1466: 令牌库: DSN 非空却没报错 —— 不许悄悄退回 SQLite` |
| 还原后 sha1 | 前 `adb5ccfa9867e88b47fbe4f95bb62ce55dfa707c` → 后 `adb5ccfa9867e88b47fbe4f95bb62ce55dfa707c` ⇒ **一致** |

### 6.3 P53-M32 · `openPoolStore` 的 Postgres 分支里把 DSN 原文拼进错误文本

| 项 | 内容 |
|---|---|
| 文件 | `cmd/gateway/main.go` 第 385~388 行 |
| **锚点原文** | `			return nil, fmt.Errorf("打开账号库: %w", err)`<br>`		}`<br>`		return st, nil`<br>`	}` |
| **命中数** | **1** |
| 改成了什么 | `return nil, fmt.Errorf("打开账号库(%s): %w", dsn, err)`(其余三行不变) |
| `go build ./...` | **退出码 0** |
| **红在** | **T53.24**(`TestOpenStoreErrorsNeverLeakDSNOrPassword`)—— **错误文本段与日志段都红** |
| 失败输出行(错误文本段) | `main_test.go:1582: 账号库: 错误文本里有口令: "打开账号库(postgres://u:placeholder-secret-pw@127.0.0.1:1/nonexistent?sslmode=disable): 建表/建索引: failed to connect to \`user=u database=nonexistent\`: 127.0.0.1:1 (127.0.0.1): dial error: dial tcp 127.0.0.1:1: connectex: No connection could be made because the target machine actively refused it."`<br>`main_test.go:1586: 账号库: 错误文本里有 DSN 原文: "打开账号库(postgres://u:placeholder-secret-pw@…)"` |
| 失败输出行(日志段) | `main_test.go:1634: 账号库: 日志里有口令: "error: 打开账号库(postgres://u:placeholder-secret-pw@127.0.0.1:1/nonexistent?sslmode=disable): …"`<br>`main_test.go:1637: 账号库: 日志里有 DSN 原文: "error: 打开账号库(postgres://u:placeholder-secret-pw@127.0.0.1:1/nonexistent?sslmode=disable): …"` |
| 还原后 sha1 | 前 `adb5ccfa9867e88b47fbe4f95bb62ce55dfa707c` → 后 `adb5ccfa9867e88b47fbe4f95bb62ce55dfa707c` ⇒ **一致** |

### 6.4 P53-M33 · `releaseClaim` 去掉 `context.WithTimeout` 那层

| 项 | 内容 |
|---|---|
| 文件 | `internal/pool/refresh.go` 第 429~431 行 |
| **锚点原文** | `	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseWriteTimeout)`<br>`	defer cancel()`<br>`	return w.store.ReleaseMaintenance(ctx, claim.Token)` |
| **命中数** | **1** |
| 改成了什么 | `ctx = context.WithoutCancel(ctx)` + `return w.store.ReleaseMaintenance(ctx, claim.Token)`(去掉 `WithTimeout` 与 `defer cancel()`) |
| `go build ./...` | **退出码 0** |
| **红在** | **T53.35 场景 B**(`TestRefreshWorkerReleaseWriteHasTimeout`) |
| 失败输出行 | `maintenance_test.go:1199: 续期 worker 的单条归还: 归还用的 ctx 没有 deadline —— 写库没有上限,停机可能被拖住` |
| ⚠️ **到期侧那条子用例** | **PASS**(绿)—— 因为本条变异**只改了 `refresh.go`**,`expiry.go` 那份同形代码没动 ⇒ **如实记录**。到期侧的牙另用 P53-M33b 证明(见 §6.7) |
| 还原后 sha1 | 前 `cd069a5699530e1b60f2e25266fcb1c70bb1d932` → 后 `cd069a5699530e1b60f2e25266fcb1c70bb1d932` ⇒ **一致** |

### 6.5 P53-M34 · `releaseClaim` 去掉 `context.WithoutCancel` 那层

| 项 | 内容 |
|---|---|
| 文件 | `internal/pool/refresh.go` 第 429~431 行(锚点同上) |
| **命中数** | **1** |
| 改成了什么 | `ctx, cancel := context.WithTimeout(ctx, releaseWriteTimeout)` + `defer cancel()` + `return w.store.ReleaseMaintenance(ctx, claim.Token)` |
| `go build ./...` | **退出码 0** |
| **红在** | **T53.35 场景 A**(`TestRefreshWorkerReleaseWriteHasTimeout`) |
| 失败输出行 | `maintenance_test.go:1199: 续期 worker 的单条归还: 归还用的 ctx 已被取消(context canceled) —— 归还不许被取消打掉` |
| ⚠️ **到期侧那条子用例** | **PASS**(绿)—— 同上,变异只改了 `refresh.go` ⇒ 另用 P53-M34b 证明(见 §6.7) |
| 还原后 sha1 | 前 `cd069a5699530e1b60f2e25266fcb1c70bb1d932` → 后 `cd069a5699530e1b60f2e25266fcb1c70bb1d932` ⇒ **一致** |

### 6.6 P53-M35 · `cmd/gateway/worker.go` 的「认领 %d」改回「候选 %d」

| 项 | 内容 |
|---|---|
| 文件 | `cmd/gateway/worker.go` 第 283 行 |
| **锚点原文** | `		logger.Printf("续期巡检: 认领 %d 续回 %d 判死 %d 跳过 %d 失败 %d",` |
| **命中数** | **1** |
| 改成了什么 | `		logger.Printf("续期巡检: 候选 %d 续回 %d 判死 %d 跳过 %d 失败 %d",` |
| `go build ./...` | **退出码 0** |
| **红在** | **T53.36**(`TestWorkerReportsClaimedNotCandidate`)—— **外加**既有的 `TestWorkerRespectsRefreshBatchLimit`(它按日志标记 `"续期巡检: 认领 "` 找报告 ⇒ 找不到了) |
| 失败输出行 | `main_test.go:1735: 续期巡检日志里没有「认领」: "续期巡检: 候选 3 续回 0 判死 0 跳过 0 失败 0\n"`<br>`main_test.go:1738: 续期巡检日志里还有「候选」: "续期巡检: 候选 3 续回 0 判死 0 跳过 0 失败 0\n"`<br>`worker_test.go:623: 超时(3s):第一轮续期巡检报告` |
| 还原后 sha1 | 前 `7861d31a81246ea77283489a45e9c6529a5c945a` → 后 `7861d31a81246ea77283489a45e9c6529a5c945a` ⇒ **一致** |

### 6.7 补充证据(不在编号表里,但简报 §9 要求「如实写进报告」)

简报 §9 有一条提醒:「变异只改一处时,**到期侧的那条子用例**(如果你写了)会红 ⇒ **如实写进报告**」。

⚠️ **实测结果与那句话的方向相反,已如实记录**:P53-M33 / P53-M34 只改 `refresh.go` ⇒
**到期侧那条子用例是绿的**(因为 `expiry.go` 那份同形代码没被改)。
⇒ 为了证明**到期侧那条用例自己也有牙**,又跑了两条**补充变异**(同样编译得过、同样核对 sha1):

| 编号 | 文件 | 锚点原文 | 命中数 | 改成了什么 | 红在 | 失败输出行 | 还原后 sha1 |
|---|---|---|---|---|---|---|---|
| **P53-M33b** | `internal/pool/expiry.go` 第 287~289 行 | `	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseWriteTimeout)`<br>`	defer cancel()`<br>`	return s.store.ReleaseMaintenance(ctx, claim.Token)` | **1** | `ctx = context.WithoutCancel(ctx)` + `return s.store.ReleaseMaintenance(ctx, claim.Token)` | **T53.35 到期侧场景 B**(`TestExpiryScannerReleaseWriteHasTimeout`) | `maintenance_test.go:1227: 到期扫描器的单条归还: 归还用的 ctx 没有 deadline —— 写库没有上限,停机可能被拖住` | 前 `68874c863d5db02ed8ea78a758187e46c0a3a85f` → 后同 ⇒ **一致** |
| **P53-M34b** | `internal/pool/expiry.go` 第 287~289 行 | 同上 | **1** | `ctx, cancel := context.WithTimeout(ctx, releaseWriteTimeout)` + `defer cancel()` + 原样 | **T53.35 到期侧场景 A**(`TestExpiryScannerReleaseWriteHasTimeout`) | `maintenance_test.go:1227: 到期扫描器的单条归还: 归还用的 ctx 已被取消(context canceled) —— 归还不许被取消打掉` | 前 `68874c863d5db02ed8ea78a758187e46c0a3a85f` → 后同 ⇒ **一致** |

⇒ **M672 的两处(续期 + 到期)都被证明有牙**。

### 6.8 变异自证的纪律自查

| 项 | 结果 |
|---|---|
| 变异位置 | 仓库外的干净拷贝(`/tmp/p53mut`,由 `git archive HEAD | tar -x -C` 得到)⇒ **工作区一个字节都没被动过**(没有 `git checkout --` / `git restore`) |
| 编译 | 每条变异都先 `go build ./...` ⇒ **全部退出码 0** ⇒ 没有假红 |
| 锚点命中数 | 六条(+两条补充)**全部 = 1** |
| 还原核对 | 每条都核对 sha1 ⇒ **全部一致** |
| 临时目录 | 用完即删(`/tmp/p53mut`、`/tmp/verify_copy`、两个 Python 辅助脚本、五个替换文本文件 —— **全部删掉,一个都没进仓库**) |

---

## 7. ⚠️ 哪些代码行在真实 Postgres 上从未运行过

> ⚠️ **本机没有 Postgres**(没有 `psql` / 没有 docker / 5432 端口不通)
> ⇒ `GOPTRGTRY_TEST_PG_DSN` 没设 ⇒ **T53.23 ② 与 T53.25 是 SKIP**。
>
> ⇒ 下面这些 SQL **一条都没有在真实的 PostgreSQL 上执行过**。
> 这与 Task 3 / Task 4 的报告是**同一个缺口(M690)** —— 人工卡 **P5-3-V** 继续背着。

### 7.1 `internal/pool/postgres`(`*postgres.Store`,`internal/pool/postgres/postgres.go`)

**DDL(`applySchema` 逐条 Exec)**:

| # | 语句 | 所在行 |
|---|---|---|
| 1 | `CREATE TABLE IF NOT EXISTS accounts ( id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY, email TEXT NOT NULL UNIQUE, … created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL )` | `schema.sql`(拆成单条 Exec) |
| 2 | `CREATE INDEX IF NOT EXISTS idx_accounts_status ON accounts(status)` | 同上 |
| 3 | `CREATE INDEX IF NOT EXISTS idx_accounts_status_used ON accounts(status, used_count, id)` | 同上 |
| 4 | `CREATE INDEX IF NOT EXISTS idx_accounts_status_until ON accounts(status, status_until)` | 同上 |
| 5 | `CREATE INDEX IF NOT EXISTS idx_accounts_lease ON accounts(status, lease_expires_at)` | 同上 |

**DML(29 处 `ExecContext` / `QueryContext` / `QueryRowContext`)**:

| # | 语句 | 所在行 |
|---|---|---|
| 6 | `INSERT INTO accounts ( … 18 列 … ) VALUES ($1..$18) RETURNING id` | L360~L365 |
| 7 | `SELECT <accountColumns> FROM accounts WHERE id = $1` | L379 |
| 8 | `SELECT <accountColumns> FROM accounts WHERE email = $1` | L394 |
| 9 | `UPDATE accounts SET … WHERE id = $1`(改字段那一整套) | L440 |
| 10 | `SELECT <accountColumns> FROM accounts ORDER BY id` | L482 |
| 11 | `SELECT <accountColumns> FROM accounts WHERE status = 'fresh' ORDER BY used_count ASC, id ASC` | L501 |
| 12 | `SELECT <accountColumns> FROM accounts WHERE status IN (…)`(ListExpired) | L534 |
| 13 | `SELECT <accountColumns> FROM accounts WHERE status IN (…)`(ListByStatus) | L565 |
| 14 | `UPDATE accounts SET access_token = $1, refresh_token = $2, updated_at = $3 WHERE id = $4` | L593 |
| 15 | `UPDATE accounts SET … WHERE id = $n AND status = 'fresh'`(**原子领用**;靠 `RowsAffected == 1` 判领到) | L678 |
| 16 | `SELECT id FROM accounts WHERE status = 'fresh'`(候选 id) | L699 |
| 17 | `SELECT id FROM accounts WHERE status IN (…) AND (lease_token IS NULL OR lease_expires_at <= $n) LIMIT $m`(**维护认领**) | L737 |
| 18 | `UPDATE accounts SET lease_expires_at = $1, status_until = $2, updated_at = $3 WHERE id = $4`(续租) | L842 |
| 19 | `UPDATE accounts SET …`(释放租约) | L879 |
| 20 | `UPDATE accounts SET …`(回收过期租约) | L906 |
| 21 | `UPDATE accounts SET lease_token = $1, lease_expires_at = $2, updated_at = $3 WHERE id = $4 AND status IN (…)`(**认领单个 id**) | L1052 / L1101 |
| 22 | `UPDATE accounts SET lease_token = NULL, lease_expires_at = NULL, updated_at = $1 WHERE id = $2`(**归还**) | L1136 |
| 23 | `UPDATE accounts SET …`(带租约守卫改状态 `SetStatusGuarded`) | L1169 / L1206 |
| 24 | `UPDATE accounts SET forbidden_count = forbidden_count + 1, updated_at = $1 WHERE id = $2` | L1251 |
| 25 | `SELECT forbidden_count FROM accounts WHERE id = $1` | L1261 |
| 26 | `UPDATE accounts SET used_count = used_count + 1, updated_at = $1 WHERE id = $2` | L1272 |
| 27 | `UPDATE accounts SET image_remaining = $1, image_reset_at = $2, quota_checked_at = $3, updated_at = $4 WHERE id = $5` | L1292 |
| 28 | `SELECT <accountColumns> FROM accounts WHERE id = $1` | L1306 |
| 29 | `SELECT <accountColumns> FROM accounts WHERE lease_token = $1` | L1319 |

⚠️ **注意** —— 三个 Postgres 实现里**没有** `FOR UPDATE` / `SKIP LOCKED` / `ON CONFLICT`:
跨节点的原子领用靠的是**事务内 `UPDATE … WHERE id = $n AND status = 'fresh'` + `RowsAffected == 1`**
(与 SQLite 侧同形)。⇒ 这条「靠 UPDATE 守卫而不是行锁」的并发语义**也从未在真实 PG 上验证过**。

### 7.2 `internal/token`(`*token.PostgresStore`,`internal/token/postgres.go`)

| # | 语句 | 所在行 |
|---|---|---|
| 1 | `CREATE TABLE IF NOT EXISTS access_token ( id TEXT PRIMARY KEY, name TEXT NOT NULL, secret_hash TEXT NOT NULL UNIQUE, created_at BIGINT NOT NULL, revoked_at BIGINT )` | `postgresSchemaStatements` L72 |
| 2 | `INSERT INTO access_token (id, name, secret_hash, created_at, revoked_at) VALUES ($1, $2, $3, $4, $5)` | L145 |
| 3 | `SELECT id, name, secret_hash, created_at, revoked_at FROM access_token WHERE secret_hash = $1` | L161 |
| 4 | `SELECT id, name, secret_hash, created_at, revoked_at FROM access_token ORDER BY created_at, id` | L175 |
| 5 | `UPDATE access_token SET revoked_at = $1 WHERE id = $2 AND revoked_at IS NULL` | L208 |
| 6 | `SELECT COUNT(1) FROM access_token WHERE id = $1`(唯一约束冲突的判据) | L220 |

### 7.3 `internal/usage`(`*usage.PostgresStore`,`internal/usage/postgres.go`)

| # | 语句 | 所在行 |
|---|---|---|
| 1 | `CREATE TABLE IF NOT EXISTS usage_event ( id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY, at BIGINT NOT NULL, subject TEXT NOT NULL, images INTEGER NOT NULL, ok INTEGER NOT NULL, error_kind TEXT NOT NULL )` | `postgresSchemaStatements` L64 |
| 2 | `CREATE INDEX IF NOT EXISTS usage_event_subject_at ON usage_event (subject, at)` | L72 |
| 3 | `INSERT INTO usage_event (at, subject, images, ok, error_kind) VALUES ($1, $2, $3, $4, $5)` | L141 |
| 4 | `SELECT COUNT(*), COALESCE(SUM(ok), 0), COALESCE(SUM(images), 0) FROM usage_event WHERE subject = $1` | L155 |
| 5 | `SELECT at, subject, images, ok, error_kind FROM usage_event WHERE subject = $1 AND at >= $2 AND at <= $3 ORDER BY at, id` | L181 |

### 7.4 本轮**新增**的、也从未在真实 PG 上跑过的代码

| 位置 | 内容 |
|---|---|
| `cmd/gateway/main.go` · `openPoolStore` 的 DSN 分支 | `poolpostgres.Open(dsn)` 之后**真的插一个账号再读回来**这一步 —— 只在 SKIP 的 T53.23 ② 里 |
| `cmd/gateway/main.go` · `openTokenStore` / `openUsageStore` 的 DSN 分支 | `token.OpenPostgres` / `usage.OpenPostgres` 的成功路径 |
| `cmd/gateway/main.go` · `buildServer` | **三个库同时是 Postgres 时的整条装配链**(本轮只在 SQLite 下跑过) |

---

## 8. 验收命令的真实输出

> ⚠️ **在哪跑的** —— 本工作区**同时有别的执行者的未提交改动**
> (`internal/imgapi/*.go`、`internal/proxy/*.go`、`internal/util/redact*.go` 等),
> 那些改动会让 `internal/imgapi` 的 `TestRedactSecrets_SecretValuesAreGone` 红
> ⇒ **那不是本卡的锅**。
> ⇒ 下面这组输出是在**本卡 HEAD 的干净拷贝**(`git archive HEAD | tar -x -C /tmp/verifyhead`)里跑的。
> 证据:同一份干净拷贝里 `go test ./internal/imgapi/ ./internal/util/` 是 **ok**;
> 而在本工作区(带别人的未提交改动)里 `internal/imgapi` 红 ⇒ 责任清楚。

```bash
unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN OPENAI_ACCOUNT_ID
```

### 8.1 `go build ./...`

```
(无输出 = 通过)   退出码 0
```

### 8.2 `go vet ./...`

```
(无输出 = 通过)   退出码 0
```

### 8.3 `go test ./... -count=1`

```
ok  	gptrgtry/cmd/control	3.776s
ok  	gptrgtry/cmd/gateway	6.786s
ok  	gptrgtry/cmd/regtest	0.782s
ok  	gptrgtry/internal/auth	0.275s
ok  	gptrgtry/internal/browserfp	0.687s
ok  	gptrgtry/internal/cliconf	0.778s
ok  	gptrgtry/internal/control	0.749s
ok  	gptrgtry/internal/control/agent	2.308s
ok  	gptrgtry/internal/control/master	2.661s
ok  	gptrgtry/internal/fingerprint	0.684s
ok  	gptrgtry/internal/gateway	0.492s
ok  	gptrgtry/internal/httpclient	0.988s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	2.196s
ok  	gptrgtry/internal/mailbox	2.036s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pgdsn	0.699s
ok  	gptrgtry/internal/pkce	0.694s
ok  	gptrgtry/internal/pool	6.592s
ok  	gptrgtry/internal/pool/authrefresh	0.222s
ok  	gptrgtry/internal/pool/errmap	0.922s
ok  	gptrgtry/internal/pool/imgquota	0.273s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/postgres	0.733s
ok  	gptrgtry/internal/pool/sqlite	3.469s
ok  	gptrgtry/internal/prooftoken	0.719s
ok  	gptrgtry/internal/proxy	0.198s
ok  	gptrgtry/internal/register	0.279s
ok  	gptrgtry/internal/sentinel	0.316s
ok  	gptrgtry/internal/so	0.558s
ok  	gptrgtry/internal/token	3.520s
ok  	gptrgtry/internal/totp	0.435s
ok  	gptrgtry/internal/turnstile	0.720s
ok  	gptrgtry/internal/usage	2.486s
ok  	gptrgtry/internal/util	0.557s
退出码 0
```

⚠️ **既有测试必须仍然是绿的** —— `internal/pool` 的 T53.27 / T53.30 一族
(`TestRefreshWorkerReleasesClaimWhenContextCancelledMidFlight` / `TestExpiryScannerReleasesClaimWhenContextCancelledMidFlight` 等)
**全部仍然绿** ⇒ **M672 的改动没让它们红**(加了 10 秒上限之后「取消时归还仍要成功」照样成立)。

### 8.4 `go test ./cmd/gateway/... ./internal/pool/... -count=1 -v`(只看本卡六条用例)

```
--- PASS: TestOpenStoresUseSQLiteWhenDSNEmpty (0.23s)
--- PASS: TestOpenStoresFailWhenDSNNonEmpty (0.01s)
    main_test.go:1490: GOPTRGTRY_TEST_PG_DSN 没设 ⇒ 跳过需要 Postgres 的用例
--- SKIP: TestOpenStoresUsePostgresWhenDSNSet (0.00s)
--- PASS: TestOpenStoreErrorsNeverLeakDSNOrPassword (0.17s)
    main_test.go:1650: GOPTRGTRY_TEST_PG_DSN 没设 ⇒ 跳过需要 Postgres 的用例
--- SKIP: TestTwoSchedulersShareOnePostgresAccount (0.00s)
--- PASS: TestWorkerReportsClaimedNotCandidate (0.00s)
PASS
ok  	gptrgtry/cmd/gateway	0.639s
--- PASS: TestRefreshWorkerReleaseWriteHasTimeout (0.07s)
--- PASS: TestExpiryScannerReleaseWriteHasTimeout (0.09s)
PASS
ok  	gptrgtry/internal/pool	0.332s
```

### 8.5 格式检查(**看索引**,工作区是 CRLF)

```bash
git show :cmd/gateway/main.go            | gofmt -d   # 空 = 干净
git show :cmd/gateway/main_test.go       | gofmt -d   # 空 = 干净
git show :cmd/gateway/worker.go          | gofmt -d   # 空 = 干净
git show :cmd/gateway/worker_test.go     | gofmt -d   # 空 = 干净
git show :cmd/gateway/import.go          | gofmt -d   # 空 = 干净
git show :cmd/gateway/token.go           | gofmt -d   # 空 = 干净
git show :cmd/gateway/usage.go           | gofmt -d   # 空 = 干净
git show :cmd/gateway/import_test.go     | gofmt -d   # 空 = 干净
git show :cmd/gateway/usage_test.go      | gofmt -d   # 空 = 干净
git show :internal/pool/refresh.go       | gofmt -d   # 空 = 干净
git show :internal/pool/expiry.go        | gofmt -d   # 空 = 干净
git show :internal/pool/maintenance_test.go | gofmt -d # 空 = 干净
```

**结果:十二个文件全部为空(干净)** —— **没有对全仓库跑 `gofmt -w`**,
只手工改了那几处会被 gofmt 重新排版的注释(`//` 后的续行要按代码块缩进)。

### 8.6 改动边界自检

```bash
git diff --name-only 2b352f5 f02364e
```

```
cmd/gateway/import.go
cmd/gateway/import_test.go
cmd/gateway/main.go
cmd/gateway/main_test.go
cmd/gateway/token.go
cmd/gateway/usage.go
cmd/gateway/usage_test.go
cmd/gateway/worker.go
cmd/gateway/worker_test.go
docs/orchestration/logs/2026-12-04.md     ← 协调方的提交夹在中间,不是本卡的
internal/pool/expiry.go
internal/pool/maintenance_test.go
internal/pool/refresh.go
```

⚠️ `docs/orchestration/logs/2026-12-04.md` 出现在这里是因为**协调方的提交 `46689d6` 夹在本卡两个提交之间**
⇒ **不是本卡改的**。本卡自己的两个提交只碰了这 **12 个文件**
(`cmd/gateway/` 8 个 + `internal/pool/` 3 个 + `cmd/gateway/worker_test.go`)。

---

## 9. 我的提交号

| # | 提交号 | 标题 | 内容 |
|---|---|---|---|
| 1 | **`d5bfc7c6cf0e5c541677cd5046fa43bcae2ced37`**<br>(短号 `d5bfc7c`) | `feat(gateway): 三个 DSN 开关 + open*Store 改返回接口(DSN 非空=>Postgres);M672/M676` | 实现 + 测试(12 个文件) |
| 2 | **`f02364e2149f3fbd019283753df9f7c15624080d`**<br>(短号 `f02364e`) | `test(gateway): T53.24 的日志检查改走进程入口(exitCode),让它真的有牙` | 只改 `cmd/gateway/main_test.go` |
| 3 | **`8e1d925`** | `docs: P5-3 Task 5 报告` | 只改 `docs/orchestration/reports/P5-3-task5-report.md` |

⚠️ **为什么是三个提交而不是简报 §11 说的两个** ——
§11 的提交 1 写完之后,本卡**自查发现 T53.24 的日志检查是假牙**
(它只调 `run()`,而 `run()` 不往 stderr 写一个字 ⇒ 那条检查永远通过)。
补强这个检查**必须改 `cmd/gateway/main_test.go`** ⇒ 要么改提交 1,要么多一个提交。
⇒ 纪律里**明令不许 `git commit --amend`**,而本工作区**同时有别的执行者在提交**
(我在尝试 `reset --soft` 时,协调方的 `46689d6` 正好落在同一个 HEAD 上 —— 我**立即用
`git reset --soft 46689d6` 把它恢复了**,分支链现在是
`149813b → f02364e → 46689d6 → d5bfc7c → 2b352f5 → …`,**没有丢任何提交**)。
⇒ 于是选**多一个显式提交**这条路(不重写任何历史)。**请评审时知悉这两个提交的分工。**

⚠️ **两个提交都带显式 pathspec**(`git commit --only -F - -- <paths>`)⇒
索引里压着的协调方的 `docs/**` **一个都没被带进去**。
⚠️ **两个提交信息末尾都有** `Co-Authored-By: Claude Code <noreply@anthropic.com>`。
⚠️ **没有** `git add -A` / `git commit -a` / `git commit --amend`;**没有** push;**没有**改写既有历史。

---

## 10. 我的顾虑

### 顾虑 1 —— **M675 我没做**(协调方已裁决)

M675(维护租约的 TTL 只覆盖「一次调用」⇒ 批量巡检里靠后的号可能漏保护)
**本轮一个字都没动** —— TTL 取值、认领方式、`ClaimForMaintenance*` 的签名**全部原样**。
按简报 §5 的裁决,那要另开卡 **X-9**。

⚠️ **我为了让它「有牙」而做的取舍(本轮)**:

| 取舍 | 说明 |
|---|---|
| T53.35 的**场景 B 的上限判据** | 写成 `left > 0 && left <= 15*time.Second`,**没有写死成 10 秒** —— 写死太紧(比如 `== 10s`)会让用例在机器慢 / 调度延迟时**假红**。代价:「上限从 10 秒改成 12 秒」这种变异**打不红**本条(只要它 ≤ 15 秒)。我认为这个取舍是对的(要抓的是「**有没有上限**」与「上限是不是个位数秒级」,不是「精确等于 10 秒」);但**如实写在这里**。 |
| T53.24 的「原始信息不许被抹光」 | 只断言「错误文本里含 `账号库` / `令牌库` / `用量库` 之一」,**没有**断言具体措辞 ⇒ 措辞随便改都不会红。这是简报明确要求的取舍。 |
| T53.23 ① | **没有**断言「连不上」的错误文案 ⇒ 不同驱动的文案不一样。代价:「错误文案变了」这种变异打不红本条。 |
| T53.22 | **没有**断言「文件路径的具体形式」「DSN 字符串长什么样」⇒ 那些是实现细节。 |
| T53.36 | 只断「认领」/「候选」两个词,**没有**逐字断言整行格式。 |

### 顾虑 2 —— **`cmd/gateway/worker_test.go` 被我改了(不在简报 §1 的清单里)**

**为什么必须改** —— `worker_test.go` 的 `firstRefreshCandidates` 里**写死了**日志标记
`"续期巡检: 候选 "`;M676 把文案改成「认领」⇒ 它会**永远找不到那条报告**
⇒ `TestWorkerRespectsRefreshBatchLimit` 会**超时红**(3 秒超时)。
⇒ **不改就是让既有测试红**;改一行标记是**最小、必然**的改动。

**改了什么** —— 只有那一行 `const marker` + 两处注释措辞(「候选数」→「认领数」)。
**没有**改那条用例的任何断言逻辑。

⚠️ **请评审确认**:这是「简报 §1 清单漏了一处」,还是「M676 本来就该连带改 worker_test.go」。

### 顾虑 3 —— **Postgres 那一半在本机一次都没跑过**(M690 未闭)

§7 已逐条列出**从未在真实 PG 上执行过的 SQL**(账号池 5 条 DDL + 24 条 DML、令牌 6 条、用量 5 条)。
特别是:

- 三个实现里**没有** `FOR UPDATE` / `SKIP LOCKED` ⇒ 跨节点原子领用靠的是
  「事务内 `UPDATE … WHERE id = $n AND status = 'fresh'` + `RowsAffected == 1`」
  ⇒ 这条并发语义**从未在真实 PG 上验证过**;
- `BIGINT GENERATED ALWAYS AS IDENTITY` 与 `TEXT UNIQUE` 的实际行为、
  `COALESCE(SUM(ok), 0)` 的返回类型、`placeholders(n)` 生成的 `$1..$n` 在 pgx 下的行为 —— **全是纸面推理**。

⇒ **人工卡 P5-3-V 继续背着这个缺口**。T53.25(两个调度器共用一个 PG)就是为它准备的 ——
**一有能连的 Postgres,设上 `GOPTRGTRY_TEST_PG_DSN` 跑一遍就能补上**。

### 顾虑 4 —— **`buildServer` 里「三个库同时是 Postgres」这条路没跑过**

本轮所有离线用例都只覆盖「三个库都是 SQLite」或「某一个库的 DSN 指向不可达地址」。
⇒ **三个 DSN 同时指向真实 Postgres 时的整条装配链**(含 `closers` 的收尾顺序、事务绑定的 Store)没跑过。
⇒ 这条也被 T53.25 的环境一有就能补上(但 T53.25 只测取号,不断言装配链)—— **装配链仍要靠 P5-3-V 人工过一遍**。

### 顾虑 5 —— **`strings.TrimSpace(dsn) != ""` 的口径**

只含空格 / 换行的 DSN 算**没给** ⇒ 走 SQLite。⚠️ 这是简报 §4.3 明确要求的口径,
但要注意:**它与「DSN 非空 ⇒ Postgres」在「只打了空格」这一格里是矛盾的** ——
用户写了 `-accounts-dsn="   "` 会**静默走 SQLite**,而用户以为自己在用 Postgres。
⇒ 这是**简报裁决的口径**,本轮照办;但值得在运维手册里提一句(本轮**不许**改文档 ⇒ 留给协调方)。

### 顾虑 6 —— **本工作区的并发提交**

本工作区同时有**协调方**(`docs/**`)与**别的执行者**(`internal/imgapi/**`、`internal/proxy/**`、`internal/util/**`)
在改东西。我做了两件与并发有关的事,如实报备:

1. `git reset --soft HEAD~1` 那一瞬间把协调方刚落下的 `46689d6` 顶掉了 ⇒
   **立即用 `git reset --soft 46689d6` 恢复** ⇒ 分支链完整(§9 有链)。
   ⚠️ **reflog 里能看到这个来回**(`HEAD@{1}: reset: moving to HEAD~1`)。
2. 最后跑 `go test ./...` 时,工作区里**别的执行者的未提交改动**让 `internal/imgapi` 红了
   (`TestRedactSecrets_SecretValuesAreGone`)⇒ 那是**他们**的活(§8 已用干净拷贝对照证明)。
   ⇒ **本卡在 HEAD 的干净拷贝上全绿**。

---

## 11. 附:本轮新增/改动的开关(供运维手册参考)

```
-accounts-dsn string   账号库的 PostgreSQL DSN;留空 = 用 -accounts-db 的 SQLite 文件
-tokens-dsn   string   令牌库的 PostgreSQL DSN;留空 = 用 -tokens-db 的 SQLite 文件
-usage-dsn    string   用量库的 PostgreSQL DSN;留空 = 用 -usage-db 的 SQLite 文件
```

⚠️ **三个开关默认全是空** ⇒ **单机默认路径与从前一字不差**。
⚠️ **三个开关互相独立** —— 不许「一个 DSN 管三个库」。
⚠️ **配置文件(`-config`)自动生效** —— `internal/cliconf` 是「一行一个开关」的通用格式
⇒ 新开关不用额外适配就能写进配置文件,值里可以写 `${VAR}`
⇒ **口令可以用 `${PGPASSWORD}` 从环境变量取**,不必写进文件。
⚠️ **DSN 一个字都不许进日志 / 错误文本 / metrics** —— 已由 T53.24 钉住。
