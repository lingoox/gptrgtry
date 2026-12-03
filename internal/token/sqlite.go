package token

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"time"

	// ⚠️ **空导入** —— 它的 init 把 "sqlite" 驱动注册进 database/sql;
	//   本包只用驱动名,不用它的类型(不像 internal/pool/sqlite 要读它的错误码)。
	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

// driverName 是 modernc 驱动注册的名字。
//
// ⚠️ **与 internal/pool/sqlite 用同一个名字** —— modernc 的驱动在包 init 时
// 注册一次,两个包都用 "sqlite" 是正常的(不需要也不应该再注册一次)。
const driverName = "sqlite"

// DefaultDSN 是单机场景推荐的 DSN。
//
// ⚠️ 三个参数缺一不可:
//   - journal_mode(WAL):读写不互相阻塞;
//   - busy_timeout(5000):并发写时等锁而不是立刻报 "database is locked";
//   - _txlock=immediate:所有事务都是**写事务**,避免 SQLite 从事务升级到写锁时的 BUSY 死锁。
const DefaultDSN = "file:tokens.db?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"

// SQLiteStore 是 Store 的 SQLite 实现。
type SQLiteStore struct {
	db  *sql.DB
	now func() time.Time
}

// ⚠️ 编译期断言:这个实现必须真的满足 Store —— 少一个方法要到换实现时才暴露。
var _ Store = (*SQLiteStore)(nil)

// Option 是 Open 的选项。
type Option func(*SQLiteStore)

// WithClock 换掉「现在」的来源,供测试确定性地控制吊销时刻。
func WithClock(f func() time.Time) Option {
	return func(s *SQLiteStore) { s.now = f }
}

// OpenSQLite 打开(或创建)一个 SQLite 库,并把 schema 建好。
//
// dsn 为空时用 DefaultDSN;测试传 ":memory:"。
func OpenSQLite(dsn string, opts ...Option) (*SQLiteStore, error) {
	if dsn == "" {
		dsn = DefaultDSN
	}
	db, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("打开 sqlite 库: %w", err)
	}
	// ⚠️ 单机场景下把连接数压到 1:SQLite 的写是整库串行的。
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schemaSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("建表: %w", err)
	}
	s := &SQLiteStore{db: db, now: time.Now}
	for _, o := range opts {
		o(s)
	}
	return s, nil
}

// Close 关闭底层连接。
func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

// Create 落一条新令牌。
func (s *SQLiteStore) Create(ctx context.Context, t Token) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO access_token (id, name, secret_hash, created_at, revoked_at) VALUES (?, ?, ?, ?, ?)`,
		t.ID, t.Name, t.SecretHash, t.CreatedAt.Unix(), nullableTime(t.RevokedAt))
	if err != nil {
		return fmt.Errorf("落令牌: %w", err)
	}
	return nil
}

// GetByHash 按 secret 的哈希取令牌。
func (s *SQLiteStore) GetByHash(ctx context.Context, hash string) (Token, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, name, secret_hash, created_at, revoked_at FROM access_token WHERE secret_hash = ?`, hash)
	tok, err := scanToken(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Token{}, ErrNotFound
		}
		return Token{}, fmt.Errorf("取令牌: %w", err)
	}
	return tok, nil
}

// List 列出全部令牌(按创建时间升序,同刻按 id 排)。
func (s *SQLiteStore) List(ctx context.Context) ([]Token, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, secret_hash, created_at, revoked_at FROM access_token ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("列令牌: %w", err)
	}
	defer rows.Close()
	out := []Token{}
	for rows.Next() {
		tok, err := scanToken(rows)
		if err != nil {
			return nil, fmt.Errorf("列令牌: %w", err)
		}
		out = append(out, tok)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("列令牌: %w", err)
	}
	return out, nil
}

// Revoke 记下吊销时刻。
func (s *SQLiteStore) Revoke(ctx context.Context, id string, at time.Time) error {
	// ⚠️ **重复吊销不改时间** —— 第一次吊销的时刻才是「失效时刻」;
	//   所以这里只在 revoked_at 还是 NULL 时才写。
	res, err := s.db.ExecContext(ctx,
		`UPDATE access_token SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, at.Unix(), id)
	if err != nil {
		return fmt.Errorf("吊销令牌: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("吊销令牌: %w", err)
	}
	if n == 0 {
		// 没改到行 ⇒ 要么不存在,要么早就吊销了。
		var exists int
		err = s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM access_token WHERE id = ?`, id).Scan(&exists)
		if err != nil {
			return fmt.Errorf("吊销令牌: %w", err)
		}
		if exists == 0 {
			return ErrNotFound
		}
	}
	return nil
}

// scanner 是 *sql.Row 与 *sql.Rows 的公共部分。
type scanner interface {
	Scan(dest ...any) error
}

// scanToken 把一行扫成 Token。
func scanToken(sc scanner) (Token, error) {
	var (
		tok       Token
		createdAt int64
		revokedAt sql.NullInt64
	)
	if err := sc.Scan(&tok.ID, &tok.Name, &tok.SecretHash, &createdAt, &revokedAt); err != nil {
		return Token{}, err
	}
	tok.CreatedAt = time.Unix(createdAt, 0).UTC()
	if revokedAt.Valid {
		tok.RevokedAt = time.Unix(revokedAt.Int64, 0).UTC()
	}
	return tok, nil
}

// nullableTime 把零值时间转成 SQL NULL。
//
// ⚠️ **零值 ⇒ NULL** —— 「没吊销」和「吊销于 1970-01-01」是两回事。
func nullableTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.Unix()
}
