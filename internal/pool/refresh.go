package pool

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gptrgtry/internal/util"
)

const (
	// DefaultRefreshInterval 是续期工作者的默认周期。
	//
	// ⚠️ 1 分钟:need_refresh 的号在回池之前一直不可用,回得越快,损失越小。
	//
	// ⚠️ 而**续期本身是轮换操作**(旧的 refresh_token 立刻失效),
	// 所以周期再短也没有意义 —— 续期成功的号立刻回池,不会反复续。
	DefaultRefreshInterval = time.Minute

	// DefaultRefreshBatch 是一轮里最多续期多少个账号。
	//
	// ⚠️ 有界 ⇒ 一轮里进内存的候选数与账号总数无关。
	//
	// ⚠️ 它同时是**对上游的速率上限**(每分钟最多 DefaultRefreshBatch 次续期请求)。
	DefaultRefreshBatch = 20

	// RefreshMaintenanceTTL 是续期 worker 的**维护租约**时长。
	//
	// ⚠️ **1200 秒 = 上游 HTTP 超时(600 秒)× 2** ——
	//   上游超时见 internal/httpclient/bogdanfinn/tls_client.go 的 WithTimeoutSeconds(600);
	//   而 internal/auth.Refresh **不接 ctx** ⇒ 调用方**无法取消**它
	//   ⇒ 租约必须比**最坏调用**长 ⇒ 宁可慢，不可判死。
	// ⚠️ **为什么不能更短** —— 续期会**轮换 refresh_token**:
	//   租约一过期,第二个 worker 就能认领同一个号 ⇒ 两个 worker 同时续期
	//   ⇒ 后到的那个必然 invalid_grant ⇒ **把好号判死** ⇒ 不可逆。
	// ⚠️ **代价** —— worker 崩了 ⇒ 该号在 need_refresh 里**最多滞留 20 分钟** ⇒ **故意的取舍**。
	//
	// ⚠️ **这个 TTL 只覆盖「一次调用」** —— 一轮最多 DefaultRefreshBatch(20)个号,
	//   而每个号的上游续期最坏要 600 秒 ⇒ 20 × 600 ≫ 1200
	//   ⇒ **排在后面的那些号,它们的租约可能在还没轮到时就已过期**
	//   ⇒ 别的节点那时能认领它们 ⇒ 两个 worker 同时续一个号 ⇒ 后到的必然 invalid_grant。
	//   ⇒ **这是本轮评审的 Minor 1**:本轮**只补注释、不改行为、不改 TTL 取值**
	//   (改取值要连带改「轮换 ⇒ 判死」那条推理,不是本卡能拍的)。
	RefreshMaintenanceTTL = 1200 * time.Second
)

// RefreshOutcome 是一次续期的结果。
//
// ⚠️ 它是**纯数据**:不带上游原文,也不带任何凭据。
type RefreshOutcome struct {
	// AccessToken 是新的 access token(成功时才有)。
	AccessToken string
	// RefreshToken 是新的 refresh token(成功时才有)。
	//
	// ⚠️ **服务端会轮换 refresh_token** —— 旧的那一个**立刻失效**。
	// 调用方必须用它覆盖库里存的那份,否则下一轮续期必然拿到
	// 400 invalid_grant。
	RefreshToken string
	// Dead 表示「这个号的续期凭据已经废了」——
	// 只有这种情况才允许把号打成 dead。
	//
	// ⚠️ **网络错 / 5xx 不算 dead** —— 那是系统抖了一下;
	// 把好号打死是不可逆的损失(要人工复活才回得来)。
	Dead bool
	// Reason 是短标签(如 "refresh_token_invalidated"),**不是上游原文**。
	//
	// ⚠️ 上游原文可能带 token / cookie / 邮箱 ⇒ 一律不进这里。
	Reason string
}

