package pool_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/sqlite"
	"gptrgtry/internal/proxy"
)

// ⚠️ **跨包编译期断言**(账本 M152):
// `internal/proxy/alloc.go` 里那份镜像接口只锁住 **proxy 侧**的签名,
// 锁不住 pool 侧 —— 真正的护栏在这里:
// 少一个方法或改了参数类型,`go build` 立刻红。
//
// ⚠️ 本文件是 `package pool_test`(不是 `pool`):
// `internal/pool/sqlite` 依赖 `internal/pool`,同包测试再 import sqlite 会 import cycle;
// 而 `package pool_test` import `internal/proxy` **不产生循环**
// —— `internal/proxy` 不 import `internal/pool`。
var (
	_ pool.ProxyAllocator = (*proxy.EmailAllocator)(nil)
	_ pool.ProxyAllocator = (*proxy.PoolAllocator)(nil)
)

// ---- 测试替身 ----

// fakeAllocator 是「按账号分配代理」的替身。
//
// ⚠️ 它要能**统计调用次数**(T2.11)与**返回错误**(T2.12)——
// 这两件事是导入器契约里可观察的部分。
type fakeAllocator struct {
	calls    int
	url      string
	identity string
	err      error
}

// Allocate 实现 pool.ProxyAllocator。
func (f *fakeAllocator) Allocate(ctx context.Context, email string) (string, string, error) {
	f.calls++
	if f.err != nil {
		return "", "", f.err
	}
	return f.url, f.identity, nil
}

// ---- 小工具 ----

// testCtx 给测试一个上下文。
func testCtx() context.Context { return context.Background() }

// testDSN 给测试用一份**完整**的 DSN ——
// 参数要和 sqlite.DefaultDSN 一致(尤其 _txlock=immediate),
// 否则测试里的事务行为和生产不一样,会漏掉锁相关的问题。
func testDSN(t *testing.T) string {
	t.Helper()
	return "file:" + filepath.Join(t.TempDir(), "import.db") +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
}

// newStore 开一个临时库。
func newStore(t *testing.T) *sqlite.Store {
	t.Helper()
	st, err := sqlite.Open(testDSN(t))
	if err != nil {
		t.Fatalf("打开 sqlite 库: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// recordLine 造一条 JSONL 记录。
//
// ⚠️ 用 map + json.Marshal:字段顺序稳定,不用手写 JSON 字符串
// (手写容易在引号上出错,而出错时报错会指向「测试数据」而不是「实现」)。
func recordLine(t *testing.T, fields map[string]any) string {
	t.Helper()
	b, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("造 JSONL 记录: %v", err)
	}
	return string(b)
}

// jsonl 把若干行拼成一份 JSONL 文本。
func jsonl(lines ...string) string {
	return strings.Join(lines, "\n") + "\n"
}

// defaultAlloc 是一个「什么都能分配」的替身。
func defaultAlloc() *fakeAllocator {
	return &fakeAllocator{url: "http://proxy.local:8080", identity: "acct-xyz"}
}

// ---- 方案外自加:两条硬约束的自动化守卫 ----

// ⚠️ 下面两条**不在方案 §五 的 23 条之列** —— 它们是实施时发现的两个**没有自动化守卫**的
// 硬约束(L10「整批一个事务」、L11「代理分配在事务之外」)。
// 理由与账本 M163 同源:**注释里的承诺不能只靠人读**。

// txFlagStore 是一个「看得见事务边界」的 Store 包装。
//
// ⚠️ 它只重写 WithTx:其余方法原样转发给内层 Store。
type txFlagStore struct {
	pool.Store
	// inTx 为真表示「现在在事务里」。
	inTx bool
	// txCount 是 WithTx 被调用的次数。
	txCount int
}

// WithTx 标记事务边界并计数。
func (s *txFlagStore) WithTx(ctx context.Context, fn func(pool.Store) error) error {
	s.txCount++
	s.inTx = true
	defer func() { s.inTx = false }()
	return s.Store.WithTx(ctx, fn)
}

// TestImport_ProxyAllocationHappensOutsideTransaction
// 断言代理分配**不在事务里**。
//
// ⚠️ 为什么要有这条:L11 说「代理分配全部在事务之外、写入之前做完」,
// 因为 Allocate 可能探活(要走网络),而 SQLite 的 DSN 带 _txlock=immediate
// —— 事务里放一次网络探活就是一次长时间写锁。
// ⚠️ 判据:分配器被调用时,包装过的 Store 必须**不在事务里**。
func TestImport_ProxyAllocationHappensOutsideTransaction(t *testing.T) {
	st := newStore(t)
	wrapped := &txFlagStore{Store: st}

	// 用闭包替身:它能看见包装 Store 的事务标志。
	probe := &txProbeAllocator{url: "http://proxy.local:8080", identity: "acct-xyz", store: wrapped}
	imp := pool.NewImporter(wrapped, probe, pool.ImportOptions{})

	if _, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid"}),
	))); err != nil {
		t.Fatalf("导入: %v", err)
	}
	if probe.sawInTx {
		t.Error("分配器是在事务里被调用的 —— 探活(网络)绝不能进事务(_txlock=immediate 会长时间持写锁)")
	}
}

