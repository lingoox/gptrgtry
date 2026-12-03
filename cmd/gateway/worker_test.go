package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gptrgtry/internal/pool"
	poolsqlite "gptrgtry/internal/pool/sqlite"
)

// ⚠️ 本文件是 **package main**(内部测试包)——
// 它要直接调 worker.go 里的未导出符号(workerParams / startWorkers /
// refreshReport / quotaReport / expiryReport / runWorker)。
//
// ⚠️ 本文件**不发任何网络请求**:续期器与额度查询器都是注入的假实现
// (pool.TokenRefresher / pool.QuotaProber),账号库是本地 SQLite 临时文件。
//
// ⚠️ **一律用带超时的等待** —— 不许裸 time.Sleep:
// 变异把循环卡死时,用例要红成断言失败,而不是把整个测试进程挂死。

// ─── 测试替身 ─────────────────────────────────────────────────────

// fakeRefresher 是假的续期器 —— **不碰真上游**。
type fakeRefresher struct {
	// mu 保护下面的字段:续期在后台 goroutine 里跑。
	mu sync.Mutex
	// calls 是被调用的次数。
	calls int
	// access / refresh 是续期成功时给的新 token。
	access  string
	refresh string
	// err 非空时返回这个错误(系统级失败)。
	err error
	// failIDs 是「续期一律失败」的账号 id 集合。
	//
	// ⚠️ 用来钉住「这个号这一轮不该被续回」——
	// 系统级失败**不改状态**(号仍是 need_refresh),下一轮还会再来。
	failIDs map[int64]bool
}

// RefreshTokens 实现 pool.TokenRefresher。
func (f *fakeRefresher) RefreshTokens(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return pool.RefreshOutcome{}, f.err
	}
	if f.failIDs[acc.ID] {
		return pool.RefreshOutcome{}, errors.New("占位续期失败")
	}
	return pool.RefreshOutcome{AccessToken: f.access, RefreshToken: f.refresh}, nil
}

// Calls 返回被调用的次数。
func (f *fakeRefresher) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// fakeProber 是假的额度查询器 —— **不碰真上游**。
type fakeProber struct {
	// mu 保护下面的字段:巡检在后台 goroutine 里跑。
	mu sync.Mutex
	// calls 是被调用的次数。
	calls int
	// remaining 是每次返回的剩余额度;nil = 未知。
	remaining *int
	// resetAt 是每次返回的额度重置时刻。
	resetAt time.Time
	// err 非空时返回这个错误。
	err error
}

// ProbeQuota 实现 pool.QuotaProber。
func (f *fakeProber) ProbeQuota(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return pool.QuotaInfo{}, f.err
	}
	return pool.QuotaInfo{Remaining: f.remaining, ResetAt: f.resetAt}, nil
}