// TokenRefresher 用 refresh_token 给一个账号换一组新 token。
//
// ⚠️ **实现方必须保证返回的 error 里不含 token / cookie / 邮箱** ——
// 调用方会把它写进巡检报告。
type TokenRefresher interface {
	// RefreshTokens 给这个账号续期。
	//
	// ⚠️ **err != nil 表示「系统级失败」**(网络错 / 解析错 / ctx 取消)——
	// 调用方**不许**因此把号打成 dead。
	//
	// ⚠️ **账号侧的终态**(refresh_token 被作废 / 账号被停用)
	// 要用 (outcome.Dead = true, err = nil) 表达。
	RefreshTokens(ctx context.Context, acc Account) (RefreshOutcome, error)
}

// RefreshFailure 是一次失败的续期。
type RefreshFailure struct {
	// ID 是账号 id(不是邮箱 —— 邮箱是凭据,一律不进报告)。
	ID int64
	// Reason 是失败的短描述。
	//
	// ⚠️ **写入前一律过 util.RedactText** —— 报告是**产品产物**
	// (会进可观测链路)⇒ 将来任一存储层把凭据写进错误文本,
	// 报告就会泄凭据 ⇒ 扫描器侧自己也要抹一道。
	//
	// ⚠️ **判死时这里存的是具体错误码**(如 "refresh_token_invalidated"),
	// 那是**我们自己写的短标签**,不是上游文本 ⇒ 不含凭据。
	Reason string
}

// RefreshSweepReport 是一轮续期的结果。
type RefreshSweepReport struct {
	// Candidates 是**真正认领到**的账号数(不是候选列表的长度)。
	//
	// ⚠️ **语义变了** —— 共享存储(多节点)下,候选可能被别的节点先认领走
	//   ⇒ 候选数 ≠ 实际动手数 ⇒ 这个字段现在报的是**我们真的动了几个号**。
	Candidates int
	// Refreshed 是续期成功、重新回到池子里的账号数。
	Refreshed int
	// Dead 是续期失败被判死、退池的账号数。
	Dead int
	// Skipped 是「状态已经不是 need_refresh」的账号数
	// (别的 worker 刚处理过 / 人工动过),
	// **以及「维护租约已被别人接管」的账号数**。
	//
	// ⚠️ **租约被抢走归入 Skipped,不算 Failed** ——
	//   那是**正常的并发现象**(别的节点正在处理同一个号),不是系统故障
	//   ⇒ 不该污染失败计数与失败明细。
	Skipped int
	// Failed 是**系统级失败**的账号数(网络错 / 落库失败)——
	// 这类账号**状态不变**,下一轮还会再来。
	Failed int
	// Failures 是系统级失败的明细。
	Failures []RefreshFailure
	// Deaths 是被判死的明细(带具体错误码)。
	Deaths []RefreshFailure
}

// RefreshWorker 是后台续期工作者:把 need_refresh 的账号续期回来。
//
// ⚠️ 它**只做这一件事** —— 「401 之后的号怎么回来」。
// 401 是怎么落成 need_refresh 的,是 P3-8 的事(见 internal/pool/errmap)。
//
// ⚠️ **它绝不重新登录** —— 二次登录会吊销该账号其它会话的 token
// (规格 §4.7,已实测)⇒ 只能走 refresh_token 续期。
type RefreshWorker struct {
	store     Store
	refresher TokenRefresher
	now       func() time.Time
	limit     int
	interval  time.Duration
}

// RefreshWorkerOptions 是工作者的可调项;零值即可用。
type RefreshWorkerOptions struct {
	// Now 是时钟;nil = time.Now。
	Now func() time.Time
	// Limit 是一轮里最多续期多少个账号;<= 0 ⇒ DefaultRefreshBatch(20)。
	Limit int
	// Interval 是 Run 的周期;<= 0 ⇒ DefaultRefreshInterval(1 分钟)。
	Interval time.Duration
}

