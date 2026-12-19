package job_test

// A2 / N-D01-3 集成测试公共夹具。所有用例共用 pipeline_integration_test.go 的 TestMain：
// 一次性库 ai_lens_followup_a2，结束整体 DROP，不触碰 ai_lens_dev / ai_lens_d01_accept。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/model"
	syncsvc "github.com/ai-conversation-lens/backend/internal/service/sync"
)

const a2DefaultTitle = "A2刷新后的统一标题"

// a2Pipeline 是 A2 可控假管线：Split 被调用即失败并计数；Match/Enrich 按注入函数返回，默认成功。
type a2Pipeline struct {
	splitCalls  int
	matchCalls  int
	enrichCalls int
	lastMatch   ai.MatchRequest
	lastEnrich  ai.PipelineRequest
	matchFn     func(context.Context, ai.MatchRequest) (ai.MatchVerdict, error)
	enrichFn    func(context.Context, ai.PipelineRequest) (ai.PipelineResult, error)
}

func (p *a2Pipeline) Split(context.Context, ai.SplitRequest) (ai.SplitResult, error) {
	p.splitCalls++
	return ai.SplitResult{}, errors.New("title_refresh 不得调用 Split")
}

func (p *a2Pipeline) Match(ctx context.Context, req ai.MatchRequest) (ai.MatchVerdict, error) {
	p.matchCalls++
	p.lastMatch = req
	if p.matchFn != nil {
		return p.matchFn(ctx, req)
	}
	var target int64
	if len(req.Candidates) > 0 {
		target = req.Candidates[0].QuestionID
	}
	return ai.MatchVerdict{Verdict: ai.VerdictSame, Score: 0.92, TargetQuestionID: target, Reason: "fake same"}, nil
}

func (p *a2Pipeline) Enrich(ctx context.Context, req ai.PipelineRequest) (ai.PipelineResult, error) {
	p.enrichCalls++
	p.lastEnrich = req
	if p.enrichFn != nil {
		return p.enrichFn(ctx, req)
	}
	return a2OKResult(a2DefaultTitle), nil
}

func a2OKResult(title string) ai.PipelineResult {
	return ai.PipelineResult{
		Segments: []ai.SegmentedQuestion{{Title: title}},
		Meta: ai.Meta{
			Provider: "a2-fake", Model: "a2-model",
			PromptVersion: "enrich-test-1.0", SkillVersion: "1.0.0", Stage: "enrich",
		},
	}
}

// a2TitleJobs 返回会话的全部 title_refresh 任务（按 id 升序）。
func a2TitleJobs(t *testing.T, gdb *gorm.DB, convID uint64) []model.SplitJob {
	t.Helper()
	var jobs []model.SplitJob
	if err := gdb.Where("conversation_id = ? AND job_type = ?", convID, model.JobTitleRefresh).
		Order("id ASC").Find(&jobs).Error; err != nil {
		t.Fatalf("查 title_refresh 任务: %v", err)
	}
	return jobs
}

// a2SyncUserEdit 通过真实同步服务把 seq 号上的 user 消息改为 content，触发既有 D-01 入队行为。
func a2SyncUserEdit(t *testing.T, gdb *gorm.DB, conv *model.Conversation, seq int, content string) *dto.SyncData {
	t.Helper()
	msgID := fmt.Sprintf("%s-%d", conv.PlatformConversationID, seq)
	nowText := time.Now().UTC().Format(time.RFC3339)
	req := dto.SyncRequest{
		ClientVersion: "0.1.0", AdapterVersion: "ds-1.0.0", CollectedAt: nowText,
		Conversation: dto.SyncConversation{
			Platform: "deepseek", PlatformConversationID: conv.PlatformConversationID,
			Title: conv.Title, URL: conv.URL,
		},
		Messages: []dto.SyncMessage{{
			ClientIndex: 0, Role: "user", Content: content, ContentFormat: "markdown",
			PlatformMessageID: &msgID, CollectedAt: nowText,
		}},
	}
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("序列化同步请求: %v", err)
	}
	data, err := syncsvc.New(gdb).Sync(context.Background(), 1, fmt.Sprintf("a2-sync-%d", time.Now().UnixNano()), raw)
	if err != nil {
		t.Fatalf("Sync(user 编辑 seq%d): %v", seq, err)
	}
	return data
}

