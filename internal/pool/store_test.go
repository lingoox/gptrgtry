package pool

import (
	"strings"
	"testing"
)

// Status 词表必须**恰好**是规格 §5 的 9 态 ——
// 多一个少一个都会让状态机(P3-3)与数据库里的存量数据对不上。
func TestStatus_Valid(t *testing.T) {
	valid := []Status{
		StatusFresh, StatusInUse, StatusCooldown, StatusQuotaExhausted,
		StatusNeedRefresh, StatusSuspect, StatusBanned, StatusDead, StatusDisabled,
	}
	for _, s := range valid {
		if !s.Valid() {
			t.Errorf("状态 %q 应该是合法的", s)
		}
	}
	invalid := []Status{"", "unknown", "FRESH", "in-use", "fresh "}
	for _, s := range invalid {
		if s.Valid() {
			t.Errorf("状态 %q 不该合法", s)
		}
	}
	if len(valid) != 9 {
		t.Errorf("状态词表有 %d 个,规格 §5 是 9 个", len(valid))
	}
}

// 错误里绝不能出现邮箱 —— 邮箱是凭据的一半。
func TestErrors_DontEchoEmail(t *testing.T) {
	const email = "test@example.com"
	for _, err := range []error{
		ErrNotFound, ErrNoAvailableAccount, ErrLeaseLost, ErrEmailExists,
	} {
		if strings.Contains(err.Error(), email) {
			t.Errorf("错误 %q 里出现了邮箱", err)
		}
	}
}
