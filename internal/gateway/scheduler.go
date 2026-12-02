package gateway

import (
	"errors"

	"gptrgtry/internal/pool"
)

// DefaultMaxCandidates 是每次取号最多看多少个候选账号。
//
// ⚠️ **必须有界** —— pool.SchedulerOptions.MaxCandidates <= 0 的含义是「不限」,
// 而候选预算无界时,「不可用的号不会吃掉取号预算」这个效应显现不出来
// (P3-9 账本 M317)⇒ 隔离保证就只剩 claimAccount 那道 SQL 守卫兜着。
const DefaultMaxCandidates = 50

// NewScheduler 造账号池的调度器 —— **网关与 pool 的唯一接线点**。
//
// ⚠️ **403 阈值与嫌疑窗口只从 pool.ForbiddenPolicy 来** —— 这里 Apply 一次,
// 网关别处**不许**再出现字面量 3(P4-1 卡片「坑」第 1 条)。
//
// ⚠️ MaxCandidates <= 0 ⇒ 填 DefaultMaxCandidates(有界)。
func NewScheduler(store pool.Store, opts pool.SchedulerOptions, policy pool.ForbiddenPolicy) (*pool.Scheduler, error) {
	if store == nil {
		return nil, errors.New("没有账号池存储层")
	}
	if err := policy.Apply(&opts); err != nil {
		return nil, err
	}
	if opts.MaxCandidates <= 0 {
		opts.MaxCandidates = DefaultMaxCandidates
	}
	return pool.NewScheduler(store, opts), nil
}
