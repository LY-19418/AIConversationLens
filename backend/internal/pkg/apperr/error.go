// Package apperr 定义全项目统一的业务错误类型与错误码。
//
// 错误码唯一事实来源是 docs/03 4.6。新增码只能落在对应段位的下一个空闲号，
// 并且必须同时更新本文件与 docs/03 4.6。
package apperr

import (
	"errors"
	"fmt"
	"net/http"
)

// Code 是业务错误码。0 表示成功。
type Code int

// 段位：1xxxx=请求/参数，2xxxx=鉴权，3xxxx=业务，4xxxx=AI，5xxxx=系统。
const (
	CodeOK Code = 0

	CodeInvalidParam    Code = 10001
	CodeMalformedJSON   Code = 10002
	CodeUnsupported     Code = 10003
	CodeTooLong         Code = 10004
	CodeBadPagination   Code = 10005
	CodeBodyTooLarge    Code = 10006
	CodeMissingToken    Code = 20001
	CodeInvalidToken    Code = 20002
	CodeOriginForbidden Code = 20003

	CodeNotFound           Code = 30001
	CodeConflict           Code = 30002
	CodeStateNotAllowed    Code = 30003
	CodeCategoryDepth      Code = 30004
	CodeTooManyCategories  Code = 30005
	CodeDuplicateCategory  Code = 30006
	CodeSystemCategory     Code = 30007
	CodeConversationGone   Code = 30008
	CodeTooManyMessages    Code = 30009
	CodeIdempotencyReuse   Code = 30010
	CodeSeqConflict        Code = 30011
	CodeJobNotFound        Code = 30012
	CodeJobNotRetryable    Code = 30013
	CodeBadTitle           Code = 30014
	CodeSyncInProgress     Code = 30015
	CodeOccurrenceMismatch Code = 30016
	CodeDetachNotNeeded    Code = 30017
	CodeWouldEmptyQuestion Code = 30018
	CodeSourceQuestionGone Code = 30019

	CodeModelUnavailable Code = 40001
	CodeModelTimeout     Code = 40002
	CodeSplitUnparsable  Code = 40003
	CodeSplitInvalid     Code = 40004
	CodeContextOverflow  Code = 40005
	CodeModelRateLimited Code = 40006
	CodeSkillMissing     Code = 40007
	CodeModelCircuitOpen Code = 40008

	CodeInternal Code = 50001
	CodeDatabase Code = 50002
	CodeNotReady Code = 50003
)

// spec 是错误码的不可变元数据。
type spec struct {
	HTTP    int
	Message string
}

// specs 与 docs/03 4.6 逐行对应；message 可直接展示给用户。
var specs = map[Code]spec{
	CodeOK: {http.StatusOK, "ok"},

	CodeInvalidParam:    {http.StatusBadRequest, "请求参数不正确"},
	CodeMalformedJSON:   {http.StatusBadRequest, "请求格式无法解析"},
	CodeUnsupported:     {http.StatusBadRequest, "不支持的取值"},
	CodeTooLong:         {http.StatusBadRequest, "内容长度超出限制"},
	CodeBadPagination:   {http.StatusBadRequest, "分页参数不正确"},
	CodeBodyTooLarge:    {http.StatusRequestEntityTooLarge, "请求内容过大"},
	CodeMissingToken:    {http.StatusUnauthorized, "缺少访问令牌"},
	CodeInvalidToken:    {http.StatusUnauthorized, "访问令牌不正确"},
	CodeOriginForbidden: {http.StatusForbidden, "来源不被允许"},

	CodeNotFound:           {http.StatusNotFound, "目标不存在"},
	CodeConflict:           {http.StatusConflict, "数据已被修改，请刷新后重试"},
	CodeStateNotAllowed:    {http.StatusConflict, "当前状态不允许该操作"},
	CodeCategoryDepth:      {http.StatusBadRequest, "目录层级超出限制"},
	CodeTooManyCategories:  {http.StatusBadRequest, "一个问题的目录数量超出限制"},
	CodeDuplicateCategory:  {http.StatusConflict, "已存在同名目录"},
	CodeSystemCategory:     {http.StatusBadRequest, "系统目录不支持该操作"},
	CodeConversationGone:   {http.StatusNotFound, "会话不存在或已被删除"},
	CodeTooManyMessages:    {http.StatusBadRequest, "单次同步的消息数量超出限制"},
	CodeIdempotencyReuse:   {http.StatusConflict, "幂等键已被用于不同内容"},
	CodeSeqConflict:        {http.StatusConflict, "消息顺序冲突，请重试"},
	CodeJobNotFound:        {http.StatusNotFound, "任务不存在"},
	CodeJobNotRetryable:    {http.StatusConflict, "任务当前不可重试"},
	CodeBadTitle:           {http.StatusBadRequest, "标题不符合要求"},
	CodeSyncInProgress:     {http.StatusTooManyRequests, "上一次同步仍在处理中"},
	CodeOccurrenceMismatch: {http.StatusConflict, "该片段不属于当前问题"},
	CodeDetachNotNeeded:    {http.StatusConflict, "该片段无需移出"},
	CodeWouldEmptyQuestion: {http.StatusUnprocessableEntity, "该操作会产生空问题"},
	CodeSourceQuestionGone: {http.StatusConflict, "原问题已不存在，无法完成该操作"},

	CodeModelUnavailable: {http.StatusBadGateway, "模型服务暂时不可用"},
	CodeModelTimeout:     {http.StatusGatewayTimeout, "模型服务响应超时"},
	CodeSplitUnparsable:  {http.StatusBadGateway, "问题整理结果无法解析"},
	CodeSplitInvalid:     {http.StatusBadGateway, "问题整理结果不符合要求"},
	CodeContextOverflow:  {http.StatusBadRequest, "内容过长，超出模型上下文"},
	CodeModelRateLimited: {http.StatusTooManyRequests, "模型调用过于频繁"},
	CodeSkillMissing:     {http.StatusInternalServerError, "缺少必需的 AI 技能配置"},
	CodeModelCircuitOpen: {http.StatusServiceUnavailable, "模型连续失败，已暂停自动处理"},

	CodeInternal: {http.StatusInternalServerError, "服务内部错误"},
	CodeDatabase: {http.StatusInternalServerError, "数据访问失败"},
	CodeNotReady: {http.StatusServiceUnavailable, "服务尚未就绪"},
}