// txProbeAllocator 是「看得见事务边界」的分配器替身。
type txProbeAllocator struct {
	url      string
	identity string
	store    *txFlagStore
	// sawInTx 为真表示分配器被调用时正处在事务里。
	sawInTx bool
}

// Allocate 记录「调用时是否在事务里」。
func (a *txProbeAllocator) Allocate(ctx context.Context, email string) (string, string, error) {
	if a.store != nil && a.store.inTx {
		a.sawInTx = true
	}
	return a.url, a.identity, nil
}

// TestImport_UsesExactlyOneTransaction
// 断言整批导入只开**一个**事务(L10)。
//
// ⚠️ 每条记录开一个事务 = 半批状态可见(第一条已提交、第二条还没写);
// 这正是「要么全进、要么全不进」要防的东西。
func TestImport_UsesExactlyOneTransaction(t *testing.T) {
	st := newStore(t)
	wrapped := &txFlagStore{Store: st}
	imp := pool.NewImporter(wrapped, defaultAlloc(), pool.ImportOptions{})

	if _, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid"}),
		recordLine(t, map[string]any{"email": "acct-2@example.invalid"}),
		recordLine(t, map[string]any{"email": "acct-3@example.invalid"}),
	))); err != nil {
		t.Fatalf("导入: %v", err)
	}
	if wrapped.txCount != 1 {
		t.Errorf("WithTx 被调用 %d 次, 期望 1(整批一个事务)", wrapped.txCount)
	}
}

// ---- T2.1 ----

// T2.1 导入的账号必须是「刚入库」的样子:
// fresh / status_until 为零值 / 计数全 0 / 额度未知。
//
// ⚠️ status_until 的零值表示「当前没有状态解除时间」(存 NULL),
// **不是**「已到期」也不是「不限时」—— 对 fresh 状态两者没有区别,
// 但落库初值必须统一,不然下游会把 NULL 当成有意义的值。
func TestImport_InitialStateIsFresh(t *testing.T) {
	st := newStore(t)
	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})

	res, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid"}),
	)))
	if err != nil {
		t.Fatalf("导入: %v", err)
	}
	if res.Imported != 1 {
		t.Fatalf("Imported = %d, 期望 1", res.Imported)
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 1 {
		t.Fatalf("库里 %d 个账号, 期望 1", len(accounts))
	}
	a := accounts[0]
	if a.Status != pool.StatusFresh {
		t.Errorf("Status = %q, 期望 %q", a.Status, pool.StatusFresh)
	}
	if !a.StatusUntil.IsZero() {
		t.Errorf("StatusUntil = %v, 期望零值(存 NULL)", a.StatusUntil)
	}
	if a.UsedCount != 0 {
		t.Errorf("UsedCount = %d, 期望 0", a.UsedCount)
	}
	if a.ForbiddenCount != 0 {
		t.Errorf("ForbiddenCount = %d, 期望 0", a.ForbiddenCount)
	}
	if a.ImageRemaining != nil {
		t.Errorf("ImageRemaining = %v, 期望 nil(额度未知)", a.ImageRemaining)
	}
}

// ---- T2.2 ----

// T2.2 会话 id 必须与设备 id 不同。
//
// ⚠️ 注入的生成器**前两次吐同一个值**、第三次才吐另一个值 ——
// 这是为了给变异 M3「去掉与设备 id 的比较」装上牙:
//   - 设备 id = 第 1 次的值;
//   - 会话 id 的候选依次是第 2 次、第 3 次的值;
//   - 正确实现:第 2 次的值与设备 id 相同 ⇒ 被拒 ⇒ 取第 3 次的值;
//   - M3 变异(直接返回第一次生成的值):会话 id = 第 2 次的值 = 设备 id ⇒ 变红。
//
// ⚠️ 若生成器改成「交替返回两个不同的值」,M3 就**测不出来**
// (会话 id 仍不等于设备 id)—— 账本 M138 的老教训,别退回那个写法。
func TestImport_SessionIDDiffersFromDeviceID(t *testing.T) {
	st := newStore(t)
	seq := []string{"same-value", "same-value", "second-value"}
	i := 0
	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{
		UUID: func() string {
			v := seq[i]
			i++
			return v
		},
	})

	if _, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid"}),
	))); err != nil {
		t.Fatalf("导入: %v", err)
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 1 {
		t.Fatalf("库里 %d 个账号, 期望 1", len(accounts))
	}
	a := accounts[0]
	if a.DeviceID != "same-value" {
		t.Errorf("DeviceID = %q, 期望 %q", a.DeviceID, "same-value")
	}
	if a.SessionID != "second-value" {
		t.Errorf("SessionID = %q, 期望 %q", a.SessionID, "second-value")
	}
	if a.SessionID == a.DeviceID {
		t.Errorf("SessionID 与 DeviceID 相同(%q)—— 会话 id 必须与设备 id 不同", a.SessionID)
	}
}

