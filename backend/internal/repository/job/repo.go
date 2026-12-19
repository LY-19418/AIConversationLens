// Package job 提供 split_jobs 的入队与查询。
package job

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/ai-conversation-lens/backend/internal/model"
)

// Repo 是任务仓库。
type Repo struct{ db *gorm.DB }

// New 构造仓库。
func New(db *gorm.DB) *Repo { return &Repo{db: db} }

// WithDB 返回绑定到事务的副本。
func (r *Repo) WithDB(db *gorm.DB) *Repo { return &Repo{db: db} }

// Enqueue 幂等入队：依赖 uk_job_range(conversation_id, job_type, from_seq_no, to_seq_no)。
// 已存在同区间任务时不新建，返回已有任务与 created=false。
func (r *Repo) Enqueue(ctx context.Context, j *model.SplitJob) (*model.SplitJob, bool, error) {
	now := time.Now().UTC()
	j.CreatedAt = now
	j.UpdatedAt = now
	if j.Status == "" {
		j.Status = model.JobQueued
	}
	if j.JobType == "" {
		j.JobType = model.JobSplit
	}
	if j.MaxAttempts == 0 {
		j.MaxAttempts = 3
	}

	res := r.db.WithContext(ctx).Exec(`
		INSERT INTO split_jobs
			(user_id, conversation_id, job_type, status, priority, from_seq_no, to_seq_no,
			 attempt, max_attempts, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?)
		ON DUPLICATE KEY UPDATE id = id`,
		j.UserID, j.ConversationID, j.JobType, j.Status, j.Priority, j.FromSeqNo, j.ToSeqNo,
		j.MaxAttempts, j.CreatedAt, j.UpdatedAt)
	if res.Error != nil {
		return nil, false, res.Error
	}

	var existing model.SplitJob
	err := r.db.WithContext(ctx).
		Where("conversation_id = ? AND job_type = ? AND from_seq_no = ? AND to_seq_no = ?",
			j.ConversationID, j.JobType, j.FromSeqNo, j.ToSeqNo).
		Order("id ASC").Take(&existing).Error
	if err != nil {
		return nil, false, err
	}
	created := res.RowsAffected == 1
	return &existing, created, nil
}

// GetByID 按用户与 id 查任务。
func (r *Repo) GetByID(ctx context.Context, userID, id uint64) (*model.SplitJob, error) {
	var j model.SplitJob
	err := r.db.WithContext(ctx).Where("user_id = ? AND id = ?", userID, id).Take(&j).Error
	if err != nil {
		return nil, err
	}
	return &j, nil
}

// LatestByConversation 返回会话最近一个任务。
func (r *Repo) LatestByConversation(ctx context.Context, conversationID uint64) (*model.SplitJob, error) {
	var j model.SplitJob
	err := r.db.WithContext(ctx).
		Where("conversation_id = ?", conversationID).
		Order("created_at DESC, id DESC").Take(&j).Error
	if err != nil {
		return nil, err
	}
	return &j, nil
}

// ActiveByConversation 返回会话当前的 queued|running 任务（A-12 幂等入口）。
func (r *Repo) ActiveByConversation(ctx context.Context, conversationID uint64) (*model.SplitJob, error) {
	var j model.SplitJob
	err := r.db.WithContext(ctx).
		Where("conversation_id = ? AND status IN ?", conversationID,
			[]model.JobStatus{model.JobQueued, model.JobRunning}).
		Order("id ASC").Take(&j).Error
	if err != nil {
		return nil, err
	}
	return &j, nil
}

// ErrNotFound 暴露统一的未找到判断。
func ErrNotFound(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }

// ErrNotRetryable 表示任务在加锁后已不处于 failed|partial，不能再重置（A-19）。
var ErrNotRetryable = errors.New("job: not retryable")

// ListFilter 是 A-18 任务列表的查询条件。
type ListFilter struct {
	UserID         uint64
	ConversationID *uint64
	Statuses       []model.JobStatus
	CursorTime     *time.Time
	CursorID       int64
	PageSize       int
}

func (r *Repo) listQuery(ctx context.Context, f ListFilter) *gorm.DB {
	q := r.db.WithContext(ctx).Model(&model.SplitJob{}).Where("user_id = ?", f.UserID)
	if f.ConversationID != nil {
		q = q.Where("conversation_id = ?", *f.ConversationID)
	}
	if len(f.Statuses) > 0 {
		q = q.Where("status IN ?", f.Statuses)
	}
	return q
}

