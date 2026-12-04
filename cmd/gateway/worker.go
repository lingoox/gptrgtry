// cmd/gateway/worker.go —— 网关进程的后台 worker(续期 / 额度巡检 / 租约回收)。
//
// ⚠️ **本文件只做「装配与生命周期」** ——
// `pool.RefreshWorker`(P3-13) / `pool.QuotaChecker`(P3-6) / `pool.ExpiryScanner`(P3-10)
// 三个库的**行为一个字都不许改**;本文件只决定「谁起它们、什么时候停、结果怎么记」。
//
// ⚠️ **为什么不用库的 `Run(ctx)`** ——
// `Run` 把「停止信号」与「操作 ctx」绑在同一个 ctx 上:
// 停机时 cancel ⇒ 正在飞的那一轮被取消 ⇒
// 续期那一路最坏的情况是:上游已经轮换了 refresh_token,而落库那一步被取消
// ⇒ 新 token 丢了 ⇒ 库里那份已经作废 ⇒ 下一轮 invalid_grant ⇒ 号被判死
// ⇒ **那个号要人工重新导入才回得来**(不可逆的损失)。
// ⇒ 所以本文件自己写循环:**停止看 ctx.Done(),操作跑在 context.WithoutCancel(ctx) 上**。
package main

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/authrefresh"
	"gptrgtry/internal/pool/errmap"
	"gptrgtry/internal/pool/imgquota"
)

// 本卡自己的两个默认值。
//
// ⚠️ **为什么放在 worker.go 而不是 main.go** ——
// 本卡(Task 1)不许碰 main.go,却要**单独编译得过** ⇒
// 这两个常量必须与用它们的代码放在一起。
// (后续 Task 若在 main.go 里再声明一遍,会撞「重复声明」⇒ 只许保留这一份。)
const (
	// defaultWorkerTimeout 是一轮巡检的最长时长。
	//
	// ⚠️ **10 分钟**:一轮额度巡检要跑「账号数 × -quota-delay」那么久
	// ⇒ 账号多的时候要调大,否则排在后面的账号一直轮不到
	// (每一轮都从同一处开始 ⇒ 尾巴上的号永远轮不到)。
	defaultWorkerTimeout = 10 * time.Minute
	// defaultWorkerDrain 是停机时最多等后台 worker 收尾多久。
	//
	// ⚠️ **30 秒**:一轮续期通常几秒就完了 ⇒ 够用。
	// ⚠️ 等不到 ⇒ 在飞的那一轮被截断 ⇒ 若是续期,新 token 可能丢
	// (那个号会被判死,要人工重新导入)。
	defaultWorkerDrain = 30 * time.Second
)

// workerParams 是三个 worker 的可调项。
//
// ⚠️ **零值是合法的** —— normalize 会把非正值换成库的默认值
// (间隔为 0 会让 time.NewTicker panic)。
type workerParams struct {
	// RefreshInterval 是续期循环的周期。
	RefreshInterval time.Duration
	// RefreshBatch 是一轮最多续期多少个账号。
	RefreshBatch int
	// QuotaInterval 是额度循环的周期,也是同一个账号两次巡检的最小间隔。
	QuotaInterval time.Duration
	// QuotaDelay 是一轮里两个额度探测之间的间隔。
	QuotaDelay time.Duration
	// ExpiryInterval 是到期扫描的周期。
	ExpiryInterval time.Duration
	// ExpiryBatch 是一轮最多恢复多少个账号。
	ExpiryBatch int
	// Timeout 是一轮巡检的最长时长。
	Timeout time.Duration
	// Drain 是停机时最多等 worker 收尾多久。
	Drain time.Duration
}

// normalize 把非正值换成库的默认值。
//
// ⚠️ **间隔为 0 ⇒ time.NewTicker panic** ⇒ 必须在进循环前兜住。
// ⚠️ **Timeout 也一样**:<= 0 会让每一轮都立刻超时。
func (p workerParams) normalize() workerParams {
	if p.RefreshInterval <= 0 {
		p.RefreshInterval = pool.DefaultRefreshInterval
	}
	if p.RefreshBatch <= 0 {
		p.RefreshBatch = pool.DefaultRefreshBatch
	}
	if p.QuotaInterval <= 0 {
		p.QuotaInterval = pool.DefaultQuotaInterval
	}
	if p.QuotaDelay <= 0 {
		p.QuotaDelay = pool.DefaultQuotaDelay
	}
	if p.ExpiryInterval <= 0 {
		p.ExpiryInterval = pool.DefaultExpiryInterval
	}
	if p.ExpiryBatch <= 0 {
		p.ExpiryBatch = pool.DefaultExpiryBatch
	}
	if p.Timeout <= 0 {
		p.Timeout = defaultWorkerTimeout
	}
	if p.Drain <= 0 {
		p.Drain = defaultWorkerDrain
	}
	return p
}

