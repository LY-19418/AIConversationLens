# M1 接口契约样例（contracts）

> 版本：v1.4　日期：2026-12-19　维护：Leader（D1 文档收口；v1.4 批次 B 文档收口，原维护：系统架构师）
> 依据：`docs/03-架构评审与API契约.md` v1.3.6（第 4 章）、`docs/09-浏览器扩展同步协议.md` v1.0、`docs/11-M1第一批开发任务书.md` G0-01
> 状态：**全部为构造样例**。不含真实用户数据、真实会话、真实 Token 或真实平台 ID；所有数字与标题均为手工编造，仅用于字段形状、状态分支与联调对照。

---

## 1. 使用方式

- 扩展（E1-04）、Web（W1-01）、测试（Q1-02）可用这些文件对齐字段名、嵌套结构与状态分支。
- 文件是**响应包裹的完整样例**（`code / message / data / request_id`），不是可直接 `INSERT` 的数据，也不代表真实分页结果。
- 需要真实分页时，`cursor` 必须由服务端生成；样例中的游标是按 `docs/03` 4.1.3 规则编码的假值（`base64("<unix_ms>|<id>")`）。
- 需要触发 `rejected` 的样例，用「超过 191 字符的 `platform_message_id`」构造，避免在仓库里塞 64KB 正文；服务端同样按 `10004` 拒绝（`docs/03` 4.4.2）。

## 2. 文件清单

| 文件 | 接口 | 覆盖点 | HTTP |
| --- | --- | --- | --- |
| `a01-health.response.json` | A-01 `GET /health` | 存活检查；不查库 | 200 |
| `a02-health-ready.response.json` | A-02 `GET /health/ready` | `ready`；DB、迁移版本、worker | 200 |
| `a02-health-not-ready.response.json` | A-02 `GET /health/ready` | `not_ready` → `50003` | 503 |
| `a03-sync.request.inserted.json` | A-03 `POST /conversations/sync` | 首次同步 3 条；`base_seq_no=-1`；含 `dom_locator` | — |
| `a03-sync.response.inserted.json` | A-03 | `inserted=3`、seq 0..2、`conversation_created=true`、入队 job、游标 | 200 |
| `a03-sync.response.unchanged.json` | A-03 | 新幂等键 + 相同内容：`unchanged=3`、`results=[]`、`split_job=null` | 200 |
| `a03-sync.request.incremental.json` | A-03 | 增量：`base_seq_no=2`；1 条合法 + 1 条超长 ID | — |
| `a03-sync.response.partial.json` | A-03 | `inserted=1` + `rejected=1`、`sync_state=partial`、游标接续到 3 | 200 |
| `a03-sync.request.rejected.json` | A-03 | 只有 1 条、且该条超长 | — |
| `a03-sync.response.rejected.json` | A-03 | 全部 rejected：`sync_state=failed`、`max_seq_no=-1` | 200 |
| `a03-sync.response.replay.json` | A-03 | 同键同体重放：`idempotent_replay=true`，其余同首次 | 200 |
| `a08-questions.query.json` | A-08 `GET /questions` | 查询参数集（**不是请求体**；样例为不筛选的默认列表） | — |
| `a08-questions.response.json` | A-08 | 游标分页、顶层 `data.summary` 五键计数、`page.total`、跨平台 `source_platforms`、摘要 | 200 |
| `a09-question-detail.response.json` | A-09 `GET /questions/{id}` | 详情 + 两条片段（deepseek/doubao）、`can_detach`、`merged_at` | 200 |
| `a09-question-detail.not-found.response.json` | A-09 | `30001` | 404 |
| `a17-job.response.json` | A-17 `GET /jobs/{id}` | 失败任务全字段、`stats.degraded`、`can_retry=true` | 200 |
| `a18-jobs.query.json` | A-18 `GET /jobs` | 查询参数集（`conversation_id` + 重复 `status` + 分页） | — |
| `a18-jobs.response.json` | A-18 | `items[]`（同 A-17 对象）+ `page`，`failed`/`partial` 两种 `can_retry` | 200 |
| `a19-job-retry.response.json` | A-19 `POST /jobs/{id}/retry` | 首次重试：`idempotent=false`、`status=queued`、`attempt=0`、`error_*` 清空 | 200 |
| `a19-job-retry.idempotent.response.json` | A-19 | 幂等命中：`idempotent=true`、`status=running`、不重置 | 200 |
| `a20-overview.response.json` | A-20 `GET /overview` | 10 个计数字段与 `last_synced_at` | 200 |
| `a22-detach.request.json` | A-22 `POST /questions/{id}/occurrences/{occurrence_id}/detach` | 可选体：只传 `category_ids`，标题走继承 | — |
| `a22-detach.response.json` | A-22 | 正常移出：`already_detached=false`、`inherited` 三项、原问题剩余 1 条 | 200 |
| `a22-detach.already.response.json` | A-22 | 重复移出：`200 + already_detached=true`，不建问题 | 200 |
| `a23-relink.request.json` | A-23 `POST /questions/{id}/occurrences/{occurrence_id}/relink` | 请求体只有 `target_question_id` | — |
| `a23-relink.response.json` | A-23 | 正常重新关联：`already_linked=false`、目标片段数 3 | 200 |
| `a23-relink.already.response.json` | A-23 | 幂等命中：`200 + already_linked=true`，计数不变 | 200 |

