# AI Conversation Lens · 第一阶段架构评审与 API 契约（M1）

> 版本：v1.3.6（批次 B 文档收口：标题刷新输入与同题探针例外、title_refresh 终态与 A-19 重试边界、编辑后预览/摘要边界；不改接口、字段、错误码与迁移）
> 角色：系统架构师
> 依据：`docs/项目设计文档.md`（唯一事实来源，只读）、`docs/01-第一阶段-项目分析基线.md`（I-01~I-12 / D-01~D-08）、`docs/02-第一阶段-PRD.md`（v0.4.2，业务规则以 PRD 为准）、`docs/06-第一阶段-开发任务清单.md` 第九节（9.1~9.4 = R-01~R-05；**9.5 = R-06~R-14**；**9.7 = R-15~R-16**；**R-17~R-18 为本轮新增裁定**）
> 本文只做评审与契约设计，不含业务代码；不改设计文档原文，不改他人交付文件。
> 编号约定：沿用 `I-xx` / `D-xx` / `BR-x.x` / `AC-xx` / `R-xx`（06 第九节决策号）；本文新增 `T-xx`（表/索引条目）、`A-xx`（接口条目）、`S-xx`（AI 契约条目）、`M-xx`（模块条目）、`RK-xx`（风险），供「契约冻结清单」逐条勾选。注意：清单条目号 `A-xx` 是序号，与第 4 章接口编号不同域。
>
> **v1.2 变更摘要**：新增 `question_merge_logs` 表与片段归并字段（12 张表）；流水线改为 `split → match/merge → enrich`；接口 21→22（新增 A-22 移出讨论）；列表/详情增加 `summary`、`merged_at`、`can_detach`；新增 2.13「M1.5 消息定位数据契约」；契约冻结清单 40→43 条。
> **v1.2.1 变更摘要（R-06~R-14 收尾）**：A-10 人工标题改 **1~40 rune**（自动仍 4~40 rune + 汉字 ≥4，两套校验分开）；A-22 标题**严格继承不加后缀**、重复移出 **200 + `already_detached`**、`30016` 只表示"片段从来不属于该问题"；5.9.3 摘要明确 **M1 归并后不重算**（R-06）并关闭 8.1 的 C-05；2.13 的 AC-35 改为表格，`platform_message_id` 为采集质量指标、`dom_locator` 四个必填子字段 100%（R-11）。接口数、表数、冻结条数均不变。
> **v1.2.2 变更摘要（R-15~R-16）**：A-16 改为**只有级联删除**（去掉 `mode`，删自身+全部子目录，问题零删除），补 8 步事务顺序与响应三计数；A-13 增 `with_impact`/`delete_impact` 供确认框；A-04 增 `last_synced_at`/`sync_error_code` 与 `data.summary` 五项计数；A-20 增 `sync_pending/syncing/partial` 计数并明确 `last_synced_at` 口径；新增 4.1.4「M1 无 Web 触发同步」，`/conversations/sync` 限定扩展调用、扩展未装走静态引导。表数、接口数、冻结 43 条均不变。
> **v1.3.0 变更摘要（R-17~R-18）**：**R-17 归并与平台无关**——`questions` 刻意不加 `platform_id`，平台只存于 `conversations`，匹配/召回/判定去掉平台过滤，平台字典预置 `deepseek/doubao/kimi` 三行、同步白名单同三值；**R-18 归并可撤销/拆分/重新关联**——新增 **A-23 `POST /questions/{id}/occurrences/{occurrence_id}/relink`**（并入其他已存在问题）、错误码 **30019**、`question_merge_logs.action` 增 `relink`；接口 22→**23**，冻结清单 43→**44**（A 段新增 A-18 条目）。表数 12 不变。
> **v1.3.1 变更摘要（Gate 1 前契约勘误 D-07）**：`messages.dedupe_key` 由 VARCHAR(191) 扩为 **VARCHAR(255)**（容纳 `pm:` + 191 字符平台 ID）；迁移文件统一为 `0004_merge_logs.*`；A-02 示例补 `message` 并把 `migration` 改为 `0004`；2.6 的 0004 片段按 `08` 补 `DESC`/`COMMENT`/`ROW_FORMAT=DYNAMIC`；2.4.5 主目录措辞改「`sort_order` 最小（1 为主）」；5.2/5.5 补前置 assistant 与单消息窗口两条校验例外；5.2 写明 `is_incomplete_answer` 解析后丢弃、`answer_status` 由 service 复核；3.6 补齐 `SplitResult`/`SegmentView`/`CategoryNode`/`Budget`/`NewCategory`/`Meta`。表数、接口数、冻结条数均不变。
> **v1.3.2 变更摘要（第二批契约勘误 D-08）**：A-08 补顶层 `data.summary` 计数对象（`total/processing/ready/needs_retry/incomplete`），明确 `total` 跟随完整筛选、四项不受 `display_status` 筛选影响，并与 `items[].summary` 文本区分；2.7.2 退避口径改为 `max_attempts=3` 时第 3 次失败直接 `failed`，`3 → +30s` 仅用于 `max_attempts>3`；2.6 明确 MySQL DDL 自动提交、执行器只保证逐支顺序与 checksum；A-05/A-09 的最近任务明确由 `split_jobs` 派生、不增 `latest_job_id`；A-12 错误码改为 `30001/30008/30013`，并写明全量重建范围与 5.3.3 例外。表数、接口数、冻结条数均不变。
> **v1.3.3 变更摘要（第三批契约收口 D3-01）**：A-12 响应补全顶层 `idempotent` 与 `job{id,conversation_id,job_type,status,from_seq_no,to_seq_no,attempt,max_attempts,created_at}`，与 `removed_questions/kept_questions` 合并为完整定义；2.7.2 幂等行区分「`queued|running` 返回已存在 job（`idempotent=true`）」与「终态 job 复用同一行重置为 `queued`（`idempotent=false`）」；A-18/A-19 补响应结构与游标字段，供 B3-01 与 Q3-01 对拍。表数、接口数、冻结条数均不变。
> **v1.3.4 变更摘要（第三批 Leader 裁定 D3-02）**：A-19 任务不存在改为 `404 + 30012`（与 4.6 及 A-17 一致，弃用 `30001`）；4.6 的 `30001` 说明收窄为「问题/目录不存在」，任务不存在统一 `30012`；A-22 标题默认逐字继承原问题，仅同用户存在同名问题时按 BR-5.6 追加会话标题简称（必要时带序号）、总长 ≤40 rune、不出现「移出」；提示词与 skill 示例同步为 `seg-1.1.0` / `1.1.0`，补 `match-1.0` 三档判定（same ≥0.800、related 0.600~0.799、different <0.600）；4.6 补 `30013` 前端按接口分流文案的说明。表数、接口数、冻结条数均不变。
> **v1.3.5 变更摘要（M1 最小交付收口 D1/D2）**：运行版本示例由 `seg-1.1.0` / skill `1.1.0` 同步为 `seg-1.2.0` / skill `1.2.0`（仅示例，不改规则与阈值）；2.4.7 与 2.7.2 的 `next_retry_at` 口径改为 **NULL 表示无退避等待、任务立即可被领取**，worker 只领取 `status='queued'` 且 `next_retry_at IS NULL` 或 `next_retry_at <= now` 的任务，A-19 人工重试仍置 `now`；A-07 删除会话、A-21 按范围删除数据正式延期并标记未实现，M1 最小交付验收按 **21 个必需接口**执行（见 4.2 与 `docs/13-M1验收范围与接口清单.md`）。表数、已实现接口数、冻结条数均不变。
> **v1.3.6 变更摘要（批次 B 文档收口，2026-12-19）**：把批次 A（D-01、N-D01-1、N-D01-3）已实现的行为写进契约说明，**不改任何接口、字段、错误码、路由与迁移**。① 2.4.6 明确 `question_content` 是拆分时历史快照、不随编辑刷新，标题输入改取片段区间当前首条 user 正文；② 2.7.1/2.7.2 补 `title_refresh` 的终态、重试边界与「永不写 D-05′ 兜底」；③ 4.4.8 重写消息编辑的三条路径、`content_hash` 重算与统计键，并明确编辑不重算摘要/关键词；④ 5.9.1/5.9.2 新增「同题探针」例外：`title_refresh` 允许当前所属问题作为唯一候选、只读 `verdict/score`、不经过 `decideMatch`，M5 仍只约束真实归并；⑤ 5.9.3 摘要规则把「代表回答被覆盖」改为不重算；⑥ A-17/A-18/A-19 补 `stats` 为自由对象及 `title_refresh` 新增键、版本记录口径与重试边界。表数、接口数、冻结条数均不变。

---

## 0. 结论摘要

### 0.1 五个必答结论（I-03 / I-05 / I-06 / I-08 / I-09）

| 编号 | 结论 | 一句话理由 |
| --- | --- | --- |
| **I-03** | **M1 只使用 MySQL 8.0（utf8mb4_0900_ai_ci），不引入 pgvector、不引入独立向量库、不引入 Redis。** 问题检索用 `LIKE` 子串匹配（标题/关键词/会话标题），ngram 全文索引列入 M1.5 迁移脚本但不执行 | 设计文档 10.1「MySQL + pgvector」是选型矛盾（pgvector 为 PostgreSQL 扩展）；PRD 已把 M1 检索砍到会话级 + 问题标题关键词，子串匹配足够，向量能力与 M1 验收项无交集。M1 不引入向量库**完全可行**，代价仅是「语义相似」延后到 M2 |
| **I-05** | 新增 `split_jobs` 表（DB 队列 + 租约），状态机 `queued → running → succeeded / partial / failed / skipped / canceled`，带 `attempt / max_attempts / next_retry_at / lease_expires_at / error_code`；同时 `conversations.split_state` 冗余一份聚合态供列表查询 | 同步接口不能等 LLM；单机部署用 `SELECT ... FOR UPDATE SKIP LOCKED` 轮询即可，不需要 Redis 队列 |
| **I-06** | 拆分输出 `schema_version=1.0` 的 JSON：`segments[]` 以 **seq_no 区间**表达边界（非平台消息 ID），要求**有序、连续、无重叠、覆盖整个窗口**；增量拆分用 `extends_previous_segment` 标志 + 服务端「边界延伸」而非重跑；非法/超时统一降级 **D-05′＝整会话 1 个片段**（不是 D-05） | 平台消息 ID 可缺失（I-08），只有 seq_no 可靠；增量若重跑全量会推翻已确认片段，违背 BR-3.7 |
| **I-08** | `messages` 增加 `seq_no`（会话内单调递增，服务端分配）与 `content_hash`（服务端计算 sha256），去重键统一为 `dedupe_key`：有平台 ID 用 `pm:<id>`，无平台 ID 用 `h:<hash>:<同内容序号>`；唯一键 `(conversation_id, dedupe_key)` + `(conversation_id, seq_no)` 双保险；`dom_locator` 为带版本号的 JSON 对象 | 唯一键必须能覆盖「无平台消息 ID」的分支，否则重复同步必然产生重复行（AC-04 直接不过） |
| **I-09** | `POST /conversations/sync` 采用 **`Idempotency-Key` + 请求体哈希**做幂等（24h 内同键同体返回原响应、同键异体报 30010），**批量上限 500 条/次、单条 64KB、请求体 8MB**，返回**逐条 `results[]`**（插入/更新/未变/拒绝），**部分失败不回滚整批**，游标为 `cursor.max_seq_no`；消息被编辑 → `status=updated` 并刷新片段快照，AI 重新生成 → 同 seq 覆盖正文 | PRD BR-3.3/3.4/3.5、AC-25 要求逐条回报与部分成功，架构必须给出可判定的字段而非描述 |

### 0.2 与 PRD 的硬冲突（需 Leader 裁决，详见第 8 章）


1. **PRD 6.3 把「回答不完整」列为问题状态，6.4 又列为片段状态。** 一个 `question` 有多个 `occurrence` 时二者冲突。本文处理：`questions.status` 只保留 `processing / ready / needs_retry` 三值，`answer_status` 归片段，问题侧派生布尔 `has_incomplete_occurrence`。
2. **PRD BR-3.1 第 3 条「同内容指纹且相邻间隔 ≤2 条即判为重复渲染、只保留一条」会误删合法的重复提问**（如"再说一遍""重新回答"）。本文处理：仅在同一采集批次内、且两条 `content_hash` 相同、`seq_no` 相邻时才合并；跨批次一律视为新增。
3. **PRD BR-2.1 要求扩展上报「内容指纹」，但又要求服务端可校验。** 本文处理：`content_hash` 与 `dedupe_key` **一律由服务端权威计算**，扩展上报值忽略（可留作调试字段）。
4. **PRD BR-1.2 授权记录「与会话数据同生命周期」但又「删除全部数据后授权保持」。** 本文处理：授权状态**只存在扩展 `chrome.storage.local`**，后端不建授权表、不感知授权；后端只认 Token。
5. **PRD BR-9.5「每页 50 条滚动加载」与无限滚动语义冲突。** 本文处理：问题列表用**游标分页**（`last_discussed_at` + `id` 复合游标，`page_size` 默认 50），语义上等价于"每页 50"，但避免翻页漂移。
6. **PRD 5.1 BR-5.1 标题「8~30 汉字 / 含英文 ≤40 字符」与 AC-11 兜底「截断至 30 字」口径不一**（30 汉字 vs 30 字符）。本文处理：统一按 **rune 计数**；**自动标题 4~40 rune 且汉字 ≥4**（兜底截断 30 rune），**人工标题 1~40 rune 无汉字要求**——两者是不同规则，不得合并（R-09）。PRD v0.3.1 已按此改写 BR-5.1/BR-7.1。
7. **PRD 6.2「部分成功：可对失败片段重试」在 M1 无片段级重试入口。** 本文处理：`partial` 只用于"部分片段已生成、其余降级为单片段"的中间态，**不开放片段级重试**；用户可对整会话点「重新拆分」（`POST /questions/{id}/resplit` 实际作用于会话）。
8. **PRD AC-13 要求「每问题目录数 ≤2」，但 BR-6.3 又要求「至少 1 个目录」。** 两者可同时满足，但需要 `primary_category_id` 明确"主目录"用于列表展示与排序——PRD 未定义。本文补 `primary_category_id`（取 `question_categories` 中 `sort_order` 最小的一条，1 为主）。
9. **PRD BR-11.6「源问题为人工值则不归并（降 related）」与 `06` 9.2-4「人工改过标题/分类的问题仍可被归并，但保留其人工值」口径不同。** 本文按 **PRD 更严格的口径**实现（源问题人工值不被并入，只建 related；人工值问题作为归并目标时保留其标题/目录）。Leader 已确认**保持 PRD BR-11.6 原文**（PRD v0.3.1 未改该条），实现与测试统一按本文 5.9.1；`06` 9.2-4 的措辞以 PRD 为准。
10. **PRD BR-12「列表 ≤60 字符、详情 ≤200 rune」与本文 A-08 的返回口径。** 本文处理：**服务端返回完整 `summary`（≤200 rune），列表 60 字符由前端单行省略实现**；后端不再二次截断，避免出现"详情只有 60 字"的字段歧义。

### 0.3 增量结论（R-05 / R-01 / R-02 / R-03 / R-17 / R-18）

| 编号 | 结论 | 落点 |
| --- | --- | --- |
| **R-05 归并** | M1 落地为「**跨会话、跨平台同题**、片段级归并」（R-17 后不再限同平台）：**只改 `question_occurrences.question_id`**，绝不动 `conversation_id`、`start_seq_no/end_seq_no`、`messages`；候选 Top10（关键词召回，无向量）、`same` 且 `score ≥ 0.800` 才归并、`related` 只写 `question_relations`、`different` 新建；每次动作写 `question_merge_logs`；撤销走 `POST /questions/{id}/occurrences/{oid}/detach` | 2.4.6 / 2.4.12 / 5.9 / A-22 |
| **R-01 定位** | M1 只做聊天室级跳转（`conversation.url`），但**定位所需字段全部落库**：`messages.platform_message_id`、`dom_locator{schema_version,adapter_version,message_index,text_hash}`、`occurrences.start/end/answer_message_id`；M1 **不实现**定位算法 | 2.13 |
| **R-02 摘要** | `questions.summary` 已有列（VARCHAR(500)），M1 起由 enrich 阶段生成并在列表/详情返回；校验 ≤200 rune、不臆造、不搬原文 | 2.4.5 / 5.4 / A-08 / A-09 |
| **R-03 标签** | `tags` / `question_tags` **M1 不建表**，登记 M2；`questions.keywords` 仅作检索属性，不升级为标签体系 | 2.3 |
| **R-17 平台无关** | 匹配、候选召回、判定**都不以平台为过滤条件**；`questions` 刻意**不加 `platform_id`**（天然跨平台聚合），平台只存于 `conversations`，片段经会话关联平台；平台字典预置 `deepseek/doubao/kimi`，同步白名单同三值 | 2.4.2 / 2.4.5 / 5.9 / 4.4.2 / A-09 |
| **R-18 撤销·拆分·重关联** | 撤销 = A-22 移出（A-23 指回原问题即撤销）；拆分 = 同一问题片段逐条移出、每条生成新问题（M1 无批量拆分 UI）；重新关联 = **A-23** 把片段并入另一已存在问题；M1 仍不做两个问题整体合并 | A-22 / A-23 / 2.4.12 / 2.11 |


---

## 1. 整体架构评审

### 1.1 总体判断

设计文档 10.2 的图在**分层意图上正确**（端 → 扩展 → 后端 → 服务 → 数据），但存在三类问题：**缺 6 个必要环节、多 3 个 M1 不需要的环节、2 处连线位置错误**。M1 的实际调用链必须补上「异步任务队列」这一环，否则 AI 调用会串在用户请求里（违反 D-04）。

评审结论：**架构方向通过，图需重画；不改变三层结构（handler → service → repository），但必须增加 `job` 这一横向能力，并把 AI 编排移出请求链路。**

### 1.2 对 10.2 图逐节点评审

| # | 图中元素 | 判定 | 说明 / 修正 |
| --- | --- | --- | --- |
| 1 | DeepSeek / 豆包 / Kimi 三平台并列 | **多余（M1）** | M1 只保留 DeepSeek 一条分支；另两条标灰为 M2。图中三平台并列会误导扩展适配器工作量 |
| 2 | 浏览器扩展 → Content Script / Background 两盒 | **缺失连线语义** | 必须标注：**只有 Background 出网**，Content Script 不得直接 `fetch` 后端。这是 Token 不被页面脚本读取的边界 |
| 3 | 扩展未画 IndexedDB / 待同步队列 | **缺失** | 设计文档 3.2 有 IndexedDB，图中没有。离线补传与失败重试都依赖它，M1 必建 |
| 4 | 扩展 → Go API 单箭头 | **缺失鉴权环节** | 需显式画出 `Bearer Token 校验 + CORS 白名单` 中间件；这是 I-04 的落地位置 |
| 5 | Gin 后端 → 采集 / 索引 / 检索 三服务并列 | **位置错误** | 「采集服务」并不在 AI 链上，它与「索引服务」是**先后关系**而非并列；「检索服务」M1 不依赖 AI，却被画成共享 AI 编排器 |
| 6 | AI 编排器 / Skill 管理器 / 模型适配层 串在服务之后 | **位置错误（最关键）** | 实际应为 `索引服务 → 落库 → 入队 → （异步）worker → AI 编排器`。图中是同步串行，会让 `/sync` 阻塞数十秒，直接违反 D-04 与 AC-15 |
| 7 | 无任务队列 / worker | **缺失（P0）** | 必须补 `split_jobs` + worker 一盒，位于「索引服务」与「AI 编排器」之间 |
| 8 | 「模型适配层」与「LLM API / Embedding」两盒 | **重复** | 合并为「ModelProvider（Chat）」，M1 不含 Embedding |
| 9 | Redis | **多余（M1）** | M1 单机单用户，队列用 DB、无热点缓存需求。引入 Redis 只增加部署与故障面 |
| 10 | 向量索引 | **多余（M1）** | 见 I-03 |
| 11 | 数据存储层 → Web 管理端（画在 MySQL 之下） | **位置错误** | Web 端是**同源静态资源 + HTTP 调 API**，不直连数据库。应画在 `Go API` 一侧 |
| 12 | 无「打开原会话」回流路径 | **缺失** | `Web → 浏览器新标签 → DeepSeek 会话 URL` 是 M1 唯一跳转能力（D-08），图上应有一条虚箭头 |
| 13 | 无 request_id / 日志 / 健康检查 | **缺失** | 单机部署也需要 `GET /health` 与 `request_id` 贯穿，否则排障只能看终端 |

### 1.3 M1 四条实际调用链

**链 A：采集（同步，≤3s）**

```
Content Script 读取已渲染 DOM
  → DeepSeekAdapter 规范化（role/content/seq/platform_message_id/dom_locator/content_format）
  → 本地按 dedupe 预去重 + 落 IndexedDB 待传队列
  → chrome.runtime.sendMessage → Background
  → POST /api/v1/conversations/sync（Bearer + Idempotency-Key）
  → handler 绑定/校验 → service/sync：单事务 upsert 会话 + 批量 upsert 消息（服务端分配 seq_no、算 content_hash）
  → 事务内 enqueue split_job（from_seq_no = 本次首条新增 seq）
  → 返回 {batch:{inserted,updated,unchanged,rejected}, cursor, split_job}
  → 扩展清空对应队列项，Popup 显示"新增 N / 已存在 M"
```

**链 B：AI 处理（异步，不占请求；`split → match/merge → enrich`）**

```
worker（1s tick，FOR UPDATE SKIP LOCKED 取 1~5 条）
  → 置 running + lease 120s
  → ① 读取 [from_seq_no, to_seq_no] 消息（窗口 ≤40 条 / ≤12k 字符，带 2 条重叠）
  → ② split：skills/conversation-segmentation + prompt → provider.Chat
       → 解析 JSON → schema.Validate（V1~V12）→ 得到 segments[]（seq 边界）
  → ③ match/merge：对每个"新建片段"（非 extends_previous）
       → 关键词召回候选 Top10（同用户、跨平台，**不做平台过滤**，R-17；LIKE，无向量）
       → skills/duplicate-detection → same/related/different + score
       → same 且 score ≥ 0.800 且目标非人工值 → 归并（只改 occurrence.question_id）
       → related → 写 question_relations；different → 新建问题
       → 召回或判定失败/超时 → **该片段独立成问题**（不阻断，不误并）
  → ④ enrich：skills/question-classification → 标题 + 摘要 + 关键词 + 分类
  → 返回 PipelineResult（纯数据，不碰 DB）
  → service/question 事务写入：questions / question_occurrences / question_categories
       / question_merge_logs / question_relations
  → 更新 job 状态、conversations.split_state、questions.status
  → 失败：attempt++，next_retry_at 退避（2s/8s/30s），超 3 次置 failed + 降级单片段（D-05′）
```

**降级边界（必须实现，否则归并会阻断闭环）**：

| 失败点 | 降级 | 用户可见 |
| --- | --- | --- |
| 候选召回失败（DB 超时） | 跳过归并，全部按 `different` 新建问题 | 无（多出问题，可手工改分类） |
| `duplicate-detection` 超时/返回非法 JSON | 该片段视为 `different`，独立成问题 | 无 |
| `score` 在 `[0.6, 0.8)` 灰区 | 判为 `related`，只建关联，不合并 | 详情页"相关问题"（M1 不展示，只落库） |
| 归并目标已被删除（并发） | 跳过归并，独立成问题，记日志 | 无 |
| 归并事务冲突 | job 重试；仍失败则该片段独立成问题 | 无 |


**链 C：浏览（读，≤1s 首屏）**

```
Web 首次访问 → 输入访问令牌（存 localStorage）→ GET /api/v1/categories（树）
  → GET /api/v1/questions?category_id=&include_children=1&page_size=50
  → GET /api/v1/questions/{id}（含 occurrences[]、answer_preview 快照）
  → 渲染 markdown（react-markdown + remark-gfm + rehype-highlight），首屏 600 字符折叠
```

**链 D：修正（写，人工值优先）**

```
PATCH /api/v1/questions/{id} {title} → title_source=manual（此后任何自动流程不覆盖）
PATCH /api/v1/questions/{id} {category_ids[]} → category_source=manual, ≤2
DELETE /api/v1/questions/{id} → 事务删 question_categories + question_occurrences + questions；不动 messages
POST /api/v1/questions/{id}/resplit → 清空该会话派生索引并 enqueue job_type=resplit（保留人工值问题）
POST /api/v1/questions/{id}/occurrences/{oid}/detach → 片段改挂到一个新问题（继承标题/摘要/目录）+ 写 question_merge_logs(action=detach)；不动 messages、不改 seq 区间
POST /api/v1/questions/{id}/occurrences/{oid}/relink {target_question_id} → 片段改挂到另一已存在问题（撤销移出或人工并入）+ 写 question_merge_logs(action=relink)；目标标题/摘要/目录不动
```


### 1.4 分层与边界规则（并行开发的护栏）

| 规则 | 内容 | 违反后果 |
| --- | --- | --- |
| L1 | `handler` 只做参数绑定、校验、调 service、包裹响应；**不写 SQL、不调 AI** | 接口契约变更会渗进业务层 |
| L2 | `service` 编排事务与状态机；**不直接 import `gorm`**，只经 repository 接口 | 事务边界散落，删除级联口径失控 |
| L3 | `repository` 只负责单表/单聚合 SQL，一方法一事务；跨表级联由 service 开事务调用多个 repository | AC-19/AC-26 的"删除范围"无法保证 |
| L4 | `internal/ai/**` **不得 import `repository` / `service` / `model`**，只用自己定义的 DTO；DB 写入永远在 `service/question` | AI 工程师与后端工程师互相阻塞 |
| L5 | `extension` 只有 Background 出网；Content Script 不持有 Token、不调后端 | Token 泄露给页面 |
| L6 | `web` 只调 `/api/v1`，不拼接后端内部路径、不直连 DB | 部署方式被写死 |
| L7 | 平台差异只允许出现在 `extension/src/adapters/**` 与 `internal/model/platform*.go` 的常量中；service 层不得出现 `if platform == "deepseek"` | M2 加平台要改业务代码 |

### 1.5 运行时拓扑与部署（M1）

```
单机：
  acl-server（Go，:8080，默认绑定 127.0.0.1）
    ├─ 静态托管 web 构建产物（/）        ← 同源，免 CORS
    ├─ /api/v1/**（Bearer 鉴权）
    ├─ 内嵌 worker（goroutine，与 API 同进程，可用 flag 关闭）
    └─ MySQL 8.0（:3306，同机或局域网）
  浏览器：Chrome/Edge，加载 extension 未打包目录
```

约束：默认 `bind: 127.0.0.1`，不对局域网开放；如需远程访问，必须显式配置并配合反向代理 TLS（风险 RK-07）。

### 1.6 设计文档 13 章接口的处置

| 设计文档接口 | M1 处置 | 说明 |
| --- | --- | --- |
| `POST /conversations/sync` | **保留并细化** | 见 4.4 |
| `GET /conversations`、`GET /conversations/:id` | 保留 | 增加筛选与分页 |
| `GET /messages/search` | **延后 M1.5** | PRD U-02 临时默认 A |
| `GET /questions`、`GET /questions/:id` | 保留并细化 | 增加目录/关键词/状态筛选 |
| `POST /questions/search` | **延后 M2** | M1 用 `GET /questions?q=` 替代，见 4.5 |
| `POST /questions/merge`、`/split` | **延后 M2** | PRD U-03 / BR-7.4 |
| `GET /questions/:id/relations` | **延后 M2（但 M1 写数据）** | `question_relations` 在 M1 由归并判定写入 `related`，接口 M1 不开放 |
| `GET/POST /categories`、`PUT/DELETE /categories/:id` | 保留 | `PUT` 改 `PATCH`（部分更新语义）；`DELETE` 改为**父目录级联子目录**，无 `unlink` 模式（R-15） |
| `POST /search` | **延后 M2** | 与 `questions/search` 合并为语义检索 |
| — | **新增** | `/health`、`/health/ready`、`/conversations/:id/messages`、`DELETE /conversations/:id`、`PATCH/DELETE /questions/:id`、`POST /questions/:id/resplit`、`POST /questions/:id/occurrences/:occurrence_id/detach`、`POST /questions/:id/occurrences/:occurrence_id/relink`、`/jobs`、`/jobs/:id`、`/jobs/:id/retry`、`/overview`、`DELETE /data` |

> 设计文档 4.5「合并重复问题」在 M1 的落点是**自动归并（无 UI）+ 移出讨论（有 UI）**，不是人工整体合并；人工合并仍属 M2（PRD U-03）。


---

## 2. 数据库设计

### 2.1 选型结论（I-03）

| 选项 | 结论 | 理由 |
| --- | --- | --- |
| MySQL 8.0 + ngram 全文索引 | **M1 采用**（不启用 `ngram`，仅预留迁移） | 与设计文档 10.1 主库一致；窗口函数、CTE、`JSON` 类型、`SKIP LOCKED` 都可用，足够支撑 M1 |
| PostgreSQL + pgvector | **否决（M1）** | 设计文档 10.1 的写法本身就是矛盾（pgvector 是 PG 扩展，MySQL 没有）。M1 无任何验收项依赖向量检索（AC-01~AC-28 均不涉及语义相似），迁 pg 只增加成本 |
| MySQL + 独立向量库（Milvus/Qdrant） | **否决（M1）** | 同上，且多一个进程要部署 |
| Redis | **否决（M1）** | 队列用 DB 表 + 租约已够；单用户无缓存热点。M2 若出现轮询压力再评估 |

**M1 不引入向量库是否可行：可行。** 依据：
- PRD 1.4 明确「Embedding 语义检索 → M2」，AC 中无一条依赖向量。
- 检索需求被 PRD 收敛为：问题列表按「标题 + 关键词」`LIKE` 过滤（BR-9.3）、原始记录按「会话标题/平台/时间」筛选（BR-9.4）。两者都是**子串/等值查询**，`LIKE '%kw%'` 在 1000 问题量级下 P95 < 50ms（AC-28 要求 ≤2s，余量充足）。
- 中文不需要分词即可做子串匹配，因此 **M1 连 ngram 都不需要**。`ngram` 只在"消息正文全文检索"（M1.5）与"M2 语义召回的关键词通道"中才有价值。

**ngram 落地方式**：写入 `migrations/9001_m15_fulltext.up.sql`，**M1 不执行**。内容：

```sql
ALTER TABLE messages ADD FULLTEXT INDEX ft_msg_content (content) WITH PARSER ngram;
ALTER TABLE questions ADD FULLTEXT INDEX ft_q_title (title, keywords) WITH PARSER ngram;
-- my.cnf: ngram_token_size=2
```

### 2.2 通用约定（所有表适用）

| 项 | 约定 | 说明 |
| --- | --- | --- |
| 字符集/排序 | `utf8mb4` / `utf8mb4_0900_ai_ci` | 大小写不敏感、支持 emoji；技术名词（Gin/GORM）不区分大小写更符合检索直觉 |
| 引擎 | `InnoDB`，`ROW_FORMAT=DYNAMIC` | 需要事务与大字段 |
| 主键 | `id BIGINT UNSIGNED AUTO_INCREMENT` | 不用 UUID 做主键（索引膨胀）；对外暴露 ID 不做混淆（单用户本地部署，无枚举风险） |
| 时间 | 一律 `DATETIME(3)`，**存 UTC**，API 输出 RFC3339（带 `+08:00` 或 `Z`） | 不用 `TIMESTAMP`（2038 与时区隐式转换问题） |
| 时间语义 | `created_at` = 行插入；`updated_at` = 行最后修改；`xxx_at` = 该事件真实发生时间；`message_time` = 平台上报（不可信，可为 NULL） | 见 2.9 |
| 布尔 | `TINYINT(1) NOT NULL DEFAULT 0` | GORM 映射 `bool` |
| 枚举 | `ENUM(...)`，值用下划线小写 | 不用 `TINYINT` 裸数字，便于直接读库排障 |
| 外键 | **不建物理 `FOREIGN KEY`**，全部逻辑外键（`xxx_id` + 索引），级联由 repository 在单事务内完成 | 理由见 2.10 |
| 软删除 | **M1 不启用**（无 `deleted_at`），删除即物理删除，前置二次确认 | 理由见 2.11 |
| JSON | `JSON` 列 + 应用层 `schema_version` 字段 | 只有 `dom_locator`、`stats` 用 JSON，其余拆列 |
| 命名 | 表名复数下划线；索引 `idx_`；唯一键 `uk_`；全文 `ft_` | 迁移脚本可读 |

### 2.3 表清单（12 张）

| # | 表 | 来源 | M1 是否写入 | 职责 |
| --- | --- | --- | --- | --- |
| 1 | `users` | 设计文档 | 种子 1 行 | 单用户占位，不登录 |
| 2 | `platforms` | 设计文档 | 种子 | 平台字典，预置 `deepseek/doubao/kimi` 三行；M1 适配器只实现 `deepseek` |
| 3 | `conversations` | 设计文档 | 是 | 原始会话（聊天室） |
| 4 | `messages` | 设计文档 | 是 | 原始消息 |
| 5 | `questions` | 设计文档 | 是 | 问题索引 |
| 6 | `question_occurrences` | 设计文档 | 是 | 问题讨论片段（`question_id` 可被归并改写） |
| 7 | `categories` | 设计文档 | 是 | 树形目录 |
| 8 | `question_categories` | 设计文档 | 是 | 问题↔目录多对多 |
| 9 | `question_relations` | 设计文档 | **是（只写 `related`）** | 问题关联；M1 写数据、不开放接口 |
| 10 | `split_jobs` | **本文新增（I-05）** | 是 | 异步任务队列 + 状态机 |
| 11 | `sync_batches` | **本文新增（I-09）** | 是 | 同步幂等记录（Idempotency-Key） |
| 12 | `question_merge_logs` | **v1.2 新增（R-05）** | 是 | 归并/移出审计日志，撤销与排障依据 |

