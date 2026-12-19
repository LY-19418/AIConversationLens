package apperr

import (
	"errors"
	"net/http"
	"testing"
)

func TestAllCodesHaveSpec(t *testing.T) {
	codes := []Code{
		CodeOK,
		CodeInvalidParam, CodeMalformedJSON, CodeUnsupported, CodeTooLong, CodeBadPagination, CodeBodyTooLarge,
		CodeMissingToken, CodeInvalidToken, CodeOriginForbidden,
		CodeNotFound, CodeConflict, CodeStateNotAllowed, CodeCategoryDepth, CodeTooManyCategories,
		CodeDuplicateCategory, CodeSystemCategory, CodeConversationGone, CodeTooManyMessages,
		CodeIdempotencyReuse, CodeSeqConflict, CodeJobNotFound, CodeJobNotRetryable, CodeBadTitle,
		CodeSyncInProgress, CodeOccurrenceMismatch, CodeDetachNotNeeded, CodeWouldEmptyQuestion, CodeSourceQuestionGone,
		CodeModelUnavailable, CodeModelTimeout, CodeSplitUnparsable, CodeSplitInvalid, CodeContextOverflow,
		CodeModelRateLimited, CodeSkillMissing, CodeModelCircuitOpen,
		CodeInternal, CodeDatabase, CodeNotReady,
	}
	for _, c := range codes {
		if !Known(c) {
			t.Fatalf("错误码 %d 不在表中", c)
		}
		if HTTPStatus(c) == 0 || Message(c) == "" {
			t.Fatalf("错误码 %d 缺少 HTTP 或文案", c)
		}
	}
}

func TestHTTPMapping(t *testing.T) {
	cases := map[Code]int{
		CodeInvalidParam:    http.StatusBadRequest,
		CodeBodyTooLarge:    http.StatusRequestEntityTooLarge,
		CodeMissingToken:    http.StatusUnauthorized,
		CodeOriginForbidden: http.StatusForbidden,
		CodeNotFound:        http.StatusNotFound,
		CodeSeqConflict:     http.StatusConflict,
		CodeSyncInProgress:  http.StatusTooManyRequests,
		CodeModelTimeout:    http.StatusGatewayTimeout,
		CodeNotReady:        http.StatusServiceUnavailable,
	}
	for code, want := range cases {
		if got := New(code).HTTP; got != want {
			t.Fatalf("code %d HTTP = %d, want %d", code, got, want)
		}
	}
}

func TestFromPlainError(t *testing.T) {
	e := From(errors.New("boom"))
	if e.Code != CodeInternal || e.HTTP != http.StatusInternalServerError {
		t.Fatalf("From = %+v", e)
	}
}

func TestDetailsAndCause(t *testing.T) {
	e := NewDetail(CodeInvalidParam, "title", "长度必须为 4-40 个字符").WithCause(errors.New("x"))
	if len(e.Details) != 1 || e.Details[0].Field != "title" {
		t.Fatalf("details = %+v", e.Details)
	}
	if !errors.Is(e, e.cause) && e.Unwrap() == nil {
		t.Fatal("cause 应可获取")
	}
	if Is(e, CodeInvalidParam) != true {
		t.Fatal("Is 应识别业务码")
	}
}
