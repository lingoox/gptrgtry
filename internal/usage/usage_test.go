package usage

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

// baseTime 是用例里的基准时刻(UTC 整秒)。
var baseTime = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

// runStoreSuite 是「内存实现 + SQLite 实现」**共跑**的用例套。
//
// ⚠️ **两个实现必须跑同一套用例** —— 换实现不换语义(L16)。
func runStoreSuite(t *testing.T, newStore func(t *testing.T) Store) {
	t.Helper()
	ctx := context.Background()

	t.Run("记一次成功请求", func(t *testing.T) {
		s := newStore(t)
		if err := s.Record(ctx, Event{At: baseTime, Subject: "tok_a", Images: 2, OK: true}); err != nil {
			t.Fatalf("落记录: %v", err)
		}
		got, err := s.Summary(ctx, "tok_a")
		if err != nil {
			t.Fatalf("汇总: %v", err)
		}
		if got.Requests != 1 || got.Successes != 1 || got.Failures != 0 || got.Images != 2 {
			t.Fatalf("摘要 = %+v,想要 {1 1 0 2}", got)
		}
	})

	t.Run("记一次失败请求", func(t *testing.T) {
		s := newStore(t)
		if err := s.Record(ctx, Event{At: baseTime, Subject: "tok_a", Images: 0, OK: false, ErrorKind: "upstream_error"}); err != nil {
			t.Fatalf("落记录: %v", err)
		}
		got, err := s.Summary(ctx, "tok_a")
		if err != nil {
			t.Fatalf("汇总: %v", err)
		}
		if got.Requests != 1 || got.Successes != 0 || got.Failures != 1 || got.Images != 0 {
			t.Fatalf("摘要 = %+v,想要 {1 0 1 0}", got)
		}
	})

	t.Run("按张数记不是按请求数记", func(t *testing.T) {
		s := newStore(t)
		// n=3 ⇒ 一个请求、三张图。
		if err := s.Record(ctx, Event{At: baseTime, Subject: "tok_a", Images: 3, OK: true}); err != nil {
			t.Fatalf("落记录: %v", err)
		}
		got, err := s.Summary(ctx, "tok_a")
		if err != nil {
			t.Fatalf("汇总: %v", err)
		}
		if got.Requests != 1 {
			t.Fatalf("请求数 = %d,想要 1", got.Requests)
		}
		if got.Images != 3 {
			t.Fatalf("消耗额 = %d,想要 3(按张数记)", got.Images)
		}
	})

	t.Run("主体之间不串", func(t *testing.T) {
		s := newStore(t)
		if err := s.Record(ctx, Event{At: baseTime, Subject: "tok_a", Images: 2, OK: true}); err != nil {
			t.Fatalf("落记录: %v", err)
		}
		if err := s.Record(ctx, Event{At: baseTime, Subject: "tok_b", Images: 5, OK: true}); err != nil {
			t.Fatalf("落记录: %v", err)
		}
		got, err := s.Summary(ctx, "tok_a")
		if err != nil {
			t.Fatalf("汇总: %v", err)
		}
		if got.Requests != 1 || got.Images != 2 {
			t.Fatalf("tok_a 的摘要 = %+v,想要 {1 1 0 2}", got)
		}
	})

	t.Run("没有任何记录时给零值", func(t *testing.T) {
		s := newStore(t)
		got, err := s.Summary(ctx, "tok_never")
		if err != nil {
			t.Fatalf("汇总不该报错: %v", err)
		}
		if got != (Summary{}) {
			t.Fatalf("摘要 = %+v,想要零值", got)
		}
	})

	t.Run("空主体与负张数都不许落", func(t *testing.T) {
		s := newStore(t)
		if err := s.Record(ctx, Event{At: baseTime, Subject: "", Images: 1, OK: true}); !errors.Is(err, ErrInvalidEvent) {
			t.Fatalf("空主体的错误 = %v,想要 ErrInvalidEvent", err)
		}
		if err := s.Record(ctx, Event{At: baseTime, Subject: "tok_a", Images: -1, OK: true}); !errors.Is(err, ErrInvalidEvent) {
			t.Fatalf("负张数的错误 = %v,想要 ErrInvalidEvent", err)
		}
	})

	t.Run("时间窗口是闭区间且只返回本主体", func(t *testing.T) {
		s := newStore(t)
		for i, at := range []time.Time{baseTime, baseTime.Add(time.Minute), baseTime.Add(2 * time.Minute)} {
			if err := s.Record(ctx, Event{At: at, Subject: "tok_a", Images: 1, OK: true}); err != nil {
				t.Fatalf("落记录 %d: %v", i, err)
			}
		}
		if err := s.Record(ctx, Event{At: baseTime, Subject: "tok_b", Images: 1, OK: true}); err != nil {
			t.Fatalf("落记录: %v", err)
		}
		got, err := s.Events(ctx, "tok_a", baseTime, baseTime.Add(time.Minute))
		if err != nil {
			t.Fatalf("列记录: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("闭区间内的记录数 = %d,想要 2", len(got))
		}
		got, err = s.Events(ctx, "tok_a", baseTime.Add(time.Minute), baseTime.Add(time.Minute))
		if err != nil {
			t.Fatalf("列记录: %v", err)
		}
		if len(got) != 1 {
			t.Fatalf("单点窗口的记录数 = %d,想要 1", len(got))
		}
		got, err = s.Events(ctx, "tok_a", time.Time{}, time.Time{})
		if err != nil {
			t.Fatalf("列记录: %v", err)
		}
		if len(got) != 3 {
			t.Fatalf("不限窗口的记录数 = %d,想要 3(另一个主体不该算进来)", len(got))
		}
	})

	t.Run("时刻归一到 UTC 整秒", func(t *testing.T) {
		s := newStore(t)
		at := baseTime.Add(500 * time.Millisecond)
		if err := s.Record(ctx, Event{At: at, Subject: "tok_a", Images: 1, OK: true}); err != nil {
			t.Fatalf("落记录: %v", err)
		}
		got, err := s.Events(ctx, "tok_a", time.Time{}, time.Time{})
		if err != nil {
			t.Fatalf("列记录: %v", err)
		}
		if len(got) != 1 {
			t.Fatalf("记录数 = %d,想要 1", len(got))
		}
		if !got[0].At.Equal(baseTime) {
			t.Fatalf("读回的时刻 = %v,想要 %v(UTC 整秒)", got[0].At, baseTime)
		}
		if got[0].At.Location() != time.UTC {
			t.Fatalf("读回的时刻时区 = %v,想要 UTC", got[0].At.Location())
		}
	})

	t.Run("亚秒级边界与另一个实现对齐", func(t *testing.T) {
		s := newStore(t)
		if err := s.Record(ctx, Event{At: baseTime, Subject: "tok_a", Images: 1, OK: true}); err != nil {
			t.Fatalf("落记录: %v", err)
		}
		// ⚠️ **边界带纳秒** —— 归一到整秒后,baseTime 这一条**要算进来**。
		// ⚠️ 这条用例是「两个实现同一语义」的守门人(L16/L22):
		// 内存实现若拿原始 since 直接比,这里就会少一条 ⇒ 与 SQLite 不一致。
		got, err := s.Events(ctx, "tok_a", baseTime.Add(500*time.Millisecond), time.Time{})
		if err != nil {
			t.Fatalf("列记录: %v", err)
		}
		if len(got) != 1 {
			t.Fatalf("亚秒边界内的记录数 = %d,想要 1(边界要先归一到整秒)", len(got))
		}
	})
}

// TestMemoryStore 跑共享用例套(内存实现)。
func TestMemoryStore(t *testing.T) {
	runStoreSuite(t, func(t *testing.T) Store {
		return NewMemoryStore()
	})
}

// TestSQLiteStore 跑共享用例套(SQLite 实现)。
func TestSQLiteStore(t *testing.T) {
	runStoreSuite(t, func(t *testing.T) Store {
		s, err := OpenSQLite(":memory:")
		if err != nil {
			t.Fatalf("开 sqlite: %v", err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s
	})
}

// TestPostgresStore 跑共享用例套(Postgres 实现)。
//
// ⚠️ **没有 DSN 就 SKIP,不许 FAIL** —— 开发机上通常没有 Postgres。
func TestPostgresStore(t *testing.T) {
	dsn := os.Getenv("GOPTRGTRY_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("GOPTRGTRY_TEST_PG_DSN 没设 ⇒ 跳过 Postgres 实现")
	}
	runStoreSuite(t, func(t *testing.T) Store {
		s, err := OpenPostgres(dsn)
		if err != nil {
			t.Fatalf("开 postgres: %v", err)
		}
		t.Cleanup(func() { _ = s.Close() })
		// ⚠️ **必须清表** —— 用量库的 id 是自增的,表里**永远有旧数据**
		//   ⇒ 而套件里每个子用例都 newStore 一次
		//   ⇒ 「记一次成功请求」的计数会随子用例累加 ⇒ **假红**。
		//   ⚠️ `RESTART IDENTITY` 让 id 也从头开始 ⇒ 顺序语义与 SQLite 侧一致。
		if _, err := s.db.Exec(`TRUNCATE TABLE usage_event RESTART IDENTITY`); err != nil {
			t.Fatalf("清空用量表: %v", err)
		}
		return s
	})
}