**明确不建的表（登记 M2）**：

| 表 | 原因 | 对应决策 |
| --- | --- | --- |
| `tags`、`question_tags` | M1 不做独立标签体系；`questions.keywords` 仅作检索属性，不承担标签语义 | R-03 / PRD BR-6.10 |
| `question_embeddings` | M1 不引入向量 | I-03 |
| `users` 之外的账号/权限表 | M1 单用户 | I-04 |

> `question_relations` 由 M2 提前到 M1 **写入**（只写 `related`），但**不开放接口**——归并判定需要记录"相关但不同"，否则 M2 无法回溯。这是 v1.2 与 v1.0 的差异之一。


### 2.4 逐表字段定义

> 记号：`N`=NOT NULL，`Y`=允许 NULL；「校验」列给出业务限制（在 service 层执行，DB 只兜底长度）。

#### 2.4.1 users

| 字段 | 类型 | 空 | 默认 | 说明 / 校验 |
| --- | --- | --- | --- | --- |
| `id` | BIGINT UNSIGNED | N | AUTO | PK；M1 固定 `1` |
| `username` | VARCHAR(64) | N | `'local'` | 登录用户名；M1 不登录，仅占位 |
| `email` | VARCHAR(190) | Y | NULL | 预留 |
| `password_hash` | VARCHAR(255) | Y | NULL | **M1 留空**；设计文档有此列但 I-04 决定不做登录 |
| `display_name` | VARCHAR(64) | Y | NULL | 预留 |
| `created_at` | DATETIME(3) | N | CURRENT_TIMESTAMP(3) | |
| `updated_at` | DATETIME(3) | N | CURRENT_TIMESTAMP(3) ON UPDATE | |

索引：`PRIMARY(id)`、`uk_users_username(username)`。
种子：`(1,'local',NULL,NULL,'本地用户',UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))`。

#### 2.4.2 platforms

| 字段 | 类型 | 空 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | SMALLINT UNSIGNED | N | AUTO | PK |
| `code` | VARCHAR(32) | N | — | `deepseek` / `doubao` / `kimi`；扩展与 API 用此值 |
| `name` | VARCHAR(64) | N | — | 展示名 |
| `home_url` | VARCHAR(255) | Y | NULL | 平台主页 |
| `chat_url_pattern` | VARCHAR(255) | Y | NULL | 会话 URL 正则，M1 用于校验 `url` 合法性（可选） |
| `enabled` | TINYINT(1) | N | 1 | **表示 M1 适配器已实现**，不是同步校验开关：M1 只有 deepseek=1；`doubao/kimi` 行保留但为 0，同步白名单仍接受三者（R-17） |
| `sort_order` | INT | N | 0 | |
| `created_at` / `updated_at` | DATETIME(3) | N | CURRENT_TIMESTAMP(3) | |

索引：`PRIMARY(id)`、`uk_platforms_code(code)`。
种子：`deepseek`(enabled=1)、`doubao`(0)、`kimi`(0)。

> **R-17 口径**：平台字典固定三行，用于数据契约与跨平台归并验收；M1 内实际只能采集 DeepSeek，扩展只会传 `deepseek`。`enabled=0` **不导致同步拒绝**（4.4.2 的白名单只看 `code`）。

#### 2.4.3 conversations

| 字段 | 类型 | 空 | 默认 | 说明 / 校验 |
| --- | --- | --- | --- | --- |
| `id` | BIGINT UNSIGNED | N | AUTO | PK |
| `user_id` | BIGINT UNSIGNED | N | — | 逻辑外键 → users.id |
| `platform_id` | SMALLINT UNSIGNED | N | — | 逻辑外键 → platforms.id |
| `platform_conversation_id` | VARCHAR(191) | N | — | 平台会话 ID；取不到时用 `url` 的 sha1 前 40 位，**: 必填** |
| `title` | VARCHAR(255) | N | `''` | 会话标题；空则 API 返回「未命名会话」 |
| `url` | VARCHAR(1024) | N | `''` | 原会话地址（D-08 唯一跳转依据） |
| `message_count` | INT UNSIGNED | N | 0 | 冗余计数，同步时增量维护 |
| `max_seq_no` | INT | N | -1 | 已分配的最大 seq_no；**-1 表示尚无消息**，下一条为 0 |
| `last_message_at` | DATETIME(3) | Y | NULL | `max(message_time)`，全为 NULL 时取 `max(collected_at)` |
| `sync_state` | ENUM('pending','syncing','synced','partial','failed') | N | 'pending' | 见 6.1 状态机 |
| `sync_error_code` | VARCHAR(32) | Y | NULL | 如 `30011` |
| `sync_error_message` | VARCHAR(500) | Y | NULL | 给人看，不含堆栈 |
| `last_synced_at` | DATETIME(3) | Y | NULL | 最近一次成功同步完成时间 |
| `split_state` | ENUM('none','queued','running','done','failed') | N | 'none' | 聚合态，供列表/顶栏统计；真相在 split_jobs |
| `last_split_at` | DATETIME(3) | Y | NULL | |
| `is_platform_deleted` | TINYINT(1) | N | 0 | 原平台会话疑似删除（BR-3.6） |
| `created_at` / `updated_at` | DATETIME(3) | N | CURRENT_TIMESTAMP(3) | |

索引：
- `PRIMARY(id)`
- `uk_conv_platform(user_id, platform_id, platform_conversation_id)`
- `idx_conv_recent(user_id, last_message_at DESC, id DESC)` — 原始记录页排序
- `idx_conv_split(user_id, split_state, updated_at)` — 顶栏「处理中 N」
- `idx_conv_sync(user_id, sync_state)`

#### 2.4.4 messages

| 字段 | 类型 | 空 | 默认 | 说明 / 校验 |
| --- | --- | --- | --- | --- |
| `id` | BIGINT UNSIGNED | N | AUTO | PK |
| `conversation_id` | BIGINT UNSIGNED | N | — | 逻辑外键 |
| `user_id` | BIGINT UNSIGNED | N | — | 冗余，便于隔离过滤（写时由 service 填） |
| `seq_no` | INT UNSIGNED | N | — | **会话内从 0 递增，服务端分配**（I-08） |
| `platform_message_id` | VARCHAR(191) | Y | NULL | 平台消息 ID，允许缺失 |
| `dedupe_key` | VARCHAR(255) | N | — | **去重键，服务端计算**，见 2.8.2；255 用于容纳 `pm:` + 191 字符平台 ID（D-07） |
| `parent_message_id` | BIGINT UNSIGNED | Y | NULL | 逻辑外键 → messages.id（平台有父子关系时） |
| `role` | ENUM('user','assistant','system') | N | — | |
| `content` | MEDIUMTEXT | N | — | 原文，**不改写**；上限 16MB（单条 API 限 64KB） |
| `content_format` | ENUM('text','markdown') | N | 'markdown' | BR-2.4 保真依据 |
| `content_hash` | CHAR(64) | N | — | sha256 hex（小写），服务端计算 |
| `char_count` | INT UNSIGNED | N | 0 | rune 数，用于分块与预览折叠 |
| `message_time` | DATETIME(3) | Y | NULL | 平台时间，**不可信**，仅展示 |
| `collected_at` | DATETIME(3) | N | — | 扩展读到该消息的时间 |
| `dom_locator` | JSON | Y | NULL | 见 2.8.3 |
| `is_incomplete` | TINYINT(1) | N | 0 | 采集时回答仍在生成（BR-4.5） |
| `edited_at` | DATETIME(3) | Y | NULL | 正文被覆盖的时间（BR-3.4） |
| `created_at` / `updated_at` | DATETIME(3) | N | CURRENT_TIMESTAMP(3) | |

索引：
- `PRIMARY(id)`
- `uk_msg_dedupe(conversation_id, dedupe_key)` ← **去重主键**
- `uk_msg_seq(conversation_id, seq_no)` ← **顺序与并发双保险**（并发插入撞键即重试，报 30011）
- `idx_msg_hash(conversation_id, content_hash)` — 编辑检测、重复渲染合并
- `idx_msg_role(conversation_id, role, seq_no)` — 片段边界校验、首尾 user/assistant 查找

#### 2.4.5 questions

| 字段 | 类型 | 空 | 默认 | 说明 / 校验 |
| --- | --- | --- | --- | --- |
| `id` | BIGINT UNSIGNED | N | AUTO | PK |
| `user_id` | BIGINT UNSIGNED | N | — | |
| `title` | VARCHAR(120) | N | — | 4~40 rune；不得为空/纯数字 |
| `title_norm` | VARCHAR(120) | N | — | `LOWER(TRIM(title))`，用于自动查重（BR-5.6） |
| `title_source` | ENUM('ai','fallback','manual') | N | 'ai' | `manual` 后永不覆盖（BR-5.8） |
| `summary` | VARCHAR(500) | Y | NULL | **M1 生成并展示**（R-02）：一句到三句的客观概述，≤200 rune；不臆造、不搬运超长原文；列表返回全文、前端按 60 字符单行省略 |
| `keywords` | VARCHAR(255) | N | `''` | 空格分隔小写词，3~8 个，用于检索 |
| `status` | ENUM('processing','ready','needs_retry') | N | 'processing' | 见 2.12；「回答不完整」**不在此列** |
| `occurrence_count` | SMALLINT UNSIGNED | N | 0 | 冗余 |
| `first_discussed_at` | DATETIME(3) | Y | NULL | `min(occurrence.start 对应 message_time/collected_at)` |
| `last_discussed_at` | DATETIME(3) | Y | NULL | `max(...)`；列表默认排序键 |
| `primary_category_id` | BIGINT UNSIGNED | Y | NULL | 主目录：`question_categories` 中 `sort_order` 最小（1 为主）的那条，列表展示用 |
| `category_source` | ENUM('none','auto','manual') | N | 'none' | `manual` 后跳过自动分类（BR-6.7） |
| `has_incomplete_occurrence` | TINYINT(1) | N | 0 | 派生缓存，供列表徽标 |
| `created_at` / `updated_at` | DATETIME(3) | N | CURRENT_TIMESTAMP(3) | |

索引：
- `PRIMARY(id)`
- `idx_q_list(user_id, last_discussed_at DESC, id DESC)` — 列表默认排序（游标分页）
- `idx_q_status(user_id, status)` — 顶栏「待重试 N」
- `idx_q_title_norm(user_id, title_norm)` — 自动查重
- `idx_q_primary_cat(user_id, primary_category_id, last_discussed_at DESC)` — 按目录取列表

**刻意删除的列**：设计文档的 `embedding_id`。M2 用独立表 `question_embeddings(question_id, model, dim, vec JSON, updated_at)`，避免主表因向量维度变化而迁移。

**平台无关（R-17）——本表刻意不加 `platform_id`**：Question 是**跨会话、跨平台**的同题聚合，本身不带平台字段；平台信息只存于 `conversations.platform_id`，`question_occurrences` 通过 `conversation_id` 关联到平台。因此：

- 匹配、候选召回、判定**都不按平台过滤**（5.9）；
- 同一问题下的片段可以来自不同平台，讨论记录按片段逐条展示并带平台标识（PRD BR-11.8、AC-37）；
- 若将来为统计方便要加平台维度，只能加派生视图/聚合查询，**不得**在 `questions` 加 `platform_id`（会把跨平台归并重新锁死）。

**刻意不放在本表的列**：`answer_preview`（I-07）。快照属于片段，见 2.4.6。

#### 2.4.6 question_occurrences

| 字段 | 类型 | 空 | 默认 | 说明 / 校验 |
| --- | --- | --- | --- | --- |
| `id` | BIGINT UNSIGNED | N | AUTO | PK |
| `question_id` | BIGINT UNSIGNED | N | — | 逻辑外键 → questions.id。**M1 起此列为可变列**（归并 / 移出 / 重新关联会改写它），见 2.4.12 |
| `conversation_id` | BIGINT UNSIGNED | N | — | 逻辑外键。**归并绝不修改此列**（06 9.4 硬约束） |
| `user_id` | BIGINT UNSIGNED | N | — | 冗余 |
| `start_message_id` | BIGINT UNSIGNED | N | — | 片段首条消息（必须 `role=user`） |
| `end_message_id` | BIGINT UNSIGNED | N | — | 片段末条消息 |
| `answer_message_id` | BIGINT UNSIGNED | Y | NULL | 代表回答（末条完整 assistant）；无则 NULL |
| `start_seq_no` | INT UNSIGNED | N | — | 冗余边界，免 join 排序/查重 |
| `end_seq_no` | INT UNSIGNED | N | — | |
| `question_content` | MEDIUMTEXT | N | — | 片段内**首条 user 消息原文**（预览"原始提问"）。**拆分/重新关联时的历史快照**：消息被编辑后本列**不刷新**，保留拆分当时的内容；标题重算不读本列，改用 `messages` 中区间内当前首条 user 正文（见 4.4.8） |
| `answer_preview` | MEDIUMTEXT | Y | NULL | **预览权威来源**（D-06）：代表回答原文快照，不改写不总结；代表回答被编辑/重新生成后**刷新为新正文** |
| `answer_preview_char_count` | INT UNSIGNED | N | 0 | rune 数；预览刷新时同步重算 |
| `answer_preview_truncated` | TINYINT(1) | N | 0 | 落库时是否已按 600 折叠阈值标记（仅标记，不截断存储）；预览刷新时同步重算 |
| `answer_status` | ENUM('complete','incomplete','missing') | N | 'complete' | BR-4.5；`missing`=无 assistant；代表回答被编辑后按新正文重算 |
| `content_hash` | CHAR(64) | N | — | 片段内所有消息 hash 串接后的 sha256，变更检测用；**消息编辑后重算**（区间内消息 content_hash 按 seq 升序拼接再 sha256，空哈希回退 `sha256(content)`），哈希不变不写库 |
| `source` | ENUM('ai','fallback','manual') | N | 'ai' | `fallback`=D-05′ 整会话降级 |
| `confidence` | DECIMAL(4,3) | Y | NULL | 模型置信度 0.000~1.000 |
| `content_changed_at` | DATETIME(3) | Y | NULL | 片段内消息被编辑/重新生成的时间（BR-6.4 状态「内容已变更」）。也是"待整理/待复核标题"内部统计口径的唯一时间依据，M1 不据此新增界面提示，见 2.4.6 末段 |
| `merged_at` | DATETIME(3) | Y | NULL | **v1.2 新增**：该片段最近一次**被归并进其他问题**的时刻，自动归并与人工重新关联（A-23）都写入；`NULL` = 从未被归并过。用于「已归并」轻标记与 `can_detach` 判定 |
| `merge_score` | DECIMAL(4,3) | Y | NULL | **v1.2 新增**：**自动**归并判定的置信度 0.000~1.000（≥0.800 才自动归并）；人工 `relink` 写入 `NULL`（没有模型分数，不伪造）；移出后保留原值供审计 |
| `created_at` / `updated_at` | DATETIME(3) | N | CURRENT_TIMESTAMP(3) | |

索引：
- `PRIMARY(id)`
- `uk_occ_range(conversation_id, start_seq_no)` — 同会话同起点只允许一个片段（防重复拆分）
- `idx_occ_question(question_id, start_seq_no)` — 详情页按时间排列讨论记录；归并后按新 `question_id` 自然生效
- `idx_occ_conv(conversation_id, end_seq_no)` — 增量拆分找"尾部片段"
- `idx_occ_answer(answer_message_id)`
- `idx_occ_merged(question_id, merged_at)` — v1.2 新增：列表统计"含已归并片段"与详情标记

**`question_id` 可变对约束的影响（必须明确，否则会被误判为设计缺陷）**：

| 约束 | 是否受影响 | 说明 |
| --- | --- | --- |
| `uk_occ_range(conversation_id, start_seq_no)` | **不受影响** | 唯一键不包含 `question_id`；归并/移出只换归属，区间不变，不会撞键 |
| `index` | 普通索引 | 普通索引，`UPDATE question_id` 会自动维护 |
| 片段总数 | 不变 | 归并 = `UPDATE question_id`，**不复制、不删除**片段；移出 / 重新关联 = 同样 `UPDATE` 到新问题 |
| `occurrence_count` | 需重算 | 归并后源问题 -1、目标问题 +1；移出 / 重新关联同样两侧各 ±1；由 service 在同一事务内 `UPDATE questions SET occurrence_count = occurrence_count ± 1` |
| `conversation_id` / `start_seq_no` / `end_seq_no` / `start_message_id` / `end_message_id` | **禁止修改** | 归并、移出与重新关联都不得触碰；`messages` 零变更（AC-33 / AC-38） |

> **平台推导（R-17）**：本表**没有** `platform_id`；片段属于哪个平台，由 `conversation_id → conversations.platform_id` 推出。A-09 的 `occurrences[].platform` 与 A-08 的 `source_platforms` 都按此规则计算，不冗余存平台列。

> **快照与当前正文的分工（v1.3.6）**：`question_content` 与 `answer_preview` 是**快照**，`messages` 是**当前正文**。A-09 详情仍展示快照（保证预览稳定），标题重算则读当前正文（4.4.8）。两者不一致是预期状态，不是数据缺陷；文档不得把 `question_content` 描述成"当前提问"。

> **"待整理"不落列（v1.3.6）**：编辑后同题判定未通过时，问题**不新增 `questions.status` 枚举**、不复用 `needs_retry`、不改 `questions` 行；只用 `split_jobs.stats` 的 `title_refresh_divergent/skipped/failed` 与 `content_changed_at` 表达，供内部统计识别。**M1 不新增界面提示、不新增字段与接口**；如未来需要展示，列入后续 UI 文档小项。


#### 2.4.7 categories

| 字段 | 类型 | 空 | 默认 | 说明 / 校验 |
| --- | --- | --- | --- | --- |
| `id` | BIGINT UNSIGNED | N | AUTO | PK |
| `user_id` | BIGINT UNSIGNED | N | — | |
| `parent_id` | BIGINT UNSIGNED | N | 0 | **0 = 根**（不用 NULL，便于唯一键与递归） |
| `name` | VARCHAR(32) | N | — | 2~12 字符，无标点（BR-6.6） |
| `name_norm` | VARCHAR(32) | N | — | `LOWER(TRIM(name))`，查重用 |
| `path` | VARCHAR(255) | N | `'/'` | 物化路径 `/<id>/<id>/`，子树查询用 `LIKE '/1/5/%'` |
| `level` | TINYINT UNSIGNED | N | 1 | 1~3；`level = parent.level + 1` |
| `sort_order` | INT | N | 0 | 手动排序优先；「未分类」固定 `2147483647` |
| `is_system` | TINYINT(1) | N | 0 | 「未分类」=1，不可删不可移 |
| `sys_key` | VARCHAR(8) GENERATED ALWAYS AS (IF(`is_system`=1,'UNCAT',NULL)) STORED | Y | — | 保证每用户只有一个系统目录 |
| `source` | ENUM('seed','auto','manual') | N | 'manual' | BR-6.5 要求可追溯 |
| `question_count` | INT UNSIGNED | N | 0 | **仅本目录直接关联数**（不含子目录）；含子目录数由 API 求和 |
| `created_at` / `updated_at` | DATETIME(3) | N | CURRENT_TIMESTAMP(3) | |

索引：
- `PRIMARY(id)`
- `uk_cat_name(user_id, parent_id, name_norm)` — 同级不重名
- `uk_cat_system(user_id, sys_key)` — 每用户唯一「未分类」（`sys_key` 为 NULL 的行不受约束）
- `idx_cat_tree(user_id, parent_id, sort_order, id)` — 建树
- `idx_cat_path(user_id, path)` — 子树聚合

**删除语义（R-15，v1.2.2）**：

| 项 | 规则 |
| --- | --- |
| 模式 | **只有级联**：删除自身 + 全部子目录；无 `unlink` 模式（A-16 无 `mode` 参数） |
| 级联范围 SQL | 目标目录 `path` 前缀：`path LIKE CONCAT(?,'%')`（自身也匹配，走 `idx_cat_path`）；不要用 `LIKE '%/{id}/%'`（前导通配失效） |
| 不删什么 | `questions` / `question_occurrences` / `conversations` / `messages` 一律不动 |
| 关联处理 | 删 `question_categories`；问题若还有别的目录，保留并重算 `primary_category_id`（剩余中 `sort_order` 最小，并列取 `category_id` 最小） |
| 无目录者 | 挂「未分类」(`is_system=1`)，`question_categories.source='auto'` |
| 系统目录 | 「未分类」不可删（`30007`）；`sort_order` 固定 `2147483647` |
| 计数 | 事务内重算受影响目录的 `question_count`（含「未分类」） |
| `category_source` | **不变**，不触发 AI 重新分类 |

> 级联深度由 `level ≤ 3` 自然约束，子树最多 2 层；不需要递归 CTE，用 `path` 前缀一次删完。

#### 2.4.8 question_categories

| 字段 | 类型 | 空 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | BIGINT UNSIGNED | N | AUTO | PK |
| `question_id` | BIGINT UNSIGNED | N | — | |
| `category_id` | BIGINT UNSIGNED | N | — | |
| `user_id` | BIGINT UNSIGNED | N | — | 冗余，隔离过滤 |
| `source` | ENUM('auto','manual') | N | 'auto' | |
| `sort_order` | TINYINT UNSIGNED | N | 1 | 1=主目录，2=次目录（≤2，BR-6.2） |
| `created_at` | DATETIME(3) | N | CURRENT_TIMESTAMP(3) | 无 `updated_at`（只增删不改） |

索引：`PRIMARY(id)`、`uk_qc(question_id, category_id)`、`idx_qc_cat(category_id, question_id)`、`idx_qc_user(user_id, category_id)`。

#### 2.4.9 question_relations（M1 只写 `related`，不开放接口）

| 字段 | 类型 | 空 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | BIGINT UNSIGNED | N | AUTO | PK |
| `user_id` | BIGINT UNSIGNED | N | — | |
| `source_question_id` | BIGINT UNSIGNED | N | — | |
| `target_question_id` | BIGINT UNSIGNED | N | — | |
| `relation_type` | ENUM('duplicate','related','prerequisite','follow_up') | N | — | 设计文档 11.2 四类 |
| `confidence` | DECIMAL(4,3) | Y | NULL | |
| `source` | ENUM('auto','manual') | N | 'auto' | |
| `created_at` | DATETIME(3) | N | CURRENT_TIMESTAMP(3) | |

索引：`PRIMARY(id)`、`uk_rel(source_question_id, target_question_id, relation_type)`、`idx_rel_target(target_question_id, relation_type)`。
**约束**：有向边，`source != target`（应用层校验）；M1 **只写 `relation_type='related'`**（由归并判定产生），不写 duplicate/prerequisite/follow_up；`GET /questions/:id/relations` 不开放（R-14）。

#### 2.4.10 split_jobs（新增，I-05）

| 字段 | 类型 | 空 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | BIGINT UNSIGNED | N | AUTO | PK |
| `user_id` | BIGINT UNSIGNED | N | — | |
| `conversation_id` | BIGINT UNSIGNED | N | — | |
| `job_type` | ENUM('split','resplit','title_refresh','classify_refresh') | N | 'split' | M1 实际用 `split` / `resplit` / `title_refresh`（消息编辑触发）；`classify_refresh` 仅预留 |
| `status` | ENUM('queued','running','succeeded','partial','failed','skipped','canceled') | N | 'queued' | 见 2.12 |
| `priority` | TINYINT | N | 5 | 0 最高；`resplit` 用 3 |
| `from_seq_no` | INT UNSIGNED | N | 0 | 待处理区间起（含） |
| `to_seq_no` | INT UNSIGNED | N | 0 | 待处理区间止（含） |
| `attempt` | SMALLINT UNSIGNED | N | 0 | 已尝试次数 |
| `max_attempts` | TINYINT UNSIGNED | N | 3 | |
| `provider` | VARCHAR(32) | Y | NULL | `deepseek` |
| `model` | VARCHAR(64) | Y | NULL | 记录实际模型名（AC 要求可追溯） |
| `prompt_version` | VARCHAR(16) | Y | NULL | 如 `seg-1.2.0` |
| `skill_version` | VARCHAR(16) | Y | NULL | SKILL.md 的 `version:` 字段 |
| `error_code` | VARCHAR(32) | Y | NULL | 4xxxx / 5xxxx |
| `error_message` | VARCHAR(500) | Y | NULL | 不含堆栈，可直接展示 |
| `lease_owner` | VARCHAR(64) | Y | NULL | `hostname:pid:goroutine` |
| `lease_expires_at` | DATETIME(3) | Y | NULL | 租约过期即可被抢占（防僵尸任务） |
| `next_retry_at` | DATETIME(3) | Y | NULL | 退避时间；**NULL 表示无退避等待，任务立即可被领取**（worker 只领取 `status='queued'` 且 `next_retry_at IS NULL` 或 `next_retry_at <= now` 的任务） |
| `started_at` | DATETIME(3) | Y | NULL | |
| `finished_at` | DATETIME(3) | Y | NULL | |
| `duration_ms` | INT UNSIGNED | Y | NULL | |
| `stats` | JSON | Y | NULL | `{"segments":3,"titles_failed":0,"categories_failed":1,"tokens_in":8123,"tokens_out":940,"match_candidates":9,"match_same":1,"match_related":2,"match_different":0,"match_degraded":0}` |
| `created_at` / `updated_at` | DATETIME(3) | N | CURRENT_TIMESTAMP(3) | |

索引：
- `PRIMARY(id)`
- `uk_job_range(conversation_id, job_type, from_seq_no, to_seq_no)` — **同一区间不重复入队**
- `idx_job_queue(status, next_retry_at, priority, id)` — worker 取任务
- `idx_job_conv(conversation_id, created_at DESC)` — 详情页展示最近任务
- `idx_job_lease(status, lease_expires_at)` — 回收僵尸任务

#### 2.4.11 sync_batches（新增，I-09）

| 字段 | 类型 | 空 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | BIGINT UNSIGNED | N | AUTO | PK |
| `user_id` | BIGINT UNSIGNED | N | — | |
| `client_request_id` | VARCHAR(64) | N | — | 取自 `Idempotency-Key` |
| `request_hash` | CHAR(64) | N | — | 请求体规范化 JSON 的 sha256 |
| `conversation_id` | BIGINT UNSIGNED | Y | NULL | 处理成功后回填 |
| `status` | ENUM('processing','completed','failed') | N | 'processing' | |
| `response_code` | INT | N | 0 | 业务码（0=成功） |
| `response_body` | MEDIUMTEXT | Y | NULL | 原样重放用 |
| `received_count` | INT UNSIGNED | N | 0 | |
| `inserted_count` / `updated_count` / `unchanged_count` / `rejected_count` | INT UNSIGNED | N | 0 | |
| `created_at` | DATETIME(3) | N | CURRENT_TIMESTAMP(3) | |
| `expires_at` | DATETIME(3) | N | — | 默认 `created_at + 24h`，过期由清理 SQL 删除 |

索引：`PRIMARY(id)`、`uk_batch(user_id, client_request_id)`、`idx_batch_expire(expires_at)`。

#### 2.4.12 question_merge_logs（v1.2 新增，R-05）

归并与移出的**审计日志**。只追加、不更新、不删除（删问题时随会话清理一并删除除外）。

| 字段 | 类型 | 空 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | BIGINT UNSIGNED | N | AUTO | PK |
| `user_id` | BIGINT UNSIGNED | N | — | 隔离过滤 |
| `occurrence_id` | BIGINT UNSIGNED | N | — | 被移动的片段；一个片段可有多次记录（归并→移出→再归并） |
| `from_question_id` | BIGINT UNSIGNED | N | — | 动作前归属；`action=merge` 时为**源问题**，`action=detach` 时为**被移出的原问题** |
| `to_question_id` | BIGINT UNSIGNED | N | — | 动作后归属；`action=detach` 时为**新建问题 id** |
| `action` | ENUM('merge','detach','relink') | N | — | `merge`=自动归并；`detach`=用户移出；`relink`=用户重新关联（并入其他问题，含撤销移出） |
| `actor` | ENUM('auto','manual') | N | — | `merge` 恒为 `auto`；`detach` / `relink` 恒为 `manual` |
| `score` | DECIMAL(4,3) | Y | NULL | 归并时的判定置信度；`detach` 写原归并分（从未归并则 NULL）；`relink` 为 NULL（人工动作，不伪造归并分） |
| `created_at` | DATETIME(3) | N | CURRENT_TIMESTAMP(3) | 动作发生时刻 |

索引：
- `PRIMARY(id)`
- `idx_merge_occ(occurrence_id, created_at DESC)` — 查某片段被搬过几次（撤销与排障）
- `idx_merge_from(from_question_id, created_at DESC)` — 查源问题被并走了哪些片段
- `idx_merge_to(to_question_id, created_at DESC)` — 查目标问题接收了哪些片段
- `idx_merge_user_time(user_id, created_at DESC)` — 审计/统计（`daily merge count`）

约束与语义：
1. **只追加**：`action` 一旦写入不修改；同一片段的多段历史按 `created_at` 排序即完整链路。
2. `detach` 的 `score` 写**原归并分**（便于分析"低分误并"），若该片段从未归并则 `score=NULL`，此时 `action=detach` 不应出现（`30017` 拦截）。
3. 该表**不参与**业务读路径（列表/详情只看 `question_id`），只用于审计、撤销校验与 M2 的归并质量分析。
4. 删除问题时：只删除 `from_question_id` 与 `to_question_id` **都指向被删问题**的日志；若另一端仍在，保留日志（`occurrence_id` 已随片段删除，保留行用于审计计数，字段不设为外键即可）。
5. `relink` 行固定 `actor='manual'`、`score=NULL`；重复调用命中幂等时**不再写第二条**（AC-38）。


### 2.5 索引与约束汇总

| 表 | 唯一键 | 关键索引 | 约束来源 |
| --- | --- | --- | --- |
| users | `username` | — | I-04 |
| platforms | `code` | — | — |
| conversations | `(user_id, platform_id, platform_conversation_id)` | `recent`、`split`、`sync` | 设计文档 11.2 |
| messages | `(conversation_id, dedupe_key)`、`(conversation_id, seq_no)` | `hash`、`role` | I-08 |
| questions | — | `list`、`status`、`title_norm`、`primary_cat` | BR-5.6 / BR-9.1 |
| question_occurrences | `(conversation_id, start_seq_no)` | `question`、`conv`、`answer`、`merged` | I-06 / BR-4.3 / R-05 |
| categories | `(user_id, parent_id, name_norm)`、`(user_id, sys_key)` | `tree`、`path` | BR-6.6 / BR-6.3 |
| question_categories | `(question_id, category_id)` | `cat`、`user` | BR-6.2 |
| question_relations | `(source, target, type)` | `target` | M2（M1 只写 `related`） |
| split_jobs | `(conversation_id, job_type, from_seq_no, to_seq_no)` | `queue`、`conv`、`lease` | I-05 |
| sync_batches | `(user_id, client_request_id)` | `expire` | I-09 |
| question_merge_logs | —（只追加，无唯一键） | `occ`、`from`、`to`、`user_time` | R-05 |


**与设计文档 11.2 的差异清单**（每条都可核对）：

| 表 | 设计文档 | 本文 | 原因 |
| --- | --- | --- | --- |
| conversations | `platform` 字符串 | `platform_id` + `platforms` 字典 | 避免拼写漂移、便于 M2 加平台 |
| conversations | `sync_status` | `sync_state` + `sync_error_code/message` | 需要错误可展示（BR-10.2） |
| messages | 无 `seq_no`/`content_hash` | 新增两列 + `dedupe_key` | I-08 |
| messages | 无 `content_format`/`char_count` | 新增 | I-07 / BR-2.4 / 分块 |
| questions | `embedding_id` | 删除，M2 独立表 | I-03 |
| questions | 无 `status`/`title_source`/`category_source` | 新增 | I-05 / BR-5.8 / BR-6.7 |
| question_occurrences | `answer_preview` 仅此一处 | 保留为**唯一**预览来源 + `answer_status` | I-07 |
| categories | `parent_id` 可空 | `parent_id=0` 表根 + `path`/`level`/`is_system`/`source` | 子树查询 / BR-6.1 |
| question_categories | 仅 `created_at` | + `source`/`sort_order` | 主目录与人工值 |
| question_occurrences | `question_id` 不可变 | `question_id` 可被归并/移出改写 + `merged_at`/`merge_score` | R-05 |
| — | 无 | `split_jobs`、`sync_batches` | I-05 / I-09 |
| — | 无 | `question_merge_logs` | R-05 |

### 2.6 迁移文件清单

```
backend/migrations/
├── 0001_init.up.sql            # 11 张表 + 全部索引（M1 必执行；不含 merge_logs）
├── 0001_init.down.sql
├── 0002_seed_base.up.sql       # users(1)、platforms(3)、每用户「未分类」
├── 0003_seed_categories.up.sql # U-08 临时默认 A：8~10 个顶层模板（见下）
├── 0004_merge_logs.up.sql      # v1.2：question_merge_logs + occurrences 两个归并列；v1.3 action 含 relink
├── 0004_merge_logs.down.sql
└── 9001_m15_fulltext.up.sql    # M1.5：ngram 全文索引（M1 不执行）
```

