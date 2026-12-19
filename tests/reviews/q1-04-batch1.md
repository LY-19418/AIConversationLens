# Q1-04 第一批静态代码审查记录

> 评审人：测试与代码审查工程师　日期：2026-12-15
> 范围：B1-01、B1-02、A1-01、A1-02、E1-01、W1-01（静态审查，不改代码）
> 事实来源：`docs/02`、`docs/03` v1.3.0、`docs/08`、`docs/11`、根 `AGENTS.md`、`contracts/**`
> 结论口径见 `tests/review-checklist.md` §0；本文只记录问题，不代表 Gate 1 最终结论。

---

## 0. 结论摘要

| 项 | 结果 |
| --- | --- |
| 必审 6 个模块 | 已完成静态审查（读代码 + 离线校验 + 黑盒实测，未改生产代码） |
| 阻断项（P0） | 0 |
| 建议本批修复（P1） | 6 项（其中 2 项在 B1-03，属额外发现） |
| 可延后（P2） | 18 项 |
| 已确认通过的关键点 | 分层与依赖、鉴权常数时间比较、服务端 hash/seq、迁移幂等、响应包裹、错误码表、Content Script 授权门 |
| 未验证 | 真实 DeepSeek 页面、扩展/Web 构建（本轮未复跑）、30011/30015 并发、8MB 请求、多用户隔离、1000 问题性能 |

**一句话**：骨架的分层、契约字段和迁移纪律总体扎实；问题集中在"边界值 × 数据库列宽"（R-01）、"契约显式 null"（R-02）、"就绪状态口径"（R-03）和"隔离参数被硬编码"（R-04）。

---

## 1. P1（建议本批修复或书面豁免）

### R-01　platform_message_id 189~191 字符导致 HTTP 500

| 项 | 内容 |
| --- | --- |
| 模块 | B1-03（额外发现；根因跨 B1-02 的列宽） |
| 位置 | `backend/internal/service/sync/service.go:280`（`"pm:" + *m.platformMessageID`）、`:516`（只校验 ≤191）、`backend/migrations/0001_init.up.sql:73`（`dedupe_key VARCHAR(191)`） |
| 现象 | `platform_message_id` 长度 189、191 的合法请求（4.4.2 允许 ≤191）返回 **HTTP 500 + 50001**，日志为 `Error 1406: Data too long for column 'dedupe_key'` |
| 复现 | 见 §4 命令；188 字符成功，189/191 失败 |
| 影响 | 合法输入被当成服务端故障；扩展会按 5xx 重试，形成无效重试；该条消息永远无法入库 |
| 修复建议 | 三选一，需 Leader 定：① 扩大 `dedupe_key` 到 255（新迁移，不改契约语义）；② 对超长 ID 改用 `pmh:` + sha256（需同步改 03 2.8.2 与扩展无影响，因为 dedupe 由服务端算）；③ 把 `platform_message_id` 上限定为 188 并在 10004 文案说明。**推荐 ①**，并补一条 191 字符的回归用例 |
| 负责人 | Go 后端（列宽变更由系统架构师出迁移） |

### R-02　rejected 条目缺少 `message_id` / `seq_no` 键

| 项 | 内容 |
| --- | --- |
| 模块 | B1-03（额外发现；黑盒用例已红） |
| 位置 | `backend/internal/api/dto/sync.go:72-73`（`omitempty`） |
| 现象 | `results[]` 的 rejected 条目只有 `client_index/status/error_code/error_message`，契约要求 `"message_id": null, "seq_no": null`（`contracts/a03-sync.response.rejected.json:19-20`、03 4.4.7） |
| 证据 | `go test ./api -run TestA03_RejectedResultNullShape -v` → FAIL，日志给出实际条目 |
| 影响 | 扩展若按 "字段存在且为 null" 判空会拿到 undefined；契约样例与实现不一致，Gate 1 第 4 项无法判"通过" |
| 修复建议 | 去掉这两个字段的 `omitempty`（inserted 条目本来就有值；`error_code` 仍保留 `omitempty`），补契约形状用例 |
| 负责人 | Go 后端 |

