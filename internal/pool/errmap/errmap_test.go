package errmap_test

import (
	"context"
	"database/sql"
	"errors"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/errmap"
	"gptrgtry/internal/pool/sqlite"

	// ⚠️ 旁路只读连接要用同一个驱动 —— 驱动名由 modernc 注册为 "sqlite"。
	_ "modernc.org/sqlite"
)

// baseTime 是测试里固定「现在」的基准时刻(整秒 —— status_until 按秒截断)。
//
// ⚠️ 所有测试都用它,**不用 time.Sleep** —— sleep 是 flaky 的根源。
var baseTime = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

// fixture 是一次测试用的「池子 + 调度器 + 只读旁路连接」。
//
// ⚠️ 为什么要有旁路连接:status_until 的「NULL vs 零时间」与 forbidden_count
// 在 pool.Account 里读不全,外部测试包又拿不到 sqlite.Store 的未导出 db 字段
// ⇒ 只能另开一条**只读**连接查同一个库文件。
type fixture struct {
	st   *sqlite.Store
	side *sql.DB
	now  time.Time
	sch  *pool.Scheduler
}

// newFixture 开一个时钟固定在 baseTime 的库与调度器。
//
// ⚠️ **调度器的时钟与 sqlite 的时钟必须指向同一个时刻** ——
// 领用/续租/回收三边对「现在」的理解不一致,测出来的都是假象。
func newFixture(t *testing.T, opts pool.SchedulerOptions) *fixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "t.db")
	// ⚠️ 参数要和 sqlite.DefaultDSN 一致(尤其 _txlock=immediate)——
	// 否则测试里的事务行为和生产不一样,会漏掉锁相关的问题。
	dsn := "file:" + path +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
	f := &fixture{now: baseTime}
	st, err := sqlite.Open(dsn, sqlite.WithClock(func() time.Time { return f.now }))
	if err != nil {
		t.Fatalf("打开 sqlite 库: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	side, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("开只读旁路连接: %v", err)
	}
	side.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = side.Close() })
	f.st = st
	f.side = side
	if opts.Now == nil {
		opts.Now = func() time.Time { return f.now }
	}
	f.sch = pool.NewScheduler(st, opts)
	return f
}

// insert 插一个账号,返回它的 id。
func (f *fixture) insert(t *testing.T, email string) int64 {
	t.Helper()
	id, err := f.st.InsertAccount(context.Background(), pool.Account{
		Email:         email,
		AccessToken:   "test-access-token",
		RefreshToken:  "test-refresh-token",
		Status:        pool.StatusFresh,
		FingerprintID: 1,
		DeviceID:      "test-device-" + email,
	})
	if err != nil {
		t.Fatalf("插入账号: %v", err)
	}
	return id
}

// get 读一个账号(领域模型)。
func (f *fixture) get(t *testing.T, id int64) pool.Account {
	t.Helper()
	a, err := f.st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("读账号 id=%d: %v", id, err)
	}
	return a
}

// rawRow 是直接查库拿到的行。
type rawRow struct {
	status         string
	statusUntil    sql.NullInt64
	forbiddenCount int
	lastError      sql.NullString
	usedCount      int
}

// raw 直接查库读一行。
func (f *fixture) raw(t *testing.T, id int64) rawRow {
	t.Helper()
	var r rawRow
	err := f.side.QueryRow(`SELECT status, status_until, forbidden_count, last_error, used_count
		FROM accounts WHERE id = ?`, id).
		Scan(&r.status, &r.statusUntil, &r.forbiddenCount, &r.lastError, &r.usedCount)
	if err != nil {
		t.Fatalf("旁路查库 id=%d: %v", id, err)
	}
	return r
}

// acquire 是取号的简写。
func (f *fixture) acquire(t *testing.T) pool.Lease {
	t.Helper()
	l, err := f.sch.Acquire(context.Background(), nil)
	if err != nil {
		t.Fatalf("取号: %v", err)
	}
	return l
}

