package pool

import (
	"strings"
	"testing"

	"gptrgtry/internal/browserfp"
)

// 模板 id 必须能在模板库里找到 —— 找不到时 Identity 要报错,
// 绝不能回落到随机模板(那会让这个号的画像变掉)。
func TestAccountIdentity_ResolvesTemplate(t *testing.T) {
	a := Account{
		ID:            7,
		Email:         "test@example.com",
		FingerprintID: 1,
		DeviceID:      "test-device-1",
		SessionID:     "test-session-1",
		ProxyURL:      "http://127.0.0.1:1080",
		ProxyIdentity: "test-proxy-identity",
	}
	id, err := a.Identity()
	if err != nil {
		t.Fatalf("Identity: %v", err)
	}
	if id.Template.ID != a.FingerprintID {
		t.Errorf("模板 id = %d,想要 %d", id.Template.ID, a.FingerprintID)
	}
	if id.Template.UA == "" {
		t.Error("模板的 UA 是空的")
	}
	if id.DeviceID != "test-device-1" || id.SessionID != "test-session-1" {
		t.Errorf("设备/会话对不上: %q / %q", id.DeviceID, id.SessionID)
	}
	if id.ProxyURL != "http://127.0.0.1:1080" || id.ProxyIdentity != "test-proxy-identity" {
		t.Errorf("代理绑定对不上: %q / %q", id.ProxyURL, id.ProxyIdentity)
	}
}

// 模板 id 不存在时必须报错,且**错误文本里不能有邮箱**。
func TestAccountIdentity_UnknownTemplateIsError(t *testing.T) {
	a := Account{
		ID:            7,
		Email:         "test@example.com",
		FingerprintID: 999999,
		DeviceID:      "test-device-1",
	}
	_, err := a.Identity()
	if err == nil {
		t.Fatal("模板 id 不存在时想要报错,却成功了")
	}
	if strings.Contains(err.Error(), a.Email) {
		t.Errorf("错误文本里出现了邮箱: %v", err)
	}
}

// session 回落规则:空 ⇒ 顶 DeviceID;非空 ⇒ 用它自己的。
func TestIdentity_EffectiveSessionID(t *testing.T) {
	if got := (Identity{DeviceID: "test-device-1"}).EffectiveSessionID(); got != "test-device-1" {
		t.Errorf("空 session 的回落值 = %q,想要 %q", got, "test-device-1")
	}
	if got := (Identity{DeviceID: "test-device-1", SessionID: "test-session-1"}).EffectiveSessionID(); got != "test-session-1" {
		t.Errorf("有 session 时的值 = %q,想要 %q", got, "test-session-1")
	}
}

// 模板库必须真的有 id 1 —— 上面第一条测试依赖它。
func TestAccountIdentity_TemplateLibraryHasID1(t *testing.T) {
	if _, ok := browserfp.TemplateByID(1); !ok {
		t.Fatal("模板库里没有 id=1")
	}
}
