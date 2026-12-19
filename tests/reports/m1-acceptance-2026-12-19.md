# AI Conversation Lens · M1 最终验收独立测试报告

> 版本：v1.0　日期：2026-12-19　执行人：测试与代码审查工程师
> 验收基线：`docs/13-M1验收范围与接口清单.md`（21 个必需接口）、`docs/03` v1.3.5、`docs/10` v1.2、`contracts/**`
> 环境：后端 `http://127.0.0.1:8081`，Token `dev-token`，worker running，AI 为 Mock（`ai_configured=false`）；数据库 `ai_lens_m1_accept`（开发库副本，复制时 57 问题 / 51 会话 / 53 任务）。`ai_lens_dev` 仅执行 SELECT。
> 约束：未修改 `backend/`、`web/`、`extension/`、`docs/`、`contracts/`、`migrations/`；未清理数据、未重置数据库、未 DROP 验收库；8080 未启动；5173 未启动。

## 0. 结论摘要

**21 个 M1 必需接口全部可调用，正常主链路和主要异常码通过；不建议“无条件签收”。阻塞性缺陷 1 项：消息编辑/重新生成后，`answer_preview` 未刷新，且用户消息编辑未入队 `title_refresh`（docs/03 4.4.8、docs/05 TC-125/TC-126 P0）。另有 1 项行为偏差（A-08 多关键词不是 AND）、1 项开发库目录计数陈旧、若干文档/契约口径问题。**

| 结论项 | 结果 |
| --- | --- |
| 21 接口可用性 | 21/21 可调用，必需字段基本齐全 |
| 正常同步闭环 | 通过（Mock 机制验证） |
| 异常码与幂等 | 通过（主要路径） |
| 数据一致性 | 开发库唯一异常：`categories.id=9` 计数 61，实际关联 56，多 5 |
| 阻塞性缺陷 | 1 项：编辑/重生成派生刷新缺失 |
| 验收建议 | **有条件通过**：修复阻塞项后可签收；若按 docs/05 P0 用例严格执行，当前不通过 |

## 1. 21 个接口逐项实测

证据脚本位于执行人工作目录（非仓库）：`m1lib.py`、`run_sync.py`、`run_sync_edges.py`、`run_read.py`、`run_questions.py`、`run_patch.py`、`run_resplit.py`、`run_categories.py`、`run_jobs.py`、`run_retry.py`、`run_links.py`、`run_delete_resplit_edges.py`、`run_incremental.py`、`run_edit_user.py`、`run_64kexact.py`、`run_500exact.py`、`run_recycle.py`。

