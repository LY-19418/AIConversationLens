-- 0001_init.down.sql
-- 来源：docs/08 v1.0 §5。按依赖逆序 DROP；无物理外键，顺序只影响可读性。
-- 警告：会删除全部业务数据；仅用于本地 3307 开发库回滚。

SET NAMES utf8mb4;

DROP TABLE IF EXISTS sync_batches;
DROP TABLE IF EXISTS split_jobs;
DROP TABLE IF EXISTS question_relations;
DROP TABLE IF EXISTS question_categories;
DROP TABLE IF EXISTS categories;
DROP TABLE IF EXISTS question_occurrences;
DROP TABLE IF EXISTS questions;
DROP TABLE IF EXISTS messages;
DROP TABLE IF EXISTS conversations;
DROP TABLE IF EXISTS platforms;
DROP TABLE IF EXISTS users;
