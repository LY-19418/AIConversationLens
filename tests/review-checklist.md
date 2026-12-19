# 代码审查清单（M1 · Gate 1）

> 维护：测试与代码审查工程师　版本：v1.1（2026-12-15，Q2-01 Gate 1 复核后更新 B/C/E/F/H 已复核项；结论见 `tests/gate1-report.md`）
> 适用：M1 第一批及后续每个 Gate。事实来源：`docs/02`、`docs/03`、`docs/08`、`docs/11`、根 `AGENTS.md`。
> 使用方式：逐项填「通过 / 不通过 / 未验证」，并在「证据/备注」写命令、文件:行号或回报链接。
> **三条硬规则**：开发者自测不等于验收；不得为过测放宽阈值；没跑的项必须写「未验证」，不能写「通过」。

---

## 0. 结论口径

| 结论 | 含义 | 允许出现在 Gate 通过时吗 |
| --- | --- | --- |
| **通过** | 有可复现证据（命令输出、用例、截图、文件:行号）支撑该项 | 是 |
| **不通过** | 有证据表明不符合契约/需求，或存在阻断缺陷 | 否（P0/P1 必须修复或经 Leader 书面豁免） |
| **未验证** | 没有执行、环境不具备、或证据不可复现 | 是，但必须逐条列入报告「未执行清单」 |

严重度：

| 级别 | 定义 | 处理 |
| --- | --- | --- |
| **P0** | 数据错误/丢失、鉴权绕过、契约主路径不可用、Gate 必达项失败 | 阻断 Gate，立即修 |
| **P1** | 边界行为错误、错误码/字段偏离契约、可能误导用户 | 本批修，或 Leader 书面豁免并登记 |
| **P2** | 可维护性、文案、日志、性能隐患 | 可延到下一批，但必须登记 |

---

## A. 模块边界与依赖（越界即返工）

| ID | 检查点 | 怎么判定 | 结论 | 证据/备注 |
| --- | --- | --- | --- | --- |
| A-01 | 只改自己目录（`tests/**`、`testdata/**`） | `git status`/文件时间线；对照 `AGENTS.md` §3 | 待判定 | |
| A-02 | 分层：`handler → service → repository → DB` | 抽查 handler 是否直接拼 SQL；service 是否直接 `db.Exec` | 待判定 | |
| A-03 | `internal/ai/**` 不 import `repository/service/model` | `go list -deps ./internal/ai/... \| Select-String "internal/(repository\|service\|model)"` 结果为空 | 待判定 | |
| A-04 | 前端不 import 后端内部包；只用 HTTP | 搜索 `web/src` 的 import 路径 | 待判定 | |
| A-05 | 扩展 Content Script 不 import `tokenStore`、不发 fetch | `npm run check:token-boundary`；搜 `content/**` 的 import 与 `fetch(` | 待判定 | |
| A-06 | 共享类型只按 `docs/03` 抄写，不新增字段 | 对照 `web/src/api/types.ts`、`extension/src/shared/types.ts` 与 03 4.4/2.8.3 | 待判定 | |
| A-07 | `contracts/**`、`backend/migrations/**` 只有架构师改 | 变更记录/回报 | 待判定 | |
| A-08 | `docs/**` 未被开发角色改动 | 对比文档版本号与修订记录 | 待判定 | |
| A-09 | 依赖新增经 Leader 批准 | 检查 `go.mod`、`package.json` 新增项 | 待判定 | |
| A-10 | 无跨模块私有函数调用（只走公开契约） | 抽查 import 与导出符号 | 待判定 | |

## B. 契约一致性（字段、状态、错误码、阈值）