**执行顺序**：`0001 → 0002 → 0003 → 0004`，由 `cmd/migrate` 按文件名升序串行执行，记录到 `schema_migrations(version, applied_at, checksum)`。**MySQL DDL 自动提交**，迁移执行器只保证逐支顺序与 checksum，不承诺单支原子回滚。`9001` 前缀为 9，**排在所有 M1 迁移之后**，M1 环境不执行（`migrate --to=0004`）。

**`0004_merge_logs` 内容（M1 必执行；与 `08` §2.6 / §2.12 及 `backend/migrations/0004_merge_logs.up.sql` 一致）**：

```sql
-- up（语义等同 0004_merge_logs.up.sql）
-- MySQL 8 不支持 ADD COLUMN IF NOT EXISTS，实际脚本用 information_schema 先判后建，可重复执行。
ALTER TABLE question_occurrences
  ADD COLUMN merged_at   DATETIME(3) NULL DEFAULT NULL
    COMMENT '最近一次被归并进其他问题的时刻（自动归并或人工 relink），NULL=从未归并' AFTER content_changed_at,
  ADD COLUMN merge_score DECIMAL(4,3) NULL DEFAULT NULL
    COMMENT '自动归并置信度；人工 relink 写 NULL；移出后保留原值供审计' AFTER merged_at,
  ADD INDEX idx_occ_merged (question_id, merged_at);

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

-- down（顺序与 up 相反）
DROP TABLE IF EXISTS question_merge_logs;
ALTER TABLE question_occurrences
  DROP INDEX idx_occ_merged,
  DROP COLUMN merge_score,
  DROP COLUMN merged_at;
```

> 本节是契约摘要，**完整 DDL 以 `08` §2.6 / §2.12 为准**；索引 `DESC`、`COMMENT` 与 `ROW_FORMAT=DYNAMIC` 与 08 完全相同，不再保留简化版。

**回滚注意**：`0004.down` 会**丢弃全部归并审计记录**，但不会把已归并的片段还原到原问题（还原需要日志，日志已删）。因此生产/有数据环境回滚前必须先导出 `question_merge_logs`。M1「不启用软删除」的约定同样适用于此表（2.11）。


`0003` 预置顶层目录（U-08 临时默认 A，可在 `configs/config.yaml` 关闭）：

| 名称 | level | 说明 |
| --- | --- | --- |
| 编程开发 | 1 | 下分 Go / 前端 / 数据库等 |
| 数据库 | 1 | |
| AI 与模型 | 1 | |
| 工具与环境 | 1 | |
| 学习与文档 | 1 | |
| 工作与项目 | 1 | |
| 生活与其他 | 1 | |
| 阅读与写作 | 1 | |
| 未分类 | 1 | `is_system=1`，不可删 |

> 共 **9 行**：8 个业务顶层目录 + 1 个系统目录「未分类」；`sort_order` 依次 `0..7`，「未分类」固定 `2147483647`。**归属**：「未分类」由 `0002` 写入，`0003` 只写 8 个业务目录；上表列出它是为了展示合计结果，`0003` 脚本不重复插入。

种子必须**幂等**：`INSERT ... ON DUPLICATE KEY UPDATE id=id`，且按 `uk_cat_name(user_id,parent_id,name_norm)` 去重。

### 2.7 I-05 job 状态模型

#### 2.7.1 状态迁移

```
           enqueue                 lease 获取
  (无) ──────────────> queued ──────────────> running
                          ^                      │
                          │                      ├─ 全部片段成功 ──> succeeded
                          │                      ├─ 部分成功/部分降级 ─> partial
                          │                      ├─ 无新消息 ───────> skipped
                          │                      └─ 失败且 attempt<max
                          └──── next_retry_at 退避 ─┘  → queued
                                                 │
                                                 ├─ 失败且 attempt>=max ─> failed（仅 split/resplit 写 D-05′ 降级片段；title_refresh 永不写）
                                                 └─ 用户取消/删除会话 ──> canceled
```

| 状态 | 进入条件 | 允许的下一状态 | 可重试 |
| --- | --- | --- | --- |
| `queued` | 同步事务内入队，或退避到期 | running / canceled | — |
| `running` | worker 用 `SKIP LOCKED` 取到并写租约 | succeeded / partial / failed / queued（退避）/ skipped / canceled | — |
| `succeeded` | 所有片段 + 标题 + 分类全部落库 | — | 否 |
| `partial` | 片段已落库，但标题或分类部分失败（已用兜底值） | — | 是（重新拆分） |
| `failed` | 校验/模型连续失败超 `max_attempts` | queued（人工重试） | 是 |
| `skipped` | `from_seq_no > to_seq_no`（无新增消息）；`title_refresh` 另有无更新口径（见下表） | — | 否 |
| `canceled` | 会话被删除 / 用户取消 | — | 否 |

**`title_refresh` 的终态口径（v1.3.6，只约束该 `job_type`，不改上面 `split`/`resplit` 的语义）：**

| 结果 | 终态 | 说明 |
| --- | --- | --- |
| 至少刷新了 1 个问题的标题（`title_refresh_updated > 0`） | `succeeded` | 部分片段因人工标题或分歧被跳过，不影响整体成功 |
| 无任何更新：同题判定分歧、AI 生成失败/空标题/非法标题、Match 不可用、候选全部为人工标题 | `skipped` | 保留旧标题；计入 `skipped`（生成侧失败另计 `failed`），不写 D-05′ 兜底片段 |
| 数据库/事务等技术异常 | 先按 2.7.2 退避重试，超过 `max_attempts` 后 `failed` | 唯一可被 A-19 重试的终态；`skipped` 不可重试 |

`title_refresh` **永不写 D-05′ 降级片段**：租约过期、`max_attempts` 用尽、写库失败都不触发 `WriteFallback`。它不是拆分任务，降级片段只属于 `split`/`resplit`。

#### 2.7.2 关键规则

| 规则 | 内容 |
| --- | --- |
| 租约 | `lease_expires_at = now + 120s`；worker 每 30s 续租；过期且 `status=running` 的任务被 `idx_job_lease` 扫出，`attempt++` 后回到 `queued`（防进程崩溃留下僵尸任务） |
| 退避 | 失败后按 `attempt` 退避：`1 → +2s`、`2 → +8s`；**仅当 `max_attempts > 3` 时** `3 → +30s`。`attempt` 达到 `max_attempts`（默认 3）时该次失败直接 `failed`，不再安排退避；`max_attempts=3` 时第 3 次失败即终态 |
| 超时 | 单 job 120s（PRD 6.2），单次模型调用 60s，`context.WithTimeout` 传递 |
| 熔断 | 连续 3 个 job 失败 → worker 全局暂停 5min（PRD 7 章「模型持续失败」），期间新任务留在 `queued` |
| 并发 | 单机 worker 并发 2（`queue.concurrency`），`resplit` 优先级高于 `split` |
| 幂等 | `uk_job_range` 保证同会话同区间只有一个 job。**`title_refresh` 复用**：同一片段区间已有 `queued`/`running` 的标题任务时，新的编辑**不新增行、不重置进度**，由该任务下次执行时读取最新正文；任务进入终态后再次编辑，复用同一行重置为 `queued`（`attempt=0`、清 `error_*`/`next_retry_at`/`lease_*`/`stats`），与下条 `resplit` 规则同构。**重复 `POST /resplit` 分两种**：① 会话已有 `queued` 或 `running` 的 job → 直接返回该 job，`idempotent=true`，不新建、不重置；② 仅有终态 job（`succeeded|partial|failed|skipped|canceled`）→ 复用同一 `split_jobs` 行，重置为 `queued`（`attempt=0`、清 `error_*`、`next_retry_at=NULL`（无退避等待，立即可领取；`NULL` 与 `now` 在领取条件上等价）、`lease_*=NULL`），`idempotent=false`，不新增行。与 A-12 步骤 2 一致。worker 领取规则：`status='queued'` 且（`next_retry_at IS NULL` 或 `next_retry_at <= now`） |
| 降级 | **仅 `split`/`resplit`**：`failed` 时 service 在**同一事务**内写入 1 个 `source='fallback'` 的片段 + `questions.status='needs_retry'`，保证 AC-12「零误拆、原始数据完整」。**`title_refresh` 例外：任何终态都不写降级片段、不改问题状态**（见 2.7.1 末表） |
| 聚合 | job 状态变更后同步更新 `conversations.split_state`：有 queued/running → `queued`/`running`；全 succeeded → `done`；有 failed → `failed` |

### 2.8 I-08：seq_no、content_hash、dedupe_key、dom_locator

#### 2.8.1 seq_no 分配

| 场景 | 规则 |
| --- | --- |
| 首次同步 | 服务端按 `client_index` 升序，从 `conversations.max_seq_no + 1` 起连续分配（首条为 0） |
| 增量同步 | 客户端可传 `base_seq_no`；服务端校验 `base_seq_no == max_seq_no`，从 `base+1` 续分配。不一致则**忽略 base**，按 dedupe_key 匹配——已存在的不改 seq，新消息接在 `max_seq_no` 之后 |
| 编辑 | `dedupe_key` 命中 → **保留原 seq_no**，只更新 `content/content_hash/char_count/edited_at` |
| 重新生成 | 同位置 assistant 消息 `platform_message_id` 或 `dedupe_key` 命中 → 覆盖正文，seq 不变 |
| 并发 | 两个标签页同时同步：`uk_msg_seq` 撞键 → 事务回滚该批 → 重读 `max_seq_no` 重试一次 → 仍失败返回 `30011`，扩展退避重传 |

**seq_no 连续性**：只保证「同一会话内严格递增、无重复」；**不保证无空洞**（删除消息或部分失败会留下空洞）。所有片段边界逻辑只依赖"顺序"，不依赖"连续"，因此允许空洞。

#### 2.8.2 content_hash 与 dedupe_key

```
normalize(s):
  1. Unicode NFKC
  2. 换行统一为 \n
  3. 去掉首尾空白
  4. 行尾空白去除
  5. 连续 3 个以上空行压缩为 2 个
  6. 不做大小写转换（代码大小写有意义）
content_hash = lower(hex(sha256(utf8(normalize(s)))))   # 64 字符

dedupe_key:
  若有 platform_message_id:  "pm:" + platform_message_id          # 长度 ≤ 191 已够（平台 ID 通常 <64）
  若无:                      "h:" + content_hash + ":" + ordinal
     ordinal = 本批次中「与当前消息 content_hash 相同」的第几条（从 0 起）
```

**为什么需要 ordinal**：用户可能连发两条完全相同的"继续"。只按 hash 会误合并成一条。加入同批内序号后，同一批第 1 条 `h:xxx:0`、第 2 条 `h:xxx:1`，既有幂等性又能区分。

**跨批次的一致性问题**：第二批再传同样的两条时，ordinal 重新从 0 计数，得到相同的 `h:xxx:0`/`h:xxx:1` → 正确命中已有行（幂等）。若第二批只传了 1 条（增量），会得到 `h:xxx:0`，命中原第 1 条 —— 这是**可接受**的近似（内容相同，无信息损失），已在风险 R-02 中登记。

#### 2.8.3 dom_locator JSON 结构

```json
{
  "schema_version": 1,
  "platform": "deepseek",
  "adapter_version": "ds-1.0.3",
  "message_index": 12,
  "platform_message_id": "8f3a...",
  "css_path": "div.chat-list > div:nth-child(13)",
  "testid": "message-assistant",
  "text_hash": "9c1f...",
  "scroll_container": "div[data-testid=chat-scroll]",
  "collected_at": "2026-12-09T10:12:31.000Z"
}
```

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `schema_version` | int | 是 | 固定 1；结构变更时 +1 |
| `platform` | string | 是 | 与 `platforms.code` 一致 |
| `adapter_version` | string | 是 | 适配器版本，DOM 改版后可判定"旧定位失效" |
| `message_index` | int | 是 | 页面内第几条（0 起，按 DOM 顺序） |
| `platform_message_id` | string? | 否 | 平台 ID（若有） |
| `css_path` | string? | 否 | 相对路径，**仅供 M1.5 定位参考**，不作为契约 |
| `testid` | string? | 否 | `data-testid` 等稳定属性 |
| `text_hash` | string | 是 | 该条文本前缀 200 字的 sha1，定位时校验"找到的是不是同一条" |
| `scroll_container` | string? | 否 | 需滚动的容器选择器 |
| `collected_at` | string | 是 | RFC3339 |

**M1 只用 `message_index` + `text_hash` 做"能否定位"的可行性判断，不实现定位**（D-08）。结构预留字段不保证 M1.5 仍适用，变更走 `schema_version`。

### 2.9 时间字段语义

| 字段 | 语义 | 可信度 | 谁写入 |
| --- | --- | --- | --- |
| `messages.message_time` | 平台展示的消息时间 | 低（可能缺失/时区错/重新生成后被改写） | 扩展 |
| `messages.collected_at` | 扩展读到该消息的时刻 | 高 | 扩展 |
| `messages.created_at` | 该行入库时刻 | 高 | DB |
| `messages.updated_at` | 该行最后变更时刻 | 高 | DB |
| `messages.edited_at` | 正文被覆盖的时刻（仅编辑/重生成时） | 高 | service |
| `questions.first/last_discussed_at` | 该问题所有片段中，首/末条消息的 `COALESCE(message_time, collected_at)` | 中 | service 重算 |
| `conversations.last_message_at` | 同上，会话级 | 中 | service 重算 |
| `split_jobs.*_at` | 任务生命周期时刻 | 高 | worker |

**排序一律用 `COALESCE(message_time, collected_at)`，不用 `message_time` 单列**（BR-3.2：平台时间可能缺失）。为简化实现，`conversations.last_message_at` 与 `questions.last_discussed_at` 在同步/拆分时**物化**该值，查询直接用它排序。

### 2.10 为什么不用物理外键

| 理由 | 说明 |
| --- | --- |
| 删除口径由业务决定，不由 DB 决定 | BR-7.3「删索引不动消息」与 BR-7.6「删会话级联消息」是两条相反路径；物理 `ON DELETE CASCADE` 只能选一种 |
| 软删除/重建 | 将来若加软删除，物理外键会让"逻辑删除 + 唯一键"更难处理 |
| 迁移成本 | M2 若评估迁 PostgreSQL（向量检索），无外键的 schema 迁移阻力更小 |
| GORM 迁移顺序 | 自动迁移时外键顺序易出错，团队更易踩坑 |

**替代保障**（必须在代码里落实，属契约）：
1. 所有 `xxx_id` 建普通索引（已在 2.5 列出）。
2. 级联删除只在 `service` 层单事务内完成，repository 提供 `DeleteByConversationID` / `DeleteByQuestionID` 等明确方法。
3. 每次写 `question_occurrences` 前校验 `start/end_message_id` 属于同一 `conversation_id`（一条 SQL `COUNT(*)`）。
4. `question_categories.category_id` 必须属于同一 `user_id`（写入前校验）。

若团队坚持物理外键，建议只加这 6 条（可作为 T-10 的备选方案）：
`messages.conversation_id → conversations.id`、`question_occurrences.question_id → questions.id`、`question_occurrences.conversation_id → conversations.id`、`question_categories.question_id → questions.id`、`question_categories.category_id → categories.id`、`split_jobs.conversation_id → conversations.id`，全部 `ON DELETE CASCADE`。**但这样就必须放弃 BR-7.3 的"删问题不删消息"以外的手工控制**，故本文不采用。

### 2.11 软删除策略

**结论：M1 全部硬删除，不设 `deleted_at`。**

| 对象 | 删除方式 | 级联范围 | 依据 |
| --- | --- | --- | --- |
| 问题索引 | 硬删除 | `question_categories` + `question_occurrences` + `questions`；**不动** `messages`/`conversations` | BR-7.3、AC-19 |
| 会话 | 硬删除 | `question_occurrences`（该会话）+ `question_categories`（受影响问题）+ 仅由该会话构成的问题 + `messages` + `conversations` | BR-7.6、AC-26 |
| 目录 | 硬删除（级联） | 删除自身及**全部子目录** → 删 `question_categories` → 重算 `primary_category_id` → 无关联者挂「未分类」→ 更新计数；**不删** `questions`/`question_occurrences`/`conversations`/`messages` | R-15、AC-20 |
| 平台/全部数据 | 硬删除 | 按范围重复"删会话" | BR-1.5、AC-26 |
| 消息 | 不单独删 | 随会话删除 | 设计文档 11.4 第 7 条 |
| 归并日志 | **部分保留** | 仅当 `from_question_id` 与 `to_question_id` 都指向被删问题时才删；另一端仍在则保留（审计） | 2.4.12 第 4 条 |
| 拆分任务 | 硬删除 | 随会话删除；不得留下指向已删会话的任务 | 2.4.10 |
| 同步幂等记录 | **TTL 清理** | 不随会话删除，保留至 `expires_at`（24h）；防止删除后旧批次重放重新创建数据。`response_body` 只含 id/seq/计数，不含消息正文 | 2.4.11 |
| 片段重新关联 | **只改归属** | `question_occurrences.question_id` 改为目标问题；源/目标问题计数与 `last_discussed_at` 重算；**不改** `messages` / `conversations` / seq 区间，**不改**目标标题/摘要/目录；源问题为空只删空壳问题，不删消息与会话 | R-18、A-23 |

**为什么不做软删除**：
1. PRD U-09 临时默认「不要回收站」，软删除没有恢复入口就是纯负担。
2. 软删除会污染所有唯一键（`(conversation_id, dedupe_key)` 等必须把 `deleted_at` 纳入），并使"删除后重新采集同一会话"无法自然重建设。
3. 安全性由"二次确认 + 原始数据不删"兜底（AC-19/AC-26 只要求可确认与范围准确，不要求可恢复）。

**将来若加软删除**，唯一键必须改为 `DATETIME(3) NOT NULL DEFAULT '1970-01-01 00:00:00.000'` 哨兵值参与唯一索引（MySQL 无部分索引），此变更需一次全表迁移，故**现在就要在冻结清单里确认"不加"**（T-11）。

### 2.12 状态枚举汇总（后端 → PRD 6.x 映射）

| PRD 状态 | DB 落点 | 值 | 备注 |
| --- | --- | --- | --- |
| 未同步 / 同步中 / 已同步 / 部分成功 / 同步失败 | `conversations.sync_state` | `pending/syncing/synced/partial/failed` | PRD 6.1 |
| 排队中 / 处理中 / 成功 / 部分成功 / 失败 / 跳过 | `split_jobs.status` | `queued/running/succeeded/partial/failed/skipped`（+`canceled`） | PRD 6.2 |
| 处理中 / 已完成 / 待重试 | `questions.status` | `processing/ready/needs_retry` | PRD 6.3，**去掉"回答不完整"** |
| 回答不完整 | `question_occurrences.answer_status` | `incomplete` | PRD 6.4；问题侧派生出 `has_incomplete_occurrence` |
| 内容已变更 | `question_occurrences.content_changed_at IS NOT NULL` | — | PRD 6.4；不单设枚举，避免状态爆炸 |
| 人工标题 / 人工分类 | `title_source='manual'` / `category_source='manual'` | — | PRD 6.3 附加标记 |
| 原会话可能已删除 | `conversations.is_platform_deleted=1` | — | PRD 6.3 附加标记 |
| 已归并 / 含已归并片段 | `question_occurrences.merged_at IS NOT NULL` + 派生 `merged_occurrence_count` | — | R-05；不是状态，是片段属性 |
| 已移出 | `question_merge_logs` 最新一条 `action='detach'` | — | 供审计；UI 不展示"已移出"标签 |

**API 对外统一用 `display_status`**（字符串），避免前端直接依赖 DB 枚举：

| `display_status` | 计算规则 | UI |
| --- | --- | --- |
| `processing` | `status='processing'` | 灰条"处理中" |
| `needs_retry` | `status='needs_retry'` | "待重试" + 重新拆分 |
| `incomplete` | `status='ready' AND has_incomplete_occurrence=1` | "回答不完整"标签 |
| `ready` | 其余 | 正常 |

**归并相关的派生字段（列表/详情都返回，均非状态机）**：

| 字段 | 计算 | 用途 |
| --- | --- | --- |
| `merged_occurrence_count` | `COUNT(occurrences WHERE merged_at IS NOT NULL)` | 列表"含已归并片段"轻标记（PRD 6.3） |
| `occurrences[].merged_at` | 直接取列 | 讨论记录"已归并"轻标记 |
| `occurrences[].can_detach` | `merged_at IS NOT NULL AND question.occurrence_count > 1` | 是否显示「移出该问题」；唯一片段不可移出（否则会产生空壳问题） |

### 2.13 M1.5 消息定位数据契约（M1 必须落库，但不实现定位）

R-01：M1 只做**聊天室级**跳转，但定位所需字段必须完整落库，否则 M1.5 要重新采集全部历史数据。

#### 2.13.1 M1 必须落库的字段与可空性

| 表.字段 | 类型 | M1 可空 | 填充规则 | 缺失后果 |
| --- | --- | --- | --- | --- |
| `conversations.url` | VARCHAR(1024) | 否（空串可） | 取当前标签页 `location.href`，去掉 `?` 后的临时参数（保留会话 path） | 聊天室级跳转失效（AC-16 直接不过） |
| `conversations.platform_conversation_id` | VARCHAR(191) | 否 | 平台 ID；取不到时用 `sha1(url + title)` 前 40 位 | 无法识别同一会话（重复建会话） |
| `messages.platform_message_id` | VARCHAR(191) | **是** | 页面 `data-message-id` / 平台接口字段；取不到则 NULL，靠 `dedupe_key` 兜底 | M1.5 定位精度下降，回退到 `message_index` |
| `messages.dom_locator.schema_version` | int | **否** | 恒 `1` | 无法做结构演进判断 |
| `messages.dom_locator.adapter_version` | string | **否** | 适配器版本（如 `ds-1.0.3`） | 页面改版后无法判定"旧定位失效" |
| `messages.dom_locator.message_index` | int | **否** | 该消息在当前渲染列表中的 0 起序号（含被虚拟滚动回收的按 seq_no 推断） | 无平台 ID 时无法定位 |
| `messages.dom_locator.text_hash` | string | **否** | `sha1(normalize(content)[:200])` | 定位后无法校验"找到的是不是同一条" |
| `messages.dom_locator.platform_message_id` | string? | 是 | 与 `messages.platform_message_id` 同值 | 冗余，缺失无影响 |
| `messages.dom_locator.css_path` | string? | 是 | 相对选择器，仅供 M1.5 参考 | 无影响（不作契约） |
| `messages.dom_locator.testid` | string? | 是 | `data-testid` 等稳定属性 | 无影响 |
| `messages.dom_locator.collected_at` | string | 否 | RFC3339 | 无影响 |
| `question_occurrences.start_message_id` | BIGINT | 否 | 片段首条消息内部 ID | 无法定位片段起点 |
| `question_occurrences.end_message_id` | BIGINT | 否 | 片段末条消息内部 ID | 无法定位片段终点 |
| `question_occurrences.answer_message_id` | BIGINT | **是** | 末条完整 assistant 的内部 ID；无 assistant 时 NULL | 只能定位到片段起点，不能直达回答 |

**验收口径（AC-35，按 R-11 统一）**：

| 字段 | 指标性质 | 阈值 | 接口层是否必填 | 说明 |
| --- | --- | --- | --- | --- |
| `messages.platform_message_id` | **采集质量指标** | 留存率 **≥90%** | **否（允许为空）** | 平台可能不提供稳定 ID；缺失时靠 `dedupe_key` 与 `message_index` 兜底。M1.5 定位精度下降但不失败 |
| `dom_locator` 的 4 个必填子字段（`schema_version` / `adapter_version` / `message_index` / `text_hash`） | **结构完整性指标** | **100% 有值且可解析** | 整列可选，但**写库时必须补齐这 4 个字段** | 扩展侧必采；缺失则视为采集缺陷（不是接口拒绝） |
| `dom_locator` 其余字段（`css_path` / `testid` / `scroll_container`） | 参考信息 | 不设阈值 | 否 | 不作契约、不参与验收 |
| `occurrences.start/end_message_id` | 结构完整性 | 100% 非空 | 是 | 片段落库时必有 |
| `occurrences.answer_message_id` | 参考信息 | 不设阈值 | 否 | 无 assistant 时为 NULL |

> 关键区分：`platform_message_id ≥90%` **不能**写成接口必填校验（否则 AC-01/AC-03 的真实会话会因缺 ID 被拒绝）；`dom_locator` 的 4 个必填子字段也不在接口层强校验（非法时整列忽略，2.8.3），但**采集侧必须补齐**，由 AC-35 抽样检查。

#### 2.13.2 跳转目标结构（API 返回给前端/M1.5 扩展）

```json
{
  "jump_target": {
    "schema_version": 1,
    "conversation_url": "https://chat.deepseek.com/a/chat/s/a1b2c3d4",
    "conversation_id": 7,
    "platform": "deepseek",
    "occurrence_id": 31,
    "answer_message_id": 905,
    "answer_platform_message_id": "m-1001",
    "locator": {
      "adapter_version": "ds-1.0.3",
      "message_index": 12,
      "text_hash": "9c1f...",
      "css_path": "div.chat-list > div:nth-child(13)",
      "testid": "message-assistant"
    },
    "fallback_chain": ["platform_message_id", "message_index", "text_hash", "conversation_only"]
  }
}
```

| 字段 | 说明 |
| --- | --- |
| `conversation_url` | 唯一必达项；M1 只用它 |
| `answer_message_id` / `answer_platform_message_id` | M1.5 定位锚点；两者都为空时降级到片段起点 |
| `locator` | 定位辅助数据；`adapter_version` 与服务端当前适配器版本不一致时 M1.5 直接跳过 DOM 定位 |
| `fallback_chain` | **回退链**（有序）：① 平台原生消息链接/ID → ② `message_index` 滚动定位 → ③ `text_hash` 文本匹配 → ④ 仅打开会话。前一级失败才用下一级，全失败时至少停在会话（设计文档 12.1） |

M1 的 API **不返回** `jump_target`（避免前端误用），只返回 `occurrence.conversation_url` 与 `occurrence.answer_message_id`（后者可为 null）。M1.5 上线时新增 `GET /questions/{id}/jump-target`，结构如上，不改现有字段。

#### 2.13.3 M1 明确不做的事

1. 不实现滚动定位、不高亮、不校验目标消息是否仍存在（D-08 / 06 决策 R-01）。
2. 不在前端解析 `dom_locator`、不把 `css_path` 当契约。
3. 不因定位失败而影响预览打开（跳转与预览是两条独立路径）。
4. 不在 M1 采集"更早未渲染消息"来补齐 `platform_message_id`（BR-2.2 第 5 条）。


---

## 3. 模块划分与目录结构

### 3.1 总览

```
D:\code\AIConversationLens\
├── docs\                       # 各角色交付文档（只读他人文件）
├── backend\                    # Go 1.22 + Gin + GORM
├── extension\                  # TypeScript + MV3 + Vite
├── web\                        # React 18 + Vite + TS
├── skills\                     # AI Skill（SKILL.md，AI 工程师）
└── scripts\                    # 本地开发脚本（dev-up.ps1、seed.ps1）
```

**所有权**（与 Leader 基线一致，本文不改）：

| 目录 | 责任人 |
| --- | --- |
| `extension/**` | 浏览器扩展工程师 |
| `backend/**`（除 `internal/ai/**`） | Go 后端工程师 |
| `backend/internal/ai/**`、`skills/**` | AI 工程师 |
| `web/**` | 前端工程师 |
| `backend/migrations/**`、本文档 | 系统架构师（变更需 Leader 确认） |

### 3.2 backend（M1 必建）

```
backend/
├── cmd/
│   ├── server/main.go                 # 启动：config → db → migrate(可选) → router → worker
│   └── migrate/main.go                # 只跑迁移，便于 CI/本地初始化
├── internal/
│   ├── config/
│   │   ├── config.go                  # 结构体 + 加载（yaml + env 覆盖）
│   │   └── validate.go                # 启动期必填项校验（db.dsn、auth.token、ai.api_key）
│   ├── api/
│   │   ├── router/router.go           # 路由注册、分组、中间件顺序
│   │   ├── middleware/
│   │   │   ├── auth.go                # Bearer 校验（constant-time 比较 sha256）
│   │   │   ├── cors.go                # 白名单：chrome-extension://*、http://127.0.0.1:5173
│   │   │   ├── requestid.go           # 生成 X-Request-Id，注入 ctx 与响应头
│   │   │   ├── recover.go             # panic → 500 + 日志（不泄露堆栈给客户端）
│   │   │   ├── logger.go              # 访问日志（method/path/status/ms/request_id）
│   │   │   └── bodylimit.go           # 8MB 限制
│   │   ├── handler/
│   │   │   ├── health.go              # GET /health、/health/ready
│   │   │   ├── sync.go                # POST /conversations/sync
│   │   │   ├── conversation.go        # 列表/详情/消息/删除
│   │   │   ├── question.go            # 列表/详情/改/删/重新拆分/移出/重新关联
│   │   │   ├── category.go            # 树/建/改/删
│   │   │   ├── job.go                 # 任务查询与重试
│   │   │   ├── overview.go            # 顶栏计数
│   │   │   └── data.go                # DELETE /data（范围删除）
│   │   ├── dto/                       # 请求/响应结构体（bind + validate tag）
│   │   │   ├── common.go              # PageQuery、CursorQuery、TimeRange
│   │   │   ├── sync.go
│   │   │   ├── conversation.go
│   │   │   ├── question.go
│   │   │   ├── category.go
│   │   │   ├── job.go
│   │   │   └── overview.go
│   │   └── response/
│   │       ├── envelope.go            # OK(data) / OKPage(...) / Fail(code, msg)
│   │       └── errors.go              # 错误码常量 + HTTP 映射表
│   ├── service/
│   │   ├── sync/service.go            # 幂等、seq 分配、upsert、入队
│   │   ├── sync/idempotency.go        # Idempotency-Key 读写与重放
│   │   ├── conversation/service.go    # 列表/详情/消息/删除级联
│   │   ├── question/service.go        # 列表/详情/改标题/改分类/删（含 summary 返回）
│   │   ├── question/assemble.go       # PipelineResult → 表行（纯函数，可单测）
│   │   ├── question/merge.go          # 归并应用（只改 occurrence.question_id）+ 日志
│   │   ├── question/detach.go         # A-22 移出讨论：新建问题 + 继承 + 日志
│   │   ├── question/relink.go         # A-23 重新关联：移入目标问题 + 计数/日志（含撤销移出）
│   │   ├── question/resplit.go        # 重新拆分（保留人工值）
│   │   ├── category/service.go        # 树构建、层级校验、自动建目录配额
│   │   ├── category/tree.go           # path/level 维护、子树聚合
│   │   ├── job/service.go             # 入队、查询、人工重试
│   │   ├── job/worker.go              # tick + SKIP LOCKED + 租约 + 熔断
│   │   ├── job/lease.go               # 续租与僵尸回收
│   │   ├── search/service.go          # 关键词检索（M1 替代方案）
│   │   └── overview/service.go        # 计数聚合
│   ├── repository/
│   │   ├── conversation/repo.go
│   │   ├── message/repo.go            # BatchUpsertWithSeq、ListByRange、ListPage
│   │   ├── question/repo.go
│   │   ├── occurrence/repo.go         # 锁并改归属（MoveToQuestion）、按问题/区间查询
│   │   ├── category/repo.go
│   │   ├── job/repo.go                # ClaimNext、RenewLease、RequeueExpired
│   │   ├── merge/repo.go              # 日志写入（merge/detach/relink）/ 按片段查历史 / 改 question_id
│   │   └── syncbatch/repo.go
│   ├── model/                         # GORM 实体 + 枚举常量（唯一允许依赖 gorm 的层）
│   │   ├── user.go / platform.go / conversation.go / message.go
│   │   ├── question.go / occurrence.go / category.go / relation.go
│   │   ├── job.go / syncbatch.go / mergelog.go
│   │   └── enums.go
│   ├── ai/                            # ★ AI 工程师负责，不得 import 上述 repository/service
│   │   ├── contract.go                # Pipeline / Splitter / Matcher / Titler / Classifier 接口与 DTO
│   │   ├── orchestrator/
│   │   │   ├── pipeline.go            # split → match/merge 决策 → enrich 串行编排
│   │   │   ├── chunk.go               # 分块窗口（40 条 / 12k 字 / 2 条重叠）
│   │   │   ├── retry.go               # 3 次重试 + 退避 + 修复提示
│   │   │   └── fallback.go            # D-05′ 整会话单片段 + 归并降级
│   │   ├── matcher/
│   │   │   ├── recall.go              # 关键词召回 Top10（标题分词 + 关键词重叠 + LIKE）
│   │   │   ├── judge.go               # same/related/different 判定与阈值 0.800/0.600
│   │   │   └── normalize.go           # 问题文本归一化（去标点/疑问词/空白）
│   │   ├── provider/
│   │   │   ├── provider.go            # ModelProvider 接口（Chat 为主，Embedding 留空实现）
│   │   │   ├── openai_compat.go       # OpenAI 兼容协议（DeepSeek 走这个）
│   │   │   └── mock.go                # 单测与离线联调
│   │   ├── skill/
│   │   │   ├── loader.go              # 从 skills/ 目录读 SKILL.md（embed 或运行时读）
│   │   │   └── registry.go            # name → Skill{Version, Body, Schema}
│   │   ├── prompt/
│   │   │   ├── segmentation.go        # 组装拆分 prompt（含消息编号与边界约束）
│   │   │   ├── title.go
│   │   │   └── classify.go
│   │   └── schema/
│   │       ├── split.go               # SplitOutput + Validate（12 条）
│   │       ├── title.go               # TitleOutput + Validate
│   │       ├── classify.go            # ClassifyOutput + Validate
│   │       └── repair.go              # 非法 JSON 的修复提示拼接
│   ├── pkg/
│   │   ├── textnorm/normalize.go       # NFKC、空白、换行规范化（content_hash 前置）
│   │   ├── hashx/sha.go                # sha256/sha1 helper
│   │   ├── jsonx/decode.go             # 容错 JSON 解析（去代码块包裹、取首个 {...}）
│   │   ├── pagination/cursor.go        # 游标编解码（base64 of last_discussed_at|id）
│   │   └── apperr/error.go             # 业务错误类型（Code/Message/HTTPStatus）
│   └── server/
│       ├── server.go                   # http.Server + graceful shutdown
│       └── static.go                   # 托管 web/dist（同源部署）
├── migrations/                         # 见 2.6
├── configs/
│   ├── config.example.yaml
│   └── config.yaml                     # .gitignore；含 token 与 api_key
├── go.mod
└── README.md
```