| # | 接口与请求 | 实际 HTTP / code | 关键字段与类型 | 结论与证据 |
| --- | --- | --- | --- | --- |
| A-01 | `GET /health`，无鉴权 | 200 / 0 | `data.status=ok`（string）、`version=0.1.0`、`commit=dev`、`now=RFC3339` | 通过；`run_read.py` 无 Token 仍 200 |
| A-02 | `GET /health/ready`，无鉴权 | 200 / 0 | `status=degraded`、`db=up`、`migration=0004`、`ai_configured=false`、`worker=running` | 通过 degraded 语义（AI 未配置时 200+code0）；`ready` 与 `not_ready` 未在本环境验证 |
| A-03 | `POST /api/v1/conversations/sync`，8 条 DeepSeek 消息 | 200 / 0 | `conversation_id=333`、`conversation_created=true`、`batch.received/inserted=8`、`results[].seq_no=0..7`、`cursor.max_seq_no=7`、`split_job.id=274`、`conversation.sync_state=synced` | 通过；`run_sync.py` |
| A-03 | 同 Key 同体重放 | 200 / 0 | `idempotent_replay=true`，原响应体原样返回，`split_job.id=274` | 通过；`run_sync_edges.py` |
| A-03 | 同 Key 异体（改标题） | 409 / 30010 | `data=null`，message 可展示 | 通过 |
| A-03 | 新 Key 同内容 | 200 / 0 | `inserted=0, unchanged=8, results=[]`，`split_job=null`，job 数不增 | 通过 |
| A-03 | 缺 `Idempotency-Key` | 400 / 10001 | `details[0].field=Idempotency-Key` | 通过 |
| A-03 | 501 条消息 | 400 / 30009 | 整请求拒绝 | 通过；500 条整批已另测 200/inserted=500 |
| A-03 | 单条 65546 字节 + 2 条正常 | 200 / 0 | `batch.rejected=1`，rejected 项 `error_code=10004`、`message_id/seq_no=null`；正常 2 条落库；会话 `sync_state=partial` | 通过；64KB 精确边界 65536 字节也通过并完整返回 |
| A-03 | `platform=chatgpt` | 400 / 10003 | `details.field=conversation.platform` | 通过 |
| A-03 | 非法 JSON | 400 / 10002 | `data=null` | 通过；`run_sync_edges.py` + 原始请求 |
| A-03 | 增量追加 seq 8/9，错误 `base_seq_no=0` | 200 / 0 | 服务端仍分配 `seq_no=8,9`；`split_job.id=279`；job `from=8,to=9` | 通过；服务端不信任 base_seq_no |
| A-03 | 已有 assistant 消息改正文 | 200 / 0 | `updated=1`、`edited_at` 非空、seq 不变；`occurrence.content_changed_at` 非空；**`answer_preview` 未刷新** | **偏差（阻塞项）**；见缺陷 D-01 |
| A-03 | 已有 user 消息改正文 | 200 / 0 | `updated=1`；`occurrence.content_changed_at` 非空；**未产生 `title_refresh` job** | **偏差（阻塞项）**；见缺陷 D-01 |
| A-04 | `GET /api/v1/conversations?page_size=3` | 200 / 0 | `items[13 字段]`、`summary{total,sync_failed,sync_partial,syncing,processing,pending}`、`page{page_size,next_cursor,has_more,total}` | 通过；`run_read.py`、`run_filters.py` |
| A-04 | 第二页 cursor | 200 / 0 | 与第一页无重复；`page.total` 省略；`summary.total` 仍返回 | 通过 |
| A-04 | `platform=deepseek&has_questions=true`、`sync_state=partial`、`q=Gin`、`from` | 200 / 0 | `summary.total` 分别为 49/4/3/2，与 SQL 一致 | 通过 |
| A-04 | `sync_state=bogus` | 400 / 10003 | 枚举非法 | **口径偏差**：docs/05 TC-137 期望 10001；docs/03 4.6 的 10003 更合理，建议改 TC |
| A-04 | `cursor` 非法、`page_size=101` | 400 / 10005 | 分页参数错误 | 通过 |
| A-05 | `GET /api/v1/conversations/333` | 200 / 0 | 16 字段；`latest_job{id,job_type,status,attempt,error_code,error_message,created_at,finished_at}`；`question_ids=[318,317,37]`；`sync_error=null` | 通过；`latest_job` 由 split_jobs 派生 |
| A-05 | 不存在 99999999 | 404 / 30008 | `data=null` | 通过 |
| A-05 | 非数字 id | 400 / 10001 | | 通过 |
| A-06 | `GET /conversations/333/messages?page_size=3` | 200 / 0 | `items[10 字段]`：`id,seq_no,role,content,content_format,char_count,message_time,collected_at,is_incomplete,is_edited`；`page.has_more=true` | 通过 |
| A-06 | `after_seq=3` / `before_seq=3` | 200 / 0 | 分别返回 `[4,5,6,7]` / `[0,1,2]`，按 seq 升序 | 通过 |
| A-06 | 65536 字节消息 | 200 / 0 | `char_count=65536`、`content` 完整 65536 字符，不截断 | 通过；`run_64kexact.py` |
| A-06 | 不存在会话；`page_size=0` | 404 / 30008；400 / 10005 | | 通过 |
| A-06 | 同时传 `after_seq=0&before_seq=2` | 200 / 0 | 实际返回 `[0,1]`（两者同时生效时行为未定义） | 通过（记录实际值）；docs/05 TC-143 已注明未定义 |
| A-08 | `GET /api/v1/questions?page_size=3` | 200 / 0 | `items[14 字段]`、`summary` 恰好 5 键 `total/processing/ready/needs_retry/incomplete`、`page` | 通过；`run_questions.py` |
| A-08 | `display_status=ready` 等四值 | 200 / 0 | `summary.total` 随筛选变（56/4/0），四个分项保持全量分布 | 通过；符合 D-08 口径 |
| A-08 | `category_id=9`、`uncategorized=true`、`category_id=0`、`conversation_id=333` | 200 / 0 | 分别 59/59/60/3 条，与 SQL 一致 | 通过 |
| A-08 | `q=Abort`、`q=Gin` | 200 / 0 | 2 条、4 条 | 通过 |
| A-08 | `q=Gin Abort`（两个关键词空格分隔） | 200 / 0 | **0 条** | **偏差**：docs/03 4.5.2、docs/05 TC-146 要求多词 AND；实现按整串 LIKE |
| A-08 | `sort=title`、`category_id=999999`、`display_status=bogus` | 400/10001、404/30001、400/10001 | | 通过 |
| A-08 | 第二页 | 200 / 0 | 无重复；`page.total` 省略；`summary.total` 仍返回 | 通过 |
| A-08 | 非法 cursor | 400 / 10005 | | 通过 |
| A-09 | `GET /api/v1/questions/37` | 200 / 0 | 14 顶层字段；`occurrences[17 字段]`；`merged_occurrence_count=1`；`occurrences_has_more=false` | 通过 |
| A-09 | 归并片段 `can_detach` | 200 / 0 | 归并且问题有 2 片段时为 true；未归并为 false | 通过 |
| A-09 | 不存在 99999999 / 非数字 id | 404 / 30001；400 / 10001 | | 通过 |
| A-09 | `answer_message_id` | 200 / 0 | **响应中无该字段** | **偏差（非阻塞）**：docs/03 2.13.2 说 M1 API 返回 `occurrence.answer_message_id`，A-09 schema 未列 |
| A-10 | `PATCH /questions/318 {"title":"GORM 连接池配置要点"}` | 200 / 0 | `title_source=manual`、`title_norm` 更新、`updated_at` 变化 | 通过；`run_patch.py` |
| A-10 | 1 rune“锁” | 200 / 0 | 人工标题下限 1 rune 生效 | 通过 |
| A-10 | 41 rune、全空白、纯数字、空 body | 400 / 10001 | `details.field=title` | 通过 |
| A-10 | `category_ids=[1]`、`[]`、3 个、目录不存在 | 200、200、400/30005、404/30001 | `category_source=manual`，`[]` 挂未分类；`sort_order` 按数组下标 | 通过 |
| A-10 | 同值重复 PATCH | 200 / 0 | 结果不变，无重复关联 | 通过 |
| A-10 | 重复标题 | 200 / 0 | `details` 提示“已存在同名问题标题”，不报错 | 通过 |
| A-10 | 过期 `expected_updated_at` | 409 / 30002 | | 通过 |
| A-11 | `DELETE /questions/322` | 200 / 0 | `deleted_occurrences=1`；问题、片段、关联删除；`messages` 153、`conversations` 53 不变 | 通过；`run_delete_resplit_edges.py` |
| A-11 | 重复删除 | 404 / 30001 | | 通过 |
| A-12 | `POST /questions/317/resplit` | 200 / 0 | `job.id=276`、`job_type=resplit`、`from=0,to=7`、`removed_questions=2`、`kept_questions=1`、`idempotent=false`；worker 后 `succeeded` | 通过；人工 q318 保留 |
| A-12 | 终态 job 再调用 | 200 / 0 | 复用同一 `job.id`、`status=queued`、`attempt=0`、`idempotent=false` | 通过 |
| A-12 | 构造 queued job 后调用 | 200 / 0 | `idempotent=true`、`removed/kept=0`、问题数不变 | 通过；SQL 夹具 job 278，用后删除 |
| A-12 | 空会话 / 会话不存在 / 问题不存在 | 409/30013、404/30008、404/30001 | | 通过；SQL 夹具 900001/900002 用后删除 |
| A-13 | `GET /api/v1/categories` | 200 / 0 | `tree[]` 含 `id,name,parent_id,level,path,sort_order,is_system,source,question_count,question_count_with_children,children`；`uncategorized_id=9` | 通过；`run_categories.py` |
| A-13 | `with_impact=true` | 200 / 0 | `delete_impact{subtree_count,affected_question_count}`，root 为 2/1 | 通过 |
| A-14 | `POST /categories` 1/2/3 层 | 201 / 0 | 返回完整节点，`path`、`level` 正确；`source=manual` | 通过 |
| A-14 | 4 层 / 重名 / 1 字符 / 含斜杠 / 父不存在 | 400/30004、409/30006、400/10001、400/10001、404/30001 | | 通过 |
| A-15 | 改名、排序、移动到另一父 | 200 / 0 | 子树 `path/level` 递归重算（`/42/43/44/` → `/45/43/44/`） | 通过；`run_move.py` |
| A-15 | 移到后代 / 系统目录移动 | 400/30004、400/30007 | | 通过 |
| A-15 | 系统目录改名 | 200 / 0 | 允许改名，`sort_order` 不变 | 通过 |
| A-16 | 删除含 2 个子目录的根 | 200 / 0 | `deleted_categories=3`、`affected_questions=1`、`moved_to_uncategorized=1`；问题/片段/消息/会话计数不变；q318 挂未分类 | 通过 |
| A-16 | 重复删除 / 删除未分类 | 404/30001、400/30007 | | 通过 |
| A-17 | `GET /jobs/3` | 200 / 0 | 恰好 20 字段；`attempt=3,max_attempts=3,error_code=40004,can_retry=true` | 通过；`run_jobs.py` |
| A-17 | 不存在 / 非法 id | 404/30012、400/10001 | | 通过 |
| A-18 | `GET /jobs?page_size=3` | 200 / 0 | 每条为 20 字段 job；首 页 `page.total`；第二页省略 `total` | 通过 |
| A-18 | `status=failed`、重复 status、`conversation_id=333` | 200 / 0 | 过滤结果与 SQL 一致；按 `created_at DESC,id DESC` | 通过 |
| A-18 | 未知 status / 坏 cursor / page_size=101 | 400/10001、400/10005、400/10005 | | 通过 |
| A-19 | 构造 failed job 277 后重试 | 200 / 0 | `idempotent=false`、`status=queued`、`attempt=0`、`error_*` 清空；worker 后 `succeeded,attempt=1` | 通过；`run_retry.py` |
| A-19 | queued 状态幂等 | 200 / 0 | `idempotent=true`，不重复入队 | 通过；临时把 274 置 queued 后恢复 |
| A-19 | succeeded / 不存在 / 非法 id | 409/30013、404/30012、400/10001 | | 通过 |
| A-20 | `GET /api/v1/overview` | 200 / 0 | 恰好 11 字段；快照 58 问题/53 会话/0 处理中/4 待重试/0 不完整/2 failed/4 partial/57 未分类；`last_synced_at` 与 SQL MAX 一致 | 通过；`run_final_snapshot.py` |
| A-22 | `POST /questions/318/occurrences/306/detach` | 200 / 0 | `new_question_id=323`、`already_detached=false`、`inherited{title:true,summary:true,categories:1}`、`from_question_occurrence_count=1`；原 q318 2→1 | 通过；`run_links.py` |
| A-22 | 重复移出 | 200 / 0 | `already_detached=true`，问题数不增，无第二条日志 | 通过 |
| A-22 | 错误问题 / 未归并 / 唯一片段 / 不存在 | 409/30016、409/30017、409/30017、404/30001 | | 通过 |
| A-23 | `POST /questions/323/occurrences/306/relink {"target_question_id":318}` | 200 / 0 | `source_question_deleted=true`、`target_occurrence_count=2`；片段 `merged_at` 非空、`merge_score=null`；写 relink 日志 | 通过 |
| A-23 | 已归属目标 | 200 / 0 | `already_linked=true`，不写日志、不改计数 | 通过 |
| A-23 | 源已删 / 归属不符 / 目标不存在 / 缺 target | 409/30019、409/30016、404/30001、400/10001 | | 通过 |
| A-22/A-23 | 再移出、已归属、再指回 | 200 / 0 | 二次 detach 得 900004，`already_linked=true`，再 relink 回 318，q318 计数恢复 2；日志 merge=2/detach=2/relink=2 | 通过；`run_recycle.py` |