| ID | 检查点 | 怎么判定 | 结论 | 证据/备注 |
| --- | --- | --- | --- | --- |
| B-01 | 响应包裹 `{code,message,data,request_id,details?}`；失败 `data=null` | 对 A-01/A-02/A-03 各取一次响应；`tests/contract` 用例 | 待判定 | |
| B-02 | 23 个路径/方法与 03 4.2 一致；前缀 `/api/v1` | 对照路由表；`tests/api` 命中 | 待判定 | |
| B-03 | A-03 请求字段名/类型/必填与 4.4.1~4.4.2 一致 | 对照 `contracts/a03-sync.request.*`；黑盒用例 | 通过 | `TestA03RequestSamples` 3 个样例 + 实测 200/400；`dto/sync.go:28-34` 输入无 content_hash |
| B-04 | `results[]` 只含非 unchanged；全 unchanged 时为 `[]` 不是 `null` | 黑盒 `TestA03_InsertReplayAndDedupe` | 通过 | 重放 inserted=0 unchanged=3、results=[]（用例断言） |
| B-05 | `rejected` 条目 `message_id`/`seq_no` 为**显式 null**，并带 `error_code`/`error_message` | 黑盒 `TestA03_RejectedResultNullShape`；对照 `contracts/a03-sync.response.rejected.json` | 通过 | 实测 `"message_id":null,"seq_no":null,error_code=10004`；R-02 关闭 |
| B-06 | `sync_state` 三态：rejected=0→synced；rejected>0→partial；全拒→failed | 黑盒 partial/inserted 用例 + 手工全拒 | 通过（partial/synced 实测，全拒 failed 未单独构造） | 实测 rejected=1 → `sync_state=partial`；inserted → `synced` |
| B-07 | 500/64KB/8MB 三个上限与错误码（30009/10004/10006） | 黑盒 501、65536、65537；9MB 为 P1 手工 | 带条件 | 501→30009、65536 入库、65537→rejected 10004 均 PASS；8MB→10006 未验证 U-03 |
| B-08 | `Idempotency-Key`：同键同体重放、同键异体 30010、缺失 10001 | 黑盒三个用例 | 通过 | `TestA03_InsertReplayAndDedupe`/`TestA03_SameKeyDifferentBody`/`TestA03_MissingIdempotencyKey` PASS |
| B-09 | seq 由服务端分配、按 `client_index` 连续、编辑不改 seq | 黑盒 insert/incremental；编辑用例（TC-125） | 带条件 | insert/incremental 通过；编辑不改 seq 未复跑（U-07 相关） |
| B-10 | 时间输出 RFC3339 带时区；库内 UTC | 检查响应样例与实测 `now`/`last_message_at` | 待判定 | |
| B-11 | 错误码只取 03 4.6；未自造新码 | 对照 `apperr/specs` 与 4.6 全表 | 待判定 | |
| B-12 | AI 契约 V1~V12 与 5.5 一致；V9/V10/V11 只修正不重试 | `go test ./internal/ai/schema`；逐条读测试名 | 待判定 | |
| B-13 | 归并阈值 0.800/0.600 未被改动 | 搜常量 0.8/0.6；确认 AI 层不做阈值判定 | 待判定 | |
| B-14 | `questions` 无 `platform_id`；平台只在 `conversations` | 检查模型与 DDL | 待判定 | |
| B-15 | 冻结项（23 接口/12 表/44 条/38 AC）无擅自变更 | 对照 `docs/11` 第四节 | 待判定 | |

## C. 错误处理与状态

| ID | 检查点 | 怎么判定 | 结论 | 证据/备注 |
| --- | --- | --- | --- | --- |
| C-01 | 无 token 401+20001；错 token 401+20002 | 黑盒 `TestAuthMatrix` | 通过 | 4 个子用例全 PASS（无 token/错 token/正确 token/health 免鉴权） |
| C-02 | panic 不泄露堆栈，返回 50001，进程存活 | 单测/注入；`recover.go` 审阅 | 待判定 | 本轮未复跑 |
| C-03 | DB 错误返回 50002，不把 50001 当通用兜底 | 触发唯一键/字段超长，观察 code | 待判定 | 本轮未复跑 |
| C-04 | 事务边界：整批合法消息一个事务；单条拒绝不回滚 | 读 `service/sync`；partial 用例 | 通过 | `TestA03_PartialOversized` PASS；实测 2 条中 1 条 rejected，另 1 条正常入库、seq=0 |
| C-05 | 部分失败不产生 seq 空洞以外的副作用 | partial 后查 `messages`/`max_seq_no` | 通过 | partial 后 max_seq_no=0、inserted=1、rejected=1，无额外消息 |
| C-06 | 并发同键 → 429+30015+`Retry-After`；撞唯一键 → 30011 | 并发脚本（TC-117/127），P1 | 未验证 | 未写并发脚本（U-04） |
| C-07 | 请求体超限（chunked 无 ContentLength）也返回 10006 | 构造 chunked 请求，P1 | 未验证 | U-03 |
| C-08 | 404/405 也走统一包裹 | 请求不存在路径（TC-108），P2 | 待判定 | 本轮未复跑 |
| C-09 | 空批次：新会话 30009；已存在仅改名 200 且不建 job | 黑盒 + 手工改名用例 | 通过 | `TestA03_EmptyBatchNewConversation`/`TestA03_MissingIdempotencyKey` PASS |
| C-10 | 错误 `message` 可直接展示、不含 SQL/表名/堆栈/HTTP 状态码 | 黑盒 `RequireNoInternalLeak`；抽查所有错误分支 | 待判定 | |

