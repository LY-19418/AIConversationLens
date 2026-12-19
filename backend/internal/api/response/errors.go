package response

import (
	"github.com/gin-gonic/gin"

	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

// 错误码常量在本包转发一份，handler 只依赖 response，不直接依赖 pkg 路径。
const (
	CodeOK               = apperr.CodeOK
	CodeInvalidParam     = apperr.CodeInvalidParam
	CodeMalformedJSON    = apperr.CodeMalformedJSON
	CodeUnsupported      = apperr.CodeUnsupported
	CodeTooLong          = apperr.CodeTooLong
	CodeBadPagination    = apperr.CodeBadPagination
	CodeBodyTooLarge     = apperr.CodeBodyTooLarge
	CodeMissingToken     = apperr.CodeMissingToken
	CodeInvalidToken     = apperr.CodeInvalidToken
	CodeNotFound         = apperr.CodeNotFound
	CodeConversationGone = apperr.CodeConversationGone
	CodeTooManyMessages  = apperr.CodeTooManyMessages
	CodeIdempotencyReuse = apperr.CodeIdempotencyReuse
	CodeSeqConflict      = apperr.CodeSeqConflict
	CodeSyncInProgress   = apperr.CodeSyncInProgress
	CodeInternal         = apperr.CodeInternal
	CodeDatabase         = apperr.CodeDatabase
	CodeNotReady         = apperr.CodeNotReady
)

// Err 是 handler 中构造业务错误的快捷方式。
func Err(code apperr.Code) *apperr.Error { return apperr.New(code) }

// ErrDetail 构造带字段原因的校验错误。
func ErrDetail(code apperr.Code, field, reason string) *apperr.Error {
	return apperr.NewDetail(code, field, reason)
}

// BindError 把绑定/解析错误映射为统一业务码。
func BindError(err error) *apperr.Error {
	if err == nil {
		return nil
	}
	return apperr.New(apperr.CodeInvalidParam).WithCause(err)
}

// InvalidParam 返回 10001。
func InvalidParam(field, reason string) *apperr.Error {
	return apperr.NewDetail(apperr.CodeInvalidParam, field, reason)
}

// BadPagination 返回 10005。
func BadPagination(reason string) *apperr.Error {
	return apperr.NewDetail(apperr.CodeBadPagination, "cursor", reason)
}

var _ = gin.Context{}
