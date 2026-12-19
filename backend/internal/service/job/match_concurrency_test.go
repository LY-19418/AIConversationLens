package job_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/model"
	jobrepo "github.com/ai-conversation-lens/backend/internal/repository/job"
	jobsvc "github.com/ai-conversation-lens/backend/internal/service/job"
)

// TestB302ConcurrentMergeSameTarget 两个不同会话的片段并发命中同一目标问题：
// 目标行 FOR UPDATE 串行化计数，最终 occurrence_count=3 且与实时 COUNT 一致，
// 两条 merge 日志、两个源空壳均已删除，不丢更新也不重复计数。
func TestB302ConcurrentMergeSameTarget(t *testing.T) {
	gdb := testDB(t)
	cat, _ := b302Categories(t, gdb)

	targetConv := seedConversation(t, gdb, "并发目标", b302Pair(
		"Gin 中间件 Next 与 Abort 的区别", "Next 在处理器前执行，Abort 终止后续链。"))
	targetQ := b302SeedReadyQuestion(t, gdb, targetConv,
		"Gin 中间件 Next 与 Abort 对比", "目标原摘要", "gin 中间件 next abort", cat.ID)

	conv1 := seedConversation(t, gdb, "并发来源一", b302Pair(
		"Gin 中间件 Next 与 Abort 的区别是什么", "来源一回答：Next 与 Abort 控制后续链。"))
	conv2 := seedConversation(t, gdb, "并发来源二", b302Pair(
		"Gin 中间件 Next 与 Abort 的区别是什么", "来源二回答：Next 与 Abort 控制后续链。"))

	var msgs1, msgs2 []model.Message
	gdb.Where("conversation_id = ?", conv1.ID).Order("seq_no ASC").Find(&msgs1)
	gdb.Where("conversation_id = ?", conv2.ID).Order("seq_no ASC").Find(&msgs2)
	lastSourceAt := msgs1[1].CollectedAt.UTC()
	if msgs2[1].CollectedAt.UTC().After(lastSourceAt) {
		lastSourceAt = msgs2[1].CollectedAt.UTC()
	}

	arrived := make(chan struct{}, 2)
	release := make(chan struct{})
	matchFn := func(ctx context.Context, _ ai.MatchRequest) (ai.MatchVerdict, error) {
		arrived <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
			return ai.MatchVerdict{}, ctx.Err()
		}
		return ai.MatchVerdict{Verdict: ai.VerdictSame, TargetQuestionID: int64(targetQ.ID), Score: 0.900}, nil
	}
	pipe1 := newFakePipeline(segSpec{
		start: 0, end: 1, title: "Gin 中间件 Next 与 Abort 区别", summary: "新片段摘要一",
		keywords: "gin 中间件 next abort", catIDs: []int64{int64(cat.ID)},
	})
	pipe2 := newFakePipeline(segSpec{
		start: 0, end: 1, title: "Gin 中间件 Next 与 Abort 区别", summary: "新片段摘要二",
		keywords: "gin 中间件 next abort", catIDs: []int64{int64(cat.ID)},
	})
	pipe1.matchFn = matchFn
	pipe2.matchFn = matchFn

	enqueue(t, gdb, conv1, 0, 1, 3)
	enqueue(t, gdb, conv2, 0, 1, 3)
	claimed, err := jobrepo.New(gdb).Claim(context.Background(), "b302-concurrent", 2, time.Now().UTC())
	if err != nil {
		t.Fatalf("并发 Claim: %v", err)
	}
	if len(claimed) != 2 {
		t.Fatalf("Claim 返回 %d 个任务，期望 2", len(claimed))
	}
	byConv := map[uint64]model.SplitJob{}
	for _, j := range claimed {
		byConv[j.ConversationID] = j
	}
	job1, ok1 := byConv[conv1.ID]
	job2, ok2 := byConv[conv2.ID]
	if !ok1 || !ok2 {
		t.Fatalf("Claim 未覆盖两个会话: %+v", claimed)
	}

	type procResult struct {
		out jobrepo.Outcome
		err error
	}
	results := make(chan procResult, 2)
	var wg sync.WaitGroup
	run := func(job *model.SplitJob, pipe *fakePipeline) {
		defer wg.Done()
		out, err := jobsvc.NewProcessor(gdb, pipe).Process(context.Background(), job)
		results <- procResult{out: out, err: err}
	}
	wg.Add(2)
	go run(&job1, pipe1)
	go run(&job2, pipe2)

	for i := 0; i < 2; i++ {
		select {
		case <-arrived:
		case <-time.After(5 * time.Second):
			t.Fatal("两个片段未同时进入 Match 屏障")
		}
	}
	close(release)

	for i := 0; i < 2; i++ {
		select {
		case r := <-results:
			if r.err != nil {
				t.Fatalf("并发 Process 失败: %v", r.err)
			}
			if r.out.Status != model.JobSucceeded {
				t.Fatalf("并发任务状态=%s，期望 succeeded", r.out.Status)
			}
			if r.out.Stats["match_same"] != 1 {
				t.Fatalf("单任务 match_same=%v，期望 1", r.out.Stats["match_same"])
			}
		case <-time.After(15 * time.Second):
			t.Fatal("并发 Process 超时（疑似死锁或锁等待）")
		}
	}
	wg.Wait()

	target := b302Question(t, gdb, targetQ.ID)
	if target.OccurrenceCount != 3 {
		t.Fatalf("并发归并后目标 occurrence_count=%d，期望 3", target.OccurrenceCount)
	}
	if live := b302Count(t, gdb, "question_occurrences", "question_id = ?", targetQ.ID); live != 3 {
		t.Fatalf("目标实时片段数=%d，期望 3", live)
	}
	if target.Title != targetQ.Title || target.Summary == nil || *target.Summary != "目标原摘要" {
		t.Fatalf("并发归并不应改动目标标题/摘要: %q / %v", target.Title, target.Summary)
	}
	if target.FirstDiscussedAt == nil || target.LastDiscussedAt == nil ||
		!target.LastDiscussedAt.UTC().Equal(lastSourceAt) {
		t.Fatalf("目标 last_discussed_at=%v，期望 %v", target.LastDiscussedAt, lastSourceAt)
	}
	if logs := b302Count(t, gdb, "question_merge_logs", "to_question_id = ? AND action = 'merge'", targetQ.ID); logs != 2 {
		t.Fatalf("merge 日志数=%d，期望 2", logs)
	}
	for _, conv := range []*model.Conversation{conv1, conv2} {
		occ := b302Occ(t, gdb, conv.ID, 0)
		if occ.QuestionID != targetQ.ID || occ.MergedAt == nil || occ.MergeScore == nil {
			t.Fatalf("来源会话 %d 片段未正确归并: %+v", conv.ID, occ)
		}
		b302Approx(t, "merge_score", *occ.MergeScore, 0.900)
		if n := b302Count(t, gdb, "question_merge_logs", "occurrence_id = ?", occ.ID); n != 1 {
			t.Fatalf("片段 %d merge 日志=%d，期望 1", occ.ID, n)
		}
	}
	if qn := b302Count(t, gdb, "questions", "user_id = 1"); qn != 1 {
		t.Fatalf("并发归并后问题数=%d，期望仅剩目标 1 个", qn)
	}
	if rel := b302Count(t, gdb, "question_relations", "user_id = 1"); rel != 0 {
		t.Fatalf("归并不应写 relation，实际 %d", rel)
	}
	b302AssertCategoryCounts(t, gdb)
}
