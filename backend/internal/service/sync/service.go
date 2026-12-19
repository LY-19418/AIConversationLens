// Package sync 实现 A-03 会话同步：会话 upsert、服务端 hash 与 seq 分配、
// 幂等重放、批量 upsert、部分失败与事务内入队。
package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	"github.com/ai-conversation-lens/backend/internal/pkg/hashx"
	"github.com/ai-conversation-lens/backend/internal/pkg/jsonx"
	"github.com/ai-conversation-lens/backend/internal/pkg/textnorm"
	convrepo "github.com/ai-conversation-lens/backend/internal/repository/conversation"
	msgrepo "github.com/ai-conversation-lens/backend/internal/repository/message"
	"github.com/ai-conversation-lens/backend/internal/repository/occurrence"
	qrepo "github.com/ai-conversation-lens/backend/internal/repository/question"
	batchrepo "github.com/ai-conversation-lens/backend/internal/repository/syncbatch"
	jobsvc "github.com/ai-conversation-lens/backend/internal/service/job"
)

const (
	maxBatchMessages = 500
	maxContentBytes  = 64 * 1024
	maxTitleRunes    = 255
	maxURLRunes      = 1024
	maxPlatformMsgID = 191

	// answerPreviewFoldRunes 与片段 answer_preview_truncated 的 600 rune 折叠阈值一致（docs/03 2.4.6）。
	answerPreviewFoldRunes = 600
)

// Service 是同步用例实现。
type Service struct {
	db      *gorm.DB
	conv    *convrepo.Repo
	msg     *msgrepo.Repo
	batches *batchrepo.Repo
}

// New 构造同步服务。
func New(db *gorm.DB) *Service {
	return &Service{
		db:      db,
		conv:    convrepo.New(db),
		msg:     msgrepo.New(db),
		batches: batchrepo.New(db),
	}
}

// prepared 是校验通过、已计算服务端 hash 的消息。
type prepared struct {
	clientIndex       int
	role              model.Role
	content           string
	format            model.ContentFormat
	platformMessageID *string
	messageTime       *time.Time
	collectedAt       time.Time
	isIncomplete      bool
	domLocator        []byte
	contentHash       string
	dedupeKey         string
}

// Sync 处理一次同步请求。raw 是原始请求体，用于计算 canonical JSON 哈希。
func (s *Service) Sync(ctx context.Context, userID uint64, idempotencyKey string, raw []byte) (*dto.SyncData, error) {
	key := strings.TrimSpace(idempotencyKey)
	if key == "" {
		return nil, apperr.NewDetail(apperr.CodeInvalidParam, "Idempotency-Key", "缺少幂等键")
	}
	if len(key) > 64 {
		return nil, apperr.NewDetail(apperr.CodeInvalidParam, "Idempotency-Key", "长度不能超过 64")
	}

	var req dto.SyncRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, apperr.New(apperr.CodeMalformedJSON).WithCause(err)
	}

	if err := validateRequest(&req); err != nil {
		return nil, err
	}

	canonical, err := jsonx.Canonical(raw)
	if err != nil {
		return nil, apperr.New(apperr.CodeMalformedJSON).WithCause(err)
	}
	requestHash := hashx.SHA256Hex(string(canonical))

	batch, replay, err := s.beginBatch(ctx, userID, key, requestHash)
	if err != nil {
		return nil, err
	}
	if replay != nil {
		return replay, nil
	}

	var data *dto.SyncData
	// 双唯一键冲突只重试一次；仍冲突返回 30011。
	for attempt := 0; attempt < 2; attempt++ {
		data, err = s.process(ctx, userID, &req)
		if err == nil {
			break
		}
		if !isDuplicateKey(err) {
			break
		}
	}
	if err != nil {
		if isDuplicateKey(err) {
			err = apperr.New(apperr.CodeSeqConflict).WithCause(err)
		}
		code := int32(apperr.From(err).Code)
		_ = s.batches.Fail(ctx, batch.ID, code)
		return nil, err
	}

	body, err := json.Marshal(data)
	if err != nil {
		_ = s.batches.Fail(ctx, batch.ID, int32(apperr.CodeInternal))
		return nil, apperr.New(apperr.CodeInternal).WithCause(err)
	}
	if err := s.batches.Complete(ctx, batch.ID, data.ConversationID, 0, string(body),
		uint32(data.Batch.Received), uint32(data.Batch.Inserted), uint32(data.Batch.Updated),
		uint32(data.Batch.Unchanged), uint32(data.Batch.Rejected)); err != nil {
		return nil, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	return data, nil
}