## 3. A-03 状态矩阵（对应 `docs/03` 4.4）

| 场景 | `batch` 关键值 | `results` | `sync_state` | 样例 |
| --- | --- | --- | --- | --- |
| 首次插入 | inserted=N | 只含 inserted | `synced` | `...response.inserted.json` |
| 内容未变 | unchanged=N | `[]`（不返回 unchanged） | `synced` | `...response.unchanged.json` |
| 部分拒绝 | inserted>0、rejected>0 | inserted + rejected | `partial` | `...response.partial.json` |
| 全部拒绝 | rejected=N、inserted=0 | 只含 rejected | `failed` | `...response.rejected.json` |
| 同键重放 | 与首次一致 | 与首次一致 | 与首次一致 | `...response.replay.json` |

补充规则（样例已体现）：

- `results[]` **不返回 `unchanged`**；全为 unchanged 时是空数组，计数仍在 `batch`。
- `rejected` 条目的 `message_id` / `seq_no` 为 `null`，并带 `error_code` / `error_message`；被拒绝的消息不分配 seq，因此留空洞。
- `cursor.max_seq_no` 是本次落库后的最大 seq；首次全部被拒时为 `-1`（`conversations.max_seq_no` 初值）。
- `options.base_seq_no` 只是提示，服务端不信任；样例用 `-1` / `2` 表示首次与增量。

## 4. 通用约定

| 项 | 样例取值 | 说明 |
| --- | --- | --- |
| Base URL | `http://127.0.0.1:8080/api/v1` | 文件里只写路径语义，不重复前缀 |
| 鉴权 | `Authorization: Bearer <token>` | A-01/A-02 以外都要；样例不写 Token |
| 幂等头 | `Idempotency-Key: <uuid>` | 只在 A-03；每批一个，不放在 body |
| 时间 | RFC3339 带 `+08:00` | 库内存 UTC，接口输出带时区 |
| 包裹 | `{code, message, data, request_id}` | 失败时 `data=null`，需要时加 `details` |
| ID | 9001 / 91001 / 93001 等 | 全部编造，仅保证同一样例内自洽 |

A-08 的筛选参数（样例只用了 `sort` 与 `page_size`，其余按 `docs/03` A-08）：`category_id`、`include_children`、`uncategorized`、`q`、`display_status`、`conversation_id`、`cursor`。`page.next_cursor` 无更多时为 `null`，`total` 只在第一页返回。

## 5. 与 `docs/03` 示例的差异（只记录，不改 03）

1. **A-02 示例缺 `message`**：03 第 4 章示例写作 `{"code":0,"data":{...},"request_id":"..."}`，但 4.1.1 规定包裹必含 `message`。样例按 4.1.1 补了 `"message":"ok"`。
2. **A-02 的 `migration` 用 `"0004"`**：03 示例是 `"0003"`，那是 0004 迁移加入前的写法；按 08 §5，M1 执行到 0004。
3. **A-03 `rejected` 的触发方式**：03 示例用「消息内容过长」，这里用「`platform_message_id` > 191 字符」，两者都归 `10004`，样例更紧凑。真实 64KB 正文的用例应由测试动态生成。
4. **A-08/A-09 的目录与标题**：03 的 A-09 示例用 `Gin` 二级目录（id=3、`/1/3/`）；本样例用种子目录 `编程开发`（id=1、`/1/`），与 08 §6.3 的实际种子一致。字段形状不变。
5. **`occurrences_has_more`**：03 A-09 只在「超过 20 条」时说明会返回 `true`；样例显式给 `false`，便于前端一次读全字段。
6. **A-08 `data.summary` 已同步**：v1.1 起 03 v1.3.2/v1.3.3 与样例都有五键计数，不再算差异；样例值满足 `processing + ready + needs_retry + incomplete = total`。
7. **A-18 游标编码**：03 v1.3.3 已定义 `base64(created_at_unix_ms + "|" + id)`；样例 `next_cursor` 按该规则构造，不是服务端真实返回值。
8. **提示词与 skill 版本**：v1.3 起 A-17/A-18/A-19 样例统一为 `prompt_version: seg-1.2.0`、`skill_version: 1.2.0`（此前 v1.2 为 `seg-1.1.0` / `1.1.0`）；`duplicate-detection` 自身仍为 `1.0.0`，不随拆分 skill 升版。
9. **`title_refresh` 的版本例外（v1.4）**：`job_type='title_refresh'` 的任务记录 **enrich 阶段**版本 `prompt_version=enrich-1.0.0`、`skill_version=1.0.0`，样例中的 `seg-1.2.0/1.2.0` 只代表拆分任务，不适用于该类型。字段形状不变，只说明取值口径。

