// Package token 定义「对外访问令牌」的领域模型与存储契约。
//
// ⚠️ 为什么单独一个包:令牌**不是账号**(账号在 internal/pool),
// 但它要落库、要跨节点共享(P5-1)⇒ 先定接口再定实现,换实现不重写网关。
//
// ⚠️ **明文只在创建那一刻存在一次** —— 存储里只有 SHA-256 哈希。
package token

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// IDPrefix 是令牌 id 的固定前缀。
//
// ⚠️ **必须是固定前缀** —— P4-4 的白名单把「不像 IP 的条目」当精确身份,
// 而含 "/" 的条目会被当网段 ⇒ id **不许含斜杠**、**不许长得像 IP**。
const IDPrefix = "tok_"

// idBytes 是 id 随机部分的字节数(16 个 hex = 64 位)。
const idBytes = 8

// secretBytes 是 secret 的随机字节数(256 位)。
const secretBytes = 32

// 令牌相关的 sentinel 错误。
//
// ⚠️ **一个都不能带凭据** —— 尤其不能带 secret 或哈希。
var (
	// ErrNotFound 令牌不存在。
	ErrNotFound = errors.New("令牌不存在")
	// ErrRevoked 令牌已被吊销。
	ErrRevoked = errors.New("令牌已被吊销")
)

// Token 是一个对外访问令牌。
//
// ⚠️ **这里只有哈希,没有明文** —— 明文只在创建那一刻返回一次。
type Token struct {
	// ID 是公开标识(tok_xxx)—— 进白名单、进用量统计。
	ID string
	// Name 是人类可读的标签;**不参与鉴权**。
	Name string
	// SecretHash 是 secret 的 SHA-256 十六进制。
	SecretHash string
	// CreatedAt 是创建时刻。
	CreatedAt time.Time
	// RevokedAt 是吊销时刻;零值 = 没吊销。
	RevokedAt time.Time
}

// Revoked 判断这个令牌是否已吊销。
func (t Token) Revoked() bool { return !t.RevokedAt.IsZero() }

// Store 是令牌存储的契约。
//
// ⚠️ 接口里**不出现实现专有的类型**(不出现 *sql.DB、不出现 []byte、不出现 SQL 字符串)
// ⇒ 分布式阶段换 Postgres 时不用重写网关。
type Store interface {
	// Create 落一条新令牌;id 或 secret_hash 撞了返回错误。
	Create(ctx context.Context, t Token) error
	// GetByHash 按 secret 的哈希取令牌;没有返回 ErrNotFound。
	GetByHash(ctx context.Context, hash string) (Token, error)
	// List 列出全部令牌(按创建时间升序,同刻按 id 排)。
	List(ctx context.Context) ([]Token, error)
	// Revoke 记下吊销时刻;令牌不存在返回 ErrNotFound。
	Revoke(ctx context.Context, id string, at time.Time) error
}

// NewID 造一个令牌 id。
//
// ⚠️ **用 crypto/rand** —— math/rand 的序列可预测 ⇒ 别人能猜到别人的 id。
func NewID() (string, error) {
	b := make([]byte, idBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("生成令牌 id 失败")
	}
	return IDPrefix + hex.EncodeToString(b), nil
}

// NewSecret 造一个令牌明文 secret。
//
// ⚠️ **base64url 无 padding** —— 免得它带上 "=" / "+" / "/" 这类在 HTTP 头里惹事的字符。
func NewSecret() (string, error) {
	b := make([]byte, secretBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("生成令牌 secret 失败")
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashSecret 算 secret 的哈希。
//
// ⚠️ **SHA-256 就够,不要慢哈希** —— secret 本身是 256 位随机串,
// argon2/bcrypt 是为「人选的弱口令」设计的;在这里慢哈希只会把**每个请求**拖慢,
// 而且查表要用确定性哈希,慢哈希的盐会让它没法当索引用。
func HashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// Service 是令牌的服务面。
type Service struct {
	store Store
	now   func() time.Time
}

// NewService 造令牌服务。
func NewService(store Store, now func() time.Time) (*Service, error) {
	if store == nil {
		return nil, errors.New("令牌服务没有存储")
	}
	if now == nil {
		now = time.Now
	}
	return &Service{store: store, now: now}, nil
}

// Create 造一个新令牌。
//
// ⚠️ **明文只在这里出现一次** —— 返回给调用方之后,存储里只剩哈希。
func (s *Service) Create(ctx context.Context, name string) (Token, string, error) {
	id, err := NewID()
	if err != nil {
		return Token{}, "", err
	}
	secret, err := NewSecret()
	if err != nil {
		return Token{}, "", err
	}
	tok := Token{
		ID:         id,
		Name:       name,
		SecretHash: HashSecret(secret),
		CreatedAt:  s.now(),
	}
	if err := s.store.Create(ctx, tok); err != nil {
		return Token{}, "", err
	}
	return tok, secret, nil
}

// Revoke 吊销一个令牌。
//
// ⚠️ **吊销是即时的** —— 查得到但已吊销 ⇒ Resolve 返回 ErrRevoked。
func (s *Service) Revoke(ctx context.Context, id string) error {
	if id == "" {
		return ErrNotFound
	}
	return s.store.Revoke(ctx, id, s.now())
}

// List 列出全部令牌。
func (s *Service) List(ctx context.Context) ([]Token, error) {
	return s.store.List(ctx)
}

// Resolve 按明文 secret 解析出令牌。
//
// ⚠️ **吊销后立刻失效** —— 查得到但已吊销 ⇒ ErrRevoked。
func (s *Service) Resolve(ctx context.Context, secret string) (Token, error) {
	if secret == "" {
		return Token{}, ErrNotFound
	}
	tok, err := s.store.GetByHash(ctx, HashSecret(secret))
	if err != nil {
		return Token{}, err
	}
	if tok.Revoked() {
		return Token{}, ErrRevoked
	}
	return tok, nil
}
