package token

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// fixedNow 是测试用的固定时刻。
var fixedNow = time.Unix(1700000000, 0).UTC()

// TestIDFormat —— T45.1:令牌 id 必须是 `tok_` + 16 个小写 hex。
//
// ⚠️ **这是 P4-4 交给本卡的两条义务之一**:
//   - 不许含斜杠(含 "/" 的白名单条目会被当网段);
//   - 不许长得像 IP(否则会被当精确 IP 条目)。
func TestIDFormat(t *testing.T) {
	for i := 0; i < 50; i++ {
		id, err := NewID()
		if err != nil {
			t.Fatalf("造 id: %v", err)
		}
		if !strings.HasPrefix(id, IDPrefix) {
			t.Fatalf("id 没有前缀 %q: %q", IDPrefix, id)
		}
		if strings.Contains(id, "/") {
			t.Fatalf("id 含斜杠: %q", id)
		}
		body := strings.TrimPrefix(id, IDPrefix)
		if len(body) != 16 {
			t.Fatalf("id 随机部分长度 = %d,想要 16: %q", len(body), id)
		}
		for _, c := range body {
			if !strings.ContainsRune("0123456789abcdef", c) {
				t.Fatalf("id 含非小写 hex 字符 %q: %q", c, id)
			}
		}
	}
}

// TestSecretFormat —— T45.2:secret 是 256 位随机(base64url 无 padding),每次都不一样。
func TestSecretFormat(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		s, err := NewSecret()
		if err != nil {
			t.Fatalf("造 secret: %v", err)
		}
		if len(s) != 43 {
			t.Fatalf("secret 长度 = %d,想要 43: %q", len(s), s)
		}
		if strings.ContainsAny(s, "=+/") {
			t.Fatalf("secret 含不该有的字符: %q", s)
		}
		if seen[s] {
			t.Fatalf("secret 重复了: %q", s)
		}
		seen[s] = true
	}
}

// TestHashSecret —— T45.3:哈希是 SHA-256 十六进制,且**不等于明文**。
func TestHashSecret(t *testing.T) {
	s, err := NewSecret()
	if err != nil {
		t.Fatalf("造 secret: %v", err)
	}
	h := HashSecret(s)
	if h == s {
		t.Fatalf("哈希等于明文")
	}
	if len(h) != 64 {
		t.Fatalf("哈希长度 = %d,想要 64: %q", len(h), h)
	}
	if h != HashSecret(s) {
		t.Fatalf("同一个 secret 两次哈希不同")
	}
	if h == HashSecret(s+"x") {
		t.Fatalf("不同的 secret 哈希相同")
	}
}

// TestStoreSuite —— T45.4~T45.10 + T45.24~T45.28:内存实现与 SQLite 实现**共用同一套用例**。
func TestStoreSuite(t *testing.T) {
	t.Run("内存实现", func(t *testing.T) {
		runStoreSuite(t, func(t *testing.T) Store { return NewMemoryStore() })
	})
	t.Run("SQLite 实现", func(t *testing.T) {
		runStoreSuite(t, func(t *testing.T) Store {
			s, err := OpenSQLite(":memory:")
			if err != nil {
				t.Fatalf("开 sqlite: %v", err)
			}
			t.Cleanup(func() { _ = s.Close() })
			return s
		})
	})
	// ⚠️ **Postgres 实现** —— 同一套用例跑第三个实现(跨节点共享的前提)。
	//
	// ⚠️ **没有 DSN 就 SKIP,不许 FAIL** —— 开发机上通常没有 Postgres。
	t.Run("Postgres 实现", func(t *testing.T) {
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
			// ⚠️ **必须清表** —— 套件里有一条断言是「列出了 1 个令牌」
			//   ⇒ 上一次跑(或者别的库)剩下的令牌会让它变成 N 个 ⇒ **假红**。
			//   令牌库只有一张表 ⇒ 清空它就够了。
			if _, err := s.db.Exec(`TRUNCATE TABLE access_token`); err != nil {
				t.Fatalf("清空令牌表: %v", err)
			}
			return s
		})
	})
}

