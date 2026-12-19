# Gate 1 验收报告（M1 第一批）

> 依据模板 `tests/gate1-report-template.md` 产出；任务书 `docs/12` Q2-01。
> 判定口径见 `tests/review-checklist.md` §0：通过 / 不通过 / 未验证；没跑的一律写「未验证」。
> 纪律：本报告只采用本轮可复现的命令输出、实测响应与 `文件:行号`；开发者回报仅作线索，不直接写成「通过」。

---

## 0. 报告头

| 项 | 值 |
| --- | --- |
| 报告编号 | G1-20261215-01 |
| 阶段 / 批次 | M1 第一批（18 项）+ Gate 1 收口修复（R-01~R-06） |
| 评审人 | 测试与代码审查工程师 |
| 评审日期 | 2026-12-15（17:15~17:30 本地时间） |
| 代码位置 | `D:\code\AIConversationLens`（无版本控制，无法给出提交号） |
| 数据库 | `127.0.0.1:3307/ai_lens_dev`，MySQL 8（项目本地实例）；迁移临时库 `ai_lens_gate1_check` 用后已 drop |
| 后端服务 | `http://127.0.0.1:8080`，token=`dev-token`（`AILENS_AUTH_EXTENSION_TOKEN` 默认值） |
| 构建/镜像标识 | 本地工作区，无镜像；后端二进制由 8080 进程加载 |
| 结论 | ☑ 有条件通过　☐ 通过　☐ 不通过 |

**一句话结论**：构建、迁移、同步、AI 校验、Web Mock、测试资产与 R-01~R-06 六项修复均以本轮实测证据通过；仍有三项条件：真实 DeepSeek 页面采集未验证、`/health/ready` 的 `ready` 态要等 worker 与 AI 配置、前端 401 跳转与真实数据主链路未在本轮复跑。

---

## 1. Gate 1 必查项（`docs/11` §5，10 项）

