-- 0001_init.up.sql
-- 来源：docs/08-数据库最终设计.md v1.0 §2 / §5（派生自 docs/03 v1.3.0 第 2 章）
-- 内容：11 张业务表 + 全部索引。question_occurrences 此时【不含】merged_at / merge_score / idx_occ_merged，
--       三者由 0004 追加。question_merge_logs 也在 0004 创建。
-- 约定：InnoDB / utf8mb4_0900_ai_ci / ROW_FORMAT=DYNAMIC；时间一律 DATETIME(3) 存 UTC；
--       不建物理外键；无软删除列；表名与索引名严格照 08。
-- 可重复执行：所有 CREATE TABLE 使用 IF NOT EXISTS（迁移版本由 schema_migrations 记录）。

SET NAMES utf8mb4;

-- 2.1 users（单用户占位）
CREATE TABLE IF NOT EXISTS users (
  id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键；M1 固定 1',
  username      VARCHAR(64)     NOT NULL DEFAULT 'local' COMMENT '登录用户名；M1 不登录，仅占位',
  email         VARCHAR(190)    NULL DEFAULT NULL COMMENT '预留',
  password_hash VARCHAR(255)    NULL DEFAULT NULL COMMENT 'M1 留空（I-04：不做登录）',
  display_name  VARCHAR(64)     NULL DEFAULT NULL COMMENT '预留',
  created_at    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '行插入时刻（UTC）',
  updated_at    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '行最后修改时刻（UTC）',
  PRIMARY KEY (id),
  UNIQUE KEY uk_users_username (username)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci ROW_FORMAT=DYNAMIC COMMENT='单用户占位；不做账号体系';

-- 2.2 platforms（平台字典）
CREATE TABLE IF NOT EXISTS platforms (
  id                SMALLINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键',
  code              VARCHAR(32)       NOT NULL COMMENT '平台代码：deepseek / doubao / kimi；扩展与 API 用此值',
  name              VARCHAR(64)       NOT NULL COMMENT '展示名',
  home_url          VARCHAR(255)      NULL DEFAULT NULL COMMENT '平台主页',
  chat_url_pattern  VARCHAR(255)      NULL DEFAULT NULL COMMENT '会话 URL 正则，M1 可选校验',
  enabled           TINYINT(1)        NOT NULL DEFAULT 1 COMMENT 'M1 适配器是否已实现；不是同步校验开关（R-17）',
  sort_order        INT               NOT NULL DEFAULT 0 COMMENT '展示排序',
  created_at        DATETIME(3)       NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时刻（UTC）',
  updated_at        DATETIME(3)       NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时刻（UTC）',
  PRIMARY KEY (id),
  UNIQUE KEY uk_platforms_code (code)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci ROW_FORMAT=DYNAMIC COMMENT='平台字典：预置三行，M1 只实现 deepseek 适配器';

-- 2.3 conversations（原始会话 / 聊天室）
CREATE TABLE IF NOT EXISTS conversations (
  id                        BIGINT UNSIGNED   NOT NULL AUTO_INCREMENT COMMENT '主键',
  user_id                   BIGINT UNSIGNED   NOT NULL COMMENT '逻辑外键 -> users.id',
  platform_id               SMALLINT UNSIGNED NOT NULL COMMENT '逻辑外键 -> platforms.id；平台只存在这一层',
  platform_conversation_id  VARCHAR(191)      NOT NULL COMMENT '平台会话 ID；取不到时用 url 的 sha1 前 40 位',
  title                     VARCHAR(255)      NOT NULL DEFAULT '' COMMENT '会话标题；空则 API 返回「未命名会话」',
  url                       VARCHAR(1024)     NOT NULL DEFAULT '' COMMENT '原会话地址（D-08 唯一跳转依据）',
  message_count             INT UNSIGNED      NOT NULL DEFAULT 0 COMMENT '消息冗余计数，同步时增量维护',
  max_seq_no                INT               NOT NULL DEFAULT -1 COMMENT '已分配的最大 seq_no；-1 表示尚无消息',
  last_message_at           DATETIME(3)       NULL DEFAULT NULL COMMENT 'max(message_time/collected_at)，列表排序键',
  sync_state                ENUM('pending','syncing','synced','partial','failed') NOT NULL DEFAULT 'pending' COMMENT '同步聚合态（2.12）',
  sync_error_code           VARCHAR(32)       NULL DEFAULT NULL COMMENT '失败/部分失败业务码，如 30011',
  sync_error_message        VARCHAR(500)      NULL DEFAULT NULL COMMENT '给人看，不含堆栈',
  last_synced_at            DATETIME(3)       NULL DEFAULT NULL COMMENT '最近一次同步成功完成时间',
  split_state               ENUM('none','queued','running','done','failed') NOT NULL DEFAULT 'none' COMMENT '拆分聚合态；真相在 split_jobs',
  last_split_at             DATETIME(3)       NULL DEFAULT NULL COMMENT '最近一次拆分动作时间',
  is_platform_deleted       TINYINT(1)        NOT NULL DEFAULT 0 COMMENT '原平台会话疑似删除（BR-3.6）',
  created_at                DATETIME(3)       NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时刻（UTC）',
  updated_at                DATETIME(3)       NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时刻（UTC）',
  PRIMARY KEY (id),
  UNIQUE KEY uk_conv_platform (user_id, platform_id, platform_conversation_id),
  KEY idx_conv_recent (user_id, last_message_at DESC, id DESC),
  KEY idx_conv_split (user_id, split_state, updated_at),
  KEY idx_conv_sync (user_id, sync_state)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci ROW_FORMAT=DYNAMIC COMMENT='原始会话（聊天室）；平台信息的唯一载体';

-- 2.4 messages（原始消息）
CREATE TABLE IF NOT EXISTS messages (
  id                  BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键',
  conversation_id     BIGINT UNSIGNED NOT NULL COMMENT '逻辑外键 -> conversations.id',
  user_id             BIGINT UNSIGNED NOT NULL COMMENT '冗余，便于隔离过滤',
  seq_no              INT UNSIGNED    NOT NULL COMMENT '会话内从 0 递增，服务端分配（I-08）',
  platform_message_id VARCHAR(191)    NULL DEFAULT NULL COMMENT '平台消息 ID，允许缺失',
  dedupe_key          VARCHAR(255)    NOT NULL COMMENT '去重键，服务端计算（2.8.2）；255 容纳 pm: + 191 字符平台 ID（D-07）',
  parent_message_id   BIGINT UNSIGNED NULL DEFAULT NULL COMMENT '逻辑外键 -> messages.id（平台有父子关系时）',
  role                ENUM('user','assistant','system') NOT NULL COMMENT '角色',
  content             MEDIUMTEXT      NOT NULL COMMENT '原文，不改写；DB 上限 16MB，API 单条限 64KB',
  content_format      ENUM('text','markdown') NOT NULL DEFAULT 'markdown' COMMENT '保真格式（BR-2.4）',
  content_hash        CHAR(64)        NOT NULL COMMENT 'sha256 hex（小写），服务端计算',
  char_count          INT UNSIGNED    NOT NULL DEFAULT 0 COMMENT 'rune 数，用于分块与折叠',
  message_time        DATETIME(3)     NULL DEFAULT NULL COMMENT '平台时间，不可信，仅展示',
  collected_at        DATETIME(3)     NOT NULL COMMENT '扩展读到该消息的时间',
  dom_locator         JSON            NULL DEFAULT NULL COMMENT 'M1.5 定位数据（2.8.3）',
  is_incomplete       TINYINT(1)      NOT NULL DEFAULT 0 COMMENT '采集时回答仍在生成（BR-4.5）',
  edited_at           DATETIME(3)     NULL DEFAULT NULL COMMENT '正文被覆盖的时间（BR-3.4）',
  created_at          DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '入库时刻（UTC）',
  updated_at          DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '最后修改时刻（UTC）',
  PRIMARY KEY (id),
  UNIQUE KEY uk_msg_dedupe (conversation_id, dedupe_key),
  UNIQUE KEY uk_msg_seq (conversation_id, seq_no),
  KEY idx_msg_hash (conversation_id, content_hash),
  KEY idx_msg_role (conversation_id, role, seq_no)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci ROW_FORMAT=DYNAMIC COMMENT='原始消息；双唯一键保证去重与顺序';

-- 2.5 questions（问题索引，平台无关）
CREATE TABLE IF NOT EXISTS questions (
  id                        BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT COMMENT '主键',
  user_id                   BIGINT UNSIGNED  NOT NULL COMMENT '逻辑外键 -> users.id',
  title                     VARCHAR(120)     NOT NULL COMMENT '4~40 rune；不得为空/纯数字（自动规则）',
  title_norm                VARCHAR(120)     NOT NULL COMMENT 'LOWER(TRIM(title))，自动查重',
  title_source              ENUM('ai','fallback','manual') NOT NULL DEFAULT 'ai' COMMENT 'manual 后永不覆盖',
  summary                   VARCHAR(500)     NULL DEFAULT NULL COMMENT '客观摘要 <=200 rune；列表全文返回，前端省略',
  keywords                  VARCHAR(255)     NOT NULL DEFAULT '' COMMENT '空格分隔小写词，3~8 个',
  status                    ENUM('processing','ready','needs_retry') NOT NULL DEFAULT 'processing' COMMENT '回答不完整不在此列',
  occurrence_count          SMALLINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '片段冗余计数，须与 COUNT(*) 一致',
  first_discussed_at        DATETIME(3)      NULL DEFAULT NULL COMMENT '最早片段讨论时间',
  last_discussed_at         DATETIME(3)      NULL DEFAULT NULL COMMENT '最晚片段讨论时间；列表默认排序键',
  primary_category_id       BIGINT UNSIGNED  NULL DEFAULT NULL COMMENT '主目录（sort_order 最小）；列表展示用',
  category_source           ENUM('none','auto','manual') NOT NULL DEFAULT 'none' COMMENT 'manual 后跳过自动分类',
  has_incomplete_occurrence TINYINT(1)       NOT NULL DEFAULT 0 COMMENT '派生缓存，供列表徽标',
  created_at                DATETIME(3)      NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时刻（UTC）',
  updated_at                DATETIME(3)      NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时刻（UTC）',
  PRIMARY KEY (id),
  KEY idx_q_list (user_id, last_discussed_at DESC, id DESC),
  KEY idx_q_status (user_id, status),
  KEY idx_q_title_norm (user_id, title_norm),
  KEY idx_q_primary_cat (user_id, primary_category_id, last_discussed_at DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci ROW_FORMAT=DYNAMIC COMMENT='问题索引；刻意不加 platform_id（R-17），平台由会话推导';

-- 2.6 question_occurrences（讨论片段）——0001 形态：无 merged_at / merge_score / idx_occ_merged
CREATE TABLE IF NOT EXISTS question_occurrences (
  id                          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键',
  question_id                 BIGINT UNSIGNED NOT NULL COMMENT '逻辑外键 -> questions.id；可变列（归并/移出/重关联）',
  conversation_id             BIGINT UNSIGNED NOT NULL COMMENT '逻辑外键 -> conversations.id；归并绝不修改',
  user_id                     BIGINT UNSIGNED NOT NULL COMMENT '冗余，隔离过滤',
  start_message_id            BIGINT UNSIGNED NOT NULL COMMENT '片段首条消息（role=user）',
  end_message_id              BIGINT UNSIGNED NOT NULL COMMENT '片段末条消息',
  answer_message_id           BIGINT UNSIGNED NULL DEFAULT NULL COMMENT '代表回答（末条完整 assistant），无则 NULL',
  start_seq_no                INT UNSIGNED    NOT NULL COMMENT '冗余边界，免 join 排序/查重',
  end_seq_no                  INT UNSIGNED    NOT NULL COMMENT '冗余边界',
  question_content            MEDIUMTEXT      NOT NULL COMMENT '片段内首条 user 消息原文',
  answer_preview              MEDIUMTEXT      NULL DEFAULT NULL COMMENT '预览权威来源：代表回答原文快照',
  answer_preview_char_count   INT UNSIGNED    NOT NULL DEFAULT 0 COMMENT 'rune 数',
  answer_preview_truncated    TINYINT(1)      NOT NULL DEFAULT 0 COMMENT '超过 600 折叠阈值仅标记，不截断存储',
  answer_status               ENUM('complete','incomplete','missing') NOT NULL DEFAULT 'complete' COMMENT '片段回答状态（BR-4.5）',
  content_hash                CHAR(64)        NOT NULL COMMENT '片段内全部消息 hash 串接后的 sha256',
  source                      ENUM('ai','fallback','manual') NOT NULL DEFAULT 'ai' COMMENT 'fallback=D-05′ 整会话降级',
  confidence                  DECIMAL(4,3)    NULL DEFAULT NULL COMMENT '模型置信度 0.000~1.000',
  content_changed_at          DATETIME(3)     NULL DEFAULT NULL COMMENT '片段内消息被编辑/重生成的时间',
  created_at                  DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时刻（UTC）',
  updated_at                  DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时刻（UTC）',
  PRIMARY KEY (id),
  UNIQUE KEY uk_occ_range (conversation_id, start_seq_no),
  KEY idx_occ_question (question_id, start_seq_no),
  KEY idx_occ_conv (conversation_id, end_seq_no),
  KEY idx_occ_answer (answer_message_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci ROW_FORMAT=DYNAMIC COMMENT='讨论片段；只改归属，不动会话/seq/消息';

-- 2.7 categories（树形目录）
CREATE TABLE IF NOT EXISTS categories (
  id             BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT COMMENT '主键',
  user_id        BIGINT UNSIGNED  NOT NULL COMMENT '逻辑外键 -> users.id',
  parent_id      BIGINT UNSIGNED  NOT NULL DEFAULT 0 COMMENT '0=根；不用 NULL，便于唯一键与递归',
  name           VARCHAR(32)      NOT NULL COMMENT '2~12 字符，无标点（BR-6.6）',
  name_norm      VARCHAR(32)      NOT NULL COMMENT 'LOWER(TRIM(name))，同级查重',
  path           VARCHAR(255)     NOT NULL DEFAULT '/' COMMENT '物化路径 /<id>/<id>/，子树查询用',
  level          TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '1~3；level=parent.level+1',
  sort_order     INT              NOT NULL DEFAULT 0 COMMENT '手动排序；「未分类」固定 2147483647',
  is_system      TINYINT(1)       NOT NULL DEFAULT 0 COMMENT '「未分类」=1，不可删不可移',
  sys_key        VARCHAR(8)       GENERATED ALWAYS AS (IF(is_system = 1, 'UNCAT', NULL)) STORED COMMENT '保证每用户只有一个系统目录',
  source         ENUM('seed','auto','manual') NOT NULL DEFAULT 'manual' COMMENT '来源可追溯（BR-6.5）',
  question_count INT UNSIGNED     NOT NULL DEFAULT 0 COMMENT '仅本目录直接关联数（不含子目录）',
  created_at     DATETIME(3)      NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时刻（UTC）',
  updated_at     DATETIME(3)      NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时刻（UTC）',
  PRIMARY KEY (id),
  UNIQUE KEY uk_cat_name (user_id, parent_id, name_norm),
  UNIQUE KEY uk_cat_system (user_id, sys_key),
  KEY idx_cat_tree (user_id, parent_id, sort_order, id),
  KEY idx_cat_path (user_id, path)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci ROW_FORMAT=DYNAMIC COMMENT='树形目录；「未分类」为系统目录';

-- 2.8 question_categories（问题 ↔ 目录）
CREATE TABLE IF NOT EXISTS question_categories (
  id          BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT COMMENT '主键',
  question_id BIGINT UNSIGNED  NOT NULL COMMENT '逻辑外键 -> questions.id',
  category_id BIGINT UNSIGNED  NOT NULL COMMENT '逻辑外键 -> categories.id',
  user_id     BIGINT UNSIGNED  NOT NULL COMMENT '冗余，隔离过滤',
  source      ENUM('auto','manual') NOT NULL DEFAULT 'auto' COMMENT '分类来源',
  sort_order  TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '1=主目录，2=次目录（<=2，BR-6.2）',
  created_at  DATETIME(3)      NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时刻（UTC）',
  PRIMARY KEY (id),
  UNIQUE KEY uk_qc (question_id, category_id),
  KEY idx_qc_cat (category_id, question_id),
  KEY idx_qc_user (user_id, category_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci ROW_FORMAT=DYNAMIC COMMENT='问题与目录多对多；每问题最多 2 条';

-- 2.9 question_relations（M1 只写 related）
CREATE TABLE IF NOT EXISTS question_relations (
  id                  BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键',
  user_id             BIGINT UNSIGNED NOT NULL COMMENT '隔离过滤',
  source_question_id  BIGINT UNSIGNED NOT NULL COMMENT '逻辑外键 -> questions.id（有向边起点）',
  target_question_id  BIGINT UNSIGNED NOT NULL COMMENT '逻辑外键 -> questions.id（有向边终点）',
  relation_type       ENUM('duplicate','related','prerequisite','follow_up') NOT NULL COMMENT 'M1 只写 related',
  confidence          DECIMAL(4,3)    NULL DEFAULT NULL COMMENT '判定置信度',
  source              ENUM('auto','manual') NOT NULL DEFAULT 'auto' COMMENT '来源',
  created_at          DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时刻（UTC）',
  PRIMARY KEY (id),
  UNIQUE KEY uk_rel (source_question_id, target_question_id, relation_type),
  KEY idx_rel_target (target_question_id, relation_type)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci ROW_FORMAT=DYNAMIC COMMENT='问题关联；M1 写数据、不开放接口';

-- 2.10 split_jobs（异步任务队列 + 状态机）
CREATE TABLE IF NOT EXISTS split_jobs (
  id               BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键',
  user_id          BIGINT UNSIGNED NOT NULL COMMENT '隔离过滤',
  conversation_id  BIGINT UNSIGNED NOT NULL COMMENT '逻辑外键 -> conversations.id',
  job_type         ENUM('split','resplit','title_refresh','classify_refresh') NOT NULL DEFAULT 'split' COMMENT 'M1 用 split/resplit/title_refresh；classify_refresh 预留',
  status           ENUM('queued','running','succeeded','partial','failed','skipped','canceled') NOT NULL DEFAULT 'queued' COMMENT '七状态（2.7）',
  priority         TINYINT         NOT NULL DEFAULT 5 COMMENT '0 最高；resplit 用 3',
  from_seq_no      INT UNSIGNED    NOT NULL DEFAULT 0 COMMENT '待处理区间起（含）',
  to_seq_no        INT UNSIGNED    NOT NULL DEFAULT 0 COMMENT '待处理区间止（含）',
  attempt          SMALLINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '已尝试次数',
  max_attempts     TINYINT UNSIGNED  NOT NULL DEFAULT 3 COMMENT '最大尝试次数',
  provider         VARCHAR(32)     NULL DEFAULT NULL COMMENT '如 deepseek',
  model            VARCHAR(64)     NULL DEFAULT NULL COMMENT '实际模型名',
  prompt_version   VARCHAR(16)     NULL DEFAULT NULL COMMENT '如 seg-1.0',
  skill_version    VARCHAR(16)     NULL DEFAULT NULL COMMENT 'SKILL.md version',
  error_code       VARCHAR(32)     NULL DEFAULT NULL COMMENT '4xxxx / 5xxxx',
  error_message    VARCHAR(500)    NULL DEFAULT NULL COMMENT '不含堆栈，可直接展示',
  lease_owner      VARCHAR(64)     NULL DEFAULT NULL COMMENT 'hostname:pid:goroutine',
  lease_expires_at DATETIME(3)     NULL DEFAULT NULL COMMENT '租约过期可被抢占',
  next_retry_at    DATETIME(3)     NULL DEFAULT NULL COMMENT '退避时间',
  started_at       DATETIME(3)     NULL DEFAULT NULL COMMENT '开始时刻（UTC）',
  finished_at      DATETIME(3)     NULL DEFAULT NULL COMMENT '结束时刻（UTC）',
  duration_ms      INT UNSIGNED    NULL DEFAULT NULL COMMENT '耗时毫秒',
  stats            JSON            NULL DEFAULT NULL COMMENT '分段/标题/分类/token/归并计数',
  created_at       DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时刻（UTC）',
  updated_at       DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时刻（UTC）',
  PRIMARY KEY (id),
  UNIQUE KEY uk_job_range (conversation_id, job_type, from_seq_no, to_seq_no),
  KEY idx_job_queue (status, next_retry_at, priority, id),
  KEY idx_job_conv (conversation_id, created_at DESC),
  KEY idx_job_lease (status, lease_expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci ROW_FORMAT=DYNAMIC COMMENT='DB 队列 + 租约；不引入 Redis';

-- 2.11 sync_batches（同步幂等记录）
CREATE TABLE IF NOT EXISTS sync_batches (
  id                  BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键',
  user_id             BIGINT UNSIGNED NOT NULL COMMENT '隔离过滤',
  client_request_id   VARCHAR(64)     NOT NULL COMMENT '取自 Idempotency-Key',
  request_hash        CHAR(64)        NOT NULL COMMENT '规范化 JSON 的 sha256',
  conversation_id     BIGINT UNSIGNED NULL DEFAULT NULL COMMENT '处理成功后回填',
  status              ENUM('processing','completed','failed') NOT NULL DEFAULT 'processing' COMMENT '批次处理状态',
  response_code       INT             NOT NULL DEFAULT 0 COMMENT '业务码（0=成功）',
  response_body       MEDIUMTEXT      NULL DEFAULT NULL COMMENT '原样重放用',
  received_count      INT UNSIGNED    NOT NULL DEFAULT 0 COMMENT '收到条数',
  inserted_count      INT UNSIGNED    NOT NULL DEFAULT 0 COMMENT '新增条数',
  updated_count       INT UNSIGNED    NOT NULL DEFAULT 0 COMMENT '更新条数',
  unchanged_count     INT UNSIGNED    NOT NULL DEFAULT 0 COMMENT '未变条数',
  rejected_count      INT UNSIGNED    NOT NULL DEFAULT 0 COMMENT '拒绝条数',
  created_at          DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时刻（UTC）',
  expires_at          DATETIME(3)     NOT NULL COMMENT '默认 created_at + 24h，过期清理',
  PRIMARY KEY (id),
  UNIQUE KEY uk_batch (user_id, client_request_id),
  KEY idx_batch_expire (expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci ROW_FORMAT=DYNAMIC COMMENT='Idempotency-Key 幂等记录；24h 原样重放';