// runStoreSuite 是两个实现共用的那套用例。
func runStoreSuite(t *testing.T, open func(t *testing.T) Store) {
	t.Helper()
	ctx := context.Background()

	// ⚠️ **时钟是可变的** —— T45.9 要证明「重复吊销不改时刻」,
	// 那就得让两次吊销发生在**不同时刻**。
	now := fixedNow
	// ⚠️ **存储句柄单独留着** —— T45.24~T45.27 钉的是 **Store 层**的契约,
	//   走 Service 层就绕过了它们。
	store := open(t)
	svc, err := NewService(store, func() time.Time { return now })
	if err != nil {
		t.Fatalf("造服务: %v", err)
	}

	// T45.4:创建返回明文 secret 与 id,存储里只有哈希。
	tok, secret, err := svc.Create(ctx, "给测试用")
	if err != nil {
		t.Fatalf("创建令牌: %v", err)
	}
	if secret == "" {
		t.Fatalf("secret 是空的")
	}
	if tok.SecretHash == secret {
		t.Fatalf("令牌里存的是明文")
	}
	if tok.SecretHash != HashSecret(secret) {
		t.Fatalf("令牌里的哈希不对")
	}
	if !tok.CreatedAt.Equal(fixedNow) {
		t.Fatalf("创建时刻 = %v,想要 %v", tok.CreatedAt, fixedNow)
	}
	if tok.Revoked() {
		t.Fatalf("新令牌不该是已吊销的")
	}

	// T45.5:存储里任何字段都不含明文。
	list, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("列令牌: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("列出了 %d 个令牌,想要 1 个", len(list))
	}
	for _, f := range []string{list[0].ID, list[0].Name} {
		if strings.Contains(f, secret) {
			t.Fatalf("存储里有字段含明文 secret")
		}
	}
	// ⚠️ **SecretHash 这一栏单独查** —— 64 位 hex 里几乎不可能嵌进 43 位 base64url,
	//   「含明文」这个断言在它身上近乎恒真;真正要钉的是「它是哈希、且不是明文」。
	if list[0].SecretHash == secret {
		t.Fatalf("存储里的 SecretHash 就是明文")
	}
	if !isSecretHash(list[0].SecretHash) {
		t.Fatalf("存储里的 SecretHash 不是合法哈希: %q", list[0].SecretHash)
	}

	// T45.6:按明文解析 ⇒ 得到同一个 id。
	got, err := svc.Resolve(ctx, secret)
	if err != nil {
		t.Fatalf("解析令牌: %v", err)
	}
	if got.ID != tok.ID {
		t.Fatalf("解析出的 id = %q,想要 %q", got.ID, tok.ID)
	}

	// T45.7:错误的 secret ⇒ ErrNotFound。
	if _, err := svc.Resolve(ctx, secret+"x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("错 secret 的错误 = %v,想要 ErrNotFound", err)
	}
	if _, err := svc.Resolve(ctx, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("空 secret 的错误 = %v,想要 ErrNotFound", err)
	}

	// T45.8:吊销后解析 ⇒ ErrRevoked。
	if err := svc.Revoke(ctx, tok.ID); err != nil {
		t.Fatalf("吊销令牌: %v", err)
	}
	if _, err := svc.Resolve(ctx, secret); !errors.Is(err, ErrRevoked) {
		t.Fatalf("吊销后的错误 = %v,想要 ErrRevoked", err)
	}

	// T45.9:重复吊销不改「失效时刻」。
	after, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("列令牌: %v", err)
	}
	first := after[0].RevokedAt
	now = fixedNow.Add(time.Minute)
	if err := svc.Revoke(ctx, tok.ID); err != nil {
		t.Fatalf("重复吊销: %v", err)
	}
	after2, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("列令牌: %v", err)
	}
	if !after2[0].RevokedAt.Equal(first) {
		t.Fatalf("重复吊销改了吊销时刻: %v ⇒ %v", first, after2[0].RevokedAt)
	}

	// T45.10:吊销不存在的 id ⇒ ErrNotFound。
	if err := svc.Revoke(ctx, "tok_0000000000000000"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("吊销不存在的令牌 = %v,想要 ErrNotFound", err)
	}

	// T45.24:撞 id ⇒ ErrDuplicate。
	// ⚠️ **两个实现必须给同一个错误** —— 换存储实现不该换语义。
	dupID := Token{ID: tok.ID, Name: "撞 id", SecretHash: HashSecret("撞 id 用的")}
	if err := store.Create(ctx, dupID); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("撞 id 的错误 = %v,想要 ErrDuplicate", err)
	}

	// T45.25:撞 secret 哈希 ⇒ ErrDuplicate。
	dupHash := Token{ID: "tok_1111111111111111", Name: "撞哈希", SecretHash: tok.SecretHash}
	if err := store.Create(ctx, dupHash); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("撞哈希的错误 = %v,想要 ErrDuplicate", err)
	}

	// T45.26:secret 哈希不是 64 位小写 hex ⇒ ErrInvalidSecretHash(存储层不许落明文)。
	plain := Token{ID: "tok_2222222222222222", Name: "明文", SecretHash: "THIS-IS-PLAINTEXT-NOT-A-HASH"}
	if err := store.Create(ctx, plain); !errors.Is(err, ErrInvalidSecretHash) {
		t.Fatalf("落明文的错误 = %v,想要 ErrInvalidSecretHash", err)
	}
	afterPlain, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("列令牌: %v", err)
	}
	for _, tk := range afterPlain {
		if tk.SecretHash == plain.SecretHash {
			t.Fatalf("明文被落进存储了")
		}
	}

	// T45.27:吊销时刻是零值 ⇒ ErrInvalidTime(不许「假成功」)。
	live, liveSecret, err := svc.Create(ctx, "还没吊销的")
	if err != nil {
		t.Fatalf("创建令牌: %v", err)
	}
	if err := store.Revoke(ctx, live.ID, time.Time{}); !errors.Is(err, ErrInvalidTime) {
		t.Fatalf("零值时刻吊销的错误 = %v,想要 ErrInvalidTime", err)
	}
	// ⚠️ **零值时刻不许把令牌变成已吊销,也不许让它失效** ——
	//   「假成功」比报错更危险。
	if _, err := svc.Resolve(ctx, liveSecret); err != nil {
		t.Fatalf("零值时刻吊销后令牌不该失效: %v", err)
	}
	if live.Revoked() {
		t.Fatalf("零值时刻吊销后令牌被标成已吊销了")
	}

	// T45.28:时间口径统一为 **UTC 整秒** —— 两个实现读回的时刻必须一致。
	now = time.Unix(1700000000, 123456789).In(time.FixedZone("东八区", 8*3600))
	precise, _, err := svc.Create(ctx, "带纳秒")
	if err != nil {
		t.Fatalf("创建令牌: %v", err)
	}
	if precise.CreatedAt.Nanosecond() != 0 {
		t.Fatalf("创建时刻带纳秒 = %v", precise.CreatedAt)
	}
	if precise.CreatedAt.Location() != time.UTC {
		t.Fatalf("创建时刻不是 UTC = %v", precise.CreatedAt.Location())
	}
	list3, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("列令牌: %v", err)
	}
	var readBack Token
	for _, tk := range list3 {
		if tk.ID == precise.ID {
			readBack = tk
		}
	}
	if readBack.ID == "" {
		t.Fatalf("读回不到刚建的令牌")
	}
	if !readBack.CreatedAt.Equal(precise.CreatedAt) {
		t.Fatalf("读回的时刻 = %v,想要 %v", readBack.CreatedAt, precise.CreatedAt)
	}
	if readBack.CreatedAt.Nanosecond() != 0 || readBack.CreatedAt.Location() != time.UTC {
		t.Fatalf("读回的时刻口径不对 = %v", readBack.CreatedAt)
	}

	// T45.30:存储层**自己**也要在写入前归一时间。
	// ⚠️ **必须绕过 Service 直连 Store** —— 走 Service 的话归一在服务层就做完了,
	//   存储层那半截永远不会被观测到。
	raw := Token{
		ID:         "tok_4444444444444444",
		Name:       "直接写存储",
		SecretHash: HashSecret("直接写存储"),
		CreatedAt:  time.Unix(1700000000, 123456789).In(time.FixedZone("东八区", 8*3600)),
	}
	if err := store.Create(ctx, raw); err != nil {
		t.Fatalf("直接写存储: %v", err)
	}
	readRaw, err := store.GetByHash(ctx, raw.SecretHash)
	if err != nil {
		t.Fatalf("读回刚写的令牌: %v", err)
	}
	if readRaw.CreatedAt.Nanosecond() != 0 {
		t.Fatalf("存储层没把纳秒截掉 = %v", readRaw.CreatedAt)
	}
	if readRaw.CreatedAt.Location() != time.UTC {
		t.Fatalf("存储层没归一时区 = %v", readRaw.CreatedAt.Location())
	}
	if !readRaw.CreatedAt.Equal(time.Unix(1700000000, 0).UTC()) {
		t.Fatalf("存储层归一后的时刻 = %v,想要 %v", readRaw.CreatedAt, time.Unix(1700000000, 0).UTC())
	}

	// T45.31:吊销时刻也要在**存储层**归一到 UTC 整秒。
	// ⚠️ **必须直连 Store** —— 走 Service 的话归一在服务层就做完了,
	//   存储层那半截永远不会被观测到。
	revokeRaw := Token{
		ID:         "tok_6666666666666666",
		Name:       "直接吊销",
		SecretHash: HashSecret("直接吊销"),
		CreatedAt:  time.Unix(1700000001, 0).UTC(),
	}
	if err := store.Create(ctx, revokeRaw); err != nil {
		t.Fatalf("落待吊销的令牌: %v", err)
	}
	revokeAt := time.Unix(1700000002, 987654321).In(time.FixedZone("东八区", 8*3600))
	if err := store.Revoke(ctx, revokeRaw.ID, revokeAt); err != nil {
		t.Fatalf("直接吊销: %v", err)
	}
	readRevoked, err := store.GetByHash(ctx, revokeRaw.SecretHash)
	if err != nil {
		t.Fatalf("读回被吊销的令牌: %v", err)
	}
	if readRevoked.RevokedAt.Nanosecond() != 0 {
		t.Fatalf("存储层没把吊销时刻的纳秒截掉 = %v", readRevoked.RevokedAt)
	}
	if readRevoked.RevokedAt.Location() != time.UTC {
		t.Fatalf("存储层没把吊销时刻的时区归到 UTC = %v", readRevoked.RevokedAt.Location())
	}
	if !readRevoked.RevokedAt.Equal(time.Unix(1700000002, 0).UTC()) {
		t.Fatalf("存储层归一后的吊销时刻 = %v,想要 %v", readRevoked.RevokedAt, time.Unix(1700000002, 0).UTC())
	}
}