### R-03　A-02 未把 worker 停止计入 degraded

| 项 | 内容 |
| --- | --- |
| 模块 | B1-01 |
| 位置 | `backend/internal/api/handler/health.go:45-47`（只在 AI 未配置时降级）、`:72-77`（workerState 返回 disabled） |
| 现象 | 03 A-02 规定 `degraded` 的触发是「AI 未配置 **或 worker 停**」；当前 AI 已配置 + `worker_enabled=false` 时仍返回 `ready` |
| 影响 | 健康检查会给出错误的就绪判断；第二批接 worker 后，监控会漏报"队列没人消费" |
| 修复建议 | `if !ai.Configured() || workerState() != "running" { status = degraded }`；`not_ready` 只留给 DB/迁移。补两个分支的单测 |
| 负责人 | Go 后端 |

### R-04　repository 硬编码 `user_id=1`

| 项 | 内容 |
| --- | --- |
| 模块 | B1-02 |
| 位置 | `backend/internal/repository/conversation/repo.go:108`（`Where("c.user_id = ?", 1)`） |
| 现象 | `Filter` 没有 `UserID` 字段，A-04 的 service 传了 `userID` 却没有落到查询；会话列表永远只看 1 号用户 |
| 影响 | 单用户 M1 功能上"恰好正确"，但隔离过滤形同虚设；一旦有第 2 个用户或测试库预置数据，会串数据。也违反 03 2.2「所有业务表按 user_id 隔离」 |
| 修复建议 | `Filter` 增加 `UserID uint64`，`base()` 用参数；service 透传；补一条"另一用户数据不可见"的 repository 用例 |
| 负责人 | Go 后端 |

### R-05　V12 使"单条消息窗口"永远无法通过校验

| 项 | 内容 |
| --- | --- |
| 模块 | A1-02 |
| 位置 | `backend/internal/ai/schema/split.go:298-304`（`len(doc.Segments) >= msgCount`） |
| 现象 | 窗口只有 1 条消息时（会话仅 1 条 user，或增量只剩 1 条未答），唯一合法输出是 1 个片段，但 V12 判 `1 >= 1` 失败 → 40004 → 重试 → 降级/失败 |
| 影响 | 新会话首条提问（还没回答）就会被反复判失败；表现为"一直待重试" |
| 修复建议 | `msgCount <= 1` 时跳过 V12；或 `msgCount = max(2, span)`。补单条窗口的通过用例，并在 03 5.5 注明例外（需架构师确认） |
| 负责人 | AI 工程师 + 系统架构师 |

### R-06　GORM 模型未声明任何唯一键

| 项 | 内容 |
| --- | --- |
| 模块 | B1-02 |
| 位置 | `backend/internal/model/conversation.go:31-51` 等全部模型；全目录 `uniqueIndex` 命中 0 次 |
| 现象 | 迁移 SQL 里有 `uk_msg_dedupe`/`uk_msg_seq`/`uk_conv_platform`/`uk_batch`/`uk_job_range`/`uk_occ_range`，但模型 tag 完全没有对应声明 |
| 影响 | B1-02 验收项"双唯一键映射正确"只在 DDL 成立；任何用模型建表/校验的路径（测试库、AutoMigrate、代码生成）都会丢约束；模型与 DDL 的漂移没有自动检查 |
| 修复建议 | 按 08 给模型补 `uniqueIndex:uk_xxx`（列顺序一致）；加一个用 `information_schema.statistics` 对拍模型 tag 的集成用例 |
| 负责人 | Go 后端 |

---

## 2. P2（登记，可延后）