// NewRefreshWorker 构造续期工作者。
func NewRefreshWorker(store Store, refresher TokenRefresher, opts RefreshWorkerOptions) *RefreshWorker {
	limit := opts.Limit
	if limit <= 0 {
		limit = DefaultRefreshBatch
	}
	interval := opts.Interval
	if interval <= 0 {
		interval = DefaultRefreshInterval
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &RefreshWorker{
		store:     store,
		refresher: refresher,
		now:       now,
		limit:     limit,
		interval:  interval,
	}
}

// refreshOutcome 是一个账号这一轮的处置结果(内部用,不是对外的报告)。
type refreshOutcome struct {
	// skipped 表示「事务里重读时状态已经不是 need_refresh」⇒ 什么都没动。
	skipped bool
	// dead 表示这个号被判死退池。
	dead bool
	// reason 是判死的具体错误码(短标签)。
	reason string
}

// Sweep 续期一轮。
//
// ⚠️ **一个账号失败不会中断整轮** —— 一个坏号不该毁掉整轮续期。
//
// ⚠️ **先认领、后动手** —— 一轮开头先**认领**一批 need_refresh 的号
// (盖上带 TTL 的维护租约),再逐个动手 ⇒ 别的节点碰不到我们正在动的号。
// ⇒ 认领**不动 status** ⇒ need_refresh 的号还在原地,下一轮还能被认领。
//
// ⚠️ **ctx 取消 ⇒ 本批还没处理的 claim 全部归还** —— 一次认领 ⇒ **恰好一次**收尾。
//
//	(直接 return 会让那些租约挂到 TTL 才释放 ⇒ 号滞留 20 分钟。)
func (w *RefreshWorker) Sweep(ctx context.Context) (RefreshSweepReport, error) {
	var rep RefreshSweepReport
	if w.store == nil {
		return rep, errors.New("续期工作者没有存储层")
	}
	if w.refresher == nil {
		return rep, errors.New("续期工作者没有续期器")
	}
	claims, err := w.store.ClaimForMaintenance(ctx, []Status{StatusNeedRefresh}, w.limit, RefreshMaintenanceTTL)
	if err != nil {
		return rep, err
	}
	// ⚠️ **Candidates = 真正认领到的条数** —— 候选被别的节点抢走的那些不在里面。
	rep.Candidates = len(claims)
	for i, claim := range claims {
		if err := ctx.Err(); err != nil {
			// ⚠️ **本批还没处理的 claim 全部归还** —— 一次认领 ⇒ **恰好一次**收尾。
			//   直接 return(旧实现)⇒ 这些租约既不归还、也不被 SetStatusGuarded 消费
			//   ⇒ 号在 need_refresh 里**滞留到 TTL(20 分钟)**才释放
			//   ⇒ 网关每次重启都会命中(cmd/gateway 用 ctx 取消 worker)。
			//
			// ⚠️ **归还要用不被取消的 ctx** —— 用已取消的 ctx 归还 ⇒ ReleaseMaintenance
			//   自己就立刻失败 ⇒ **归还等于没做** ⇒ 正是要修的那个洞。
			fails := w.releaseClaims(context.WithoutCancel(ctx), claims[i:])
			rep.Failed += len(fails)
			rep.Failures = append(rep.Failures, fails...)
			return rep, err
		}
		outcome, err := w.refreshOne(ctx, claim)
		if err != nil {
			rep.Failed++
			// ⚠️ **写入前过 util.RedactText** —— 报告是产品产物,不许带凭据。
			rep.Failures = append(rep.Failures, RefreshFailure{ID: claim.Account.ID, Reason: util.RedactText(err.Error())})
			continue
		}
		switch {
		case outcome.skipped:
			rep.Skipped++
		case outcome.dead:
			rep.Dead++
			// ⚠️ **写入前过 util.RedactText** —— 判死理由**通常**是我们自己写的短标签
			// (如 "refresh_token_invalidated"),但它也可能由上游的错误码拼成
			// ⇒ 口径统一:报告里的每一段文本都过这一道。
			rep.Deaths = append(rep.Deaths, RefreshFailure{ID: claim.Account.ID, Reason: util.RedactText(outcome.reason)})
		default:
			rep.Refreshed++
		}
	}
	return rep, nil
}

// RefreshOne 续期一个指定的账号,返回「它现在能不能取号」。
//
// ⚠️ 返回值看的是**这个号现在的状态**(`fresh` ⇒ 能取号 ⇒ true):
//   - 续期成功 ⇒ fresh ⇒ true;
//   - 被判死 ⇒ dead ⇒ false;
//   - 它已经不是 need_refresh(别人刚处理过 / 本来就不是)⇒ **什么都没做**,
//     返回值按它现在的状态算(fresh ⇒ true,dead ⇒ false)。
//
// ⚠️ 点名了一个不是 need_refresh 的号**不算错误** —— 工作者只是什么都不做,
// 返回该号当前的状态。这与 Sweep 的语义一致。
//
// ⚠️ 判死时返回 false —— 账号退池了,不在池子里。
//
// ⚠️ **内部走的是同一套「认领 → 落状态 → 收尾」** —— 不许复制第二份逻辑。
//
//	**只有当前状态就是 need_refresh 时才认领**(ClaimForMaintenanceIDs,按 id)
//	⇒ 点名一个不是 need_refresh 的号 ⇒ **不认领、不调上游** ⇒ 什么都不做
//	⇒ 返回值按它现在的状态算(与今天一致)。
//
// ⚠️ **为什么认领面要收窄** —— 维护认领的守卫挡的是「不是 fresh、不是 in_use」,
//
//	而**不是 need_refresh 的号**(dead / cooldown / 手动禁用)照样会被领到
//	⇒ 领了再归还 ⇒ **在途请求的号会被毁**(归还清空租约两列
//	⇒ 号停在 in_use + lease_expires_at IS NULL ⇒ 回收路径永远收不回来
//	⇒ **号永久退出池子**)⇒ 所以**认领之前先看状态**。
func (w *RefreshWorker) RefreshOne(ctx context.Context, id int64) (bool, error) {
	if w.store == nil {
		return false, errors.New("续期工作者没有存储层")
	}
	if w.refresher == nil {
		return false, errors.New("续期工作者没有续期器")
	}
	// ⚠️ 先读一次 —— 账号不存在时**要报错**(不是静默跳过)。
	acc, err := w.store.GetAccount(ctx, id)
	if err != nil {
		return false, err
	}
	// ⚠️ **只有当前状态就是 need_refresh 才认领** ——
	//   认领面过宽(只挡 fresh)⇒ 一个 dead / cooldown / **in_use** 的号也会被认领
	//   ⇒ 认到了再归还 ⇒ **在途请求的号被毁**(归还会把租约两列清空
	//   ⇒ 号停在 in_use + lease_expires_at IS NULL ⇒ 回收路径永远收不回来
	//   ⇒ **号永久退出池子**)。
	//
	// ⇒ **状态不是 need_refresh ⇒ 不认领、不调上游**,
	//   直接按它现在的状态算返回值(与今天一致)。
	if acc.Status != StatusNeedRefresh {
		return acc.Status == StatusFresh, nil
	}
	claims, err := w.store.ClaimForMaintenanceIDs(ctx, []int64{id}, RefreshMaintenanceTTL)
	if err != nil {
		return false, err
	}
	if len(claims) == 0 {
		// ⚠️ **认领不到** —— 号的状态在读与认领之间变了(被别人处理过 / 被别人认领走了)
		//   ⇒ 什么都不做,只按它现在的状态算返回值。
		cur, err := w.store.GetAccount(ctx, id)
		if err != nil {
			return false, err
		}
		return cur.Status == StatusFresh, nil
	}
	if _, err := w.refreshOne(ctx, claims[0]); err != nil {
		return false, err
	}
	// ⚠️ **重读一次状态** —— 续期的结果(成功 / 判死 / 跳过)都会改状态,
	// 而「跳过」的那两种情形只有重读才分得开。
	//
	// ⚠️ 返回的是**重读那一刻**的状态 —— 提交与重读之间状态若被别的进程
	// 改掉(例如被领走成 in_use),返回值会随之变化。
	cur, err := w.store.GetAccount(ctx, id)
	if err != nil {
		return false, err
	}
	return cur.Status == StatusFresh, nil
}

// refreshOne 给一个账号续期,并把结果落库。
//
// ⚠️ **认领在前、动手在后** —— claim 是「我们独占这个号」的凭证,
//
//	后面每一次写库都要拿 claim.Token 做守卫。
//
// ⚠️ **网络调用在事务外** —— sqlite 的事务一开就持写锁(账本 M91:
// `_txlock=immediate` + 连接池上限 1)⇒ 事务里发网络请求会把整个库锁住。
func (w *RefreshWorker) refreshOne(ctx context.Context, claim Lease) (refreshOutcome, error) {
	acc := claim.Account
	// ⚠️ **不是 need_refresh 的号一律不续** —— 续期会**轮换** refresh_token,
	// 对一个还在池子里干活的号续期,等于白白作废它现在这份凭据。
	//
	// ⚠️ **跳过 ⇒ 归还租约** —— 一次认领 ⇒ **恰好一次**收尾。
	if acc.Status != StatusNeedRefresh {
		if rerr := w.releaseClaim(ctx, claim); rerr != nil && !errors.Is(rerr, ErrLeaseLost) {
			// ⚠️ **归还失败必须看得见** —— 不可观测比失败更糟:
			//   号卡在 need_refresh 里(TTL 20 分钟),而报告里看不到任何痕迹。
			return refreshOutcome{}, fmt.Errorf("%s", releaseFailureReason(claim.Account.ID, rerr))
		}
		return refreshOutcome{skipped: true}, nil
	}
	// ⚠️ **没有 refresh_token 的号续不了期** —— 它不是「凭据被作废」,
	// 是「压根没带」⇒ 判死是准确的(它救不回来,只能人工重新导入)。
	if acc.RefreshToken == "" {
		return w.markDead(ctx, claim, "no_refresh_token")
	}
	outcome, err := w.refresher.RefreshTokens(ctx, acc)
	if err != nil {
		// ⚠️ **系统级失败** —— 状态一律不动,下一轮再来。
		//    ⇒ 归还租约(恰好一次收尾)。
		if rerr := w.releaseClaim(ctx, claim); rerr != nil && !errors.Is(rerr, ErrLeaseLost) {
			return refreshOutcome{}, fmt.Errorf("%w; %s", err, releaseFailureReason(claim.Account.ID, rerr))
		}
		return refreshOutcome{}, err
	}
	if outcome.Dead {
		return w.markDead(ctx, claim, outcome.Reason)
	}
	// ⚠️ **新 token 为空 ⇒ 当作系统级失败**,状态与凭据都不动。
	//
	// 空 token 落库 = 把库里那份**还有效的** refresh_token 覆盖成 NULL
	// (SetTokens 用 nullString,空串落成 NULL)⇒ 下一轮就会按
	// 「压根没带 refresh_token」把这个**好号**判死。
	//
	// 上游回了 200 却没给新 token 是**上游的毛病**,不是号的毛病
	// ⇒ 状态一律不动,下一轮再来。
	//
	// ⚠️ **下面这句文案被 T1.16 / T1.17 逐字断言着** ——
	// 它是「池侧这道守卫在不在」的**唯一可观测抓手**
	// (存储层那道挡不住时,红因只差在错误文案上)
	// ⇒ **改文案要同步改那两条用例**,别为了让测试变绿去改断言。
	if outcome.AccessToken == "" || outcome.RefreshToken == "" {
		errNoToken := errors.New("续期结果里没有新 token")
		if rerr := w.releaseClaim(ctx, claim); rerr != nil && !errors.Is(rerr, ErrLeaseLost) {
			return refreshOutcome{}, fmt.Errorf("%w; %s", errNoToken, releaseFailureReason(claim.Account.ID, rerr))
		}
		return refreshOutcome{}, errNoToken
	}
	return w.applyTokens(ctx, claim, outcome)
}

// releaseWriteTimeout 是「归还维护租约」那次写库的上限。
//
// ⚠️ **为什么要有上限** —— 归还在**停机路径**上:
//
//	SQLite 侧连接被占住、Postgres 侧连接池打满 ⇒ 那次写库可能一直等
//	⇒ **停机被一次归还拖住** ⇒ 进程迟迟退不出。
//
// ⚠️ **为什么是 10 秒** —— 归还只是一条 UPDATE
//
//	⇒ 正常是毫秒级 ⇒ 10 秒足够宽 ⇒ 又不会让停机无限期挂着。
//
// ⚠️ **两个文件共用这一个** —— 续期与到期两份同形的归还路径必须同一个口径。
const releaseWriteTimeout = 10 * time.Second

// releaseClaim 归还维护租约(**恰好一次收尾**里「归还」的那一支)。
//
// ⚠️ **只在这几种情形下调用** —— 跳过 / 系统级失败 / 上游回了空 token。
//
//	(SetStatusGuarded 成功 ⇒ 租约已被消费;ErrLeaseLost ⇒ 租约已经不是我们的了。)
//
// ⚠️ **返回值语义** ——
//   - nil ⇒ 归还成功;
//   - ErrLeaseLost ⇒ 租约已经被别人接管了 ⇒ **正常的并发现象** ⇒ 忽略(归 Skipped,不算失败);
//   - 其它错误(写库失败)⇒ **必须看得见** —— 计入 Failed + 进失败明细。
//
// ⚠️ **为什么不再吞掉写库失败** —— 旧实现 `_ = ReleaseMaintenance(...)`
//
//	把**所有**错误都吞了 ⇒ 存储抖动时号在 need_refresh 里卡 20 分钟,
//	而报告里 `Failed=0`、`Failures` 为空 ⇒ **运维看不出「号为什么没被续」**
//	⇒ **不可观测比失败更糟**。
//
// ⚠️ **归还要用「不被取消的 ctx」** —— **统一在这里套一层** `context.WithoutCancel`:
//
//	网关每次优雅停机都会用 ctx 取消 worker;若取消恰好落在**某个号正在处理**
//	的那一刻(上游调用 / 事务),单条归还路径就会拿着**已取消的 ctx** 去写库
//	⇒ `database/sql` 的 ctx 检查直接把它拒掉 ⇒ **归还等于没做**
//	⇒ 那个号的租约挂到 TTL(20 分钟)⇒ **「一次认领 ⇒ 恰好一次收尾」在这一条上不成立**。
//
// ⚠️ **但光有 WithoutCancel 不够** —— 归还没有上限 ⇒
//
//	一次写库若被卡住(SQLite 连接被占 / Postgres 连接池打满)⇒ **停机被拖住**
//	⇒ 进程迟迟退不出 ⇒ 所以**还要套一层 WithTimeout(10 秒)**。
//
//	⚠️ **为什么套在函数内部而不是逐个改调用点** —— 调用点有 7 处(跳过 / 系统级失败 /
//	空 token / 事务失败 / 判死 ……),逐个改**迟早会漏一处**;套在内部 ⇒ **一次改动覆盖全部**。
//	批量路径 `releaseClaims` 的调用点本来就已经套了 `context.WithoutCancel`(上一轮修的),
//	**不许**再动它 —— 但**内部**也要给每一条的写库套上同一个 10 秒上限。
func (w *RefreshWorker) releaseClaim(ctx context.Context, claim Lease) error {
	// ⚠️ **不被取消，但有上限** ——
	//   WithoutCancel:停机(ctx 取消)时归还**必须**做完 ⇒ 租约不能挂到 TTL;
	//   WithTimeout(10s):不让停机被一次写库拖住 ⇒ SQLite 侧连接被占住时不会永远等。
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseWriteTimeout)
	defer cancel()
	return w.store.ReleaseMaintenance(ctx, claim.Token)
}