// acquireOne 只领指定的那一个号 —— 端到端用例要确定「归还的是哪一个号」。
func (f *fixture) acquireOne(t *testing.T, id int64) pool.Lease {
	t.Helper()
	l, err := f.sch.Acquire(context.Background(), []int64{id})
	if err != nil {
		t.Fatalf("取号 id=%d: %v", id, err)
	}
	return l
}

// releaseByBridge 走**整条链**归还:上游错误 → errmap.Map → Scheduler.Release → 落库。
//
// ⚠️ 这就是本卡真正的验收面 —— 桥包、池侧规则、状态机、存储层四段一次串通。
func (f *fixture) releaseByBridge(t *testing.T, l pool.Lease, upstream error) (pool.Trigger, pool.FailureKind) {
	t.Helper()
	fail, ok := errmap.From(upstream)
	if !ok {
		t.Fatalf("From(%v) 返回 ok=false", upstream)
	}
	tr, params, ok := errmap.Map(upstream)
	if !ok {
		t.Fatalf("Map(%v) 返回 ok=false", upstream)
	}
	// ⚠️ Params.Now 留零值 ⇒ Scheduler.Release 用**调度器的时钟**填 ——
	// 这正是固定时钟能生效的地方。
	if _, err := f.sch.Release(context.Background(), l, tr, params); err != nil {
		t.Fatalf("归还: %v", err)
	}
	return tr, fail.Kind
}

// ---- 桥包单测(T2.1 ~ T2.8)----

// T2.1 401 ⇒ FailureUnauthorized,状态码带过来。
func TestFrom_Unauthorized(t *testing.T) {
	f, ok := errmap.From(&imgapi.Error{Kind: imgapi.ErrUnauthorized, Status: 401})
	if !ok {
		t.Fatal("From 的 ok = false,想要 true")
	}
	if f.Kind != pool.FailureUnauthorized {
		t.Fatalf("Kind = %v,想要 unauthorized", f.Kind)
	}
	if f.Status != 401 {
		t.Fatalf("Status = %d,想要 401", f.Status)
	}
}

// T2.2 429 ⇒ FailureRateLimited,**冷却时长原样带过来**。
//
// ⚠️ 冷却时长丢了 = 号 0 秒后又被拉起来再失败(卡片「坑」段点名的最坏误判)。
func TestFrom_RateLimitedKeepsRetryAfter(t *testing.T) {
	f, ok := errmap.From(&imgapi.Error{
		Kind:       imgapi.ErrRateLimited,
		Status:     429,
		RetryAfter: 30 * time.Second,
	})
	if !ok {
		t.Fatal("From 的 ok = false,想要 true")
	}
	if f.Kind != pool.FailureRateLimited {
		t.Fatalf("Kind = %v,想要 rate_limited", f.Kind)
	}
	if f.RetryAfter != 30*time.Second {
		t.Fatalf("RetryAfter = %v,想要 30s", f.RetryAfter)
	}
	if f.Status != 429 {
		t.Fatalf("Status = %d,想要 429", f.Status)
	}
}

// T2.3 403 ⇒ FailureForbidden。
func TestFrom_Forbidden(t *testing.T) {
	f, ok := errmap.From(&imgapi.Error{Kind: imgapi.ErrForbidden, Status: 403})
	if !ok {
		t.Fatal("From 的 ok = false,想要 true")
	}
	if f.Kind != pool.FailureForbidden {
		t.Fatalf("Kind = %v,想要 forbidden", f.Kind)
	}
	if f.Status != 403 {
		t.Fatalf("Status = %d,想要 403", f.Status)
	}
}