| ID | 模块 | 位置 | 问题 | 修复建议 |
| --- | --- | --- | --- | --- |
| R-07 | B1-01 | `api/middleware/requestid_cors.go:52`；`config/config.go:144` | `chrome-extension://*` 放行任意扩展来源，03 4.1 写的是具体扩展 ID | 配置具体 ID；通配只留开发模式并在注释写明 |
| R-08 | B1-01 | `api/middleware/logger.go:21-24` | 访问日志记录完整 RawQuery，`q=` 是用户关键词 | 只记 path，或白名单参数名 |
| R-09 | B1-01 | `config/config.go:252-258` | 环境变量端口/布尔值写错时静默用默认值 | `applyEnv` 返回 error，启动时失败并提示变量名（不回显值） |
| R-10 | B1-01 | `api/response/errors.go:57` | `var _ = gin.Context{}` 是为保留 import 的空语句 | 删除该行与 gin import |
| R-11 | B1-01 | `api/handler/health.go:38-68` | 失败分支先构造 `data` 又丢弃，属死代码；将来若要在 503 带 data 会踩坑 | 先判失败再构造成功数据，或明确注释契约要求 `data=null` |
| R-12 | B1-02 | `internal/migrate/runner.go:147-157` | DDL 在事务里执行，但 MySQL DDL 隐式提交，失败无法回滚 | 在注释写明"事务只覆盖记录行"；保留 IF NOT EXISTS/先判后建；补失败注入用例 |
| R-13 | B1-02 | `internal/migrate/runner.go:173-176` | 吞掉所有读取错误（非仅"表不存在"） | 先查 `information_schema.tables`，其余错误向上返回 |
| R-14 | B1-02 | `internal/repository/syncbatch/repo.go:46-53` | `Reset` 覆盖 `created_at`，丢失首次尝试时间 | 只更新状态/哈希/expires_at；如需审计另加 `reset_at` |
| R-15 | B1-03（额外） | `internal/service/sync/service.go:370` | 非 1062 的插入错误原样上抛，最终成 50001 而非 50002 | 非重复键错误包 `apperr.CodeDatabase` 后再返回 |
| R-16 | A1-02 | `internal/ai/schema/repair.go:38-55` | 取"第一个 ```"作为围栏，JSON 的 `notes` 里含代码块会被截断 → 40003 | 只在文本开头（允许空白）识别围栏；或仅当围栏内容以 `{` 开头才剥离 |
| R-17 | A1-02 | `internal/ai/schema/split.go:201-208` | 注释称 Messages 可为空只做结构校验，但空窗口 + 前置 assistant 仍会因 V5 失败 | 空窗口跳过前置上下文判定，或在注释/文档写明限制 |
| R-18 | A1-02 | `internal/ai/schema/split.go:184` | 错误文案写死 "1~40"，maxSegments 更小时误导 | 用 `fmt.Sprintf` 输出实际上限 |
| R-19 | E1-01 | `extension/src/background/index.ts:117-127` | 未校验消息来源；任意本扩展 content script 可触发 `CLEAR_LOCAL_DATA` | 校验 `sender.id === chrome.runtime.id`；写操作再校验 `sender.tab.url` 属 DeepSeek |
| R-20 | E1-01 | `extension/src/background/api.ts:126-131` | `/health` 不需要鉴权，却附带 Bearer | A-01/A-02 不发 Authorization |
| R-21 | E1-01 | `extension/src/background/api.ts:91-96` | `Retry-After` 只解析数字秒，HTTP-date 形式得到 null | 两种格式都解析，非法值回退默认退避 |
| R-22 | W1-01 | `web/src/api/auth.ts:25-31` | `getApiBase` 读取 localStorage 不校验协议；被篡改会把 Bearer 发到别的源 | 读取时校验 `http(s)://`，非法回退默认并提示 |
| R-23 | W1-01 | `web/src/api/client.ts:157` | 已知错误码优先用本地文案，覆盖服务端更具体的 message（如"没有可同步的消息"） | 改为 `payload?.message ?? ERROR_MESSAGES[code]`，或仅对 2xxxx/5xxxx 用本地文案 |
| R-24 | W1-01 | `web/src/App.tsx:29` | 鉴权跳转用 `replace:false`，回退会回到失败页并再次触发 | 用 `replace:true` |

---

## 3. 已确认通过（有证据）