// releaseClaims 归还**一批**维护租约(**逐个**做)。
//
// ⚠️ **逐个做** —— 一个失败不能影响后面的那些。
//
// ⚠️ **ErrLeaseLost 不算失败** —— 那是正常的并发现象(租约已被别人接管)。
//
// ⚠️ **返回值只含「真失败」** —— 每个失败带**账号 id**,**不带任何凭据**。
//
// ⚠️ **每条写库都套同一个 10 秒上限** —— 调用点已经套了 `context.WithoutCancel`
//
//	(上一轮修的)⇒ 这里**在内部**再补上限 ⇒ 上限是「每条 10 秒」,不是「整批 10 秒」。
func (w *RefreshWorker) releaseClaims(ctx context.Context, claims []Lease) []RefreshFailure {
	var fails []RefreshFailure
	for _, claim := range claims {
		// ⚠️ **不被取消，但有上限** —— 同 releaseClaim 的口径。
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseWriteTimeout)
		err := w.store.ReleaseMaintenance(ctx, claim.Token)
		cancel()
		if err != nil && !errors.Is(err, ErrLeaseLost) {
			// ⚠️ **写入前过 util.RedactText** —— 这条路径**没有**外层脱敏
			// (releaseFailureReason 只拼字符串,不脱敏)⇒ 这里就是**唯一**的一道。
			fails = append(fails, RefreshFailure{ID: claim.Account.ID, Reason: util.RedactText(releaseFailureReason(claim.Account.ID, err))})
		}
	}
	return fails
}

