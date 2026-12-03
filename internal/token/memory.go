package token

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"
)

// MemoryStore 是令牌存储的**内存实现**。
//
// ⚠️ **只给测试用** —— 进程一退就没了;生产用 SQLite 实现。
// 但它不是「假实现」:它与 SQLite 实现**共用同一套用例**(token_test.go 里表驱动)。
type MemoryStore struct {
	mu sync.RWMutex
	// byID 是 id ⇒ 令牌。
	byID map[string]Token
	// byHash 是 secret 哈希 ⇒ id。
	byHash map[string]string
}

// NewMemoryStore 造一个空的内存存储。
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		byID:   make(map[string]Token),
		byHash: make(map[string]string),
	}
}

// Create 落一条新令牌。
func (m *MemoryStore) Create(ctx context.Context, t Token) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.byID[t.ID]; ok {
		return errors.New("令牌 id 已存在")
	}
	if _, ok := m.byHash[t.SecretHash]; ok {
		return errors.New("令牌 secret 哈希已存在")
	}
	m.byID[t.ID] = t
	m.byHash[t.SecretHash] = t.ID
	return nil
}

// GetByHash 按 secret 的哈希取令牌。
func (m *MemoryStore) GetByHash(ctx context.Context, hash string) (Token, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.byHash[hash]
	if !ok {
		return Token{}, ErrNotFound
	}
	return m.byID[id], nil
}

// List 列出全部令牌(按创建时间升序,同刻按 id 排)。
func (m *MemoryStore) List(ctx context.Context) ([]Token, error) {
	m.mu.RLock()
	out := make([]Token, 0, len(m.byID))
	for _, t := range m.byID {
		out = append(out, t)
	}
	m.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

// Revoke 记下吊销时刻。
func (m *MemoryStore) Revoke(ctx context.Context, id string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.byID[id]
	if !ok {
		return ErrNotFound
	}
	// ⚠️ **重复吊销不改时间** —— 第一次吊销的时刻才是「失效时刻」。
	if !t.RevokedAt.IsZero() {
		return nil
	}
	t.RevokedAt = at
	m.byID[id] = t
	return nil
}