// ---- T2.3 ----

// T2.3 生成器永远吐同一个值 ⇒ 会话 id 与设备 id 永远相同 ⇒ 导入必须失败。
//
// ⚠️ 而且**什么都没写**:失败发生在写库之前(准备阶段),库里必须还是空的。
func TestImport_SessionIDAlwaysEqual_FailsAndWritesNothing(t *testing.T) {
	st := newStore(t)
	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{
		UUID: func() string { return "always-the-same" },
	})

	_, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid"}),
	)))
	if err == nil {
		t.Fatal("导入应当失败(会话 id 与设备 id 永远相同), 却成功了")
	}
	if !strings.Contains(err.Error(), "会话 id") {
		t.Errorf("错误文本 = %q, 期望含「会话 id」", err.Error())
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 0 {
		t.Errorf("库里 %d 个账号, 期望 0(失败时不该写任何东西)", len(accounts))
	}
}

// ---- T2.4 ----

// T2.4 两条记录 ⇒ 两个不同的设备 id。
func TestImport_DeviceIDUniquePerAccount(t *testing.T) {
	st := newStore(t)
	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})

	if _, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid"}),
		recordLine(t, map[string]any{"email": "acct-2@example.invalid"}),
	))); err != nil {
		t.Fatalf("导入: %v", err)
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 2 {
		t.Fatalf("库里 %d 个账号, 期望 2", len(accounts))
	}
	if accounts[0].DeviceID == accounts[1].DeviceID {
		t.Errorf("两个账号的设备 id 相同(%q)—— 每个号必须有自己的设备 id", accounts[0].DeviceID)
	}
	if accounts[0].DeviceID == "" || accounts[1].DeviceID == "" {
		t.Error("设备 id 不该是空串")
	}
}

// ---- T2.5 ----

// T2.5 两条记录 ⇒ 两个不同的会话 id。
func TestImport_SessionIDUniquePerAccount(t *testing.T) {
	st := newStore(t)
	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})

	if _, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid"}),
		recordLine(t, map[string]any{"email": "acct-2@example.invalid"}),
	))); err != nil {
		t.Fatalf("导入: %v", err)
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 2 {
		t.Fatalf("库里 %d 个账号, 期望 2", len(accounts))
	}
	if accounts[0].SessionID == accounts[1].SessionID {
		t.Errorf("两个账号的会话 id 相同(%q)—— 每个号必须有自己的会话 id", accounts[0].SessionID)
	}
	if accounts[0].SessionID == "" || accounts[1].SessionID == "" {
		t.Error("会话 id 不该是空串")
	}
}

// ---- T2.6 ----

// T2.6 没给 fingerprint_id ⇒ 按批次内序号轮询模板库。
//
// ⚠️ 断言的是「**依次**是 Templates()[0..2]」—— 不是「随便挑了三条」:
// 轮询的意义就是可复现、可测。
func TestImport_TemplateRoundRobin(t *testing.T) {
	st := newStore(t)
	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})

	if _, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid"}),
		recordLine(t, map[string]any{"email": "acct-2@example.invalid"}),
		recordLine(t, map[string]any{"email": "acct-3@example.invalid"}),
	))); err != nil {
		t.Fatalf("导入: %v", err)
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 3 {
		t.Fatalf("库里 %d 个账号, 期望 3", len(accounts))
	}
	tpls := browserfp.Templates()
	if len(tpls) < 3 {
		t.Fatalf("模板库只有 %d 条, 没法验轮询", len(tpls))
	}
	for i, a := range accounts {
		want := tpls[i].ID
		if a.FingerprintID != want {
			t.Errorf("第 %d 条的 fingerprint_id = %d, 期望 %d", i+1, a.FingerprintID, want)
		}
	}
}

// ---- T2.7 ----

// T2.7 记录里给了 fingerprint_id ⇒ 用它(不是轮询结果)。
func TestImport_RecordFingerprintIDHonored(t *testing.T) {
	st := newStore(t)
	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})

	if _, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid", "fingerprint_id": 5}),
	))); err != nil {
		t.Fatalf("导入: %v", err)
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 1 {
		t.Fatalf("库里 %d 个账号, 期望 1", len(accounts))
	}
	if accounts[0].FingerprintID != 5 {
		t.Errorf("FingerprintID = %d, 期望 5(记录里指定的)", accounts[0].FingerprintID)
	}
}

// ---- T2.8 ----

// T2.8 记录里给了不存在的指纹模板 ⇒ 报错(文本里含模板 id),
// 且**什么都没写**。
func TestImport_UnknownFingerprintIDRejected(t *testing.T) {
	st := newStore(t)
	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})

	_, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid", "fingerprint_id": 999}),
	)))
	if err == nil {
		t.Fatal("导入应当失败(模板 999 不存在), 却成功了")
	}
	if !strings.Contains(err.Error(), "999") {
		t.Errorf("错误文本 = %q, 期望含模板 id 999", err.Error())
	}
	if !strings.Contains(err.Error(), "不存在") {
		t.Errorf("错误文本 = %q, 期望含「不存在」", err.Error())
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 0 {
		t.Errorf("库里 %d 个账号, 期望 0", len(accounts))
	}
}