// releaseFailureReason 造一条「归还维护租约失败」的短描述。
//
// ⚠️ **只带账号 id** —— token / cookie / 邮箱**一个字都不许出现**
//
//	(凭据一律不进报告;账号 id 可以)。
//
// ⚠️ **本函数只拼字符串,不脱敏** —— 脱敏统一在**写进报告的那一处**做
// (internal/pool/expiry.go 与 internal/pool/refresh.go 的 releaseClaims)。
//
//	理由:**一道防线一处** —— 同一段文本被抹两遍,两遍的口径迟早漂;
//	而报告里的每一段文本都必定经过某一个写入点 ⇒ 只在写入点抹就够。
//
// ⚠️ **调用点必须自己过 util.RedactText** —— 本函数的输出**可能带着**
// 存储层错误文本里的凭据(那正是它要挡的东西)。
//
// ⚠️ **两个文件共用这一个措辞** —— 续期与到期两条路的报告是给人一起看的。
func releaseFailureReason(id int64, err error) string {
	return fmt.Sprintf("归还维护租约失败 id=%d: %v", id, err)
}

// applyTokens 把新 token 落库,并把账号放回池子。
//
// ⚠️ **「换 token」与「改状态」必须在同一个事务里**:
// 只换 token 不改状态 ⇒ 下一轮又续一次(而 refresh_token 已被轮换,那次必然失败);
// 只改状态不换 token ⇒ 号回到池里却拿着作废的 token ⇒ 又 401,进死循环。
//
// ⚠️ **事务里必须重读账号** —— 候选列表是事务外读的,可能已经过时
// (别的进程可能刚把它改成了别的状态)⇒ 只有「现在还是 need_refresh」才动它。
//
// ⚠️ **落状态必须带维护租约守卫**(SetStatusGuarded)——
//
//	租约令牌对不上 ⇒ ErrLeaseLost ⇒ **整个事务回滚**(新 token 也不落库)
//	⇒ 另一个节点抢走了这个号 ⇒ 我们一个字都不许写。
//
// ⚠️ **事务里只准用事务绑定的那份 Store** —— 用外层那份会死等
// (连接池上限 1,唯一那条连接正被这个事务占着)。
func (w *RefreshWorker) applyTokens(ctx context.Context, claim Lease, outcome RefreshOutcome) (refreshOutcome, error) {
	var res refreshOutcome
	err := w.store.WithTx(ctx, func(tx Store) error {
		cur, err := tx.GetAccount(ctx, claim.Account.ID)
		if err != nil {
			return err
		}
		if cur.Status != StatusNeedRefresh {
			res.skipped = true
			return nil
		}
		if err := tx.SetTokens(ctx, claim.Account.ID, outcome.AccessToken, outcome.RefreshToken); err != nil {
			return err
		}
		tr, err := cur.Step(TriggerRefreshSucceeded, Params{Now: w.now()})
		if err != nil {
			return err
		}
		if err := tx.SetStatusGuarded(ctx, claim.Account.ID, tr.Next, tr.Until, tr.Reason, claim.Token); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		// ⚠️ **租约已经不是我们的了** ⇒ 什么都不做(**不许**再归还 ——
		//   归还会打到别人的租约上)⇒ 归入 Skipped(并发的正常现象,不是失败)。
		if errors.Is(err, ErrLeaseLost) {
			return refreshOutcome{skipped: true}, nil
		}
		// ⚠️ **系统级失败** ⇒ 归还租约(恰好一次收尾),状态与凭据都不动。
		if rerr := w.releaseClaim(ctx, claim); rerr != nil && !errors.Is(rerr, ErrLeaseLost) {
			return refreshOutcome{}, fmt.Errorf("%w; %s", err, releaseFailureReason(claim.Account.ID, rerr))
		}
		return refreshOutcome{}, err
	}
	if res.skipped {
		// ⚠️ 事务里重读发现状态已经不是 need_refresh ⇒ 什么都没写
		//   ⇒ 租约还在我们手上 ⇒ **归还**(恰好一次收尾)。
		if rerr := w.releaseClaim(ctx, claim); rerr != nil && !errors.Is(rerr, ErrLeaseLost) {
			return refreshOutcome{}, errors.New(releaseFailureReason(claim.Account.ID, rerr))
		}
	}
	return res, nil
}

// markDead 把续期失败的账号打成 dead,退池。
//
// ⚠️ **事务里必须重读,而且状态不是 need_refresh 就不许判死**:
// refresh_token 会轮换 ⇒ 两个 worker 同时续期同一个号时,后到的那个必然拿到
// 400 invalid_grant(因为前一个已经把 token 轮换走了)。
// 若不重读,后到的那个会把**刚被另一个 worker 续期成功的号**打死。
//
// ⚠️ **判死必须带维护租约守卫**(SetStatusGuarded)——
//
//	租约被别的节点抢走 ⇒ 令牌对不上 ⇒ ErrLeaseLost ⇒ **不许打死别人的号**。
func (w *RefreshWorker) markDead(ctx context.Context, claim Lease, reason string) (refreshOutcome, error) {
	var res refreshOutcome
	err := w.store.WithTx(ctx, func(tx Store) error {
		cur, err := tx.GetAccount(ctx, claim.Account.ID)
		if err != nil {
			return err
		}
		if cur.Status != StatusNeedRefresh {
			res.skipped = true
			return nil
		}
		tr, err := cur.Step(TriggerRefreshFailed, Params{Now: w.now()})
		if err != nil {
			return err
		}
		if err := tx.SetStatusGuarded(ctx, claim.Account.ID, tr.Next, tr.Until, tr.Reason, claim.Token); err != nil {
			return err
		}
		res.dead = true
		return nil
	})
	if err != nil {
		// ⚠️ **租约已经不是我们的了** ⇒ 什么都不做(不判死、不归还)⇒ 归入 Skipped。
		if errors.Is(err, ErrLeaseLost) {
			return refreshOutcome{skipped: true}, nil
		}
		if rerr := w.releaseClaim(ctx, claim); rerr != nil && !errors.Is(rerr, ErrLeaseLost) {
			return refreshOutcome{}, fmt.Errorf("%w; %s", err, releaseFailureReason(claim.Account.ID, rerr))
		}
		return refreshOutcome{}, err
	}
	if res.skipped {
		if rerr := w.releaseClaim(ctx, claim); rerr != nil && !errors.Is(rerr, ErrLeaseLost) {
			return refreshOutcome{}, errors.New(releaseFailureReason(claim.Account.ID, rerr))
		}
	}
	res.reason = reason
	return res, nil
}

// Run 周期性地续期,直到 ctx 结束。
//
// ⚠️ **它自己不起 goroutine** —— 谁需要谁 `go worker.Run(ctx)`。
// 进程生命周期归 P4。
//
// ⚠️ 每一轮的结果通过 report 回调交出去(report 可以是 nil)。
// 续期本身的错误**不让循环停下** —— 下一轮再试。
func (w *RefreshWorker) Run(ctx context.Context, report func(RefreshSweepReport, error)) error {
	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		rep, err := w.Sweep(ctx)
		if report != nil {
			report(rep, err)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}