// workerDeps 是三个 worker 需要的依赖。
//
// ⚠️ **测试要替换它们** —— 生产走真上游(auth 域根 / imgapi 的默认根),
// 测试塞假实现,免得真去访问上游。
type workerDeps struct {
	// store 是账号池的存储层。
	//
	// ⚠️ **必须是网关自己开的那一个** —— 另开一个连接就是两个写者。
	store pool.Store
	// refresher 给账号续期;生产是 authrefresh,测试塞假的。
	refresher pool.TokenRefresher
	// prober 查生图额度;生产是 imgquota,测试塞假的。
	prober pool.QuotaProber
}

// defaultWorkerDeps 造生产用的依赖。
//
// ⚠️ **BaseURL 留空** ⇒ 用各包自己的默认根。
// 测试要指向 httptest 假服务器 ⇒ 那就自己造 workerDeps,别用这个。
func defaultWorkerDeps(store pool.Store) workerDeps {
	return workerDeps{
		store:     store,
		refresher: authrefresh.NewRefresher(),
		prober:    imgquota.NewProber(),
	}
}

// workerDepsFactory 是「造后台 worker 依赖」的接线点。
//
// ⚠️ **测试要替换它** —— 生产走真上游(auth 域根 / imgapi 的默认根),
// 测试塞假实现,免得真去访问上游。
// (与 main.go 里的 clientFactory 同一个套路。)
var workerDepsFactory = defaultWorkerDeps

// workerGroup 是三个后台 worker 的集合。
type workerGroup struct {
	// cancel 停掉三个循环。
	cancel context.CancelFunc
	// wg 等三个循环收尾。
	wg sync.WaitGroup
	// drain 是停机时最多等多久。
	drain time.Duration
	// logger 记巡检结果。
	logger *log.Logger
}

// Stop 停掉所有 worker 并等它们收尾。
//
// ⚠️ **顺序是「先 cancel 再等」** ——
// 只等不 cancel ⇒ 循环在等下一次 tick,永远等不到;
// 只关库不等 ⇒ 在飞的那一轮会写到一半的库上。
//
// ⚠️ **等是有上界的**(drain)—— 一轮巡检最长跑 worker-timeout,停机不能无限等。
// ⚠️ **等不到的后果**:在飞的那一轮被截断 ⇒ 若是续期那一路,
// 新 token 可能没落库 ⇒ 那个号会被判死(要人工重新导入)。
func (g *workerGroup) Stop() {
	if g == nil {
		return
	}
	g.cancel()
	done := make(chan struct{})
	go func() {
		g.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(g.drain):
		g.logger.Printf("后台 worker 没在 %s 内收尾,继续关库(在飞的那一轮可能被截断)", g.drain)
	}
}

// runWorker 跑一个周期任务,直到 ctx 结束。
//
// ⚠️ **操作 ctx 与停止信号是分开的** ——
// sweep 跑在 context.WithoutCancel(ctx) 上 ⇒ 停机时 cancel 不会打断在飞的那一轮。
// sweep 另有自己的超时(timeout)⇒ 上游挂死不会把这一轮永远吊住。
//
// ⚠️ **第一轮立刻跑**(不等一个 interval)——
// 上次进程崩掉时留下的 need_refresh 账号,起来就该续期。
func runWorker[T any](
	ctx context.Context,
	interval time.Duration,
	timeout time.Duration,
	sweep func(context.Context) (T, error),
	report func(T, error),
) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		opCtx, cancelOp := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		rep, err := sweep(opCtx)
		cancelOp()
		if report != nil {
			report(rep, err)
		}
		if ctx.Err() != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// startWorkers 起三个后台 worker。