**M1 必建 vs 预留**：

| 路径 | M1 | 说明 |
| --- | --- | --- |
| `cmd/server`、`cmd/migrate` | 必建 | |
| `internal/api/**`、`service/**`、`repository/**`、`model/**` | 必建 | 含 v1.2 的 `question/merge.go`、`question/detach.go`、`repository/merge`；v1.3 增 `question/relink.go`（A-23）与 `occurrence/repo.go::MoveToQuestion` |
| `internal/ai/orchestrator`、`matcher`、`provider`、`skill`、`prompt`、`schema` | 必建 | v1.2 新增 `matcher/`（A-07）；`provider.Embedding` 返回 `ErrNotImplemented` |
| `internal/pkg/*` | 必建 | |
| `internal/ai/embedding/` | **预留（M2）** | 不建目录，避免空壳 |
| `internal/agent/`、`internal/mcp/` | **预留（M3+）** | |
| `internal/service/search/semantic.go` | **预留（M2）** | |

### 3.3 extension（M1 必建）

```
extension/
├── manifest.json                       # MV3；permissions: storage, activeTab, scripting, alarms
│                                       # host_permissions: https://chat.deepseek.com/*
├── vite.config.ts
├── tsconfig.json
├── package.json
└── src/
    ├── background/
    │   ├── index.ts                    # service worker 入口、消息路由
    │   ├── api.ts                      # 唯一出网点：fetch + Bearer + Idempotency-Key
    │   ├── queue.ts                    # 待同步队列（读 IndexedDB，重试）
    │   └── alarms.ts                   # chrome.alarms 定时补传（MV3 SW 会被回收）
    ├── content/
    │   ├── index.ts                    # 注入入口、按开关决定是否激活
    │   ├── collector.ts                # 触发展开/读取当前已渲染消息
    │   ├── overlay.ts                  # Shadow DOM 浮层：采集按钮 / 结果条 / 隐私提示
    │   └── observers.ts                # MutationObserver 感知新消息（自动采集用）
    ├── adapters/
    │   ├── types.ts                    # PlatformAdapter 接口（collect/normalize/canHandle）
    │   └── deepseek/
    │       ├── index.ts                # 适配器实现
    │       ├── selectors.ts            # 版本化选择器表（ds-1.0.x）
    │       ├── collect.ts              # DOM → RawMessage[]
    │       └── normalize.ts            # RawMessage → SyncMessage（role/content/format/locator）
    ├── popup/
    │   ├── popup.html
    │   ├── popup.ts                    # 状态机：未连接/采集中/已暂停/同步失败
    │   └── popup.css
    ├── options/
    │   ├── options.html                # 服务地址、Token、采集开关、删除数据入口
    │   └── options.ts
    ├── onboarding/
    │   ├── onboarding.html             # 首次安装隐私告知（BR-1.3 文案）
    │   └── onboarding.ts
    └── shared/
        ├── types.ts                    # 与后端 DTO 对齐的请求/响应类型（手写镜像）
        ├── messages.ts                 # content ↔ background 消息协议常量
        ├── storage.ts                  # chrome.storage.local 封装（开关/授权/Token）
        └── dedupe.ts                   # 本地预去重（按 platform_message_id / 内容+序号）
```

**M1 必建 vs 预留**：

| 路径 | M1 | 说明 |
| --- | --- | --- |
| `adapters/deepseek/**` | 必建 | 唯一适配器 |
| `adapters/doubao|kimi/**` | **预留（M2）** | 只保留 `types.ts` 接口 |
| `content/inputWatcher.ts`（实时提醒） | **预留（M2）** | 不建文件 |
| `shared/types.ts` | 必建 | 与 `docs/03` 第 4 章逐字段对齐，任何偏差由前端联调暴露 |
| `popup`、`options`、`onboarding` | 必建 | PRD F-01/F-02/AC-21 |

**MV3 关键约束**（必须写进实现，否则必踩）：
1. Service Worker 随时被回收 → **所有队列状态落 IndexedDB**，内存只做缓存。
2. `chrome.alarms` 最小间隔 1 分钟 → 失败重传用 alarm，不用 `setTimeout`。
3. Content Script 运行在页面上下文，**不得持有 Token**；Token 只在 Background / Options。
4. 浮层用 Shadow DOM 隔离样式，避免污染 DeepSeek 页面（BR-2.3）。
5. 采集只读"当前已渲染"节点，**不主动触发无限滚动**（BR-2.2 第 5 条）。

### 3.4 web（M1 必建）

```
web/
├── index.html
├── vite.config.ts                      # dev proxy → http://127.0.0.1:8080
├── tsconfig.json
├── package.json
└── src/
    ├── main.tsx
    ├── App.tsx                          # 路由 + QueryClientProvider + 鉴权守卫
    ├── api/
    │   ├── client.ts                    # fetch 封装：Bearer、错误码 → 文案、401 → 去设置
    │   ├── types.ts                     # 与 docs/03 第 4 章对齐
    │   ├── questions.ts                  # 列表/详情/改/移出/重新关联（A-22/A-23）
    │   ├── categories.ts
    │   ├── conversations.ts
    │   └── overview.ts
    ├── pages/
    │   ├── Workspace/index.tsx          # 三栏主页面（M1 核心）
    │   ├── Conversations/index.tsx      # 原始记录（会话级筛选）
    │   └── Settings/index.tsx           # 令牌、删除数据、隐私说明
    ├── components/
    │   ├── layout/ThreeColumn.tsx       # 栏宽与折叠（1440/1280/1024）
    │   ├── category/CategoryTree.tsx
    │   ├── category/CategoryEditDialog.tsx
    │   ├── question/QuestionList.tsx    # 无限滚动 + 状态徽标
    │   ├── question/QuestionPreview.tsx # 标题/提问/回答/讨论记录/打开原会话
    │   ├── question/MarkdownView.tsx    # react-markdown + remark-gfm + rehype-highlight
    │   ├── question/TitleEditor.tsx
    │   ├── question/CategoryPicker.tsx
    │   ├── question/RelinkDialog.tsx    # A-23：候选同题列表 + 搜索 + 「并入」（R-18）
    │   ├── question/PlatformBadge.tsx   # 平台徽标；数据来自 occurrences[].platform（R-17）
    │   ├── common/UndoToast.tsx         # 移出后 5s 撤销 Toast（前端时间窗，调 A-23 指回原问题）
    │   └── common/{EmptyState,ErrorState,Skeleton,Toast,ConfirmDialog}.tsx
    ├── hooks/
    │   ├── useQuestions.ts              # useInfiniteQuery（游标）
    │   ├── useCategories.ts
    │   ├── useProcessingPoll.ts         # 5s 轮询，仅在 processing>0 时启用
    │   └── useDebouncedValue.ts
    ├── store/ui.ts                      # 选中目录/选中问题/折叠状态（Zustand）
    └── styles/{tokens.css,global.css}
```

技术选型（M1 固定，避免各人自选）：React 18 + TypeScript + Vite + TanStack Query v5 + Zustand + react-router v6 + react-markdown/remark-gfm/rehype-highlight。不引入 UI 组件库（样式由 UI/UX 的 `04` 文档给 token，手写 CSS 变量）。

### 3.5 skills（M1 必建 1 个，预留 4 个）

```
skills/
├── conversation-segmentation/
│   ├── SKILL.md                        # M1 必建：问题拆分规范 + 输出 schema + 示例
│   └── schema.json                     # 与 internal/ai/schema/split.go 同构（便于外部校验）
├── duplicate-detection/
│   ├── SKILL.md                        # M1 必建（v1.2 由 M2 提前）：同题判定 same/related/different
│   └── schema.json                     # 与 internal/ai/schema/match.go 同构
├── question-classification/
│   └── SKILL.md                        # M1 必建：标题 + 摘要 + 分类
├── answer-preview/SKILL.md             # 预留（M2，M1 预览直接取原文快照，不由模型生成）
└── question-relation/SKILL.md          # 预留（M2）
```

**SKILL.md 统一头部**（便于 `skill/registry.go` 解析）：

```yaml
---
name: conversation-segmentation
version: 1.2.0
schema_version: "1.0"
model_hint: deepseek-chat
max_input_messages: 40
---
```

**M1 实际加载的三个 Skill**：`conversation-segmentation`（拆分）、`duplicate-detection`（归并判定）、`question-classification`（标题/摘要/分类）。`answer-preview` **明确不做**（BR-8.2 要求快照为原文，模型改写会违反 AC-16 的"正文一致率 ≥98%"）。

`duplicate-detection/SKILL.md` 的头部额外声明阈值，便于配置化：

```yaml
---
name: duplicate-detection
version: 1.0.0
schema_version: "1.0"
schema_file: schema.json
model_hint: deepseek-chat
max_candidates: 10
merge_threshold: 0.800      # ≥ 才 same
related_threshold: 0.600    # [0.6,0.8) → related
---
```

### 3.6 跨模块 Go 接口契约（避免并行开发互相阻塞）

`internal/ai/contract.go`（AI 工程师提供，后端工程师只调用）：

```go
package ai

type Msg struct {
    SeqNo        int
    Role         string // user | assistant
    Content      string
    ContentHash  string
    IsIncomplete bool
}

type SplitRequest struct {
    ConversationID    int64
    ConversationTitle string
    FromSeqNo         int
    Messages          []Msg // 待拆分窗口（含 2 条重叠上下文）
    TailContext       []Msg // 上一已确认片段尾部，用于判断延伸
    MaxSegments       int   // 默认 40
}

type Segment struct {
    StartSeqNo      int
    EndSeqNo        int
    AnchorUserSeqNo int
    AnswerSeqNo     int // -1 = 无
    ExtendsPrevious bool
    Confidence      float64
    TopicKey        string
    Intent          string
    TitleHint       string
}

// SplitResult 是拆分阶段通过校验后的结果。
// 03 3.6 早期只声明了返回类型名，字段以 backend/internal/ai/contract.go 为准。
type SplitResult struct {
    StartSeqNo int
    EndSeqNo   int
    Segments   []Segment
    Notes      string // 模型说明，仅日志；≤500 rune
    Normalized int    // V9/V10/V11 归一化修正次数
    Degraded   bool
    Meta       Meta
}

// ---- v1.2 归并判定（A-07）----

// MatchCandidate 是"候选问题"的只读视图，由 service 查库后传入（AI 层不查库）。
// R-17：不含 Platform 字段——候选召回与判定都不按平台过滤。
type MatchCandidate struct {
    QuestionID      int64
    Title           string
    TitleSource     string   // ai | fallback | manual（人工值不参与自动归并，见 5.9）
    Keywords        []string
    Summary         string
    CategoryIDs     []int64
    LastDiscussedAt time.Time
}

type MatchRequest struct {
    UserID      int64
    SegmentID   int64    // 片段在本次 job 内的临时标识（未落库时可为 0）
    QuestionText string  // 片段首条 user 消息（截断至 2000 rune）
    AnswerDigest string  // 代表回答前 500 rune，辅助判定
    Candidates  []MatchCandidate // 已按召回分排序，≤10（跨平台，不按平台过滤）
}

type MatchVerdict struct {
    Verdict       string  // same | related | different
    TargetQuestionID int64 // same/related 时给出；different 时为 0
    Score         float64 // 0~1
    Reason        string  // ≤200，仅日志
    Degraded      bool    // true = 召回/判定失败，按 different 处理
}

// Matcher 只做判定，不写库、不改归属。
type Matcher interface {
    Match(ctx context.Context, req MatchRequest) (MatchVerdict, error)
}

// ---- v1.3 重新关联（A-23，纯数据操作，AI 不参与）----

// RelinkRequest 由 handler 校验路径/请求体后组装；service 只认 id 与 user。
type RelinkRequest struct {
    UserID           int64
    FromQuestionID   int64 // 路径 {id}
    OccurrenceID     int64 // 路径 {occurrence_id}
    TargetQuestionID int64 // body.target_question_id
}

type RelinkResult struct {
    OccurrenceID          int64
    FromQuestionID        int64
    ToQuestionID          int64
    AlreadyLinked         bool
    SourceQuestionDeleted bool
    TargetOccurrenceCount int
}

// QuestionRelinker 由 internal/service/question/relink.go 实现。
// 约束：单事务；只改 question_occurrences.question_id 与两侧计数/最近讨论时间；
// 写一条 action=relink 的日志；不修改目标标题/摘要/目录，不修改 messages/conversations/seq 区间。
type QuestionRelinker interface {
    Relink(ctx context.Context, req RelinkRequest) (RelinkResult, error)
}

// ---- v1.2 标题、摘要、分类（A-07 enrich）----

// SegmentView 是已定边界片段的内容视图，由 service 组装。
type SegmentView struct {
    Segment      Segment
    QuestionText string // 片段首条 user 原文
    AnswerText   string // 代表回答原文（可截断）
}

// CategoryNode 是目录树的一个只读节点。
type CategoryNode struct {
    ID       int64
    ParentID int64 // 0 = 根
    Name     string
    Level    int
    Path     string
    IsSystem bool // 「未分类」等系统目录
}

// Budget 约束一次 enrich 可新建目录的配额。
type Budget struct {
    MaxNewCategories int // 单 job 上限（03 5.4：≤3）
    UsedToday        int // 当日已用
}

// NewCategory 是模型建议新建的目录。
type NewCategory struct {
    Name     string
    ParentID int64
    Reason   string
}

type PipelineRequest struct {
    UserID         int64
    ConversationID int64
    Segments       []SegmentView // 已定边界的片段（含首条 user 原文 + 代表回答）
    CategoryTree   []CategoryNode
    Budget         Budget // 最多新建几个目录、当日已用配额
}

type SegmentedQuestion struct {
    Segment       Segment
    Title         string
    Summary       string   // v1.2：≤200 rune
    Keywords      []string
    CategoryIDs   []int64
    NewCategories []NewCategory
    Match         MatchVerdict // v1.2：归并判定结果（由 service 应用于落库）
    TitleFallback bool         // true = 走了兜底标题
    Confidence    float64
}

type PipelineResult struct {
    Segments []SegmentedQuestion
    Degraded bool // true = D-05′ 整会话降级
    Meta     Meta // provider/model/prompt_version/skill_version/tokens
}

// Meta 是可审计的调用元数据，写入 split_jobs 与日志。
type Meta struct {
    Provider       string
    Model          string
    PromptVersion  string
    SkillVersion   string
    MatcherVersion string
    TokensIn       int
    TokensOut      int
    LatencyMS      int64
    CandidateCount int
    Normalized     int
    Degraded       bool
    Stage          string // split | enrich | match
}

type Pipeline interface {
    Split(ctx context.Context, req SplitRequest) (SplitResult, error)
    Match(ctx context.Context, req MatchRequest) (MatchVerdict, error) // 单片段判定
    Enrich(ctx context.Context, req PipelineRequest) (PipelineResult, error)
}
```

| 契约点 | 约定 |
| --- | --- |
| 方向 | `service/job` → `ai.Pipeline`；`ai` 不 import `repository`/`model`/`service` |
| 候选来源 | **召回在 service 侧**（需要 SQL），判定在 AI 侧；`Matcher` 只接收候选列表，不查库——这样 AI 包可单测、不越界 |
| 错误 | AI 层返回 `*apperr.Error`（4xxxx），service 只判断码，不解析 message |
| 降级 | AI 层内部已降级时返回 `Degraded=true` + 单片段，service 不再重试，直接落库为 `needs_retry`；`Match` 失败返回 `Verdict="different", Degraded=true`，**不得阻断落库** |
| 归并执行权 | `Matcher` 只给判定；**改 `question_id` 只能由 `service/question/merge.go` 在事务内做**（AI 层不碰 DB） |
| 平台无关 | `MatchCandidate` / `MatchRequest` **不含平台字段**；召回 SQL 不带 `platform_id` 条件（R-17）。AI 层不知道也不判断平台 |
| 重新关联 | A-23 由 `service/question/relink.go` 执行，**不调用 AI**、不重新判定；目标候选复用 A-08 列表，不由 `Matcher` 产生 |
| 版本 | `Meta` 必须带 `provider/model/prompt_version/skill_version`，写入 `split_jobs` |
| 测试 | AI 层提供 `provider/mock.go`，后端可用固定 fixture 跑通全链路（不依赖真实模型） |

### 3.7 模块依赖图（M1）

```mermaid
graph TD
  CS[Content Script] -->|消息| BG[Background]
  BG -->|POST /sync| H[handler]
  W[Web] -->|GET/PATCH| H
  H --> S[service]
  S --> R[repository]
  S -->|A-22/A-23 改归属| R
  R --> DB[(MySQL 8)]
  S -->|enqueue| J[(split_jobs)]
  WK[worker] -->|claim| J
  WK --> P[ai.Pipeline]
  P --> SK[skills/*.md]
  P --> MP[ModelProvider]
  MP --> LLM[DeepSeek API]
  WK -->|归并判定| M[ai.Matcher]
  WK -->|写问题/片段/分类/归并日志| R
```

**无环核对（v1.3）**：A-23 的依赖方向与 A-22 一致——`handler → service/question/relink.go → repository/{occurrence,merge,question} → DB`；service 不反向依赖 handler，repository 不依赖 service，`internal/ai/**` 不参与重新关联。新增文件**不引入任何反向边**，依赖图仍无环。

---

## 4. API 契约（M1）

### 4.1 通用约定

| 项 | 约定 |
| --- | --- |
| Base URL | `http://127.0.0.1:8080/api/v1` |
| 编码 | 请求 `Content-Type: application/json; charset=utf-8`；响应 `application/json; charset=utf-8` |
| 时间 | 请求/响应均 RFC3339，服务端存 UTC，输出带时区（如 `2026-12-09T10:12:31+08:00`） |
| 鉴权 | 除 `GET /health`、`GET /health/ready` 外，**全部**要求 `Authorization: Bearer <token>` |
| Token | 服务端从 `config.yaml` 的 `auth.extension_token` 读取，启动时算 sha256 存内存；比较用 `subtle.ConstantTimeCompare`。M1 单 token，扩展与 Web 共用 |
| CORS | 允许 `chrome-extension://<id>` 与 `http://127.0.0.1:5173`、`http://localhost:5173`；生产（同源）不需要 CORS |
| 请求 ID | 每个请求生成 `X-Request-Id`（若客户端传则沿用），写入日志与响应体 |
| 幂等 | 仅 `POST /conversations/sync` 要求 `Idempotency-Key`；其余写接口用「资源 ID + 版本」天然幂等 |
| 分页 | 问题/会话/任务用**游标分页**；消息用 `after_seq` 游标；`page_size` 默认 50，最大 100 |
| 长度 | 单请求体 ≤ 8MB（`bodylimit` 中间件），超限 `10006` |
| 版本 | 路径含 `/v1`；破坏性变更升 `/v2`，M1 不做请求/响应版本协商 |

#### 4.1.1 统一响应包裹

**成功**：

```json
{
  "code": 0,
  "message": "ok",
  "data": { },
  "request_id": "9f2c1b7a-..."
}
```

**分页成功**：

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "items": [],
    "page": { "page_size": 50, "next_cursor": "eyJsZCI6MTIzfQ==", "has_more": true, "total": 312 }
  },
  "request_id": "..."
}
```

**失败**：

```json
{
  "code": 30001,
  "message": "问题不存在",
  "data": null,
  "request_id": "...",
  "details": [{ "field": "title", "reason": "长度必须为 4-40 个字符" }]
}
```

| 字段 | 类型 | 必有 | 说明 |
| --- | --- | --- | --- |
| `code` | int | 是 | 0=成功；非 0 见 4.6 |
| `message` | string | 是 | **可直接展示给用户**的中文，不含堆栈/字段名 |
| `data` | object\|null | 是 | 失败时 `null` |
| `request_id` | string | 是 | 排障用 |
| `details` | array | 否 | 仅参数校验失败时给字段级原因 |

**禁止**：在 `message` 中出现 `sql:`、`gorm:`、`context deadline`、HTTP 状态码、表名。

#### 4.1.2 错误码段位

| 段位 | 含义 | HTTP | 谁产生 |
| --- | --- | --- | --- |
| `0` | 成功 | 200 | — |
| `10000-19999` | 请求/参数 | 400 / 413 / 422 | 中间件、DTO 校验 |
| `20000-29999` | 鉴权/权限 | 401 / 403 | auth 中间件 |
| `30000-39999` | 业务规则 | 400 / 404 / 409 / 429 | service |
| `40000-49999` | AI/模型 | 502 / 504 / 429 | `internal/ai` |
| `50000-59999` | 系统/依赖 | 500 / 503 | 全局、DB |

规则：**HTTP 状态码按段位映射，同段内不同码可以同状态码**；前端只按 `code` 分支，不解析 `message`。

#### 4.1.3 游标分页规范

| 项 | 规则 |
| --- | --- |
| 入参 | `cursor`（可选，opaque base64）、`page_size`（默认 50，1~100） |
| 出参 | `page.next_cursor`（无更多时为 `null`）、`page.has_more`、`page.total`（`total` 仅在第一页返回，避免每次 count） |
| 游标内容 | `questions`：`base64(last_discussed_at_unix_ms + "|" + id)`；`conversations`：`base64(last_message_at_unix_ms + "|" + id)` |
| 排序 | 严格 `ORDER BY <time> DESC, id DESC`；游标条件 `(<time> < ?) OR (<time> = ? AND id < ?)` |
| 稳定性 | 新增数据不会导致已翻过的页重复（新数据时间更大，落在前面） |
| 非法游标 | `10005`（不 500） |
| 为什么不用 offset | BR-9.5 的"每页 50 滚动加载"在 offset 下会重复/漏行，见 0.2 第 5 条 |

#### 4.1.4 M1 无 Web 触发同步（R-16）

| 规则 | 内容 |
| --- | --- |
| 接口面 | M1 **不提供**任何供 Web 触发采集、重新同步、重新拆分的"全局"接口；`POST /conversations/sync` **只由浏览器扩展调用**（Bearer Token 相同，但调用方限定） |
| Web 能做什么 | 只读：`GET /conversations`、`GET /conversations/{id}`、`GET /overview`、`GET /questions*`、`GET /categories`；写操作仅限人工修正（改标题/改分类/删索引/移出讨论/删目录/删数据） |
| 禁止的按钮 | 「重试同步」「重新同步」「立即采集」在 M1 一律不出现；失败文案固定为"请在 DeepSeek 页面通过扩展重新采集" |
| 「刷新状态」 | 允许，但语义是**重新 GET `/overview` 与当前列表**，不得写成"同步/采集"；不产生任何写操作 |
| 扩展未安装/未连接 | M1 用**静态引导**：空态与设置页写明"安装扩展 → 在 DeepSeek 页面点击采集"。**不做运行时探测**（探测需要扩展心跳上报与新的接口，属 M2） |
| 为什么 | 同步的触发源必须是"用户正在看某个 DeepSeek 会话"，Web 没有页面上下文，无法可靠重建采集范围；强行做会引入"采哪一条会话"的歧义（R-16、06 9.7） |

补充约束：后端**不做**"Web 请求带扩展标识"的分流，也不校验 `Origin` 区分扩展与 Web（两者共用 Token）；调用方约束靠**接口能力**而不是身份区分——即 Web 只是没有可用的触发接口。若将来要加 Web 触发同步，必须先设计扩展↔Web 的通信机制与对应接口（M2），不得复用本接口加参数。

### 4.2 M1 接口总表（23 个冻结；M1 最小交付验收 21 个，A-07/A-21 延期未实现）

| # | 方法 | 路径 | 鉴权 | 用途 | 幂等 |
| --- | --- | --- | --- | --- | --- |
| A-01 | GET | `/health` | 否 | 存活检查 | 是 |
| A-02 | GET | `/health/ready` | 否 | 就绪检查（DB/迁移/配置） | 是 |
| A-03 | POST | `/conversations/sync` | 是 | 同步会话与消息 | **Idempotency-Key** |
| A-04 | GET | `/conversations` | 是 | 会话列表（标题/平台/时间筛选） | 是 |
| A-05 | GET | `/conversations/{id}` | 是 | 会话详情 + 最新任务 | 是 |
| A-06 | GET | `/conversations/{id}/messages` | 是 | 会话消息流（分页） | 是 |
| A-07 | DELETE | `/conversations/{id}` | 是 | 删除会话（级联）。**延期未实现，不计入 M1 验收** | 否（二次调用 404） |
| A-08 | GET | `/questions` | 是 | 问题列表（目录/关键词/状态） | 是 |
| A-09 | GET | `/questions/{id}` | 是 | 问题详情 + 片段列表 | 是 |
| A-10 | PATCH | `/questions/{id}` | 是 | 改标题 / 改分类 | 是（同值覆盖） |
| A-11 | DELETE | `/questions/{id}` | 是 | 删除索引（不动原始数据） | 否 |
| A-12 | POST | `/questions/{id}/resplit` | 是 | 重新拆分该问题所在会话 | **按会话+区间幂等** |
| A-13 | GET | `/categories` | 是 | 目录树 | 是 |
| A-14 | POST | `/categories` | 是 | 新建目录 | 否（重名 30006） |
| A-15 | PATCH | `/categories/{id}` | 是 | 改名 / 移动 / 排序 | 是 |
| A-16 | DELETE | `/categories/{id}` | 是 | 删除目录（父目录级联子目录，问题保留） | 否 |
| A-17 | GET | `/jobs/{id}` | 是 | 任务状态 | 是 |
| A-18 | GET | `/jobs` | 是 | 任务列表（按会话/状态） | 是 |
| A-19 | POST | `/jobs/{id}/retry` | 是 | 人工重试任务 | **同 job 幂等** |
| A-20 | GET | `/overview` | 是 | 顶栏计数 | 是 |
| A-21 | DELETE | `/data` | 是 | 按范围删除（会话/平台/全部）。**延期未实现，不计入 M1 验收** | 否（需确认词） |
| A-22 | POST | `/questions/{id}/occurrences/{occurrence_id}/detach` | 是 | 移出讨论（撤销归并，新建独立问题） | **按片段归属幂等** |
| A-23 | POST | `/questions/{id}/occurrences/{occurrence_id}/relink` | 是 | 重新关联（把片段并入另一已存在问题，含撤销移出） | **按片段归属 + 目标幂等** |

**M1 最小交付验收范围（Leader 裁定 D2，2026-12-19）**：M1 必需接口为 **21 个**：A-01~A-06、A-08~A-20、A-22、A-23。**A-07（删除会话）与 A-21（按范围删除数据）正式延期，状态为「未实现、延期」**，保留在后续开发计划中，不计入 M1 验收，不得标记为验收通过。逐接口清单与验收状态见 `docs/13-M1验收范围与接口清单.md`。本节 A-07/A-21 的接口定义保留为后续开发契约，不代表已实现。

### 4.3 逐接口定义

#### A-01 `GET /health`

无鉴权、无参数。

```json
{ "code": 0, "message": "ok", "data": { "status": "ok", "version": "0.1.0", "commit": "dev", "now": "2026-12-09T10:12:31+08:00" }, "request_id": "..." }
```

`status` 恒为 `ok`（进程活着）；**不查 DB**，避免健康检查拖慢。

#### A-02 `GET /health/ready`

```json
{ "code": 0, "message": "ok", "data": { "status": "ready", "db": "up", "migration": "0004", "ai_configured": true, "worker": "running" }, "request_id": "..." }
```

| `status` | 触发 | HTTP |
| --- | --- | --- |
| `ready` | DB 可 ping、迁移版本 = 期望、AI 配置存在 | 200 |
| `degraded` | DB 可 ping，但 AI 未配置或 worker 停 | 200（`code=0`） |
| `not_ready` | DB 不可用或迁移版本不符 | 503 + `50003` |

`worker` 值：`running` / `paused`（熔断中）/ `disabled`（`--no-worker`）。
**不**实际调用模型（避免健康检查消耗配额）。

#### A-03 `POST /conversations/sync`

见 4.4 专章（语义最复杂）。

**调用方约束（R-16）**：本接口**只由浏览器扩展调用**，Web 管理端在 M1 不调用、也无等价接口；Web 侧的同步状态全部来自 A-04 / A-05 / A-20 的只读字段。详见 4.1.4。

#### A-04 `GET /conversations`

| 参数 | 类型 | 必填 | 默认 | 校验/说明 |
| --- | --- | --- | --- | --- |
| `q` | string | 否 | — | ≤100 字符；匹配 `conversations.title`（`LIKE %q%`） |
| `platform` | string | 否 | — | 必须是 `platforms.code` 且 enabled；M1 只接受 `deepseek` |
| `from` | string(RFC3339) | 否 | — | 按 `last_message_at >= from` |
| `to` | string(RFC3339) | 否 | — | `last_message_at <= to` |
| `sync_state` | string | 否 | — | `pending|syncing|synced|partial|failed` |
| `has_questions` | bool | 否 | — | `true` 只看已产出问题的会话 |
| `cursor` | string | 否 | — | 见 4.1.3 |
| `page_size` | int | 否 | 50 | 1~100 |

响应 `data.items[]`：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | int64 | |
| `platform` | string | `deepseek` |
| `title` | string | 空则 `"未命名会话"` |
| `url` | string | 原会话链接 |
| `message_count` | int | |
| `question_count` | int | 该会话产出的问题数（去重后） |
| `last_message_at` | string? | 该会话最后一条消息的时间（RFC3339） |
| `last_synced_at` | string? | **v1.2.2 新增**：最近一次同步成功完成的时间；从未成功则为 `null`（UI 显示"—"） |
| `sync_state` | string | `pending|syncing|synced|partial|failed`（与 2.12 一致） |
| `sync_error_code` | string? | **v1.2.2 新增**：失败/部分失败时的业务码，供前端按码给文案；成功为 `null` |
| `split_state` | string | `none|queued|running|done|failed`，列表徽标用 |
| `is_platform_deleted` | bool | |
| `created_at` | string | |

响应 `data.summary`（**v1.2.2 新增**，与 `items` 同级，按当前筛选条件统计，不受分页影响）：

| 字段 | 类型 | 口径 |
| --- | --- | --- |
| `total` | int | 满足筛选条件的会话总数 |
| `sync_failed` | int | `sync_state='failed'` 的会话数 |
| `sync_partial` | int | `sync_state='partial'` 的会话数 |
| `syncing` | int | `sync_state='syncing'` 的会话数 |
| `processing` | int | `split_state IN ('queued','running')` 的会话数（即 AI 处理中） |
| `pending` | int | `sync_state='pending'` 的会话数 |

> 口径说明：`sync_*` 全部按 `conversations.sync_state` 单列计数，**互斥**（一个会话只落一个状态），四项之和 ≤ `total`；`processing` 按 `split_state` 计数，**与 `sync_state` 正交**，可能与非零的 `sync_failed` 同时出现（同步失败但历史消息仍有处理中的任务）。前端顶栏与列表徽标必须用同一套口径，不得自行推算（R-16 要求 Web 展示"同步状态 + 计数"与后端一致）。

排序：`last_message_at DESC, id DESC`。错误：`10001`、`10005`、`20002`。

> **M1 的 Web 只读约束**：本接口是 Web 获取同步状态的唯一来源之一（另一个是 A-20）。Web **不得**通过本接口触发同步（无此类参数、无此类副作用），见 4.1.4。

#### A-05 `GET /conversations/{id}`

响应额外字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `sync_error` | object? | `{code, message}`，无错为 `null` |
| `last_synced_at` | string? | |
| `latest_job` | object? | `{id, job_type, status, attempt, error_code, error_message, created_at, finished_at}`；由 `split_jobs` 按 `conversation_id` 取最新一条**派生**，不存 `latest_job_id` 列（D-08） |
| `question_ids` | int64[] | 该会话产出的问题（最多 50 个，用于跳转） |

错误：`30008`（不存在）。

#### A-06 `GET /conversations/{id}/messages`

| 参数 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `after_seq` | int | 否 | -1 | 返回 `seq_no > after_seq` 的 50 条，用于顺序加载 |
| `before_seq` | int | 否 | — | 反向加载更早消息 |
| `page_size` | int | 否 | 50 | 1~100 |

响应 `items[]`：`{id, seq_no, role, content, content_format, char_count, message_time, collected_at, is_incomplete, is_edited}`。

> `content` **返回完整原文**（AC-16 保真要求）；折叠在前端做。单条最大 64KB 由同步接口限制，此处不再截断。

#### A-07 `DELETE /conversations/{id}`

> **状态（Leader 裁定 D2，2026-12-19）：未实现、延期，不计入 M1 最小交付验收。以下内容保留为后续开发契约。**

无请求体。事务内按 BR-7.6 顺序删除（见 2.11）。响应 `data: {"deleted_messages": 40, "deleted_occurrences": 3, "deleted_questions": 1, "affected_questions": 0}`。

`affected_questions` = 还有其他片段的、被保留的问题数（其 `last_discussed_at` 已重算）。
错误：`30008`。**幂等性**：第二次调用返回 `30008`（404），前端按"已删除"处理即可。

#### A-08 `GET /questions`

| 参数 | 类型 | 必填 | 默认 | 校验/说明 |
| --- | --- | --- | --- | --- |
| `category_id` | int64 | 否 | — | 目录过滤；`0` 表示"全部问题"（不按目录过滤） |
| `include_children` | bool | 否 | true | 含子目录（BR-9.2） |
| `uncategorized` | bool | 否 | false | 只看「未分类」 |
| `q` | string | 否 | — | ≤100 字符；匹配 `title` / `keywords`（`LIKE %q%`），忽略大小写 |
| `display_status` | string | 否 | — | `processing|ready|needs_retry|incomplete` |
| `conversation_id` | int64 | 否 | — | 只看某会话产出的问题 |
| `sort` | string | 否 | `last_discussed_at` | 仅允许 `last_discussed_at` / `created_at` |
| `cursor` | string | 否 | — | |
| `page_size` | int | 否 | 50 | 1~100 |

响应 `data` 顶层由 `items`、`summary`、`page` 三部分组成（`summary` 为 **D-08 新增**）：

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "items": [
      {
        "id": 12,
        "title": "Gin 中间件 Next 与 Abort 的执行差异",
        "summary": "对比两者对中间件链的控制方式：Next 继续执行后续处理器，Abort 立即终止。",
        "display_status": "ready"
      }
    ],
    "summary": { "total": 30, "processing": 1, "ready": 27, "needs_retry": 1, "incomplete": 1 },
    "page": { "page_size": 50, "next_cursor": null, "has_more": false, "total": 30 }
  },
  "request_id": "9f2c1b7a-..."
}
```

