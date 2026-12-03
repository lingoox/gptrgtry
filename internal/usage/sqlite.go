package usage

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"time"

	// ⚠️ **空白导入** —— 只要它的 init 把 "sqlite" 驱动注册进 database/sql。
	//   与 internal/token/sqlite 用同一个驱动,不需要也不应该再注册一次。
	//
	// ⚠️ **不要具名导入** —— 本包不读驱动的扩展码
	//   (internal/token 具名导入是因为它要判 UNIQUE / PRIMARYKEY 冲突),
	//   这里用不上 ⇒ 具名导入会变成「导入未使用」的编译错误。
	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

// driverName 是 modernc 驱动注册的名字。
//
// ⚠️ **与 internal/token/sqlite 用同一个名字** —— modernc 的驱动在包 init 时
// 注册一次,两个包都用 "sqlite" 是正常的。
const driverName = "sqlite"

// DefaultDSN 是单机场景推荐的 DSN。
//
// ⚠️ 三个参数缺一不可(与 internal/token 同款):
//   - journal_mode(WAL):读写不互相阻塞;
//   - busy_timeout(5000):并发写时等锁而不是立刻报 "database is locked";
//   - _txlock=immediate:所有事务都是**写事务**,避免 SQLite 从事务升级到写锁时的 BUSY 死锁。
const DefaultDSN = "file:usage.db?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"

// SQLiteStore 是 Store 的 SQLite 实现。
type SQLiteStore struct {
	db *sql.DB
}

// ⚠️ 编译期断言:这个实现必须真的满足 Store。
var _ Store = (*SQLiteStore)(nil)

// OpenSQLite 打开(或创建)一个 SQLite 库,并把 schema 建好。
//
// dsn 为空时用 DefaultDSN;测试传 ":memory:"。
func OpenSQLite(dsn string) (*SQLiteStore, error) {
	if dsn == "" {
		dsn = DefaultDSN
	}
	db, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("打开 sqlite 库: %w", err)
	}
	// ⚠️ 单机场景下把连接数压到 1:SQLite 的写是整库串行的。
	//   ⚠️ `:memory:` 是**每连接一个独立库** ⇒ 连接数必须压到 1,
	//   否则同一个进程会连到好几个互不相干的空库。
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schemaSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("建表: %w", err)
	}
	return &SQLiteStore{db: db}, nil
}

// Close 关闭底层连接。
func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

// Record 落一条用量记录。
func (s *SQLiteStore) Record(ctx context.Context, e Event) error {
	if err := validate(e); err != nil {
		return err
	}
	// ⚠️ **写入前归一时间** —— 与内存实现保持同一口径。
	e = normalizeEvent(e)
	ok := 0
	if e.OK {
		ok = 1
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO usage_event (at, subject, images, ok, error_kind) VALUES (?, ?, ?, ?, ?)`,
		e.At.Unix(), e.Subject, e.Images, ok, e.ErrorKind)
	if err != nil {
		return fmt.Errorf("落用量: %w", err)
	}
	return nil
}

// Summary 汇总某个主体的用量。
func (s *SQLiteStore) Summary(ctx context.Context, subject string) (Summary, error) {
	var out Summary
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(ok), 0), COALESCE(SUM(images), 0) FROM usage_event WHERE subject = ?`,
		subject).Scan(&out.Requests, &out.Successes, &out.Images)
	if err != nil {
		return Summary{}, fmt.Errorf("汇总用量: %w", err)
	}
	// ⚠️ **失败数 = 总数 - 成功数** —— 不单独存一列,
	// 免得「成功数」与「失败数」两列可能对不上(那样摘要就自相矛盾了)。
	out.Failures = out.Requests - out.Successes
	return out, nil
}

// Events 列出某个主体在区间内的记录。
func (s *SQLiteStore) Events(ctx context.Context, subject string, since, until time.Time) ([]Event, error) {
	// ⚠️ **零值边界 = 不限** —— 用极值代替「无界」。
	lo, hi := int64(-1<<62), int64(1<<62)
	if !since.IsZero() {
		lo = normalizeTime(since).Unix()
	}
	if !until.IsZero() {
		hi = normalizeTime(until).Unix()
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT at, subject, images, ok, error_kind FROM usage_event
		 WHERE subject = ? AND at >= ? AND at <= ? ORDER BY at, id`, subject, lo, hi)
	if err != nil {
		return nil, fmt.Errorf("列用量: %w", err)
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
			return nil, fmt.Errorf("列用量: %w", err)
		}
		e.At = time.Unix(at, 0).UTC()
		e.Images = images
		e.OK = ok != 0
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("列用量: %w", err)
	}
	return out, nil
}
