# tests：黑盒、契约与闭环测试（M1）

> 维护：测试与代码审查工程师　版本：v1.2（2026-12-17，Q3-01 新增 A-17/A-18/A-19、A-20、A-22/A-23、A-12、summary 对拍与金标评分工具）
> 依据：`docs/11`、`docs/12`、`docs/05`（v1.3.1 §5.15）、`docs/03` v1.3.4 4.1/4.2/4.4/4.6、`contracts/*.json`。
> 默认只做**黑盒验证**：不 import 后端代码，不直接连库。例外：闭环/清理/测试夹具使用本机 mysql 客户端（找不到则 `t.Skip` 或记日志），见 §5。

---

## 1. 目录

```
tests/
├─ go.mod                       独立 module：github.com/ai-conversation-lens/tests
├─ README.md                    本文件
├─ review-checklist.md          审查清单（通过/不通过/未验证 + 批次结论）
├─ gate1-report-template.md     Gate 1 报告模板
├─ gate1-report.md              Gate 1 复核报告（G1-20261215-01）
├─ reviews/
│  └─ q1-04-batch1.md           Q1-04 第一轮静态审查记录（文件:行号 + 修复建议）
├─ api/                         黑盒用例（35 个顶层用例）
│  ├─ client.go                 net/http 客户端、skip 判定、断言工具
│  ├─ goldset.go                黄金集加载器（离线）
│  ├─ dbtool_test.go            闭环/夹具专用：mysql 查询/清理辅助（找不到客户端则 skip 或记日志）
│  ├─ q301_helpers_test.go      Q3-01 共享辅助：contracts 字段集合、统一断言、job 轮询、worker 检查、夹具 SQL
│  ├─ client_test.go            配置/鉴权头/包裹解析（离线）
│  ├─ health_test.go            A-01、A-02、鉴权矩阵
│  ├─ sync_test.go              A-03 P0 用例（结束按会话清理）
│  ├─ questions_test.go         A-08 / A-09 / A-13 P0（Q3-01 补 summary 五键与 contracts/a08 对拍）
│  ├─ closed_loop_test.go       A-03 → worker → A-08 → A-09 → A-13 闭环
│  ├─ goldset_test.go           黄金集结构与标注校验（离线）
│  ├─ jobs_test.go              Q3-01：A-17、A-18、A-19（含 failed/partial 重试 → worker 再领取闭环）
│  ├─ links_test.go             Q3-01：A-22 detach / A-23 relink 主闭环与字段/日志/元数据不变量
│  ├─ links_errors_test.go      Q3-01：A-22/A-23 错误码 30016/30017/30019/30001/10001 与重名移出标题规则
│  ├─ overview_test.go          Q3-01：A-20 11 字段、与 DB/A-08/A-13 对拍、401
│  └─ resplit_test.go           Q3-01：A-12 幂等/终态复用/人工值保留重建/30008/30013/30001
├─ contract/
│  └─ contracts_test.go         contracts/ 样例形状、A-03 状态矩阵、Q3-01 a08/a17~a23 字段集合（离线，5 个顶层用例）
└─ tools/
   └─ gold_eval/
      └─ main.go                金标评分工具（独立 main，不进入 go test 默认用例；见 §2.2）
```

合计 **40 个顶层用例**（原 28 + Q3-01 新增 12：api 11 + contract 1），子用例 115 个。

## 2. 运行

### 2.1 自动化测试

```powershell
cd D:\code\AIConversationLens\tests

# 全部（服务未启动时，联机用例 skip，离线用例照常跑）
go test ./... -count=1 -v

# 只跑离线部分（不需要服务）
go test ./api -run "TestGoldenSet|TestConfig|TestAuthHeader|TestEnvelopeDecode" -count=1
go test ./contract -count=1

# 只跑 Q2-02 的只读 P0
go test ./api -run "TestA08_|TestA09_|TestA13_" -count=1 -v

# 只跑 Q3-01 新增的 11 个 api 用例
go test ./api -run "TestA17_|TestA18_|TestA19_|TestA20_|TestA22|TestA23|TestA12_" -count=1 -v

# 闭环（需要 worker=running；见 §6）
go test ./api -run TestClosedLoop -count=1 -v
go test ./api -run TestA19_RetryFailedJobReclaimedClosedLoop -count=1 -v
```