| # | 检查 | 通过标准 | 结论 | 证据（命令 / 文件:行） |
| --- | --- | --- | --- | --- |
| 1 | 构建 | backend / web / extension 三处 build 全通过 | **通过** | `cd backend; go build ./...` exit 0；`cd web; npm run build` exit 0（573 modules，`index-kv6p4UMY.js` 608.98 kB / gzip 195.45 kB，仅体积告警）；`cd extension; npm run build` exit 0（content.js 29.46 kB），`check:token-boundary` 30 个文件通过 |
| 2 | 数据库 | 空库迁移成功、12 张业务表 + `schema_migrations`、种子 1/3/9、复跑幂等 | **通过** | 临时库 `ai_lens_gate1_check`：首次 `applied=4 skipped=0`，复跑 `applied=0 skipped=4`；`tables=13`；`users=1 platforms=3 categories=9`；`dedupe_key=varchar(255)`；验证后 `DROP DATABASE` |
| 3 | 服务 | `/health` 200；`/health/ready` ready；无 token 401；包裹含 `request_id` | **带条件（契约口径）** | `/health` HTTP 200 `status=ok`；`/health/ready` HTTP 200 `status=degraded, db=up, migration=0004, ai_configured=false, worker=disabled`，与 `docs/03:1671` A-02 表一致，属契约结果而非缺陷；`ready` 需 AI 已配置且 worker=running，待 B2-01。401/20001/20002 由 `TestAuthMatrix` 4 个子用例通过；响应均含 `request_id` |
| 4 | 同步 | 新增/重放/异体/增量/500 上限/partial/服务端 hash 七项有证据 | **通过（8MB 除外，见 §4 U-03）** | `TestA03_InsertReplayAndDedupe`、`TestA03_SameKeyDifferentBody`、`TestA03_Incremental`、`TestA03_BatchLimit501`、`TestA03_Exact64KB`、`TestA03_PartialOversized` 全 PASS；服务端 hash 为结构保证：请求 DTO 无 `content_hash` 字段（`backend/internal/api/dto/sync.go:28-34`），由 `backend/internal/service/sync/service.go:549` 归一化后 SHA256，`dedupe_key` 在 `service.go:280-284` 生成 |
| 5 | AI | Mock 拆分覆盖窗口；V1~V12 校验单测全绿；ai 包无反向依赖 | **通过** | `go test ./internal/ai/...` → 35 个顶层 PASS、0 FAIL；`TestValidateV1ToV12`（`backend/internal/ai/schema/split_test.go:67`）与 `TestV12*`/`TestV8Still*`（`:323/:348/:372`）通过；`go list -deps ./internal/ai/...` 对 `internal/(repository\|service\|model)` 输出为空 |
| 6 | 扩展 | 可加载；真实页面采集 ≥1 轮；未授权零网络；Token 不进 Content Script | **带条件** | `npm test` → 10 文件 / 56 用例全 PASS；`check:token-boundary` 30 文件通过；零网络用例 `extension/tests/background/api.test.ts:42-55` 通过。**真实 DeepSeek 页面采集未验证（U-01）**；真实 `--load-extension` 未验证（U-10） |
| 7 | 前端 | Mock 三栏/目录/列表可用；三档宽度正确；401 跳转正确 | **带条件** | `npm run build` 通过；`node scripts/ui-check.mjs mock` exit 0：1440=`248/360/832`、1280=`232/336/712`、1024=`48/320/656`，抽屉 248px / 22 行 / Esc 关闭，60 行分页 0 重复，搜索 gin 4 行，预览折叠/展开正常、无横向溢出（截图在 `%TEMP%\opencode\lens-shots`）。**401 跳转本轮未复跑（U-05）** |
| 8 | 测试 | 黄金集 v0 可读；黑盒用例可编译；清单与模板可用 | **通过** | `TestGoldenSet` PASS（G-01~G-06）；`testdata/gold/rooms` 实测 6 文件、108 条消息、23 个问题标注；`tests` 模块 `go build`/`go vet` 通过，22 个顶层用例全绿；`review-checklist.md` 升 v1.1 并填入本轮结论，模板沿用 |
| 9 | 纪律 | 无越界修改；无擅自改契约；无真实用户数据写入开发库 | **带条件** | 文件改动只有 `tests/**`；构建刷新了 `web/dist`、`extension/dist` 产物，未改任何源码或配置；开发库最终 `conversations=16`、`messages=41`、孤儿消息 0，全部为构造数据。无版本控制（`docs/11` F-07 未决），越界只能按文件清单与回报核对，**无法独立证明** |
| 10 | 真实性 | 所有「未验证/未执行」写明，不用 Mock 冒充真实采集 | **通过** | 本报告 §4 逐条列出 13 项未验证，未把 Mock/构造数据写成真实采集 |

### 1.1 模板补充两项（`gate1-report-template.md` §1 的 11/12，不属 `docs/11` 10 项）

| # | 检查 | 结论 | 证据 |
| --- | --- | --- | --- |
| 11 | 契约偏离 P0/P1 为 0 或已获书面豁免 | **通过** | R-01~R-06 全部关闭（§2）；本轮未发现新 P1；仅新增 P2 5 项（§3.2），不阻断 |
| 12 | 可重复：同命令连跑两次结论一致；构造数据可识别 | **通过（附注）** | `tests` 两次运行均为 22 PASS / 0 FAIL / 0 SKIP；但每轮会新增 `q102-*`/`gold-*` 会话（本轮 4 轮共 28 个会话 + 24 个 job），须按 `tests/README.md` §5 清理，见 P2-2 |

---

## 2. R-01~R-06 逐项签收