// validateRequest 校验 conversation 级字段与批次上限；失败不落任何数据。
func validateRequest(req *dto.SyncRequest) error {
	if strings.TrimSpace(req.ClientVersion) == "" || len(req.ClientVersion) > 32 {
		return apperr.NewDetail(apperr.CodeInvalidParam, "client_version", "必填且不超过 32 字符")
	}
	if strings.TrimSpace(req.AdapterVersion) == "" || len(req.AdapterVersion) > 32 {
		return apperr.NewDetail(apperr.CodeInvalidParam, "adapter_version", "必填且不超过 32 字符")
	}
	if _, err := time.Parse(time.RFC3339, req.CollectedAt); err != nil {
		return apperr.NewDetail(apperr.CodeInvalidParam, "collected_at", "必须是 RFC3339 时间")
	}
	if !model.ValidPlatform(req.Conversation.Platform) {
		return apperr.NewDetail(apperr.CodeUnsupported, "conversation.platform", "仅支持 deepseek / doubao / kimi")
	}
	pcid := strings.TrimSpace(req.Conversation.PlatformConversationID)
	if pcid == "" || len(pcid) > 191 {
		return apperr.NewDetail(apperr.CodeInvalidParam, "conversation.platform_conversation_id", "必填且不超过 191 字符")
	}
	if textnorm.RuneCount(req.Conversation.Title) > maxTitleRunes {
		return apperr.NewDetail(apperr.CodeTooLong, "conversation.title", "不能超过 255 个字符")
	}
	if textnorm.RuneCount(req.Conversation.URL) > maxURLRunes {
		return apperr.NewDetail(apperr.CodeInvalidParam, "conversation.url", "不能超过 1024 个字符")
	}
	if req.Conversation.URL != "" && !strings.HasPrefix(req.Conversation.URL, "http://") && !strings.HasPrefix(req.Conversation.URL, "https://") {
		return apperr.NewDetail(apperr.CodeInvalidParam, "conversation.url", "必须以 http(s):// 开头")
	}
	if len(req.Messages) > maxBatchMessages {
		return apperr.New(apperr.CodeTooManyMessages)
	}
	return nil
}

