// 本文件是用量库(Store)的 Postgres 实现。
//
// ⚠️ **为什么它是「照抄 SQLite 版」而不是重新设计** ——
// 用量库的语义(失败数 = 总数 - 成功数、零值边界 = 不限、时间归一到 UTC 整秒)
// 在两套实现里必须**逐字一致**:
// 同一套契约套件(usage_test.go 的 runStoreSuite)要跑两个实现,
// 任何一处语义漂移都会让套件失真 —— 而失真比「跑不起来」更危险。
// ⇒ 本文件 = internal/usage/sqlite.go + 一张方言差异表(见各处 ⚠️ 标注)。
//
// ⚠️ **真正要紧的方言差异只有三处**:
//  1. 驱动:modernc.org/sqlite → pgx 的 stdlib 适配器;
//  2. 占位符:`?` → `$1, $2, …`(按出现顺序编号);
//  3. 自增主键:SQLite 的 `INTEGER PRIMARY KEY AUTOINCREMENT`
//     → Postgres 的 `BIGINT GENERATED ALWAYS AS IDENTITY`。
//
// ⚠️ **时间口径与 SQLite 侧完全相同** —— 时间列一律是**整数秒**(UNIX 时间戳)
// ⇒ 两套实现读回的时刻完全相等。
//
// ⚠️ **DSN 里有口令 ⇒ DSN 一个字都不许进错误文本** —— 走 internal/pgdsn。

package usage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"gptrgtry/internal/pgdsn"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// pgDriverName 是 pgx 的 stdlib 适配器注册的名字。
//
// ⚠️ **为什么用 stdlib 适配器而不是原生 pgx** ——
// 现有的接缝是 `*sql.DB`;pgx 的 stdlib 适配器让 `*sql.DB` **照常满足**它
// ⇒ 存储层的代码结构与 SQLite 侧**逐字相同**
// ⇒ 两套实现的差异被压到「方言」这一个维度里。
//
// ⚠️ **名字不能与 SQLite 侧的 driverName 撞** —— 同一个包里两个 const。
const pgDriverName = "pgx"

// DefaultPostgresDSN 是单机/开发场景推荐的 Postgres DSN。
//
// ⚠️ **这里不带口令** —— DSN 是配置,不是凭据。
// 生产环境的口令走环境变量(PGPASSWORD)或运维注入的配置文件,绝不许写进代码。
const DefaultPostgresDSN = "postgres://postgres@127.0.0.1:5432/gptrgtry?sslmode=disable"

// postgresSchemaStatements 是用量表的建表/建索引语句(Postgres 方言)。
//
// ⚠️ **写在 Go 文件里,不动 internal/usage/schema.sql** ——
//
//	SQLite 版的建表语句是那个文件(一个字都不许动),
//	Postgres 版的**列完全一样**,只把 `INTEGER PRIMARY KEY AUTOINCREMENT`
//	换成 `BIGINT GENERATED ALWAYS AS IDENTITY`。
//
// ⚠️ **时间列一律 BIGINT(UNIX 秒)** —— 与 SQLite 侧同一个口径。
//
// ⚠️ **DDL 一条一条 Exec** —— 与 internal/pool/postgres 的做法保持一致:
//
//	不依赖 pgx 的执行模式细节,而且错误能定位到**是哪一条 DDL**。
var postgresSchemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS usage_event (
  id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  at         BIGINT   NOT NULL,
  subject    TEXT     NOT NULL,
  images     INTEGER  NOT NULL,
  ok         INTEGER  NOT NULL,
  error_kind TEXT     NOT NULL
)`,
	`CREATE INDEX IF NOT EXISTS usage_event_subject_at ON usage_event (subject, at)`,
}

// PostgresStore 是 Store 的 Postgres 实现。
type PostgresStore struct {
	db *sql.DB
	// dsn 留着是为了**每个错误路径都能脱敏** —— DSN 里有口令。
	dsn string
}

// ⚠️ 编译期断言:这个实现必须真的满足 Store。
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

// applyPostgresSchema 把建表/建索引语句一条一条执行掉。
//
// ⚠️ **一条一条 Exec** —— 错误能定位到**是哪一条 DDL**,且不依赖驱动细节。
func applyPostgresSchema(db *sql.DB, dsn string) error {
	for _, stmt := range postgresSchemaStatements {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("建表/建索引: %w", pgdsn.Scrub(dsn, err))
		}
	}
	return nil
}

// Close 关闭底层连接。
func (s *PostgresStore) Close() error {
	return s.db.Close()
}

// Record 落一条用量记录。
func (s *PostgresStore) Record(ctx context.Context, e Event) error {
	if err := validate(e); err != nil {
		return err
	}
	// ⚠️ **写入前归一时间** —— 与内存实现保持同一口径。
	e = normalizeEvent(e)
	ok := 0
	if e.OK {
		ok = 1
	}
	// ⚠️ **占位符按出现顺序编号** —— `$1` 是 at、`$2` 是 subject、`$3` 是 images、
	//   `$4` 是 ok、`$5` 是 error_kind ⇒ 与下面的参数表**一一对应**。
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO usage_event (at, subject, images, ok, error_kind) VALUES ($1, $2, $3, $4, $5)`,
		e.At.Unix(), e.Subject, e.Images, ok, e.ErrorKind)
	if err != nil {
		return fmt.Errorf("落用量: %w", pgdsn.Scrub(s.dsn, err))
	}
	return nil
}

