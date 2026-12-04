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
// ⚠️ **下界从「worker 启动时刻」起算** —— ticker 是在 runWorker **内部**创建的
// (`time.NewTicker(interval)`)⇒ ticker 的创建时刻**晚于**启动时刻
// ⇒ 第 N 次 tick 不早于 `start + N×interval`
// ⇒ 第 3 次 sweep 回调(= stamps[2])不早于 `start + 2×interval`
// ⇒ **这条下界与调度延迟无关**(负载再高也只是**更晚**,不会更早)。
//
// ⚠️ **为什么不能量「相邻两次回调之差」** ——
// stamps[2] − stamps[0] = 2×interval + d2 − d0,
// 其中 d0 =「goroutine 起步到第 1 次 sweep」的延迟、d2 = 后一次的延迟
// ⇒ **d0 > d2 时这个差值就短于 2×interval** ⇒ 负载一高就**假红**
// (X-13 评审撞到过一次)。
//
// ⚠️ **容差只留 1 毫秒** —— 放大容差等于把断言改成恒真(**没有牙**)。
func TestWorkerLoopRunsOnInterval(t *testing.T) {
	const interval = 50 * time.Millisecond
	var mu sync.Mutex
	var stamps []time.Time
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	// ⚠️ **start 在起 goroutine 之前取** —— 它是下界的起点
	// (晚于它的时刻才可能建出 ticker ⇒ ticker 的创建时刻也晚于它)。
	start := time.Now()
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
	// ⚠️ stamps[0] 留着:它钉的是「第 1 次 sweep **立刻**发生」
	// (循环体是「先 sweep、再等 tick」⇒ 第 1 次回调不该等上一个完整的 interval)。
	firstDelay := stamps[0].Sub(start)
	elapsed := stamps[2].Sub(start)
	mu.Unlock()

	// ⚠️ **真下界**:从启动时刻到第 3 次回调,至少过了 2×interval。
	// ⚠️ 留 1 毫秒的容差:**ticker 不会提前**(这正是下界成立的前提)
	// ⇒ 这 1 毫秒只是给**测量与取整误差**留的余量(不是给「提前触发」留的)。
	// ⚠️ **不许放大它** —— 放大容差等于把断言改成恒真(没有牙)。
	if elapsed+time.Millisecond < 2*interval {
		t.Fatalf("循环跑得太快:启动到第 3 次只过了 %v(至少要 %v)", elapsed, 2*interval)
	}
	// ⚠️ **第 1 次 sweep 立刻发生** —— 若循环体被挪到 tick 之后,
	// 这一条就会等到 ≥ 一整个 interval 才发生 ⇒ 这里红。
	// ⚠️ **红了有两种成因** —— ① 代码把 sweep 挪到了 tick 之后(真 bug);
	// ② 代码没改,是**进程被调度冻结 / 机器负载过重** ⇒ 失败信息里要说清是哪一种,
	//   否则读的人会以为代码坏了。
	if firstDelay >= interval {
		t.Fatalf("第 1 次 sweep 来得太晚:启动后过了 %v(不该 ≥ %v;若代码没改,多半是进程被调度冻结或机器负载过重)", firstDelay, interval)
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
// ① **第一轮巡检报告的认领数 == 2**:这钉的是「批量上限真的传给了库」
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

	// ① 第一轮巡检报告的认领数必须是 2(批量上限传给了库)。
	waitFor(t, 3*time.Second, "第一轮续期巡检报告", func() bool {
		_, ok := firstRefreshCandidates(buf.String())
		return ok
	})
	candidates, _ := firstRefreshCandidates(buf.String())
	if candidates != 2 {
		t.Fatalf("一轮的认领数不对: %d(要 2)", candidates)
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

// firstRefreshCandidates 从日志里抠出**第一条**续期巡检报告的认领数。
//
// ⚠️ 只看第一条 —— 后面几轮的认领数与「这一轮的批量上限」无关。
//
// ⚠️ **标记是「认领」不是「候选」** —— M676 把巡检日志的口径从「候选」改成「认领」
// (报告字段 Candidates 的语义已是「真正认领到的条数」)⇒ 这里跟着改。
func firstRefreshCandidates(logText string) (int, bool) {
	const marker = "续期巡检: 认领 "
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

// ─── T49.12 —— 接线 ───────────────────────────────────────────────

// wireRefresher 是接线用例用的假续期器 —— **数轮次 + 可选「卡住」**。
//
// ⚠️ **卡住**是为了造出「在飞的那一轮」——
// 停机时的 cancel **不会**打断在飞的那一轮(worker.go 的核心不变量)
// ⇒ 用例能确定性地观察到「worker 还没停 ⇒ 库还没关」。
//
// ⚠️ **一律返回失败** —— 系统级失败**不改状态**(号仍是 need_refresh)
// ⇒ 下一轮还会再来 ⇒ 「轮次计数在涨」这件事才成立。
type wireRefresher struct {
	mu sync.Mutex
	// calls 是被调用的次数(轮次计数)。
	calls int
	// block 为真时,后面的轮次会卡住。
	block bool
	// blocked 是「卡住过的轮次」数。
	blocked int
	// release 放行卡住的轮次。
	release chan struct{}
	// once 保证 release 只关一次。
	once sync.Once
}

// RefreshTokens 实现 pool.TokenRefresher。
func (r *wireRefresher) RefreshTokens(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
	r.mu.Lock()
	r.calls++
	block := r.block
	if block {
		r.blocked++
	}
	r.mu.Unlock()
	if block {
		// ⚠️ **不等 ctx** —— 这一轮就是「在飞的那一轮」:
		// 停机的 cancel 不该打断它 ⇒ 卡住本身就是要观察的现象。
		<-r.release
	}
	// ⚠️ **一律失败** —— 状态不变(号仍是 need_refresh)⇒ 下一轮还会再来。
	return pool.RefreshOutcome{}, errors.New("占位续期失败")
}

// Calls 返回轮次计数。
func (r *wireRefresher) Calls() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

// Blocked 返回「卡住过的轮次」数。
func (r *wireRefresher) Blocked() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.blocked
}

// SetBlock 让后面的轮次卡住。
func (r *wireRefresher) SetBlock(v bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.block = v
}

// Release 放行卡住的轮次(可重复调用)。
func (r *wireRefresher) Release() {
	r.once.Do(func() { close(r.release) })
}

// wireCapture 记下接线点拿到的账号库。
//
// ⚠️ **带锁** —— 它是在网关那个 goroutine 里写的,测试线程同时在读。
type wireCapture struct {
	mu    sync.Mutex
	store pool.Store
}

// set 记下拿到的库。
func (c *wireCapture) set(s pool.Store) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.store = s
}

// get 取回记下的库。
func (c *wireCapture) get() pool.Store {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.store
}

// storeClosed 探这个库是不是已经关了。
//
// ⚠️ **只认「closed」那一种错** —— 关了的库一查就报 "sql: database is closed";
// 别的错(锁超时之类)说明不了什么 ⇒ 宁可说「没关」。
func storeClosed(st pool.Store) bool {
	if st == nil {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := st.ListAccounts(ctx)
	return err != nil && strings.Contains(err.Error(), "closed")
}

// seedNeedRefreshAccount 往账号库里放一个 need_refresh 的号。
//
// ⚠️ **必须在起网关之前放** —— 网关用自己的连接开同一个库文件,
// 放进去之后续期那一路才有候选 ⇒ 「轮次计数在涨」才看得出来。
func seedNeedRefreshAccount(t *testing.T, path string) {
	t.Helper()
	dsn, err := dsnWithPath(poolsqlite.DefaultDSN, path)
	if err != nil {
		t.Fatalf("拼账号库 DSN: %v", err)
	}
	st, err := poolsqlite.Open(dsn)
	if err != nil {
		t.Fatalf("打开账号库: %v", err)
	}
	defer func() { _ = st.Close() }()
	_, err = st.InsertAccount(context.Background(), pool.Account{
		Email:        "ops@example.invalid",
		Status:       pool.StatusNeedRefresh,
		AccessToken:  "placeholder-access-token",
		RefreshToken: "placeholder-refresh-token",
		DeviceID:     "placeholder-device-seed",
	})
	if err != nil {
		t.Fatalf("插入账号: %v", err)
	}
}

// T49.12:接线 —— buildServer 交出账号库、serve 起 worker、停机先停 worker 再关库。
//
// ⚠️ **三段断言** ——
// ① buildServer 交出的 pool.Store **非 nil**,且往它写的账号
// **用另一个连接读得到**(⇒ 它是网关真在用的那个库,不是另开的第二个);
// ② 把 workerDepsFactory 换成假的(记下它拿到的库)再起 runServe
// ⇒ 假的**拿到非 nil 的库**、且**轮次计数在涨**(worker 真在跑);
// ③ 停机之后**轮次计数不再涨**(worker 停了)、**库才关**
// (在飞的那一轮还在的时候库必须还开着 ⇒ 停了 worker 才关库)。
func TestGatewayWiresBackgroundWorkers(t *testing.T) {
	// ① buildServer 交出账号库。
	t.Run("buildServer 交出账号库", func(t *testing.T) {
		ts := newTestStores(t)
		o := testOptions(ts)

		parts, err := buildServer(o, log.New(io.Discard, "", 0))
		if err != nil {
			t.Fatalf("装配网关: %v", err)
		}
		defer parts.Close()
		store := parts.Pool
		if store == nil {
			t.Fatal("buildServer 没有交出账号库")
		}

		const email = "ops@example.invalid"
		id, err := store.InsertAccount(context.Background(), pool.Account{
			Email:        email,
			Status:       pool.StatusNeedRefresh,
			AccessToken:  "placeholder-access-token",
			RefreshToken: "placeholder-refresh-token",
			DeviceID:     "placeholder-device-1",
		})
		if err != nil {
			t.Fatalf("往交出来的库里插账号: %v", err)
		}

		// ⚠️ **另一个连接** —— 读得到 ⇒ 它就是网关真在用的那个库文件。
		dsn, err := dsnWithPath(poolsqlite.DefaultDSN, ts.accounts)
		if err != nil {
			t.Fatalf("拼账号库 DSN: %v", err)
		}
		other, err := poolsqlite.Open(dsn)
		if err != nil {
			t.Fatalf("另开一个连接: %v", err)
		}
		defer func() { _ = other.Close() }()
		acc, err := other.GetAccountByEmail(context.Background(), email)
		if err != nil {
			t.Fatalf("用另一个连接读账号: %v", err)
		}
		if acc.ID != id {
			t.Fatalf("另一个连接读到的账号 id = %d,想要 %d", acc.ID, id)
		}
	})

	// ② + ③ serve 起 worker、停机先停 worker 再关库。
	t.Run("serve 起 worker 且停机先停 worker 再关库", func(t *testing.T) {
		ts := newTestStores(t)
		seedNeedRefreshAccount(t, ts.accounts)

		o := testOptions(ts)
		o.requireToken = false
		// ⚠️ **端口 0** —— 让系统挑一个空闲端口,免得撞上别的进程。
		o.addr = "127.0.0.1:0"
		// ⚠️ **周期给得很短** ⇒ 几轮就够断言「轮次计数在涨」。
		o.refreshInterval = 20 * time.Millisecond
		o.quotaInterval = 20 * time.Millisecond
		o.expiryInterval = 20 * time.Millisecond
		o.quotaDelay = time.Millisecond
		// ⚠️ **超时给得很大** ⇒ 「在飞的那一轮」不会自己超时结束(它等用例放行)。
		o.workerTimeout = 60 * time.Second
		// ⚠️ **drain 给得够大** ⇒ 停机时会等那一轮跑完(而不是把它截断)。
		o.workerDrain = 30 * time.Second

		ref := &wireRefresher{release: make(chan struct{})}
		// ⚠️ **用例失败也要放行** —— 否则那一轮永远卡着,worker 永远收不了尾。
		t.Cleanup(ref.Release)
		capture := &wireCapture{}
		old := workerDepsFactory
		workerDepsFactory = func(store pool.Store) workerDeps {
			capture.set(store)
			return workerDeps{
				store:     store,
				refresher: ref,
				// ⚠️ **额度那一路一律失败** ⇒ 不写库、不改状态
				// (断言只盯续期这一路)。
				prober: &fakeProber{err: errors.New("占位额度探测失败")},
			}
		}
		t.Cleanup(func() { workerDepsFactory = old })

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var out syncBuffer
		done := make(chan error, 1)
		go func() { done <- runServe(ctx, o, io.Discard, &out) }()
		waitForAddr(t, &out)

		// ② 假的拿到了非 nil 的库。
		waitFor(t, 5*time.Second, "worker 拿到账号库", func() bool {
			return capture.get() != nil
		})

		// ② 轮次计数在涨 ⇒ worker 真在跑。
		waitFor(t, 5*time.Second, "轮次计数涨到 2", func() bool { return ref.Calls() >= 2 })

		// ③ 让下一轮卡住 ⇒ 造出「在飞的那一轮」。
		ref.SetBlock(true)
		waitFor(t, 5*time.Second, "有一轮卡住", func() bool { return ref.Blocked() >= 1 })

		// ③ 停机。
		cancel()

		// ⚠️ **在飞的那一轮还在的时候,库必须还开着** ——
		// 这就是「先停 worker、再关库」:库先关,那一轮就写到了一个关掉的库上。
		for i := 0; i < 20; i++ {
			if storeClosed(capture.get()) {
				t.Fatal("库在 worker 停之前就关了(停机必须先停 worker、再关库)")
			}
			time.Sleep(50 * time.Millisecond)
		}

		// 放行那一轮 ⇒ 它跑完 ⇒ worker 收尾 ⇒ 库才关。
		ref.Release()

		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("退出出错: %v;stderr: %s", err, out.String())
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("没在超时内退出;stderr: %s", out.String())
		}

		// ③ 轮次计数不再涨(worker 停了)。
		before := ref.Calls()
		deadline := time.Now().Add(300 * time.Millisecond)
		for time.Now().Before(deadline) {
			if ref.Calls() != before {
				t.Fatalf("停机后还在跑:轮次计数从 %d 涨到 %d", before, ref.Calls())
			}
			time.Sleep(10 * time.Millisecond)
		}

		// ③ 库最终关了(worker 停了之后才关的)。
		if !storeClosed(capture.get()) {
			t.Fatal("退出后账号库还开着")
		}
	})
}