| 检查点 | 结论 | 证据 |
| --- | --- | --- |
| 鉴权：只存 sha256、`subtle.ConstantTimeCompare`、缺 token/错 token 区分 | 通过 | `api/middleware/auth.go:17-37`；黑盒 `TestAuthMatrix` 4/4 通过 |
| 响应包裹与错误码表 | 通过 | `api/response/envelope.go:48-92`、`pkg/apperr/error.go:71-116`；`tests/contract` 全绿 |
| 服务端算 hash 与 dedupe_key，不信任客户端 | 通过 | `service/sync/service.go:272-294`；重放/去重黑盒用例通过 |
| seq 在会话行锁内分配 | 通过 | `repository/conversation/repo.go:26-36` + `service/sync/service.go:301`；增量用例 seq 接续正确 |
| 500 上限、64KB 边界、partial 语义 | 通过 | 黑盒 `TestA03_BatchLimit501`、`TestA03_Exact64KB`、`TestA03_PartialOversized` 全绿 |
| 幂等键三态（重放/异体/缺失） | 通过 | 黑盒 `TestA03_InsertReplayAndDedupe`、`TestA03_SameKeyDifferentBody`、`TestA03_MissingIdempotencyKey` 全绿 |
| AI 包无反向依赖 | 通过 | `go list -deps ./internal/ai/...` 过滤 `internal/(repository|service|model)` 为 0 |
| 迁移幂等与校验和 | 通过（代码审阅 + 架构师实跑记录） | `internal/migrate/runner.go:96-108`；重复执行 skipped |
| 扩展授权门与 Token 边界 | 通过（模块级） | `content/collector.ts:58-63`、`shared/tokenStore.ts:9-12`、背景构建检查脚本 |
| Web 401 跳转与错误码映射 | 通过（静态） | `web/src/api/client.ts:106-164`、`App.tsx:24-36` |
| 代码格式与 vet | 通过 | `gofmt -l .` 无输出；`go vet ./...` 无输出 |

---

## 4. 复现命令与结果

```powershell
# 后端基线（本轮复跑）
cd D:\code\AIConversationLens\backend
go build ./...        # exit 0
go vet ./...          # 无输出
gofmt -l .            # 无输出
go list -deps ./internal/ai/... | Select-String "internal/(repository|service|model)"   # 0 行

# 黑盒（服务已在 8080 运行，dev-token）
cd D:\code\AIConversationLens\tests
go test ./... -v
# 结果：contract 全绿；api 除 TestA03_RejectedResultNullShape（R-02）外全绿

# R-01 复现（platform_message_id 边界）
# 188 字符 → HTTP 200 inserted=1
# 189/191 字符 → HTTP 500，code=50001，日志 Error 1406 Data too long for column 'dedupe_key'
```

> 探针数据使用 `platform_conversation_id` 前缀 `q102-`/`gold-`，均为构造内容；批次 1 没有 A-07，测试不自动删除，清理 SQL 见 `tests/README.md`。

---

## 5. 未验证 / 未执行（不得写成通过）

| 项 | 原因 | 需要什么 |
| --- | --- | --- |
| 扩展在真实 DeepSeek 页面采集 | 无登录账号 | 用户加载 `extension/dist` 并采集一次，提供浮层截图与条数 |
| 扩展打包后运行期加载 | 本机 Chrome 拒绝命令行 `--load-extension` | 在 `chrome://extensions` 手工加载 |
| `npm run build` / `npm test`（扩展、Web） | 本轮为静态审查，未复跑前端构建 | 各自负责人已提供结果，需测试独立复跑 |
| 30011 撞唯一键、30015 同键并发 | 需并发脚本与两标签页 | 第二批补并发用例 |
| 9MB 请求体 10006 | 未构造 chunked/大 body | 本批结束前用 curl 补 |
| 多用户隔离 | M1 单用户，R-04 未修前无法验证 | R-04 修复后加用例 |
| 1000 问题列表性能 | 数据量不足 | 第二批压测 |
| AI V1~V12 对真实模型输出 | 第一批只跑 Mock | 第二批接真实 Provider 后回归 |