环境变量：

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `AILENS_BASE_URL` | `http://127.0.0.1:8080` | 后端基址（不含 `/api/v1`）；打 8081 临时实例时改这里 |
| `AILENS_TOKEN` | `dev-token` | Bearer token；与后端配置一致 |
| `AILENS_GOLD_DIR` | `../../testdata/gold` | 黄金集目录（相对 `tests/api`；`gold_eval` 会自动探测 `testdata/gold`） |
| `AILENS_MYSQL_BIN` | `D:\builder\MySQL80\bin\mysql.exe` | 闭环/清理/夹具用 mysql 客户端；不存在则依赖它的用例 skip 或清理记日志 |
| `AILENS_DB_HOST` / `PORT` / `USER` / `PASSWORD` / `NAME` | `127.0.0.1` / `3307` / `root` / 空 / `ai_lens_dev` | 与 `AGENTS.md` 的开发库一致；对临时实例跑测试时**务必同时把 `AILENS_DB_NAME` 指向该临时库** |

**服务不可用时**：`SkipIfUnavailable` 会 `t.Skipf` 并写明期望的启动方式，不会把没跑写成通过。
要真正执行，先启动后端（默认配置的 worker 开关见 `backend/configs/config.yaml` 与 §6）：

```powershell
cd D:\code\AIConversationLens\backend
go run ./cmd/server
```

### 2.2 金标评分工具 `gold_eval`（真实模型质量用）

独立 `main`（`tests/tools/gold_eval`），`go test ./...` 不会执行它。它**不读取、不打印任何模型 API key**；真实模型由目标实例自行注入配置。

```powershell
cd D:\code\AIConversationLens\tests

# 缺 AILENS_BASE_URL 或 AILENS_TOKEN 时：打印用法并以退出码 0 结束
go run ./tools/gold_eval

$env:AILENS_BASE_URL = "http://127.0.0.1:8081"   # 目标实例基址
$env:AILENS_TOKEN = "<该实例令牌>"
go run ./tools/gold_eval                          # 默认 G-01,G-03,G-06
go run ./tools/gold_eval -rooms G-03,G-06 -timeout 180s -poll 500ms   # 可选参数
go run ./tools/gold_eval -strict                   # 总体命中率 <75% 时退出码 3
```

- **数据**：与 backend 共用同一份 `testdata/gold`（`index.json` 与 `rooms/G-01.json`、`G-03.json`、`G-06.json` 的 `questions[].start_seq_no/end_seq_no`）。
- **流程**：对每个金标会话调用 A-03 同步（`create_split_job=true`，会话前缀 `q305-gold-*`）→ 轮询 A-17 等 job 终态（`succeeded|partial|failed|skipped|canceled`）→ 调 A-08/A-09 取该会话全部片段 → 与金标段计算闭区间 IoU → 贪心一对一匹配（按 IoU 降序），**IoU ≥ 0.8 记命中** → 输出每段明细（金标段 / 最匹配预测段 / IoU / HIT|MISS / 模型片段 / 多余片段）、每会话小计与总体汇总（目标 ≥75%）。
- **清理**：只清理本次 sync 响应返回的 conversation_id 对应数据（归并日志、目录关联、问题、片段、job、同步批、消息、会话），并查询残留计数=0；`-keep` 可保留。找不到 mysql 客户端时退化为调 A-11 删除本次问题，并明确提示会话/消息行仍需按 §5 手工清理。
- **注意**：对 8080 Mock 实例运行只能验证工具机制（实测 3/11=27.3%，非真实模型质量结论）；真实模型命中率需对注入真实模型的实例运行并记录 `provider/model/prompt_version/skill_version`。退出码：缺环境变量 0；运行/清理失败或房间未完成 1；`-strict` 未达 75% 为 3。

