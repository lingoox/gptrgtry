// Package pool 定义账号池的存储契约。
//
// ⚠️ 为什么先定接口再定实现:规格 §4.6 说「SQLite 与多 VPS 分布式互斥,必须早定」。
// 单机用 SQLite,分布式阶段换 Postgres ⇒ **接口里不能出现任何实现专有的类型**
// (不出现 []byte、不出现裸整数时间戳、不出现 SQL 字符串、不出现 *sql.DB),
// 否则换实现时要重写调度器 —— 而调度器是整个网关最不该重写的部分。
//
// ⚠️ 租约原语(AcquireLease/RenewLease/ReleaseLease/ReclaimExpiredLeases)在**接口里就要有位置**:
// 分布式阶段要解决「两节点同时拿到同一账号」,靠的就是这套原语。
//
// ⚠️ 本包只定义**词表**与**契约**,不定义行为:
//   - 状态**迁移规则**由状态机(P3-3)负责;
//   - 取号**策略**(选哪个号、租约多长、冲突怎么办)由调度器(P3-4)负责;
//   - 存储层只保证「原子领用」与「状态原样存取」。
//
// # 报告文本的硬规则
//
// ⚠️ **本包产出的报告 / 失败明细里的每一段文本,写入前一律过 util.RedactText。**
//
//   - **范围** —— 本包产出的**每一份**报告与**每一段**失败明细文本
//     (续期报告的 Failures / Deaths、到期扫描报告、额度巡检报告 …)
//     一律在**写入报告之前**过一遍 `util.RedactText`。
//   - **为什么** —— 报告是**产品产物**(会进可观测链路)⇒ 存储层哪天把凭据
//     (邮箱 / token / 代理口令 / **DSN 里的口令**)写进错误文本,报告就跟着泄出去
//     ⇒ 写入点那道脱敏是**唯一**的防线。
//   - **为什么在「写入点」做,而不是在拼字符串的辅助函数里做** ——
//     一道防线一处:同一段文本被抹两遍,两遍的口径迟早漂;
//     而报告里的每一段文本都必定经过某一个写入点 ⇒ 只在写入点抹就够。
//   - **为什么写在这里** —— 约定不落纸面就没有护栏:下一个人加一个新的报告写入点时,
//     看不到这条规则 ⇒ 就会漏 ⇒ 所以它必须是**包级**的约定,不是某个函数里的注释。
package pool

import (
	"context"
	"errors"
	"time"
)

// Status 是账号状态。
//
// ⚠️ 这里只是**词表**,不是状态机 —— 哪些迁移合法由 P3-3 定义。
// 存储层只负责把状态原样存进去,不判断合不合法。
type Status string

const (
	// StatusFresh 可用,可以被领用。
	StatusFresh Status = "fresh"
	// StatusInUse 持有租约,正在处理请求。
	StatusInUse Status = "in_use"
	// StatusCooldown 收到 429,短冷却中。
	StatusCooldown Status = "cooldown"
	// StatusQuotaExhausted 额度用完,等 reset_after 到期。
	StatusQuotaExhausted Status = "quota_exhausted"
	// StatusNeedRefresh 401,待续期。
	StatusNeedRefresh Status = "need_refresh"
	// StatusSuspect 403 累计中。
	StatusSuspect Status = "suspect"
	// StatusBanned 被封禁,等人工解禁。
	StatusBanned Status = "banned"
	// StatusDead 明确不可用,等人工处理。
	StatusDead Status = "dead"
	// StatusDisabled 人工禁用。
	StatusDisabled Status = "disabled"
)

// Valid 判断 s 是不是词表里的状态。
//
// ⚠️ **大小写敏感**:状态是落库的字符串,写错一个大小写就是另一个状态,
// 数据库里看不出来但取号永远取不到 —— 所以这里宁可严格。
func (s Status) Valid() bool {
	switch s {
	case StatusFresh, StatusInUse, StatusCooldown, StatusQuotaExhausted,
		StatusNeedRefresh, StatusSuspect, StatusBanned, StatusDead, StatusDisabled:
		return true
	}
	return false
}