## D. 日志与隐私

| ID | 检查点 | 怎么判定 | 结论 | 证据/备注 |
| --- | --- | --- | --- | --- |
| D-01 | 日志不打印 Token（含 header 与 URL） | 搜代码 + 翻 `.dev/server.*.log` | 待判定 | |
| D-02 | 日志不打印消息正文/问题正文 | 同上；重点看 sync/handler 的日志点 | 待判定 | |
| D-03 | 日志保留 `request_id` 与错误原因，便于排障 | 触发一次错误，查日志 | 待判定 | |
| D-04 | 响应体与 `message` 不泄露隐私或内部结构 | 黑盒 + 手工 | 待判定 | |
| D-05 | 扩展未同意隐私告知前零网络请求 | 扩展单测/边界用例；`resolveCallContext` 审阅 | 通过 | `extension/tests/background/api.test.ts:42-55` 2 个用例 + 出网边界用例，56 用例全绿 |
| D-06 | Token 只在 Backend/Options/Web `localStorage`，不进 Content Script/DOM/URL | 构建期检查 + 审阅；记录 MV3 共享 storage 的残余风险 | 通过（带残余风险） | `check:token-boundary` 30 文件通过；Content Script 无 token/fetch |
| D-07 | `dom_locator`/`platform_message_id` 不写入日志 | 搜日志语句 | 待判定 | |
| D-08 | 开发库只有构造数据，无真实用户数据 | 抽查 `conversations.title`/`messages.content` 与 `testdata` 来源标注 | 待判定 | |

## E. 数据库与迁移

| ID | 检查点 | 怎么判定 | 结论 | 证据/备注 |
| --- | --- | --- | --- | --- |
| E-01 | 空库执行 `0001~0004` 成功；重复执行幂等 | `go run ./cmd/migrate` 两遍，`applied/skipped` | 通过 | 临时库 `ai_lens_gate1_check`：`applied=4 skipped=0` → `applied=0 skipped=4`；已 drop |
| E-02 | 12 张业务表 + `schema_migrations`；种子 1/3/9 | `SHOW TABLES`、`COUNT(*)` | 通过 | 实测 `tables=13`；`users=1 platforms=3 categories=9` |
| E-03 | 字段/类型/可空/默认与 08 一致 | `SHOW CREATE TABLE` 与 08 §2 逐项比对 | 待判定 | 只抽查 `messages.dedupe_key=varchar(255)`；未全表比对 |
| E-04 | 无物理外键；双唯一键 `uk_msg_seq`/`uk_msg_dedupe` 存在 | `information_schema` 查询 | 通过 | `messages` 唯一索引 = PRIMARY/uk_msg_dedupe/uk_msg_seq；`REFERENTIAL_CONSTRAINTS=0` |
| E-05 | GORM 模型与 DDL 一致（含唯一键标注/列类型） | 逐表比对；注意模型未声明唯一键时的漂移风险 | 通过 | `TestModelUniqueIndexesMatchMigrations` PASS（12 键双向对拍） |
| E-06 | `schema_migrations` 校验和变化会阻断（防静默漂移） | 改动一个已应用文件后跑 migrate，应报错 | 待判定 | |
| E-07 | 迁移失败不会留下"半应用但记为已应用"的状态 | 读 runner；注入失败验证（P1） | 待判定 | |
| E-08 | 开发库备份/清理不影响系统 3306 实例 | 检查脚本只操作项目 datadir | 待判定 | |

## F. 测试真实性