// Summary 汇总某个主体的用量。
func (s *PostgresStore) Summary(ctx context.Context, subject string) (Summary, error) {
	var out Summary
	// ⚠️ **COALESCE(SUM(ok), 0) 照抄** —— Postgres 有 COALESCE,
	//   空集合时 SUM 返回 NULL,COALESCE 把它变成 0。
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(ok), 0), COALESCE(SUM(images), 0) FROM usage_event WHERE subject = $1`,
		subject).Scan(&out.Requests, &out.Successes, &out.Images)
	if err != nil {
		return Summary{}, fmt.Errorf("汇总用量: %w", pgdsn.Scrub(s.dsn, err))
	}
	// ⚠️ **失败数 = 总数 - 成功数** —— 不单独存一列,
	// 免得「成功数」与「失败数」两列可能对不上(那样摘要就自相矛盾了)。
	out.Failures = out.Requests - out.Successes
	return out, nil
}

// Events 列出某个主体在区间内的记录。
func (s *PostgresStore) Events(ctx context.Context, subject string, since, until time.Time) ([]Event, error) {
	// ⚠️ **零值边界 = 不限** —— 用极值代替「无界」。
	lo, hi := int64(-1<<62), int64(1<<62)
	if !since.IsZero() {
		lo = normalizeTime(since).Unix()
	}
	if !until.IsZero() {
		hi = normalizeTime(until).Unix()
	}
	// ⚠️ **占位符**:`$1` 是 subject、`$2` 是 lo、`$3` 是 hi。
	//
	// ⚠️ **ORDER BY at, id** —— PG 的 id 是 IDENTITY ⇒ 同刻的记录按写入顺序排
	//   ⇒ 顺序语义与 SQLite 侧一致。
	rows, err := s.db.QueryContext(ctx,
		`SELECT at, subject, images, ok, error_kind FROM usage_event
		 WHERE subject = $1 AND at >= $2 AND at <= $3 ORDER BY at, id`, subject, lo, hi)
	if err != nil {
		return nil, fmt.Errorf("列用量: %w", pgdsn.Scrub(s.dsn, err))
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var (
			e      Event
			at     int64
			images int
			ok     int
		)
		if err := rows.Scan(&at, &e.Subject, &images, &ok, &e.ErrorKind); err != nil {
			return nil, fmt.Errorf("列用量: %w", pgdsn.Scrub(s.dsn, err))
		}
		e.At = time.Unix(at, 0).UTC()
		e.Images = images
		e.OK = ok != 0
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("列用量: %w", pgdsn.Scrub(s.dsn, err))
	}
	return out, nil
}