## 3. 用例清单

### 3.1 第一批（A-01~A-03、黄金集、契约）

| 用例 | 覆盖 | 断言要点 | 依据 |
| --- | --- | --- | --- |
| `TestA01_Health` | A-01 | 200、`code=0`、`status=ok`、`now` 是 RFC3339、`request_id` 与响应头一致、无需鉴权 | TC-101/102 |
| `TestA02_Ready` | A-02 | 200+ready/degraded（db=up、migration 非空、worker 枚举）或 503+50003+`data=null`；message 不泄露内部细节 | A-02 |
| `TestAuthMatrix` | 鉴权 | 无 token→401+20001；错 token→401+20002；正确→200；`/health*` 免鉴权 | TC-101 |
| `TestA03_InsertReplayAndDedupe` | A-03 | `inserted=3`、seq 0..2、`conversation_created=true`、`split_job=queued`；同键重放 `idempotent_replay=true`；新键同体 `unchanged=3`、`results=[]` | TC-113/115/123 |
| `TestA03_SameKeyDifferentBody` | A-03 | 409+30010，`data=null` | TC-116 |
| `TestA03_BatchLimit501` | A-03 | 400+30009 | TC-119 |
| `TestA03_Exact64KB` | A-03 | 65536 字节入库、`synced` | TC-120 |
| `TestA03_PartialOversized` | A-03 | 65537 字节被拒（10004），其余入库，`partial`，`max_seq_no` 正确，被拒条目不占 seq | TC-120、4.4.7 |
| `TestA03_RejectedResultNullShape` | A-03 | rejected 条目必须有 `message_id:null`、`seq_no:null` | 契约样例 |
| `TestA03_Incremental` | A-03 | 增量只追加、已有消息 unchanged、seq 接续 | TC-114 |
| `TestA03_EmptyBatchNewConversation` | A-03 | 新会话空批 400+30009 | 4.4.4 |
| `TestA03_MissingIdempotencyKey` | A-03 | 400+10001 | TC-118 |
| `TestA03_SyncGoldenConversation` | Q1-01×Q1-02 | 黄金集 G-01 的 12 条消息可直接同步，seq 0..11 | Q1-01/Q1-02 |
| `TestGoldenSet` | Q1-01 | 6 会话、每会话 ≥10 条、23 个标注、seq 连续、标注连续完整覆盖、标题规则、目录合法 | Q1-01 |
| `contract/*`（4 个） | 契约 | 27 个样例可解析；包裹完整；A-03 五态矩阵自洽；rejected 显式为 null | Q1-02 |

### 3.2 第二批 Q2-02（A-08/A-09/A-13 与闭环）

