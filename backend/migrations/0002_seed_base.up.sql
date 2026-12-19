-- 0002_seed_base.up.sql
-- 来源：docs/08 v1.0 §5 / §6.1~§6.3；docs/03 v1.3.0 2.4.1、2.4.2、2.4.7、2.6
-- 内容：1 个本地用户、3 个平台（deepseek/doubao/kimi）、每个用户 1 个系统目录「未分类」。
-- 幂等：ON DUPLICATE KEY UPDATE id = id，不覆盖用户后续修改；可重复执行。

SET NAMES utf8mb4;

-- 6.1 用户（1 行）
INSERT INTO users (id, username, email, password_hash, display_name, created_at, updated_at)
VALUES (1, 'local', NULL, NULL, '本地用户', UTC_TIMESTAMP(3), UTC_TIMESTAMP(3))
ON DUPLICATE KEY UPDATE id = id;

-- 6.2 平台（3 行）：enabled 只表示适配器是否已实现，不是同步校验开关（R-17）
INSERT INTO platforms (id, code, name, home_url, chat_url_pattern, enabled, sort_order, created_at, updated_at)
VALUES
  (1, 'deepseek', 'DeepSeek', 'https://chat.deepseek.com/', '^https://chat\\.deepseek\\.com/', 1, 0, UTC_TIMESTAMP(3), UTC_TIMESTAMP(3)),
  (2, 'doubao',   '豆包',     'https://www.doubao.com/',  NULL,                              0, 1, UTC_TIMESTAMP(3), UTC_TIMESTAMP(3)),
  (3, 'kimi',     'Kimi',     'https://kimi.moonshot.cn/', NULL,                              0, 2, UTC_TIMESTAMP(3), UTC_TIMESTAMP(3))
ON DUPLICATE KEY UPDATE id = id;

-- 6.3 系统目录「未分类」（每用户唯一；M1 用户固定 id=1，系统目录固定 id=9）
INSERT INTO categories (id, user_id, parent_id, name, name_norm, path, level, sort_order, is_system, source, question_count)
VALUES (9, 1, 0, '未分类', '未分类', '/9/', 1, 2147483647, 1, 'seed', 0)
ON DUPLICATE KEY UPDATE id = id;

-- 兜底：若将来存在其他用户，同样保证每人恰好一个「未分类」
-- （M1 只有 user 1，本语句实际不插入；保留以匹配「每用户」口径）
INSERT INTO categories (user_id, parent_id, name, name_norm, path, level, sort_order, is_system, source, question_count)
SELECT u.id, 0, '未分类', '未分类', '/', 1, 2147483647, 1, 'seed', 0
FROM users u
WHERE NOT EXISTS (
  SELECT 1 FROM categories c WHERE c.user_id = u.id AND c.is_system = 1
)
ON DUPLICATE KEY UPDATE question_count = categories.question_count;

-- 新建的主键已知后再补物化路径（只修正仍为占位 '/' 的系统目录）
UPDATE categories
SET path = CONCAT('/', id, '/')
WHERE is_system = 1 AND path = '/';
