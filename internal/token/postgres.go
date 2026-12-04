// 本文件是令牌库(Store)的 Postgres 实现。
//
// ⚠️ **为什么它是「照抄 SQLite 版」而不是重新设计** ——
// 令牌库的语义(只存哈希、写入前归一时间、重复吊销不改时刻、撞 id 与撞哈希
// 都给同一个 sentinel)在两套实现里必须**逐字一致**:
// 同一套契约套件(token_test.go 的 runStoreSuite)要跑两个实现,
// 任何一处语义漂移都会让套件失真 —— 而失真比「跑不起来」更危险。
// ⇒ 本文件 = internal/token/sqlite.go + 一张方言差异表(见各处 ⚠️ 标注)。
//
// ⚠️ **真正要紧的方言差异只有三处**:
//  1. 驱动:modernc.org/sqlite → pgx 的 stdlib 适配器;
//  2. 占位符:`?` → `$1, $2, …`(按出现顺序编号);
//  3. 唯一性冲突:msqlite.Error → pgconn.PgError(见 isPGUniqueViolation)。
//
// ⚠️ **时间口径与 SQLite 侧完全相同** —— 「现在」来自 Go 的时钟,
// 时间列一律是**整数秒**(UNIX 时间戳)⇒ 两套实现读回的时刻完全相等。
//
// ⚠️ **DSN 里有口令 ⇒ DSN 一个字都不许进错误文本** —— 走 internal/pgdsn。

package token

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"gptrgtry/internal/pgdsn"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// pgDriverName 是 pgx 的 stdlib 适配器注册的名字。
//
// ⚠️ **为什么用 stdlib 适配器而不是原生 pgx** ——
// 现有的 querier 接缝是 `*sql.DB` 的公共部分;
// pgx 的 stdlib 适配器让 `*sql.DB` **照常满足**它 ⇒ 存储层的代码结构
// 与 SQLite 侧**逐字相同** ⇒ 两套实现的差异被压到「方言」这一个维度里。
//
// ⚠️ **名字不能与 SQLite 侧的 driverName 撞** —— 同一个包里两个 const。
const pgDriverName = "pgx"

// DefaultPostgresDSN 是单机/开发场景推荐的 Postgres DSN。
//
// ⚠️ **这里不带口令** —— DSN 是配置,不是凭据。
// 生产环境的口令走环境变量(PGPASSWORD)或运维注入的配置文件,绝不许写进代码。
const DefaultPostgresDSN = "postgres://postgres@127.0.0.1:5432/gptrgtry?sslmode=disable"

// pgUniqueViolation 是 Postgres 的 unique_violation SQLSTATE。
//
// ⚠️ **方言差异第 5 条** —— SQLite 侧比的是 `msqlite.Error.Code()&0xff == 19`
// 再看扩展码(1555 / 2067),这里比的是 SQLSTATE 字符串 "23505"。
const pgUniqueViolation = "23505"

// postgresSchemaStatements 是令牌表的建表语句(Postgres 方言)。
//
// ⚠️ **写在 Go 文件里,不动 internal/token/schema.sql** ——
//
//	SQLite 版的建表语句是那个文件(一个字都不许动),
//	Postgres 版的**列完全一样**,只把 INTEGER 换成 BIGINT。
//
// ⚠️ **时间列一律 BIGINT(UNIX 秒)** —— 与 SQLite 侧同一个口径
//
//	(两套实现的时间口径必须一致,否则同一套用例跑两个实现会失真)。
//
// ⚠️ **DDL 一条一条 Exec** —— 与 internal/pool/postgres 的做法保持一致:
//
//	不依赖 pgx 的执行模式细节,而且错误能定位到**是哪一条 DDL**。
var postgresSchemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS access_token (
  id          TEXT   PRIMARY KEY,
  name        TEXT   NOT NULL,
  secret_hash TEXT   NOT NULL UNIQUE,
  created_at  BIGINT NOT NULL,
  revoked_at  BIGINT
)`,
}

// PostgresStore 是 Store 的 Postgres 实现。
type PostgresStore struct {
	db *sql.DB
	// dsn 留着是为了**每个错误路径都能脱敏** —— DSN 里有口令。
	dsn string
}

// ⚠️ 编译期断言:这个实现必须真的满足 Store —— 少一个方法要到换实现时才暴露。
var _ Store = (*PostgresStore)(nil)

// OpenPostgres 打开一个 Postgres 库,并把 schema 建好。
//
// ⚠️ **dsn 为空时用 DefaultPostgresDSN**;测试传 GOPTRGTRY_TEST_PG_DSN 里的 DSN。
//
// ⚠️ **dsn 里有口令 ⇒ DSN 一个字都不许进错误文本**(见 pgdsn.Scrub)。
func OpenPostgres(dsn string) (*PostgresStore, error) {
	if dsn == "" {
		dsn = DefaultPostgresDSN
	}
	db, err := sql.Open(pgDriverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("打开 postgres 库: %w", pgdsn.Scrub(dsn, err))
	}
	// ⚠️ **不设连接数上限** —— 与 SQLite 侧相反:
	//   SQLite 的写是整库串行的,Postgres 天生多连接并发
	//   ⇒ 压到 1 反而把并发能力废掉了。
	//
	// ⚠️ **DDL 一条一条 Exec** —— 见 postgresSchemaStatements 的注释。
	if err := applyPostgresSchema(db, dsn); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &PostgresStore{db: db, dsn: dsn}, nil
}

// applyPostgresSchema 把建表语句一条一条执行掉。
//
// ⚠️ **一条一条 Exec** —— 错误能定位到**是哪一条 DDL**,且不依赖驱动细节。
func applyPostgresSchema(db *sql.DB, dsn string) error {
	for _, stmt := range postgresSchemaStatements {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("建表: %w", pgdsn.Scrub(dsn, err))
		}
	}
	return nil
}

// Close 关闭底层连接。
func (s *PostgresStore) Close() error {
	return s.db.Close()
}

// Create 落一条新令牌。
func (s *PostgresStore) Create(ctx context.Context, t Token) error {
	// ⚠️ **存储层也拒收明文** —— 只靠 Service.Create 算哈希是不够的:
	//   Store 是导出接口,直接调它的代码可能把明文 secret 写进库。
	if !isSecretHash(t.SecretHash) {
		return ErrInvalidSecretHash
	}
	// ⚠️ **写入前归一时间** —— 与内存实现保持同一口径。
	t = normalizeToken(t)
	// ⚠️ **占位符按出现顺序编号** —— `$1` 是 id、`$2` 是 name、`$3` 是 secret_hash、
	//   `$4` 是 created_at、`$5` 是 revoked_at ⇒ 与下面的参数表**一一对应**。
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO access_token (id, name, secret_hash, created_at, revoked_at) VALUES ($1, $2, $3, $4, $5)`,
		t.ID, t.Name, t.SecretHash, t.CreatedAt.Unix(), nullableTime(t.RevokedAt))
	if err != nil {
		// ⚠️ **撞 id / 撞 secret_hash ⇒ 同一个 sentinel** ——
		//   内存实现也返回 ErrDuplicate,换存储实现不该换语义。
		if isPGUniqueViolation(err) {
			return fmt.Errorf("%w: %w", ErrDuplicate, pgdsn.Scrub(s.dsn, err))
		}
		return fmt.Errorf("落令牌: %w", pgdsn.Scrub(s.dsn, err))
	}
	return nil
}