| 用例 | 覆盖 | 断言要点 | 依据 |
| --- | --- | --- | --- |
| `TestA08_PaginationNoGaps` | A-08 分页 | `page_size=10` 连翻到 `has_more=false`；id 无重复；总条数不少于首页 `total`；默认排序 `last_discussed_at` 非升序；后续页 `total` 可缺省 | 4.1.3、4.2.3 |
| `TestA08_CategoryUncategorizedAndSummary` | A-08 过滤 + summary | 未分类 total= A-13 未分类计数；目录 `include_children` 两种口径与 A-13 `question_count(_with_children)` 对齐；关键词命中项标题/关键词确实包含该词；状态筛选 `summary.total` 跟随筛选，分项分布不受 `display_status` 影响；**Q3-01 补：`data.summary` 恰好五键并与 `contracts/a08-questions.response.json` 逐键对拍、四项和=total** | 4.2.3、D-08 |
| `TestA08_BadParams` | A-08 异常 | 坏游标/page_size→10005；sort/display_status/布尔/超长 q→10001；不存在目录→30001；错误 `data=null` 且无内部细节 | 4.6 |
| `TestA09_DetailSchemaOrderAndMergeFlags` | A-09 | 顶层与片段字段集合；`is_primary` 唯一且 ≤2 目录；occurrences 按 `discussed_at DESC`；seq 边界；回答状态枚举与 rune 计数；`merged_at=null` ⇒ `merge_score=null`、`can_detach=false`；merged 片段的 `can_detach` 与 `occurrence_count` 语义 | 4.2.3、BR-8.8 |
| `TestA13_TreeShapeAndCounts` | A-13 | 顶层层级/path；未分类固定末位且 `sort_order` 最大；层级 ≤3；`with_children = 自身 + 子目录`；每个顶层计数与 A-08 子树 total 一致；`delete_impact` 与 A-08 同口径 | 4.2.4 |
| `TestClosedLoop_SyncToQuestions` | 闭环 | A-03 同步 G-01 的 12 条（唯一前缀）→ 等 worker ≤60s → A-08 按会话查到 → A-09 片段连续覆盖 0..11 → A-13 计数增加；顺带验证 A-14/A-10/A-16、A-12 的 30008/30013、merged/can_detach；结束清理 | `docs/12` Q2-02 |

### 3.3 第三批 Q3-01（新接口 P0、闭环、A-12 与 summary 对拍）