| ID | 检查点 | 怎么判定 | 结论 | 证据/备注 |
| --- | --- | --- | --- | --- |
| F-01 | 自测结论来自真实命令，而非"应该可以" | 要求回报贴命令与输出；抽查复跑 | 通过 | 本轮由我复跑 backend build/vet/test、tests 22 用例、Web/扩展 build、临时库迁移 |
| F-02 | 用例断言的是行为，不是实现细节（不 mock 掉被测逻辑） | 读测试：Mock 只替代模型/网络，不替代校验 | 待判定 | 抽查 `TestA03*` 走真实 HTTP；未逐个包审阅 |
| F-03 | 集成用例有 skip 原因，且 skip 不等于通过 | 搜 `t.Skip`；核对报告是否把 skip 写成通过 | 通过 | 本轮 0 SKIP；服务不可用时才 skip 的写法仍在，未触发 |
| F-04 | 阈值未被放宽（IoU 0.8、归并 0.8/0.6、AC 比例） | 搜常量与用例预期值 | 通过 | `internal` 未发现改动的 0.8/0.6 常量；Mock 固定分 0.86/0.66/0.64 |
| F-05 | 测试数据标注构造/真实；无真实隐私 | 读 `testdata/README.md`；抽查内容 | 待判定 | 上一轮已审，本轮未重读 |
| F-06 | 契约用例与 `contracts/**` 同源，不另编字段 | `tests/contract` 读同一批 JSON | 通过 | `TestContractFilesParse` 直接读 `contracts/**` 15 个文件 |
| F-07 | 失败用例确实是缺陷，不是测试写错 | 逐条复现并定位到代码行 | 通过 | R-02 红灯由真实缺陷导致，修复后未改测试即转绿 |
| F-08 | 未执行项在报告中明确写"未验证/未执行" | 对照 `docs/11` §5 第 10 条 | 通过 | 报告 §4 列 U-01~U-13 共 13 项 |
| F-09 | 性能/并发类结论有数据（P95、并发数、样本量） | 查证据；无数据只能写未验证 | 未验证 | 无压测；U-09 |
| F-10 | 测试本身可重复：连跑两次结果一致，数据可清理 | 连跑 `go test ./...`；检查唯一 ID 与 cleanup | 通过（附注） | 两次 22 PASS 一致；每轮生成 28 会话需手工清理（P2-2） |

## G. 交付与纪律

| ID | 检查点 | 怎么判定 | 结论 | 证据/备注 |
| --- | --- | --- | --- | --- |
| G-01 | 六项回报齐全（文件/功能/接口/测试/问题/下一步） | 对照 `AGENTS.md` §7 | 待判定 | |
| G-02 | 回报里的文件清单与实际改动一致 | 抽查 3 个文件 | 待判定 | |
| G-03 | 未运行会改分支/索引/历史的 git 命令 | 询问 + 检查 reflog（不改动） | 待判定 | |
| G-04 | 阻塞项有负责人、有下一步、有时间点 | 读报告第 5 节 | 待判定 | |
| G-05 | 契约缺口走"报 Leader → 裁定 → 改文档 → 改代码" | 查频道记录与文档修订 | 待判定 | |
| G-06 | 交付物路径与任务书一致（`tests/`、`testdata/` 等） | 对照 `docs/11` §2.6 | 待判定 | |

---

## H. Gate 1 必查 12 条（与 `docs/11` §5 对齐）

| # | 检查 | 通过标准 | 结论 |
| --- | --- | --- | --- |
| 1 | 构建 | `backend go build ./...`、`web npm run build`、`extension npm run build` 全通过 | 通过（三处本轮复跑；Web 573 modules、扩展 10/56 用例） |
| 2 | 数据库 | 空库迁移成功；12 表 + `schema_migrations`；种子 1/3/9；复跑幂等 | 通过（临时库 applied=4→skipped=4；13 表；1/3/9） |
| 3 | 服务 | `/health` 200；`/health/ready` ready；无 token 401；包裹含 `request_id` | 带条件（`/health` 200；ready=degraded 合 `docs/03:1671` 契约；ready 态 U-02） |
| 4 | 同步 | 新增/重放/异体/增量/500 上限/partial/服务端 hash 七项有证据 | 通过（六类黑盒 + rejected 实测；8MB 未验证 U-03） |
| 5 | AI | Mock 拆分覆盖窗口；12 条校验单测全绿；无反向依赖 | 通过（35 个 AI 顶层用例；V12 单条窗口放行；反向依赖 0） |
| 6 | 扩展 | 可加载；真实页面采集 ≥1 轮；未授权零网络；Token 不进 Content Script | 带条件（build/56 用例/token 边界通过；真实页面 U-01） |
| 7 | 前端 | Mock 三栏/目录/列表可用；三档宽度正确；401 跳转正确 | 带条件（Mock 复跑 248/360/832 等；401 跳转 U-05） |
| 8 | 测试 | 黄金集可读；黑盒用例可编译；审查清单与报告模板可用 | 通过（22/22 PASS；黄金集 6/108/23） |
| 9 | 纪律 | 无越界修改；无擅自改契约；无真实用户数据入库 | 带条件（无版本控制，越界只能按文件清单核对，无法独立证明） |
| 10 | 真实性 | 所有"未验证/未执行"写明，不用 Mock 冒充真实采集 | 通过（`tests/gate1-report.md` §4 列 13 项未验证） |
| 11 | 契约偏离 | B 节 P0/P1 项为 0，或已有 Leader 书面豁免 | 通过（R-01~R-06 关闭；本轮无新 P1，P2 5 项登记） |
| 12 | 可重复 | 同一命令连跑两次结论一致；构造数据可识别、可清理 | 通过（两次 22 PASS 一致；每轮生成 q102-*/gold-* 需清理，P2-2） |