**A-07 / A-21**：按 D2 延期，未纳入 21 接口验收，未测试，不计通过。

## 2. 核心业务闭环（DeepSeek 形态）

用 A-03 提交一条 8 条消息、含追问的 DeepSeek 会话（会话 333）：

| 环节 | 实测结果 | 判定 |
| --- | --- | --- |
| 同步落库 | 8 条 inserted，seq 0..7，`sync_state=synced`，`message_count=8` | 通过 |
| 入队 | `split_job.id=274`，`queued` | 通过 |
| worker 处理 | 274 `succeeded`，`attempt=1`，`stats.segments=3`、`match_same=1`、`occurrences_created=3` | 通过（Mock 机制） |
| 问题/片段 | 初次生成 q37/q317/q318；q37 含 2 片段，其中 1 条自动归并 `merge_score=0.920` | 通过（Mock 机制） |
| 标题/摘要/分类 | 标题生成、摘要与关键词落库；目录命中“未分类”（Mock enrich 结果）；A-13 计数与关联一致 | 机制通过，真实模型质量未验证 |
| A-08/A-09 | 列表 14 字段、详情 14 顶层字段、片段 17 字段；`answer_preview`、`answer_preview_char_count`、`can_detach` 可用 | 通过 |
| A-20 | 11 字段，与 SQL 同刻对拍一致 | 通过 |
| Web 展示所需字段 | A-06 有 `seq_no`/`content`；A-09 有 `conversation_id`/`conversation_url`/`start_seq_no`/`end_seq_no`/`platform`；A-05 有 `question_ids`；A-08 有 `summary`/`primary_category`/`category_ids` | 字段齐全（M1 聊天室级跳转） |
| Web 构建 | `npm run build` 成功：592 modules，`dist/assets/index-*.js` 667.73 kB，仅 chunk 体积警告 | 通过 |
| Web 页面实测 | 未在本次重跑。`web/vite.config.ts` 将 `/api` 固定代理到 8080，而 8080 按 D3 保持停止；修改 web 配置超出只读范围。引用 W3-01 既有真实后端只读核验 18/18（8080+5173） | 未复跑，引用既有证据 |