//
// ⚠️ **起不来就报错** —— 依赖缺失 ⇒ 整个进程起不来(fail-fast):
// 悄悄不续期的网关比起不来的网关危险得多(运维会以为它在续期)。
func startWorkers(ctx context.Context, p workerParams, deps workerDeps, logger *log.Logger) (*workerGroup, error) {
	if deps.store == nil {
		return nil, errors.New("后台 worker 没有账号库")
	}
	if deps.refresher == nil {
		return nil, errors.New("后台 worker 没有续期器")
	}
	if deps.prober == nil {
		return nil, errors.New("后台 worker 没有额度查询器")
	}
	p = p.normalize()
	workerCtx, cancel := context.WithCancel(ctx)
	g := &workerGroup{cancel: cancel, drain: p.Drain, logger: logger}

	// ① 续期:401 之后的号靠它回池(P3-13)。
	//
	// ⚠️ **Interval 不传给库** —— 库的 Interval 只对它自己的 Run 有用,
	// 本卡自己跑循环 ⇒ 周期由 -refresh-interval 决定。
	refresh := pool.NewRefreshWorker(deps.store, deps.refresher, pool.RefreshWorkerOptions{
		Limit: p.RefreshBatch,
	})
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		runWorker(workerCtx, p.RefreshInterval, p.Timeout, refresh.Sweep, refreshReport(logger))
	}()

	// ② 额度巡检:额度状态自动更新(P3-6)。
	//
	// ⚠️ **Interval 要传给库** —— 库的 skip() 用它判断
	// 「这个号刚查过没有」(轮询频率不能太高这条约束的落点)。
	quota := pool.NewQuotaChecker(deps.store, deps.prober, pool.QuotaCheckerOptions{
		Interval:        p.QuotaInterval,
		PerAccountDelay: p.QuotaDelay,
	})
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		runWorker(workerCtx, p.QuotaInterval, p.Timeout, quota.Sweep, quotaReport(logger))
	}()

	// ③ 到期扫描:到期的号自动放回池子(P3-10)。
	expiry := pool.NewExpiryScanner(deps.store, pool.ExpiryScannerOptions{
		Limit: p.ExpiryBatch,
	})
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		runWorker(workerCtx, p.ExpiryInterval, p.Timeout, expiry.Sweep, expiryReport(logger))
	}()
	return g, nil
}

// refreshReport 是续期巡检结果的记录函数。
//
// ⚠️ **只记计数与失败分类,绝不记原文** —— 失败明细里的 Reason
// 是 `err.Error()` 原文(可能带 token / cookie / 邮箱)⇒ 一律不进日志。
//
// ⚠️ **口径是「认领」不是「候选」** —— 报告字段 `Candidates` 的语义
// 已从「候选数」变成「**真正认领到的**条数」(共享存储下候选可能被别的节点抢走)
// ⇒ 写「候选」会让看板把「我们动了几个号」误读成「有多少号可续」。
func refreshReport(logger *log.Logger) func(pool.RefreshSweepReport, error) {
	return func(rep pool.RefreshSweepReport, err error) {
		if err != nil {
			logger.Printf("续期巡检出错: %s", failureKind(err))
			return
		}
		logger.Printf("续期巡检: 认领 %d 续回 %d 判死 %d 跳过 %d 失败 %d",
			rep.Candidates, rep.Refreshed, rep.Dead, rep.Skipped, rep.Failed)
	}
}

// quotaReport 是额度巡检结果的记录函数。
//
// ⚠️ **同 refreshReport** —— 额度那一路的错误**没有脱敏层**
// (internal/pool/imgquota 原样存 err.Error())⇒ 更不能进日志。
func quotaReport(logger *log.Logger) func(pool.QuotaSweepReport, error) {
	return func(rep pool.QuotaSweepReport, err error) {
		if err != nil {
			logger.Printf("额度巡检出错: %s", failureKind(err))
			return
		}
		logger.Printf("额度巡检: 查了 %d 跳过 %d 失败 %d",
			rep.Checked, rep.Skipped, rep.Failed)
	}
}

// expiryReport 是到期扫描结果的记录函数。
//
// ⚠️ **同 refreshReport** —— 只记计数。
//
// ⚠️ **口径是「认领」不是「候选」** —— 同 refreshReport 的理由(M676)。
func expiryReport(logger *log.Logger) func(pool.ExpirySweepReport, error) {
	return func(rep pool.ExpirySweepReport, err error) {
		if err != nil {
			logger.Printf("到期扫描出错: %s", failureKind(err))
			return
		}
		logger.Printf("到期扫描: 认领 %d 恢复 %d 跳过 %d 失败 %d",
			rep.Candidates, rep.Recovered, rep.Skipped, rep.Failed)
	}
}

// failureKind 把一个错误归成池侧的失败分类(短名)。
//
// ⚠️ **只取分类,不取原文** —— 上游错误文本可能带 token/cookie/邮箱
// (internal/pool/imgquota 那一路没有脱敏层)
// ⇒ 日志里只留 "unauthorized" / "transient" 这种短名。
func failureKind(err error) string {
	if err == nil {
		return ""
	}
	// ⚠️ **errmap.From 对任何非 nil 的错都返回 ok=true** ——
	// 分不出来的(网络错 / 别的包的错)一律当 transient ⇒ 这里不用再兜一层。
	f, _ := errmap.From(err)
	return f.Kind.String()
}