| 用例 | 覆盖 | 断言要点 | 依据 |
| --- | --- | --- | --- |
| `TestA17_JobDetailShapeAndNotFound` | A-17 | job 对象 20 字段与 `contracts/a17-job.response.json` 逐键一致；自建会话终态 succeeded 时 started/finished/duration/provider/model/prompt/skill 非空、error_* 为 null、`can_retry=(status∈{failed,partial})`；不存在 → 404+30012；坏 id/0/负数 → 400+10001；无 token → 401+20001；错误 `data=null` | TC-184/185 |
| `TestA18_JobListFiltersAndCursor` | A-18 | `conversation_id` 过滤、重复 `status` 去重；本会话恰 2 job（split+resplit），`page_size=1` 两页不重不漏且顺序 = DB `created_at DESC,id DESC`，第 2 页省略 `total`、`next_cursor=null`；列表项与 A-17 单查同口径；空结果 `items=[]`；全局 status 过滤与 DB 计数对拍；坏游标 → 400+10005；坏 status/`conversation_id` → 400+10001；无 token → 401+20001 | TC-186 |
| `TestA19_RetryErrorsAndIdempotency` | A-19 | succeeded → 409+30013 且 job 不变；不存在 → 404+30012；坏 id/0 → 10001；无 token → 401+20001；queued（夹具 attempt=2/error_code 保留）→ 200 `idempotent=true`、attempt/error_*/created_at 原样；running（夹具租约）→ 200 `idempotent=true`、status/attempt/started_at 不变、`can_retry=false`；data/job 字段集合与 contracts/a19 一致 | TC-188/189 |
| `TestA19_RetryFailedJobReclaimedClosedLoop` | A-19 × worker 闭环 | 自建 job 经 SQL 夹具置 failed（attempt=3,error=40001）→ A-17 `can_retry=true` → A-19 `idempotent=false`、同一 job.id、queued、attempt=0、error_*/started/finished/duration/stats 清空、created_at 不变 → worker 再次领取后终态 succeeded（attempt=1、duration_ms>0、error=null、A-18 同 job succeeded、conv 的 split job 行数仍 1）；partial 同样重试成功；不触碰库内他人/历史 failed job | TC-187 |
| `TestA20_OverviewShapeCountsAndAuth` | A-20 | data 严格 11 字段（与 `contracts/a20-overview.response.json` 一致）；与同刻 A-08（total/summary.needs_retry/uncategorized）、A-13（顶层 with_children 之和、未分类计数）及 DB 同口径 SQL 对拍全部计数与 `last_synced_at=MAX`；`sync_*` 四项 + synced = 会话总数；只读连续 GET；无 token → 401+20001、错 token → 401+20002 | TC-190/225 |
| `TestA12_ResplitIdempotentAndTerminalReuse` | A-12 | 首次 resplit：data 4 键 + job 9 键、`job_type=resplit`、`from=0,to=max`、`attempt=0,max_attempts=3`、removed=1 kept=1；queued（夹具 attempt=1/error 保留）与 running 时 `idempotent=true`、返回同一 job、removed=kept=0、不写 DB；failed 终态复用同一 `job.id`（行数不增、`idempotent=false`、queued、attempt=0、created_at 不变），DB 观察到重置行（error/lease/started/finished/duration/stats 清空、priority=3、next_retry_at 可立即领取），随后 worker 重建 succeeded 且人工标题保留 | TC-166/167 |
| `TestA12_ResplitPreservesManualValuesAndRebuilds` | A-12 × A-10 | 6 条消息 → 3 问；q1 人工标题+人工分类、q2 仅人工标题；对自动值 q3 调 A-12：removed=1 kept=2、job 终态 succeeded；q1/q2 标题/来源/分类/原片段 id 保留；旧 q3 → 404+30001；重建自动问题新 id 且片段 [4-5]，三段连续覆盖 0..5；自建目录计数仍 1，A-08 子树与 A-13 一致，全量 total 与 A-13 合计一致 | TC-168 |
| `TestA12_ResplitErrors` | A-12 | 问题不存在 → 404+30001；坏 id → 400+10001；无 token → 401+20001；问题无片段 → 409+30013 且不新增 job；会话行已删 → 404+30008 且不新增 resplit job | TC-169 |
| `TestA22A23_DetachRelinkRoundTrip` | A-22/A-23 | SQL 夹具构造 merged 片段（0.870）→ A-22 移出：响应 6 字段对拍 contracts/a22、新问题逐字继承标题/摘要/关键词/目录、原问题 2→1、片段 merged_at=null 且保留 merge_score、1 条 detach 日志；重复移出 200 `already_detached=true` 不新建不写日志；A-23 指回：`source_question_deleted=true`、目标恢复 2、目标标题/摘要/关键词/目录不变、片段 merged_at 非空、merge_score=null、can_detach=true、源问题 404+30001、relink 日志 score=NULL；再次 A-22 移出成功；relink 到另一问题后原样重复 200 `already_linked=true` 不写日志不改计数，`target==当前归属` 也幂等；最终 3 问各 1 片段覆盖 0..5、目录 A-08/A-13 对拍、清理后会话与日志残留 0 | TC-204/205/209/213/214/226/228/232/233/234/237 |
| `TestA22A23_ErrorCodes` | A-22/A-23 异常 | 30016（detach 两向配错、relink 配错）；30017（`merged_at=null`；单片段但 merged_at 非空）；30001（片段/问题/目标不存在）；10001（缺/空/0/负/字符串 target、坏路径 id）；30019（撤回到已删原问题且有 detach 日志；源问题已删优先于幂等）；错误 `data=null` 且归属/计数/日志零变化；片段已在 target 且源存在 → 200 `already_linked=true` | TC-206/207/208/211/229/230/231/240 |
| `TestA22_DetachTitleDuplicateRule` | A-22 标题规则 | A-10 使另一问题与主问题同名后移出：新标题 = 原标题 + 全角括号会话标题简称（含会话标题前缀）、≠ 原标题、≤40 rune、不含“移出/拆分”、原问题与重名问题标题不被改写 | TC-205、R-10、03 v1.3.4 |
| `contract::TestQ301SamplesShape`（离线） | contracts | a08 summary 五键且四项和=total=page.total；a17 job 20 字段；a18 items[] 复用 A-17 字段 + page 四键；a19 两组样例 data/job 键；a20 11 字段；a22/a23 正常与幂等 data 键一致、请求体字段正确 | Q1-02 延伸 |
| `tools/gold_eval`（独立 main） | 金标评分 | 见 §2.2：IoU ≥0.8 记命中、每段与汇总、自清理、不读不打印 API key、缺环境变量打印用法退出 0 | AC-06、docs/05 §4.3/§4.5 |