// T2.4 额度用完 ⇒ FailureQuotaExhausted(**不是策略**),恢复时刻原样带过来。
//
// ⚠️ 「恢复时刻归零」= 状态机兜底 6 小时 ⇒ 号白躺 6 小时。
func TestFrom_QuotaExhaustedKeepsResetAt(t *testing.T) {
	resetAt := baseTime.Add(6 * time.Hour)
	f, ok := errmap.From(&imgapi.Error{Kind: imgapi.ErrQuotaExhausted, ResetAt: resetAt})
	if !ok {
		t.Fatal("From 的 ok = false,想要 true")
	}
	if f.Kind != pool.FailureQuotaExhausted {
		t.Fatalf("Kind = %v,想要 quota_exhausted", f.Kind)
	}
	if f.Kind == pool.FailureContentPolicy {
		t.Fatal("额度用完被映射成了内容策略拒绝")
	}
	if !f.ResetAt.Equal(resetAt) {
		t.Fatalf("ResetAt = %v,想要 %v", f.ResetAt, resetAt)
	}
}

// T2.5 策略拒绝 ⇒ FailureContentPolicy。
func TestFrom_ContentPolicy(t *testing.T) {
	f, ok := errmap.From(&imgapi.Error{Kind: imgapi.ErrContentPolicy})
	if !ok {
		t.Fatal("From 的 ok = false,想要 true")
	}
	if f.Kind != pool.FailureContentPolicy {
		t.Fatalf("Kind = %v,想要 content_policy", f.Kind)
	}
}

// T2.6 5xx 的真实形态(**Kind == nil**)⇒ FailureTransient。
//
// ⚠️ 这一支最容易漏:imgapi 的 kindForStatus 只认 401/403/429,
// 所以 5xx 的 Error.Kind 就是 nil —— 桥包必须**显式**处理它。
func TestFrom_UnknownKindIsTransient(t *testing.T) {
	upstream := &imgapi.Error{Status: 500}
	// ⚠️ 先确认前提:5xx 的错误确实没有分类(否则本测试测的是别的形态)。
	if upstream.Kind != nil {
		t.Fatalf("上游错误的 Kind = %v,想要 nil(5xx 没有语义分类)", upstream.Kind)
	}
	f, ok := errmap.From(upstream)
	if !ok {
		t.Fatal("From 的 ok = false,想要 true")
	}
	if f.Kind != pool.FailureTransient {
		t.Fatalf("Kind = %v,想要 transient", f.Kind)
	}
	if f.Status != 500 {
		t.Fatalf("Status = %d,想要 500", f.Status)
	}
}

// T2.7 不是 imgapi.Error 的错(网络错 / 别的包的错)⇒ FailureTransient。
func TestFrom_NonImgapiErrorIsTransient(t *testing.T) {
	f, ok := errmap.From(errors.New("网络断了"))
	if !ok {
		t.Fatal("From 的 ok = false,想要 true")
	}
	if f.Kind != pool.FailureTransient {
		t.Fatalf("Kind = %v,想要 transient", f.Kind)
	}
}

// T2.8 From(nil) ⇒ ok == false(「没有失败」不是一种失败)。
func TestFrom_NilError(t *testing.T) {
	f, ok := errmap.From(nil)
	if ok {
		t.Fatal("From(nil) 的 ok = true,想要 false")
	}
	if f.Kind != pool.FailureUnknown {
		t.Fatalf("Kind = %v,想要零值(unknown)", f.Kind)
	}
}

// ---- 端到端(T2.9 ~ T2.14):错误 → 桥 → 池侧 → 归还 → 真的落库 ----

// T2.9 429 ⇒ 落库 cooldown,status_until = now + retry_after。
//
// ⚠️ last_error 必须是**短标签**「http_429」—— 库里只落标签,
// **上游原文绝不进库**(原文可能带 token/cookie/邮箱)。
func TestEndToEnd_RateLimitedGoesCooldown(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "acct-1@example.invalid")
	l := f.acquire(t)

	retryAfter := 30 * time.Second
	tr, kind := f.releaseByBridge(t, l, &imgapi.Error{
		Kind:       imgapi.ErrRateLimited,
		Status:     429,
		RetryAfter: retryAfter,
	})
	if tr != pool.TriggerRateLimited {
		t.Fatalf("Trigger = %v,想要 rate_limited", tr)
	}
	if !pool.SwitchAccount(kind) {
		t.Fatal("429 应当换号")
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusCooldown) {
		t.Fatalf("库里状态 = %q,想要 cooldown", row.status)
	}
	want := baseTime.Add(retryAfter).Unix()
	if !row.statusUntil.Valid || row.statusUntil.Int64 != want {
		t.Fatalf("status_until = %v,想要 %d(now + retry_after)", row.statusUntil, want)
	}
	if !row.lastError.Valid || row.lastError.String != "http_429" {
		t.Fatalf("last_error = %v,想要 http_429(短标签,不是上游原文)", row.lastError)
	}
}