// ExpiringStatuses 是「自带到期时间」的状态集合。
//
// ⚠️ 这三种状态的 status_until 是**状态的解除时间**:到了就回 fresh。
//
// ⚠️ **in_use 不在里面** —— in_use 的 status_until 是**租约到期时间**。
// ⚠️ **banned / dead / disabled 也不在里面** —— 它们没有到期时间,只能人工处理。
//
// ⚠️ **单一来源**:存储层的候选查询照着它拼,别在 SQL 里另抄一份状态字面量。
// ⚠️ **不要改这个切片的内容**。
var ExpiringStatuses = []Status{StatusCooldown, StatusQuotaExhausted, StatusSuspect}

// DefaultLeaseTTL 是租约的默认时长。
//
// ⚠️ 5 分钟是拍的:一次生图请求正常在几十秒内跑完,
// 5 分钟足够跑完又不会让崩掉的节点把账号占太久。
// 真正的取值策略归 P3-4。
const DefaultLeaseTTL = 5 * time.Minute

// 存储层的 sentinel 错误。
//
// ⚠️ **一个都不能带凭据** —— 尤其不能带 email。
// 调用方想加上下文就自己 `fmt.Errorf("%w: id=%d", pool.ErrNotFound, id)`。
var (
	// ErrNotFound 账号不存在。
	ErrNotFound = errors.New("账号不存在")
	// ErrNoAvailableAccount 没有可领用的账号。
	ErrNoAvailableAccount = errors.New("没有可用的账号")
	// ErrLeaseLost 租约已失效(超时、被顶掉、或令牌对不上)。
	ErrLeaseLost = errors.New("租约已失效")
	// ErrEmailExists 邮箱已存在。
	ErrEmailExists = errors.New("邮箱已存在")
)

// Account 是账号池里的一条记录(窄表)。
//
// ⚠️ 这里**不存画像大串**:16 个指纹维度全在 browserfp 的模板库里,
// 表里只存 fingerprint_id —— 这是规格 §12.2 的核心要求。
type Account struct {
	ID    int64
	Email string

	// AccessToken / RefreshToken 是上游凭据 —— 只走数据库,绝不进日志或错误文本。
	AccessToken  string
	RefreshToken string

	// Status 是状态词表里的一个值。
	Status Status
	// StatusUntil 是状态解除时间;零值 = 不限时(比如 fresh、banned)。
	StatusUntil time.Time

	// FingerprintID 指向 browserfp 的模板;DeviceID 是每号唯一的设备标识
	// (规格 §12.2:两个号共用 device_id 比共用指纹严重得多)。
	FingerprintID int
	DeviceID      string

	// SessionID 是会话标识,进 oai-session-id 请求头。
	// 空 = 没单独设,实际用 DeviceID 顶上(见 Identity.EffectiveSessionID)。
	//
	// ⚠️ 它和 DeviceID 是**两回事**:DeviceID 是设备级(每号固定),
	// SessionID 是会话级。真浏览器里这两个值不一样。
	SessionID string

	// ImageRemaining 是 image_gen 的剩余额度。
	// ⚠️ 用指针区分「额度是 0」与「额度未知」——
	// 0 = 用完了(要下架),未知 = 还没查过(不能当成 0 处理)。
	ImageRemaining *int
	// ImageResetAt 是额度恢复时间;零值 = 未知。
	ImageResetAt time.Time
	// QuotaCheckedAt 是上次查额度的时刻;零值 = 没查过。
	QuotaCheckedAt time.Time

	// ForbiddenCount 是 403 累计次数;UsedCount 是被领用过多少次。
	ForbiddenCount int
	UsedCount      int

	// LastError 是最近一次错误的**短描述**。
	// ⚠️ 调用方传进来的必须是**已脱敏**的文本 ——
	// 存储层不脱敏(它无从判断什么算凭据),脱敏是调用方的责任。
	LastError string

	// ProxyURL / ProxyIdentity 是该号绑定的代理与粘性身份。
	// ⚠️ ProxyURL 里可能含代理口令 —— 同样不得进日志与错误文本。
	ProxyURL      string
	ProxyIdentity string

	CreatedAt time.Time
	UpdatedAt time.Time
}

