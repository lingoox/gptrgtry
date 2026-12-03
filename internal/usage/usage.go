// Package usage 定义「生图用量」的领域模型与存储契约。
//
// ⚠️ 为什么单独一个包:用量要落库、要跨节点共享(P5-1)⇒ 先定接口再定实现,
// 换实现不重写网关(与 internal/token 同构)。
//
// ⚠️ **用量 = 消耗,不是「请求过」** —— 口径是「成功交付并计入的图片张数」,
// 被限流/白名单拦下、参数非法的请求**不记**(它们根本没生图)。
package usage

import (
	"context"
	"errors"
	"time"
)

// SubjectPrefixIP 是「没有令牌时按 IP 归集」的主体前缀。
//
// ⚠️ **必须带前缀** —— 否则一个裸 IP 与一个令牌 id 混在一起时,
// 运维看不出某一行到底是「哪个令牌」还是「哪个 IP」。
const SubjectPrefixIP = "ip:"

// ErrInvalidEvent 是「这条用量记录不合法」。
var ErrInvalidEvent = errors.New("用量记录不合法")

// Event 是一次生图请求的用量记录。
type Event struct {
	// At 是这次请求发生的时刻(UTC 整秒)。
	At time.Time
	// Subject 是归集主体:令牌 id(tok_xxx)或 "ip:<地址>"。
	//
	// ⚠️ **绝不能是令牌的明文 secret** —— 库里只有哈希,secret 也不该当索引用。
	Subject string
	// Images 是这次请求**成功交付**的图片张数。
	//
	// ⚠️ **失败请求是 0** —— 网关语义是「任一子请求失败 ⇒ 整个请求失败」,
	// 失败时没有交付任何图(见 internal/gateway/images.go)。
	Images int
	// OK 表示这次请求是否成功交付。
	OK bool
	// ErrorKind 是失败时的对外错误类别;成功时为空串。
	//
	// ⚠️ **只放类别,不放错误原文** —— 上游错误里可能带 token / cookie / 代理口令。
	ErrorKind string
}

// Summary 是一个主体的用量汇总。
type Summary struct {
	// Requests 是进到生图的请求数。
	Requests int
	// Successes 是成功交付的请求数。
	Successes int
	// Failures 是失败的请求数。
	//
	// ⚠️ **必须单列** —— 只记成功会让「成功率」恒等于 100%,那是假指标。
	Failures int
	// Images 是**消耗额** —— 成功交付的图片张数。
	//
	// ⚠️ **按张数记,不按请求数记** —— 一个 n=3 的请求消耗 3。
	Images int
}

// Store 是用量存储的契约。
//
// ⚠️ 接口里**不出现实现专有的类型**(不出现 *sql.DB、不出现 SQL 字符串)
// ⇒ 分布式阶段换 Postgres 时不用重写网关(L13)。
type Store interface {
	// Record 落一条用量记录。
	//
	// ⚠️ **三条契约,两个实现必须一致**:
	//   - Subject 为空 ⇒ ErrInvalidEvent(没有归集主体的记录没法聚合);
	//   - Images < 0 ⇒ ErrInvalidEvent(张数不能是负的);
	//   - 其它错误按实现自己的方式包装。
	Record(ctx context.Context, e Event) error
	// Summary 汇总某个主体的用量。
	//
	// ⚠️ **没有任何记录时返回零值,不返回 ErrNotFound** ——
	// 「还没用过」是合法答案,不是错误(L20)。
	Summary(ctx context.Context, subject string) (Summary, error)
	// Events 列出某个主体在 [since, until] 区间内的记录(按时刻升序,同刻按写入顺序)。
	//
	// ⚠️ **闭区间** —— 两端都算在内。
	// ⚠️ **零值边界 = 不限** —— since 零值表示「从最早开始」,until 零值表示「到最晚」(L18)。
	Events(ctx context.Context, subject string, since, until time.Time) ([]Event, error)
}

// normalizeTime 把时刻归一到 UTC 整秒。
//
// ⚠️ **统一口径** —— 存储层的时间列是整数秒。
// 内存实现若留着纳秒,两个实现就对不齐 ⇒「同一套用例跑两个实现」会失真(L17)。
func normalizeTime(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return t.UTC().Truncate(time.Second)
}

// normalizeEvent 把记录的时间字段归一到 UTC 整秒。
//
// ⚠️ **两个存储实现都在写入前归一** —— 与 internal/token 同一规矩。
func normalizeEvent(e Event) Event {
	e.At = normalizeTime(e.At)
	return e
}

// validate 检查一条记录是否合法。
func validate(e Event) error {
	if e.Subject == "" {
		return ErrInvalidEvent
	}
	if e.Images < 0 {
		return ErrInvalidEvent
	}
	return nil
}