| ID | 缺陷（原） | 修复证据（文件:行 / 命令） | 本轮实测 | 结论 |
| --- | --- | --- | --- | --- |
| R-01 | `dedupe_key` VARCHAR(191) 装不下 `pm:` + 191 字符平台 ID，合法请求 500 | `backend/migrations/0001_init.up.sql:73` `VARCHAR(255)`、`:88` `uk_msg_dedupe`；`backend/internal/model/conversation.go:37` `size:255`；`docs/08:20,144,166`、`docs/03:342` 同步 | `information_schema`：`varchar(255)`；索引键长 `8+255×4=1028 < 3072`；A-03 实测 191 字符 `platform_message_id`（`dedupe_key` 实际 194 字符）→ HTTP 200 `inserted=1`，库内 `CHAR_LENGTH(dedupe_key)=194`；无 500/50001 | **关闭** |
| R-02 | `rejected` 条目因 `omitempty` 省略 `message_id`/`seq_no` | `backend/internal/api/dto/sync.go:72-73` 去掉 `omitempty`；契约 `contracts/a03-sync.response.rejected.json` | 实测响应：`{"client_index":1,"status":"rejected","message_id":null,"seq_no":null,"error_code":10004,...}`，同批 `conversation.sync_state=partial`；`TestA03_RejectedResultNullShape` PASS（红灯转绿，测试代码未改） | **关闭** |
| R-03 | worker 非 running 未计入 degraded | `backend/internal/api/handler/health.go:81-83`（`!aiConfigured` 或 `worker != "running"` → degraded）；`:72` workerState | 8080 实测 `status=degraded, ai_configured=false, worker=disabled, db=up, migration=0004, code=0`；单测 `TestReadyStatus` 5 分支（ready / disabled / paused / AI 未配置 / 两者皆否）全 PASS（`health_test.go:13-17`） | **关闭** |
| R-04 | A-04 列表硬编码 `user_id=1`，Filter 无用户维度 | `backend/internal/repository/conversation/repo.go:87` Filter.UserID、`:110` `c.user_id = ?`；`service/conversation/service.go:53` 透传；`api/handler/conversation.go:82`；`cmd/server/main.go:54,68` 注入 `localUserID` | `TestRepoCRUD` PASS，含 `Filter{UserID:2}` 查不到 user 1 会话的断言（`repository/conversation/repo_integration_test.go:92-99`）；A-04 实测 `items=16 total=16`，无回归 | **关闭（带说明）**：M1 单用户模式下 UserID 取启动常量 1，多用户隔离未验证（U-06） |
| R-05 | V12 让单条消息窗口恒失败（`len(segments) >= len(messages)` 即 1>=1） | `backend/internal/ai/schema/split.go:300` 改为 `len(win.Messages) >= 2 && ...`；`:13-15` 注释说明空窗口不适用 | `TestV12SingleMessageWindowAllowed`、`TestV12TwoMessagesTwoSegmentsRejected`、`TestV8StillRequiresUserStartOnSingleMessage` 全 PASS（`split_test.go:323,348,372`）；`TestMockSplitSingleMessage` 在 orchestrator 包 PASS | **关闭** |
| R-06 | GORM 模型未声明唯一键，与 DDL 漂移 | `backend/internal/model/conversation.go:8-10,33,35,37`、`question.go`、`job.go`、`user.go` 共 12 个 `uniqueIndex` tag（`uk_conv_platform`/`uk_msg_dedupe`/`uk_msg_seq`/`uk_occ_range`/`uk_cat_name`/`uk_cat_system`/`uk_qc`/`uk_rel`/`uk_job_range`/`uk_batch`/`uk_users_username`/`uk_platforms_code`）；对拍用例 `backend/internal/model/ddl_index_test.go:184-215` | `TestModelUniqueIndexesMatchMigrations` PASS：解析 `migrations/**` 的 UNIQUE KEY 与模型 tag 双向比对（缺键、列序不符、模型多键都报错）；实库 `messages` 唯一索引 = `PRIMARY`/`uk_msg_dedupe`/`uk_msg_seq`，物理外键 0 条 | **关闭** |

---

## 3. 分模块结论