// Lease 是一次取号的结果。
//
// ⚠️ Token 是**防 ABA** 的关键:归还时必须核对 token 一致,
// 否则「A 的租约超时 → 被别人领走 → A 迟到的归还把 B 的租约释放了」。
type Lease struct {
	Account   Account
	Token     string
	ExpiresAt time.Time
}

// AcquireRequest 是取号请求。
type AcquireRequest struct {
	// Candidates 限定候选账号 id;为空表示全部。
	// ⚠️ **选号是上层的责任**(P3-4 会按「最少使用」等策略挑),
	// 存储层只负责在候选里**原子地**领走一个。
	Candidates []int64
	// Now 是「现在」;零值 = 用存储实现自己的时钟。
	// ⚠️ 留这个字段是为了让租约到期能被**确定性地**测试(不用 sleep)。
	Now time.Time
	// TTL 是租约时长;零值 = DefaultLeaseTTL。
	TTL time.Duration
}

// Store 是账号池的存储契约。
//
// ⚠️ 所有方法都吃 context —— 分布式阶段换 Postgres 后,
// 网络往返要能被上层取消。
//
// ⚠️ **实现必须能替换**:任何在接口里出现 SQLite 专有类型的地方都是设计错误。
//
// ⚠️ **返回的错误文本不得含凭据** —— 实现方返回的每一个 error 的文本里
//
//	**不许出现**:邮箱、access_token / refresh_token、cookie、代理口令、
//	**DSN 里的口令**( postgres://user:pw@host/db 这种)、以及任何形式的凭据原文。
//
//	⚠️ **这是硬契约,不是建议** —— 错误文本会进账号池日志、进扫描报告、
//	进运维看得见的告警 ⇒ 凭据一旦写进去就等于抄了一份出去。
//	⇒ 实现方要么只写「错在哪一步 + 错误分类」,要么写库前先脱敏
//	(脱敏走 internal/util.RedactText —— 全仓唯一的那份)。
//
//	⚠️ **账号 id 允许出现在错误文本里** —— id 不是凭据,而且它是排查时最需要的。
//
//	⚠️ 上层(扫描器)**也会自己抹一道** —— 但那是**第二道防线**,
//	不许拿它当「存储层可以随便写」的理由。
type Store interface {
	// ---- 账号 ----

	// InsertAccount 插入一个账号,返回它的 id。
	// 邮箱重复时返回 ErrEmailExists。
	InsertAccount(ctx context.Context, a Account) (int64, error)
	// GetAccount 按 id 取账号;不存在返回 ErrNotFound。
	GetAccount(ctx context.Context, id int64) (Account, error)
	// GetAccountByEmail 按邮箱取账号;不存在返回 ErrNotFound。
	GetAccountByEmail(ctx context.Context, email string) (Account, error)
	// UpdateAccount 更新账号的**资料字段**。
	// ⚠️ **不改 status、也不改 status_until** —— 状态(含它的解除时间)只能经
	// SetStatus 或租约操作改,否则会绕开「in_use 的号不能被别人领走」这条不变量。
	// ⚠️ **不改 forbidden_count、也不改 used_count** —— 它们各有原子原语
	// (IncrementForbidden / IncrementUsed),把读到的值原样写回去会**抹掉并发累加的结果**。
	// ⚠️ **不改 email** —— 邮箱是身份键,改它会让 GetAccountByEmail 的指向漂移;
	// 要换邮箱应该删除后重新插入。
	// ⚠️ **不改 created_at** —— 那是入库时间,不可变。
	// ⚠️ **也不改租约字段**(lease_token / lease_expires_at):租约只归租约原语管。
	// ⚠️ **不改额度字段**(image_remaining / image_reset_at / quota_checked_at):
	// 额度**只归 SetQuota 管**。原因:「读-改-写」天然带回**过期快照** ——
	// 调用方读到账号之后,额度巡检可能刚好把额度写成 0;
	// 调用方再 UpdateAccount 就把额度**盖回旧值** ⇒ 额度事实丢失。
	// (另一条选项是「调用方必须带最新额度字段」—— 那是把正确性外包给每个调用方,
	// 迟早有人忘。额度口径由本卡拍板,见实现层注释。)
	UpdateAccount(ctx context.Context, a Account) error
	// ListAccounts 列出全部账号,按 id 升序。
	ListAccounts(ctx context.Context) ([]Account, error)

	// ListCandidates 列出「最该被领走」的候选账号,最多 limit 条。
	//
	// ⚠️ **只返回 fresh 的账号**,按 (used_count 升序, id 升序) 排 ——
	// 「被用得最少」的号先出去(轮换规则,与 Scheduler.pickCandidates 一致)。
	//
	// ⚠️ **limit <= 0 表示不限**;limit > 0 时**只取这么多条**。
	//
	// ⚠️ 为什么需要它:调度器以前每次取号都 ListAccounts —— **全量载入**,
	// 账号池一大就把整表读进内存。这个方法是「**有界**」的那条路。
	ListCandidates(ctx context.Context, limit int) ([]Account, error)

	// ListByStatus 列出「状态在这几个值里」的账号,最多 limit 条。
	//
	// ⚠️ **有界**:limit > 0 时上限必须在**存储侧**生效
	// (不许把全表读进内存再截)。
	//
	// ⚠️ **排序按 id 升序** —— 同一批里先处理先进来的号。
	//
	// ⚠️ 为什么需要它:ListCandidates 只给 fresh,ListExpired 只给「自带到期时间」
	// 的那三种;「按状态取一批」(例如续期工作者要 need_refresh 的号)没有别的入口,
	// 而 ListAccounts 是**全量** —— 账号池一大就把整表(含所有凭据)读进内存。
	ListByStatus(ctx context.Context, statuses []Status, limit int) ([]Account, error)

	// SetTokens 覆盖账号的 access_token 与 refresh_token。
	//
	// ⚠️ **窄写**:只动这两个字段,别的字段一概不碰 ——
	// 额度只归 SetQuota 管,状态只归 SetStatus 管(与 UpdateAccount 同一个口径)。
	//
	// ⚠️ **为什么不用 UpdateAccount**:它是**宽写**(会连带写 fingerprint_id /
	// device_id / session_id / last_error / proxy_url / proxy_identity),
	// 「只换两个 token」用它属于顺带改别的字段 ⇒ 与本仓「窄写」的口径相反。
	SetTokens(ctx context.Context, id int64, accessToken, refreshToken string) error

	// ---- 租约原语(分布式阶段就靠这套) ----

	// AcquireLease 从候选里**原子地**领用一个账号并盖上租约令牌。
	// 没有可领的返回 ErrNoAvailableAccount。
	AcquireLease(ctx context.Context, req AcquireRequest) (Lease, error)
	// RenewLease 续租;令牌对不上或已过期返回 ErrLeaseLost。
	RenewLease(ctx context.Context, token string, ttl time.Duration) (Lease, error)
	// ReleaseLease 归还租约,并把账号落到 next 状态。
	// ⚠️ **为什么要 next**:正常归还落 fresh,但「用完发现 429」的归还要落 cooldown(P3-8)。
	// 归还时顺手改状态必须和清租约在**同一个事务**里,否则中间态会被别的节点看到。
	// 令牌对不上返回 ErrLeaseLost。
	ReleaseLease(ctx context.Context, token string, next Status, until time.Time) error
	// ReclaimExpiredLeases 把「in_use 且租约已过期」的账号改回 fresh 并清掉租约,
	// 返回改了几条。
	// ⚠️ 这是**机械动作**,不判断「该不该回收」—— 什么时候回收由上层(P3-4)决定。
	ReclaimExpiredLeases(ctx context.Context, now time.Time) (int64, error)
	// ClaimForMaintenance 原子地「认领」一批处于给定状态的账号,
	// 给它们盖上**维护租约**,供巡检类 worker(续期/额度/到期)在**动手之前**独占它们。
	//
	// ⚠️ **为什么需要它** —— 共享存储(多节点)下,两个节点的 worker 会**同时**挑到同一个号:
	//   续期会**轮换 refresh_token** ⇒ 后到的那个必然拿到 400 invalid_grant;
	//   ⚠️ **更糟的是**:若后到的那个在对方提交之前就把号判死
	//   (「事务里重读状态」那个守卫挡不住那个窗口)⇒ **一个好好的号被打成 dead**,
	//   而 dead 只能人工重新导入 ⇒ **不可逆**。
	// ⇒ **动手之前先认领**,认领带 TTL ⇒ 崩了的节点留下的租约会自动过期。
	//
	// ⚠️ **认领不改变 status** —— 状态机只归 SetStatus 管。
	//   维护租约与请求租约**共用同一对列**(lease_token / lease_expires_at)
	//   ⇒ **实现层会直接去掉 statuses 里的 fresh** —— 调用方传了也没用。
	//   ⇒ 原因:请求路径(AcquireLease)只领 fresh 的号,两者共用同一对租约列,
	//     撞上就是两个 worker 同时动一个号。
	//   ⚠️ **落状态请用 SetStatusGuarded**(带维护租约守卫的那个):
	//     普通 SetStatus 在新状态不是 in_use 时会**清掉租约两列**
	//     ⇒ 维护租约当场消失 ⇒ 别的节点能抢同一个号。
	//
	// ⚠️ **到期依据是 lease_expires_at** —— 与请求租约同一个口径
	//   (见方案的 D3:租约回收只认租约自己的到期时间,不看节点存活)。
	//
	// ⚠️ **limit <= 0 表示不限**;limit > 0 时**上限必须在存储侧生效**
	//   (不许把整表读进内存再截)。
	//   ⚠️ **limit 限的是「候选数」,不是「认领成功数」** —— 被别人抢走的候选会**跳过**
	//     (不重试、不补位)⇒ 实际认领到的条数**可能少于 limit**。
	//
	// ⚠️ **返回值是 []Lease** —— 复用已有的 Lease 结构(Account + Token + ExpiresAt),
	//   不新造结构体。**Token 是维护租约的令牌**,归还与判死都要拿它核对。
	//
	// ⚠️ **认领到的号带上了维护租约** —— 调用方**必须**在干完活之后调
	//   ReleaseMaintenance 或 SetStatusGuarded 把它还回去;否则要等 TTL 到了才能再被认领。
	//
	// ⚠️ **事务内可调用** —— 与 AcquireLease / RenewLease / ReleaseLease 同一个口径:
	//   在事务里调用时**复用外层事务**,不去开新事务。
	ClaimForMaintenance(ctx context.Context, statuses []Status, limit int, ttl time.Duration) ([]Lease, error)
	// ClaimForMaintenanceIDs 原子地「认领」**指定的几个**账号,给它们盖上维护租约。
	//
	// ⚠️ **为什么需要它** —— ClaimForMaintenance 按**状态**挑候选;
	//   而到期扫描器(ExpiryScanner)的候选来自 ListExpired
	//   (「状态自带到期时间**且已经到期**」)⇒ 它要认领的是**具体的几个 id**,不是一个状态集合。
	//   ⇒ 若硬用「按状态认领」,会领到**同状态但还没到期**的号
	//   ⇒ 而候选按 id 升序取前 N 个 ⇒ **没到期的那批号一直占着名额**
	//   ⇒ **真到期的号永远轮不到**(饥饿)⇒ 到期的号一直下架。
	//
	// ⚠️ **守卫 =「租约空着或已过期」+「永不碰 fresh、永不碰 in_use」** ——
	//   「租约空着或已过期」⇒ 不抢别人已经认领走的号(与 ClaimForMaintenance 同一套);
	//   「**永不碰 fresh**」⇒ 请求路径只领 fresh 的号 ⇒ 两者共用同一对租约列
	//     ⇒ 撞上就是两个 worker 同时动一个号;
	//   「**永不碰 in_use**」⇒ 在途请求的号归请求路径管 ——
	//     ⚠️ **这一条是第八轮补的**(任务评审发现,见 §十):
	//     「**租约已过期但还没被回收**」的 in_use 号 ⇒ 它的 lease_expires_at <= now
	//     ⇒ 「租约已过期」那一半**成立** ⇒ 若不挡 in_use,
	//     维护认领会**覆盖**它的 lease_token ⇒ 随后的归还(ReleaseMaintenance 不看 status)
	//     把租约两列清空 ⇒ 该号停在 `in_use` + `lease_expires_at IS NULL`
	//     ⇒ ReclaimExpiredLeases 要求 `lease_expires_at IS NOT NULL` ⇒ **永远收不回来**
	//     ⇒ **号永久退出池子**。
	//   ⇒ ⚠️ **状态那半与 ClaimForMaintenance 不同** ——
	//     它是 `status IN (给定集合)`,本原语是「不是 fresh 也不是 in_use」
	//     ⇒ **Postgres 实现必须照抄这一段的措辞**,否则两套实现的语义会漂。
	// ⚠️ **认领不改变 status** —— 状态机只归 SetStatus / SetStatusGuarded 管。
	// ⚠️ **领不到的(id 不存在 / 已被别人认领 / 已经是 fresh)不返回、不报错** ——
	//   候选集是调用方在事务外读的,随时可能过时 ⇒ 过时是**正常**的。
	// ⚠️ **没有 limit 参数** —— ids 本身就是上界(调用方给的候选就是有界的)。
	// ⚠️ **事务内可调用** —— 与其它原语同一个口径:事务里调用时复用外层事务。
	ClaimForMaintenanceIDs(ctx context.Context, ids []int64, ttl time.Duration) ([]Lease, error)
	// ReleaseMaintenance 归还维护租约:清掉租约两列,**不改 status**。
	//
	// ⚠️ **令牌对不上 ⇒ 返回 pool.ErrLeaseLost** —— 与 RenewLease / ReleaseLease 同一个口径。
	// ⚠️ **只核对 `lease_token`,不核对租约是否过期** ——
	//   ⇒ 「已过期但**还没被别人接管**」的租约**仍然可以归还**(返回 nil);
	//   ⇒ 「已过期**且已被接管**」⇒ 令牌对不上 ⇒ `pool.ErrLeaseLost`(ABA 防护)。
	// ⚠️ **不改 status** —— 维护租约不是请求租约,归还不意味着「号回到池子」。
	// ⚠️ **事务内可调用** —— 同一个口径。
	ReleaseMaintenance(ctx context.Context, token string) error
	// SetStatusGuarded 在**持有维护租约**的前提下改状态,并**消费掉**这个租约。
	//
	// ⚠️ **为什么需要它** —— 巡检 worker(续期/额度/到期)干完活要把状态落回去
	//   (need_refresh → fresh / quota_exhausted → fresh / → dead),
	//   而**普通 SetStatus 会把租约两列清掉**(M82 的口径:新状态不是 in_use 就清)
	//   ⇒ **维护租约当场消失** ⇒ 另一个节点立刻能抢同一个号,
	//   而第一个 worker 可能还在动它 ⇒ **正是本卡要防的那个窗口**。
	// ⇒ 所以落状态**必须带租约守卫**:令牌对不上 ⇒ `pool.ErrLeaseLost` ⇒ 一个字都不写。
	//
	// ⚠️ **租约被消费** —— 改完状态,租约两列被清空(不用再调 ReleaseMaintenance)。
	//   ⇒ 要保留租约就别用这个方法,用 ReleaseMaintenance。
	//
	// ⚠️ **令牌对不上 ⇒ pool.ErrLeaseLost** —— 与 RenewLease / ReleaseLease 同一个口径。
	//
	// ⚠️ **只核对 `lease_token`,不核对租约是否过期** —— 与 `ReleaseMaintenance` 同口径。
	//   ⇒ 「已过期但**还没被别人接管**」的租约**仍然可以落状态**(返回 nil);
	//   ⇒ 「已过期**且已被接管**」⇒ 令牌对不上 ⇒ `pool.ErrLeaseLost`(ABA 防护)。
	//   ⚠️ **为什么不过期也能安全落状态**:过期只说明「持有人在 TTL 内没回来」,
	//     **不**说明「已经有别人接管了同一个号」—— 接管必然换掉令牌,
	//     而那一条已经被上面的令牌守卫挡住 ⇒ 不构成重复借出。
	//   ⚠️ **这是契约,不是实现细节**:实现**不许**在这里加过期守卫
	//     (那会让「过期后能否收尾」有两种语义,worker 会拿到一个
	//     看起来像「租约被抢」的假 `pool.ErrLeaseLost`),
	//     且两套实现会静默分叉 —— 契约套件的 **T53.14** 把这条钉住。
	//
	// ⚠️ **实现不校验租约类型** —— 拿**请求租约**(in_use 的号)的令牌调它
	//   **也会成功**(并把那个请求租约清掉)。
	//   ⇒ **调用方自己保证只用维护租约的令牌**;
	//   授权即「持有令牌」(请求路径本来就有 `ReleaseLease` 这个能力)⇒ 不新增越权面。
	// ⚠️ **事务内可调用** —— 同一个口径。
	SetStatusGuarded(ctx context.Context, id int64, st Status, until time.Time, reason string, leaseToken string) error

	// ListExpired 列出「状态自带到期时间且已经到期」的账号,最多 limit 条。
	//
	// ⚠️ **到期依据是 status_until**(状态自带的解除时间)——
	// **不是** image_reset_at(那是额度巡检写的事实字段)。两条时间线不许串。
	//
	// ⚠️ **候选集只含 ExpiringStatuses 那三种状态**:
	// cooldown / quota_exhausted / suspect。
	// ⚠️ **in_use 的 status_until 是「租约到期时间」,不是「状态解除时间」** ——
	// 把 in_use 也放进候选集 ⇒ 正在干活的号会被误当成到期号。
	// (租约过期由 ReclaimExpiredLeases 管,不是本方法。)
	//
	// ⚠️ limit <= 0 表示不限;limit > 0 时只取这么多条,
	// 且**上限必须在存储侧生效**(不许把全表读进内存再截)。
	ListExpired(ctx context.Context, cutoff time.Time, limit int) ([]Account, error)

	// ---- 状态与计数 ----

	// SetStatus 设置账号状态与解除时间;reason 是**已脱敏**的短描述,会存进 last_error。
	SetStatus(ctx context.Context, id int64, s Status, until time.Time, reason string) error
	// IncrementForbidden 把 403 计数 +1 并返回**新的**计数。
	// ⚠️ 返回新计数是为了让上层(P3-9)能直接跟阈值比 —— 读-改-写必须原子。
	IncrementForbidden(ctx context.Context, id int64) (int, error)
	// IncrementUsed 把使用次数 +1。
	IncrementUsed(ctx context.Context, id int64) error
	// SetQuota 记一次额度查询结果。
	//
	// ⚠️ **remaining 是指针**:nil = 未知(还没查过,或上游没报限额),
	// 0 = 额度用完了 —— **两者必须能分开**。
	// 把它写成普通 int 的话,「未知」只能落成 0,
	// 于是「没查到额度」的号会被当成「额度用完」而白下架。
	//
	// ⚠️ **实现必须把 nil 落成 SQL NULL(不是 0)** ——
	// 将来上 Postgres 时,把 nil 翻译成 0 就等于把「额度未知」写成「额度用完」,
	// 账号会被白下架,而调用方从返回值上根本看不出来。
	SetQuota(ctx context.Context, id int64, remaining *int, resetAt time.Time) error

	// ---- 事务 ----

	// WithTx 在一个事务里跑 fn。
	// ⚠️ fn 收到的是**绑定在事务上的** Store;fn 返回错误 ⇒ 回滚,nil ⇒ 提交。
	// fn 里绝不能再开外层事务(会死锁)。
	WithTx(ctx context.Context, fn func(Store) error) error

	// Close 关闭底层连接。
	Close() error
}