// T2.10 401 ⇒ 落库 need_refresh。
func TestEndToEnd_UnauthorizedGoesNeedRefresh(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "acct-1@example.invalid")
	l := f.acquire(t)

	tr, kind := f.releaseByBridge(t, l, &imgapi.Error{Kind: imgapi.ErrUnauthorized, Status: 401})
	if tr != pool.TriggerUnauthorized {
		t.Fatalf("Trigger = %v,想要 unauthorized", tr)
	}
	if !pool.SwitchAccount(kind) {
		t.Fatal("401 应当换号")
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusNeedRefresh) {
		t.Fatalf("库里状态 = %q,想要 need_refresh", row.status)
	}
	if !row.lastError.Valid || row.lastError.String != "http_401" {
		t.Fatalf("last_error = %v,想要 http_401(短标签,不是上游原文)", row.lastError)
	}
}

// T2.11 403 ⇒ 落库 suspect,且 forbidden_count == 1。
func TestEndToEnd_ForbiddenGoesSuspectAndCounts(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "acct-1@example.invalid")
	l := f.acquire(t)

	tr, kind := f.releaseByBridge(t, l, &imgapi.Error{Kind: imgapi.ErrForbidden, Status: 403})
	if tr != pool.TriggerForbidden {
		t.Fatalf("Trigger = %v,想要 forbidden", tr)
	}
	if !pool.SwitchAccount(kind) {
		t.Fatal("403 应当换号")
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusSuspect) {
		t.Fatalf("库里状态 = %q,想要 suspect", row.status)
	}
	if row.forbiddenCount != 1 {
		t.Fatalf("forbidden_count = %d,想要 1", row.forbiddenCount)
	}
	if !row.lastError.Valid || row.lastError.String != "http_403" {
		t.Fatalf("last_error = %v,想要 http_403(短标签,不是上游原文)", row.lastError)
	}
}

// T2.12 额度用完 ⇒ 落库 quota_exhausted,status_until == ResetAt。
func TestEndToEnd_QuotaExhaustedGoesQuotaExhausted(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "acct-1@example.invalid")
	l := f.acquire(t)

	// ⚠️ **恢复时刻必须与兜底值(6 小时)不同** ——
	// 否则「带过来了」与「解析不出来,状态机兜底 6 小时」这两种情况落库结果一样,
	// 这条断言就白写了(一个号白躺 6 小时正是卡片点名的最坏误判)。
	resetAt := baseTime.Add(3 * time.Hour)
	tr, kind := f.releaseByBridge(t, l, &imgapi.Error{Kind: imgapi.ErrQuotaExhausted, ResetAt: resetAt})
	if tr != pool.TriggerQuotaExhausted {
		t.Fatalf("Trigger = %v,想要 quota_exhausted", tr)
	}
	if !pool.SwitchAccount(kind) {
		t.Fatal("额度用完应当换号")
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusQuotaExhausted) {
		t.Fatalf("库里状态 = %q,想要 quota_exhausted", row.status)
	}
	if !row.statusUntil.Valid || row.statusUntil.Int64 != resetAt.Unix() {
		t.Fatalf("status_until = %v,想要 %d(ResetAt)", row.statusUntil, resetAt.Unix())
	}
	if !row.lastError.Valid || row.lastError.String != "quota_exhausted" {
		t.Fatalf("last_error = %v,想要 quota_exhausted(短标签,不是上游原文)", row.lastError)
	}
}