`data.summary` 是**计数对象**（与 `items` 同级），不是问题摘要文本：

| 字段 | 类型 | 口径 |
| --- | --- | --- |
| `total` | int | 满足**全部筛选**（含 `display_status`）的问题数；首页与 `page.total` 同值，后续页 `page.total` 省略、`summary.total` 仍返回；不受分页影响 |
| `processing` | int | `display_status='processing'` 的问题数 |
| `ready` | int | `display_status='ready'` 的问题数 |
| `needs_retry` | int | `display_status='needs_retry'` 的问题数 |
| `incomplete` | int | `display_status='incomplete'` 的问题数 |

**口径规则**：

1. `total` 跟随完整筛选，包括 `display_status`、目录、关键词、会话等全部条件。
2. 四个分项在**除 `display_status` 外的筛选条件**下按 `display_status` 分布统计；`display_status` 参数只收窄 `total`，不改变四个分项。这样前端顶栏徽标不会因为点选某个状态而跳动。
3. 未传 `display_status` 时四个分项之和等于 `total`；传了就只保证四项仍返回完整分布。
4. 命名冲突说明：`data.summary`（顶层对象，计数）与 `items[].summary`（单条问题摘要文本，≤200 rune）**同名不同层**，互不影响。前者不能当文本渲染，后者不能当计数使用。
5. 分页参数只影响 `items` 与 `page.next_cursor/has_more`，不影响 `summary` 的任何计数。

响应 `items[]`：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | int64 | |
| `title` | string | `processing` 时返回会话标题（PRD 6.3） |
| `summary` | string? | **v1.2 新增**（R-02）：完整摘要，≤200 rune；**服务端不截断**，列表 60 字符由前端单行省略（见 0.2 第 10 条） |
| `display_status` | string | 见 2.12 |
| `primary_category` | object? | `{id, name, path}` |
| `category_ids` | int64[] | ≤2 |
| `keywords` | string[] | 由 `keywords` 拆分 |
| `occurrence_count` | int | 讨论次数（列表"讨论 N 次"） |
| `merged_occurrence_count` | int | **v1.2 新增**：其中 `merged_at IS NOT NULL` 的片段数，用于"含已归并片段"轻标记 |
| `source_platforms` | string[] | 该问题片段涉及的平台去重列表；M1 实际为 `["deepseek"]`，跨平台归并后可为 `["deepseek","doubao"]`（R-17） |
| `last_discussed_at` | string? | |
| `title_is_manual` | bool | |
| `category_is_manual` | bool | |
| `created_at` | string | |

字段兼容说明（v1.2）：`summary` 与 `merged_occurrence_count` 为**新增字段**，不影响既有客户端；无摘要时返回 `null`（前端不占位）。`occurrence_count` 语义不变（含已归并片段）。

错误：`10001`、`10005`、`30001`（category_id 不存在）。

#### A-09 `GET /questions/{id}`

```json
{
  "code": 0,
  "data": {
    "id": 12,
    "title": "Gin 中间件 Next 与 Abort 的执行差异",
    "title_source": "ai",
    "summary": "对比 Next 与 Abort 对中间件链的控制方式：Next 继续执行后续处理器，Abort 立即终止并写入状态码。",
    "keywords": ["gin", "中间件", "next", "abort"],
    "display_status": "incomplete",
    "categories": [
      { "id": 3, "name": "Gin", "path": "/1/3/", "level": 2, "is_primary": true, "source": "auto" }
    ],
    "occurrence_count": 2,
    "merged_occurrence_count": 1,
    "first_discussed_at": "2026-11-20T09:00:00+08:00",
    "last_discussed_at": "2026-12-01T21:30:00+08:00",
    "occurrences": [
      {
        "id": 31,
        "conversation_id": 7,
        "conversation_title": "Gin 学习",
        "conversation_url": "https://chat.deepseek.com/a/chat/s/xxx",
        "platform": "deepseek",
        "start_seq_no": 12,
        "end_seq_no": 18,
        "question_content": "Gin 中间件里 Next 和 Abort 有什么区别？",
        "answer_preview": "Next 会继续执行后续处理器……",
        "answer_preview_char_count": 842,
        "answer_preview_truncated": true,
        "answer_status": "incomplete",
        "content_changed_at": null,
        "merged_at": null,
        "merge_score": null,
        "can_detach": false,
        "discussed_at": "2026-11-20T09:03:00+08:00"
      },
      {
        "id": 44,
        "conversation_id": 9,
        "conversation_title": "中间件随手记",
        "conversation_url": "https://chat.deepseek.com/a/chat/s/yyy",
        "platform": "deepseek",
        "start_seq_no": 3,
        "end_seq_no": 8,
        "question_content": "Next 和 Abort 到底啥区别？",
        "answer_preview": "简单说，Next 是放行……",
        "answer_preview_char_count": 210,
        "answer_preview_truncated": false,
        "answer_status": "complete",
        "content_changed_at": null,
        "merged_at": "2026-12-01T21:30:00+08:00",
        "merge_score": 0.873,
        "can_detach": true,
        "discussed_at": "2026-12-01T21:30:00+08:00"
      }
    ],
    "created_at": "2026-11-20T09:05:00+08:00",
    "updated_at": "2026-11-20T09:05:00+08:00"
  },
  "request_id": "..."
}
```

规则：
- `occurrences[]` 按 `discussed_at DESC` 排序；**默认选中第 0 个**（BR-8.8）。`occurrences[].platform` 由该片段的 `conversation_id` 推导（R-17，片段表不存平台列）；预览的"代表回答"就是 `occurrences[0]`，其来源平台即 `occurrences[0].platform`。
- `answer_preview` 为**原文快照**，前端按 600 rune 折叠；`answer_preview_truncated` 仅表示"超过阈值，需要折叠提示"。
- `summary` 为**完整摘要**（≤200 rune），无摘要时 `null`；详情页直接展示，不再截断。
- `occurrences[].merged_at` / `merge_score` / `can_detach` 为 **v1.2 新增字段**：
  - `merged_at` 非空 → 讨论记录显示「已归并」轻标记；
  - `can_detach = merged_at != null && occurrence_count > 1` → 决定是否显示「移出该问题」（唯一片段不给入口，避免产生空壳问题）；
  - `merge_score` 供审计，不在 UI 展示。
- `occurrence` 超过 20 个时只返回前 20，`data.occurrences_has_more=true`（M1 不做片段分页）。
- 错误：`30001`。
- 本接口**不返回**最近任务字段；如需展示，由 `split_jobs` 按 `conversation_id` 取最新一条派生。`questions` 表不存 `latest_job_id`（D-08）。

#### A-10 `PATCH /questions/{id}`

请求体（至少一个字段）：

| 字段 | 类型 | 必填 | 校验 |
| --- | --- | --- | --- |
| `title` | string | 否 | **人工标题：trim 后 1~40 rune**（下限 1，允许"Redis""JWT"这类 3~5 字符短标题）；不含 `\n`/`\r`；不得纯数字或纯空白 |
| `category_ids` | int64[] | 否 | 长度 ≤2；每项必须属于当前用户；`[]` 表示清空 → 归「未分类」 |
| `expected_updated_at` | string | 否 | 传入则做乐观锁，不匹配返回 `30002` |

**两条标题校验必须分开实现，不要合并成一条**（R-09）：

| 来源 | 长度 | 汉字要求 | 其他约束 | 校验位置 |
| --- | --- | --- | --- | --- |
| **自动生成**（`title_source=ai/fallback`） | **4~40 rune** | 汉字 **≥4**（纯英文标题 ≥2 个词） | 不以"如何/怎么/请问/帮我/我想"开头；不含 `？`/`?`；非纯数字；非模型原始输出片段 | `internal/ai/schema/title.go::Validate` + `service/question/assemble.go` |
| **人工修改**（A-10，`title_source=manual`） | **1~40 rune** | 无 | 不含换行；不得纯数字或纯空白；其余不限制（允许疑问句、允许英文） | handler DTO + service |

理由：自动标题是"给用户看的第一句话"，需要保证信息量（4 字以上、含中文）；人工标题是用户的自由表达，1 个字的标题（如"锁"）也应被接受，否则用户会被 `30014` 拒绝且无法绕过。

语义：
- 传 `title` → `title_source='manual'`，`title_norm` 重算；若与同用户其他问题 `title_norm` 重复，**不报错**（人工值优先，BR-7.1 未禁止），仅在 `details` 给出提示。
- 传 `category_ids` → `category_source='manual'`，全量替换 `question_categories`，`sort_order` 按数组下标 1..n，`primary_category_id` 取第一个；`[]` → `category_source='manual'` + 关联到「未分类」。
- 两个字段都不传 → `10001`。

响应：同 A-09 的精简版（`{id, title, title_source, categories, category_source, updated_at}`）。
错误：`10001`、`30001`、`30002`、`30005`（目录数 >2）。

#### A-11 `DELETE /questions/{id}`

事务删 `question_categories` → `question_occurrences` → `questions`。响应 `data: {"deleted_occurrences": 2}`。错误：`30001`。
**不删** `messages`、`conversations`（AC-19）。
**v1.2 补充**：同时删除 `question_merge_logs` 中 `from_question_id` 与 `to_question_id` **都等于该问题**的日志；若另一端问题仍在，保留日志行（`occurrence_id` 已随片段消失，仅作审计计数）。删除前若该问题含有 `merged_at IS NOT NULL` 的片段，**不阻止删除**——片段本身就是派生数据，原始消息仍在。

#### A-12 `POST /questions/{id}/resplit`

请求体可选：`{"force": false}`。语义：
1. 查问题 → 取其所有 `conversation_id`（M1 一个问题只来自一个会话，多会话是 M2）；问题不存在返回 `30001`。
2. 若该会话有 `queued|running` 的 job → 返回该 job（`idempotent=true`），不新建。
3. 否则：**全量删除**该会话**非人工值**的 `questions` 及其片段与关联，再从 `seq_no=0` 重建。人工值 = `title_source='manual'` **或** `category_source='manual'`，这些问题连同片段保留（BR-4.7）。
4. 入队 `job_type='resplit'`，`from_seq_no=0`，`to_seq_no=max_seq_no`。
5. 返回完整响应：顶层 `idempotent`、`job`（见下）、`removed_questions`、`kept_questions`。

**响应定义（v1.3.3 补全）**：

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "idempotent": false,
    "job": {
      "id": 91,
      "conversation_id": 7,
      "job_type": "resplit",
      "status": "queued",
      "from_seq_no": 0,
      "to_seq_no": 36,
      "attempt": 0,
      "max_attempts": 3,
      "created_at": "2026-12-17T10:21:03+08:00"
    },
    "removed_questions": 4,
    "kept_questions": 1
  },
  "request_id": "..."
}
```

| 字段 | 类型 | 口径 |
| --- | --- | --- |
| `idempotent` | bool | `true` = 命中步骤 2，返回会话中已存在的 `queued|running` job，未删除、未重置、未入队；此时 `removed_questions=0`、`kept_questions=0` |
| `job.id` / `conversation_id` / `job_type` | int64 / int64 / string | `job_type` 恒为 `resplit` |
| `job.status` | string | 新建或复用行时为 `queued`；命中已有任务时可能是 `queued` 或 `running` |
| `job.from_seq_no` / `to_seq_no` | int | `resplit` 恒为 `0` / 会话 `max_seq_no` |
| `job.attempt` / `max_attempts` | int | 新建/复用重置后 `attempt=0`，`max_attempts` 默认 3 |
| `job.created_at` | string | `split_jobs.created_at`（RFC3339）；终态行复用时不改创建时间 |
| `removed_questions` | int64 | 本次事务删除的非人工值问题数；`idempotent=true` 时为 0 |
| `kept_questions` | int64 | 因 `title_source='manual'` 或 `category_source='manual'` 而保留的问题数；`idempotent=true` 时为 0 |

**幂等命中样例**（步骤 2，HTTP 200）：

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "idempotent": true,
    "job": {
      "id": 91,
      "conversation_id": 7,
      "job_type": "resplit",
      "status": "running",
      "from_seq_no": 0,
      "to_seq_no": 36,
      "attempt": 1,
      "max_attempts": 3,
      "created_at": "2026-12-17T10:21:03+08:00"
    },
    "removed_questions": 0,
    "kept_questions": 0
  },
  "request_id": "..."
}
```

终态 job 的复用不在步骤 2 返回：它走步骤 3/4，返回上述同一 `job.id`、`status=queued`、`attempt=0`、`idempotent=false`。


**与 5.3.3 的关系**：5.3.3 的“不重跑已确认片段”硬边界只约束增量 job；`resplit` 是明确例外，按步骤 3 全量删除非人工值派生索引并从 0 重建，`from_seq_no = E+1` 不适用于本接口。

错误：`30001`（路径问题不存在）、`30008`（所属会话不存在或已删除）、`30013`（该会话没有可整理的消息，即无可拆内容）。`30012` 不用于本接口。

#### A-13 `GET /categories`

**参数（v1.2.2 新增可选参数）**：

| 参数 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `with_impact` | bool | 否 | false | `true` 时对每个目录附带 `delete_impact`（见下），供删除确认框显示"删 M 个子目录、影响 N 个问题" |

无参数时行为不变（M1 目录数 < 500，一次返回全树）。

```json
{
  "code": 0,
  "data": {
    "tree": [
      { "id": 1, "name": "编程开发", "parent_id": 0, "level": 1, "path": "/1/", "sort_order": 0,
        "is_system": false, "source": "seed", "question_count": 12, "question_count_with_children": 48,
        "delete_impact": { "subtree_count": 2, "affected_question_count": 15 },
        "children": [ { "id": 3, "name": "Gin", "parent_id": 1, "level": 2, "path": "/1/3/", "children": [] } ] }
    ],
    "uncategorized_id": 9
  },
  "request_id": "..."
}
```

| 字段 | 口径 |
| --- | --- |
| `question_count` | 本目录**直接**关联的问题数 |
| `question_count_with_children` | 含子目录（BR-9.6：空目录也要显示） |
| `delete_impact.subtree_count` | 该目录下的**子目录数，不含自身**（= `deleted_categories - 1`），用于确认框"将删除 M 个子目录" |
| `delete_impact.affected_question_count` | 该目录及子目录关联的**去重问题数**，用于确认框"影响 N 个问题" |

> `affected_question_count` 与 A-16 返回的 `affected_questions` 必须用**同一个 SQL 口径**（`SELECT COUNT(DISTINCT question_id) ... WHERE category_id IN (子树)`），否则确认框数字与事后结果会不一致（AC-20 会判失败）。

#### A-14 `POST /categories`

| 字段 | 类型 | 必填 | 校验 |
| --- | --- | --- | --- |
| `name` | string | 是 | trim 后 2~12 rune；不含标点；不含 `/` |
| `parent_id` | int64 | 否 | 默认 0；必须存在且属于当前用户；`level = parent.level+1 ≤ 3` |

错误：`10001`、`30001`、`30004`（层级 >3）、`30006`（同级重名）。
响应：`201` + 完整节点（含 `path`、`level`）。

#### A-15 `PATCH /categories/{id}`

| 字段 | 类型 | 必填 | 校验 |
| --- | --- | --- | --- |
| `name` | string | 否 | 同上 |
| `parent_id` | int64 | 否 | 移动子树；校验目标不是自身或后代（否则 `30004`） |
| `sort_order` | int | 否 | 0~2147483646（系统目录保留最大值） |

移动时需要**递归重算子树 `path` 与 `level`**（按 `path LIKE oldPrefix%` 批量 `REPLACE`），并校验移动后最大深度 ≤3。
系统目录「未分类」：只允许改名，`parent_id`/`sort_order` 不可改（`30007`）。

#### A-16 `DELETE /categories/{id}`

**语义（R-15 定稿）：父目录及其全部子目录级联删除，问题数据零删除。M1 只保留这一种行为。**

| 参数 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `id` | int64 | 是 | 要删除的目录；必须存在（否则 `30001`），且不能是系统目录（否则 `30007`） |

**已移除**：`mode` 参数（原 `unlink`/`cascade` 二选一）。`unlink` 模式在 M1 **不存在**，任何传 `mode` 的请求按 `10001`（未知参数不静默忽略）或直接忽略并记日志——实现取前者更安全。

**请求前预检（供确认框使用，非必需）**：`GET /categories?with_impact=1` 可选返回 `delete_impact: {subtree_count, affected_question_count}`，供 UI 在弹窗里显示"将删除 M 个子目录、影响 N 个问题"。M1 允许 UI 直接用已加载的树自行计算 `M`，但**`N` 必须由后端给**（树里没有跨目录计数）。

**事务顺序（必须按此实现，单事务）**：

| # | 动作 | SQL 要点 |
| --- | --- | --- |
| 1 | 校验：目录存在、`is_system=0`；先读出该目录的 `path`（如 `'/1/5/'`），子树条件为 `path LIKE CONCAT(?,'%')`（**用 `idx_cat_path`，不要写 `LIKE '%/{id}/%'`**），并 `SELECT ... FOR UPDATE` 锁住子树目录行 | `30001` / `30007` |
| 2 | 记录受影响问题集合：`SELECT DISTINCT question_id FROM question_categories WHERE category_id IN (子树)` 存入临时集 | 用于计数与后续重算 |
| 3 | 删除子树目录：`DELETE FROM categories WHERE user_id=? AND path LIKE CONCAT(?,'%')`（自身 `path` 也匹配，天然含父目录） | 先删子后删父，或用一次 `IN` |
| 4 | 删除关联：`DELETE FROM question_categories WHERE category_id IN (子树)` | **不动** `questions` / `question_occurrences` / `conversations` / `messages` |
| 5 | 重算主目录：对每个受影响问题，若仍有剩余关联，`primary_category_id = ` 剩余关联中 `question_categories.sort_order` 最小（并列取 `category_id` 最小）的那条；`category_source` **保持原值** | 一条 `UPDATE ... JOIN` 或按批处理 |
| 6 | 无关联者挂「未分类」：剩余关联为空的问题，插入 `question_categories(question_id, uncategorized_id, source='auto', sort_order=1)`，并置 `primary_category_id=uncategorized_id` | 计入 `moved_to_uncategorized` |
| 7 | 更新计数：重算受影响目录（含「未分类」）的 `question_count`；受影响的 `questions` 不重算内容，只更新 `updated_at`（可选） | 不做触发器 |
| 8 | 提交；任一步失败整事务回滚，目录与关联保持删除前状态 | AC-20 要求"无残留" |

**响应**：

```json
{ "code": 0, "data": {
    "deleted_categories": 3,
    "affected_questions": 12,
    "moved_to_uncategorized": 5
}, "request_id": "..." }
```

| 字段 | 口径 |
| --- | --- |
| `deleted_categories` | 实际删除的目录数（含被删父目录自身）= `1 + 子目录数` |
| `affected_questions` | 与被删目录存在关联的**去重**问题数（不论是否还有别的目录） |
| `moved_to_uncategorized` | 其中**因失去全部目录**而被挂到「未分类」的问题数（≤ `affected_questions`） |

**不变量（必须成立，测试逐条验）**：

1. `questions` / `question_occurrences` / `conversations` / `messages` 的计数**完全不变**（AC-20）。
2. 问题若还属于其他目录，那些关联**原样保留**，且 `primary_category_id` 重算到剩余目录中 `sort_order` 最小者。
3. `category_source` 不变，**不触发** AI 重新分类（R-15 第 6 条）。
4. 删除「未分类」→ `30007`；删除不存在的目录 → `30001`。
5. 级联深度受 3 层限制约束，因此子树最多 2 层，无需递归深度保护。

错误：`30001`（目录不存在）、`30007`（系统目录不可删）、`20002`。
**幂等性**：非幂等。重复删除同一目录 → `30001`（前端按"已删除"处理，刷新列表即可）。

#### A-17 `GET /jobs/{id}`

```json
{ "code": 0, "data": {
    "id": 88, "conversation_id": 7, "job_type": "split", "status": "failed",
    "attempt": 3, "max_attempts": 3, "from_seq_no": 0, "to_seq_no": 18,
    "error_code": "40003", "error_message": "问题整理失败，已按整段收录",
    "provider": "deepseek", "model": "deepseek-chat",
    "prompt_version": "seg-1.2.0", "skill_version": "1.2.0",
    "stats": {"segments": 1, "degraded": true},
    "created_at": "...", "started_at": "...", "finished_at": "...", "duration_ms": 4210,
    "can_retry": true
}}
```

`can_retry` 由后端计算（`status IN ('failed','partial')`）。

**`stats` 是自由对象（键不固定，前端不得依赖固定键集合）**，A-17/A-18 只要求能原样返回。`split_jobs` 任务按 `job_type` 记录不同键，目前已实现：

| `job_type` | `stats` 示例键 |
| --- | --- |
| `split` / `resplit` | `segments`、`tokens_in/tokens_out`、`normalized`、`degraded`、`match_candidates/match_same/match_related/match_different/match_degraded` |
| `title_refresh` | `title_refresh_candidates`、`title_refresh_updated`、`title_refresh_skipped`、`title_refresh_failed`、`title_refresh_divergent`、`title_refresh_match_calls`、`degraded` |

**版本字段对 `title_refresh` 的口径**：`prompt_version`/`skill_version` 记录 **enrich 阶段**版本（当前 `enrich-1.0.0` / `1.0.0`），不是拆分阶段版本；`model`/`provider` 为实际调用的模型。`degraded` 只表示 Match 报错/降级，Enrich 软失败看 `title_refresh_failed`。

错误：`10001`（`id` 不是正整数）、`30012`（任务不存在，HTTP 404）。

#### A-18 `GET /jobs`

参数：

| 参数 | 类型 | 必填 | 默认 | 校验/说明 |
| --- | --- | --- | --- | --- |
| `conversation_id` | int64 | 否 | — | 只看某会话的任务 |
| `status` | string[] | 否 | — | 可重复，取值见 2.7.1；未知值 `10001` |
| `cursor` | string | 否 | — | 见 4.1.3；内容为 `base64(created_at_unix_ms + "|" + id)` |
| `page_size` | int | 否 | 50 | 1~100 |

排序 `created_at DESC, id DESC`。响应 `data.items[]` 的每条为 **A-17 的 job 对象**（字段与口径完全相同，含 `can_retry`），外层 `page` 按 4.1.3：

```json
{ "code": 0, "message": "ok", "data": {
    "items": [
      { "id": 88, "conversation_id": 7, "job_type": "split", "status": "failed",
        "attempt": 3, "max_attempts": 3, "from_seq_no": 0, "to_seq_no": 18,
        "error_code": "40003", "error_message": "问题整理失败，已按整段收录",
        "provider": "deepseek", "model": "deepseek-chat",
        "prompt_version": "seg-1.2.0", "skill_version": "1.2.0",
        "stats": {"segments": 1, "degraded": true},
        "created_at": "...", "started_at": "...", "finished_at": "...", "duration_ms": 4210,
        "can_retry": true }
    ],
    "page": { "page_size": 50, "next_cursor": null, "has_more": false, "total": 1 }
}}
```

错误：`10001`（参数非法）、`10005`（游标非法）。

> 列表与分页口径不因 `stats` 新增键而变化：`items[]` 仍是 A-17 的 job 对象，`page` 仍是 `page_size/next_cursor/has_more/total`；`title_refresh` 任务与其他类型一样参与筛选与排序，不单独分页、不新增查询参数。

#### A-19 `POST /jobs/{id}/retry`

语义：先判幂等——状态已是 `queued|running` 时直接返回当前 job 且 `idempotent=true`，不做写入；否则 `status` 必须为 `failed|partial`，置 `queued`、`attempt=0`、`next_retry_at=now`（人工重试立即进入可领取；worker 领取条件为 `status='queued'` 且 `next_retry_at IS NULL` 或 `next_retry_at <= now`，`now` 与 `NULL` 均立即可领取）、清 `error_*`、`lease_*=NULL`，`idempotent=false`；其余状态（`succeeded|skipped|canceled`）返回 `30013`。

响应 `data`：`idempotent`（bool）+ `job`（**A-17 的 job 对象**）。首次成功重试 `idempotent=false`、`job.status=queued`、`job.attempt=0`、`error_*` 为 `null`；幂等命中 `idempotent=true`，`job.status` 为当前 `queued|running`，不做任何写入。

```json
{ "code": 0, "message": "ok", "data": {
    "idempotent": false,
    "job": { "id": 88, "conversation_id": 7, "job_type": "split", "status": "queued",
             "attempt": 0, "max_attempts": 3, "from_seq_no": 0, "to_seq_no": 18,
             "error_code": null, "error_message": null,
             "provider": "deepseek", "model": "deepseek-chat",
             "prompt_version": "seg-1.2.0", "skill_version": "1.2.0",
             "stats": null,
             "created_at": "...", "started_at": null, "finished_at": null, "duration_ms": null,
             "can_retry": false }
}}
```

错误：`10001`（`id` 不是正整数）、`30012`（job 不存在，HTTP 404）、`30013`（当前状态不可重试，HTTP 409）。

**对 `title_refresh` 的重试边界（v1.3.6）：**

| 终态 | A-19 结果 | 说明 |
| --- | --- | --- |
| `failed`（技术异常用尽重试） | 允许，置 `queued`、`attempt=0`、`next_retry_at=now`、清 `error_*`/`lease_*` | 重跑仍按 4.4.8 重新读取当前正文与当前预览 |
| `skipped`（分歧、AI 失败、空/非法标题、Match 不可用、全部人工标题） | **`30013`，不可重试** | 软跳过是既定结果，不是故障；需要新标题时由用户再次编辑触发新任务 |
| `succeeded` / `partial` / `canceled` | 按原规则：`partial` 可重试，`succeeded`/`canceled` 返回 `30013` | `title_refresh` 正常不会产生 `partial` |

重试**不会**写 D-05′ 兜底片段，也不会把 `stats` 从 `skipped` 改成成功；`stats` 在重置时清空，由下次执行重新写入。

#### A-20 `GET /overview`

```json
{ "code": 0, "data": {
    "conversation_count": 12,
    "question_count": 87,
    "processing_count": 2,
    "needs_retry_count": 1,
    "sync_pending_count": 0,
    "sync_syncing_count": 0,
    "sync_failed_count": 1,
    "sync_partial_count": 2,
    "incomplete_count": 3,
    "uncategorized_count": 9,
    "last_synced_at": "..."
}}
```

口径（**v1.2.2 起与 2.12 的枚举严格对齐，前端不得自行推算**）：

| 字段 | 口径 | 可能的取值来源 |
| --- | --- | --- |
| `conversation_count` | 未删除的会话总数 | `conversations` |
| `question_count` | 未删除的问题总数 | `questions` |
| `processing_count` | `split_state IN ('queued','running')` 的**去重会话数**（等价于 `split_jobs.status IN ('queued','running')` 的去重 `conversation_id`） | 两者等价，取 `conversations.split_state` 更快 |
| `needs_retry_count` | `questions.status='needs_retry'` 数 | `questions` |
| `incomplete_count` | `questions.has_incomplete_occurrence=1` 数 | `questions` |
| `sync_pending_count` | `conversations.sync_state='pending'` 数 | **v1.2.2 新增** |
| `sync_syncing_count` | `sync_state='syncing'` 数 | **v1.2.2 新增** |
| `sync_failed_count` | `sync_state='failed'` 数 | 已有字段，口径不变 |
| `sync_partial_count` | `sync_state='partial'` 数 | **v1.2.2 新增** |
| `uncategorized_count` | `primary_category_id = 未分类目录 id` 的问题数 | `questions` |
| `last_synced_at` | **用户级**最近一次成功同步时间 = `MAX(conversations.last_synced_at)`；无数据为 `null` | **v1.2.2 明确**（原字段未定义口径） |

互斥与正交关系（必须写进实现与测试）：

- `sync_pending_count` / `sync_syncing_count` / `sync_failed_count` / `sync_partial_count` **互斥**，按 `sync_state` 单列计数；四者与 `sync_state='synced'` 的会话数之和 = `conversation_count`。
- `processing_count` 按 `split_state` 计，**与上面四个正交**，不参与上面的求和。
- 顶栏轮询此接口（5s），`processing_count=0` 且 `sync_syncing_count=0` 时前端停轮询（PRD BR-10.3）。
- **Web 只读**：本接口不触发任何同步、不改变任何状态；「刷新状态」= 重新 GET 本接口（R-16，见 4.1.4）。

#### A-21 `DELETE /data`

> **状态（Leader 裁定 D2，2026-12-19）：未实现、延期，不计入 M1 最小交付验收。以下内容保留为后续开发契约。**

| 参数 | 类型 | 必填 | 校验 |
| --- | --- | --- | --- |
| `scope` | string | 是 | `conversation` / `platform` / `all` |
| `conversation_id` | int64 | 条件必填 | `scope=conversation` 时必填 |
| `platform` | string | 条件必填 | `scope=platform` 时必填 |
| `confirm` | string | 是 | `scope=all` 时必须为 `DELETE-ALL`；`platform` 时为 `DELETE-<code>`；`conversation` 为 `DELETE-<id>` |

响应：`{deleted_conversations, deleted_messages, deleted_questions, deleted_occurrences}`。
错误：`10001`（确认词不符）、`30001`、`30008`。

> 该接口属**不可逆操作**，实现时必须在事务内执行并在日志中记录 `scope/计数/request_id`。删除「全部数据」后 `users`/`platforms`/`categories`（含「未分类」）保留，采集授权状态在扩展侧不受影响（0.2 第 4 条）。

#### A-22 `POST /questions/{id}/occurrences/{occurrence_id}/detach`

**用途**：把一个已被归并的讨论片段移出当前问题，新建一个独立问题（撤销自动归并）。对应 PRD F-32 / AC-33、`06` 9.2-6。

| 参数（path） | 类型 | 必填 | 校验 |
| --- | --- | --- | --- |
| `id` | int64 | 是 | 当前问题 id，必须存在（`30001`） |
| `occurrence_id` | int64 | 是 | 该片段必须存在；**其 `question_id` 既不等于 `{id}` 且无「从 `{id}` 移出」的日志 → `30016`**（详见下方"30016 的唯一含义"） |

请求体（可选）：

| 字段 | 类型 | 必填 | 校验 |
| --- | --- | --- | --- |
| `title` | string | 否 | 覆盖新问题的标题（按 A-10 校验 1~40 rune）。不传则**默认逐字继承原问题标题，不加任何前后缀**（R-10 / AC-33 / TC-205）；只有命中下方「标题继承规则」第 2 条时才追加会话简称或序号 |
| `category_ids` | int64[] | 否 | 不传则继承原问题的全部分录（≤2） |

**标题继承规则（v1.3.4 收口，R-10 / BR-5.6）**：

1. **默认逐字继承**：请求不传 `title` 时，新问题标题 = 原问题标题，**不追加「（移出）」「（拆分）」等任何后缀或前缀**，保证 AC-33「标题继承 100%」与 TC-205。
2. **唯一例外**：仅当同用户下**除原问题外**已存在 `title_norm` 相同的问题（`title_norm = LOWER(TRIM(title))`，按 08 的 `idx_q_title_norm` 口径）时，才按 BR-5.6 追加**该片段所属会话的标题简称**；若加简称后仍重名，再带序号（如「（会话简称 2）」）。同一会话的多个片段不因彼此而改名。
3. **长度**：追加后的标题总长仍须 ≤40 rune；超长时先截短会话简称，仍超长则截短原标题，保留可区分的简称与序号。
4. **禁止**：不得使用「移出」「拆分」等动作词作为区分后缀；不得只靠追加序号掩盖与原问题无关的重名。

**30016 的唯一含义（R-10）**：`30016` 只表示「该片段不属于该问题」，即**从来不是**这个问题的片段（无归属、无移出日志、或将 `id` 与 `occurrence_id` 配错）。**重复移出不属于 30016**，按下表返回 `200 + already_detached`。