// TestSQLiteUniqueViolationIsPrecise —— T45.29:唯一性冲突的判定必须**精确到扩展码**。
//
// ⚠️ **为什么钉这条** —— 主码 SQLITE_CONSTRAINT(19) 是**所有约束共用**的。
// NOT NULL=1299、CHECK=275、UNIQUE=2067、PRIMARYKEY=1555,低 8 位全都是 19。
// 只比主码的话,NOT NULL 冲突会被误报成「令牌已存在」。
func TestSQLiteUniqueViolationIsPrecise(t *testing.T) {
	s, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("开 sqlite: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	// ① **NOT NULL 冲突** —— name 列是 NOT NULL,这里直接绕过 Go 侧塞一个 NULL。
	_, err = s.db.Exec(
		`INSERT INTO access_token (id, name, secret_hash, created_at, revoked_at) VALUES (?, NULL, ?, ?, ?)`,
		"tok_3333333333333333", HashSecret("塞 NULL 的"), 1700000000, nil)
	if err == nil {
		t.Fatalf("没触发 NOT NULL 约束冲突")
	}
	if isUniqueViolation(err) {
		t.Fatalf("NOT NULL 冲突被误判成唯一性冲突: %v", err)
	}

	// ② **PRIMARYKEY 冲突** —— 撞 id。
	first := Token{
		ID:         "tok_4444444444444444",
		Name:       "先来的",
		SecretHash: HashSecret("先来的"),
		CreatedAt:  time.Unix(1700000000, 0).UTC(),
	}
	if err := s.Create(context.Background(), first); err != nil {
		t.Fatalf("落第一条: %v", err)
	}
	_, err = s.db.Exec(
		`INSERT INTO access_token (id, name, secret_hash, created_at, revoked_at) VALUES (?, ?, ?, ?, ?)`,
		first.ID, "后来的", HashSecret("后来的"), 1700000000, nil)
	if err == nil {
		t.Fatalf("没触发主键冲突")
	}
	if !isUniqueViolation(err) {
		t.Fatalf("主键冲突没被认出来: %v", err)
	}

	// ③ **UNIQUE 冲突** —— 撞 secret_hash。
	_, err = s.db.Exec(
		`INSERT INTO access_token (id, name, secret_hash, created_at, revoked_at) VALUES (?, ?, ?, ?, ?)`,
		"tok_5555555555555555", "撞哈希的", first.SecretHash, 1700000000, nil)
	if err == nil {
		t.Fatalf("没触发唯一性冲突")
	}
	if !isUniqueViolation(err) {
		t.Fatalf("唯一性冲突没被认出来: %v", err)
	}
}

// TestServiceCreateIsUnique —— T45.11:多次创建的 id 与 secret 都互不相同。
func TestServiceCreateIsUnique(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(NewMemoryStore(), func() time.Time { return fixedNow })
	if err != nil {
		t.Fatalf("造服务: %v", err)
	}
	ids := map[string]bool{}
	secrets := map[string]bool{}
	for i := 0; i < 100; i++ {
		tok, secret, err := svc.Create(ctx, "批量")
		if err != nil {
			t.Fatalf("创建令牌: %v", err)
		}
		if ids[tok.ID] {
			t.Fatalf("id 重复: %q", tok.ID)
		}
		if secrets[secret] {
			t.Fatalf("secret 重复")
		}
		ids[tok.ID] = true
		secrets[secret] = true
	}
}

// TestServiceNeedsStore —— T45.12:没有存储 ⇒ 造不出服务。
func TestServiceNeedsStore(t *testing.T) {
	if _, err := NewService(nil, nil); err == nil {
		t.Fatalf("没有存储却造出了服务")
	}
}
