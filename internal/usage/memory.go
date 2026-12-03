package usage

import (
	"context"
	"sort"
	"sync"
	"time"
)

// MemoryStore 是 Store 的内存实现(测试用)。
type MemoryStore struct {
	mu     sync.Mutex
	events []Event
}

// ⚠️ 编译期断言:这个实现必须真的满足 Store —— 少一个方法要到换实现时才暴露。
var _ Store = (*MemoryStore)(nil)

// NewMemoryStore 造一个内存存储。
func NewMemoryStore() *MemoryStore { return &MemoryStore{} }

// Record 落一条用量记录。
func (m *MemoryStore) Record(ctx context.Context, e Event) error {
	if err := validate(e); err != nil {
		return err
	}
	// ⚠️ **写入前归一时间** —— 与 SQLite 实现保持同一口径。
	e = normalizeEvent(e)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append(m.events, e)
	return nil
}

// Summary 汇总某个主体的用量。
func (m *MemoryStore) Summary(ctx context.Context, subject string) (Summary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out Summary
	for _, e := range m.events {
		if e.Subject != subject {
			continue
		}
		out.Requests++
		if e.OK {
			out.Successes++
		} else {
			out.Failures++
		}
		out.Images += e.Images
	}
	return out, nil
}

// Events 列出某个主体在区间内的记录。
func (m *MemoryStore) Events(ctx context.Context, subject string, since, until time.Time) ([]Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// ⚠️ **查询边界也要归一到整秒** —— 与写入同一口径(L17),
	// 也与 SQLite 实现对齐(它对边界先 normalizeTime)。
	// ⚠️ 不归一 ⇒ 传入带纳秒的 since 时,两个实现会给出**不同结果**(L22)。
	if !since.IsZero() {
		since = normalizeTime(since)
	}
	if !until.IsZero() {
		until = normalizeTime(until)
	}
	out := []Event{}
	for _, e := range m.events {
		if e.Subject != subject {
			continue
		}
		if !since.IsZero() && e.At.Before(since) {
			continue
		}
		if !until.IsZero() && e.At.After(until) {
			continue
		}
		out = append(out, e)
	}
	// ⚠️ **稳定排序** —— 同一时刻的记录按**写入顺序**排,
	// 与 SQLite 的 ORDER BY at, id 同序(自增 id 就是写入顺序)。
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out, nil
}