// Detail 是字段级失败原因，仅在参数校验失败时返回。
type Detail struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

// Error 是带业务码的错误。message 永远可直接展示，不含 SQL/堆栈/表名。
type Error struct {
	Code    Code
	Message string
	HTTP    int
	Details []Detail
	cause   error
}

// Error 实现 error 接口。它只暴露业务码与可展示文案，便于日志脱敏。
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("apperr %d: %s", e.Code, e.Message)
}

// Unwrap 返回底层原因，仅供日志排查；不会写到响应体。
func (e *Error) Unwrap() error { return e.cause }

// WithDetails 追加字段级原因（链式，返回副本）。
func (e *Error) WithDetails(details ...Detail) *Error {
	if e == nil {
		return nil
	}
	cp := *e
	cp.Details = append(append([]Detail{}, e.Details...), details...)
	return &cp
}

// WithCause 附加底层原因（链式，返回副本）。不会展示给客户端。
func (e *Error) WithCause(cause error) *Error {
	if e == nil {
		return nil
	}
	cp := *e
	cp.cause = cause
	return &cp
}

// WithMessage 覆盖默认文案（用于给出更具体的可展示提示）。
func (e *Error) WithMessage(msg string) *Error {
	if e == nil {
		return nil
	}
	cp := *e
	cp.Message = msg
	return &cp
}

// New 按错误码构造错误，HTTP 状态码与默认文案取自错误码表。
func New(code Code) *Error {
	s, ok := specs[code]
	if !ok {
		s = specs[CodeInternal]
		code = CodeInternal
	}
	return &Error{Code: code, Message: s.Message, HTTP: s.HTTP}
}

// NewDetail 按错误码构造错误并附带一个字段级原因。
func NewDetail(code Code, field, reason string) *Error {
	return New(code).WithDetails(Detail{Field: field, Reason: reason})
}

// From 把任意 error 归一为 *Error；非业务错误一律 50001，原始原因只留在 cause。
func From(err error) *Error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return New(CodeInternal).WithCause(err)
}

// Is 判断错误是否为指定业务码。
func Is(err error, code Code) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.Code == code
	}
	return false
}

// HTTPStatus 返回错误码对应的 HTTP 状态码。
func HTTPStatus(code Code) int {
	if s, ok := specs[code]; ok {
		return s.HTTP
	}
	return http.StatusInternalServerError
}

// Message 返回错误码的默认可展示文案。
func Message(code Code) string {
	if s, ok := specs[code]; ok {
		return s.Message
	}
	return specs[CodeInternal].Message
}

// Known 报告错误码是否在冻结表中。
func Known(code Code) bool {
	_, ok := specs[code]
	return ok
}
