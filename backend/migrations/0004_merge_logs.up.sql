-- 0004_merge_logs.up.sql
-- 来源：docs/08 v1.0.1 §2.6、§2.12、§5；docs/03 v1.3.1 2.4.6、2.4.12、2.6
-- 内容：
--   1) question_occurrences 追加 merged_at、merge_score、idx_occ_merged；
--   2) 新建 question_merge_logs（action 含 merge/detach/relink）。
-- 幂等：MySQL 8 不支持 ADD COLUMN IF NOT EXISTS，这里用 information_schema + 动态 SQL 先判后建；
--       重复执行不会报错、不会重复加列/索引/表。
-- 说明：0003 与 0004 之间没有数据依赖；本文件只做结构变更，不写种子、不改业务数据。

SET NAMES utf8mb4;

-- 1.1 merged_at（仅当列不存在时执行）
SET @sql = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA = DATABASE()
      AND TABLE_NAME = 'question_occurrences'
      AND COLUMN_NAME = 'merged_at') = 0,
  'ALTER TABLE question_occurrences ADD COLUMN merged_at DATETIME(3) NULL DEFAULT NULL COMMENT ''最近一次被归并进其他问题的时刻（自动归并或人工 relink），NULL=从未归并'' AFTER content_changed_at',
  'SET @noop = 1'
);
PREPARE stmt FROM @sql;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

-- 1.2 merge_score（仅当列不存在时执行）
SET @sql = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA = DATABASE()
      AND TABLE_NAME = 'question_occurrences'
      AND COLUMN_NAME = 'merge_score') = 0,
  'ALTER TABLE question_occurrences ADD COLUMN merge_score DECIMAL(4,3) NULL DEFAULT NULL COMMENT ''自动归并置信度；人工 relink 写 NULL；移出后保留原值供审计'' AFTER merged_at',
  'SET @noop = 1'
);
PREPARE stmt FROM @sql;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

-- 1.3 idx_occ_merged（仅当索引不存在时执行）
SET @sql = IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
    WHERE TABLE_SCHEMA = DATABASE()
      AND TABLE_NAME = 'question_occurrences'
      AND INDEX_NAME = 'idx_occ_merged') = 0,
  'ALTER TABLE question_occurrences ADD INDEX idx_occ_merged (question_id, merged_at)',
  'SET @noop = 1'
);
PREPARE stmt FROM @sql;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

-- 2. question_merge_logs（只追加的归并审计；不设唯一键）
CREATE TABLE IF NOT EXISTS question_merge_logs (
  id               BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键',
  user_id          BIGINT UNSIGNED NOT NULL COMMENT '隔离过滤',
  occurrence_id    BIGINT UNSIGNED NOT NULL COMMENT '被移动的片段；同一片段可有多条历史',
  from_question_id BIGINT UNSIGNED NOT NULL COMMENT '动作前归属',
  to_question_id   BIGINT UNSIGNED NOT NULL COMMENT '动作后归属；detach 时为新建问题 id',
  action           ENUM('merge','detach','relink') NOT NULL COMMENT 'merge=自动归并；detach=移出；relink=重新关联',
  actor            ENUM('auto','manual') NOT NULL COMMENT 'merge 恒 auto；detach/relink 恒 manual',
  score            DECIMAL(4,3)    NULL DEFAULT NULL COMMENT '归并分；detach 写原分；relink 为 NULL',
  created_at       DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '动作发生时刻（UTC）',
  PRIMARY KEY (id),
  KEY idx_merge_occ (occurrence_id, created_at DESC),
  KEY idx_merge_from (from_question_id, created_at DESC),
  KEY idx_merge_to (to_question_id, created_at DESC),
  KEY idx_merge_user_time (user_id, created_at DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci ROW_FORMAT=DYNAMIC COMMENT='只追加的归并审计；action 含 relink（R-18）';
