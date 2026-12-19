// Package response 实现统一响应包裹：{code, message, data, request_id, details?}。
package response

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	"github.com/ai-conversation-lens/backend/internal/pkg/reqid"
)

// Envelope 是所有接口的响应体。
type Envelope struct {
	Code      int             `json:"code"`
	Message   string          `json:"message"`
	Data      any             `json:"data"`
	RequestID string          `json:"request_id"`
	Details   []apperr.Detail `json:"details,omitempty"`
}

// Page 是游标分页的公共结构。
type Page struct {
	PageSize   int     `json:"page_size"`
	NextCursor *string `json:"next_cursor"`
	HasMore    bool    `json:"has_more"`
	Total      *int64  `json:"total,omitempty"`
}

// PageData 是分页响应的 data 形态。
type PageData struct {
	Items   any  `json:"items"`
	Summary any  `json:"summary,omitempty"`
	Page    Page `json:"page"`
}

// RequestID 从 gin 上下文取请求 ID。
func RequestID(c *gin.Context) string {
	if v, ok := c.Get(reqid.GinKey()); ok {
		if s, ok := v.(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// OK 返回成功响应。
func OK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, Envelope{Code: 0, Message: "ok", Data: data, RequestID: RequestID(c)})
}

// OKWithDetails 返回带提示 details 的成功响应（如 A-10 标题重名提示）。
func OKWithDetails(c *gin.Context, data any, details []apperr.Detail) {
	c.JSON(http.StatusOK, Envelope{
		Code: 0, Message: "ok", Data: data,
		RequestID: RequestID(c), Details: details,
	})
}

// OKWithStatus 用指定 HTTP 状态码返回成功包裹（如 201）。
func OKWithStatus(c *gin.Context, status int, data any) {
	c.JSON(status, Envelope{Code: 0, Message: "ok", Data: data, RequestID: RequestID(c)})
}

// PageOK 返回分页成功响应。
func PageOK(c *gin.Context, items any, p Page) {
	PageOKWithSummary(c, items, nil, p)
}

// PageOKWithSummary 返回带 summary 的分页成功响应。
func PageOKWithSummary(c *gin.Context, items any, summary any, p Page) {
	OK(c, PageData{Items: items, Summary: summary, Page: p})
}

// Fail 按错误返回失败响应并写入对应 HTTP 状态码。
func Fail(c *gin.Context, err error) {
	e := apperr.From(err)
	if e == nil {
		OK(c, nil)
		return
	}
	status := e.HTTP
	if status == 0 {
		status = apperr.HTTPStatus(e.Code)
	}
	body := Envelope{
		Code:      int(e.Code),
		Message:   e.Message,
		Data:      nil,
		RequestID: RequestID(c),
		Details:   e.Details,
	}
	c.JSON(status, body)
}

// Abort 返回失败响应并终止后续 handler。
func Abort(c *gin.Context, err error) {
	Fail(c, err)
	c.Abort()
}

// NoContent 返回 204。
func NoContent(c *gin.Context) {
	c.Status(http.StatusNoContent)
}