**处理步骤（单事务）**：

1. `SELECT ... FOR UPDATE` 锁定该 `occurrence`；
2. **先判幂等**：若 `occurrence.question_id != {id}`，查 `question_merge_logs` 是否存在 `(occurrence_id, from_question_id={id}, action='detach')`：
   - 存在 → 说明**已经从这个移出过**，直接返回 `200` + `already_detached=true` + 现归属 id（不建问题、不写日志）；
   - 不存在 → `30016`（该片段不属于该问题）；
3. 校验 `merged_at IS NOT NULL` → 否则 `30017`（该片段本来就不是归并来的，无需移出）；
4. 校验原问题 `occurrence_count > 1` → 否则 `30017`（唯一片段不允许移出，避免空壳）；
5. 新建 `questions` 行：`title`（请求覆盖按 A-10 校验；不传则按上方「标题继承规则」：默认逐字继承，仅同用户存在同名问题时追加会话简称/序号，总长 ≤40 rune）、`summary`（**继承原问题摘要**）、`keywords`（继承）、`status='ready'`、`title_source`/`category_source`（继承原问题的标记，默认 `ai`）、`occurrence_count=1`、`first/last_discussed_at` 取该片段的时间；
6. **只更新** `question_occurrences.question_id = new_id`，并置 `merged_at=NULL`、`merge_score` 保留原值；**不改** `conversation_id`/seq 区间/消息 ID；
7. 复制 `question_categories`（`source` 继承，`sort_order` 保持）；
8. 原问题 `occurrence_count -= 1`，并重算 `last_discussed_at`（取剩余片段最大值）、`has_incomplete_occurrence`、`merged_occurrence_count`；
9. 写 `question_merge_logs`：`action='detach'`、`actor='manual'`、`from_question_id={id}`、`to_question_id=new_id`、`score=原 merge_score`。

**响应**：

```json
{ "code": 0, "data": {
    "new_question_id": 57,
    "occurrence_id": 44,
    "from_question_id": 12,
    "already_detached": false,
    "inherited": { "title": true, "summary": true, "categories": 1 },
    "from_question_occurrence_count": 1
}, "request_id": "..." }
```

重复移出的响应（HTTP **200**，幂等）：

```json
{ "code": 0, "data": {
    "new_question_id": 57,
    "occurrence_id": 44,
    "from_question_id": 12,
    "already_detached": true,
    "inherited": { "title": false, "summary": false, "categories": 0 },
    "from_question_occurrence_count": 1
}, "request_id": "..." }
```

| 幂等/并发 | 规则 |
| --- | --- |
| 幂等判定 | **按"片段当前归属 + 是否有本问题的 detach 日志"判断**：有日志 → `200 + already_detached=true`（不重复建问题、不写第二条日志）；无日志且归属不符 → `30016` |
| 键 | 幂等键为 `(occurrence_id, from_question_id)`，天然唯一，不需要额外幂等令牌 |
| 并发两次移出 | 行锁串行化；后到者读到 `question_id` 已变且能看到第一条日志 → 走幂等分支（`200`） |
| 移出后再归并 | 允许（`merged_at` 重新写入，`logs` 追加 `merge` 记录），不限制次数 |
| 不做的事 | 不删消息、不删会话、不删原问题（除非原问题变空，见下） |

**原问题变空的处理**：若 `occurrence_count` 减到 0，则删除原问题及其 `question_categories`（不删消息与会话），并在响应 `data.from_question_deleted=true`。此分支**不应发生**（第 4 步已拦截唯一片段），仅作防御。

**撤销移出（R-18）**：撤销不是独立接口，而是**用 A-23 把片段指回原问题**（`{id}` 用移出后新建的问题，`target_question_id` 用原问题）。5 秒撤销窗口**只由前端控制**（Toast 显示时长），**后端不设时间窗**——任何时刻调用 A-23 都按正常规则执行。若原问题已被删空（例如移出后原问题被删），A-23 返回 `409 / 30019`，前端提示"原问题已不存在，可改为并入其他问题"。

错误：`30001`（问题/片段不存在）、`30016`（片段从来不属于该问题）、`30017`（片段未归并，或为唯一片段）、`20002`。

> **关系与语义边界**：`30016` 是"配错了"，`200 + already_detached` 是"你已经做过一次"。两者不能混用，否则前端会把正常的重复点击当失败提示（R-10）。

#### A-23 `POST /questions/{id}/occurrences/{occurrence_id}/relink`

**用途**：把当前属于 `{id}` 的讨论片段移到 `target_question_id`（**并入另一个已存在问题**），用于**撤销移出**或人工**重新关联**。对应 PRD F-32 / BR-7.4 / AC-38 与 R-18。**不修改目标问题的标题、摘要、目录**；不追加源目录；不做两个问题的整体合并（M2）。

| 参数（path） | 类型 | 必填 | 校验 |
| --- | --- | --- | --- |
| `id` | int64 | 是 | **源问题** id；正常情况下片段当前属于它 |
| `occurrence_id` | int64 | 是 | 片段必须存在（否则 `30001`） |

请求体：

| 字段 | 类型 | 必填 | 校验 |
| --- | --- | --- | --- |
| `target_question_id` | int64 | 是 | 正整数；目标问题必须存在（否则 `30001`）；可与源问题不同平台（R-17 不在本接口设平台限制） |

```json
{ "target_question_id": 31 }
```

**处理步骤（单事务，按此顺序）**：

| # | 动作 | 失败/分支 |
| --- | --- | --- |
| 1 | 校验 body：`target_question_id` 必填、正整数 | `10001` |
| 2 | `SELECT ... FOR UPDATE` 锁 `question_occurrences` 行 | 不存在 → `30001` |
| 3 | 用 `SELECT ... FROM questions WHERE id IN (源, 目标) ORDER BY id FOR UPDATE` **一次锁两行**（缺失行自然不在结果里，避免锁顺序死锁） | — |
| 4 | 目标不在锁定结果中 | 若存在 `(occurrence_id, from_question_id=target, action ∈ {detach,relink})` 日志 → `30019`（原问题已删，撤销无法完成）；否则 `30001` |
| 5 | 源问题 `{id}` 不在锁定结果中 | `30019`（源/原问题已不存在；片段不存在已由第 2 步拦截）。**此判定优先于幂等**，以覆盖 AC-38「对已删的 C 调用」 |
| 6 | **幂等判定**：片段当前 `question_id == target_question_id` | 是 → `200 + already_linked=true`，**不写日志、不改计数**，直接返回 |
| 7 | **归属校验**：片段当前 `question_id != {id}` | 是 → `409 / 30016`（片段不属于路径中的源问题） |
| 8 | **改归属并标记归并**：`UPDATE question_occurrences SET question_id = target, merged_at = CURRENT_TIMESTAMP(3), merge_score = NULL WHERE id = ?`；**不写** `conversation_id` / seq 区间 / 消息 ID。这样 relink 后的片段仍是「已归并」片段，`can_detach=true`，用户可以再移出，避免出现无法纠正的归属 | — |
| 9 | 源问题 `occurrence_count - 1`、目标 `occurrence_count + 1`（同一事务内用 `COUNT(*)` 复核）；两侧重算 `last_discussed_at`（目标取 `GREATEST`，源取剩余片段最大值）与 `has_incomplete_occurrence`；**目标 `title` / `summary` / `primary_category_id` / `question_categories` 一律不变** | — |
| 10 | 若源问题 `occurrence_count = 0`：删除源问题及其 `question_categories`，并按 A-11 规则清理两端都指向源问题的日志；置 `source_question_deleted=true` | — |
| 11 | 写 `question_merge_logs`：`action='relink'`、`actor='manual'`、`from_question_id={id}`、`to_question_id=target`、`score=NULL`；提交 | 任一步失败整事务回滚 |

> 源问题在第 10 步被删时，第 11 步**仍写** `relink` 日志：`from` 已删、`to` 仍在，按 2.4.12 第 4 条保留，用于 AC-38 的"空壳删除后仍可审计"。
>
> **撤销的 id 约定（前端必须遵守）**：`{id}` 是片段**当前所属**的问题（A-22 移出后新建的那个），`target_question_id` 才是**原问题**。例：A-22 把片段从 A 移到新问题 57，撤销就是 `POST /questions/57/occurrences/44/relink {"target_question_id":12}`；若原问题 12 已被删，返回 `30019`。

**幂等与并发（必须按此实现）**：

| 场景 | 结果 |
| --- | --- |
| `target == 当前归属`（含 `target == {id}` 且片段就在源问题） | `200` + `already_linked=true`，**不产生第二条日志**、计数不变（AC-38） |
| 重复调用同一 `(occurrence, from, target)` | 第一次已把归属改到 target，第二次命中第 6 步 → `200 + already_linked=true` |
| 片段已在 target、但路径 `{id}` 是别的问题 | 源问题存在 → 第 6 步 `200 + already_linked=true`；源问题不存在 → 第 5 步 `30019`（AC-38） |
| 两个请求并发改到同一目标 | 行锁串行化：后到者读到已归属 target → `200 + already_linked` |
| 两个请求并发改到不同目标 | 行锁串行化；后到者若已不属于 `{id}` → `30016`（确定性失败，不半途改） |
| `relink` 与 worker 归并并发 | 都锁 occurrence 行；worker 归并前重读 `merged_at`，已被移出则跳过（用户操作优先，同 4.4.9） |
| `relink` 与删除问题并发 | 锁顺序固定：occurrence → questions（id 升序），与 A-22 一致，避免死锁 |

**响应（正常）**：

```json
{ "code": 0, "data": {
    "occurrence_id": 44,
    "from_question_id": 12,
    "to_question_id": 31,
    "already_linked": false,
    "source_question_deleted": false,
    "target_occurrence_count": 3
}, "request_id": "..." }
```

**响应（幂等命中）**：

```json
{ "code": 0, "data": {
    "occurrence_id": 44,
    "from_question_id": 12,
    "to_question_id": 31,
    "already_linked": true,
    "source_question_deleted": false,
    "target_occurrence_count": 3
}, "request_id": "..." }
```

| 响应字段 | 类型 | 口径 |
| --- | --- | --- |
| `occurrence_id` | int64 | 被移动的片段 |
| `from_question_id` | int64 | 路径中的源问题 `{id}`（不是"实际来源"的推断值） |
| `to_question_id` | int64 | 目标问题 |
| `already_linked` | bool | `true` = 片段本就在目标，未发生任何写入 |
| `source_question_deleted` | bool | `true` = 移出后源问题为空，已删空壳；幂等命中时恒 `false` |
| `target_occurrence_count` | int | 操作后目标问题的片段总数（幂等命中时为当前值） |

**明确不做**：不改目标标题、摘要、目录、`category_source`；不把源目录追加给目标；不重算摘要（R-06 仍适用）；不触发 AI、不调用 `Matcher`；不新增 `question_relations`；不合并两个问题的其他片段（整体合并属 M2）。**关于 `merged_at` / `merge_score`**：relink 把 `merged_at` 置为当前时间、`merge_score` 置 `NULL`，因此片段重新获得「已归并」标记，`can_detach=true`，「移出该问题」入口继续可用（用户可以再移出，形成可逆的纠正链）。`merge_score` 为 NULL 只表示"这次是人工并入，没有模型分数"，不影响归属与日志审计。

错误：`10001`、`30001`（片段不存在或目标不是此前归属）、`30016`（片段不属于 `{id}`）、`30019`（源问题或原归属问题已不存在，撤销场景）、`20002`。

> **与 A-22 的关系**：A-22 把片段移出并新建问题；A-23 把片段并入一个**已存在**的问题。撤销移出 = A-23 指回原问题；"拆分"= 对同一问题逐条调用 A-22；M1 不提供批量拆分 UI（R-18）。

### 4.4 I-09 专章：`POST /conversations/sync` 语义

#### 4.4.1 请求

```
POST /api/v1/conversations/sync
Authorization: Bearer <token>
Idempotency-Key: <uuid-v4>          # 必填，≤64 字符；**每个批次一个**（一次采集动作切成多批时，每批各自一个 key）
Content-Type: application/json
```

```json
{
  "client_version": "0.1.0",
  "adapter_version": "ds-1.0.3",
  "collected_at": "2026-12-09T10:12:31+08:00",
  "conversation": {
    "platform": "deepseek",
    "platform_conversation_id": "a1b2c3d4-0000-0000-0000-000000000000",
    "title": "Gin 中间件与 GORM 关联查询",
    "url": "https://chat.deepseek.com/a/chat/s/a1b2c3d4",
    "is_deleted_on_platform": false
  },
  "messages": [
    {
      "client_index": 0,
      "role": "user",
      "content": "Gin 中间件是什么？",
      "content_format": "markdown",
      "platform_message_id": "m-1001",
      "message_time": "2026-11-20T09:00:00+08:00",
      "collected_at": "2026-12-09T10:12:30+08:00",
      "is_incomplete": false,
      "dom_locator": { "schema_version": 1, "platform": "deepseek", "adapter_version": "ds-1.0.3", "message_index": 0, "platform_message_id": "m-1001", "text_hash": "9c1f...", "collected_at": "2026-12-09T10:12:30+08:00" }
    }
  ],
  "options": { "create_split_job": true, "base_seq_no": 18 }
}
```

#### 4.4.2 字段级校验

| 字段 | 类型 | 必填 | 校验 | 失败码 |
| --- | --- | --- | --- | --- |
| `client_version` | string | 是 | ≤32，语义版本 | 10001 |
| `adapter_version` | string | 是 | ≤32 | 10001 |
| `collected_at` | string | 是 | RFC3339 | 10001 |
| `conversation.platform` | string | 是 | **必须 ∈ `{deepseek, doubao, kimi}`**（`platforms.code` 三行；**不看 `enabled`**，R-17）。M1 扩展只会传 `deepseek`，另两值用于契约与跨平台验收 | 10003 |
| `conversation.platform_conversation_id` | string | 是 | 1~191，非空白 | 10001 |
| `conversation.title` | string | 否 | ≤255；空则存 `''` | 10004 |
| `conversation.url` | string | 否 | ≤1024；若给则必须 `http(s)://` | 10001 |
| `conversation.is_deleted_on_platform` | bool | 否 | 默认 false | — |
| `messages` | array | 是 | 长度 **0~500**；`[]` 仅在会话已存在且只更新标题/URL 时允许（4.4.4 例外），其余空批 `30009` | **30009** |
| `messages[].client_index` | int | 是 | **会话内**从 0 起编号、严格递增、无重复；单批内按升序即可，**不要求连续**（增量/编辑批次可跳号） | 10001 |
| `messages[].role` | string | 是 | `user`/`assistant`/`system` | 10003 |
| `messages[].content` | string | 是 | 非空（`trim` 后）；**≤64KB** | 10004 |
| `messages[].content_format` | string | 否 | `text`/`markdown`，默认 `markdown` | 10003 |
| `messages[].platform_message_id` | string | 否 | ≤191；可为 null | 10004 |
| `messages[].message_time` | string | 否 | RFC3339；可为 null | 10001 |
| `messages[].collected_at` | string | 是 | RFC3339 | 10001 |
| `messages[].is_incomplete` | bool | 否 | 默认 false | — |
| `messages[].dom_locator` | object | 否 | 见 2.8.3；非法则忽略该字段（不拒整条） | — |
| `options.create_split_job` | bool | 否 | 默认 true | — |
| `options.base_seq_no` | int | 否 | ≥-1；**仅作提示**，不匹配时忽略 | — |

**拒绝粒度**：单条消息校验失败 → 该条进 `results[].status='rejected'`；`conversation` 级字段失败 → 整个请求 `4xx`，不落任何数据。

#### 4.4.3 幂等语义

| 场景 | 行为 |
| --- | --- |
| 同 `Idempotency-Key` + **相同** `request_hash`，24h 内 | **不重复处理**，原样返回首次的响应体（`data.idempotent_replay=true`），HTTP 200 |
| 同 `Idempotency-Key` + **不同** `request_hash` | `30010`，提示"幂等键被用于不同内容" |
| 同 `Idempotency-Key`，首次仍在处理中 | 返回 `429` + `30015`（`Retry-After: 2`） |
| 不同 Key，相同内容 | 按消息级去重 → `inserted=0, unchanged=N`，正常 200 |
| `Idempotency-Key` 缺失 | `10001` |
| `Idempotency-Key` 超过 24h 后重放 | 记录已清理 → 视为新请求（因消息级去重，结果仍幂等） |

`request_hash = sha256(canonical_json(body))`，canonical = 键排序、无空白、`messages` 保序。

#### 4.4.4 增量语义

| 项 | 规则 |
| --- | --- |
| 游标 | 响应 `data.cursor.max_seq_no`（本次落库后的最大 seq）；客户端下次可回传 `options.base_seq_no` |
| 增量判定 | 服务端**不信任** `base_seq_no`，一律按 `dedupe_key` 匹配。命中即视为已存在 |
| 已存在且 `content_hash` 相同 | `status='unchanged'`，**不更新 `updated_at`**（BR-3.3 要求） |
| 已存在但 `content_hash` 不同 | `status='updated'`，覆盖 `content/content_hash/char_count/edited_at`，seq 不变 |
| 新消息 | `status='inserted'`，seq 接在 `max_seq_no` 之后，按 `client_index` 顺序 |
| 空消息数组 | `30009`（`messages=[]` **仅当**会话已存在且标题/URL 有变化时允许；否则空批拒绝） |
| 只更新标题 | 同上；M1 允许 `messages` 为空**仅当** `conversation.title` 与库中不同 —— 见下方例外 |

> 例外：`messages=[]` 且会话已存在时，允许仅更新标题/URL（`inserted=0`），返回 `200`。这是 BR-3.6「会话改名」的唯一通道；不建 job。

#### 4.4.5 批量上限

| 限制 | 值 | 超限 |
| --- | --- | --- |
| 单次消息条数 | 500 | `30009`，扩展必须分批（PRD 7 章"超长会话 >1000 条分批"） |
| 单条正文 | 64KB（65536 字节，UTF-8） | 该条 `rejected` + `10004` |
| 请求体 | 8MB | `10006`，整请求拒绝 |
| 单会话消息总数 | 软上限 50000 条 | 超出仅告警日志，不拒绝 |

分批规则（扩展侧）：按 `client_index` 每 500 条切一批，且**同时受 8MB 请求体约束**（500 条 × 64KB 可能超 8MB，必须按字节再切）；**每批一个独立 Idempotency-Key**；失败批可单独重传，不影响已成功批。

#### 4.4.6 响应

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "conversation_id": 7,
    "conversation_created": false,
    "idempotent_replay": false,
    "batch": { "received": 120, "inserted": 5, "updated": 1, "unchanged": 114, "rejected": 0 },
    "results": [
      { "client_index": 115, "status": "inserted", "message_id": 903, "seq_no": 115 },
      { "client_index": 116, "status": "updated",  "message_id": 904, "seq_no": 116 },
      { "client_index": 117, "status": "unchanged","message_id": 905, "seq_no": 117 },
      { "client_index": 118, "status": "rejected", "error_code": 10004, "error_message": "消息内容过长" }
    ],
    "cursor": { "max_seq_no": 119, "last_message_at": "2026-12-09T10:10:00+08:00" },
    "split_job": { "id": 88, "status": "queued" },
    "conversation": { "id": 7, "title": "...", "message_count": 121, "sync_state": "partial" }
  },
  "request_id": "..."
}
```

**`results` 的大小控制**：只返回**非 `unchanged`** 的条目（inserted/updated/rejected）。全为 unchanged 时返回 `[]` 以减小响应体。`batch` 中的计数始终完整。

#### 4.4.7 部分失败

| 项 | 规则 |
| --- | --- |
| 事务边界 | **以"整批合法消息"为一个事务**：合法条目全部提交；单条拒绝不进入事务 |
| 失败不回滚 | 5 条 rejected 不影响 115 条落库（AC-25） |
| 失败项 | `results[].status='rejected'` + `error_code`；`message_id`/`seq_no` 为 null |
| `sync_state` | `rejected>0` → `partial`；`rejected=0` → `synced`；全部 rejected → `failed` |
| 失败项与拆分 | rejected 消息**不分配 seq**，因此不进入任何片段（AC-25："失败项未进入拆分"） |
| 重试 | 扩展用**新的** Idempotency-Key 重传失败项；服务端按 dedupe_key 命中已成功的不会重复 |
| 空洞 | rejected 消息会留下 seq 空洞（允许，见 2.8.1） |

#### 4.4.8 消息被编辑 / 重新生成

三条编辑路径都**只覆盖正文**，不新增消息、不改 seq、不保留版本（BR-3.4）。命中片段时 `occurrence.content_hash` 一律重算。

| 场景 | 识别 | 处理 | 副作用 |
| --- | --- | --- | --- |
| **① 用户编辑提问**（平台允许） | `dedupe_key` 命中，`content_hash` 变化，`role=user` | 覆盖正文，`edited_at=now` | 若落在某片段区间内（`start_seq_no ≤ seq ≤ end_seq_no`）：写 `occurrence.content_changed_at=now`；**重算 `content_hash`**；问题 `title_source != 'manual'` 时入队 `title_refresh`（`title_source='manual'` 时**同步入口直接拦下、不建任务**）；`question_content` 快照**不刷新**；摘要、关键词、目录、问题状态都不变 |
| **② AI 重新生成回答** | `dedupe_key` 命中（平台消息 ID 不变或同位置），`content_hash` 变化，`role=assistant` | 覆盖正文，`edited_at=now` | 若该消息是某片段的 `answer_message_id`：**刷新 `answer_preview` 快照**（BR-3.4"快照同步刷新"），同步重算 `answer_preview_char_count`/`answer_preview_truncated`/`answer_status`；重算问题的 `has_incomplete_occurrence`；写 `content_changed_at` 并**重算 `content_hash`**；**不重算标题**（标题只由提问变化触发）；**不重算摘要与关键词** |
| **③ 回答由不完整变完整** | 同 `dedupe_key`，`is_incomplete` 由 true→false | 覆盖正文 + `is_incomplete=0` | 刷新快照、`answer_status` 转 `complete`、重算 `has_incomplete_occurrence`（AC-27）；`content_hash` 重算；不重算标题与摘要 |
| 旧回答被删除（平台只保留最新） | 本次批次中某 `dedupe_key` 消失 | **M1 不删除本地消息**（避免误删） | 记日志；`is_platform_deleted` 仅作用于会话级 |
| seq 变化（平台重排序） | 同 `dedupe_key`，`client_index` 变了 | **忽略**，seq 以服务端为准 | 无 |

**标题刷新的输入与分支（`title_refresh`）。**

- **输入**：该片段区间内**当前**的首条 user 正文（实时读 `messages`，不是 `question_content` 快照）＋该片段**当前**的 `answer_preview`；各截断到 8000 rune；区间内无 user 消息时才回退到片段快照。**不聚合该问题其他片段的文本**。
- **单片段问题**（该问题仅有 1 条片段）：直接重新生成，刷新自动标题。
- **多片段问题**：先做**一次纯同题判定**，`Candidates` 只放该片段当前所属的问题；仅 `verdict=same` 且 `score ≥ 0.800` 且未降级时，用被编辑片段的最新提问刷新该问题的统一标题；`related`/`different`/`same<0.800`/降级/调用失败一律**保留旧标题**，不阻断编辑落库。
- **不归并**：只读 `verdict` 与 `score`，忽略 `target_question_id`，不调用 `decideMatch`、不迁移片段、不改片段归属与 `occurrence_count`、不写 `question_merge_logs`、不改 `merged_at`（例外条款见 5.9.1）。
- **人工标题三层保护**：同步入口不入队 → worker 执行前资格检查跳过 → 最终写入前 `SELECT ... FOR UPDATE` 锁问题行、再确认一次 `title_source`；任何一层命中人工标题都保留原值。

**`title_refresh` 的 `stats`（自由对象，v1.3.6 新增两键）：**

```json
{"title_refresh_candidates":1,
 "title_refresh_updated":1,
 "title_refresh_skipped":0,
 "title_refresh_failed":0,
 "title_refresh_divergent":0,
 "title_refresh_match_calls":1,
 "degraded":false}
```

| 键 | 含义 |
| --- | --- |
| `title_refresh_candidates` | 本次进入候选的问题数 |
| `title_refresh_updated` | 实际写入新标题的问题数 |
| `title_refresh_skipped` | 因人工标题或资格不符跳过的问题数 |
| `title_refresh_failed` | Enrich 报错、空标题、非法标题、返回片段数不为 1 的次数 |
| `title_refresh_divergent` | 多片段同题判定未通过（含分歧、低于阈值、降级、调用失败）而保留旧标题的次数 |
| `title_refresh_match_calls` | 实际发起的 Match 调用次数（单片段为 0） |
| `degraded` | **仅**表示 Match 报错或返回降级；Enrich 软失败只记 `title_refresh_failed`，不置 `degraded` |

终态：`title_refresh_updated > 0 → succeeded`，否则 `skipped`；数据库等技术异常按 2.7.2 重试，最终 `failed`。**任何终态都不写 D-05′ 兜底片段。** 该任务的 `prompt_version`/`skill_version` 记录 **enrich 阶段**版本（`enrich-1.0.0` / `1.0.0`），不是拆分阶段版本。

**为什么覆盖而不留版本**：PRD BR-3.4 明确"M1 不保留版本，避免预览歧义"。代价是无法回溯旧回答，登记为风险 RK-09（可接受，因为原始平台仍保留）。

#### 4.4.9 并发与冲突

| 场景 | 处理 |
| --- | --- |
| 两个标签页同时同步同一会话 | `uk_msg_seq` / `uk_msg_dedupe` 撞键 → 事务回滚 → 重读 `max_seq_no` 重试 1 次 → 仍冲突返回 `30011`（HTTP 409） |
| 同步与删除会话并发 | 删除持行锁；同步的 `conversation` 查询 `FOR UPDATE`，发现已删 → `30008` |
| 同步与 worker 并发 | worker 只读 `messages`；同步写新消息不影响已处理区间（job 的 `to_seq_no` 在入队时固定） |
| 重试风暴 | 同一 `(conversation_id, from_seq_no, to_seq_no)` 有 `uk_job_range`，重复入队被忽略 |
| 移出（A-22）与 worker 归并并发 | 两者都在事务内 `SELECT ... FOR UPDATE` 锁 `question_occurrences` 行；worker 归并前重读 `merged_at`，若已被移出则跳过该片段（不覆盖用户操作） |
| 移出与删除问题并发 | 删除持 `questions` 行锁；移出先锁片段再锁原问题，锁顺序固定（先 occurrence 后 question），避免死锁 |

### 4.5 问题检索（M1 替代方案，替代 M2 的语义检索）

#### 4.5.1 能力边界

| 能力 | M1 | M2 |
| --- | --- | --- |
| 问题标题/关键词子串匹配 | ✅ `GET /questions?q=` | 保留（作为语义检索的补召回） |
| 按目录（含子目录）过滤 | ✅ | 保留 |
| 按状态过滤 | ✅ | 保留 |
| 语义相似检索 | ❌ | `POST /questions/search`（保留路径与参数形态，见 4.5.4） |
| 消息正文全文检索 | ❌（M1.5） | ngram / 向量 |

#### 4.5.2 M1 实现（SQL 级）

```sql
-- 目录过滤（含子目录，用物化路径，避免递归 CTE）
SELECT q.* FROM questions q
WHERE q.user_id = ?
  AND EXISTS (
    SELECT 1 FROM question_categories qc
    JOIN categories c ON c.id = qc.category_id
    WHERE qc.question_id = q.id AND c.path LIKE CONCAT(?, '%')
  )
  AND (? = '' OR q.title LIKE CONCAT('%', ?, '%') OR q.keywords LIKE CONCAT('%', ?, '%'))