// ---- T2.9 ----

// T2.9 记录里给了 device_id ⇒ 用它(注册时用过的那个设备 id 必须保留)。
func TestImport_RecordDeviceIDHonored(t *testing.T) {
	st := newStore(t)
	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})

	if _, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid", "device_id": "fixed-device-1"}),
	))); err != nil {
		t.Fatalf("导入: %v", err)
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 1 {
		t.Fatalf("库里 %d 个账号, 期望 1", len(accounts))
	}
	if accounts[0].DeviceID != "fixed-device-1" {
		t.Errorf("DeviceID = %q, 期望 %q", accounts[0].DeviceID, "fixed-device-1")
	}
}

// ---- T2.10 ----

// T2.10 记录没给代理 ⇒ 向分配器要;落库的就是分配器给的那两条。
func TestImport_UsesAllocatorForProxy(t *testing.T) {
	st := newStore(t)
	alloc := &fakeAllocator{url: "http://proxy.local:8080", identity: "acct-xyz"}
	imp := pool.NewImporter(st, alloc, pool.ImportOptions{})

	if _, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid"}),
	))); err != nil {
		t.Fatalf("导入: %v", err)
	}
	if alloc.calls != 1 {
		t.Errorf("分配器被调用 %d 次, 期望 1", alloc.calls)
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 1 {
		t.Fatalf("库里 %d 个账号, 期望 1", len(accounts))
	}
	if accounts[0].ProxyURL != "http://proxy.local:8080" {
		t.Errorf("ProxyURL = %q, 期望 %q", accounts[0].ProxyURL, "http://proxy.local:8080")
	}
	if accounts[0].ProxyIdentity != "acct-xyz" {
		t.Errorf("ProxyIdentity = %q, 期望 %q", accounts[0].ProxyIdentity, "acct-xyz")
	}
}

// ---- T2.11 ----

// T2.11 记录里带了 proxy_url ⇒ **分配器一次都不该被调用**。
//
// ⚠️ 断言的是调用次数 —— 只断言「落库的是记录里的值」不够:
// 就算落库对了,多调一次分配器也意味着**多探活一个出口**(真实开销),
// 而且「手工指定的绑定」正是为了避免分配器介入。
func TestImport_RecordProxyOverridesAllocator(t *testing.T) {
	st := newStore(t)
	alloc := defaultAlloc()
	imp := pool.NewImporter(st, alloc, pool.ImportOptions{})

	if _, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{
			"email":          "acct-1@example.invalid",
			"proxy_url":      "http://record-proxy.local:3128",
			"proxy_identity": "acct-record",
		}),
	))); err != nil {
		t.Fatalf("导入: %v", err)
	}
	if alloc.calls != 0 {
		t.Errorf("分配器被调用 %d 次, 期望 0(记录里已经给了代理绑定)", alloc.calls)
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 1 {
		t.Fatalf("库里 %d 个账号, 期望 1", len(accounts))
	}
	if accounts[0].ProxyURL != "http://record-proxy.local:3128" {
		t.Errorf("ProxyURL = %q, 期望记录里给的值", accounts[0].ProxyURL)
	}
	if accounts[0].ProxyIdentity != "acct-record" {
		t.Errorf("ProxyIdentity = %q, 期望 %q", accounts[0].ProxyIdentity, "acct-record")
	}
}

// ---- T2.12 ----

// T2.12 分配器失败 ⇒ 整批失败,**什么都没写**。
func TestImport_AllocatorFailureAbortsEverything(t *testing.T) {
	st := newStore(t)
	alloc := &fakeAllocator{err: errors.New("分配器:出口探活失败")}
	imp := pool.NewImporter(st, alloc, pool.ImportOptions{})

	_, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid"}),
		recordLine(t, map[string]any{"email": "acct-2@example.invalid"}),
	)))
	if err == nil {
		t.Fatal("导入应当失败(分配器报错), 却成功了")
	}
	if !strings.Contains(err.Error(), "分配代理失败") {
		t.Errorf("错误文本 = %q, 期望含「分配代理失败」", err.Error())
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 0 {
		t.Errorf("库里 %d 个账号, 期望 0", len(accounts))
	}
}

// ---- T2.13 ----