// List 按 created_at DESC, id DESC 做 keyset 分页，返回 pageSize+1 行供判断 has_more。
func (r *Repo) List(ctx context.Context, f ListFilter) ([]model.SplitJob, error) {
	q := r.listQuery(ctx, f)
	if f.CursorTime != nil {
		at := f.CursorTime.UTC()
		q = q.Where("(created_at < ?) OR (created_at = ? AND id < ?)", at, at, f.CursorID)
	}
	var rows []model.SplitJob
	err := q.Order("created_at DESC, id DESC").Limit(f.PageSize + 1).Find(&rows).Error
	return rows, err
}

// Count 返回满足过滤条件（不含游标）的任务总数，仅 A-18 第一页使用。
func (r *Repo) Count(ctx context.Context, f ListFilter) (int64, error) {
	var n int64
	err := r.listQuery(ctx, f).Count(&n).Error
	return n, err
}

// LockByID 用 SELECT ... FOR UPDATE 锁定任务行，供 A-19 重试串行化。
func (r *Repo) LockByID(ctx context.Context, userID, id uint64) (*model.SplitJob, error) {
	var j model.SplitJob
	if err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND id = ?", userID, id).Take(&j).Error; err != nil {
		return nil, err
	}
	return &j, nil
}

// ResetForRetry 按 A-19 把 failed|partial 任务重置为 queued：
// attempt=0、next_retry_at=now、清 error_* 与 lease_*、started_at/finished_at/duration_ms/stats 置 NULL；
// provider/model/prompt_version/skill_version 保留供追溯。
func (r *Repo) ResetForRetry(ctx context.Context, id uint64, now time.Time) error {
	res := r.db.WithContext(ctx).Model(&model.SplitJob{}).
		Where("id = ? AND status IN ?", id, []model.JobStatus{model.JobFailed, model.JobPartial}).
		Updates(map[string]any{
			"status":           model.JobQueued,
			"attempt":          0,
			"next_retry_at":    now,
			"error_code":       nil,
			"error_message":    nil,
			"lease_owner":      nil,
			"lease_expires_at": nil,
			"started_at":       nil,
			"finished_at":      nil,
			"duration_ms":      nil,
			"stats":            nil,
			"updated_at":       now,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrNotRetryable
	}
	return nil
}

// EnqueueResplit 为重新拆分取/建任务：同区间已有 queued|running 时原样返回（idempotent=true）；
// 已有同区间终态任务时复用它并重置为 queued（uk_job_range 不允许重复行）；否则新建。
func (r *Repo) EnqueueResplit(ctx context.Context, j *model.SplitJob) (*model.SplitJob, bool, error) {
	return r.enqueueOrReset(ctx, j)
}

// EnqueueTitleRefresh 为标题刷新取/建任务（docs/03 4.4.8）：同会话同区间同 job_type
// 已有 queued|running 时复用；已有终态则复用同一行重置为 queued；否则新建。
func (r *Repo) EnqueueTitleRefresh(ctx context.Context, j *model.SplitJob) (*model.SplitJob, bool, error) {
	return r.enqueueOrReset(ctx, j)
}

// enqueueOrReset 是重新拆分与标题刷新共用的幂等入队：进行中复用、终态重置、否则新建。
func (r *Repo) enqueueOrReset(ctx context.Context, j *model.SplitJob) (*model.SplitJob, bool, error) {
	now := time.Now().UTC()

	var existing model.SplitJob
	err := r.db.WithContext(ctx).
		Where("conversation_id = ? AND job_type = ? AND from_seq_no = ? AND to_seq_no = ?",
			j.ConversationID, j.JobType, j.FromSeqNo, j.ToSeqNo).
		Order("id ASC").Take(&existing).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		created, _, err := r.Enqueue(ctx, j)
		if err != nil {
			return nil, false, err
		}
		return created, false, nil
	case err != nil:
		return nil, false, err
	}

	if existing.Status == model.JobQueued || existing.Status == model.JobRunning {
		return &existing, true, nil
	}
	if err := r.db.WithContext(ctx).Model(&model.SplitJob{}).Where("id = ?", existing.ID).Updates(map[string]any{
		"status":           model.JobQueued,
		"priority":         j.Priority,
		"attempt":          0,
		"max_attempts":     j.MaxAttempts,
		"error_code":       nil,
		"error_message":    nil,
		"lease_owner":      nil,
		"lease_expires_at": nil,
		"next_retry_at":    nil,
		"started_at":       nil,
		"finished_at":      nil,
		"duration_ms":      nil,
		"stats":            nil,
		"updated_at":       now,
	}).Error; err != nil {
		return nil, false, err
	}
	var fresh model.SplitJob
	if err := r.db.WithContext(ctx).Where("id = ?", existing.ID).Take(&fresh).Error; err != nil {
		return nil, false, err
	}
	return &fresh, false, nil
}