---

## I. 快速取证命令

```powershell
# 后端
cd D:\code\AIConversationLens\backend
go build ./... ; go vet ./... ; go test ./... ; gofmt -l .
go list -deps ./internal/ai/... | Select-String "internal/(repository|service|model)"

# 黑盒（需要服务已启动）
cd D:\code\AIConversationLens\tests
go test ./... -v

# 黄金集离线校验
go test ./api -run TestGoldenSet -v

# 契约样例
go test ./contract -v

# 扩展（如果本机已装依赖）
cd D:\code\AIConversationLens\extension
npm run build ; npm test

# Web
cd D:\code\AIConversationLens\web
npm run build
```

> 任何一条命令没跑，就在报告里写「未执行 + 原因」，不要用"应该没问题"代替。

---

## J. Q2-01 本轮复核结论（2026-12-15）

结论：**有条件通过**。完整证据与未验证项见 `tests/gate1-report.md`（G1-20261215-01）。

| 项 | 结果 | 关键证据 |
| --- | --- | --- |
| 后端 build/vet/test | 通过 | `go build`/`go vet` exit 0；19 个测试包 ok；`gofmt` 仅 B2-01 进行中的 `repository/job/repo.go`（P2-1） |
| 黑盒用例 | 通过 | `cd tests; go test ./... -v` → 22 顶层 PASS / 0 FAIL / 0 SKIP |
| 黄金集 | 通过 | 6 房间 / 108 消息 / 23 标注；`TestGoldenSet` PASS |
| 迁移 | 通过 | 临时库 applied=4→skipped=4、13 表、种子 1/3/9、`dedupe_key=255`；已 drop |
| 健康检查 | 契约口径 | `/health` 200；`/health/ready` degraded（AI 未配置 + worker disabled），符合 `docs/03:1671` |
| 扩展 | 带条件 | build + 10 文件/56 用例 + token 边界 30 文件通过；真实 DeepSeek 页面未验证 |
| Web | 带条件 | build 通过；ui-check mock exit 0（1440=248/360/832 等）；401 跳转未复跑 |
| R-01 | 关闭 | `0001_init.up.sql:73` + 实库 varchar(255) + 191 字符平台 ID 实测 200、dedupe_key 194 字符 |
| R-02 | 关闭 | `dto/sync.go:72-73`；实测 `message_id:null`、`seq_no:null`；用例转绿 |
| R-03 | 关闭 | `handler/health.go:81-83`；实测 degraded；`TestReadyStatus` 5 分支 PASS |
| R-04 | 关闭（带说明） | `repository/conversation/repo.go:87,110`；`TestRepoCRUD` 换用户查不到；M1 UserID 取启动常量 1 |
| R-05 | 关闭 | `ai/schema/split.go:300`；`TestV12SingleMessageWindowAllowed` 等 3 用例 PASS |
| R-06 | 关闭 | 12 个 uniqueIndex tag；`TestModelUniqueIndexesMatchMigrations` 双向对拍 PASS |

新增 P2（只登记，不阻断）：P2-1 `job/repo.go` 未 gofmt；P2-2 用例每轮留 `q102-*`/`gold-*` 数据；P2-3 `ui-check.mjs` 写死 127.0.0.1 而 Vite 默认只监听 `::1`；P2-4 `docs/11:176` 与 A-02 的 ready/degraded 措辞冲突；P2-5 `docs/03` 2.6 “每支迁移一个事务”。

