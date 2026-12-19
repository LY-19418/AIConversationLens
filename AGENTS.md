# AI Conversation Lens · 开发协作规则（所有 Agent 必读）

> 本文件是工程执行约定，不替代产品/架构文档。产品与契约冲突时，以 `docs/02`、`docs/03`、`docs/06` 为准。
> 第一批任务见 `docs/11-M1第一批开发任务书.md`。

## 1. 项目坐标

| 项 | 值 |
| --- | --- |
| 代码根目录 | `D:\code\AIConversationLens` |
| 后端 | Go 1.22+（本机 1.26），Gin + GORM + MySQL 8.0 |
| Go module | `github.com/ai-conversation-lens/backend` |
| 后端监听 | `127.0.0.1:8080`，API 前缀 `/api/v1` |
| Web | React 18 + TS + Vite，开发端口 `5173` |
| 扩展 | TypeScript + MV3 + Vite |
| 开发库 | 项目本地 MySQL 实例 `127.0.0.1:3307`，库名 `ai_lens_dev`（见 `scripts/dev-mysql.ps1`） |
| 数据库账号 | 仅本地开发：`root` / 空密码；**不得**用于任何非本机环境 |

> 本机已有 MySQL80 服务（3306）但无可用凭据。开发统一用 3307 的项目本地实例，数据目录 `.dev/mysql-data`，不碰系统实例。

## 2. 事实来源与冻结

- 唯一事实来源：`docs/02`（v0.4.0）、`docs/03`（v1.3.0）、`docs/04`（v1.3.0）、`docs/05`（v1.3.0）、`docs/06`（v1.2.0）、`docs/08`（v1.0）、`docs/09`（v1.0）、`docs/10`（v1.0）。
- 已冻结：12 张表、23 个接口、44 条冻结项、38 条验收标准、错误码表、归并阈值 0.800 / 0.600。
- **不得擅自修改公共接口、表结构、错误码、字段名、枚举值。** 发现缺口先报 Leader，由 Leader 出裁定或变更单。
- `backend/migrations/**` 只由系统架构师写；`docs/03/08/09` 只由架构师改；`docs/02/04/05` 只由各自作者改。

## 3. 模块所有权（越界即返工）

| 路径 | 负责人 |
| --- | --- |
| `backend/**`（`internal/ai/**` 除外） | Go 后端工程师 |
| `backend/internal/ai/**`、`skills/**` | AI 工程师 |
| `extension/**` | 浏览器扩展工程师 |
| `web/**` | 前端工程师 |
| `tests/**`、`testdata/**` | 测试与代码审查工程师 |
| `backend/migrations/**`、`contracts/**`、`docs/03`、`docs/08`、`docs/09` | 系统架构师 |
| `docs/02` | 产品经理 |
| `docs/04` | UI/UX 设计师 |
| `docs/05` | 测试与代码审查工程师 |
| `docs/01`、`docs/06`、`docs/07`、`docs/11`、根 `AGENTS.md` | Leader |

## 4. 编码约定（M1 强制）

1. **分层**：`handler → service → repository → DB`；只有 repository 写 SQL；`internal/ai/**` 不 import `repository`/`service`/`model`。
2. **响应包裹**：`{code, message, data, request_id, details?}`；错误码只按 `docs/03` 4.6，禁止自造。
3. **时间**：库内存 UTC `DATETIME(3)`，接口输出 RFC3339 带时区；排序用服务端字段，不信客户端时间。
4. **长度**：Go 用 `utf8.RuneCountInString`；前端与扩展用 `Array.from(s).length`；不要用 `len()` 或 `String.length` 判中文。
5. **鉴权**：除 `/health*` 外全部 Bearer；Token 只在后端配置、扩展 Background/Options、Web `localStorage`；Content Script 不得持有。
6. **日志**：不打印 Token、消息正文、用户隐私；错误 `message` 不含 SQL、堆栈、HTTP 状态码。
7. **依赖**：新增第三方库先报 Leader；AI 包第一批只用标准库。前端不引入 UI 组件库。
8. **格式**：Go `gofmt`；TS `prettier` 默认风格；文件名小写下划线（Go）/ PascalCase（React 组件）。
9. **测试**：开发者自测不等于验收；测试工程师的结论独立。不得为过测放宽阈值。
10. **数据**：开发期只允许操作 3307 的 `ai_lens_dev`；删除、批量操作先确认目标库。

## 5. 常用命令

```powershell
# 数据库（架构师提供脚本后）
pwsh scripts/dev-mysql.ps1 init
pwsh scripts/dev-mysql.ps1 start

# 后端
cd backend
go build ./...
go test ./...
go run ./cmd/migrate
go run ./cmd/server

# Web
cd web
npm install
npm run dev
npm run build

# 扩展
cd extension
npm install
npm run build
```

## 6. 并行协作

- 只用自己目录；需要别人模块的接口时，按 `docs/03` 的契约调用，不直接改对方代码。
- 共享类型镜像：`extension/src/shared/types.ts`、`web/src/api/types.ts` 只能按 `docs/03` 抄写。
- 前后端可用 Mock 并行：Web 用 `web/src/mocks/**`；扩展用 `tests/fixtures/**` 或本地假服务。
- 接口/结构冲突、跨模块阻塞，立即在频道报 Leader，不自行改契约。
- 不运行会改分支/索引/历史的 git 命令（checkout/switch/reset/stash/rebase/commit）。

## 7. 交付格式

每次交付按以下六项汇报：

1. 修改/新增的文件（分列）。
2. 实现的功能（对应任务 ID）。
3. 接口与数据结构（是否偏离契约）。
4. 测试命令与实际结果。
5. 当前问题与未验证范围。
6. 下一步任务。

## 8. 第一批退出条件（Gate 1）

- 后端可启动，`/health` 200、`/health/ready` ready，未授权 401，迁移在 3307 实跑成功。
- `/conversations/sync` 可落库、可重放、可增量、500 条上限与 partial 语义正确。
- AI mock 契约可跑通拆分；12 条校验有单测；AI 包无反向依赖。
- 扩展可加载、可采集真实 DeepSeek 页面当前已渲染消息，未授权前零网络。
- Web 可用 Mock 渲染三栏、目录树、问题列表。
- 测试有黄金集 v0、契约用例骨架、审查清单；未执行项明确标注。