// UpdateSplitState 同步会话聚合态。
func (r *Repo) UpdateSplitState(ctx context.Context, conversationID uint64, state model.SplitState) error {
	fields := map[string]any{"split_state": state}
	if state == model.SplitQueued || state == model.SplitRunning {
		fields["last_split_at"] = time.Now().UTC()
	}
	return r.db.WithContext(ctx).Model(&model.Conversation{}).
		Where("id = ?", conversationID).Updates(fields).Error
}

// LeaseTTL 是任务租约时长（docs/03 2.7.2）。
const LeaseTTL = 120 * time.Second

// MaxConcurrency 是单机 worker 并发上限（docs/12 B2-01：取 1~5 条）。
const MaxConcurrency = 5

// Claim 领取至多 limit 个到期 queued 任务，置 running 并写 120s 租约。
// 规则：
//   - FOR UPDATE SKIP LOCKED 取候选，避免多 worker 抢同一行；
//   - 锁会话行（NOWAIT），同一会话已有 running 时跳过，保证单会话单 running；
//   - attempt 在领取时 +1，退避与熔断据此判断。
func (r *Repo) Claim(ctx context.Context, owner string, limit int, now time.Time) ([]model.SplitJob, error) {
	if limit <= 0 {
		limit = 1
	}
	if limit > MaxConcurrency {
		limit = MaxConcurrency
	}
	out := make([]model.SplitJob, 0, limit)

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var candidates []model.SplitJob
		err := tx.Raw(`
			SELECT * FROM split_jobs
			WHERE status = 'queued' AND (next_retry_at IS NULL OR next_retry_at <= ?)
			ORDER BY priority ASC, id ASC
			LIMIT ? FOR UPDATE SKIP LOCKED`, now, limit*4).Scan(&candidates).Error
		if err != nil {
			return err
		}
		for _, cand := range candidates {
			if len(out) >= limit {
				break
			}
			var locked model.Conversation
			lockErr := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "NOWAIT"}).
				Select("id").Where("id = ?", cand.ConversationID).Take(&locked).Error
			if errors.Is(lockErr, gorm.ErrRecordNotFound) {
				// 会话已删：任务不可重试，直接 canceled（30008）。
				if err := tx.Exec(`
					UPDATE split_jobs
					SET status = 'canceled', finished_at = ?, error_code = '30008', error_message = '会话已删除',
					    lease_owner = NULL, lease_expires_at = NULL, updated_at = ?
					WHERE id = ?`, now, now, cand.ID).Error; err != nil {
					return err
				}
				continue
			}
			if lockErr != nil {
				continue // 同步或另一个 worker 正在处理该会话
			}
			var running int64
			if err := tx.Model(&model.SplitJob{}).
				Where("conversation_id = ? AND status = ?", cand.ConversationID, model.JobRunning).
				Count(&running).Error; err != nil {
				return err
			}
			if running > 0 {
				continue
			}
			res := tx.Exec(`
				UPDATE split_jobs
				SET status = 'running', attempt = attempt + 1, lease_owner = ?, lease_expires_at = ?,
				    started_at = ?, finished_at = NULL, duration_ms = NULL, next_retry_at = NULL,
				    error_code = NULL, error_message = NULL, updated_at = ?
				WHERE id = ? AND status = 'queued'`,
				owner, now.Add(LeaseTTL), now, now, cand.ID)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				continue
			}
			var fresh model.SplitJob
			if err := tx.Where("id = ?", cand.ID).Take(&fresh).Error; err != nil {
				return err
			}
			out = append(out, fresh)
		}
		return nil
	})
	return out, err
}

// ReclaimExpired 回收租约过期的 running 任务：
// attempt+1 后回到 queued；attempt 已达 max_attempts 的置 failed 并返回，供上层写 D-05′ 降级。
func (r *Repo) ReclaimExpired(ctx context.Context, now time.Time) ([]model.SplitJob, error) {
	var failed []model.SplitJob
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var expired []model.SplitJob
		err := tx.Raw(`
			SELECT * FROM split_jobs
			WHERE status = 'running' AND lease_expires_at IS NOT NULL AND lease_expires_at < ?
			ORDER BY id ASC LIMIT 20 FOR UPDATE SKIP LOCKED`, now).Scan(&expired).Error
		if err != nil {
			return err
		}
		for _, j := range expired {
			// attempt 在 Claim 时已 +1；租约过期是同一尝试中断，不重复计数。
			attempt := j.Attempt
			if attempt >= uint16(j.MaxAttempts) {
				if err := tx.Exec(`
					UPDATE split_jobs
					SET status = 'failed', attempt = ?, finished_at = ?, error_code = '50001',
					    error_message = 'worker 租约过期，任务中断', lease_owner = NULL, lease_expires_at = NULL,
					    duration_ms = CASE WHEN started_at IS NULL THEN NULL ELSE TIMESTAMPDIFF(MICROSECOND, started_at, ?) DIV 1000 END,
					    updated_at = ?
					WHERE id = ?`, attempt, now, now, now, j.ID).Error; err != nil {
					return err
				}
				j.Attempt = uint16(attempt)
				j.Status = model.JobFailed
				failed = append(failed, j)
				continue
			}
			if err := tx.Exec(`
				UPDATE split_jobs
				SET status = 'queued', attempt = ?, next_retry_at = ?, error_code = '50001',
				    error_message = 'worker 租约过期，重新入队', lease_owner = NULL, lease_expires_at = NULL,
				    updated_at = ?
				WHERE id = ?`, attempt, now, now, j.ID).Error; err != nil {
				return err
			}
		}
		return nil
	})
	return failed, err
}