## K. 第二批任务审查状态

| 任务 | 负责人 | 审查重点 | 本轮状态 |
| --- | --- | --- | --- |
| B2-01 worker 与拆分落库 | Go 后端 | 租约/续租/退避/熔断；`FOR UPDATE SKIP LOCKED`；同会话单 running；Segment→questions/occurrences 边界；标题兜底 4~40 rune；失败写 1 条 fallback + needs_retry；重试不重复 | 已交付；闭环用例实测 12 条 → 5 问题、2s 完成 |
| B2-02 A-08/A-09/A-13 | Go 后端 | 字段与 `docs/03` 4.2.3/4.2.4 一致；游标无重无漏；目录计数含子目录；未分类末位；10005/30001 | 已交付；Q2-02 P0 全绿（§L） |
| A2-01 enrich 标题/摘要/分类 | AI 工程师 | 标题 4~40 rune、摘要 ≤200、目录 ≤2 且来自树；非法输入 40003/40004；同输入同输出；无反向依赖 | 已交付（AI 自测）；真实模型与分类准确率未验证 |
| B2-03 A-10~A-12/A-14~A-16 | Go 后端 | 人工标题 1~40 rune；分类 ≤2；A-12 错误码与重建范围；A-16 影响面；事务完整 | 已交付；闭环顺带验证 A-10/A-14/A-16 与 30008/30013，待 Q2-03 全量 |
| W2-01 真实数据接入 | 前端 | 三栏真实数据、summary、401/30001/10005、深链 | 已交付（前端回报）；测试未独立复跑 |
| E2-01 上滚守卫 | 扩展 | 已渲染 < 已同步拦截、顶部检测、30011/30015 | 进行中，未验收 |
| D-08 契约收口 | 架构师 | A-08 summary、A-12 30008/30013、2.7.2 重试口径 | 进行中；03 仍写 30012，用例按 Leader 裁定断言 |

第二批待补：`8MB`/`30011`/`30015` 并发用例、A-12 重建范围与幂等的闭环、1000 问题性能、真实模型 enrich、前端真实主链路 401 与深链复跑、扩展真实页面。

## L. Q2-02 结果（2026-12-17）

结论：**A-08/A-09/A-13 P0 与闭环用例全绿；新增 6 个顶层用例，tests 共 28 个顶层用例，连续两遍 28 PASS / 0 FAIL / 0 SKIP。**

| 项 | 结果 | 关键证据 |
| --- | --- | --- |
| A-08 分页 | 通过 | `page_size=10` 翻 4 页：39 条、0 重复；后续页 `total` 缺省符合 4.1.3 |
| A-08 过滤/summary | 通过 | 未分类 36 = A-13 未分类计数；目录含子目录口径与 A-13 一致；状态筛选 total 跟随、分项不受影响 |
| A-08 异常 | 通过 | 坏游标/page_size→10005；sort/status/布尔/超长 q→10001；目录不存在→30001 |
| A-09 | 通过 | 20 个问题字段集合；`discussed_at DESC`；merged 探针：`occurrence=2/merged=1/can_detach=true`；未归并片段 `can_detach=false` |
| A-13 | 通过 | 顶层 9（8 业务 + 未分类末位）；层级 ≤3；`with_children` 与 A-08 子树 total 逐目录一致；`delete_impact` 同口径 |
| 闭环 | 通过 | `q202-*` 同步 12 条 → job succeeded 约 2s → 5 个问题 → 片段连续覆盖 0..11 → A-13 合计 +5；结束时合计回到 39 |
| 数据纪律 | 通过 | `t.Cleanup` 自动清理；连续两遍之间库内 conversations=33 / questions=39 / occurrences=39 / jobs=35 不变，`q202-*` 残留 0（同期扩展 E2E 另写 `e2e-*`，非本轮数据） |
| TC-155 | 修正 | 人工标题 1~40 rune：1/3/4/40 通过、41 拒绝；只改该行 + 说明，未动其他编号 |
| A-12 口径 | 带条件 | 实测 409/30013（无片段）、404/30008（会话已删）；`docs/03` 仍写 30012，等 D-08 落地后以 03 为准 |

未验证：`occurrences > 20` 截断、1000 问题性能、真实模型 enrich 分类、A-12 重建范围与幂等（Q2-03）、A-08 `summary` 在 03 的键名（D-08 进行中）。

