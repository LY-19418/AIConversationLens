package question

import (
	"testing"

	"github.com/ai-conversation-lens/backend/internal/model"
)

func TestDisplayStatus(t *testing.T) {
	cases := []struct {
		status        model.QuestionStatus
		hasIncomplete bool
		want          string
	}{
		{model.QuestionProcessing, false, "processing"},
		{model.QuestionProcessing, true, "processing"},
		{model.QuestionNeedsRetry, true, "needs_retry"},
		{model.QuestionReady, true, "incomplete"},
		{model.QuestionReady, false, "ready"},
	}
	for _, c := range cases {
		if got := DisplayStatus(c.status, c.hasIncomplete); got != c.want {
			t.Fatalf("DisplayStatus(%s,%v) = %s，期望 %s", c.status, c.hasIncomplete, got, c.want)
		}
	}
}
