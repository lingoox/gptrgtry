package proxy

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// fakeProvider 是按顺序循环发牌的假代理来源。
type fakeProvider struct {
	urls []string
	idx  int
}

func (f *fakeProvider) Next(ctx context.Context) (*Proxy, error) {
	if len(f.urls) == 0 {
		return nil, ErrPoolExhausted
	}
	u := f.urls[f.idx]
	f.idx = (f.idx + 1) % len(f.urls)
	return &Proxy{URL: u}, nil
}

func (f *fakeProvider) Len() int { return len(f.urls) }

func (f *fakeProvider) Close() error { return nil }

// fakeProber 是假的出口探测器:按代理 URL 返回预设的出口 IP。
type fakeProber struct {
	exits map[string]Exit
	errs  map[string]error
}

func (f *fakeProber) Probe(ctx context.Context, proxyURL string) (Exit, error) {
	if err, ok := f.errs[proxyURL]; ok {
		return Exit{}, err
	}
	exit, ok := f.exits[proxyURL]
	if !ok {
		return Exit{}, errors.New("no exit")
	}
	return exit, nil
}

func TestPool_SkipsUnreachableProxy(t *testing.T) {
	pool := NewPool(
		&fakeProvider{urls: []string{"http://a:1", "http://b:2"}},
		PoolConfig{Prober: &fakeProber{
			exits: map[string]Exit{"http://b:2": {IP: "2.2.2.2"}},
			errs:  map[string]error{"http://a:1": errors.New("dial timeout")},
		}},
	)
	got, err := pool.Next(context.Background())
	if err != nil {
		t.Fatalf("Next 报错: %v", err)
	}
	if got.URL != "http://b:2" {
		t.Errorf("= %q, want %q", got.URL, "http://b:2")
	}
	if got.ExitIP != "2.2.2.2" {
		t.Errorf("ExitIP = %q, want %q", got.ExitIP, "2.2.2.2")
	}
}

func TestPool_SkipsUsedExitIP(t *testing.T) {
	// 两个代理共用同一个出口 —— 这种必须被当成同一个出口,
	// 否则「一个账号一个出口 IP」这条约束就漏了。
	pool := NewPool(
		&fakeProvider{urls: []string{"http://a:1", "http://b:2"}},
		PoolConfig{Prober: &fakeProber{exits: map[string]Exit{
			"http://a:1": {IP: "1.1.1.1"},
			"http://b:2": {IP: "1.1.1.1"},
		}}},
	)
	// 先拿一个,把出口用掉。
	if _, err := pool.Next(context.Background()); err != nil {
		t.Fatalf("第一次 Next 报错: %v", err)
	}
	if _, err := pool.Next(context.Background()); err == nil {
		t.Fatal("同一出口 IP 的第二个代理应该被跳过")
	} else if !errors.Is(err, ErrNoProxy) {
		t.Errorf("错误 = %v, want ErrNoProxy", err)
	}
}

func TestPool_SkipsIPsFromPreviousRuns(t *testing.T) {
	pool := NewPool(
		&fakeProvider{urls: []string{"http://a:1", "http://b:2"}},
		PoolConfig{
			Prober: &fakeProber{exits: map[string]Exit{
				"http://a:1": {IP: "1.1.1.1"},
				"http://b:2": {IP: "2.2.2.2"},
			}},
			// 上一次运行用过的出口。
			UsedIPs: map[string]bool{"1.1.1.1": true},
		},
	)
	got, err := pool.Next(context.Background())
	if err != nil {
		t.Fatalf("Next 报错: %v", err)
	}
	if got.URL != "http://b:2" {
		t.Errorf("= %q, want %q", got.URL, "http://b:2")
	}
}

func TestPool_RecordsUsedIP(t *testing.T) {
	pool := NewPool(
		&fakeProvider{urls: []string{"http://a:1"}},
		PoolConfig{Prober: &fakeProber{exits: map[string]Exit{"http://a:1": {IP: "9.9.9.9"}}}},
	)
	if _, err := pool.Next(context.Background()); err != nil {
		t.Fatalf("Next 报错: %v", err)
	}
	if !pool.UsedIPs()["9.9.9.9"] {
		t.Errorf("用过的出口 IP 没被记下来: %v", pool.UsedIPs())
	}
}

func TestPool_WithoutProbe(t *testing.T) {
	pool := NewPool(
		&fakeProvider{urls: []string{"http://a:1", "http://b:2"}},
		PoolConfig{},
	)
	got, err := pool.Next(context.Background())
	if err != nil {
		t.Fatalf("Next 报错: %v", err)
	}
	if got.URL != "http://a:1" {
		t.Errorf("= %q", got.URL)
	}
	if got.ExitIP != "" {
		t.Errorf("不探活时 ExitIP 应该为空, got %q", got.ExitIP)
	}
}

// TestPool_AllProbesFail 全部探不通时,报错要说清是「代理挂了」。
//
// 之前这类情况报的是「no unused exit ip(0 already used)」——
// 用户会得出「出口都跑过号了,该换池子」的错误结论,
// 而真实原因是「池子里的代理全连不上,该修代理」。
func TestPool_AllProbesFail(t *testing.T) {
	pool := NewPool(
		&fakeProvider{urls: []string{"http://a:1", "http://b:2"}},
		PoolConfig{Prober: &fakeProber{
			errs: map[string]error{
				"http://a:1": errors.New("dial tcp: connection refused"),
				"http://b:2": errors.New("dial tcp: connection refused"),
			},
		}},
	)
	_, err := pool.Next(context.Background())
	if err == nil {
		t.Fatal("全部探不通应该报错")
	}
	if !errors.Is(err, ErrNoProxy) {
		t.Errorf("错误 = %v, want ErrNoProxy", err)
	}
	if !strings.Contains(err.Error(), "探不通") {
		t.Errorf("错误里没说是探不通: %v", err)
	}
	// 真正的失败原因要带上,不然用户没法判断该修代理还是该换池子。
	if !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("错误里没有最后一次探测失败的原因: %v", err)
	}
}

// TestPool_AllExitsUsed 出口全用完时,报错要说清是「出口用完了」。
func TestPool_AllExitsUsed(t *testing.T) {
	pool := NewPool(
		&fakeProvider{urls: []string{"http://a:1", "http://b:2"}},
		PoolConfig{
			Prober: &fakeProber{exits: map[string]Exit{
				"http://a:1": {IP: "1.1.1.1"},
				"http://b:2": {IP: "2.2.2.2"},
			}},
			UsedIPs: map[string]bool{"1.1.1.1": true, "2.2.2.2": true},
		},
	)
	_, err := pool.Next(context.Background())
	if err == nil {
		t.Fatal("出口都用完了应该报错")
	}
	if !strings.Contains(err.Error(), "跑过号") {
		t.Errorf("错误里没说是出口用完了: %v", err)
	}
}