**Mock 与真实模型的边界**：本次 8081 为 Mock，`provider=mock`、`model=mock-deterministic`、`skill_version=1.0.0`（AI 包硬编码）。已验证同步、分段、归并、标题/摘要/分类落库、任务状态与接口字段的**机制**；未验证真实 DeepSeek 的拆分 IoU、标题/分类质量、真实归并阈值。真实模型金标由 Leader 另行复跑，不在本报告结论内。

## 3. 异常场景结果

| 场景 | 结果 | 证据 |
| --- | --- | --- |
| 相同 Idempotency-Key 同体重放 | 200，`idempotent_replay=true`，原响应原样返回，不重复处理 | A-03 |
| 同键异体 | 409 + 30010，不写入 | A-03 |
| 同会话重复区间 | 新 Key 同内容 `unchanged=8`，`split_job=null`，job 数不增 | A-03 |
| `uk_job_range` 幂等 | A-12 终态 job 复用同一 id；queued 时 `idempotent=true` | A-12 |
| 500/501 边界 | 500 条整批 200/inserted=500；501 条 400+30009 | A-03 |
| 64KB 边界 | 65536 字节接收；65546 字节单条 rejected+10004，其余落库，`partial` | A-03/A-06 |
| AI 失败与重试 | SQL 构造 failed job 277（attempt=2,40004）→ A-19 置 queued/attempt=0 → worker `succeeded/attempt=1`；occurrences_reused=2，无重复建问题 | A-19 |
| A-12 重新拆分 | 保留人工 q318（标题/分类 manual）；删除 2 个自动问题；重建 1 个新问题；job 276 succeeded | A-12 |
| A-12 幂等/错误 | queued 命中 `idempotent=true`；空会话 409/30013；会话缺失 404/30008；问题缺失 404/30001 | A-12 |
| A-22 移出 | 200 新建 q323；重复 200 `already_detached`；错误 30016/30017/30001 | A-22 |
| A-23 指回 | 200 `source_question_deleted=true`，目标计数恢复；重复 200 `already_linked`；源已删 30019；归属不符 30016 | A-23 |
| A-22/A-23 循环 | 再移出→已归属→再指回，计数与日志正确（merge 2/detach 2/relink 2） | A-22/A-23 |
| 越权/隔离 | 无 Token 401/20001；错 Token 401/20002；`/health` 无 Token 200 | 全部写接口共用同一 Token，未构造第二用户；单用户库无法验证跨用户隔离 |
| 非法参数/分页/404 | 10001、10002、10003、10005、30001、30008、30009、30010、30012、30013、30016、30017、30019 均按 docs/03 4.6 返回 | 各脚本 |