## 4. 已知口径与未验证

- **A-12 错误码**（03 v1.3.4 已定）：路径问题不存在 404+30001；所属会话已删 404+30008；无片段/无可整理内容 409+30013；`idempotent=true` 仅命中会话已有 `queued|running` job 的情况。A-19 任务不存在统一 404+30012（非 30001）。用例按此断言。
- **A-12 终态复用与 `next_retry_at`**：docs/03 2.7.2 写“复用时 `next_retry_at=now`”，当前实现对终态复用行置 `next_retry_at=NULL`（同样立即可被 worker 领取）。用例断言可观察行为（复用同一行、queued、attempt=0、error/lease/时间/stat 清空、可立即领取），不对 NULL 与 now 的写法二选一；若后续契约要求严格写 now，请同步改 2.7.2 或实现，并更新本说明。
- **merged 片段夹具**：当前 Mock 归并尚未产生 merged 片段，A-22/A-23 用例在**自己的会话**中用 SQL 把自建问题的片段归并进主问题（`merged_at=now, merge_score=0.870`，删除空壳），仅动自建数据并在清理中回收；不是对真实自动归并路径的验证（归并落库由 B3-02 负责）。
- **A-19 失败重试闭环**：不重试库内已有的 failed job（8080 上的 3 个历史 failed job 属他人数据，未触碰）。用例对**自建 job** 用 SQL 夹具置 failed/partial 后走 A-19 → worker 领取 → 终态 succeeded，8080 与 8081 临时库均通过；Mock 处理约 10ms，轮询可能看不到 `running` 瞬间，以终态 `attempt=1/started_at/finished_at/duration_ms` 与同一行 id 为“再次领取”的证据。
- **A-12 幂等/复用的竞态**：worker 每秒领取 queued job，用例用 `next_retry_at` 未来值固定 queued、用夹具租约固定 running；终态复用后的 queued DB 行在响应后立即查询，若被 worker 抢先领取则等终态后重做 failed 夹具（最多 6 次），响应字段每次都严格断言。
- **summary 与概览口径**：`overview.incomplete_count` 统计 `has_incomplete_occurrence=1` 的全部问题，A-08 `summary.incomplete` 只统计 `display_status=incomplete`（`ready` 且含不完整片段）；用例断言 `incomplete_count ≥ summary.incomplete` 并以 DB 同口径为准确值；`needs_retry_count` 与 `summary.needs_retry` 恒等已对拍。
- **未验证**：真实模型拆分 IoU 与 75% 达标（`gold_eval` 已就绪，需对注入真实模型的实例复跑；对 8080 Mock 仅机制验证 3/11）；自动归并（B3-02）接入后 A-22/A-23 的真实 merged 入口；A-23 跨平台（doubao/kimi）归并/relink；A-22 自定义 `title`/`category_ids` 覆盖分支与 304/40 rune 截断边界；`from_question_deleted` 防御分支（正常路径被 30017 拦截，构造需绕过计数，不易经 API 触发）；并发移出/relink 与并发写死锁；1000 问题性能；A-18/A-20 在 1000 问题下的性能；`occurrences > 20` 截断；A-12 `max_seq_no < 0` 分支（仅能经非 HTTP 构造，用例覆盖的是“问题无片段 → 30013”）。
- **历史残留**：第一批的 `q102-*`/`gold-*` 及早期联调数据可能仍在开发库；Q3-01 用例只清理自己的 `q301-`~`q305-` 数据（含 `question_merge_logs`）。既有 `TestA03_BatchLimit501` 因 400+30009 会在 `sync_batches` 留 1 条 `conversation_id=NULL` 的失败幂等记录（非本批新增，按幂等表设计保留 24h；不影响会话/问题计数）。
- **只读用例假设执行期间没有并发写入**：`TestA08_*`、`TestA09_*`、`TestA13_*`、`TestA20_*` 以同刻对拍与有限重试容忍瞬时变化；与扩展 E2E 或其它写用例同时跑仍可能抖动，建议整套串行执行。空库（如新建临时库）上 `TestA08_PaginationNoGaps` / `TestA08_CategoryUncategorizedAndSummary` / `TestA09_DetailSchemaOrderAndMergeFlags` 会因“库内没有问题数据”skip，属预期。