// T2.13 邮箱在库里已存在 ⇒ 那条失败 ⇒ **整批回滚**。
//
// ⚠️ **重复邮箱必须在第二条**(账本 M175):
// 放在第一条时,失败发生在事务的**第一次** INSERT ⇒ 库里本来就没东西可回滚 ⇒
// 「数量不变」这条断言**恒真**,验不到「半批状态」(第一条已写、第二条失败)这个真正危险的场景。
// ⇒ 这里的顺序是:第 1 条是**别的邮箱**(会被写进事务)、第 2 条才是重复邮箱。
func TestImport_DuplicateEmailInDB_RollsBackWholeBatch(t *testing.T) {
	st := newStore(t)
	if _, err := st.InsertAccount(testCtx(), pool.Account{
		Email:         "dup@example.invalid",
		Status:        pool.StatusFresh,
		FingerprintID: 1,
		DeviceID:      "pre-existing-device",
	}); err != nil {
		t.Fatalf("预置账号: %v", err)
	}
	before, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}

	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})
	_, err = imp.Import(testCtx(), strings.NewReader(jsonl(
		// 第 1 条:别的邮箱 —— 它会被写进事务,失败时**必须被回滚**。
		recordLine(t, map[string]any{"email": "fresh-1@example.invalid"}),
		// 第 2 条:重复邮箱 —— 这里失败。
		recordLine(t, map[string]any{"email": "dup@example.invalid"}),
	)))
	if err == nil {
		t.Fatal("导入应当失败(邮箱已存在), 却成功了")
	}
	msg := err.Error()
	if !strings.Contains(msg, "邮箱已存在") {
		t.Errorf("错误文本 = %q, 期望含「邮箱已存在」", msg)
	}
	// ⚠️ 断言**失败点落在第 2 条**:重复邮箱挪到第 1 条时这条会红 ——
	// 它保证「报错指向真正失败的那一条记录」。
	if !strings.Contains(msg, "第 2 条") {
		t.Errorf("错误文本 = %q, 期望含「第 2 条」(失败的是第 2 条记录)", msg)
	}
	after, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	// ⚠️ 断言「数量不变」⇒ **第 1 条(别的邮箱)也被回滚了**。
	//   没有事务的实现(逐条 INSERT、遇错即返)会让 fresh-1 留在库里 ⇒ 这条红。
	if len(after) != len(before) {
		t.Errorf("库里 %d 个账号, 期望 %d(第 1 条也必须被回滚 —— 不留半批状态)", len(after), len(before))
	}
	for _, a := range after {
		if a.Email == "fresh-1@example.invalid" {
			t.Error("第 1 条记录留在了库里 —— 整批必须回滚,不留半批状态")
		}
	}
}

// ---- T2.14 ----

// T2.14 批内设备 id 撞车 ⇒ 错误文本**同时给出两条的行号**。
//
// ⚠️ 数据库的 UNIQUE 也能兜住,但那只说「哪一列撞了」,
// 不说「和第几行撞的」—— 批量导入最需要后者。
func TestImport_DuplicateDeviceInBatch_NamesBothLines(t *testing.T) {
	st := newStore(t)
	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})

	_, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid", "device_id": "same-device"}),
		recordLine(t, map[string]any{"email": "acct-2@example.invalid", "device_id": "same-device"}),
	)))
	if err == nil {
		t.Fatal("导入应当失败(批内设备 id 撞车), 却成功了")
	}
	msg := err.Error()
	if !strings.Contains(msg, "第 1 条") || !strings.Contains(msg, "第 2 条") {
		t.Errorf("错误文本 = %q, 期望同时含「第 1 条」与「第 2 条」", msg)
	}
	if !strings.Contains(msg, "设备 id") {
		t.Errorf("错误文本 = %q, 期望含「设备 id」", msg)
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 0 {
		t.Errorf("库里 %d 个账号, 期望 0", len(accounts))
	}
}

// ---- T2.15 ----

// T2.15 批内会话 id 撞车 ⇒ 错误文本同时给出两条的行号。
//
// ⚠️ 会话 id 永远是新生成的,所以要让它撞车,
// 得注入一个「设备 id 各不相同、会话 id 却重复」的生成器。
func TestImport_DuplicateSessionInBatch_NamesBothLines(t *testing.T) {
	st := newStore(t)
	seq := []string{"dev-1", "sess-1", "dev-2", "sess-1"}
	i := 0
	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{
		UUID: func() string {
			v := seq[i]
			i++
			return v
		},
	})

	_, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid"}),
		recordLine(t, map[string]any{"email": "acct-2@example.invalid"}),
	)))
	if err == nil {
		t.Fatal("导入应当失败(批内会话 id 撞车), 却成功了")
	}
	msg := err.Error()
	if !strings.Contains(msg, "第 1 条") || !strings.Contains(msg, "第 2 条") {
		t.Errorf("错误文本 = %q, 期望同时含「第 1 条」与「第 2 条」", msg)
	}
	if !strings.Contains(msg, "会话 id") {
		t.Errorf("错误文本 = %q, 期望含「会话 id」", msg)
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 0 {
		t.Errorf("库里 %d 个账号, 期望 0", len(accounts))
	}
}

// ---- T2.16 ----

// T2.16 第 2 行是垃圾 ⇒ 报错含「第 2 行」,且**不含**那一行的原文。
//
// ⚠️ 原文不进错误文本:一行里可能有 access_token。
func TestImport_MalformedJSONLine_ReportsLineNumber(t *testing.T) {
	st := newStore(t)
	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})

	garbage := "<<<not-json-at-all>>>"
	_, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid"}),
		garbage,
		recordLine(t, map[string]any{"email": "acct-3@example.invalid"}),
	)))
	if err == nil {
		t.Fatal("导入应当失败(第 2 行不是合法 JSON), 却成功了")
	}
	msg := err.Error()
	if !strings.Contains(msg, "第 2 行") {
		t.Errorf("错误文本 = %q, 期望含「第 2 行」", msg)
	}
	if strings.Contains(msg, garbage) {
		t.Errorf("错误文本 = %q, 不该含那一行的原文", msg)
	}
}