## 4. 数据一致性（`ai_lens_dev`，只读）

### 4.1 基线

| 项 | 值 |
| --- | --- |
| 问题 | 57 |
| 会话 | 51 |
| 消息 | 143 |
| 片段 | 57 |
| 问题-目录关联 | 57 |
| 目录 | 9 |
| 任务 | 53（48 succeeded、3 failed、2 skipped） |
| merge_logs / relations | 0 / 0 |

复核 SQL：

```sql
select (select count(*) from questions) questions,
       (select count(*) from conversations) conversations,
       (select count(*) from messages) messages,
       (select count(*) from question_occurrences) occurrences,
       (select count(*) from question_categories) question_categories,
       (select count(*) from split_jobs) jobs;
select status,count(*) from split_jobs group by status;
```

### 4.2 3 个失败任务明细

| job id | conversation_id | job_type | status | attempt/max | from-to | error_code | finished_at | lease / next_retry | 判定 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 3 | 2 | split | failed | 3/3 | 0-1 | 40004 问题整理结果不符合要求 | 2026-12-15 09:51:07.567 | null / null | 可重试，不卡死 |
| 114 | 153 | split | failed | 3/3 | 0-1 | 40004 问题整理结果不符合要求 | 2026-12-15 09:51:18.566 | null / null | 可重试，不卡死 |
| 122 | 165 | split | failed | 3/3 | 0-1 | 40004 问题整理结果不符合要求 | 2026-12-17 00:41:53.178 | null / null | 可重试，不卡死 |

- 三个失败任务对应会话 2/153/165 均为 `partial`，各有 1 个已生成问题；区间各有 2 条消息、1 个片段。
- 三者均无 lease、无 `next_retry_at`，`can_retry=true`；不存在 running 僵尸或 queued 积压。
- 未对开发库执行 A-19 重试。

### 4.3 孤儿与计数

| 检查 | 结果 |
| --- | --- |
| occurrences→questions 孤儿 | 0 |
| occurrences→conversations 孤儿 | 0 |
| question_categories→questions 孤儿 | 0 |
| question_categories→categories 孤儿 | 0 |
| messages→conversations 孤儿 | 0 |
| split_jobs→conversations 孤儿 | 0 |
| merge_logs→occurrences / questions 孤儿 | 0 |
| question_relations→questions 孤儿 | 0 |
| `questions.occurrence_count` 与实片段数不符 | 0 |
| `primary_category_id` 不在关联目录中 | 0 |
| `has_incomplete_occurrence` 与片段状态不符 | 0 |
| 消息 seq 重复 | 0 |
| 消息 dedupe_key 重复 | 0 |
| 会话平台键重复 | 0 |
| question_categories 重复 | 0 |
| split_jobs 区间重复 | 0 |
| sync_batches 幂等键重复 | 0 |
| seq 空洞/重复/首条非 0 | 0 |
| 终态 job 缺 finished_at | 0 |
| job 区间无消息 / 超出 max_seq_no | 0 |
| 未来时间戳 | 0 |
| 问题 first/last 与起止消息 message_time 不符 | 0 |
| 任务 started/finished 时间倒置 | 0 |

