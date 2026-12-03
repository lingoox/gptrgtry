package token

import (
	"context"
	"errors"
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

// TestStoreSuite —— T45.4~T45.10:内存实现与 SQLite 实现**共用同一套用例**。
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
}

// runStoreSuite 是两个实现共用的那套用例。
func runStoreSuite(t *testing.T, open func(t *testing.T) Store) {
	t.Helper()
	ctx := context.Background()

	// ⚠️ **时钟是可变的** —— T45.9 要证明「重复吊销不改时刻」,
	// 那就得让两次吊销发生在**不同时刻**。
	now := fixedNow
	svc, err := NewService(open(t), func() time.Time { return now })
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
	for _, f := range []string{list[0].ID, list[0].Name, list[0].SecretHash} {
		if strings.Contains(f, secret) {
			t.Fatalf("存储里有字段含明文 secret")
		}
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
