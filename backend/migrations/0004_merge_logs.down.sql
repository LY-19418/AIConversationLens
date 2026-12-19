-- 0004_merge_logs.down.sql
-- 来源：docs/08 v1.0.1 §5。先删审计表，再删索引与两列。
-- 警告：会丢弃全部归并/移出/重新关联审计；不会把已归并片段还原到原问题。

SET NAMES utf8mb4;

DROP TABLE IF EXISTS question_merge_logs;

SET @sql = IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
    WHERE TABLE_SCHEMA = DATABASE()
      AND TABLE_NAME = 'question_occurrences'
      AND INDEX_NAME = 'idx_occ_merged') > 0,
  'ALTER TABLE question_occurrences DROP INDEX idx_occ_merged',
  'SET @noop = 1'
);
PREPARE stmt FROM @sql;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @sql = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA = DATABASE()
      AND TABLE_NAME = 'question_occurrences'
      AND COLUMN_NAME = 'merge_score') > 0,
  'ALTER TABLE question_occurrences DROP COLUMN merge_score',
  'SET @noop = 1'
);
PREPARE stmt FROM @sql;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @sql = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA = DATABASE()
      AND TABLE_NAME = 'question_occurrences'
      AND COLUMN_NAME = 'merged_at') > 0,
  'ALTER TABLE question_occurrences DROP COLUMN merged_at',
  'SET @noop = 1'
);
PREPARE stmt FROM @sql;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