### 4.4 唯一数据异常：未分类目录计数

```sql
select c.id,c.name,c.question_count,count(qc.question_id) actual,
       c.question_count-count(qc.question_id) diff
from categories c
left join question_categories qc on qc.category_id=c.id
group by c.id,c.name,c.question_count
order by c.id;
```

结果：`categories.id=9 未分类`，`question_count=61`，实际 `question_categories` 关联 56，**多 5**。其余 8 个目录一致。

影响：A-13 目录树会显示“未分类 61”，A-08/A-20 的 `uncategorized_count` 是 56，用户会看到两个数字不一致。当前代码的 A-11 删除在验收库可正确递减（构造 q900003 挂目录 2，目录计数 1→0），因此开发库这 5 条更像历史测试残留，而非当前 A-11 必现缺陷。建议后续做一次只读盘点后按问题 ID 回填/重算，不在本轮清理。

### 4.5 M1.5 定位字段完整性

| 指标 | 值 |
| --- | --- |
| messages 总数 | 143 |
| `platform_message_id` 非空 | 143（100%） |
| `dom_locator` 非空 | 67（46.9%） |
| `dom_locator` 合法 JSON | 67 |
| 四个必填子字段（schema_version/adapter_version/message_index/text_hash）齐全 | 67 |
| conversations.url 为 http(s) | 51/51 |
| conversations.platform_conversation_id 非空 | 51/51 |

结论：`platform_message_id` 与 URL 达标；`dom_locator` 仅 67/143，未达到 AC-35 “四个必填子字段 100%”的口径。当前缺失集中在早期构造/测试数据，本轮同步请求也仅由测试脚本提供 3 个子字段，不能据此判定扩展实现有问题，但以当前开发库数据直接做 AC-35 验收会不通过。M1 接口与聊天室级跳转不受影响，M1.5 定位前需补采或回填。

### 4.6 其他观察（不作为缺陷）

- `questions.title_norm` 有 8 组重复（最大 16 条同名），均为历史构造/重复同步留下的独立问题；人工与自动标题均允许重名，未发现唯一键冲突。
- 会话 `last_message_at` 早于本地 `created_at` 是导入历史消息的正常现象，不是时间倒置。
- `sync_state` 与消息数一致：46 synced 均有消息，3 partial 均有消息，2 failed 均为 0 消息。
- `merge_logs` 与 `question_relations` 均为空，开发库没有归并痕迹；A-22/A-23 的验收在验收库用 Mock 自动归并产物完成。

## 5. 缺陷清单

### D-01（阻塞性）消息编辑/重新生成后的派生数据未刷新

- **契约**：docs/03 4.4.8 第 2596-2597 行；docs/05 TC-125/TC-126（P0）。
- **现象**：A-03 修改 assistant 消息 seq 7，`updated=1`、`edited_at` 有值、`occurrence.content_changed_at` 有值，但 `question_occurrences.answer_preview` 仍是旧回答；A-03 修改 user 消息 seq 8，`content_changed_at` 有值，但 conv333 没有新增 `title_refresh` job。
- **证据**：`run_incremental.py`、`run_edit_user.py`；DB 中 occurrence 304 `answer_preview` 仍为“先设置 MaxOpenConns...”，而消息 1317 已改为“连接池建议...”；conv333 jobs 仅 274/277/279，无 title_refresh。
- **代码证据**：`backend/internal/service/sync/service.go` 第 333-336 行只调用 `TouchContentChanged`，没有刷新 answer preview，也没有入队 title_refresh。
- **影响**：历史答案预览可能展示已被覆盖的旧回答；自动标题在用户编辑问题后不刷新。
- **建议**：在内容变更事务内，若该消息是某片段的 `answer_message_id`，刷新 `answer_preview`/`char_count`/`truncated`/`answer_status`；若 role=user 且所属问题 `title_source != manual`，按 `uk_job_range` 入队 `title_refresh` 或同步重算标题。修复后重跑 TC-125/TC-126。

### D-02（非阻塞，行为/口径偏差）A-08 多关键词不是 AND

- **契约**：docs/03 4.5.2（多关键词空格分隔 AND）、docs/05 TC-146（P0）。
- **现象**：`q=Gin Abort` 返回 0；`q=Gin` 返回 4，`q=Abort` 返回 2；实现按整串 `LIKE '%Gin Abort%'`。
- **影响**：用户输入多个关键词时漏检。
- **建议**：将 q 按空白切分，逐词对 title/keywords 做 AND；或若产品确定为短语搜索，同步修改 4.5.2 与 TC-146，避免“文档要求 AND、接口按短语”的双口径。按 TC-146 P0 严格执行时，此项也应视为阻塞。

### D-03（非阻塞，数据）开发库未分类目录计数多 5

