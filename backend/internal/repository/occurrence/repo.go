// Package occurrence 提供讨论片段的数据访问。
package occurrence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/ai-conversation-lens/backend/internal/model"
)

// Repo 是片段仓库。
type Repo struct{ db *gorm.DB }

// New 构造仓库。
func New(db *gorm.DB) *Repo { return &Repo{db: db} }

// WithDB 返回绑定到事务的副本。
func (r *Repo) WithDB(db *gorm.DB) *Repo { return &Repo{db: db} }

// Create 插入一条讨论片段。
func (r *Repo) Create(ctx context.Context, o *model.QuestionOccurrence) error {
	return r.db.WithContext(ctx).Create(o).Error
}

// GetByStartSeq 按 (conversation_id, start_seq_no) 取片段，用于拆分幂等。
func (r *Repo) GetByStartSeq(ctx context.Context, conversationID uint64, startSeqNo int) (*model.QuestionOccurrence, error) {
	var row model.QuestionOccurrence
	err := r.db.WithContext(ctx).
		Where("conversation_id = ? AND start_seq_no = ?", conversationID, startSeqNo).
		Take(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// CountByConversation 返回会话的片段数。
func (r *Repo) CountByConversation(ctx context.Context, conversationID uint64) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.QuestionOccurrence{}).
		Where("conversation_id = ?", conversationID).Count(&n).Error
	return n, err
}

// UpdateBoundary 刷新片段末端边界与代表回答（增量延伸用）。
func (r *Repo) UpdateBoundary(ctx context.Context, id uint64, fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.QuestionOccurrence{}).Where("id = ?", id).Updates(fields).Error
}

// ListByConversation 返回会话的全部片段（按起始 seq 升序）。
func (r *Repo) ListByConversation(ctx context.Context, conversationID uint64) ([]model.QuestionOccurrence, error) {
	var rows []model.QuestionOccurrence
	err := r.db.WithContext(ctx).
		Where("conversation_id = ?", conversationID).
		Order("start_seq_no ASC").Find(&rows).Error
	return rows, err
}

// ListByQuestion 返回问题的片段（按讨论时间倒序，最多 limit 条）。
func (r *Repo) ListByQuestion(ctx context.Context, questionID uint64, limit int) ([]model.QuestionOccurrence, error) {
	var rows []model.QuestionOccurrence
	err := r.db.WithContext(ctx).
		Where("question_id = ?", questionID).
		Order("start_seq_no DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

// CountByQuestion 返回问题的片段数。
func (r *Repo) CountByQuestion(ctx context.Context, questionID uint64) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.QuestionOccurrence{}).
		Where("question_id = ?", questionID).Count(&n).Error
	return n, err
}

// TouchContentChanged 标记片段内消息被编辑/重生成。
func (r *Repo) TouchContentChanged(ctx context.Context, conversationID uint64, seq int) error {
	return r.db.WithContext(ctx).Model(&model.QuestionOccurrence{}).
		Where("conversation_id = ? AND start_seq_no <= ? AND end_seq_no >= ?", conversationID, seq, seq).
		Updates(map[string]any{
			"content_changed_at": gorm.Expr("UTC_TIMESTAMP(3)"),
			"updated_at":         gorm.Expr("UTC_TIMESTAMP(3)"),
		}).Error
}

// RefreshContentHashesBySeq 按当前消息重算会话内覆盖指定 seq 的片段（start_seq_no <= seq <= end_seq_no，
// 与 TouchContentChanged 同一集合）的 content_hash。口径与拆分任务的 hashSegment 一致：
// 对 [start_seq_no, end_seq_no] 内消息按 seq 升序，把每条 messages.content_hash 依次拼接后做 sha256 hex；
// 某条 messages.content_hash 为空时按 sha256(content) 计算。
// 只更新 content_hash 确有变化的行（content_hash 与 updated_at，updated_at 由调用方给出 now），
// hash 未变化不写库；不触碰预览、状态、区间、归属、计数或任务。返回实际更新的行数。
// 调用方负责把它放在更新消息正文的同一事务内，并只对 updated 路径调用。
func (r *Repo) RefreshContentHashesBySeq(ctx context.Context, conversationID uint64, seq int, now time.Time) (int, error) {
	var occs []model.QuestionOccurrence
	if err := r.db.WithContext(ctx).
		Select("id", "start_seq_no", "end_seq_no", "content_hash").
		Where("conversation_id = ? AND start_seq_no <= ? AND end_seq_no >= ?", conversationID, seq, seq).
		Order("start_seq_no ASC, id ASC").Find(&occs).Error; err != nil {
		return 0, err
	}
	updated := 0
	for _, occ := range occs {
		var msgs []model.Message
		if err := r.db.WithContext(ctx).
			Select("seq_no", "content_hash", "content").
			Where("conversation_id = ? AND seq_no >= ? AND seq_no <= ?", conversationID, occ.StartSeqNo, occ.EndSeqNo).
			Order("seq_no ASC").Find(&msgs).Error; err != nil {
			return updated, err
		}
		sum := hashSegmentMessages(msgs)
		if sum == occ.ContentHash {
			continue
		}
		res := r.db.WithContext(ctx).Model(&model.QuestionOccurrence{}).
			Where("id = ? AND content_hash = ?", occ.ID, occ.ContentHash).
			Updates(map[string]any{
				"content_hash": sum,
				"updated_at":   now,
			})
		if res.Error != nil {
			return updated, res.Error
		}
		updated += int(res.RowsAffected)
	}
	return updated, nil
}