// workerLogBuffer 是**并发安全**的日志缓冲。
//
// ⚠️ 与 T49.9 用的 bytes.Buffer 不同 —— 这里的日志是后台 goroutine 写的,
// 测试线程同时在读 ⇒ 必须加锁。
type workerLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write 实现 io.Writer。
func (b *workerLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// String 返回到目前为止的日志全文。
func (b *workerLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// ─── 夹具 ─────────────────────────────────────────────────────────

// newWorkerStore 开一个真 SQLite 账号库(临时目录里的库文件)。
//
// ⚠️ **必须是真库** —— 三个 worker 的落库效果只有真库能验。
func newWorkerStore(t *testing.T) *poolsqlite.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "accounts.db")
	dsn := "file:" + path +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
	st, err := poolsqlite.Open(dsn)
	if err != nil {
		t.Fatalf("打开账号库: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// deviceSeq 给每个夹具账号发一个**互不相同**的设备 id。
//
// ⚠️ device_id 是 UNIQUE —— 复用同一个会让第二个账号插不进去。
var deviceSeq atomic.Int64

// workerInsertAccount 往库里插一个账号,返回它的 id。
//
// ⚠️ **凭据一律占位** —— 不许出现真实邮箱 / token。
func workerInsertAccount(t *testing.T, st pool.Store, a pool.Account) int64 {
	t.Helper()
	if a.Status == "" {
		a.Status = pool.StatusFresh
	}
	if a.DeviceID == "" {
		a.DeviceID = "placeholder-device-" + strconv.FormatInt(deviceSeq.Add(1), 10)
	}
	id, err := st.InsertAccount(context.Background(), a)
	if err != nil {
		// ⚠️ 错误文本里只有 id 这类非凭据信息 —— 不回显邮箱。
		t.Fatalf("插入账号失败: %v", err)
	}
	return id
}

// countByStatus 数一数某个状态的账号有几个。
func countByStatus(t *testing.T, st pool.Store, want pool.Status) int {
	t.Helper()
	accs, err := st.ListAccounts(context.Background())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	n := 0
	for _, a := range accs {
		if a.Status == want {
			n++
		}
	}
	return n
}

// waitFor 轮询到 cond 为真;超时则**断言失败**。
//
// ⚠️ 这是「带超时的等待」的统一入口 —— 变异把循环卡死时,
// 用例红成「超时」这条断言,而不是把测试进程挂死。
func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("超时(%s):%s", timeout, what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitDone 等一个 channel 在 timeout 内有值;超时则**断言失败**。
func waitDone(t *testing.T, timeout time.Duration, what string, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(timeout):
		t.Fatalf("超时(%s):%s", timeout, what)
	}
}

// startTestWorkers 起一组 worker,周期拉得很长(只跑第一轮),便于确定性地断言。
//
// ⚠️ **周期给一小时** ⇒ 只跑第一轮 ⇒ 用例断言的是「一轮之后」的状态,
// 不会因为多跑几轮而漂。
//
// ⚠️ **日志缓冲交给调用方** —— 有的用例要读 worker 记下来的巡检结果。
func startTestWorkers(t *testing.T, st pool.Store, p workerParams, deps workerDeps, logger *log.Logger) *workerGroup {
	t.Helper()
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	if p.RefreshInterval == 0 {
		p.RefreshInterval = time.Hour
	}
	if p.QuotaInterval == 0 {
		p.QuotaInterval = time.Hour
	}
	if p.ExpiryInterval == 0 {
		p.ExpiryInterval = time.Hour
	}
	if p.QuotaDelay == 0 {
		// ⚠️ **额度探测之间的间隔给 1 毫秒** —— 库里默认值是 1 秒,
		// 而「在飞的那一轮不被停机取消」意味着这个等待**不响应停机**
		// ⇒ 用例会被拖慢。1 毫秒足够让「探测之间确实隔了一下」成立,
		// 又不至于把用例拖成秒级。
		p.QuotaDelay = time.Millisecond
	}
	if p.Timeout == 0 {
		p.Timeout = 5 * time.Second
	}
	if p.Drain == 0 {
		p.Drain = 5 * time.Second
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	g, err := startWorkers(ctx, p, deps, logger)
	if err != nil {
		t.Fatalf("起后台 worker: %v", err)
	}
	t.Cleanup(g.Stop)
	return g
}

// ─── T49.1 ~ T49.11 ──────────────────────────────────────────────

// T49.1:续期 worker 把 need_refresh 的号续回池子。
//
// ⚠️ **走 startWorkers** —— 续期那一路必须真的跑起来(不是手工调 Sweep),
// 否则「续期 worker 不干活」那种变异抓不到。
func TestWorkerRefreshesNeedRefreshAccount(t *testing.T) {
	st := newWorkerStore(t)
	id := workerInsertAccount(t, st, pool.Account{
		Email:        "ops@example.invalid",
		Status:       pool.StatusNeedRefresh,
		AccessToken:  "placeholder-access-token",
		RefreshToken: "placeholder-refresh-token",
	})
	ref := &fakeRefresher{access: "new-access-token", refresh: "new-refresh-token"}
	// ⚠️ 额度那一路的探针返回「未知」⇒ 绝不改状态 ⇒ 断言只盯续期这一路。
	startTestWorkers(t, st, workerParams{}, workerDeps{
		store:     st,
		refresher: ref,
		prober:    &fakeProber{},
	}, nil)

	waitFor(t, 3*time.Second, "账号回到 fresh", func() bool {
		acc, err := st.GetAccount(context.Background(), id)
		return err == nil && acc.Status == pool.StatusFresh
	})
	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("读账号: %v", err)
	}
	if acc.AccessToken != "new-access-token" || acc.RefreshToken != "new-refresh-token" {
		t.Fatalf("库里不是新的那一份 token:access=%q refresh=%q", acc.AccessToken, acc.RefreshToken)
	}
	if ref.Calls() != 1 {
		t.Fatalf("续期器被调用的次数不对: %d", ref.Calls())
	}
}

// T49.2:额度 worker 把额度落库。
func TestWorkerWritesQuota(t *testing.T) {
	st := newWorkerStore(t)
	id := workerInsertAccount(t, st, pool.Account{
		Email:       "ops@example.invalid",
		Status:      pool.StatusFresh,
		AccessToken: "placeholder-access-token",
	})
	remaining := 3
	startTestWorkers(t, st, workerParams{}, workerDeps{
		store:     st,
		refresher: &fakeRefresher{access: "new-access-token", refresh: "new-refresh-token"},
		prober:    &fakeProber{remaining: &remaining},
	}, nil)

	waitFor(t, 3*time.Second, "额度落库", func() bool {
		acc, err := st.GetAccount(context.Background(), id)
		return err == nil && acc.ImageRemaining != nil && *acc.ImageRemaining == 3
	})
	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("读账号: %v", err)
	}
	if acc.QuotaCheckedAt.IsZero() {
		t.Fatal("quota_checked_at 是零值")
	}
}

// T49.3:额度用完 ⇒ 账号被下架。
func TestWorkerTakesAccountOfflineWhenQuotaExhausted(t *testing.T) {
	st := newWorkerStore(t)
	id := workerInsertAccount(t, st, pool.Account{
		Email:       "ops@example.invalid",
		Status:      pool.StatusFresh,
		AccessToken: "placeholder-access-token",
	})
	remaining := 0
	startTestWorkers(t, st, workerParams{}, workerDeps{
		store:     st,
		refresher: &fakeRefresher{access: "new-access-token", refresh: "new-refresh-token"},
		prober:    &fakeProber{remaining: &remaining},
	}, nil)

	waitFor(t, 3*time.Second, "账号被下架", func() bool {
		acc, err := st.GetAccount(context.Background(), id)
		return err == nil && acc.Status == pool.StatusQuotaExhausted
	})
	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("读账号: %v", err)
	}
	if acc.StatusUntil.IsZero() {
		t.Fatal("status_until 是零值")
	}
}

// T49.4:到期扫描把到期的号放回池子。
func TestWorkerRecoversExpiredAccount(t *testing.T) {
	st := newWorkerStore(t)
	id := workerInsertAccount(t, st, pool.Account{
		Email:       "ops@example.invalid",
		Status:      pool.StatusQuotaExhausted,
		AccessToken: "placeholder-access-token",
		// ⚠️ 必须**早于**到期扫描的候选筛选线(now - ExpiryGrace)。
		StatusUntil: time.Now().Add(-10 * time.Minute),
	})
	startTestWorkers(t, st, workerParams{}, workerDeps{
		store:     st,
		refresher: &fakeRefresher{access: "new-access-token", refresh: "new-refresh-token"},
		// ⚠️ 额度那一路的探针返回「未知」⇒ 不改状态,断言只盯到期扫描。
		prober: &fakeProber{},
	}, nil)

	waitFor(t, 3*time.Second, "账号回到 fresh", func() bool {
		acc, err := st.GetAccount(context.Background(), id)
		return err == nil && acc.Status == pool.StatusFresh
	})
}

// T49.5:停机后循环真的停了。
//
// ⚠️ **断言有上界** —— 变异把循环卡死时,这里红成「没在 2 秒内停」,
// 而不是把测试进程挂死。
func TestWorkerLoopStopsAfterCancel(t *testing.T) {
	var count atomic.Int64
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runWorker(ctx, 20*time.Millisecond, time.Second, func(context.Context) (int, error) {
			count.Add(1)
			return 0, nil
		}, nil)
	}()

	waitFor(t, 2*time.Second, "循环跑起来", func() bool { return count.Load() >= 1 })
	cancel()

	// 循环要在 2 秒内返回。
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("停机后循环没在 2 秒内返回")
	}

	// 返回之后**不许再 sweep** —— 计数不许再涨。
	before := count.Load()
	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		if count.Load() != before {
			t.Fatalf("停机后还在 sweep:计数从 %d 涨到 %d", before, count.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// T49.6:在飞的那一轮不被停机取消。
//
// ⚠️ **钉住的是「操作 ctx 与停止信号分开」** —— sweep 看到的 ctx 必须
// 在停机之后仍然是「活」的(Err() == nil)。
func TestWorkerInFlightRoundIsNotCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	release := make(chan struct{})
	started := make(chan struct{})
	var once sync.Once
	opErr := make(chan error, 1)
	go func() {
		runWorker(ctx, time.Hour, time.Second, func(opCtx context.Context) (int, error) {
			once.Do(func() { close(started) })
			<-release
			opErr <- opCtx.Err()
			return 0, nil
		}, nil)
	}()

	waitDone(t, 2*time.Second, "第一轮跑起来", started)
	cancel()
	close(release)

	select {
	case err := <-opErr:
		if err != nil {
			t.Fatalf("在飞的那一轮被停机取消了: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("在飞的那一轮没在 2 秒内返回")
	}
	// ⚠️ **这里不断言「循环退出」** —— 那是 T49.5 的活。
	// 混在一起会让「循环不响应停机」那种变异把两条用例一起点红。
}

// T49.7:依赖缺失 ⇒ fail-fast。
func TestStartWorkersFailsFastOnMissingDeps(t *testing.T) {
	st := newWorkerStore(t)
	ok := workerDeps{
		store:     st,
		refresher: &fakeRefresher{access: "new-access-token", refresh: "new-refresh-token"},
		prober:    &fakeProber{},
	}
	cases := []struct {
		name string
		deps workerDeps
	}{
		{"没有账号库", workerDeps{refresher: ok.refresher, prober: ok.prober}},
		{"没有续期器", workerDeps{store: ok.store, prober: ok.prober}},
		{"没有额度查询器", workerDeps{store: ok.store, refresher: ok.refresher}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, err := startWorkers(context.Background(), workerParams{}, tc.deps, log.New(io.Discard, "", 0))
			if err == nil {
				t.Fatal("缺依赖却启动成功了")
			}
			if g != nil {
				t.Fatal("缺依赖却返回了 worker 组")
			}
		})
	}
}

// T49.8:参数全 0 ⇒ 不 panic。
//
// ⚠️ **间隔为 0 会让 time.NewTicker panic** ⇒ normalize 必须兜住。
func TestStartWorkersToleratesZeroParams(t *testing.T) {
	st := newWorkerStore(t)
	g, err := startWorkers(context.Background(), workerParams{}, workerDeps{
		store:     st,
		refresher: &fakeRefresher{access: "new-access-token", refresh: "new-refresh-token"},
		prober:    &fakeProber{},
	}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("零参数起 worker 失败: %v", err)
	}
	if g == nil {
		t.Fatal("零参数起 worker 返回了 nil 组")
	}
	g.Stop()
}

// T49.9:日志里没有上游原文。
//
// ⚠️ **直接调三个具名 report 函数** —— 它们是日志那一路的可测缝。
// ⚠️ 断言是**逐字节**查:日志里不许出现秘密串,但要有分类短名。
func TestWorkerLogsCarryNoUpstreamText(t *testing.T) {
	const secret = "secret-token-abc"
	var buf bytes.Buffer
	logger := log.New(&buf, "", 0)

	// ① 整轮出错 ⇒ 只该有分类短名。
	upstreamErr := errors.New("upstream secret: " + secret)
	refreshReport(logger)(pool.RefreshSweepReport{}, upstreamErr)
	if strings.Contains(buf.String(), secret) {
		t.Fatalf("续期日志里有上游原文: %q", buf.String())
	}
	if !strings.Contains(buf.String(), "transient") {
		t.Fatalf("续期日志里没有失败分类: %q", buf.String())
	}
	buf.Reset()
	quotaReport(logger)(pool.QuotaSweepReport{}, upstreamErr)
	if strings.Contains(buf.String(), secret) {
		t.Fatalf("额度日志里有上游原文: %q", buf.String())
	}
	if !strings.Contains(buf.String(), "transient") {
		t.Fatalf("额度日志里没有失败分类: %q", buf.String())
	}
	buf.Reset()
	expiryReport(logger)(pool.ExpirySweepReport{}, upstreamErr)
	if strings.Contains(buf.String(), secret) {
		t.Fatalf("到期日志里有上游原文: %q", buf.String())
	}
	if !strings.Contains(buf.String(), "transient") {
		t.Fatalf("到期日志里没有失败分类: %q", buf.String())
	}

	// ② 报告的失败明细里带秘密串 ⇒ 日志里同样不许有。
	buf.Reset()
	refreshReport(logger)(pool.RefreshSweepReport{
		Failures: []pool.RefreshFailure{{ID: 1, Reason: "upstream secret: " + secret}},
		Deaths:   []pool.RefreshFailure{{ID: 2, Reason: "upstream secret: " + secret}},
	}, nil)
	if strings.Contains(buf.String(), secret) {
		t.Fatalf("续期日志里有失败明细原文: %q", buf.String())
	}
	buf.Reset()
	quotaReport(logger)(pool.QuotaSweepReport{
		Failures: []pool.QuotaFailure{{ID: 1, Reason: "upstream secret: " + secret}},
	}, nil)
	if strings.Contains(buf.String(), secret) {
		t.Fatalf("额度日志里有失败明细原文: %q", buf.String())
	}
	buf.Reset()
	expiryReport(logger)(pool.ExpirySweepReport{
		Failures: []pool.ExpiryFailure{{ID: 1, Reason: "upstream secret: " + secret}},
	}, nil)
	if strings.Contains(buf.String(), secret) {
		t.Fatalf("到期日志里有失败明细原文: %q", buf.String())
	}
}

// T49.10:循环按间隔跑。
//
// ⚠️ **ticker 不会提前** ⇒ 「跑到第 N 次经过的时间 >= (N-1) × interval」
// 是确定的下界 ⇒ 间隔被写死成毫秒级时这条断言必红。
func TestWorkerLoopRunsOnInterval(t *testing.T) {
	const interval = 50 * time.Millisecond
	var mu sync.Mutex
	var stamps []time.Time
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runWorker(ctx, interval, time.Second, func(context.Context) (int, error) {
			mu.Lock()
			stamps = append(stamps, time.Now())
			mu.Unlock()
			return 0, nil
		}, nil)
	}()

	waitFor(t, 3*time.Second, "跑到第 3 次", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(stamps) >= 3
	})
	mu.Lock()
	elapsed := stamps[2].Sub(stamps[0])
	mu.Unlock()

	// ⚠️ 留 1 毫秒的容差:定时器的触发时刻可能比名义值早一丁点。
	if elapsed+time.Millisecond < 2*interval {
		t.Fatalf("循环跑得太快:第 1 次到第 3 次只过了 %v(至少要 %v)", elapsed, 2*interval)
	}
	cancel()
	// ⚠️ **这里不断言「循环退出」** —— 那是 T49.5 的活。
	// 混在一起会让「循环不响应停机」那种变异把两条用例一起点红。
}