| 模块 | 任务 ID | 结论 | 阻断项 | 备注 |
| --- | --- | --- | --- | --- |
| 后端骨架 | B1-01 | 通过 | 0 | build/vet/test 全绿，19 个测试包 ok |
| 模型/迁移/repository | B1-02 | 通过 | 0 | 12 唯一键对拍；临时库实跑；R-04 查询层 |
| 同步接口 A-03 | B1-03 | 通过 | 0 | R-01/R-02 实测关闭；8MB 未验证 |
| 只读接口 A-04~A-06 | B1-04 | 带条件 | 1 | A-04 实测 16 条；A-05/A-06 本轮未复跑、tests 模块无对应自动化用例（U-13） |
| AI 契约与 Mock | A1-01 | 通过 | 0 | 35 个 AI 顶层用例全绿 |
| 拆分 schema 与校验 | A1-02 | 通过 | 0 | V1~V12 + 单条窗口例外 |
| 分块/Prompt/Skill | A1-03 | 通过 | 0 | 沿用 A1-03 回报与测试，本轮未逐条复跑 |
| 扩展骨架/适配/浮层 | E1-01~E1-03 | 带条件 | 1 | 真实 DeepSeek 页面未验证 |
| Web 骨架/布局/列表/预览 | W1-01~W1-04 | 带条件 | 1 | Mock 交互本轮复跑；401 跳转未复跑 |
| 黄金集/黑盒/清单 | Q1-01~Q1-03 | 通过 | 0 | 6 会话/108 消息/23 标注；22 用例全绿 |

### 3.1 本轮复跑的命令与结果（原始）

```powershell
cd D:\code\AIConversationLens\backend
go build ./...                 # exit 0
go vet ./...                   # 无输出，exit 0
gofmt -l .                     # 17:19 无输出；17:24 输出 internal\repository\job\repo.go（B2-01 进行中，见 P2-1）
go test -count=1 ./...         # 19 个包 ok，0 FAIL

cd D:\code\AIConversationLens\tests
go test -count=1 ./...         # ok tests/api, ok tests/contract
go test ./... -v -count=1      # 22 个顶层 PASS，0 FAIL，0 SKIP
```

| 证据 | 结果 |
| --- | --- |
| 顶层用例 | **22 / 22 PASS**，0 FAIL，0 SKIP（含 33 个子用例，共 55 个 RUN） |
| 黄金集 | `TestGoldenSet` PASS；6 房间、108 消息、23 标注（`node` 独立计数一致） |
| 契约样例 | `TestContractFilesParse` 解析 15 个 JSON；A-03 五态 `TestA03StateMatrix` 全 PASS |
| AI | 35 个顶层用例 PASS；反向依赖 0 行 |
| 扩展 | build 通过；10 文件 / 56 用例 PASS；token 边界 30 文件通过 |
| Web | build 通过；ui-check mock exit 0（数值见 §1 第 7 项） |

### 3.2 本轮新发现（P2，只报告不修）

| ID | 严重度 | 位置 | 现象 | 影响 | 建议 |
| --- | --- | --- | --- | --- | --- |
| P2-1 | P2 | `backend/internal/repository/job/repo.go` | 17:24 `gofmt -l .` 列出该文件（17:19 时干净） | B2-01 正在写，属进行中代码；不合入前须 `gofmt -w` | 作者提交前跑 `gofmt -l .` |
| P2-2 | P2 | `tests/api/*` | 每次 `go test ./...` 生成 7 个会话（`q102-*`/`gold-*`）与 split_jobs，不回滚 | 开发库会话数从 16 涨到 44；本轮 4 次运行后手工清理 30 个会话 + 24 个 job | 用例结束 `t.Cleanup` 删除，或文档固定“跑完按 README §5 清理” |
| P2-3 | P2 | `web/scripts/ui-check.mjs:165` | 脚本写死 `http://127.0.0.1:5173`，本机 Node 24 的 Vite 默认只监听 `::1`，直接跑必然超时（本轮首次失败即此原因） | 自检脚本不可直接复现，容易误判前端红灯 | 启动加 `--host 127.0.0.1`，或脚本改用 `localhost` 并探测 |
| P2-4 | P2 | `docs/11:176` | Gate 1 第 3 条字面要求 `/health/ready` = ready，与 `docs/03:1671` 允许 degraded 冲突 | 每轮都要口头解释一次 | 下一版改“ready 或按 A-02 的 degraded” |
| P2-5 | P2 | `docs/03` 2.6 | 仍写“每支迁移一个事务”，MySQL DDL 实际自动提交 | 迁移失败语义易被误读 | 架构师已登记，下一版一个字修正 |

> 本轮**未发现新 P1/P0**。B2-01/B2-02/A2-01 仍在进行中，未做功能验收（任务边界）。