// ---- T2.17 ----

// T2.17 记录没有邮箱 ⇒ 报错含「第 1 条」与「缺少邮箱」。
func TestImport_MissingEmail_ReportsLineNumber(t *testing.T) {
	st := newStore(t)
	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})

	_, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"access_token": "test-access-token"}),
	)))
	if err == nil {
		t.Fatal("导入应当失败(缺少邮箱), 却成功了")
	}
	msg := err.Error()
	if !strings.Contains(msg, "第 1 条") {
		t.Errorf("错误文本 = %q, 期望含「第 1 条」", msg)
	}
	if !strings.Contains(msg, "缺少邮箱") {
		t.Errorf("错误文本 = %q, 期望含「缺少邮箱」", msg)
	}
}

// ---- T2.26 ----

// T2.26 导入器**唯一的业务载荷就是凭据** ⇒ 落库必须原样带着它们。
//
// ⚠️ **必须导入两条带不同值的记录**并**分别**断言(账本 M189):
// 只有一条记录时,「把落库写成写死的一个常量」也能过 ⇒ 那条断言验不到「原样落库」。
// ⇒ 两条不同的值 ⇒ 写死常量的实现**至少有一条会红**。
// ⚠️ 断言的是**具体的值**,不是「不为空」——「不为空」在写死常量的实现下也成立 ⇒ 恒真(账本 M176)。
// ⚠️ 数据带 `refresh_token` ⇒ JSON tag 拼错(如 refreshToken)也会红。
func TestImport_PersistsCredentials(t *testing.T) {
	st := newStore(t)
	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})

	const accessA = "test-access-token-A"
	const refreshA = "test-refresh-token-A"
	const accessB = "test-access-token-B"
	const refreshB = "test-refresh-token-B"

	if _, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{
			"email":         "acct-1@example.invalid",
			"access_token":  accessA,
			"refresh_token": refreshA,
		}),
		recordLine(t, map[string]any{
			"email":         "acct-2@example.invalid",
			"access_token":  accessB,
			"refresh_token": refreshB,
		}),
	))); err != nil {
		t.Fatalf("导入: %v", err)
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 2 {
		t.Fatalf("库里 %d 个账号, 期望 2", len(accounts))
	}
	// ⚠️ **按邮箱分别取**:两条记录的凭据值不同 ⇒ 写死常量的实现至少有一条会红。
	want := map[string][2]string{
		"acct-1@example.invalid": {accessA, refreshA},
		"acct-2@example.invalid": {accessB, refreshB},
	}
	for _, a := range accounts {
		exp, ok := want[a.Email]
		if !ok {
			t.Errorf("库里出现了意外的邮箱 %q", a.Email)
			continue
		}
		if a.AccessToken != exp[0] {
			t.Errorf("%s 的 AccessToken = %q, 期望 %q(凭据必须原样落库)", a.Email, a.AccessToken, exp[0])
		}
		if a.RefreshToken != exp[1] {
			t.Errorf("%s 的 RefreshToken = %q, 期望 %q(凭据必须原样落库)", a.Email, a.RefreshToken, exp[1])
		}
	}
}

// ---- T2.27 ----