## 5. 数据隔离与清理

- 每次运行用 `api.UniqueSuffix()` 生成唯一后缀：Q3-01 同步前缀 `q301-`（jobs）/`q302-`（links）/`q304-`（resplit）/`q305-gold-`（gold_eval）；只读 overview 用例不写数据；分类名用 `R<6位>`/`C<6位>`；平台消息 id 带同一前缀。
- `postSyncOK` 在 `t.Cleanup` 自动按会话 id 清理；Q3-01 的 `cleanupConversationByID` 先按本会话片段的 `occurrence_id` 删除 `question_merge_logs`，再删目录关联 → 问题 → 片段 → job → 幂等批 → 消息 → 会话；`cleanupConversationData` 额外先按显式问题 id 清理（覆盖片段已删/会话行已删/空壳已删的用例）。
- 清理依赖 mysql 客户端（见 §2）；找不到时只记日志并在报告里写“未清理”。Q3-01 每个写用例在结束时显式调用 `cleanupConversationData` 并断言按会话查询归零/日志残留 0（适用处），`t.Cleanup` 再兜底一次。
- 需要手工清理时（只删测试前缀，先 SELECT 确认库名与范围）：

```sql
-- 仅限 ai_lens_dev；把 q102- 换成 q301- / q302- / q304- / q305- 可清其他批
SELECT id, platform_conversation_id FROM conversations WHERE platform_conversation_id LIKE 'q102-%';
DELETE FROM question_merge_logs
 WHERE occurrence_id IN (SELECT o.id FROM question_occurrences o JOIN conversations c ON c.id = o.conversation_id
                          WHERE c.platform_conversation_id LIKE 'q102-%');
DELETE qc FROM question_categories qc
  JOIN question_occurrences o ON o.question_id = qc.question_id
  JOIN conversations c ON c.id = o.conversation_id
 WHERE c.platform_conversation_id LIKE 'q102-%';
DELETE q FROM questions q
 WHERE q.id IN (SELECT o.question_id FROM question_occurrences o
                  JOIN conversations c ON c.id = o.conversation_id
                 WHERE c.platform_conversation_id LIKE 'q102-%');
DELETE FROM question_occurrences WHERE conversation_id IN (SELECT id FROM conversations WHERE platform_conversation_id LIKE 'q102-%');
DELETE FROM split_jobs          WHERE conversation_id IN (SELECT id FROM conversations WHERE platform_conversation_id LIKE 'q102-%');
DELETE FROM sync_batches        WHERE conversation_id IN (SELECT id FROM conversations WHERE platform_conversation_id LIKE 'q102-%');
DELETE FROM messages            WHERE conversation_id IN (SELECT id FROM conversations WHERE platform_conversation_id LIKE 'q102-%');
DELETE FROM conversations       WHERE platform_conversation_id LIKE 'q102-%';
```

> 不要按时间或标题模糊删除；`gold-*` 可能是他人联调样本，清前先确认。对临时库跑整套测试时，先停/清临时库后 `DROP DATABASE`。

## 6. worker 依赖