ORDER BY q.last_discussed_at DESC, q.id DESC
LIMIT ?;
```

| 决策 | 内容 |
| --- | --- |
| 匹配方式 | `LIKE '%kw%'`，依赖 `utf8mb4_0900_ai_ci`（大小写不敏感） |
| 关键词预处理 | trim、转小写、连续空白合并；**不做分词**（中文子串匹配不依赖分词） |
| 多关键词 | 空格分隔，**AND** 关系（全部命中） |
| 排序 | 不做相关性打分，一律 `last_discussed_at DESC`（PRD BR-9.1） |
| 性能 | 1000 问题、50 万消息规模下 `LIKE` 全表扫描约 10~30ms；`questions` 表行数在 M1 规模内（<10 万），可接受。超 10 万再考虑 ngram（M1.5） |
| 索引 | 无可用索引（前缀通配），依赖表小；如遇慢查询，改用 `ft_q_title`（ngram）并保持 API 不变 |

#### 4.5.3 与目录树计数的关系

- `question_count_with_children` 用 `categories.path LIKE '/1/%'` 聚合，**不用递归 CTE**（MySQL 8 支持 CTE，但 path 更快且实现更简单）。
- 目录节点计数在写入 `question_categories` 后由 service 增量维护（`UPDATE categories SET question_count = question_count ± 1`），不做触发器。

#### 4.5.4 M2 语义检索的替换契约（现在冻结形态，避免将来改前端）

```json
POST /api/v1/questions/search
{ "query": "Gin 中间件执行顺序", "limit": 20, "category_id": null, "min_score": 0.6 }
→ { "code": 0, "data": { "items": [ { "question_id": 12, "score": 0.87, "match_type": "semantic|keyword", "highlight": "..." } ] } }
```

M1 **不实现**该接口（返回 501 会破坏前端），而是让前端统一调用 `GET /questions?q=`；M2 上线时前端可切换到 `POST /questions/search`，字段名已对齐。

### 4.6 错误码全表

| code | HTTP | message（可直接展示） | 触发 |
| --- | --- | --- | --- |
| 0 | 200 | ok | — |
| 10001 | 400 | 请求参数不正确 | 校验失败（含 `details`） |
| 10002 | 400 | 请求格式无法解析 | JSON 语法错误 |
| 10003 | 400 | 不支持的取值 | 枚举/平台不在白名单；平台白名单固定 `deepseek` / `doubao` / `kimi`（R-17） |
| 10004 | 400 | 内容长度超出限制 | 字段超长 / 单条消息 >64KB |
| 10005 | 400 | 分页参数不正确 | 游标非法、page_size 越界 |
| 10006 | 413 | 请求内容过大 | >8MB |
| 20001 | 401 | 缺少访问令牌 | 无 `Authorization` |
| 20002 | 401 | 访问令牌不正确 | 校验失败（BR-10.2「去设置」） |
| 20003 | 403 | 来源不被允许 | CORS/Origin 不在白名单 |
| 30001 | 404 | 目标不存在 | 问题/目录不存在；**任务不存在用 `30012`**，不再用本码 |
| 30002 | 409 | 数据已被修改，请刷新后重试 | 乐观锁冲突 / 版本不匹配 |
| 30003 | 409 | 当前状态不允许该操作 | 状态机拦截 |
| 30004 | 400 | 目录层级超出限制 | >3 层，或移动到自身后代 |
| 30005 | 400 | 一个问题的目录数量超出限制 | >2 |
| 30006 | 409 | 已存在同名目录 | 同级重名 |
| 30007 | 400 | 系统目录不支持该操作 | 「未分类」删除/移动 |
| 30008 | 404 | 会话不存在或已被删除 | |
| 30009 | 400 | 单次同步的消息数量超出限制 | >500 |
| 30010 | 409 | 幂等键已被用于不同内容 | Idempotency-Key 复用 |
| 30011 | 409 | 消息顺序冲突，请重试 | seq 并发冲突 |
| 30012 | 404 | 任务不存在 | |
| 30013 | 409 | 任务当前不可重试 | A-19：状态为 `succeeded|skipped|canceled`（`queued|running` 走幂等，不报错）；**A-12：该会话没有可整理的消息**；前端按接口分流文案 |
| 30014 | 400 | 标题不符合要求 | 长度/字符校验 |
| 30015 | 429 | 上一次同步仍在处理中 | 同 Key 并发 |
| 30016 | 409 | 该片段不属于当前问题 | A-22 / A-23：片段**从来不是**路径中该问题的一部分（配错 `id`/`occurrence_id`，且无本案 detach 日志）；**重复移出不走此码**，返回 `200 + already_detached` |
| 30017 | 409 | 该片段无需移出 | `merged_at IS NULL`（本来不是归并来的）或原问题只有这一个片段 |
| 30018 | 422 | 该操作会产生空问题 | 防御：移出后原问题片段数为 0（正常路径已被 30017 拦截，不应触发） |
| 30019 | 409 | 原问题已不存在，无法完成该操作 | A-23：路径 `{id}` 的源问题已删，或撤销的目标（该片段此前的归属问题，有 `detach/relink` 日志）已删；前端应提示改为"并入其他问题" |
| 40001 | 502 | 模型服务暂时不可用 | 连接失败/5xx |
| 40002 | 504 | 模型服务响应超时 | 单次调用 >60s |
| 40003 | 502 | 问题整理结果无法解析 | 非法 JSON / 未通过 schema |
| 40004 | 502 | 问题整理结果不符合要求 | 12 条校验失败 |
| 40005 | 400 | 内容过长，超出模型上下文 | 单窗口 >12k 字且无法再切 |
| 40006 | 429 | 模型调用过于频繁 | 上游限流 |
| 40007 | 500 | 缺少必需的 AI 技能配置 | SKILL.md 缺失/版本不符 |
| 40008 | 503 | 模型连续失败，已暂停自动处理 | 熔断开启 |
| 50001 | 500 | 服务内部错误 | 未分类 panic |
| 50002 | 500 | 数据访问失败 | DB 错误（不暴露 SQL） |
| 50003 | 503 | 服务尚未就绪 | 迁移未完成 / DB 不可用 |

**命名规则（冻结）**：1xxxx=参数、2xxxx=鉴权、3xxxx=业务、4xxxx=AI、5xxxx=系统；新增码只能落在对应段位的**下一个空闲号**，且必须同时更新本表与 `internal/api/response/errors.go`。

> **v1.2 注**：任务书中建议的 `30015`（片段不属于该问题）在 v1.0 已被「上一次同步仍在处理中」占用，因此 detach 相关错误码顺延为 **30016 / 30017**（并补充防御性 `30018`）。前端按 `code` 分支，不依赖编号连续性。
> **v1.3 注**：新增 **`30019`** 只用于 A-23 的「源问题已不存在」；它与 `30001`（目标/片段不存在）**不能混用**——`30019` 让前端能区分"撤销目标没了"并改成并入其他问题。
> **v1.3.4 注（`30013` 文案分流）**：`30013` 的通用展示文案「任务当前不可重试」与专用语义并存——A-12 表示「该会话没有可整理的消息」，A-19 表示「当前状态不可重试」。**前端按接口分流文案，不按 `code` 猜语义**；错误码定义本身不变。

**v1.2 新增字段的兼容说明（不构成破坏性变更）**：

| 接口 | 新增 | 兼容性 |
| --- | --- | --- |
| `GET /questions`（A-08） | `summary`、`merged_occurrence_count` | 追加字段，旧客户端忽略即可 |
| `GET /questions/{id}`（A-09） | `summary`（由 `null` 变为有值）、`occurrences[].merged_at`、`merge_score`、`can_detach` | 新字段可选；`summary` 值域扩大但对旧客户端只是"多了内容" |
| `POST .../detach`（A-22） | 新接口 | 旧客户端不调用即无影响 |

---

## 5. 核心数据结构与 AI 结果契约

### 5.1 契约分层（谁校验什么）

| 层 | 位置 | 职责 | 失败后 |
| --- | --- | --- | --- |
| 提示层 | `skills/*/SKILL.md` | 告诉模型"怎么拆、怎么判同题、输出什么格式" | — |
| 解析层 | `internal/ai/schema/parse.go` | 容错 JSON（去掉代码块包裹、取首个平衡 `{}`、去尾随逗号） | 重试 1 次（附修复提示） |
| 结构层 | `internal/ai/schema/{split,match,title,classify}.go::Validate` | 字段类型、区间合法性、覆盖完整性（**12 条**）、判定枚举与分数范围 | 重试；仍失败 → 降级 |
| 归并层 | `internal/service/question/merge.go` | 阈值判定、人工值保护、**平台无关**（不做平台过滤）、只改 `question_id` | 跳过归并（该片段独立成问题） |
| 业务层 | `internal/service/question/assemble.go` | 与 DB 对齐：消息存在性、角色、目录归属、重复标题 | 跳过该项（partial），不整批失败 |
| 落库层 | repository | 唯一键、长度、事务 | 回滚该事务，job 置 failed |

**边界**：`ai` 包只保证"语法 + 结构"合法；"这段区间里真的是 user 消息吗"由 service 用 SQL 复核。两者都过才算有效，避免模型幻觉把边界指到不存在的 seq。

### 5.2 问题拆分输出 schema（`split-1.0`）

```json
{
  "schema_version": "1.0",
  "range": { "start_seq_no": 0, "end_seq_no": 39 },
  "segments": [
    {
      "segment_index": 0,
      "start_seq_no": 0,
      "end_seq_no": 6,
      "anchor_user_seq_no": 0,
      "answer_seq_no": 6,
      "extends_previous_segment": false,
      "topic_key": "gin-middleware-execution",
      "intent": "compare",
      "title_hint": "Gin 中间件 Next 与 Abort 的执行差异",
      "confidence": 0.86,
      "is_incomplete_answer": false
    }
  ],
  "notes": null
}
```

| 字段 | 类型 | 必填 | 约束 | 说明 |
| --- | --- | --- | --- | --- |
| `schema_version` | string | 是 | 必须 `"1.0"` | 版本不符 → `40003` |
| `range.start_seq_no` | int | 是 | 必须等于请求窗口首条 seq | 防止模型截断输入 |
| `range.end_seq_no` | int | 是 | 必须等于请求窗口末条 seq | |
| `segments` | array | 是 | 1~40 条 | 0 条 → `40004` |
| `segments[].segment_index` | int | 是 | 0 起连续递增 | |
| `segments[].start_seq_no` | int | 是 | 落在 `range` 内 | 必须指向 `role=user` 的消息 |
| `segments[].end_seq_no` | int | 是 | `≥ start_seq_no`，落在 `range` 内 | |
| `segments[].anchor_user_seq_no` | int | 是 | `= start_seq_no`（M1 强制） | 片段首条即问题首问 |
| `segments[].answer_seq_no` | int | 是 | `-1` 或落在区间内的 assistant | 代表回答 |
| `segments[].extends_previous_segment` | bool | 是 | 仅第 0 个可为 true | 增量时表示"延续上一片段" |
| `segments[].topic_key` | string | 是 | 2~64，`[a-z0-9-]` | 仅供参考，不入库为键 |
| `segments[].intent` | string | 是 | `concept|howto|why|compare|debug|other` | |
| `segments[].title_hint` | string | 是 | 4~40 rune，可空串 | 仅提示，正式标题由 title 阶段产出 |
| `segments[].confidence` | number | 是 | 0~1 | <0.5 记日志，不影响落库 |
| `segments[].is_incomplete_answer` | bool | 是 | — | 模型自评；**AI 解析后即丢弃，不写入 `Segment`**。`answer_status` 由 service 按 BR-4.5 用片段内消息复核，`Segment` 不为此增字段 |
| `notes` | string? | 否 | ≤500 | 模型说明，仅日志 |

**消息边界语义（I-06 核心）**：

1. 边界**只能落在消息之间**，以 `seq_no` 表达，不使用平台消息 ID（可能缺失）。
2. `start_seq_no` 必须是 **user 消息**；`end_seq_no` 必须是**该问题最后一条 assistant 回复**（若区间内无 assistant，则等于最后一条 user）。
3. 片段**连续、不重叠、不遗漏**：`segments[i].end_seq_no + 1 == segments[i+1].start_seq_no`，且首段 `start == range.start`、末段 `end == range.end`。**例外（前置 assistant 上下文）**：窗口以 assistant 开头时，首段 `start_seq_no` 取窗口内第一条 user 的 `seq`（此时 `> range.start`），`range.start` 处的前置 assistant 只作上下文并入首段；V5 按此例外放行，其余段仍须连续。
4. 一条 user 消息内含多个领域 → **不切分**（BR-4.2 最后一行）。
5. 会话首条若是 assistant（异常页面），归入第一个片段（`start_seq_no` 仍取其后首个 user，服务端向前补齐 `start_message_id`）。窗口内没有任何 user 时**不调用模型**，按下表跳过；该情形与 V8「每段 start 必须是 user」不冲突，因为没有片段可校验。

**无法拆分兜底**：

| 情况 | 输出 | 服务端处理 |
| --- | --- | --- |
| 模型判定"整段只有一个问题" | `segments` 长度 1，覆盖全窗口 | 正常落库，1 问题 1 片段 |
| 模型返回空 `segments` | 视为非法 → `40004` | 重试 1 次；仍失败 → D-05′ |
| 窗口内无 user 消息 | 不调用模型，直接跳过 | `skipped`，不建片段 |
| 消息全为占位（`[图片]`） | 模型返回单片段 | 落库但标题走 BR-5.7 第 3 级兜底 |

### 5.3 增量拆分规则（I-06）

#### 5.3.1 输入构造

```
已确认片段（已落库）：occ[0..n]，最后一片段 end_seq_no = E
新增消息：E+1 .. max_seq_no
窗口 = [max(E-1, 0) .. max_seq_no] 的最后 ≤40 条、≤12k 字
      （E-1、E 作为上下文，2 条重叠）
TailContext = 最后一片段的首条 user 消息 + 末条 assistant 消息（各截 500 字）
```

#### 5.3.2 判定与落库

| 模型返回 | 服务端动作 |
| --- | --- |
| 第 0 段 `extends_previous_segment=true` 且 `start_seq_no <= E` | **延伸**最后一片段：`end_seq_no`/`end_message_id` 更新；`answer_message_id` 与 `answer_preview` 刷新；`question.last_discussed_at` 更新；若 `title_source != 'manual'` → 入队 `title_refresh` |
| 第 0 段 `extends_previous_segment=false` 且 `start_seq_no == E+1` | **新建**片段，可能挂到同会话已有问题（同 `topic_key` 且标题相似）或新建问题 |
| 第 0 段 `start_seq_no > E+1` | 中间消息缺失 → `40004`（不允许留洞）；重试后仍如此 → 把 `[E+1, start-1]` 追加到上一片段尾部并记警告 |
| 会话无任何已确认片段（首次或 resplit） | 全量拆分，`from_seq_no=0` |

#### 5.3.3 不重跑已确认片段

**硬规则**：增量 job 的 `from_seq_no = E+1`，worker 只允许 `INSERT` 新片段或 `UPDATE` 最后一片段的边界，**不得删除或重建** `start_seq_no < E` 的任何片段。这条规则是 BR-3.7「已存在片段不重排、不合并」的唯一实现方式。

例外（全量重跑）：仅 `job_type='resplit'` 允许删除重建，且必须保留 `title_source='manual'` 或 `category_source='manual'` 的问题（BR-4.7）。

#### 5.3.4 跨窗口续拆

单会话新增消息 > 40 条时，worker 循环切窗口：每次处理后 `E` 前移，直到覆盖 `to_seq_no`。每个窗口一个独立 job 记录（`from/to` 不同，`uk_job_range` 允许），但**同一会话同一时刻只允许一个 running job**（`idx_job_conv` + 行锁会话）。

### 5.4 标题、摘要与分类输出 schema（`enrich-1.0`）

一次调用同时产出标题、摘要与分类，减少往返（共享同一份片段上下文）。v1.2 起摘要为 M1 必交付项（R-02）。

```json
{
  "schema_version": "1.0",
  "items": [
    {
      "segment_index": 0,
      "title": "Gin 中间件 Next 与 Abort 的执行差异",
      "keywords": ["gin", "中间件", "next", "abort"],
      "summary": "对比两者对后续处理器的控制方式。",
      "intent": "compare",
      "category_ids": [3],
      "new_categories": [
        { "name": "Gin", "parent_id": 1, "reason": "现有目录中无 Go 框架子类" }
      ],
      "confidence": 0.82,
      "fallback": null
    }
  ]
}
```

| 字段 | 类型 | 必填 | 约束 |
| --- | --- | --- | --- |
| `items[].segment_index` | int | 是 | 必须与请求中的片段一一对应，不重不漏 |
| `items[].title` | string | 是 | 4~40 rune；汉字 ≥4；不以"如何/怎么/请问/帮我/我想"开头；不含 `？`/`?`；非纯数字；非模型原始输出片段 |
| `items[].keywords` | string[] | 是 | 3~8 个；每个 1~32 rune；小写；不含空格 |
| `items[].summary` | string | 是 | v1.2：**M1 必产出**；≤200 rune（PRD BR-12）；不臆造、不复制超长原文、不与回答矛盾；无内容时返回空串（服务端回退问题首句） |
| `items[].intent` | string | 是 | 同 5.2 |
| `items[].category_ids` | int[] | 是 | 0~2 个；必须存在于请求传入的 `CategoryTree`；层级 ≤3 |
| `items[].new_categories` | object[] | 否 | 0~3 个（整个 job 内合计 ≤3，BR-6.5）；`name` 2~12 字符无标点；`parent_id` 必须存在于树中或 0 |
| `items[].confidence` | number | 是 | 0~1 |
| `items[].fallback` | string? | 否 | `"uncategorized"` 表示模型自认无法归类 |

**分类硬规则（服务端强制，不信模型）**：
1. `category_ids` 与 `new_categories` 合计映射后 ≤2（超出截断，保留前 2）。
2. `new_categories` 超过配额 → 全部丢弃，进「未分类」，并置 `data.needs_attention`。
3. `new_categories.name` 与现有目录同名/同义（`name_norm` 相同）→ 复用现有目录，不新建。
4. `parent_id` 指向 level 3 → 降级挂到 level 2（不允许建第 4 层）。
5. 单个问题不得触发新建目录（BR-6.5 第 4 条）：`new_categories` 只在**同批 ≥2 个问题**命中同一 `name` 时才真正创建；否则丢弃。
6. 结果为空 → 挂「未分类」，`category_source='auto'`。

**摘要硬规则（服务端强制，对应 PRD BR-12 / AC-29 / AC-30）**：

| # | 规则 | 兜底 |
| --- | --- | --- |
| 1 | 长度：去掉首尾空白后 **1~200 rune**；超过 200 → 截断到最近的句末，不截断代码/公式 | 截断 |
| 2 | 不得为空；模型返回空串 → 取 `question_content` 首句（≤60 rune） | 首句回退 |
| 3 | 不得与回答矛盾、不得编造未出现的信息（AC-30 人工评分） | 测试判定，不自动修 |
| 4 | 不得整段复制回答（与 `answer_preview` 前 120 rune 完全相同 → 视为搬运，改取问题首句） | 首句回退 |
| 5 | 摘要与标题解耦：用户改标题**不触发**摘要重算；改分类也不触发 | — |
| 6 | **重算时机（R-06 定稿，v1.3.6 修订）**：仅①该问题**首次生成**；②摘要为空时补写。**代表回答被覆盖（编辑/重新生成）不重算**；归并**不重算**（目标摘要为空时仅"补空"取新片段摘要）；移出不重算（新问题继承摘要，原问题不变）；改标题/改分类不重算 | 见 RK-13 |

### 5.5 Go 侧校验清单（12 条，`internal/ai/schema/split.go::Validate`）

| # | 校验 | 失败码 | 处置 |
| --- | --- | --- | --- |
| V1 | `schema_version == "1.0"` | 40003 | 重试 1 次 → 降级 |
| V2 | `range.start/end` 与请求窗口一致 | 40003 | 同上 |
| V3 | `1 <= len(segments) <= 40` | 40004 | 同上 |
| V4 | `segment_index` 从 0 连续递增 | 40004 | 同上 |
| V5 | `segments[0].start == range.start` 且 末段 `end == range.end`（窗口以 assistant 开头时，首段允许取第一条 user 的 seq，见 5.2 边界语义第 3 条例外） | 40004 | 同上 |
| V6 | 相邻段满足 `prev.end + 1 == next.start`（无洞、无重叠） | 40004 | 同上 |
| V7 | 每段 `start <= end` 且都在 `range` 内 | 40004 | 同上 |
| V8 | 每段 `start` 指向的消息 `role=user`（service 复核） | 40004 | 重试 → 降级 |
| V9 | `anchor_user_seq_no == start_seq_no` | 40004 | 归一化修正（不重试） |
| V10 | `answer_seq_no == -1` 或落在段内且为 assistant（service 复核） | 40004 | 置 -1，继续 |
| V11 | `extends_previous_segment=true` 只允许出现在第 0 段 | 40004 | 置 false，继续 |
| V12 | 段数 < 窗口消息数（BR-4.6：不允许"每条消息一个问题"）；**仅窗口消息数 ≥ 2 时适用** | 40004 | 重试 → 降级 |

**V12 适用条件**：窗口只有 1 条消息时 V12 不适用（否则 `1 >= 1` 恒失败），直接按通过处理，不计 `normalized`。**V8 与 V5 例外不冲突**：窗口以 assistant 开头时首段起点仍是 user 消息，V8 照常校验；窗口内无 user 时不产生片段、不进入校验。

**归一化优先于重试**：V9/V10/V11 属于可安全修正的偏差，直接修正并记 `stats.normalized++`；V1~V8、V12 属于结构性错误，必须重试。

### 5.6 重试与降级策略

| 层 | 策略 |
| --- | --- |
| HTTP 调用 | 超时 60s（`context`）；网络错误/5xx 重试 2 次，退避 2s/8s；429 读 `Retry-After` |
| JSON 解析 | 容错解析；失败 → 追加修复提示重试 1 次（总计 ≤2 次调用） |
| 结构校验 | 失败 → 换"更严格提示 + 上次错误原因"重试 1 次 |
| 业务复核 | 单片段复核失败 → 丢弃该片段并合并到相邻片段（不整批失败）；全部失败 → 降级 |
| 重试总量 | 单 job ≤3 次模型调用；超限 `failed` |
| 降级 D-05′ | 整会话 1 片段：`start=0`、`end=max_seq_no`、`answer=最后一条 assistant`、`title=会话标题`（空则"未命名会话 · 日期"）、目录=「未分类」、`questions.status='needs_retry'`、`source='fallback'` |
| 降级触发 | 40001/40002/40003/40004/40005/40007、熔断 |
| 熔断 | 连续 3 job 失败 → worker `paused` 5min，`/health/ready` 报 `worker=paused`，BR-10.2 文案「问题整理暂时不可用」 |
| 不可重试的失败 | `30008`（会话已删）→ `canceled`；`40005` 且窗口只有 1 条 → 截断正文送模型（保留原文），不算失败 |
| 归并判定失败 | 见 5.9.4：一律降为 `different`（该片段独立成问题），**不阻断落库**、不改 job 状态 |

### 5.7 提示与上下文预算

| 项 | 值 | 说明 |
| --- | --- | --- |
| 单窗口消息数 | ≤40 | 超过则切窗口 |
| 单窗口字符数 | ≤12000 rune | 超出则按消息边界二分 |
| 重叠上下文 | 2 条 | 帮助模型判断"是否延续" |
| 单条消息送入上限 | 8000 rune | 超出截断并标注 `[后文截断]`，原文仍完整入库 |
| 输出 token | ≤2000 | 40 段 × ~40 token 足够 |
| 温度 | 0~0.2 | 结构化任务，越低越稳 |
| 模型 | `deepseek-chat`（可配） | 记录到 `split_jobs.model` |
| 归并候选数 | ≤10 | 每候选只送「标题（≤60 rune）+ 摘要（≤120 rune）+ 关键词」，不送全文 |
| 归并单次超时 | 30s | 超时 → `different`（5.9.4） |

### 5.8 版本管理（AC 要求"换模型需重跑"）

三个版本号必须同时写入 `split_jobs`：

| 版本 | 来源 | 变更时机 |
| --- | --- | --- |
| `skill_version` | `SKILL.md` front-matter `version` | 提示词语义变化 |
| `prompt_version` | `internal/ai/prompt/*.go` 常量 | 组装逻辑变化 |
| `model` + `provider` | 配置 | 换模型/换服务商 |
| `matcher_version` | `duplicate-detection/SKILL.md` 的 `version` + 阈值 | 阈值或判定提示词变化（**v1.2 新增**） |

`stats` 中记录 `tokens_in/tokens_out/normalized/degraded`，v1.2 追加 `match_candidates/match_same/match_related/match_different/match_degraded`，v1.3.6 追加 `title_refresh_*` 六键（详见 4.4.8/A-17）。测试报告引用 `job.id` 即可复现（PRD 8.1 要求）；归并质量报告另引用 `question_merge_logs` 的时间区间。

**`title_refresh` 的版本口径（v1.3.6）**：该任务只调用 Enrich 与（多片段时）Match，`prompt_version`/`skill_version` 记录 **enrich 阶段**版本（当前 `enrich-1.0.0` / `1.0.0`）；`matcher_version` 只写在真实归并任务的 `stats` 里，`title_refresh` 不把它当作版本字段。`split`/`resplit` 仍记录 `seg-1.2.0` / `1.2.0`。

### 5.9 归并判定契约（Matcher / `duplicate-detection`，v1.2）

#### 5.9.1 判定流程与阈值

```
新片段（非 extends_previous）落库前：
  ① service 召回：同用户 + deleted 不存在 + status='ready'（**不按平台过滤**，R-17）
       召回信号 = 标题/摘要/关键词与片段的字符重叠（LIKE + 关键词交集）
       取 Top 10（按重叠分降序，同分按 last_discussed_at 降序）
  ② ai.Matcher.Match(片段文本, 候选列表) → {verdict, target_question_id, score}
  ③ service 应用：
       same     且 score ≥ 0.800 且 目标 title_source != 'manual' → 归并
       same     且 score ≥ 0.800 但 目标 title_source == 'manual' → 仍归并，但保留目标标题/目录（PRD BR-11.6）
       same     但 0.600 ≤ score < 0.800 → 降为 related（灰区不合并）
       related  → 写 question_relations(relation_type='related')，不合并
       different→ 新建问题
```

| 阈值 | 值 | 可配置 | 依据 |
| --- | --- | --- | --- |
| 候选召回数 | 10 | 是（`max_candidates`） | `06` 9.2-2 |
| 自动归并线 | **0.800** | 是（`merge_threshold`） | `06` 9.2-3、PRD BR-11.3 |
| 相关线 | **0.600** | 是（`related_threshold`） | 本文定义（PRD 未给，用于灰区处理） |
| 源问题人工值 | **不归并**（降 related） | 否 | PRD BR-11.6（比 06 9.2-4 更严，见 0.2 第 9 条） |
| 目标问题人工值 | 可归并，保留目标标题/目录 | 否 | PRD BR-11.6 |
| 平台 | **不参与过滤**：候选可为任意平台，判定输入不含平台字段 | 否 | R-17（v1.3 起取代「必须同平台」） |
| 判定时机 | 仅新片段落库时一次 | 否 | `06` 9.2-4；已归并片段不重复判定 |

**例外：`title_refresh` 的同题探针（v1.3.6 显式条款，M5 不适用）。**

编辑消息后刷新标题时，`title_refresh` **复用同一 `Matcher` 契约**做一次"该片段是否仍属于当前问题"的判定，但与上面的归并流程有四处明确差别：

| 项 | 真实归并（新片段落库） | `title_refresh` 同题探针 |
| --- | --- | --- |
| 候选集 | Top 10，**排除当前片段所属问题** | **只有 1 个候选：该片段当前所属问题** |
| `target_question_id` | 必填且必须在候选内（M3），且不能是当前问题（M5） | **忽略**，不读取、不校验、不据此选目标 |
| 判定用途 | `decideMatch` 决定归并/降级/新建 | 只判断"同题"或"不同题"，不进入归并 |
| 通过条件 | `same` 且 ≥0.800 | `same` 且 ≥0.800 且未 `Degraded` 且调用成功 |

硬约束：

1. **不调用 `decideMatch`**，不执行任何归并分支，不迁移片段、不改 `question_id`、不改 `occurrence_count`、不写 `question_merge_logs`、不写 `merged_at`、不写 `question_relations`。
2. **只读 `verdict` 与 `score`**（及是否降级），不把 `title_refresh` 的判定结果当作归并证据复用。
3. **M5「候选排除自身」只约束真实归并**；`title_refresh` 把当前问题作为唯一候选是**已批准的例外**，不视为自环，也不修改 M5 的校验代码语义。
4. 该探针的候选不额外要求 `status='ready'`（编辑发生时该问题可能正处于处理中），但只允许读，不允许借此改状态。
5. 探针失败（超时、非法结构、降级）**只影响标题**：保留旧标题、计入 `title_refresh_divergent`/`degraded`，不影响消息编辑已落库的结果，也不触发重试以外的任何动作。

> 口径来源：批次 A / N-D01-3 决策 M（2026-12-19）；实现见 `internal/service/job/title_refresh.go` 的 `titleRefreshSameTopic`。

#### 5.9.2 判定输出 schema（`match-1.0`）

`match-1.0` 三档（v1.3.4 明示）：`same` **≥0.800**、`related` **0.600~0.799**、`different` **<0.600**；判定字段、schema 与下方 6 条校验均不变。

```json
{
  "schema_version": "1.0",
  "verdict": "same",
  "target_question_id": 12,
  "score": 0.873,
  "reason": "两者都在问 Next 与 Abort 对中间件链的控制差异，答案可互补",
  "signals": { "object_match": true, "intent_match": true, "answer_complementary": true }
}
```

| 字段 | 类型 | 必填 | 校验 |
| --- | --- | --- | --- |
| `schema_version` | string | 是 | `"1.0"` |
| `verdict` | string | 是 | `same` / `related` / `different` |
| `target_question_id` | int | 条件 | `same`/`related` 必填，且必须∈候选列表；`different` 必须为 0 或省略 |
| `score` | number | 是 | 0~1；`same` 但 <0.8 时服务端降为 related |
| `reason` | string? | 否 | ≤200，仅日志 |
| `signals` | object? | 否 | 三个布尔，供调试，不入库 |

> **R-17：本 schema 不含 `platform` 字段**（候选、源片段、判定输入都不带平台）。平台只用于结果展示与验收统计：归并后由 `occurrence.conversation_id` 推导每条答案的平台，**绝不参与 verdict 或 score**。若模型输出里出现平台字段，按未知字段忽略（不报错、不影响 6 条校验）。

Go 校验（`schema/match.go::Validate`，**6 条**）：

| # | 校验 | 失败处置 |
| --- | --- | --- |
| M1 | `schema_version == "1.0"` | 重试 1 次 → `degraded` |
| M2 | `verdict ∈ {same, related, different}` | 同上 |
| M3 | `target_question_id` 在候选集内（`same`/`related`） | 视为 `different` + 记日志 |
| M4 | `score ∈ [0,1]` | 钳制到边界并记 `stats` |
| M5 | `target_question_id != 当前片段所属问题`（防自环） | 视为 `different` |
| M6 | 候选为空时 `verdict == different` | 强制 `different` |

> **`title_refresh` 探针对校验的适用（v1.3.6）**：M1/M2/M4/M6 照常适用；**M3 与 M5 不适用**，因为该探针忽略 `target_question_id`，只取 `verdict`/`score`/是否降级，且候选本就是当前所属问题。实现上不得为了通过校验而伪造 `target_question_id`，也不得让 M5 把探针结果判成 `different` 后误当"不同题"。M5 仍然只约束真实归并路径（5.9.1 例外条款）。

#### 5.9.3 归并执行（service 侧，不由 AI 做）

| 步骤 | 动作 |
| --- | --- |
| 1 | 锁片段行（`FOR UPDATE`），重读 `merged_at`；若已被人工移出则跳过（用户操作优先） |
| 2 | `UPDATE question_occurrences SET question_id = 目标, merged_at = now(), merge_score = ? WHERE id = ?` |
| 3 | `UPDATE questions`：目标 `occurrence_count += 1`、`last_discussed_at = GREATEST(现值, 片段时间)`、`has_incomplete_occurrence` 重算；**`summary` 默认不动**，仅当目标 `summary` 为空时写入新片段的摘要（**R-06：M1 归并后不重算摘要**） |
| 4 | 源问题 `occurrence_count -= 1`；若为 0（不应发生）则删除空壳问题 |
| 5 | `INSERT question_merge_logs(action='merge', actor='auto', score=?)` |
| 6 | **不修改**：目标 `title`、`question_categories`、`conversation_id`、seq 区间、`messages`；**A-23 重新关联同样不动这些**（只改 `question_id`） |

**摘要规则（R-06 定稿，取代 v1.2 的模糊表述）**：

| 场景 | 动作 |
| --- | --- |
| 目标问题已有 `summary` | **不重算、不覆盖**（归并只改归属与时间） |
| 目标问题 `summary` 为 NULL/空串 | 用新片段的 `summary` 填充（等价于"补空"，不是重算） |
| 移出（A-22） | 新问题继承原摘要；**原问题摘要不变** |
| 重新关联（A-23） | 目标摘要**不变**（不补、不重算、不合并）；源问题若未删，摘要也不变 |
| 代表回答被覆盖（BR-3.4） | **不重算**：只刷新片段预览、长度、截断与回答不完整标记（v1.3.6 与 D-01/N-D01-3 实现对齐） |
| 用户编辑提问 | **不重算**；标题按 4.4.8 单独处理，与摘要互不触发 |
| 用户改标题 / 改分类 | **不触发**摘要重算 |

已知限制：归并后摘要可能只描述首个片段，登记为 RK-13；AC-30 抽样**排除已归并问题**（R-06）。

#### 5.9.4 召回与判定的降级

| 失败 | 行为 | 用户影响 |
| --- | --- | --- |
| 召回 SQL 超时 | 候选为空 → 直接 `different` | 多一个问题，可手工改分类 |
| `Matcher` 超时（>30s） | `different` + `degraded=true` | 无 |
| 非法 JSON / 校验失败 | 重试 1 次 → `different` | 无 |
| 归并事务失败 | job 重试；仍失败则 `different` | 无 |
| 目标问题在事务中被删除 | 跳过归并，`different` | 无 |

**硬约束**：任何归并失败**都不得**阻断片段落库（AC-31 的"同义归并率"是质量指标，不是可用性指标）。

---

## 6. 技术风险与跨模块依赖（前 8 项）

| # | 风险 | 影响 | 概率 | 缓解 | 编码前定稿 |
| --- | --- | --- | --- | --- | --- |
| **RK-01** | **拆分准确率不达标**（AC-06 要求 IoU≥0.8 命中率 ≥75%） | M1 核心价值不成立；M1 无合并/拆分可补救 | 高 | ①契约先冻结（5.2/5.3）；②黄金样本 20 会话先行（测试负责）；③窗口 ≤40 条 + 2 条重叠；④`confidence<0.5` 的片段在详情页标"低置信"（不阻断）；⑤先跑 5 个真实会话做可行性验证再写业务代码 | **是（S-01~S-03）** |
| **RK-02** | **无平台消息 ID 时去重错乱**，导致重复行或误合并 | AC-04 直接不过；预览出现重复片段 | 中 | ①`dedupe_key` 双策略（2.8.2）；②`uk_msg_dedupe` + `uk_msg_seq` 双唯一键；③跨批次同内容只保留一条并记 `stats`；④已在 2.8.2 明示"可接受的近似" | **是（T-01/T-02/T-03）** |
| **RK-03** | **DeepSeek 页面改版 / 虚拟滚动**导致漏采或读到 0 条 | AC-01/AC-02 不过；用户以为数据丢了 | 高 | ①选择器表版本化（`ds-1.0.x`）+ 多候选选择器；②读到 0 条**不写库**、报 `BR-10.2` 文案；③采集前校验"至少有 1 条 user + 1 条 assistant"；④`adapter_version` 上报，前端可提示"适配器可能过期" | **是（M-01 中的适配器契约）** |
| **RK-04** | **异步任务与 Web 状态不一致**（僵尸任务、永远"处理中"） | 用户不知道是否还要等；AC-15 不过 | 中 | ①租约 120s + 30s 续租 + 过期回收（2.7.2）；②`/overview` 5s 轮询且 `processing=0` 即停；③超时即 `failed` 并降级；④`can_retry` 显式返回 | **是（T-08、A-17~A-20）** |
| **RK-05** | **长会话超上下文**，分块切断问题导致边界错乱 | 长会话拆分质量崩塌；AC-02/AC-06 不过 | 中 | ①窗口 ≤40 条/12k 字，按消息边界切；②跨窗口续拆用 `E` 推进（5.3.4）；③超长单条截断送模型但原文入库；④>1000 条会话分批同步 + 多 job（PRD 7 章） | **是（S-06 分块规则）** |
| **RK-06** | **自动建目录膨胀 / 同义目录**（"Go"与"Golang"并存） | 目录树不可用；AC-14 不过 | 中 | ①单 job ≤3、单日 ≤10（BR-6.5）；②`name_norm` 查重 + 同义词表（M1 硬编码 10 组常见同义）；③同批 ≥2 问题才建；④`source='auto'` 可追溯，UI 支持批量清理（M1 只给单条删） | **是（S-05、A-14）** |
| **RK-07** | **单 Token 鉴权 + 本地端口**：token 泄露即全量数据暴露；误绑 `0.0.0.0` 开放局域网 | 隐私事故 | 中 | ①默认 `127.0.0.1`；②token 只在 Options/Background，Content Script 不可读；③`Origin` 白名单（`20003`）；④启动日志显式打印绑定地址；⑤`config.yaml` 进 `.gitignore`，`config.example.yaml` 不含真实值 | **是（A-03 鉴权约定）** |
| **RK-08** | **预览保真**：Markdown 渲染差异、代码块/表格被破坏、600 字截断位置错误 | AC-16/AC-17 不过；核心体验受损 | 中 | ①快照存**原文**不加工（BR-8.2）；②前端统一 `react-markdown + remark-gfm`，禁用 HTML 直出（安全）；③折叠按**块级节点**计算，不在代码块/表格内部截断（BR-8.5）；④AC-16 用逐字 diff 校验 | 否（可在 M1 内迭代，但渲染器选型需先定） |

**v1.2 新增风险（R-05 自动归并 / R-02 摘要）**：

| # | 风险 | 影响 | 概率 | 缓解 | 编码前定稿 |
| --- | --- | --- | --- | --- | --- |
| **RK-12** | **误并不可逆**：两个不同问题被并成一个，用户看到的是错的历史答案 | AC-32 不过；信任受损 | 中 | ①阈值 0.800 且只在 `same` 时并（宁漏不误）；②目标/源人工值规则保护（5.9.1）；③**移出讨论**兜底，一条片段一撤即独立（A-22）；④全量写 `question_merge_logs`，可审计；⑤测试用 100 对验误并率 ≤5%，超线阻断 | **是（S-09 / A-17）** |
| **RK-13** | **归并后摘要不刷新**：目标摘要只描述首个片段，与新并入的片段不符 | 列表摘要与内容不匹配；AC-30 可能不过 | 中高 | ①M1 策略：目标摘要存在时**不重算**（避免每次归并调模型）；②在 `questions.updated_at` 上留痕，M1.5 加"归并后异步刷新摘要"；③测试 AC-30 的抽样**排除**已归并问题，或单列口径 | **否（但需在测试口径中写明）** |
| **RK-14** | **关键词召回漏召**：同义改写的同题（"Next 和 Abort 区别" vs "这两个中间件方法差异"）召不回来 | 同义归并率 <70%，AC-31 不过 | 高 | ①召回用「标题 + 摘要 + 关键词」三重 LIKE + 关键词交集，不只标题；②`06` 9.2-2 已把"召回率不足"登记为 M2 向量化解决；③M1 验收线定 70% 而非 90% | **否（阈值已定，召回实现需先验证）** |

**次级风险（不阻塞编码，登记观察）**：

| # | 风险 | 说明 |
| --- | --- | --- |
| RK-09 | 消息编辑覆盖旧回答，无法回溯 | PRD BR-3.4 明确不保留版本；原始平台仍有记录，可接受 |
| RK-10 | `LIKE '%kw%'` 在问题数 >10 万时变慢 | M1 规模（1000 问题）无影响；超阈值切 ngram（迁移 9001 已备） |
| RK-11 | 单进程 worker 与 API 同进程，模型调用占 CPU/连接 | 单用户可接受；M2 可拆独立进程（`--no-worker` 已预留） |

### 6.1 跨模块依赖矩阵

| 依赖方 | 被依赖 | 依赖内容 | 交付顺序 |
| --- | --- | --- | --- |
| extension | 后端 | `/sync` 请求/响应字段、错误码 | 后端先出契约（本文），扩展按 `shared/types.ts` 镜像 |
| web | 后端 | 23 个接口的字段与 `display_status` | 同上 |
| 后端 `service/job` | AI | `ai.Pipeline` 接口与 `PipelineResult`、`ai.Matcher` | AI 先交 `contract.go` + `mock.go`，后端可先跑通链路 |
| 后端 `service/question/merge.go` | AI | `MatchVerdict` 与阈值（0.800 / 0.600） | AI 先定 `schema/match.go`，后端只管落库 |
| AI | skills | `SKILL.md` 的 front-matter 与输出 schema | AI 自己维护，须与 5.2/5.4/5.9 一致 |
| 测试 | 全部 | 黄金样本、AC 阈值、可复现 `job.id`、归并 20 组 + 100 对 | 测试提前准备，不阻塞编码 |
| UI/UX | 本文 + PRD | 字段、状态、空态文案、移出入口、重新关联候选与撤销 Toast | `04` 文档按本文 `display_status`/`answer_status`/`can_detach`/`occurrences[].platform` 设计；A-23 的候选来自 A-08 |

### 6.2 必须在编码前定稿的 6 项（其余可并行微调）

1. **表结构与唯一键**（2.4，尤其 `messages` 的双唯一键、`dedupe_key` 规则、`question_occurrences` 的 `question_id` 可变语义）。
2. **`/sync` 的请求/响应字段与幂等语义**（4.4）。
3. **拆分输出 schema 与 12 条校验**（5.2/5.5）。
4. **归并判定契约与阈值**（5.9）——`same ≥0.800`、`related ≥0.600`、人工值规则；这是 R-05 的落点，AI 与后端同时依赖。
5. **错误码表**（4.6）——前端文案与后端分支都依赖它。
6. **`display_status` 计算规则**（2.12）——UI 徽标与列表筛选都依赖它。

---

## 7. 契约冻结清单（进入并行开发前逐条勾选）

> 用法：Leader 汇总时逐条确认；勾选即视为"该条不再变更"，变更需走变更说明并重跑受影响测试。
> 共 **44 条**：T（表结构）13 条、A（接口）18 条、S（AI）9 条、M（模块）4 条。
> v1.2 新增：**T-13**（归并表与字段）、**A-17**（A-22 移出讨论）、**S-09**（Matcher 契约与阈值）。
> v1.3 新增：**A-18**（A-23 重新关联）；T-13 的 `action` 枚举补 `relink`（条数不变）。

### 7.1 表结构（T，13 条）

- [ ] **T-01** `messages` 唯一键为 `(conversation_id, dedupe_key)` 与 `(conversation_id, seq_no)` 双键；`seq_no` 允许空洞
- [ ] **T-02** `seq_no` 由**服务端**分配：首条 0，增量接 `max_seq_no + 1`；编辑/重生成不改 seq
- [ ] **T-03** `content_hash` 与 `dedupe_key` 由**服务端**计算；`dedupe_key` 规则为 `pm:<id>` / `h:<hash>:<ordinal>`
- [ ] **T-04** `questions.status` 仅 `processing|ready|needs_retry`；「回答不完整」落到 `question_occurrences.answer_status` + `has_incomplete_occurrence`
- [ ] **T-05** `question_occurrences` 唯一键 `(conversation_id, start_seq_no)`；预览快照唯一存放在此表（`answer_preview`）
- [ ] **T-06** `categories` 用 `parent_id=0` 表根 + `path` 物化路径 + `level` 1~3；子树查询用 `path LIKE`
- [ ] **T-07** 「未分类」用 `is_system=1` + 生成列 `sys_key` 保证每用户唯一；不可删、不可移动
- [ ] **T-08** 新增 `split_jobs` 表：7 状态、租约 120s、退避 2/8/30s、`uk_job_range` 防重复入队
- [ ] **T-09** 新增 `sync_batches` 表：`(user_id, client_request_id)` 唯一、TTL 24h、原样重放
- [ ] **T-10** **不建物理外键**，级联删除只在 `service` 单事务内完成（2.10）
- [ ] **T-11** **M1 不启用软删除**，无 `deleted_at`；唯一键不含删除标记（2.11）
- [ ] **T-12** 时间为 `DATETIME(3)` 存 UTC；排序一律 `COALESCE(message_time, collected_at)` 并物化到 `last_*` 字段（2.9）
- [ ] **T-13** **v1.2 新增**：`question_merge_logs` 表（只追加、`action ∈ {merge,detach,relink}`、`actor` 枚举、4 个索引）；`question_occurrences` 增 `merged_at`/`merge_score` 与 `idx_occ_merged`；`question_id` 可变但 **`uk_occ_range(conversation_id,start_seq_no)` 不变**，归并/移出/重新关联只改 `question_id`（2.4.6 / 2.4.12 / 0004 迁移）

### 7.2 接口（A，18 条）

- [ ] **A-01** 响应包裹 `{code, message, data, request_id, details?}`；`code=0` 表成功（4.1.1）
- [ ] **A-02** 错误码五段位（1/2/3/4/5xxxx）与 4.6 全表
- [ ] **A-03** 鉴权：单 `Bearer` token，除 `/health*` 外全部必需；CORS 白名单；默认绑 `127.0.0.1`
- [ ] **A-04** `POST /conversations/sync` 请求字段与 4.4.2 校验表
- [ ] **A-05** 幂等：`Idempotency-Key` 必填 + `request_hash`；同键同体重放、同键异体 `30010`、TTL 24h
- [ ] **A-06** 批量上限：500 条/次、单条 64KB、请求体 8MB（`30009`/`10004`/`10006`）
- [ ] **A-07** 部分失败：`results[]` 仅返回非 unchanged 项；合法条目提交、单条拒绝不回滚整批；`sync_state=partial`
- [ ] **A-08** 编辑/重新生成的 `updated` 语义：覆盖正文、不改 seq、标记 `edited_at`、刷新快照与片段 `content_hash`
- [ ] **A-09** 问题列表：`category_id + include_children + q + display_status` 过滤，游标分页（非 offset）
- [ ] **A-10** 问题详情：返回 `occurrences[]`（含 `answer_preview`、`answer_status`），默认选中最近一片段
- [ ] **A-11** `PATCH /questions/{id}`：`title → title_source=manual`（**人工 1~40 rune**，与自动 4~40+汉字≥4 分开校验）、`category_ids` 全量替换 ≤2、支持 `expected_updated_at` 乐观锁
- [ ] **A-12** `GET /categories` 返回全树 + `uncategorized_id` + 两级计数（直接/含子目录）
- [ ] **A-13** 目录 CRUD 校验：层级 ≤3、同级不重名、移动需重算子树 path、系统目录只可改名；**A-16 删除只有级联一种（无 `mode`）**，事务顺序为「删子树 → 删关联 → 重算 `primary_category_id` → 无关联挂未分类 → 更新计数」，响应 `{deleted_categories, affected_questions, moved_to_uncategorized}`，问题/片段/会话/消息零删除
- [ ] **A-14** `GET /jobs/{id}` + `GET /jobs` + `POST /jobs/{id}/retry`（`can_retry` 由后端算）
- [ ] **A-15** `GET /overview` 计数口径（A-20）：`sync_pending/syncing/failed/partial` 四项按 `sync_state` 互斥、`processing` 按 `split_state` 正交、`last_synced_at=MAX(conversations.last_synced_at)`；5s 轮询，`processing=0` 且 `syncing=0` 停；Web 只读不触发同步（4.1.4）
- [ ] **A-16** `DELETE /data` 三范围 + 确认词（`DELETE-ALL` / `DELETE-<code>` / `DELETE-<id>`）
- [ ] **A-17** **v1.2 新增**：`POST /questions/{id}/occurrences/{occurrence_id}/detach`（A-22）——事务内新建问题并继承标题（**不加「（移出）」后缀，重名走 BR-5.6**）/摘要/目录、只改 `occurrence.question_id`、写 `detach` 日志；**重复移出 → `200 + already_detached`**；`30016` 仅表示片段从来不属于该问题；`30017` 表示未归并或唯一片段；不删消息；**撤销移出用 A-23 指回原问题，5 秒窗口仅前端控制**
- [ ] **A-18** **v1.3 新增**：`POST /questions/{id}/occurrences/{occurrence_id}/relink`（A-23）——`body.target_question_id`，把**当前属于 `{id}`** 的片段并入目标问题；**幂等**：目标不存在 `30001`（目标若是该片段原归属且已删，则 `30019`）、片段不属于 `{id}` `30016`、源问题已删 `30019`、已在目标或 `target==当前归属` → `200 + already_linked=true`；源问题空则删空壳并返回 `source_question_deleted=true`；**改 `question_id` 并置 `merged_at=now`、`merge_score=NULL`**，两侧计数/最近讨论时间重算，目标标题/摘要/目录不变；写一条 `relink` 日志；单事务。（本条目是**冻结清单编号**，对应接口 A-23；勿与接口 A-18 `GET /jobs` 混淆）

### 7.3 AI 契约（S，9 条）

- [ ] **S-01** 拆分输出 `split-1.0` schema（5.2），边界用 `seq_no` 区间
- [ ] **S-02** 增量拆分：`extends_previous_segment` + 服务端"延伸最后片段"，禁止重建 `start < E` 的片段
- [ ] **S-03** 降级 D-05′：整会话 1 片段、标题=会话标题、进「未分类」、`status=needs_retry`
- [ ] **S-04** **自动标题**规则：4~40 rune、汉字 ≥4、禁疑问句与禁用开头；`title_source=manual` 永不覆盖（人工标题按 A-10 的 1~40 rune 校验，两套规则分开）
- [ ] **S-05** 分类输出：`category_ids` ≤2、`new_categories` 单 job ≤3、同批 ≥2 问题才建、同名复用不新建
- [ ] **S-06** 分块：40 条 / 12k rune / 2 条重叠；单条送模型 ≤8000 rune（5.7）
- [ ] **S-07** 校验 12 条（V1~V12）+ 重试 ≤3 + 熔断（连续 3 失败暂停 5min）
- [ ] **S-08** 版本三件套 `skill_version/prompt_version/model` 写入 `split_jobs`；`ai` 包不 import `repository`
- [ ] **S-09** **v1.2 新增**：`Matcher` 契约与阈值——`MatchRequest/MatchVerdict`、候选 ≤10、`same ≥0.800`、`related ≥0.600`、源人工值不并、目标人工值保留、失败降 `different` 不阻断（5.9）

### 7.4 模块与文件（M，4 条）

- [ ] **M-01** 目录结构与所有权按 3.2/3.3/3.4，跨模块改动须先报 Leader
- [ ] **M-02** `internal/ai/contract.go` 的 `Pipeline/Splitter/Matcher/Titler/Classifier` 接口与 DTO 定稿
- [ ] **M-03** 队列实现：DB 表 + `SKIP LOCKED` + 租约；**不引入 Redis**
- [ ] **M-04** 迁移文件 `0001~0004` 定稿，`9001`（ngram）M1 不执行

---

## 8. 待确认项与 PRD 冲突汇总

### 8.1 需 Leader / 用户裁决（阻塞冻结的 1 项，已关闭 6 项）

| # | 事项 | 本文默认 | 影响 | 状态 |
| --- | --- | --- | --- | --- |
| C-01 | `messages` 是否保留"每条消息一个问题"的旧兜底（D-05） | **不保留**，按 PRD D-05′ | 若保留，`question_occurrences` 唯一键与 AC-08 冲突 | **已关闭**：用户已确认 R-05 链路，D-05′ 生效 |
| C-02 | 一个问题是否可能来自多个会话（跨会话合并） | **可以**：`question_occurrences` 天然支持多会话；M1 由自动归并实现**跨会话、跨平台同题**（R-17），`questions` 仍**不加** `conversation_id` 也不加 `platform_id` | 若加 `conversation_id` 会与归并冲突（归并只改 `question_id`） | **已关闭**：R-05/R-17 定稿，本文设计已支持 |
| C-03 | 问题列表是否需要 `total` 计数 | 仅第一页返回 | 若前端强依赖每页 total，改为 `COUNT(*)`（1000 问题可接受） | **待 UI 确认**（`04` 文档无限滚动只需 `has_more`） |
| C-04 | `detach` 后新问题的标题：严格继承 vs 加后缀 | **严格继承，不加任何后缀**；重名走 BR-5.6 标题去重 | AC-33「标题继承 100%」不再有歧义 | **已关闭（R-10，v1.2.1）** |
| C-05 | **归并后摘要是否重算**：PRD BR-11.5/BR-12.7 曾要求重算 | **M1 不重算**：归并只更新 `last_discussed_at` 与 `has_incomplete_occurrence`；目标摘要为空时取新片段摘要；AC-30 抽样**排除已归并问题** | 与 RK-13 一致，省 1 次模型调用 | **已关闭（R-06，v1.2.1）** |
| C-06 | 归并是否按平台过滤、`questions` 是否加 `platform_id` | **不按平台过滤**；`questions` **不加** `platform_id`，平台只在 `conversations`，片段经会话推导平台 | 加了平台列会把跨平台同题重新锁死；AC-37 直接不过 | **已关闭（R-17，v1.3.0）** |
| C-07 | 撤销、拆分、重新关联如何落地 | **撤销 = A-23 指回原问题**（5 秒仅前端）；**拆分 = 逐条 A-22**；**重新关联 = A-23 并入已存在问题**；M1 不做两个问题整体合并与批量拆分 UI | 新增 A-23 与 30019，接口 23、冻结 44 | **已关闭（R-18，v1.3.0）** |

> 剩余唯一未关闭项是 **C-03**（列表是否需要每页 `total`），它不阻塞编码：M1 按"仅第一页返回 `total`"实现，UI 用 `has_more` 即可。

### 8.2 与 PRD 的冲突点（16 条；0.2 已展开前 10 条）

| # | PRD 位置 | 冲突 | 本文处理 | 状态 |
| --- | --- | --- | --- | --- |
| 1 | 6.3 vs 6.4 | 「回答不完整」既是问题状态又是片段状态 | 只做片段状态 + 问题派生布尔（T-04） | 已关闭 |
| 2 | BR-3.1 第 3 条 | "相邻 ≤2 条同内容即视为重复渲染"会误删合法重复提问 | 仅同批次内、相邻、同 hash 才合并（T-03） | 已关闭 |
| 3 | BR-2.1 | 扩展上报"内容指纹"与服务端权威计算冲突 | 服务端权威计算，扩展值忽略（T-03） | 已关闭 |
| 4 | BR-1.2 | 授权记录"与会话数据同生命周期"与"删除数据后授权保持"矛盾 | 授权只存扩展侧，后端不建表（0.2 第 4 条） | 已关闭 |
| 5 | BR-9.5 | "每页 50 滚动加载"与 offset 分页漂移 | 改游标分页，语义等价（A-09） | 已关闭 |
| 6 | BR-5.1 vs AC-11 | 标题"30 汉字"与"截断 30 字"口径不一 | **自动 4~40 rune + 汉字 ≥4（兜底 30 rune）；人工 1~40 rune**，两套规则分开（R-09） | 已关闭 |
| 7 | 6.2 | "部分成功可对失败片段重试"但 M1 无片段级入口 | `partial` 仅表示降级混合态，重试只到会话级（T-08） | 已关闭 |
| 8 | AC-13 vs BR-6.3 | "每问题 ≤2 目录"与"至少 1 个目录"缺"主目录"定义 | 补 `primary_category_id` + `question_categories.sort_order`（2.4.5 / 2.4.8） | 已关闭 |
| 9 | BR-11.6 vs `06` 9.2-4 | 源问题为人工值时：PRD 说"不归并（降 related）"，06 说"仍可归并但保留人工值" | 按 **PRD 更严口径**实现（5.9.1）：源人工值不并、目标人工值可并并保留 | 已关闭（PRD v0.3.1 保持原条） |
| 10 | BR-12 vs A-08 | "列表 ≤60 字符 / 详情 ≤200 rune"没有说明哪一层截断 | 服务端返回完整摘要（≤200 rune），列表 60 字符由前端单行省略（0.2 第 10 条） | 已关闭（R-07） |

**v1.2 追加的 3 条（与测试/UI 文档的表面冲突，非 PRD 冲突）**：

| # | 来源 | 冲突 | 本文处理 | 状态 |
| --- | --- | --- | --- | --- |
| 11 | `05` Q-20 / `06` 9.2-7 | AC-31 用 20 组（误并 0）与 AC-32 用 100 对（≤5%）分母不同 | 架构不裁定测试口径；**归并阈值 0.800 不变**，两套样本都可用于验收（9.5 已确认两套并存） | 已关闭 |
| 12 | `05` Q-23 | AC-35 要求 `platform_message_id` ≥90%，但同步接口里该字段可空、`dom_locator` 非法时可忽略 | 2.13.1 已按 **R-11** 写成表格：`platform_message_id` 是**采集质量指标**（接口允许为空）；`dom_locator` 整列可选，但 4 个必填子字段写库时必须 100% 齐全 | 已关闭（R-11） |
| 13 | `05` Q-25 | AC-22 曾写"Web 提示 ≤30s"，与 C-15「M1 去掉该提示」不一致 | 本文不提供暂停状态字段（扩展侧状态不上报）；`/overview` 无 `paused` 字段，M1.5 再加 | 已关闭（R-12） |
| 14 | `05` Q-19 / 本任务 R-10 | A-22 重复移出是 `200` 还是 `30016`；标题是否加后缀 | A-22 改为：重复移出 **`200 + already_detached`**；`30016` 只表示"片段从来不属于该问题"；标题**严格继承、不加后缀**，重名走 BR-5.6 | 已关闭（R-10） |
| 15 | PRD BR-11.1 / 1.4（v0.4.0 前） | 旧文写"归并仅限同一平台"、"跨平台同题归并 M2"，与 R-17 相反 | 按 **R-17 平台无关**：召回/判定不过滤平台，`questions` 不加 `platform_id`；平台字典三行；AC-37 用构造 doubao 数据验收 | 已关闭（R-17，v1.3.0） |
| 16 | PRD BR-7.4 / 1.4（v0.4.0 前） | 旧文把"问题拆分、人工关联"整体推 M2，但 R-18 要求 M1 可撤销/拆分/重关联 | 按 **R-18**：拆分 = 逐条 A-22；重新关联/撤销 = A-23；整体合并与批量拆分仍 M2；新增 30019 | 已关闭（R-18，v1.3.0） |


### 8.3 与设计文档的偏离（已获 PRD 支持，登记备查）

| 设计文档 | 本文 | 依据 |
| --- | --- | --- |
| 10.1 MySQL + pgvector | 仅 MySQL | I-03 + PRD 1.4 |
| 10.1 Redis | 不用 | 6 RK-11 |
| 11.2 questions.embedding_id | 删除，M2 独立表 | I-03 |
| 11.2 question_occurrences 无 answer_status | 新增 | I-06 / BR-4.5 |
| 11.2 messages 无 seq_no/content_hash | 新增 | I-08 |
| 11.2 question_occurrences.question_id 不可变 | 改为可变（归并/移出）+ `merged_at`/`merge_score` | R-05 |
| 11.1 表清单 9 张 | 12 张（+`split_jobs`、`sync_batches`、`question_merge_logs`） | I-05 / I-09 / R-05 |
| 12 章消息级定位 | M1 不做（只落定位字段） | 06 R-01 / D-08 |
| 13 章 15 个接口 | M1 23 个（含新增，延后 5 个） | 1.6 |
| 15 章阶段编号 | M1 重新界定 | I-01 / PRD 1.5 |

### 8.4 本文未做的事（避免误解）

1. 未写任何业务代码、未建目录、未跑迁移。
2. 未修改 `项目设计文档.md`、`01-...基线.md`、`02-...PRD.md`、`04/05/06`。
3. 未定义 UI 视觉规范（交 `04` 文档）与测试用例（交 `05` 文档）。
4. 未复核 AC-28 性能阈值的具体数值（只给出实现层面的依据：快照预存、游标分页、无向量检索）。建议测试在 M1 联调后按实测回填。
5. 未验证 DeepSeek 当前 DOM 结构（属扩展工程师的实现期任务，本文只定 `dom_locator` 结构与适配器契约）。
6. **未验证归并召回率**：M1 的 `LIKE` 召回能否达到 70% 同义归并率需实测（RK-14）；本文只定阈值与降级，不承诺效果。
7. 未定义 2.13 的 M1.5 定位算法与 `GET /questions/{id}/jump-target` 接口实现（M1.5 交付）。
8. **未实现两个问题的整体合并与批量拆分 UI**（M2）；M1 的"拆分"是逐条 A-22 移出，"并入"是 A-23 单片段重新关联。
9. **未接入豆包 / Kimi 适配器**：平台字典与同步白名单虽接受三值，M1 只实现 DeepSeek；AC-37 的 doubao 数据为构造数据（R-17）。
10. **relink 的 `merge_score` 为 `NULL`**：人工重新关联没有模型分数，`merge_score` 置空是刻意行为；`merged_at` 会更新，因此片段的「已归并」标记与「移出」入口在 relink 后仍然可用，纠正链可逆。列表的「含已归并片段」只按 `merged_at` 判定，不读分数。

---

## 附录 A：本文与 `01` 基线 I/D 编号的对照

| 编号 | 基线结论 | 本文落点 | 状态 |
| --- | --- | --- | --- |
| I-01 | M1 重新界定 | 全文（M1 范围按 PRD 1.3） | 已闭环 |
| I-02 | 不做消息级跳转（M1 聊天室级） | 2.13（M1.5 定位数据契约）、A-05（`url`） | 已闭环 |
| I-03 | 选型矛盾 | **2.1** | **已定稿：MySQL 8，无向量** |
| I-04 | 鉴权未定义 | 4.1（Bearer 单 token）、RK-07 | 已闭环 |
| I-05 | 缺任务状态 | **2.7 + 2.4.10** | **已定稿** |
| I-06 | 拆分契约不明 | **5.2 + 5.3 + 5.5** | **已定稿** |
| I-07 | 预览来源重复 | 2.4.6（快照唯一来源）、2.4.5（删除 `answer_preview`） | 已闭环 |
| I-08 | 去重与排序 | **2.8** | **已定稿** |
| I-09 | 同步语义 | **4.4** | **已定稿** |
| I-10 | 分类规则 | 2.4.7、5.4 硬规则、A-13/A-14 | 已闭环 |
| I-11 | 缺验收标准 | 引用 PRD AC-01~AC-38，本文给实现依据 | 已闭环（数值待实测） |
| I-12 | 中文检索 | 2.1（M1 用 LIKE，ngram 留 M1.5）、4.5 | 已闭环 |
| D-01~D-08 | 基线默认 | 全部采纳；**D-05 改为 D-05′**（PRD 2.3） | 已闭环 |
| **R-01** | 消息级跳转 → M1.5，M1 只做聊天室级 + 落定位字段 | **2.13**（M1.5 定位数据契约）、A-05、D-08 | **已定稿（v1.2）** |
| **R-02** | 摘要 M1 实现（列表短、详情全） | 2.4.5、5.4、A-08、A-09 | **已定稿（v1.2）** |
| **R-03** | 标签推迟 M2，M1 不建表 | 2.3（明确不建 `tags`/`question_tags`） | **已定稿（v1.2）** |
| **R-04** | 隐私：不默认脱敏 + 明示 + 可删 | 4.1（鉴权）、A-21（三档删除）、`/overview` 无暂停字段 | **已定稿（v1.2）** |
| **R-05** | 自动归并纳入 M1，只改 `question_id` | **2.4.12 + 5.9 + A-22**（+ T-13/A-17/S-09） | **已定稿（v1.2）** |
| **R-15** | 目录删除只做父目录及全部子目录级联，问题与原始数据零删除 | **4.3 A-16 + 4.3 A-13 `with_impact` + 2.4.7** | **已定稿（v1.2.2）** |
| **R-16** | Web 只展示同步状态，不触发采集或重新同步 | **4.1.4 + A-04/A-20 字段 + 4.4 A-03 调用方约束** | **已定稿（v1.2.2）** |
| **R-17** | 归并与平台无关：匹配/召回/判定不过滤平台；Question 无 `platform_id`；平台字典三行；白名单三值 | **2.4.2 + 2.4.5 + 5.9 + 4.4.2 + A-08/A-09** | **已定稿（v1.3.0）** |
| **R-18** | 归并可撤销（A-22→A-23）、可拆分（逐条 A-22）、可重新关联（A-23）；不做整体合并 | **A-22 + A-23 + 2.4.12 + 2.11 + 30019** | **已定稿（v1.3.0）** |


---

**文档状态**：**v1.3.6** 设计收口 + 批次 B 文档口径统一（R-01~R-18 全部落文；D-01、N-D01-1、N-D01-3 已实现行为写入契约说明），**23 个冻结接口（M1 最小交付验收 21 个，A-07/A-21 延期未实现）/ 12 张表 / 44 条冻结清单**保持不变；配套 `docs/08-数据库最终设计.md`、`docs/09-浏览器扩展同步协议.md` 同版本派生，`contracts/**` 样例与本版对齐。M1 验收清单见 `docs/13-M1验收范围与接口清单.md`。
**变更方式**：任何字段/接口/错误码变更须提交变更说明（改哪条、影响哪个模块、需重跑哪些 AC），由 Leader 确认后更新本文并升版本号。
**版本记录**：

| 版本 | 日期 | 变更 |
| --- | --- | --- |
| v1.0 | 2026-12-09 | 首版：架构评审、11 张表、21 个接口、精简清单 40 条 |
| v1.2 | 2026-12-09 | 按 R-01~R-05：+`question_merge_logs`（12 张表）、+归并字段与 `0004` 迁移、流水线改 `split→match/merge→enrich`、+`Matcher` 契约（5.9）、+A-22（22 个接口）、列表/详情 +`summary`/`merged_at`/`can_detach`、+2.13 定位数据契约、+错误码 30016~30018、清单 40→43 条；风险编号改用 `RK-xx` 以避开 06 的 `R-01~R-05` 决策号 |
| v1.2.1 | 2026-12-09 | 按 9.5 收尾：A-10 人工标题 1~40 rune（自动 4~40 + 汉字≥4 分列）；A-22 标题严格继承、重复移出 200+`already_detached`、`30016` 语义收窄；5.9.3 摘要「M1 不重算」定稿（R-06）；2.13 AC-35 改表格（R-11）；8.1 C-04/C-05 关闭、8.2 增状态列。表/接口/冻结条数不变 |
| v1.2.2 | 2026-12-10 | 按 9.7（R-15/R-16）：A-16 改为仅级联删除（无 `mode`）+ 8 步事务 + `{deleted_categories, affected_questions, moved_to_uncategorized}`；A-13 增 `with_impact`/`delete_impact`；A-04 增 `last_synced_at`/`sync_error_code`/`summary` 计数；A-20 增 `sync_pending/syncing/partial` 并定 `last_synced_at` 口径；新增 4.1.4「M1 无 Web 触发同步」；冻结清单 A-13（覆盖 A-16）文字同步，条数仍 43 |
| v1.3.0 | 2026-12-10 | 按 R-17/R-18：2.4.5 明确 `questions` 无 `platform_id`、平台由会话推导；2.4.2 平台字典三行与 `enabled` 语义；4.4.2 白名单三平台；5.9 召回/判定去平台过滤，`Matcher` 契约删 `Platform`；新增 **A-23 relink** + **30019**，`question_merge_logs.action` 增 `relink`；A-22 补撤销口径；3.2/3.4/3.6/3.7 补文件、组件与 `QuestionRelinker`；接口 **22→23**、冻结 **43→44**（A-18）；8.1 新增 C-06/C-07、8.2 新增两条已裁定 |
| v1.3.1 | 2026-12-15 | Gate 1 前 D-07 勘误：2.4.4 `dedupe_key` → VARCHAR(255)（`pm:` + 191 字符 ID 不再溢出）；迁移名统一 `0004_merge_logs.*`；A-02 示例补 `message`、`migration` 改 `0004`；2.6 的 0004 片段补 `DESC`/`COMMENT`/`ROW_FORMAT=DYNAMIC` 并对齐 08；2.4.5 主目录改「`sort_order` 最小（1 为主）」；5.2 边界语义补前置 assistant 例外、5.5 V5/V12 补适用条件；5.2 写明 `is_incomplete_answer` 丢弃、`answer_status` 由 service 复核；3.6 补 6 个辅助类型。表/接口/冻结条数不变 |
| v1.3.2 | 2026-12-17 | 第二批 D-08 勘误：A-08 补顶层 `data.summary` 五键计数与筛选口径，区分 `items[].summary`；2.7.2 改为 `max_attempts=3` 时第 3 次失败直接 `failed`，`3→+30s` 仅适用 `max_attempts>3`；2.6 改为 DDL 自动提交、只保证逐支顺序与 checksum；A-05/A-09 最近任务改为 `split_jobs` 派生、不增 `latest_job_id`；A-12 错误码定稿 `30001/30008/30013`（弃用 `30012`），全量重建保留人工标题或人工分类，5.3.3 硬边界不适用。表/接口/冻结条数不变 |
| v1.3.3 | 2026-12-17 | 第三批 D3-01 契约收口：A-12 响应补全 `idempotent` 与 `job{9 字段}`，`removed_questions/kept_questions` 合并定义，补幂等命中样例；2.7.2 幂等行区分 `queued|running` 返回已存在 job（`idempotent=true`）与终态行复用重置（`idempotent=false`）；A-18 补参数表、游标编码与 `items[]+page` 响应，A-19 补 `{idempotent, job}` 响应与错误码。表/接口/冻结条数不变 |
| v1.3.4 | 2026-12-17 | 第三批 D3-02 Leader 裁定：A-19 任务不存在 `30001` → `404 + 30012`，A-17 明示同码；4.6 `30001` 收窄为问题/目录，补 `30013` 前端按接口分流文案；A-22 标题默认逐字继承、仅同用户重名时追加会话简称/序号且 ≤40 rune、无「移出」；提示词/skill 示例升至 `seg-1.1.0`/`1.1.0`，5.9.2 明示 match-1.0 的 0.800/0.600 三档。表/接口/冻结条数不变 |
| v1.3.5 | 2026-12-19 | M1 最小交付收口（D1/D2）：运行版本示例 `seg-1.1.0`/`1.1.0` → `seg-1.2.0`/`1.2.0`（仅示例，不改规则与阈值）；2.4.7/2.7.2 的 `next_retry_at` 口径改为 `NULL` 表示无退避等待、立即可领取，明确 worker 领取条件为 `status='queued'` 且 `next_retry_at IS NULL` 或 `<= now`，A-19 人工重试仍置 `now`；A-07、A-21 正式延期并标记未实现，M1 最小交付验收范围改为 21 个必需接口（见 4.2 与 `docs/13-M1验收范围与接口清单.md`）。表数、已实现接口数、冻结条数不变 |
| v1.3.6 | 2026-12-19 | 批次 B 文档收口，把批次 A 已实现行为写入说明，**不改接口、字段、错误码、路由、迁移**：2.4.6 明确 `question_content` 为拆分时历史快照、不随编辑刷新，`answer_preview`/`content_hash`/`content_changed_at` 的刷新口径与"待整理不落列"；2.7.1 新增 `title_refresh` 终态表（updated>0→succeeded、无更新→skipped、技术异常→failed）并写明永不写 D-05′，2.7.2 补 `title_refresh` 幂等复用与降级例外；4.4.8 重写三类编辑路径、标题输入与单/多片段分支、人工标题三层保护、`stats` 七键与 enrich 版本口径；5.9.1/5.9.2 新增 `title_refresh` 同题探针例外（当前问题为唯一候选、只读 verdict/score、不经过 `decideMatch`，M3/M5 不适用）；5.9.3 摘要规则改为编辑不重算；A-17/A-18/A-19 补 `stats` 自由对象示例、`title_refresh` 版本记录与重试边界。表数 12、接口数 23（M1 必需 21）、冻结 44 不变 |