- **现象**：`categories.id=9 question_count=61`，实际关联 56。
- **影响**：A-13 与 A-08/A-20 的未分类数字不一致。
- **建议**：只读盘点后按 `question_categories` 重算该目录；保留用户数据，不批量删除。当前代码 A-11 删除可正确递减，倾向历史残留。

### D-04（非阻塞，文档/契约）A-09 未返回 `answer_message_id`

- **契约**：docs/03 2.13.2 第 979 行说 M1 API 返回 `occurrence.conversation_url` 与 `occurrence.answer_message_id`；A-09 schema 与 contracts 样例均未列该字段。
- **影响**：M1 聊天室级跳转只用 URL，不受影响；M1.5 若按 2.13.2 取锚点会拿不到。
- **建议**：二选一收口：A-09 增加 `answer_message_id`（及可选 `answer_platform_message_id`），或把 2.13.2 改为“仅 DB 落库，M1 不返回”。

### D-05（非阻塞，文档/用例）A-04 非法 `sync_state` 返回 10003，TC-137 期望 10001

- **现象**：`sync_state=bogus` → 400/10003；docs/03 4.6 对枚举非法定义 10003，A-04 错误列表只写 10001/10005/20002。
- **建议**：把 TC-137 期望改为 10003，并在 A-04 错误列表补 10003；不建议改实现。

### D-06（非阻塞，契约细节）A-06 分页 `next_cursor=null` 但 `has_more=true`

- **现象**：page_size=3、共 10 条时 `page.has_more=true`、`next_cursor=null`；A-06 文档只约定 `after_seq`，没有定义 `page.next_cursor`。
- **影响**：前端若统一按 `next_cursor` 翻页会停住；按 after_seq 用最后一条 seq 则正常。
- **建议**：A-06 明确“用最后一条 seq 作为 after_seq”，或将 `next_cursor` 填为最后 seq，避免空值歧义。

### D-07（非阻塞，环境）Mock 任务 `skill_version=1.0.0`

- **现象**：验收库新任务 `provider=mock`、`model=mock-deterministic`、`skill_version=1.0.0`，与 docs/contracts 的 `seg-1.2.0`/`1.2.0` 不同。
- **判定**：Mock 包硬编码，非业务代码缺陷；真实模型任务才应写 1.2.0。本次不能据此判断真实管线版本字段。

### D-08（非阻塞，数据质量）`dom_locator` 仅 67/143

- **判定**：见 4.5；历史数据/测试脚本导致，M1 接口不受影响，M1.5 定位前需补采。若把 AC-35 直接套在当前开发库上，则不通过。

## 6. 未验证项与原因

| 项 | 原因 |
| --- | --- |
| A-02 `ready` 与 `not_ready`（503/50003） | 8081 为 Mock，`ai_configured=false`；未注入密钥，未破坏 DB 制造 not_ready |
| A-03 同 Key 首次仍在处理中的 429/30015 | Mock 处理过快，无法稳定卡在 processing；未人为锁库 |
| A-03 8MB 请求体 10006 | 按任务书“不必造满 8MB”，未构造 |
| A-03 24h 后重放 | 需等待或改时间，未做 |
| A-04 翻页前插入新问题不重复（TC-148） | 未在翻页窗口插入并发新数据 |
| A-08 `occurrences` 超过 20 截断、A-09 `occurrences_has_more` | 需构造 21 片段，未造 |
| A-11 两端日志清理（both from/to） | 未构造 merge_logs 两端夹具；仅验证基础删除 |
| A-16 事务中途失败回滚 | 未做故障注入 |
| A-19 partial 状态重试 | 未构造 partial job；failed 已覆盖 |
| 多用户越权/隔离 | 单用户库，无法构造第二用户 |
| 真实 DeepSeek 模型拆分/标题/分类/归并质量 | 8081 为 Mock；Leader 另行金标复跑 |
| Web 页面 5173 只读复跑 | Vite 代理固定 8080，8080 按 D3 停止；改 web 配置超出范围，引用 W3-01 既有 18/18 |
| 真实扩展页面采集/M1.5 定位 | 本轮不启动扩展真实页面；只验证 API 与落库字段 |
| A-07/A-21 | D2 延期，未测试，不计入 M1 |

## 7. 新增文件与数据影响

### 7.1 新增文件

- `tests/reports/m1-acceptance-2026-12-19.md`（本报告）
- 临时脚本（执行人工作目录，非仓库）：`m1lib.py`、`run_sync.py`、`run_sync_edges.py`、`run_read.py`、`run_questions.py`、`run_q_multi.py`、`run_patch.py`、`run_resplit.py`、`run_categories.py`、`run_jobs.py`、`run_retry.py`、`run_links.py`、`run_delete_resplit_edges.py`、`run_incremental.py`、`run_edit_user.py`、`run_64kexact.py`、`run_500exact.py`、`run_recycle.py`、`run_move.py`、`run_catcount_delete.py`、`run_final_snapshot.py`、`dev_consistency.py`、`dev_consistency2.py`、`dev_consistency.out.txt`