- `TestClosedLoop_SyncToQuestions`、`TestA17_*`、`TestA18_*`、`TestA19_*`、`TestA12_*`、`TestA22*`：在需要 worker 的步骤前读 `GET /health/ready`；`worker=running` 正常执行，`worker=disabled/paused` 时 `t.Skip` 并写明原因（不写成通过）；等待终态 60s（`gold_eval` 默认 180s/房间），超时失败并打印最后状态。终态集合含 `partial`（docs/03 2.7.1）。
- `TestA19_RetryFailedJobReclaimedClosedLoop` 需要 `worker=running` + mysql 客户端 + A-19 可用：除自建 job 行的 SQL 夹具外全部走 HTTP。
- `TestA20_*`、`TestA08_*`、`TestA09_*`、`TestA13_*` 只读，不要求 worker，但结果会随库内数据变化。
- 8080 开发实例（`backend/configs/config.yaml` 的 `worker_enabled` 为 true 时）已在跑，不要重复启动；临时实例（如 8081）用环境变量覆盖，例：

```powershell
# 仅在隔离验证时使用：独立库 + 8081 + worker 开启 + Mock AI（不要设置 DEEPSEEK_API_KEY）
mysql -h 127.0.0.1 -P 3307 -u root -e "CREATE DATABASE ai_lens_q301_verify CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;"
cd D:\code\AIConversationLens\backend
$env:AILENS_SERVER_PORT='8081'; $env:AILENS_DB_NAME='ai_lens_q301_verify'
$env:AILENS_QUEUE_WORKER_ENABLED='true'; $env:AILENS_MIGRATE_AUTORUN='true'; $env:AILENS_AUTH_EXTENSION_TOKEN='dev-token'
Remove-Item Env:DEEPSEEK_API_KEY -ErrorAction SilentlyContinue; Remove-Item Env:AILENS_AI_API_KEY -ErrorAction SilentlyContinue
go run ./cmd/server
# 另开终端跑测试（AILENS_DB_NAME 必须与临时库一致，清理才会落在临时库）
cd D:\code\AIConversationLens\tests
$env:AILENS_BASE_URL='http://127.0.0.1:8081'; $env:AILENS_TOKEN='dev-token'; $env:AILENS_DB_NAME='ai_lens_q301_verify'
go test ./... -count=1 -v
# 结束后停掉 8081 进程并 DROP DATABASE ai_lens_q301_verify
```

## 7. 设计取舍

| 取舍 | 原因 |
| --- | --- |
| 只用标准库 `net/http` | 黑盒要能离线编译、零依赖，避免版本漂移 |
| 请求/响应结构在测试内镜像 | 黑盒不能 import 后端 DTO；字段名以 `docs/03` 与 `contracts/` 为准 |
| Q3-01 字段集合直接读 `contracts/*.json` 对拍 | 样例与断言同源，接口字段一旦偏离契约立即失败（a08/a17/a18/a19/a20/a22/a23） |
| 服务不可用/worker 未启用用 skip | 环境不是被测对象；但 skip 原因会出现在 `-v` 输出，报告里必须转写为“未验证” |
| 闭环/夹具允许 mysql 客户端 | M1 没有 A-07/A-21 等删除与直接查看 job 的完整手段；等待终态、清理与构造 merged/failed 夹具需直连；仅在 `*_test.go` 与 `tools/gold_eval` 中使用，不影响生产代码 |
| 夹具只动自建数据 | 不用库内他人/历史 failed job 或 merged 片段；所有夹具 SQL 都带本用例自建会话/问题/片段 id，并在结束时清理 |
| 自动清理而非手工 | Q2-01 记录了“每轮留 28 会话”的 P2；Q2-02 起改为 `t.Cleanup` 自动清理并验证残留 0；Q3-01 继续覆盖 `question_merge_logs` 与日志残留断言 |
| `gold_eval` 独立 main 且不读模型密钥 | 真实模型由运行实例注入；工具只做 HTTP 黑盒同步/取片段与自建数据清理，便于对任意实例（8081/真实模型）复跑，不把密钥带进测试进程 |
| `gold_eval` 的 IoU 按消息闭区间与贪心一对一 | 与 `testdata/README.md` §6.3 及 docs/05 §4.3 口径一致；命中阈值 0.8，总体目标 75% |
