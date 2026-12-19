// Package reqid 保存请求 ID 的生成与上下文传递逻辑。
package reqid

import (
	"crypto/rand"
	"fmt"
)

// Header 是请求 ID 的 HTTP 头。客户端可传入，否则服务端生成。
const Header = "X-Request-Id"

// ginKey 是 gin.Context 中的键名。
const ginKey = "request_id"

// New 生成 UUID v4 形式的请求 ID。
func New() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "req-fallback"
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// GinKey 返回 gin.Context 的存取键。
func GinKey() string { return ginKey }
