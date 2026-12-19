# AI Conversation Lens

把分散在不同 AI 平台对话中的问题，整理成可检索、可浏览的个人知识索引。

AI Conversation Lens 是一个本地优先、面向多 AI 平台的单用户项目：通过浏览器扩展和平台适配器采集不同 AI 服务的会话，由本地 Go 服务保存原始消息，再借助 AI 完成问题拆分、跨平台同题归并、标题与摘要生成、目录分类，最后在 Web 管理端统一浏览问题并预览历史回答。当前以 DeepSeek 进行实际采集与闭环测试，但 DeepSeek 是现阶段的测试平台，不是项目的平台边界。

> **项目状态：M1 开发收口阶段，尚未发布稳定版本。** 21 个 M1 必需接口已实现，冻结契约中的 A-07、A-21 延期。D-01 阻塞已修复并通过定向复测，仍有非阻塞残留与未验证范围，详见[当前限制](#当前限制)、[M1 验收报告](tests/reports/m1-acceptance-2026-12-19.md)和 [D-01 修复签署记录](tests/reports/d01-signoff-2026-12-19.md)。

## 核心能力

- **多平台主动采集**：Chrome / Edge MV3 扩展通过平台适配器读取当前已渲染的 AI 对话，默认不采集，需用户明确授权并手动触发。
- **可靠同步**：支持增量同步、本地去重、服务端幂等、失败重试与部分成功，重复同步不会制造重复消息。
- **问题整理**：异步拆分会话中的不同问题，生成中文标题、摘要与关键词，并自动匹配目录。
- **跨平台归并与纠错**：问题不绑定平台，可自动归并来自不同会话、不同 AI 平台的同题讨论；支持移出片段、撤销移出和重新关联，保留人工标题与分类。
- **统一工作台**：三栏展示目录、问题列表和回答预览，并提供原始会话、任务中心与概览。
- **可替换 AI 后端**：未配置模型密钥时使用确定性 Mock；配置后可调用 OpenAI 兼容接口。
- **契约与测试**：包含 API 契约样例、黄金集、黑盒测试、扩展测试和独立验收报告。

## 多平台设计

项目将“平台差异”与“统一整理流程”分开：DeepSeek 当前用于测试采集与完整链路，其他 AI 平台通过同一套适配器契约接入，而不是复制一套后端或 Web 页面。

| 层级 | 多平台方式 |
| --- | --- |
| 页面采集 | 各平台适配器负责 DOM 选择器、角色识别、消息定位与页面差异，统一输出标准消息结构 |
| 同步与存储 | 会话记录平台来源，消息携带平台消息 ID 与适配器版本；同步、去重、幂等和任务流程共用 |
| 问题与归并 | Question 本身不绑定平台，候选召回和同题判断不按平台隔离，可形成跨平台问题索引 |
| Web 展示 | 使用统一目录、问题列表和回答预览，并保留每段讨论的来源平台与原会话链接 |

因此，`docs/` 中以 DeepSeek 为主的 M1 内容描述的是阶段性测试与验收范围，不代表项目只能采集 DeepSeek。

## 技术栈与架构

| 模块 | 技术 |
| --- | --- |
| 后端 | Go 1.22+、Gin、GORM、MySQL 8 |
| Web 管理端 | React 18、TypeScript、Vite、TanStack Query、Zustand |
| 浏览器扩展 | TypeScript、Manifest V3、IndexedDB、Vite |
| AI | OpenAI 兼容接口、版本化 Prompt / Skill / JSON Schema |
| 测试 | Go 黑盒与契约测试、Vitest、DOM 夹具、黄金集评分工具 |

```mermaid
flowchart LR
    Page[不同 AI 平台对话页] --> Content[平台适配器 / Content Script]
    Content --> Queue[Background 同步队列]
    Queue --> API[Go API / api/v1]
    API --> DB[(本地 MySQL)]
    API --> Worker[异步任务 Worker]
    Worker --> Skills[拆分 / 归并 / 信息增强技能]
    Skills --> Model[Mock 或 OpenAI 兼容模型]
    Worker --> DB
    Web[React Web 管理端] --> API
```

默认监听地址：

| 服务 | 地址 |
| --- | --- |
| 后端 API | `http://127.0.0.1:8080`，业务接口前缀 `/api/v1` |
| Web 开发服务 | `http://127.0.0.1:5173` |
| 项目开发数据库 | `127.0.0.1:3307`，库名 `ai_lens_dev` |

## 快速开始

当前开发脚本主要面向 Windows。开始前请准备：

- Go 1.22 或更高版本
- Node.js 22.12+ 与 npm
- MySQL 8
- Windows PowerShell
- Chrome 或 Edge（加载扩展时）

### 1. 准备本地数据库

仓库提供了项目本地 MySQL 管理脚本，使用 `127.0.0.1:3307`，不会操作系统 MySQL 的 3306 实例：

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\dev-mysql.ps1 init
powershell -ExecutionPolicy Bypass -File .\scripts\dev-mysql.ps1 start
```

脚本当前默认 MySQL 安装在 `D:\builder\MySQL80`。如果你的安装路径不同，请自行准备一个本地 MySQL 8 实例和 `ai_lens_dev` 数据库，并在下一步的配置中修改连接信息。

> `root` 空密码和 `dev-token` 只用于本机开发，不要用于非本机环境。

### 2. 配置并启动后端

```powershell
Copy-Item .\backend\configs\config.example.yaml .\backend\configs\config.yaml
```

编辑 `backend/configs/config.yaml`，确认数据库连接，并将 `queue.worker_enabled` 设为 `true`，以便同步后执行问题整理任务。

不配置模型密钥时会使用 Mock，不会向外部模型服务发送请求。如需真实模型，在启动后端的同一个 PowerShell 会话中设置：

```powershell
$env:DEEPSEEK_API_KEY = "你的模型密钥"
```

执行迁移并启动服务：

```powershell
cd backend
go run ./cmd/migrate
go run ./cmd/server
```

可用 `http://127.0.0.1:8080/health` 和 `http://127.0.0.1:8080/health/ready` 检查服务状态。Mock 模式下就绪状态可能为 `degraded`，这是预期行为。

### 3. 启动 Web 管理端

在项目根目录打开另一个终端：

```powershell
cd web
npm ci
Copy-Item .env.example .env.development
npm run dev
```

打开 `http://127.0.0.1:5173`，首次使用时在设置页填写：

- 服务地址：`http://127.0.0.1:8080`
- 令牌：与后端 `auth.extension_token` 一致，本地示例为 `dev-token`

如果只想离线预览界面，可以使用 Mock 模式：

```powershell
cd web
$env:VITE_USE_MOCK = "true"
npm run dev
```

### 4. 构建并加载浏览器扩展

```powershell
cd extension
npm ci
npm run build
```

然后：

1. 打开 `chrome://extensions` 或 `edge://extensions`，启用“开发人员模式”。
2. 选择“加载已解压的扩展程序”，选中 `extension/dist`。
3. 在扩展引导页阅读隐私说明，填写服务地址和令牌并测试连接。
4. 打开已接入适配器的 AI 对话页。以当前测试平台 DeepSeek 为例，点击“采集”浮层即可同步当前已渲染的消息。
5. 回到 Web 管理端查看原始会话、整理任务和问题索引。

更完整的配置与故障排查说明见[后端文档](backend/README.md)、[Web 文档](web/README.md)和[扩展文档](extension/README.md)。

## 项目结构

```text
AIConversationLens/
├── backend/            Go API、异步任务、数据库迁移与 AI 管线
│   ├── cmd/            server / migrate 入口
│   ├── internal/       api、service、repository、model、ai 等分层实现
│   └── migrations/     MySQL 迁移与基础数据
├── web/                React 三栏工作台、会话列表、任务中心与设置页
├── extension/          多平台适配器、会话采集、同步队列、引导页与设置页
├── skills/             会话拆分、同题判断、信息增强技能与 Schema
├── contracts/          冻结 API 的请求 / 响应 JSON 样例
├── docs/               PRD、架构、接口、数据库、同步协议与验收文档
├── testdata/           黄金集及问题边界标注
├── tests/              黑盒、契约、闭环测试与验收报告
└── scripts/            本地 MySQL 开发脚本
```

后端遵循 `handler → service → repository → DB` 分层；只有 repository 编写 SQL。扩展 Content Script 不持有 Token、不直接联网，Background 是唯一出网点。

## 测试与验证

```powershell
# 后端单元测试与集成测试；数据库不可用时相关用例会明确 skip
cd backend
go build ./...
go vet ./...
go test ./...

# Web 类型检查与生产构建
cd ..\web
npm run build

# 扩展测试、类型检查、Token / 出网边界检查与构建
cd ..\extension
npm test
npm run build

# 独立黑盒与契约测试；联机用例需要后端运行
cd ..\tests
go test ./... -count=1 -v
```

测试配置、黄金集评分和联机前置条件见[测试文档](tests/README.md)。开发者自测不等于验收结论，具体通过项和未执行项以测试报告为准。

## 隐私与安全

- 原始会话和消息默认保存在本机 MySQL，Web 与扩展默认只连接 `127.0.0.1`。
- 扩展必须获得用户明确授权后才采集；Content Script 不读取 Cookie 或页面 `localStorage`，不持有 Token，也不直接联网。
- Token 仅用于后端配置、扩展 Background / Options 和 Web `localStorage`，不会写入 Content Script 消息或页面 DOM。
- 未配置模型密钥时使用 Mock，不发起外部 AI 请求；配置真实模型后，处理问题所需的内容会发送给所配置的模型服务，请在启用前确认隐私预期。
- `.env*`、`backend/configs/config.yaml`、`.dev/`、`node_modules/`、`dist/` 和日志已通过 `.gitignore` 排除。真实密钥应通过环境变量注入，不要提交到仓库。

## 文档导航

| 文档 | 内容 |
| --- | --- |
| [产品需求](docs/02-第一阶段-PRD.md) | M1 目标、范围、业务规则与验收标准 |
| [架构与 API 契约](docs/03-架构评审与API契约.md) | 23 个冻结接口、响应包裹、错误码与字段定义 |
| [数据库设计](docs/08-数据库最终设计.md) | 12 张表、索引、枚举与数据关系 |
| [扩展同步协议](docs/09-浏览器扩展同步协议.md) | 采集、去重、队列、幂等与冲突处理 |
| [AI 核心规则](docs/10-AI核心规则.md) | 拆分、归并、标题、摘要与分类规则 |
| [M1 验收范围](docs/13-M1验收范围与接口清单.md) | 21 个必需接口与 2 个延期接口 |
| [最新验收报告](tests/reports/m1-acceptance-2026-12-19.md) | 实测证据、缺陷、未验证范围与验收建议 |
| [D-01 修复签署记录](tests/reports/d01-signoff-2026-12-19.md) | 阻塞修复、定向复测与非阻塞残留 |

## 当前限制

- D-01 已通过定向复测并解除阻塞；多关键词搜索、编辑后部分快照 / 时间字段、标题刷新输入口径等非阻塞后续项仍待收口。
- 本次发布检查使用 Node.js 24.16.0 和 Vitest 5.1.2 时，扩展的 14 个测试文件均在初始化阶段失败，尚未进入业务断言；扩展生产构建与 Token / 出网边界检查通过，测试工具链仍需修复。
- 各平台适配器的验证进度不同。当前主要以 DeepSeek 做真实场景测试；其选择器、上滚守卫和队列已有构造 DOM 与内存桩测试，但真实页面仍待完整实测，其他平台也需按各自 DOM、虚拟滚动和消息 ID 策略分别验证。
- Mock 管线机制已验证，真实模型的拆分质量、标题 / 分类质量和归并效果仍需用黄金集复跑。
- A-07 删除会话、A-21 按范围删除数据延期；Web 端的部分删除与目录管理操作尚未接入。
- 目前面向单用户本地部署，不包含注册登录、多用户隔离、云同步、消息级定位和 Embedding 检索。

后续范围与取舍以[产品需求](docs/02-第一阶段-PRD.md)和[开发任务清单](docs/06-第一阶段-开发任务清单.md)为准。

## 参与开发

修改前请先阅读 [AGENTS.md](AGENTS.md)，遵守模块所有权、接口冻结、分层、日志和测试约定。公共接口、数据库结构、错误码、字段名和枚举值不能在未经过变更流程的情况下修改。

## 许可证

当前尚未选择开源许可证，仓库中暂无 `LICENSE` 文件。