// T2.13 策略拒绝 ⇒ 落库 fresh,且 **forbidden_count == 0**(账号无罪)。
//
// ⚠️ 这一条钉的是「一句违禁 prompt 把好账号烧掉」那个坑:
// 策略拒绝**不许**进 403 计数,也不许把号踢下去。
//
// ⚠️ 另钉一条凭据约束:策略拒绝后 **last_error 必须保持空** ——
// 落库的是「短标签」,策略文案(上游原文)绝不进库。
func TestEndToEnd_ContentPolicyKeepsAccountAndDoesNotCount(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "acct-1@example.invalid")
	l := f.acquire(t)

	tr, kind := f.releaseByBridge(t, l, &imgapi.Error{Kind: imgapi.ErrContentPolicy})
	if tr != pool.TriggerContentPolicy {
		t.Fatalf("Trigger = %v,想要 content_policy", tr)
	}
	if pool.SwitchAccount(kind) {
		t.Fatal("策略拒绝不该换号")
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusFresh) {
		t.Fatalf("库里状态 = %q,想要 fresh", row.status)
	}
	if row.forbiddenCount != 0 {
		t.Fatalf("forbidden_count = %d,想要 0(策略拒绝不进 403 计数)", row.forbiddenCount)
	}
	// ⚠️ 策略拒绝 ⇒ 回到 fresh ⇒ 状态机**不写** last_error
	//(Scheduler.Release 只在「落到非 fresh 状态」时才记 last_error)⇒
	// 这里要断言的是「库里没有多出任何文本」。
	if row.lastError.Valid && row.lastError.String != "" {
		t.Fatalf("last_error = %q,想要空(策略文案绝不进库)", row.lastError.String)
	}
}

// T2.14 瞬时故障(5xx)⇒ 落库 fresh(账号无罪)。
func TestEndToEnd_TransientKeepsAccount(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "acct-1@example.invalid")
	l := f.acquire(t)

	tr, kind := f.releaseByBridge(t, l, &imgapi.Error{Status: 503})
	if tr != pool.TriggerTransient {
		t.Fatalf("Trigger = %v,想要 transient", tr)
	}
	if !pool.SwitchAccount(kind) {
		t.Fatal("瞬时故障应当换号")
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusFresh) {
		t.Fatalf("库里状态 = %q,想要 fresh", row.status)
	}
	if row.forbiddenCount != 0 {
		t.Fatalf("forbidden_count = %d,想要 0(瞬时故障不进 403 计数)", row.forbiddenCount)
	}
}

// ---- 组合入口与边界守卫(T2.15 ~ T2.17)----

// T2.15 Map = From + Classify,两条路径给出同一个答案。
func TestMap_CombinesFromAndClassify(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"401", &imgapi.Error{Kind: imgapi.ErrUnauthorized, Status: 401}},
		{"429", &imgapi.Error{Kind: imgapi.ErrRateLimited, Status: 429, RetryAfter: 30 * time.Second}},
		{"403", &imgapi.Error{Kind: imgapi.ErrForbidden, Status: 403}},
		{"额度用完", &imgapi.Error{Kind: imgapi.ErrQuotaExhausted, ResetAt: baseTime.Add(6 * time.Hour)}},
		{"策略拒绝", &imgapi.Error{Kind: imgapi.ErrContentPolicy}},
		{"5xx", &imgapi.Error{Status: 500}},
		{"网络错", errors.New("网络断了")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fail, ok := errmap.From(c.err)
			if !ok {
				t.Fatal("From 的 ok = false,想要 true")
			}
			wantTr, wantParams := fail.Classify()
			gotTr, gotParams, ok := errmap.Map(c.err)
			if !ok {
				t.Fatal("Map 的 ok = false,想要 true")
			}
			if gotTr != wantTr {
				t.Fatalf("Map 的 Trigger = %v,想要 %v", gotTr, wantTr)
			}
			if gotParams != wantParams {
				t.Fatalf("Map 的 Params = %+v,想要 %+v", gotParams, wantParams)
			}
		})
	}
	if _, _, ok := errmap.Map(nil); ok {
		t.Fatal("Map(nil) 的 ok = true,想要 false")
	}
}