// process 在单事务内完成会话 upsert、消息写入、计数更新与入队。
func (s *Service) process(ctx context.Context, userID uint64, req *dto.SyncRequest) (*dto.SyncData, error) {
	data := &dto.SyncData{Results: []dto.SyncResult{}}

	err := s.db.Transaction(func(tx *gorm.DB) error {
		convRepo := s.conv.WithDB(tx)
		msgRepo := s.msg.WithDB(tx)
		enqueuer := jobsvc.NewEnqueuer(tx)
		occRepo := occurrence.New(tx)

		platform, err := convRepo.PlatformByCode(ctx, req.Conversation.Platform)
		if err != nil {
			if convrepo.ErrNotFound(err) {
				return apperr.NewDetail(apperr.CodeUnsupported, "conversation.platform", "平台不在字典内")
			}
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		conv, err := convRepo.LockByPlatformKey(ctx, userID, platform.ID, req.Conversation.PlatformConversationID)
		created := false
		switch {
		case err == nil:
		case convrepo.ErrNotFound(err):
			if len(req.Messages) == 0 {
				return apperr.New(apperr.CodeTooManyMessages).WithMessage("会话不存在时不允许空消息批次")
			}
			conv = &model.Conversation{
				UserID:                 userID,
				PlatformID:             platform.ID,
				PlatformConversationID: req.Conversation.PlatformConversationID,
				Title:                  req.Conversation.Title,
				URL:                    req.Conversation.URL,
				MessageCount:           0,
				MaxSeqNo:               -1,
				SyncState:              model.SyncPending,
				SplitState:             model.SplitNone,
				IsPlatformDeleted:      req.Conversation.IsDeletedOnPlatform,
			}
			if err := convRepo.Create(ctx, conv); err != nil {
				return err // 唯一键冲突交给上层重试
			}
			created = true
		default:
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		// 空消息批次：仅会话已存在且标题/URL 有变化时允许。
		if len(req.Messages) == 0 {
			if req.Conversation.Title == conv.Title && req.Conversation.URL == conv.URL {
				return apperr.New(apperr.CodeTooManyMessages).WithMessage("没有可同步的消息")
			}
			now := time.Now().UTC()
			newURL := conv.URL
			if req.Conversation.URL != "" {
				newURL = req.Conversation.URL
			}
			if err := convRepo.UpdateFields(ctx, conv.ID, map[string]any{
				"title":              req.Conversation.Title,
				"url":                newURL,
				"sync_state":         model.SyncSynced,
				"last_synced_at":     now,
				"sync_error_code":    nil,
				"sync_error_message": nil,
			}); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			data.ConversationID = conv.ID
			data.ConversationCreated = false
			data.Batch = dto.SyncBatchCounts{}
			data.Cursor = dto.SyncCursor{MaxSeqNo: conv.MaxSeqNo, LastMessageAt: conv.LastMessageAt}
			data.Conversation = dto.SyncConvSummary{
				ID: conv.ID, Title: req.Conversation.Title, MessageCount: int64(conv.MessageCount), SyncState: string(model.SyncSynced),
			}
			return nil
		}

		valid, rejected := validateMessages(req)
		if len(valid) == 0 && len(rejected) > 0 {
			// 全部被拒：仍记录会话状态，返回结果由 handler 展示。
			rejectCode := "10004"
			if rejected[0].ErrorCode != nil {
				rejectCode = fmt.Sprintf("%d", *rejected[0].ErrorCode)
			}
			if err := convRepo.UpdateFields(ctx, conv.ID, map[string]any{
				"sync_state":         model.SyncFailed,
				"sync_error_code":    rejectCode,
				"sync_error_message": "全部消息未通过校验",
				"last_synced_at":     time.Now().UTC(),
			}); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			data.ConversationID = conv.ID
			data.ConversationCreated = created
			data.Batch = dto.SyncBatchCounts{Received: len(req.Messages), Rejected: len(rejected)}
			data.Results = rejected
			data.Cursor = dto.SyncCursor{MaxSeqNo: conv.MaxSeqNo, LastMessageAt: conv.LastMessageAt}
			data.Conversation = dto.SyncConvSummary{ID: conv.ID, Title: conv.Title, MessageCount: int64(conv.MessageCount), SyncState: string(model.SyncFailed)}
			return nil
		}

		sort.SliceStable(valid, func(i, j int) bool { return valid[i].clientIndex < valid[j].clientIndex })

		// 服务端计算 content_hash 与 dedupe_key（pm:<id> 或 h:<hash>:<ordinal>）。
		ordinals := make(map[string]int, len(valid))
		seenDedupe := make(map[string]struct{}, len(valid))
		accepted := make([]prepared, 0, len(valid))
		keys := make([]string, 0, len(valid))
		for i := range valid {
			m := valid[i]
			if m.platformMessageID != nil && *m.platformMessageID != "" {
				m.dedupeKey = "pm:" + *m.platformMessageID
			} else {
				ord := ordinals[m.contentHash]
				ordinals[m.contentHash] = ord + 1
				m.dedupeKey = fmt.Sprintf("h:%s:%d", m.contentHash, ord)
			}
			if _, dup := seenDedupe[m.dedupeKey]; dup {
				rejected = append(rejected, rejectedResult(m.clientIndex, apperr.CodeInvalidParam, "同批次存在重复消息"))
				continue
			}
			seenDedupe[m.dedupeKey] = struct{}{}
			keys = append(keys, m.dedupeKey)
			accepted = append(accepted, m)
		}
		valid = accepted

		existing, err := msgRepo.ByDedupeKeys(ctx, conv.ID, keys)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		nextSeq := conv.MaxSeqNo + 1
		var inserts []model.Message
		inserted, updated, unchanged := 0, 0, 0
		results := make([]dto.SyncResult, 0, len(valid)+len(rejected))
		results = append(results, rejected...)

		for i := range valid {
			m := &valid[i]
			if old, found := existing[m.dedupeKey]; found {
				if old.ContentHash == m.contentHash {
					unchanged++
					continue
				}
				now := time.Now().UTC()
				fields := map[string]any{
					"content":        m.content,
					"content_hash":   m.contentHash,
					"char_count":     uint32(textnorm.RuneCount(m.content)),
					"content_format": m.format,
					"is_incomplete":  m.isIncomplete,
					"edited_at":      now,
					"collected_at":   m.collectedAt,
				}
				if m.platformMessageID != nil {
					fields["platform_message_id"] = *m.platformMessageID
				}
				if m.messageTime != nil {
					fields["message_time"] = *m.messageTime
				}
				if err := msgRepo.UpdateContent(ctx, old.ID, fields); err != nil {
					return apperr.New(apperr.CodeDatabase).WithCause(err)
				}
				// 编辑/重生成：标记片段内容变更（docs/03 4.4.8）。
				if err := occRepo.TouchContentChanged(ctx, conv.ID, old.SeqNo); err != nil {
					return apperr.New(apperr.CodeDatabase).WithCause(err)
				}
				// 正文已在同一事务内更新：按当前消息重算所有覆盖该 seq 的片段 content_hash，
				// 与 TouchContentChanged 同一集合；user / assistant（含未命中 answer_message_id）一视同仁。
				// 只在 updated 分支执行，unchanged / inserted / rejected 与幂等重放不触发。
				if _, err := occRepo.RefreshContentHashesBySeq(ctx, conv.ID, old.SeqNo, now); err != nil {
					return apperr.New(apperr.CodeDatabase).WithCause(err)
				}
				if err := applyEditSideEffects(ctx, tx, userID, conv.ID, old, m, occRepo, enqueuer, now); err != nil {
					return err
				}
				updated++
				id := int64(old.ID)
				seq := old.SeqNo
				results = append(results, dto.SyncResult{
					ClientIndex: m.clientIndex, Status: "updated", MessageID: &id, SeqNo: &seq,
				})
				continue
			}

			row := model.Message{
				ConversationID:    conv.ID,
				UserID:            userID,
				SeqNo:             nextSeq,
				PlatformMessageID: m.platformMessageID,
				DedupeKey:         m.dedupeKey,
				Role:              m.role,
				Content:           m.content,
				ContentFormat:     m.format,
				ContentHash:       m.contentHash,
				CharCount:         uint32(textnorm.RuneCount(m.content)),
				MessageTime:       m.messageTime,
				CollectedAt:       m.collectedAt,
				DOMLocator:        m.domLocator,
				IsIncomplete:      m.isIncomplete,
			}
			inserts = append(inserts, row)
			seq := nextSeq
			nextSeq++
			inserted++
			results = append(results, dto.SyncResult{ClientIndex: m.clientIndex, Status: "inserted", SeqNo: &seq})
		}

		if err := msgRepo.InsertBatch(ctx, inserts); err != nil {
			return err // 1062 由上层重试一次
		}
		// 回填 inserted 结果的 message_id：MySQL 批量插入不保证 LastInsertId 对应行，
		// 用 dedupe_key 再查一次，保证响应字段真实。
		if len(inserts) > 0 {
			fresh, err := msgRepo.ByDedupeKeys(ctx, conv.ID, keys)
			if err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			for i := range results {
				if results[i].Status != "inserted" || results[i].SeqNo == nil {
					continue
				}
				for _, m := range valid {
					if m.clientIndex == results[i].ClientIndex {
						if row, ok := fresh[m.dedupeKey]; ok {
							id := int64(row.ID)
							results[i].MessageID = &id
						}
						break
					}
				}
			}
		}

		lastAt, err := convRepo.MaxMessageTime(ctx, conv.ID)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		count, err := convRepo.CountMessages(ctx, conv.ID)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		syncState := model.SyncSynced
		var errCode *string
		if len(rejected) > 0 {
			syncState = model.SyncPartial
			code := "10004"
			if rejected[0].ErrorCode != nil {
				code = fmt.Sprintf("%d", *rejected[0].ErrorCode)
			}
			errCode = &code
		}
		finalTitle := conv.Title
		if req.Conversation.Title != "" {
			finalTitle = req.Conversation.Title
		}
		finalURL := conv.URL
		if req.Conversation.URL != "" {
			finalURL = req.Conversation.URL
		}
		fields := map[string]any{
			"title":               finalTitle,
			"url":                 finalURL,
			"message_count":       uint32(count),
			"max_seq_no":          nextSeq - 1,
			"last_message_at":     lastAt,
			"sync_state":          syncState,
			"sync_error_code":     errCode,
			"sync_error_message":  nil,
			"last_synced_at":      time.Now().UTC(),
			"is_platform_deleted": req.Conversation.IsDeletedOnPlatform,
		}
		if err := convRepo.UpdateFields(ctx, conv.ID, fields); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		createJob := true
		if req.Options.CreateSplitJob != nil {
			createJob = *req.Options.CreateSplitJob
		}
		if createJob && inserted > 0 {
			from := conv.MaxSeqNo + 1
			to := nextSeq - 1
			job, jobCreated, err := enqueuer.EnqueueSplit(ctx, userID, conv.ID, from, to)
			if err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			data.SplitJob = &dto.SyncJobRef{ID: job.ID, Status: string(job.Status)}
			if jobCreated {
				if err := enqueuer.MarkQueued(ctx, conv.ID); err != nil {
					return apperr.New(apperr.CodeDatabase).WithCause(err)
				}
			}
		}

		sort.SliceStable(results, func(i, j int) bool { return results[i].ClientIndex < results[j].ClientIndex })
		data.ConversationID = conv.ID
		data.ConversationCreated = created
		data.Batch = dto.SyncBatchCounts{
			Received: len(req.Messages), Inserted: inserted, Updated: updated,
			Unchanged: unchanged, Rejected: len(rejected),
		}
		data.Results = results
		data.Cursor = dto.SyncCursor{MaxSeqNo: nextSeq - 1, LastMessageAt: lastAt}
		data.Conversation = dto.SyncConvSummary{
			ID: conv.ID, Title: finalTitle, MessageCount: count, SyncState: string(syncState),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// applyEditSideEffects 按 docs/03 4.4.8 处理编辑/重新生成的派生数据刷新（同一同步事务内）：
//   - assistant 且命中片段 answer_message_id：刷新 answer_preview / char_count / truncated /
//     answer_status，并重算受影响问题的 has_incomplete_occurrence；
//   - user 且落在片段区间：对所属且 title_source != 'manual' 的问题幂等入队 title_refresh
//     （区间为该片段的 start_seq_no / end_seq_no）。
//
// content_changed_at 的通用标记与片段 content_hash 重算已由调用方在同一事务内先行完成；
// 未命中 answer_message_id 的编辑不会刷新预览/状态，但 content_hash 仍会被重算。
func applyEditSideEffects(ctx context.Context, tx *gorm.DB, userID, convID uint64, old model.Message, m *prepared, occRepo *occurrence.Repo, enqueuer *jobsvc.Enqueuer, now time.Time) error {
	switch old.Role {
	case model.RoleAssistant:
		charCount := textnorm.RuneCount(m.content)
		status := model.AnswerComplete
		if m.isIncomplete {
			status = model.AnswerIncomplete
		}
		affected, err := occRepo.RefreshAnswerByMessage(ctx, convID, old.ID, m.content, charCount,
			charCount > answerPreviewFoldRunes, status, now)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		if len(affected) == 0 {
			return nil
		}
		qRepo := qrepo.New(tx)
		for _, qid := range affected {
			stats, err := occRepo.StatsForQuestion(ctx, qid)
			if err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			if err := qRepo.UpdateFields(ctx, qid, map[string]any{
				"has_incomplete_occurrence": stats.Incomplete > 0,
				"updated_at":                now,
			}); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
		}
	case model.RoleUser:
		occs, err := occRepo.ListBySeq(ctx, convID, old.SeqNo)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		qRepo := qrepo.New(tx)
		for _, occ := range occs {
			q, err := qRepo.GetByID(ctx, userID, occ.QuestionID)
			if err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					continue
				}
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			if q.TitleSource == model.SourceManual {
				continue
			}
			if _, _, err := enqueuer.EnqueueTitleRefresh(ctx, userID, convID, occ.StartSeqNo, occ.EndSeqNo); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
		}
	}
	return nil
}

// validateMessages 逐条校验，合法项计算 content_hash；非法项形成 rejected 结果。
func validateMessages(req *dto.SyncRequest) ([]prepared, []dto.SyncResult) {
	valid := make([]prepared, 0, len(req.Messages))
	rejected := make([]dto.SyncResult, 0)
	seenIndex := make(map[int]struct{}, len(req.Messages))

	for _, in := range req.Messages {
		if in.ClientIndex < 0 {
			rejected = append(rejected, rejectedResult(in.ClientIndex, apperr.CodeInvalidParam, "client_index 不能为负"))
			continue
		}
		if _, dup := seenIndex[in.ClientIndex]; dup {
			rejected = append(rejected, rejectedResult(in.ClientIndex, apperr.CodeInvalidParam, "client_index 重复"))
			continue
		}
		seenIndex[in.ClientIndex] = struct{}{}

		role := model.Role(in.Role)
		if !role.Valid() {
			rejected = append(rejected, rejectedResult(in.ClientIndex, apperr.CodeUnsupported, "role 不合法"))
			continue
		}
		content := in.Content
		if strings.TrimSpace(content) == "" {
			rejected = append(rejected, rejectedResult(in.ClientIndex, apperr.CodeInvalidParam, "content 不能为空"))
			continue
		}
		if len([]byte(content)) > maxContentBytes {
			rejected = append(rejected, rejectedResult(in.ClientIndex, apperr.CodeTooLong, "消息内容过长"))
			continue
		}
		format := model.ContentFormat(in.ContentFormat)
		if in.ContentFormat == "" {
			format = model.FormatMarkdown
		}
		if !format.Valid() {
			rejected = append(rejected, rejectedResult(in.ClientIndex, apperr.CodeUnsupported, "content_format 不合法"))
			continue
		}
		if in.PlatformMessageID != nil && len(*in.PlatformMessageID) > maxPlatformMsgID {
			rejected = append(rejected, rejectedResult(in.ClientIndex, apperr.CodeTooLong, "platform_message_id 过长"))
			continue
		}
		collectedAt, err := time.Parse(time.RFC3339, in.CollectedAt)
		if err != nil {
			rejected = append(rejected, rejectedResult(in.ClientIndex, apperr.CodeInvalidParam, "collected_at 不合法"))
			continue
		}
		var messageTime *time.Time
		if in.MessageTime != nil && strings.TrimSpace(*in.MessageTime) != "" {
			t, err := time.Parse(time.RFC3339, *in.MessageTime)
			if err != nil {
				rejected = append(rejected, rejectedResult(in.ClientIndex, apperr.CodeInvalidParam, "message_time 不合法"))
				continue
			}
			messageTime = &t
		}
		var locator []byte
		if len(in.DOMLocator) > 0 && json.Valid(in.DOMLocator) {
			locator = in.DOMLocator
		}

		valid = append(valid, prepared{
			clientIndex:       in.ClientIndex,
			role:              role,
			content:           content,
			format:            format,
			platformMessageID: in.PlatformMessageID,
			messageTime:       messageTime,
			collectedAt:       collectedAt.UTC(),
			isIncomplete:      in.IsIncomplete,
			domLocator:        locator,
			contentHash:       hashx.SHA256Hex(textnorm.Normalize(content)),
		})
	}

	sort.SliceStable(rejected, func(i, j int) bool { return rejected[i].ClientIndex < rejected[j].ClientIndex })
	return valid, rejected
}

func rejectedResult(clientIndex int, code apperr.Code, message string) dto.SyncResult {
	c := int(code)
	return dto.SyncResult{
		ClientIndex:  clientIndex,
		Status:       "rejected",
		ErrorCode:    &c,
		ErrorMessage: message,
	}
}

// isDuplicateKey 判断 MySQL 唯一键冲突（1062）。
func isDuplicateKey(err error) bool {
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		return me.Number == 1062
	}
	return false
}
