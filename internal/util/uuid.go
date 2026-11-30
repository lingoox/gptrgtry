package util

import (
	"crypto/rand"
	"fmt"
)

// NewUUID 生成 v4 UUID(小写十六进制,8-4-4-4-12 分段)。
//
// 这是全仓唯一的 UUID 生成点:设备 id、authorize 的 state/nonce、
// 请求头里的 x-access-flow-invocation-id / x-openai-document-navigation-id
// 都依赖同一个格式,拷贝多份迟早漂移。
//
// crypto/rand.Read 在现代 Go 上不会返回错误;真失败了说明进程已经不可恢复,
// 所以这里重试几次之后直接 panic —— 返回空串会让调用方静默地带上一个空值
// (空设备 id、空 state、空 nonce),那种错比直接崩掉难查得多。
func NewUUID() string {
	var b [16]byte
	var lastErr error
	for i := 0; i < 3; i++ {
		if _, err := rand.Read(b[:]); err != nil {
			lastErr = err
			continue
		}
		b[6] = (b[6] & 0x0f) | 0x40
		b[8] = (b[8] & 0x3f) | 0x80
		return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
	}
	panic(fmt.Sprintf("util: crypto/rand failed to generate UUID: %v", lastErr))
}