// T2.16 **internal/pool 的本地 import 闭包里不许出现 internal/imgapi**。
//
// ⚠️ 为什么要查「闭包」而不只是池自己的 import 段:
//
//	只看直接 import 的话,**传递依赖**会静默放行 ——
//	将来某个被池 import 的新包自己 import 了 imgapi,池就间接依赖协议客户端了,
//	而守卫照样绿。**一个会静默失效的守卫比没有守卫更坏。**
//
// ⚠️ 边界**不扩大**:闭包里**只查 internal/imgapi 这一个包** ——
//
//	不是「池不许依赖任何东西」。
//
// ⚠️ 闭包只跟进**本模块内**的 import(别的模块的包不在本仓里,扫不到)。
func TestPoolPackageDoesNotImportImgapi(t *testing.T) {
	poolDir := poolPackageDir(t)
	moduleRoot, modulePath := moduleRootAndPath(t, poolDir)
	forbidden := forbiddenImportPath(modulePath)

	closure := importClosure(t, poolDir, moduleRoot, modulePath)
	if len(closure) == 0 {
		t.Fatal("没扫到任何 .go 文件(路径算错了?)")
	}
	// ⚠️ 扫不到池自己的文件 ⇒ 守卫等于没跑(永绿空守卫)⇒ 必须硬失败。
	if !containsFile(closure, poolDir) {
		t.Fatalf("闭包里没有 internal/pool 自己的文件(扫到 %d 个文件)—— 守卫形同虚设", len(closure))
	}
	for _, file := range closure {
		for _, imp := range importsOf(t, file) {
			if !isForbiddenImport(imp, forbidden) {
				continue
			}
			t.Errorf("%s import 了 %s —— 池(及其依赖闭包)不许依赖协议客户端(规格 §12.3 / 决定 D5)",
				relTo(moduleRoot, file), imp)
		}
	}
}

// ---- 端到端:归还只碰被归还的那个号(T2.18)----

// T2.18 归还**只**改被归还的那个号 —— 池里另一个号不该被顺手改掉。
//
// ⚠️ 库里只有一个号时,「落库到正确的行」是**平凡成立**的 ——
//
//	断言的是「状态变了」,不是「变的是**那一行**」。这条补上第二个号。
func TestEndToEnd_ReleaseTouchesOnlyTheReturnedAccount(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	// ⚠️ **B 先插、A 后插** ⇒ A 的 id 更大。
	//	这样「改错了行」这类错(比如改的是「第一行」而不是「被归还的那一行」)
	//	才会被这条用例抓到 —— 若 A 的 id 最小,「改第一行」与「改被归还的行」结果一样。
	idB := f.insert(t, "acct-b@example.invalid")
	idA := f.insert(t, "acct-a@example.invalid")
	// ⚠️ **只领 A** —— 否则调度器按「最少使用」挑,挑中的是哪个号就不确定了。
	l := f.acquireOne(t, idA)
	// ⚠️ 先确认前提:被归还的 A 是 id **较大**的那个。
	if idA <= idB {
		t.Fatalf("A 的 id = %d,想要比 B 的 id(%d)大", idA, idB)
	}

	f.releaseByBridge(t, l, &imgapi.Error{
		Kind:       imgapi.ErrRateLimited,
		Status:     429,
		RetryAfter: 30 * time.Second,
	})

	rowA := f.raw(t, idA)
	if rowA.status != string(pool.StatusCooldown) {
		t.Fatalf("A 的状态 = %q,想要 cooldown", rowA.status)
	}
	if !rowA.lastError.Valid || rowA.lastError.String != "http_429" {
		t.Fatalf("A 的 last_error = %v,想要 http_429", rowA.lastError)
	}

	rowB := f.raw(t, idB)
	if rowB.status != string(pool.StatusFresh) {
		t.Fatalf("B 的状态 = %q,想要 fresh(没被领用,不该被改动)", rowB.status)
	}
	if rowB.statusUntil.Valid {
		t.Fatalf("B 的 status_until = %d,想要 NULL", rowB.statusUntil.Int64)
	}
	if rowB.forbiddenCount != 0 {
		t.Fatalf("B 的 forbidden_count = %d,想要 0", rowB.forbiddenCount)
	}
	if rowB.usedCount != 0 {
		t.Fatalf("B 的 used_count = %d,想要 0(B 从没被领用过)", rowB.usedCount)
	}
	if rowB.lastError.Valid && rowB.lastError.String != "" {
		t.Fatalf("B 的 last_error = %q,想要空", rowB.lastError.String)
	}
}

