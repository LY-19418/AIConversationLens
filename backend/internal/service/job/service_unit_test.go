package job_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	jobsvc "github.com/ai-conversation-lens/backend/internal/service/job"
)

func TestCanRetry(t *testing.T) {
	cases := map[model.JobStatus]bool{
		model.JobFailed:    true,
		model.JobPartial:   true,
		model.JobQueued:    false,
		model.JobRunning:   false,
		model.JobSucceeded: false,
		model.JobSkipped:   false,
		model.JobCanceled:  false,
	}
	for st, want := range cases {
		if got := jobsvc.CanRetry(st); got != want {
			t.Fatalf("CanRetry(%s) = %v，期望 %v", st, got, want)
		}
	}
}

// TestJobListParamErrors 覆盖 A-18 参数错误：未知 status 10001、游标/分页非法 10005。
// 这些校验在访问仓库前完成，所以无需数据库即可验证。
func TestJobListParamErrors(t *testing.T) {
	svc := jobsvc.NewService(nil)
	ctx := context.Background()

	cases := []struct {
		name string
		q    jobsvc.ListQuery
		code apperr.Code
	}{
		{"未知 status", jobsvc.ListQuery{PageSize: 50, Statuses: []string{"bogus"}}, apperr.CodeInvalidParam},
		{"空 status", jobsvc.ListQuery{PageSize: 50, Statuses: []string{"  "}}, apperr.CodeInvalidParam},
		{"多个 status 之一未知", jobsvc.ListQuery{PageSize: 50, Statuses: []string{"failed", "done"}}, apperr.CodeInvalidParam},
		{"坏游标", jobsvc.ListQuery{PageSize: 50, Cursor: "not-a-cursor"}, apperr.CodeBadPagination},
		{"page_size 过小", jobsvc.ListQuery{PageSize: -1}, apperr.CodeBadPagination},
		{"page_size 过大", jobsvc.ListQuery{PageSize: 101}, apperr.CodeBadPagination},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, _, _, err := svc.List(ctx, 1, c.q)
			if !apperr.Is(err, c.code) {
				t.Fatalf("err = %v，期望错误码 %d", err, c.code)
			}
		})
	}
}

// TestJobDetailNullShape 对齐 contracts/a17-job.response.json：可空字段必须显式输出 null。
func TestJobDetailNullShape(t *testing.T) {
	raw, err := json.Marshal(dto.JobDetail{ID: 88, Status: "queued"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	wantKeys := []string{
		"id", "conversation_id", "job_type", "status", "attempt", "max_attempts",
		"from_seq_no", "to_seq_no", "error_code", "error_message", "provider", "model",
		"prompt_version", "skill_version", "stats", "created_at", "started_at",
		"finished_at", "duration_ms", "can_retry",
	}
	if len(got) != len(wantKeys) {
		t.Fatalf("A-17 字段数=%d，期望 %d: %s", len(got), len(wantKeys), raw)
	}
	for _, k := range wantKeys {
		if _, ok := got[k]; !ok {
			t.Fatalf("缺少字段 %q: %s", k, raw)
		}
	}
	for _, k := range []string{"error_code", "error_message", "provider", "model",
		"prompt_version", "skill_version", "stats", "started_at", "finished_at", "duration_ms"} {
		if string(got[k]) != "null" {
			t.Fatalf("%s = %s，期望 null", k, got[k])
		}
	}
}