// T49.11:批量上限真的生效。
//
// ⚠️ **三个 need_refresh 的号 + 一轮最多续 2 个** ⇒ 一轮之后第三个还是
// need_refresh(续期循环的周期给一小时 ⇒ 只跑这一轮)。
//
// ⚠️ **断言有两层** ——
// ① **第一轮巡检报告的候选数 == 2**:这钉的是「批量上限真的传给了库」
// (库里的 ListByStatus 带 limit);后面几轮轮了多少个都不影响这一条。
// ② **状态:2 个 fresh + 1 个 need_refresh**:这钉的是「第三个号没被续回」。
//
// ⚠️ **第三个号的续期一律失败**(假续期器对它返回错误)——
// 系统级失败**不改状态** ⇒ 哪怕循环跑了很多轮,第三个号也还是 need_refresh
// ⇒ 这条断言对「循环跑得快」那种变异不敏感(只该由「批量上限被写死」点红)。
func TestWorkerRespectsRefreshBatchLimit(t *testing.T) {
	st := newWorkerStore(t)
	var ids []int64
	for i := 0; i < 3; i++ {
		// ⚠️ **邮箱必须各不相同** —— 邮箱是唯一键。
		id := workerInsertAccount(t, st, pool.Account{
			Email:        "ops" + string(rune('1'+i)) + "@example.invalid",
			Status:       pool.StatusNeedRefresh,
			AccessToken:  "placeholder-access-token",
			RefreshToken: "placeholder-refresh-token",
		})
		ids = append(ids, id)
	}
	buf := &workerLogBuffer{}
	startTestWorkers(t, st, workerParams{RefreshBatch: 2}, workerDeps{
		store: st,
		refresher: &fakeRefresher{
			access:  "new-access-token",
			refresh: "new-refresh-token",
			// ⚠️ 第三个号续期一律失败 ⇒ 它永远停在 need_refresh。
			failIDs: map[int64]bool{ids[2]: true},
		},
		prober: &fakeProber{},
	}, log.New(buf, "", 0))

	// ① 第一轮巡检报告的候选数必须是 2(批量上限传给了库)。
	waitFor(t, 3*time.Second, "第一轮续期巡检报告", func() bool {
		_, ok := firstRefreshCandidates(buf.String())
		return ok
	})
	candidates, _ := firstRefreshCandidates(buf.String())
	if candidates != 2 {
		t.Fatalf("一轮的候选数不对: %d(要 2)", candidates)
	}

	// ② 状态:2 个 fresh + 1 个 need_refresh。
	waitFor(t, 3*time.Second, "两个号被续回", func() bool {
		return countByStatus(t, st, pool.StatusFresh) == 2
	})
	if got := countByStatus(t, st, pool.StatusFresh); got != 2 {
		t.Fatalf("续回的号数不对: %d(要 2)", got)
	}
	if got := countByStatus(t, st, pool.StatusNeedRefresh); got != 1 {
		t.Fatalf("剩下的 need_refresh 号数不对: %d(要 1)", got)
	}
}

// firstRefreshCandidates 从日志里抠出**第一条**续期巡检报告的候选数。
//
// ⚠️ 只看第一条 —— 后面几轮的候选数与「这一轮的批量上限」无关。
func firstRefreshCandidates(logText string) (int, bool) {
	const marker = "续期巡检: 候选 "
	i := strings.Index(logText, marker)
	if i < 0 {
		return 0, false
	}
	rest := logText[i+len(marker):]
	j := strings.IndexByte(rest, ' ')
	if j < 0 {
		return 0, false
	}
	n, err := strconv.Atoi(rest[:j])
	if err != nil {
		return 0, false
	}
	return n, true
}
