// Package pagination 实现 docs/03 4.1.3 的 opaque base64 游标分页。
package pagination

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// DefaultPageSize 与 MaxPageSize 是冻结口径。
const (
	DefaultPageSize = 50
	MaxPageSize     = 100
)

// ErrInvalid 表示游标或分页参数不合法（对应错误码 10005）。
var ErrInvalid = errors.New("pagination: invalid cursor")

// Cursor 是 keyset 分页位置：时间（毫秒）+ id。
type Cursor struct {
	TimeMS int64
	ID     int64
}

// Encode 把时间与 id 编码为 opaque base64 字符串。
func Encode(t time.Time, id int64) string {
	return EncodeValues(t.UnixMilli(), id)
}

// EncodeValues 用毫秒时间戳与 id 编码游标。
func EncodeValues(ms int64, id int64) string {
	raw := strconv.FormatInt(ms, 10) + "|" + strconv.FormatInt(id, 10)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// Decode 解析游标；空字符串返回 ErrInvalid，调用方应先判空。
func Decode(s string) (Cursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		// 兼容带 padding 的标准 base64 编码
		raw, err = base64.URLEncoding.DecodeString(strings.TrimSpace(s))
		if err != nil {
			return Cursor{}, ErrInvalid
		}
	}
	parts := strings.SplitN(string(raw), "|", 2)
	if len(parts) != 2 {
		return Cursor{}, ErrInvalid
	}
	ms, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || ms < 0 {
		return Cursor{}, ErrInvalid
	}
	id, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || id < 0 {
		return Cursor{}, ErrInvalid
	}
	return Cursor{TimeMS: ms, ID: id}, nil
}

// Time 把游标时间还原为 UTC 时间。
func (c Cursor) Time() time.Time {
	return time.UnixMilli(c.TimeMS).UTC()
}

// ParsePageSize 解析 page_size：缺省 50，越界或非数字返回 ErrInvalid。
func ParsePageSize(raw string) (int, error) {
	if strings.TrimSpace(raw) == "" {
		return DefaultPageSize, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 1 || n > MaxPageSize {
		return 0, fmt.Errorf("%w: page_size", ErrInvalid)
	}
	return n, nil
}