// T2.17 忽略 Map 的第三个返回值 ⇒ 零值 Trigger(= TriggerLeased)⇒ 状态机必须**报错**。
//
// ⚠️ pool.Trigger 的零值是 TriggerLeased(iota 从 0 起)——
//
//	所以「忽略 ok」会把「没有失败」变成一次「领用」信号。
//	这条测试钉住:这种误用必须**响亮地失败**,不许静默迁移。
//
// ⚠️ 「响亮」的前提是账号处于 **in_use** —— 归还路径上正是如此;
//
//	账号若是 fresh,Step(TriggerLeased) 是**合法迁移**(fresh → in_use)⇒ 不报错。
func TestMap_NilErrorTriggerCannotSilentlyTransition(t *testing.T) {
	// ⚠️ 先确认前提:零值 Trigger 确实是 TriggerLeased。
	if pool.Trigger(0) != pool.TriggerLeased {
		t.Fatalf("pool.Trigger 的零值 = %v,想要 TriggerLeased(前提变了,本测试要重写)", pool.Trigger(0))
	}
	tr, params, ok := errmap.Map(nil)
	if ok {
		t.Fatal("Map(nil) 的 ok = true,想要 false")
	}

	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "acct-1@example.invalid")
	f.acquire(t)
	// 账号此刻是 in_use(已被领用)—— 归还没有发生。
	acc := f.get(t, id)
	if acc.Status != pool.StatusInUse {
		t.Fatalf("账号状态 = %q,想要 in_use", acc.Status)
	}
	// 把零值 Trigger 喂给状态机 ⇒ 必须报错。
	if _, err := acc.Step(tr, params); !errors.Is(err, pool.ErrIllegalTransition) {
		t.Fatalf("Step 的错误 = %v,想要 ErrIllegalTransition(不许静默迁移)", err)
	}
}

// ---- 守卫的辅助函数 ----

// poolPackageDir 定位 internal/pool 这个包目录。
//
// ⚠️ **主路径用 os.Getwd()** —— `go test` 的**工作目录就是包目录**,而且是绝对路径,
//
//	连 `go test -trimpath` 也不受影响(trimpath 只改二进制里记的源码路径)。
//	runtime.Caller 只作兜底:`-trimpath` 下它给的是「模块/包/文件」的相对形态,
//	拿它算目录会得到一个不存在的路径 ⇒ 守卫扫不到文件 ⇒ **误红**。
func poolPackageDir(t *testing.T) string {
	t.Helper()
	var candidates []string
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(wd, ".."))
	}
	if _, thisFile, _, ok := runtime.Caller(0); ok {
		candidates = append(candidates, filepath.Dir(filepath.Dir(thisFile)))
	}
	for _, c := range candidates {
		abs, err := filepath.Abs(c)
		if err != nil {
			continue
		}
		if looksLikePoolDir(abs) {
			return abs
		}
	}
	t.Fatalf("定位不到 internal/pool 目录(试过 %v)", candidates)
	return ""
}

// looksLikePoolDir 确认这个目录确实是池的包目录。
//
// ⚠️ 用「池自己的几个文件」做**形状检查** ——
//
//	免得定位到某个恰好存在、但其实不是池的目录,扫出一堆无关文件。
func looksLikePoolDir(dir string) bool {
	for _, name := range []string{"state.go", "lease.go", "model.go"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			return false
		}
	}
	return true
}