---

## 4. 未执行 / 未验证清单（逐条）

| ID | 项目 | 为什么没跑 | 需要什么条件 | 计划 | 风险 |
| --- | --- | --- | --- | --- | --- |
| U-01 | 真实 DeepSeek 页面采集 | 无可用登录账号；选择器只经夹具验证 | 用户在 `chrome://extensions` 加载 `extension/dist` 并采集 1 次 | 第二批 E2-01 | 选择器可能整体失效 |
| U-02 | `/health/ready` 的 `ready` 态 | AI 未配置 + worker 未启用（B2-01 进行中） | 配置 AI + worker 启动 | B2-01 完成后 | 低，契约已覆盖 degraded |
| U-03 | 8MB 满额请求 → 10006；chunked 无 ContentLength | 未构造 chunked 大请求 | curl 脚本 | 第二批 | 扩展满额批可能 500/413 |
| U-04 | 30011 撞唯一键、30015 同键并发 429+Retry-After | 未写并发脚本 | 两个并发客户端 | 第二批 | 重复同步时扩展退避可能误判 |
| U-05 | 前端 401 跳转复跑、真实数据主链路 | 需要 `VITE_USE_MOCK=false` 且 A-08/A-09/A-13 就绪；本轮 ui-check 只跑 mock | B2-02 完成 | W2-01 | 真实链路可能暴露字段缺口 |
| U-06 | 多用户隔离 | M1 单用户，无第二个用户种子 | 造 user 2 数据 | M2 | 低（当前设计固定 user=1） |
| U-07 | 编辑/重生成后 `answer_preview` 刷新、`title_refresh` 入队 | worker 未启用 | B2-01 | 第二批 | 预览可能过期 |
| U-08 | 真实模型输出、增量 `extends_previous_segment`、`enrich-1.0` | 本批不发真实请求 | API Key + A2-01 | 第二批 | 容错规则可能需调 |
| U-09 | 1000 问题性能、P95 | 无压测数据 | 造 1000 问题 | 第二批 | 列表/目录树可能卡顿 |
| U-10 | 真实“加载已解压扩展” | 本机 Chrome 拒绝命令行 `--load-extension` | 用户手动加载 | 同 U-01 | 与 U-01 合并验收 |
| U-11 | 迁移校验和阻断、失败半应用注入（E-06/E-07） | 未构造 | 改已应用文件后跑 migrate | 第二批 | 静默漂移风险 |
| U-12 | 23 接口全量覆盖 | A-08/A-09/A-13 进行中，当前路由 6 条 | B2-02 完成 | Q2-02 | 契约字段可能对不上 |
| U-13 | A-05 `latest_job`、A-06 `after_seq` 游标 | tests 模块无对应自动化用例，本轮未手工复跑 | 补 P0 用例 | Q2-02 | 游标边界回归无保护 |

> 以上 13 项均未写成「通过」；U-01、U-02、U-05 是 Gate 1 结论「有条件通过」的直接原因。

---

## 5. 证据索引