### 7.2 数据影响

- `ai_lens_dev`：仅 SELECT，未写入。复核仍为 57 问题 / 51 会话 / 53 任务（48/3/2）/ 143 消息。
- `ai_lens_m1_accept`：按任务允许写入，当前 58 问题 / 55 会话 / 57 任务 / 657 消息 / 59 片段 / 6 条 merge_logs。测试新增会话 333、334、900002、900003，任务 274/275/276/277/279，问题 q318/q319 及临时夹具。未 DROP 验收库；8081 与 3307 仍在运行；8080、5173 未启动。
- 未修改任何业务代码、迁移、文档、契约或既有测试断言。

## 8. docs/05 登记建议（只建议，不改文件）

| 位置 | 原文/现状 | 建议 |
| --- | --- | --- |
| line 3 版本头 | `v1.3.1` | 升 `v1.3.2`，摘要写“A-07/A-21 延期标注，不改变用例总数” |
| line 672 §5.3 标题 | `### 5.3 会话 A-04~A-07（TC-133~TC-140）` | 改为 `### 5.3 会话 A-04~A-06（TC-133~TC-140；A-07 延期不执行）` |
| line 683 后 | 无 A-07 说明 | 新增：`> **A-07 延期（D2，2026-12-19）**：删除会话接口未实现，本节不执行 A-07；TC-415、TC-417 保留为后续批次，不计入 M1 验收。` |
| line 766 §5.10 标题 | `### 5.10 概览与删除 A-20/A-21（TC-190~TC-195）` | 改为 `### 5.10 概览与删除 A-20/A-21（TC-190~TC-195；A-21 延期不执行）` |
| line 775 后 | 无 A-21 说明 | 新增：`> **A-21 延期（D2，2026-12-19）**：TC-192~TC-195 不执行，保留为后续批次；A-20 的 TC-190/TC-191 正常执行。` |
| line 1322 TC-415 | `删除会话与 job 并发` | 预期列后加 `（A-07 延期不执行）` |
| line 1324 TC-417 | `删会话级联` | 预期列后加 `（A-07 延期不执行）` |
| line 1064 覆盖表 | `删除 | TC-163~165、TC-192~195、TC-416/417` | 改为 `删除 | TC-163~165（A-11）、TC-416（A-11）；TC-192~195、TC-415、TC-417 延期不执行` |
| line 1139 AC-26 | `TC-193、TC-194、TC-195` | 行末加 `（A-21 延期，M1 不验收）` |
| line 1397 后版本记录 | 止于 v1.3.1 | 新增 `v1.3.2 | 2026-12-19 | A-07/A-21 按 D2 标记延期不执行；TC-192~195、TC-415、TC-417 保留后续批次；未改用例总数` |

## 9. docs/02 删除功能版本状态建议（只建议，不改文件）

| 位置 | 原文/现状 | 建议 |
| --- | --- | --- |
| line 3 | `版本：v0.4.1` | 升 `v0.4.2`，版本说明加：`按 D2 将 A-07 删除会话、A-21 按范围删除标注为 M1 未实现延期；M1 验收范围以 docs/13 的 21 接口为准。` |
| line 88 | `数据导出 | ... M1 已有按范围删除，隐私闭环不缺` | 改为 `数据导出 | ... 按范围删除（A-21）延期，M1 不提供该入口；隐私闭环以延期记录与后续批次为准` |
| line 314 BR-1.2 | `删除全部数据后授权状态保持` | 行末加 `（删除全部数据 A-21 延期，M1 不提供该入口）` |
| line 528 BR-7.6 | `删除会话：级联删除...` | 行末加 `（A-07 未实现、延期，不计入 M1）` |
| line 529 BR-7.7 | `删除平台数据 / 全部数据...` | 行末加 `（A-21 未实现、延期，不计入 M1）` |
| line 817 功能表 | `删除会话 | 任意会话 | 级联删...` | 行末加 `（延期，不计入 M1）` |
| line 871 AC-26 | `删除该会话；再删除全部数据` | 行末加 `（A-07/A-21 延期，M1 不执行；以 docs/13 为准）` |
| line 932 10.2-5 | `删除会话才级联` | 行末加 `（A-07 延期）` |
| line 933 10.2-6 | `需要“块级删除”接口...` | 行末加 `（A-21 延期）` |

## 10. 最终验收意见

- **正常 DeepSeek 同步闭环、21 接口可用性、主要幂等与错误码：通过。**
- **阻塞项**：D-01 编辑/重新生成后的 `answer_preview` 与 `title_refresh` 未实现，按 docs/05 P0 用例 TC-125/TC-126 不通过。建议修复后再签收。
- **非阻塞项**：D-02 多关键词 AND、D-03 开发库未分类计数、D-04 至 D-08 文档/字段/数据质量问题，可按后续批次收口。
- **A-07/A-21**：未实现、延期，不计入 M1，未测试。
