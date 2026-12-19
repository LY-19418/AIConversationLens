// Package hashx 提供哈希与摘要素材。
package hashx

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
)

// SHA256Hex 返回小写十六进制 sha256（64 字符）。
func SHA256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// SHA256Bytes 返回 sha256 原始摘要。
func SHA256Bytes(b []byte) []byte {
	sum := sha256.Sum256(b)
	return sum[:]
}

// SHA1Hex 返回小写十六进制 sha1（40 字符）。用于平台会话 ID 缺失时的替代值。
func SHA1Hex(s string) string {
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

// ConstantTimeEqual 比较两个十六进制摘要是否相等（长度必须一致）。
func ConstantTimeEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var diff byte
	for i := 0; i < len(a); i++ {
		diff |= a[i] ^ b[i]
	}
	return diff == 0
}