// T2.27 **BOM 守卫**:首行带 UTF-8 BOM ⇒ 导入成功、且**内容**都对。
//
// ⚠️ Windows 侧工具导出的 JSONL 很常见带 BOM,本仓 `core.autocrlf=true` 也是 Windows 工作流
// ⇒ 不是假想场景(账本 M179)。
//
// ⚠️ **中间行带 BOM 必须报错**:只剥**第一个非空行**的 BOM ——
// 把每一行的 BOM 都剥掉会**掩盖数据损坏**(账本 M191)。
func TestImport_FirstLineBOMIsTolerated(t *testing.T) {
	t.Run("首行带 BOM ⇒ 成功且内容正确", func(t *testing.T) {
		st := newStore(t)
		imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})

		input := "\uFEFF" + recordLine(t, map[string]any{"email": "acct-1@example.invalid"}) + "\n"
		res, err := imp.Import(testCtx(), strings.NewReader(input))
		if err != nil {
			t.Fatalf("导入(首行带 BOM): %v", err)
		}
		if res.Imported != 1 {
			t.Errorf("Imported = %d, 期望 1", res.Imported)
		}
		accounts, err := st.ListAccounts(testCtx())
		if err != nil {
			t.Fatalf("列账号: %v", err)
		}
		if len(accounts) != 1 {
			t.Fatalf("库里 %d 个账号, 期望 1", len(accounts))
		}
		// ⚠️ 断言**内容**,不只是「成功 + 1 条」——
		// 「把第一个 { 之前的内容全剥掉」的畸形实现也能过「成功 + 1 条」(账本 M192)。
		if accounts[0].Email != "acct-1@example.invalid" {
			t.Errorf("落库的邮箱 = %q, 期望 %q", accounts[0].Email, "acct-1@example.invalid")
		}
		if accounts[0].DeviceID == "" || accounts[0].SessionID == "" {
			t.Error("落库的账号缺设备 id / 会话 id")
		}
	})

	t.Run("中间行带 BOM ⇒ 必须报错(不许把它也剥掉)", func(t *testing.T) {
		st := newStore(t)
		imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})

		input := jsonl(
			recordLine(t, map[string]any{"email": "acct-1@example.invalid"}),
			"\uFEFF"+recordLine(t, map[string]any{"email": "acct-2@example.invalid"}),
		)
		_, err := imp.Import(testCtx(), strings.NewReader(input))
		if err == nil {
			t.Fatal("中间行带 BOM 应当报错(剥掉它会掩盖数据损坏), 却成功了")
		}
		msg := err.Error()
		if !strings.Contains(msg, "第 2 行") {
			t.Errorf("错误文本 = %q, 期望含「第 2 行」", msg)
		}
		if !strings.Contains(msg, "不是合法的 JSON") {
			t.Errorf("错误文本 = %q, 期望含「不是合法的 JSON」", msg)
		}
		accounts, err := st.ListAccounts(testCtx())
		if err != nil {
			t.Fatalf("列账号: %v", err)
		}
		if len(accounts) != 0 {
			t.Errorf("库里 %d 个账号, 期望 0", len(accounts))
		}
	})
}

// ---- T2.28 ----

// T2.28 超长行(单行超过 1MB 上限)⇒ 报错**必须带行号**。
//
// ⚠️ L1 的理由就是「一行坏掉能精确定位到**行号**」⇒ 超长行也属于「一行坏掉」(账本 M178)。
// ⚠️ **行号算术要真的对**:把 `line+1` 写成 `line` 必须变红(账本 M192)
// —— 坏掉的那一行是**下一行**,不是已读到的那一行。
func TestImport_OversizedLineReportsLineNumber(t *testing.T) {
	st := newStore(t)
	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})

	// 单行上限是「不到 1MB」(恰好 1MB 会被拒)⇒ 这一行超了 ⇒ scanner 报 token too long。
	huge := strings.Repeat("x", 1024*1024+16)
	input := jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid"}),
		huge,
	)
	_, err := imp.Import(testCtx(), strings.NewReader(input))
	if err == nil {
		t.Fatal("超长行应当报错, 却成功了")
	}
	msg := err.Error()
	if !strings.Contains(msg, "第 2 行") {
		t.Errorf("错误文本 = %q, 期望含「第 2 行」(坏掉的那一行)", msg)
	}
	if !strings.Contains(msg, "读取导入文件") {
		t.Errorf("错误文本 = %q, 期望含「读取导入文件」", msg)
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 0 {
		t.Errorf("库里 %d 个账号, 期望 0", len(accounts))
	}
}

// ---- T2.18 ----

// T2.18 错误文本里**既不能有邮箱也不能有 token**。
//
// ⚠️ 分两种触发方式,两种都要守住:
//   - 解析失败(行是坏的):原始行内容绝不能进错误文本 ——
//     那行里就带着邮箱与 token;
//   - 准备失败(模板不存在):错误文本只该有行号与模板 id。
//
// ⚠️ 两种用例的数据里都**带了 refresh_token** ⇒ JSON tag 拼错(如 refreshToken)
// 会被这条的「token 不该出现」断言 + T2.26 的「值必须原样落库」一起抓到(账本 M176)。
func TestImport_ErrorTextNeverContainsCredentials(t *testing.T) {
	const email = "leaky@example.invalid"
	const token = "SUPER-SECRET-TOKEN"
	const refresh = "SUPER-SECRET-REFRESH"

	cases := []struct {
		name  string
		input string
	}{
		{
			// 坏 JSON:整行(含邮箱与 token)都在输入里。
			name: "解析失败",
			input: `{"email":"` + email + `","access_token":"` + token +
				`","refresh_token":"` + refresh + `"`,
		},
		{
			// 合法 JSON 但模板不存在:错误发生在准备阶段。
			name: "准备失败",
			input: recordLine(t, map[string]any{
				"email":          email,
				"access_token":   token,
				"refresh_token":  refresh,
				"fingerprint_id": 999,
			}),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := newStore(t)
			imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})
			_, err := imp.Import(testCtx(), strings.NewReader(jsonl(tc.input)))
			if err == nil {
				t.Fatal("导入应当失败, 却成功了")
			}
			msg := err.Error()
			if strings.Contains(msg, email) {
				t.Errorf("错误文本里出现了邮箱: %q", msg)
			}
			if strings.Contains(msg, token) {
				t.Errorf("错误文本里出现了 access token: %q", msg)
			}
			if strings.Contains(msg, refresh) {
				t.Errorf("错误文本里出现了 refresh token: %q", msg)
			}
		})
	}
}