以上 9 条都不改变字段名、类型或业务语义，不构成契约变更。

## 6. 未覆盖

- 未覆盖 A-04~A-07、A-10~A-16、A-21 的样例；本轮新增 A-17~A-20、A-22、A-23。其中 A-07 删除会话、A-21 按范围删除数据已按 Leader 裁定 D2 正式延期，标记为未实现，不计入 M1 最小交付验收，样例留待后续批次。
- 未覆盖 400/401/409 的完整错误矩阵，只给了 A-02 的 `50003` 与 A-09 的 `30001` 各一条；错误码以 `docs/03` 4.6 为准。
- 未覆盖 A-22 的防御分支 `from_question_deleted`（`occurrence_count` 减到 0，不应发生）与 A-23 的 `30016/30019` 错误样例。
- 未验证这些样例能被现有实现逐字段接受：A-17~A-23 已由 B3-01 实现并通过 M1 验收（A-07/A-21 除外，已延期），字段一致性以 `docs/03` v1.3.6 文本为准。
- 不含真实用户数据；请勿把样例 ID 当作开发库里的真实主键。

## 7. 实现状态与口径补充（v1.4，2026-12-19）

本节只说明状态与统计口径，**不新增或修改任何接口字段、错误码、路由与样例文件**。

### 7.1 版本与实现状态

| 项 | 状态 |
| --- | --- |
| 契约文本 | `docs/03` v1.3.6；本 README v1.4 与其对齐 |
| 已实现并通过 M1 验收 | A-01~A-06、A-08~A-20、A-22、A-23（21 个必需接口） |
| 明确延期、标记未实现 | A-07 删除会话、A-21 按范围删除数据 |
| 样例文件 | 本次未改动任何 `*.json`，仅更新本说明 |

### 7.2 `stats` 是自由对象

- A-17/A-18 的 `stats` 只是原样透传的 JSON 对象，**键集合不固定**，前端不得依赖固定键、不得因为出现新键而报错。
- 当前已出现的键：拆分侧 `segments/tokens_in/tokens_out/normalized/degraded/match_*`；标题刷新侧 `title_refresh_candidates/title_refresh_updated/title_refresh_skipped/title_refresh_failed/title_refresh_divergent/title_refresh_match_calls/degraded`。
- 新增键属于说明性扩展，**不构成 A-17/A-18 契约变更**，也不影响 A-18 的 `items[]` 与 `page` 分页。

### 7.3 A-19 对 `title_refresh` 的重试边界

| 终态 | 是否可重试 | 说明 |
| --- | --- | --- |
| `failed`（技术异常用尽重试） | 可以，返回 `idempotent=false` 并置 `queued` | 重跑重新读取当前正文与当前预览 |
| `skipped`（分歧、AI 失败、空/非法标题、Match 不可用） | **不可以，返回 409 `30013`** | 软跳过不是故障；需用户再次编辑触发新任务 |
| `succeeded` / `canceled` | 不可以，`30013` | 原规则不变 |

重试不会写 D-05′ 兜底片段：`title_refresh` 不是拆分任务，降级片段只属于 `split`/`resplit`。

### 7.4 版本记录

| 版本 | 日期 | 变更 |
| --- | --- | --- |
| v1.3 | 2026-12-19 | D1 文档收口：A-08 `data.summary` 五键、A-17~A-20/A-22/A-23 样例与 03 v1.3.2~v1.3.5 对齐；提示词与 skill 示例升到 `seg-1.2.0`/`1.2.0` |
| v1.4 | 2026-12-19 | 批次 B：依据升到 03 v1.3.6；新增第 7 节说明实现状态、`stats` 为自由对象及 `title_refresh_*` 新键、A-19 对 `title_refresh` 的重试边界；第 5 节补 `title_refresh` 记录 enrich 阶段版本的例外；第 6 节把"B3-01 实现中"更新为已实现并通过 M1 验收。**未改任何接口字段、错误码、路由与样例文件** |