// moduleRootAndPath 找到 go.mod,读出仓库根与模块名。
func moduleRootAndPath(t *testing.T, from string) (root, modulePath string) {
	t.Helper()
	dir := from
	for {
		if b, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "module ") {
					return dir, strings.TrimSpace(strings.TrimPrefix(line, "module "))
				}
			}
			t.Fatalf("go.mod 里没有 module 行(%s)", dir)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	t.Fatalf("找不到 go.mod(从 %s 往上找)", from)
	return "", ""
}

// forbiddenImportPath 拼出「协议客户端」的 import 路径。
//
// ⚠️ **模块名从 go.mod 读,不写死** ——
//
//	写死的话,模块改名后这个路径永远匹配不上 ⇒ 守卫变成**永绿空守卫**。
func forbiddenImportPath(modulePath string) string {
	return modulePath + "/internal/imgapi"
}

// isForbiddenImport 判断一个 import 路径是不是「协议客户端」。
//
// ⚠️ 两道判据:精确匹配(go.mod 拼出来的)+ 后缀匹配 ——
//
//	后缀那条兜住「模块改名、目录没改名」的情况,也兜住「换个模块名引同一个目录」。
func isForbiddenImport(path, forbidden string) bool {
	return path == forbidden || strings.HasSuffix(path, "/internal/imgapi")
}

// importClosure 收集从 from 出发、沿**本模块内**的 import 递归下去的闭包文件。
//
// ⚠️ 递归是这条守卫的关键:只看一层 ⇒ 传递依赖静默放行。
// ⚠️ visited 集合防环(pool 与 pool/sqlite 互相 import)。
func importClosure(t *testing.T, from, moduleRoot, modulePath string) []string {
	t.Helper()
	seen := map[string]bool{}
	var files []string
	var walk func(dir string)
	walk = func(dir string) {
		if seen[dir] {
			return
		}
		seen[dir] = true
		entries, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatalf("列目录 %s: %v", dir, err)
		}
		for _, file := range entries {
			files = append(files, file)
			for _, imp := range importsOf(t, file) {
				sub, ok := localDirFor(imp, moduleRoot, modulePath)
				if !ok {
					continue
				}
				walk(sub)
			}
		}
	}
	walk(from)
	return files
}

// localDirFor 把一个**本模块内**的 import 路径翻成目录。
//
// ⚠️ 别的模块的包(比如 modernc.org/sqlite)不在本仓里 ⇒ 扫不到 ⇒ 不跟进。
func localDirFor(imp, moduleRoot, modulePath string) (string, bool) {
	if !strings.HasPrefix(imp, modulePath+"/") {
		return "", false
	}
	rel := strings.TrimPrefix(imp, modulePath+"/")
	dir := filepath.Join(moduleRoot, filepath.FromSlash(rel))
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return "", false
	}
	return dir, true
}

// importsOf 读一个 .go 文件的 import 路径。
//
// ⚠️ 用 go/parser 而不是文本扫描:池侧的**注释**里到处写着「internal/imgapi」这几个字,
//
//	文本扫描会把注释当成 import ⇒ 误报。
//
// ⚠️ **空白导入(`_ "..."`)照样认出来** —— 那也是一条依赖边。
func importsOf(t *testing.T, file string) []string {
	t.Helper()
	parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("解析 %s: %v", filepath.Base(file), err)
	}
	var out []string
	for _, imp := range parsed.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		out = append(out, p)
	}
	return out
}

// containsFile 判断闭包里有没有某个目录下的文件。
func containsFile(files []string, dir string) bool {
	for _, f := range files {
		if filepath.Dir(f) == dir {
			return true
		}
	}
	return false
}

// relTo 把绝对路径缩成相对仓库根的短路径(报错信息好看)。
func relTo(root, file string) string {
	rel, err := filepath.Rel(root, file)
	if err != nil {
		return filepath.Base(file)
	}
	return filepath.ToSlash(rel)
}
