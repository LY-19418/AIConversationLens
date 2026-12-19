-- 0003_seed_categories.up.sql
-- 来源：docs/08 v1.0 §5 / §6.3；docs/03 v1.3.0 2.6（U-08 临时默认 A）
-- 内容：8 个业务顶层目录（user 1，parent_id=0，level=1，sort_order 0..7）。「未分类」由 0002 写入，本文件不重复插入。
-- 幂等：显式 id + ON DUPLICATE KEY UPDATE id = id；用户改名/删除后不被种子覆盖。

SET NAMES utf8mb4;

INSERT INTO categories (id, user_id, parent_id, name, name_norm, path, level, sort_order, is_system, source, question_count)
VALUES
  (1, 1, 0, '编程开发',  '编程开发',  '/1/', 1, 0, 0, 'seed', 0),
  (2, 1, 0, '数据库',    '数据库',    '/2/', 1, 1, 0, 'seed', 0),
  (3, 1, 0, 'AI 与模型', 'ai 与模型', '/3/', 1, 2, 0, 'seed', 0),
  (4, 1, 0, '工具与环境', '工具与环境', '/4/', 1, 3, 0, 'seed', 0),
  (5, 1, 0, '学习与文档', '学习与文档', '/5/', 1, 4, 0, 'seed', 0),
  (6, 1, 0, '工作与项目', '工作与项目', '/6/', 1, 5, 0, 'seed', 0),
  (7, 1, 0, '生活与其他', '生活与其他', '/7/', 1, 6, 0, 'seed', 0),
  (8, 1, 0, '阅读与写作', '阅读与写作', '/8/', 1, 7, 0, 'seed', 0)
ON DUPLICATE KEY UPDATE id = id;