// GetByHash 按 secret 的哈希取令牌。
func (s *PostgresStore) GetByHash(ctx context.Context, hash string) (Token, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, name, secret_hash, created_at, revoked_at FROM access_token WHERE secret_hash = $1`, hash)
	tok, err := scanToken(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Token{}, ErrNotFound
		}
		return Token{}, fmt.Errorf("取令牌: %w", pgdsn.Scrub(s.dsn, err))
	}
	return tok, nil
}

// List 列出全部令牌(按创建时间升序,同刻按 id 排)。
func (s *PostgresStore) List(ctx context.Context) ([]Token, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, secret_hash, created_at, revoked_at FROM access_token ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("列令牌: %w", pgdsn.Scrub(s.dsn, err))
	}
	defer rows.Close()
	out := []Token{}
	for rows.Next() {
		tok, err := scanToken(rows)
		if err != nil {
			return nil, fmt.Errorf("列令牌: %w", pgdsn.Scrub(s.dsn, err))
		}
		out = append(out, tok)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("列令牌: %w", pgdsn.Scrub(s.dsn, err))
	}
	return out, nil
}

// Revoke 记下吊销时刻。
func (s *PostgresStore) Revoke(ctx context.Context, id string, at time.Time) error {
	// ⚠️ **零值时刻会让吊销静默失效** —— 零值会写成 NULL = 令牌没被吊销,
	//   却返回 nil(成功)⇒ 调用方拿到「假成功」。
	//   与内存实现一致:宁可报错,也不给假成功。
	if at.IsZero() {
		return ErrInvalidTime
	}
	// ⚠️ **写入前归一时间** —— 与内存实现保持同一口径。
	at = normalizeTime(at)
	// ⚠️ **重复吊销不改时间** —— 第一次吊销的时刻才是「失效时刻」;
	//   所以这里只在 revoked_at 还是 NULL 时才写。
	// ⚠️ **占位符**:`$1` 是 revoked_at、`$2` 是 id。
	res, err := s.db.ExecContext(ctx,
		`UPDATE access_token SET revoked_at = $1 WHERE id = $2 AND revoked_at IS NULL`, at.Unix(), id)
	if err != nil {
		return fmt.Errorf("吊销令牌: %w", pgdsn.Scrub(s.dsn, err))
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("吊销令牌: %w", pgdsn.Scrub(s.dsn, err))
	}
	if n == 0 {
		// 没改到行 ⇒ 要么不存在,要么早就吊销了。
		// ⚠️ **这是另一条语句** ⇒ 占位符重新从 `$1` 起编。
		var exists int
		err = s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM access_token WHERE id = $1`, id).Scan(&exists)
		if err != nil {
			return fmt.Errorf("吊销令牌: %w", pgdsn.Scrub(s.dsn, err))
		}
		if exists == 0 {
			return ErrNotFound
		}
	}
	return nil
}

// isPGUniqueViolation 判断 err 是不是「id 主键撞了」或「secret_hash 撞了」。
//
// ⚠️ **方言差异第 5 条** —— SQLite 侧比的是扩展码(1555 / 2067),
// 这里比的是 SQLSTATE `23505`(unique_violation)。
//
// ⚠️ **只比 unique_violation** —— NOT NULL、CHECK 之类的约束冲突
//
//	**不是**「令牌已存在」,不能被算进去。
func isPGUniqueViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == pgUniqueViolation
}