// hashSegmentMessages 复刻 internal/service/job/processor.go 的 hashSegment 口径。
func hashSegmentMessages(messages []model.Message) string {
	h := sha256.New()
	for _, m := range messages {
		part := m.ContentHash
		if part == "" {
			sum := sha256.Sum256([]byte(m.Content))
			part = hex.EncodeToString(sum[:])
		}
		h.Write([]byte(part))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ListBySeq 返回会话内覆盖指定 seq 的片段（start_seq_no <= seq <= end_seq_no）。
// 供消息编辑时定位受影响片段（docs/03 4.4.8）。
func (r *Repo) ListBySeq(ctx context.Context, conversationID uint64, seq int) ([]model.QuestionOccurrence, error) {
	var rows []model.QuestionOccurrence
	err := r.db.WithContext(ctx).
		Where("conversation_id = ? AND start_seq_no <= ? AND end_seq_no >= ?", conversationID, seq, seq).
		Order("start_seq_no ASC, id ASC").Find(&rows).Error
	return rows, err
}

// ListByConversationRange 返回与会话内 [fromSeq, toSeq] 相交的片段（title_refresh 用）。
func (r *Repo) ListByConversationRange(ctx context.Context, conversationID uint64, fromSeq, toSeq int) ([]model.QuestionOccurrence, error) {
	var rows []model.QuestionOccurrence
	err := r.db.WithContext(ctx).
		Where("conversation_id = ? AND start_seq_no <= ? AND end_seq_no >= ?", conversationID, toSeq, fromSeq).
		Order("start_seq_no ASC, id ASC").Find(&rows).Error
	return rows, err
}

// RefreshAnswerByMessage 刷新以该消息为代表回答（answer_message_id）的片段快照：
// answer_preview 存新正文完整原文、char_count 为 rune 数、truncated=(rune 数>600)、
// answer_status 按消息 is_incomplete 置 complete/incomplete，并写 content_changed_at/updated_at。
// 返回受影响的 question_id（去重，升序）。未命中的片段不受影响。
func (r *Repo) RefreshAnswerByMessage(ctx context.Context, conversationID, answerMessageID uint64, preview string, charCount int, truncated bool, status model.AnswerStatus, now time.Time) ([]uint64, error) {
	var rows []model.QuestionOccurrence
	if err := r.db.WithContext(ctx).
		Where("conversation_id = ? AND answer_message_id = ?", conversationID, answerMessageID).
		Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	ids := make([]uint64, 0, len(rows))
	seen := make(map[uint64]bool, len(rows))
	for _, row := range rows {
		if !seen[row.QuestionID] {
			seen[row.QuestionID] = true
			ids = append(ids, row.QuestionID)
		}
	}
	if err := r.db.WithContext(ctx).Model(&model.QuestionOccurrence{}).
		Where("conversation_id = ? AND answer_message_id = ?", conversationID, answerMessageID).
		Updates(map[string]any{
			"answer_preview":            preview,
			"answer_preview_char_count": uint32(charCount),
			"answer_preview_truncated":  truncated,
			"answer_status":             status,
			"content_changed_at":        now,
			"updated_at":                now,
		}).Error; err != nil {
		return nil, err
	}
	return ids, nil
}

// MoveToQuestion 只改 question_id（A-22/A-23 的唯一归属变更 SQL）。
func (r *Repo) MoveToQuestion(ctx context.Context, occurrenceID, questionID uint64) error {
	return r.db.WithContext(ctx).Model(&model.QuestionOccurrence{}).
		Where("id = ?", occurrenceID).Update("question_id", questionID).Error
}

// LockByID 用 SELECT ... FOR UPDATE 锁定片段行，供 A-22/A-23 串行化归属变更。
func (r *Repo) LockByID(ctx context.Context, userID, occurrenceID uint64) (*model.QuestionOccurrence, error) {
	var row model.QuestionOccurrence
	if err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND id = ?", userID, occurrenceID).Take(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// MergeToQuestion 是自动归并（docs/03 5.9.3）的归属变更：question_id=目标，
// merged_at=now，merge_score=score；不改 conversation_id、seq 区间、消息 ID。
// 条件 merged_at IS NULL 防止同一片段被重复归并（行锁下再判一次）。
func (r *Repo) MergeToQuestion(ctx context.Context, occurrenceID, targetQuestionID uint64, score float64, now time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&model.QuestionOccurrence{}).
		Where("id = ? AND merged_at IS NULL", occurrenceID).Updates(map[string]any{
		"question_id": targetQuestionID,
		"merged_at":   now,
		"merge_score": score,
		"updated_at":  now,
	})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// MoveToQuestionDetach 是 A-22 的归属变更：只改 question_id，merged_at 置 NULL，
// merge_score 保留原值，不改 conversation_id / seq 区间 / 消息 ID。
func (r *Repo) MoveToQuestionDetach(ctx context.Context, occurrenceID, questionID uint64, now time.Time) error {
	return r.db.WithContext(ctx).Model(&model.QuestionOccurrence{}).
		Where("id = ?", occurrenceID).Updates(map[string]any{
		"question_id": questionID,
		"merged_at":   nil,
		"updated_at":  now,
	}).Error
}

// MoveToQuestionRelink 是 A-23 的归属变更：改 question_id，merged_at=now，merge_score=NULL。
func (r *Repo) MoveToQuestionRelink(ctx context.Context, occurrenceID, questionID uint64, now time.Time) error {
	return r.db.WithContext(ctx).Model(&model.QuestionOccurrence{}).
		Where("id = ?", occurrenceID).Updates(map[string]any{
		"question_id": questionID,
		"merged_at":   now,
		"merge_score": nil,
		"updated_at":  now,
	}).Error
}

// QuestionStats 是一个问题当前片段的聚合（实时 COUNT，不信任冗余列）。
type QuestionStats struct {
	Total           int64      `gorm:"column:total"`
	Incomplete      int64      `gorm:"column:incomplete"`
	LastDiscussedAt *time.Time `gorm:"column:last_discussed_at"`
}

// StatsForQuestion 统计问题的片段数、含不完整回答的片段数与最近讨论时间（片段末条消息时间）。
func (r *Repo) StatsForQuestion(ctx context.Context, questionID uint64) (QuestionStats, error) {
	var row QuestionStats
	err := r.db.WithContext(ctx).Table("question_occurrences AS o").
		Joins("LEFT JOIN messages AS m ON m.id = o.end_message_id").
		Select("COUNT(*) AS total, "+
			"COALESCE(SUM(CASE WHEN o.answer_status = 'incomplete' THEN 1 ELSE 0 END), 0) AS incomplete, "+
			"MAX(COALESCE(m.message_time, m.collected_at)) AS last_discussed_at").
		Where("o.question_id = ?", questionID).Scan(&row).Error
	return row, err
}

// OccurrenceTimes 返回片段首条与末条消息的讨论时间 COALESCE(message_time, collected_at)。
func (r *Repo) OccurrenceTimes(ctx context.Context, startMessageID, endMessageID uint64) (time.Time, time.Time, error) {
	var row struct {
		StartAt time.Time `gorm:"column:start_at"`
		EndAt   time.Time `gorm:"column:end_at"`
	}
	err := r.db.WithContext(ctx).Table("messages AS sm").
		Joins("JOIN messages AS em ON em.id = ?", endMessageID).
		Select("COALESCE(sm.message_time, sm.collected_at) AS start_at, COALESCE(em.message_time, em.collected_at) AS end_at").
		Where("sm.id = ?", startMessageID).Take(&row).Error
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return row.StartAt.UTC(), row.EndAt.UTC(), nil
}

// DetailRow 是 A-09 讨论记录行：片段 + 会话 + 平台 + 讨论时间。
type DetailRow struct {
	ID                     uint64     `gorm:"column:id"`
	ConversationID         uint64     `gorm:"column:conversation_id"`
	ConversationTitle      string     `gorm:"column:conversation_title"`
	ConversationURL        string     `gorm:"column:conversation_url"`
	Platform               string     `gorm:"column:platform"`
	StartSeqNo             int        `gorm:"column:start_seq_no"`
	EndSeqNo               int        `gorm:"column:end_seq_no"`
	QuestionContent        string     `gorm:"column:question_content"`
	AnswerPreview          *string    `gorm:"column:answer_preview"`
	AnswerPreviewCharCount uint32     `gorm:"column:answer_preview_char_count"`
	AnswerPreviewTruncated bool       `gorm:"column:answer_preview_truncated"`
	AnswerStatus           string     `gorm:"column:answer_status"`
	ContentChangedAt       *time.Time `gorm:"column:content_changed_at"`
	MergedAt               *time.Time `gorm:"column:merged_at"`
	MergeScore             *float64   `gorm:"column:merge_score"`
	DiscussedAt            time.Time  `gorm:"column:discussed_at"`
}

// ListDetail 返回问题的讨论记录，按 discussed_at DESC 排序。
// discussed_at 取片段首条消息的 message_time，缺失时用 collected_at（docs/03 A-09）。
func (r *Repo) ListDetail(ctx context.Context, questionID uint64, limit int) ([]DetailRow, error) {
	var rows []DetailRow
	err := r.db.WithContext(ctx).Table("question_occurrences AS o").
		Joins("JOIN conversations AS c ON c.id = o.conversation_id").
		Joins("JOIN platforms AS p ON p.id = c.platform_id").
		Joins("JOIN messages AS m ON m.id = o.start_message_id").
		Select("o.id, o.conversation_id, c.title AS conversation_title, c.url AS conversation_url, "+
			"p.code AS platform, o.start_seq_no, o.end_seq_no, o.question_content, o.answer_preview, "+
			"o.answer_preview_char_count, o.answer_preview_truncated, o.answer_status, o.content_changed_at, "+
			"o.merged_at, o.merge_score, COALESCE(m.message_time, m.collected_at) AS discussed_at").
		Where("o.question_id = ?", questionID).
		Order("discussed_at DESC, o.id DESC").
		Limit(limit).Scan(&rows).Error
	return rows, err
}

// CountPair 是一次 COUNT(*) 与已归并数。
type CountPair struct {
	Total  int64 `gorm:"column:total"`
	Merged int64 `gorm:"column:merged"`
}

// CountWithMerged 统计问题的片段总数与 merged_at 非空数。
func (r *Repo) CountWithMerged(ctx context.Context, questionID uint64) (CountPair, error) {
	var row CountPair
	err := r.db.WithContext(ctx).Table("question_occurrences").
		Select("COUNT(*) AS total, COALESCE(SUM(merged_at IS NOT NULL), 0) AS merged").
		Where("question_id = ?", questionID).Scan(&row).Error
	return row, err
}

// DeleteByQuestions 删除指定问题的全部片段，返回删除行数（A-11/A-12）。
func (r *Repo) DeleteByQuestions(ctx context.Context, questionIDs []uint64) (int64, error) {
	if len(questionIDs) == 0 {
		return 0, nil
	}
	res := r.db.WithContext(ctx).Where("question_id IN ?", questionIDs).Delete(&model.QuestionOccurrence{})
	return res.RowsAffected, res.Error
}

// ConversationIDsByQuestion 返回问题片段涉及的会话（按 id 升序，M1 通常只有 1 个）。
func (r *Repo) ConversationIDsByQuestion(ctx context.Context, questionID uint64) ([]uint64, error) {
	var ids []uint64
	err := r.db.WithContext(ctx).Table("question_occurrences").
		Where("question_id = ?", questionID).
		Distinct("conversation_id").Order("conversation_id ASC").Scan(&ids).Error
	return ids, err
}

// QuestionIDsByConversation 返回会话产出的问题 id（A-12 重拆前的候选集）。
func (r *Repo) QuestionIDsByConversation(ctx context.Context, conversationID uint64) ([]uint64, error) {
	var ids []uint64
	err := r.db.WithContext(ctx).Table("question_occurrences").
		Where("conversation_id = ?", conversationID).
		Distinct("question_id").Order("question_id ASC").Scan(&ids).Error
	return ids, err
}