| 证据 | 位置 / 命令 | 结果摘要 |
| --- | --- | --- |
| 后端构建 | `cd backend; go build ./...` | exit 0 |
| 后端静态检查 | `go vet ./...`；`gofmt -l .` | vet 无输出；gofmt 17:19 空、17:24 仅 B2-01 的 `job/repo.go` |
| 后端测试 | `go test -count=1 ./...` | 19 包 ok，无 FAIL |
| 黑盒用例 | `cd tests; go test ./... -v -count=1` | 22 PASS / 0 FAIL / 0 SKIP |
| 黄金集 | `TestGoldenSet` + `node` 计数 | 6 房间 / 108 消息 / 23 标注 |
| 契约样例 | `TestContractFilesParse`、`TestA03StateMatrix` | 15 JSON 可解析；五态全通过 |
| 扩展构建 | `cd extension; npm run build` | exit 0，content.js 29.46 kB |
| 扩展用例 | `npm test` | 10 文件 / 56 用例 PASS |
| 扩展 Token 边界 | `npm run check:token-boundary` | 30 文件通过 |
| Web 构建 | `cd web; npm run build` | exit 0，573 modules，608.98 kB / gzip 195.45 kB |
| Web 自检 | `node scripts/ui-check.mjs mock`（dev server 需 `--host 127.0.0.1`） | exit 0，三档栏宽/抽屉/分页/搜索/预览符合 |
| 迁移实跑 | 临时库 `ai_lens_gate1_check` 上 `go run ./cmd/migrate` ×2 | applied=4→skipped=4；13 表；种子 1/3/9 |
| 健康检查 | `GET /health`、`GET /health/ready` | 200 ok；degraded（契约口径） |
| A-04 | `GET /api/v1/conversations?page_size=50` | items=16 total=16 |
| rejected 形状 | A-03 实测 64KB+ 单条 | 200，`message_id:null`、`seq_no:null`、10004、sync_state=partial |
| 长平台 ID | A-03 实测 191 字符 `platform_message_id` | 200 inserted；`dedupe_key` 194 字符入库 |
| 唯一键/外键 | `information_schema` | `uk_msg_dedupe`、`uk_msg_seq`；FK=0 |
| 模型对拍 | `go test ./internal/model -run TestModelUniqueIndexesMatchMigrations -v` | PASS |

---

## 6. 阈值与口径确认（未改动）

| 项 | 冻结值 | 本报告取值 | 是否一致 |
| --- | --- | --- | --- |
| 拆分边界 IoU 命中 | ≥0.800 | ≥0.800 | 是 |
| AC-06 命中率 | ≥75%（≥45/60） | 未验证（黄金集 23 标注，样本不足） | 未验证 |
| 归并 same | ≥0.800 | ≥0.800 | 是（AI Mock 固定分 0.86/0.66/0.64，未改阈值） |
| 归并降级 related | 0.600~0.800 | 0.600~0.800 | 是 |
| 误并率 | ≤2% | 未验证（M1 不做 same 合并） | 未验证 |
| AC-13 top-1 / 至少 1 个 / 未分类占比 | ≥70% / ≥90% / ≤10% | 未验证（A2-01 进行中） | 未验证 |
| 标题长度 | 自动 4~40 rune（汉字≥4）；人工 1~40 rune | 同左 | 是 |
| 每问题目录数 | ≤2 | ≤2 | 是 |
| 同步上限 | 500 条 / 64KB / 8MB | 500、64KB 实测；8MB 未验证 | 部分 |

> 无任何阈值被放宽；`backend/internal` 内未发现改动的 0.8/0.6 判定常量。

---

## 7. 结论与放行条件

**结论：☑ 有条件通过**

放行条件（可验证）：

1. **真实页面采集**（负责人：用户 + 扩展工程师）：在 `chrome://extensions` 加载 `extension/dist`，用一个 DeepSeek 会话采集 1 次，回传浮层“已同步 N 条”截图；未满足则 Gate 1 第 6 项维持「带条件」，不得写成通过。
2. **ready 态复验**（负责人：Go 后端，B2-01 完成后）：开启 worker 并配置 AI 后 `GET /health/ready` 应返回 `status=ready`；在此之前 degraded 是 A-02 契约结果，不作为缺陷。
3. **前端 401 与真实主链路**（负责人：前端，W2-01）：`VITE_USE_MOCK=false` 下用真实 A-04/A-08/A-09 复跑 401 跳设置页与主工作台；未满足则第 7 项维持「带条件」。
4. **P2 收尾**：P2-1 在 B2-01 合入前 `gofmt`；P2-2 用例清理；P2-3 自检脚本 `--host` 说明；P2-4/P2-5 文档下一版一字修正。

未满足上述条件时的回退动作：Gate 1 结论降为「不通过」，第二批不得启动真实页面与真实链路的验收签字。

---

## 8. 签字

| 角色 | 姓名/Agent | 日期 | 意见 |
| --- | --- | --- | --- |
| 测试与代码审查工程师 | 测试与代码审查工程师 | 2026-12-15 | 有条件通过；R-01~R-06 关闭；U-01/U-02/U-05 未验证 |
| Leader | — | — | 待签 |
| 用户 | — | — | 待签 |