// ---- T2.19 ----

// T2.19 空输入 ⇒ 报错,什么都没写。
func TestImport_EmptyInput_Errors(t *testing.T) {
	st := newStore(t)
	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})

	_, err := imp.Import(testCtx(), strings.NewReader(""))
	if err == nil {
		t.Fatal("空输入应当报错, 却成功了")
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 0 {
		t.Errorf("库里 %d 个账号, 期望 0", len(accounts))
	}
}

// ---- T2.20 ----

// T2.20 空行**不算记录**。
func TestImport_BlankLinesSkipped(t *testing.T) {
	st := newStore(t)
	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})

	input := strings.Join([]string{
		"",
		recordLine(t, map[string]any{"email": "acct-1@example.invalid"}),
		"   ",
		recordLine(t, map[string]any{"email": "acct-2@example.invalid"}),
		"",
	}, "\n") + "\n"

	res, err := imp.Import(testCtx(), strings.NewReader(input))
	if err != nil {
		t.Fatalf("导入: %v", err)
	}
	if res.Imported != 2 {
		t.Errorf("Imported = %d, 期望 2(空行不算记录)", res.Imported)
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 2 {
		t.Errorf("库里 %d 个账号, 期望 2", len(accounts))
	}
}

// ---- T2.21 ----

// T2.21 结果里的 id 数量对、互不相同、且每个都能取回来。
func TestImport_ResultReportsIDs(t *testing.T) {
	st := newStore(t)
	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})

	res, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid"}),
		recordLine(t, map[string]any{"email": "acct-2@example.invalid"}),
		recordLine(t, map[string]any{"email": "acct-3@example.invalid"}),
	)))
	if err != nil {
		t.Fatalf("导入: %v", err)
	}
	if res.Imported != 3 {
		t.Errorf("Imported = %d, 期望 3", res.Imported)
	}
	if len(res.IDs) != 3 {
		t.Fatalf("IDs 长度 = %d, 期望 3", len(res.IDs))
	}
	seen := map[int64]bool{}
	for _, id := range res.IDs {
		if seen[id] {
			t.Errorf("id %d 重复了", id)
		}
		seen[id] = true
		a, err := st.GetAccount(testCtx(), id)
		if err != nil {
			t.Errorf("取账号 id=%d: %v", id, err)
			continue
		}
		if a.ID != id {
			t.Errorf("取回的账号 id = %d, 期望 %d", a.ID, id)
		}
	}
}

// ---- T2.22 ----

// T2.22 导入后取账号调 Identity() ⇒ 拿到的模板 id 与落库的 fingerprint_id 一致。
//
// ⚠️ 这是「画像真的固定住了」的端到端断言:
// 落库的整数能解析回**那一条**模板,而不是别的。
func TestImport_StoredIdentityResolvesTemplate(t *testing.T) {
	st := newStore(t)
	imp := pool.NewImporter(st, defaultAlloc(), pool.ImportOptions{})

	if _, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid", "fingerprint_id": 5}),
	))); err != nil {
		t.Fatalf("导入: %v", err)
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 1 {
		t.Fatalf("库里 %d 个账号, 期望 1", len(accounts))
	}
	a := accounts[0]
	id, err := a.Identity()
	if err != nil {
		t.Fatalf("装配身份: %v", err)
	}
	if id.Template.ID != a.FingerprintID {
		t.Errorf("Identity().Template.ID = %d, 期望 %d", id.Template.ID, a.FingerprintID)
	}
	want, ok := browserfp.TemplateByID(5)
	if !ok {
		t.Fatalf("模板库里没有 id=5")
	}
	if id.Template.Name != want.Name {
		t.Errorf("Identity().Template.Name = %q, 期望 %q", id.Template.Name, want.Name)
	}
	if id.DeviceID != a.DeviceID || id.SessionID != a.SessionID {
		t.Errorf("Identity() 的设备/会话 id 与落库的不一致: %q/%q vs %q/%q",
			id.DeviceID, id.SessionID, a.DeviceID, a.SessionID)
	}
}

// ---- T2.23 ----

// T2.23 没有分配器、记录也没给代理 ⇒ 报错含「没有代理绑定」。
func TestImport_DefaultAllocatorNil_IsRejected(t *testing.T) {
	st := newStore(t)
	imp := pool.NewImporter(st, nil, pool.ImportOptions{})

	_, err := imp.Import(testCtx(), strings.NewReader(jsonl(
		recordLine(t, map[string]any{"email": "acct-1@example.invalid"}),
	)))
	if err == nil {
		t.Fatal("导入应当失败(没有代理绑定), 却成功了")
	}
	if !strings.Contains(err.Error(), "没有代理绑定") {
		t.Errorf("错误文本 = %q, 期望含「没有代理绑定」", err.Error())
	}
	accounts, err := st.ListAccounts(testCtx())
	if err != nil {
		t.Fatalf("列账号: %v", err)
	}
	if len(accounts) != 0 {
		t.Errorf("库里 %d 个账号, 期望 0", len(accounts))
	}
}