// RenewLease 续租；返回 false 表示租约已不属于该 worker（任务被回收）。
func (r *Repo) RenewLease(ctx context.Context, id uint64, owner string, now time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Exec(`
		UPDATE split_jobs SET lease_expires_at = ?, updated_at = ?
		WHERE id = ? AND status = 'running' AND lease_owner = ?`,
		now.Add(LeaseTTL), now, id, owner)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// Outcome 是一次任务处理的终态描述。
type Outcome struct {
	Status        model.JobStatus
	ErrorCode     string
	ErrorMessage  string
	Stats         map[string]any
	Provider      string
	Model         string
	PromptVersion string
	SkillVersion  string
	NextRetryAt   *time.Time
}

// Finish 写任务终态；只更新仍由本 worker 持有的 running 行。
// 回 queued（可重试）时清 finished_at 与 duration_ms，并写 next_retry_at。
func (r *Repo) Finish(ctx context.Context, job *model.SplitJob, owner string, out Outcome, now time.Time) error {
	fields := map[string]any{
		"status":           out.Status,
		"error_code":       nilIfEmpty(out.ErrorCode),
		"error_message":    nilIfEmpty(out.ErrorMessage),
		"lease_owner":      nil,
		"lease_expires_at": nil,
		"updated_at":       now,
	}
	if out.Status == model.JobQueued {
		fields["next_retry_at"] = out.NextRetryAt
		fields["finished_at"] = nil
		fields["duration_ms"] = nil
	} else {
		fields["next_retry_at"] = nil
		fields["finished_at"] = now
		if job.StartedAt != nil {
			fields["duration_ms"] = uint32(now.Sub(*job.StartedAt).Milliseconds())
		}
	}
	if out.Stats != nil {
		raw, err := json.Marshal(out.Stats)
		if err != nil {
			return err
		}
		fields["stats"] = raw
	}
	setIfNotEmpty(fields, "provider", out.Provider)
	setIfNotEmpty(fields, "model", out.Model)
	setIfNotEmpty(fields, "prompt_version", out.PromptVersion)
	setIfNotEmpty(fields, "skill_version", out.SkillVersion)

	return r.db.WithContext(ctx).Model(&model.SplitJob{}).
		Where("id = ? AND status = ? AND lease_owner = ?", job.ID, model.JobRunning, owner).
		Updates(fields).Error
}

// SetStats 把统计写回已不在 running 的任务（例如租约过期已置 failed 的任务补降级计数）。
func (r *Repo) SetStats(ctx context.Context, id uint64, stats map[string]any) error {
	if stats == nil {
		return nil
	}
	raw, err := json.Marshal(stats)
	if err != nil {
		return err
	}
	return r.db.WithContext(ctx).Model(&model.SplitJob{}).
		Where("id = ?", id).Update("stats", raw).Error
}

// RecountState 按任务状态汇总会话 split_state（running > queued > failed > done）。
func (r *Repo) RecountState(ctx context.Context, conversationID uint64) (model.SplitState, error) {
	var rows []struct {
		Status model.JobStatus
		N      int64
	}
	err := r.db.WithContext(ctx).Model(&model.SplitJob{}).
		Select("status, COUNT(*) AS n").
		Where("conversation_id = ?", conversationID).
		Group("status").Scan(&rows).Error
	if err != nil {
		return model.SplitNone, err
	}
	counts := map[model.JobStatus]int64{}
	for _, row := range rows {
		counts[row.Status] = row.N
	}
	switch {
	case counts[model.JobRunning] > 0:
		return model.SplitRunning, nil
	case counts[model.JobQueued] > 0:
		return model.SplitQueued, nil
	case counts[model.JobFailed] > 0:
		return model.SplitFailed, nil
	case len(counts) == 0:
		return model.SplitNone, nil
	default:
		return model.SplitDone, nil
	}
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func setIfNotEmpty(fields map[string]any, key, value string) {
	if value != "" {
		fields[key] = value
	}
}