// a2AddOccurrence 在已有问题上追加一个片段（区间 [startSeq, endSeq]，代表回答为 answerSeq）。
func a2AddOccurrence(t *testing.T, gdb *gorm.DB, conv *model.Conversation, q *model.Question, startSeq, endSeq, answerSeq int) model.QuestionOccurrence {
	t.Helper()
	var msgs []model.Message
	if err := gdb.Where("conversation_id = ? AND seq_no IN ?", conv.ID, []int{startSeq, endSeq, answerSeq}).
		Order("seq_no ASC").Find(&msgs).Error; err != nil {
		t.Fatalf("读片段消息: %v", err)
	}
	bySeq := make(map[int]model.Message, len(msgs))
	for _, m := range msgs {
		bySeq[m.SeqNo] = m
	}
	start, ok1 := bySeq[startSeq]
	end, ok2 := bySeq[endSeq]
	answer, ok3 := bySeq[answerSeq]
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("构造片段缺少消息 start=%v end=%v answer=%v", ok1, ok2, ok3)
	}
	now := time.Now().UTC()
	preview := answer.Content
	answerID := answer.ID
	occ := &model.QuestionOccurrence{
		QuestionID: q.ID, ConversationID: conv.ID, UserID: 1,
		StartMessageID: start.ID, EndMessageID: end.ID, AnswerMessageID: &answerID,
		StartSeqNo: startSeq, EndSeqNo: endSeq, QuestionContent: start.Content,
		AnswerPreview: &preview, AnswerPreviewCharCount: uint32(len([]rune(preview))),
		AnswerStatus: model.AnswerComplete, ContentHash: strings.Repeat("e", 64),
		Source: model.SourceAI, CreatedAt: now, UpdatedAt: now,
	}
	if err := gdb.Create(occ).Error; err != nil {
		t.Fatalf("建第二片段: %v", err)
	}
	return *occ
}

// a2SeedTwoOccurrenceQuestion 建一个拥有两个片段 [0,1]、[2,3] 的 ready 问题，并挂到目录。
func a2SeedTwoOccurrenceQuestion(t *testing.T, gdb *gorm.DB, conv *model.Conversation, title, summary, keywords string, catID uint64) (model.Question, model.QuestionOccurrence, model.QuestionOccurrence) {
	t.Helper()
	q := b302SeedReadyQuestion(t, gdb, conv, title, summary, keywords, catID)
	occ1 := b302Occ(t, gdb, conv.ID, 0)
	occ2 := a2AddOccurrence(t, gdb, conv, q, 2, 3, 3)
	if err := gdb.Model(&model.Question{}).Where("id = ?", q.ID).Update("occurrence_count", 2).Error; err != nil {
		t.Fatalf("更新 occurrence_count=2: %v", err)
	}
	return b302Question(t, gdb, q.ID), occ1, occ2
}

func a2Bool(t *testing.T, stats map[string]any, key string) bool {
	t.Helper()
	v, ok := stats[key]
	if !ok {
		t.Fatalf("stats 缺少 %s: %v", key, stats)
	}
	b, ok := v.(bool)
	if !ok {
		t.Fatalf("stats[%s]=%T，期望 bool", key, v)
	}
	return b
}

// a2AssertRefreshStats 核对一份完整的 title_refresh 统计断言。
func a2AssertRefreshStats(t *testing.T, stored *model.SplitJob, candidates, updated, skipped, failed, divergent, matchCalls int, degraded bool) {
	t.Helper()
	stats := b302Stats(t, stored)
	checks := []struct {
		key  string
		want int
	}{
		{"title_refresh_candidates", candidates},
		{"title_refresh_updated", updated},
		{"title_refresh_skipped", skipped},
		{"title_refresh_failed", failed},
		{"title_refresh_divergent", divergent},
		{"title_refresh_match_calls", matchCalls},
	}
	for _, c := range checks {
		if got := b302Num(t, stats, c.key); got != float64(c.want) {
			t.Fatalf("stats[%s]=%v，期望 %d；完整 stats=%v", c.key, got, c.want, stats)
		}
	}
	if got := a2Bool(t, stats, "degraded"); got != degraded {
		t.Fatalf("stats[degraded]=%v，期望 %v；完整 stats=%v", got, degraded, stats)
	}
}

// a2AssertNoMergeArtifacts 证明多片段判定没有产生任何归并痕迹：无归并日志、无 related 关联、片段未 merged。
func a2AssertNoMergeArtifacts(t *testing.T, gdb *gorm.DB, qID uint64, occs ...model.QuestionOccurrence) {
	t.Helper()
	if n := b302Count(t, gdb, "question_merge_logs", "from_question_id = ? OR to_question_id = ?", qID, qID); n != 0 {
		t.Fatalf("title_refresh 不得写 question_merge_logs，实际 %d 行", n)
	}
	if n := b302Count(t, gdb, "question_relations", "source_question_id = ? OR target_question_id = ?", qID, qID); n != 0 {
		t.Fatalf("title_refresh 不得写 question_relations，实际 %d 行", n)
	}
	for _, before := range occs {
		after := b302Occ(t, gdb, before.ConversationID, before.StartSeqNo)
		if after.MergedAt != nil || after.QuestionID != before.QuestionID {
			t.Fatalf("segment [%d,%d] 归属被改动: %+v", before.StartSeqNo, before.EndSeqNo, after)
		}
	}
}

func a2Equal(a, b any) bool { return reflect.DeepEqual(a, b) }
