# AI Conversation Lens · Web 管理端

React 18 + TypeScript + Vite 的本地管理端。默认连真实后端，展示 A-08 问题列表、A-09 详情与 A-13 目录树；W3-01 起接入了编辑与纠错（A-10/A-12/A-22/A-23）、任务中心（A-17/A-18/A-19）与概览（A-20）。Mock 保留为离线预览与完整流程演练。

## 运行（两种跑法）

先起后端与开发库（另见 `backend/README.md`）：

```powershell
powershell -ExecutionPolicy Bypass -File scripts\dev-mysql.ps1 start   # 3307
cd backend; go run ./cmd/server                                        # 8080
```

### A. 真实模式（默认）

```powershell
cd web
npm install
npm run dev        # http://127.0.0.1:5173
```

- `.env.development` 里 `VITE_USE_MOCK=false`；Vite 把 `/api` 代理到 `http://127.0.0.1:8080`。
- 首次打开会跳到 `/settings?reason=auth`，在设置页填服务地址与令牌（开发默认 `dev-token`），保存后回到问题索引。
- 服务地址与令牌只存在本机 `localStorage`（`lens.api_base`、`lens.token`），请求带 `Authorization: Bearer <token>`。

### B. Mock 模式（离线看界面）

```powershell
cd web
$env:VITE_USE_MOCK = "true"; npm run dev
# 或临时改 .env.development 为 VITE_USE_MOCK=true
```

- 数据来自 `src/mocks`，与 `docs/03` 字段一致，不连后端、不需要令牌。
- 顶栏显示 `Mock 数据` 标记，避免误认为已连接真实服务。
- 两种模式共用组件与类型，切换只改环境变量。

### 构建

```powershell
npm run build      # tsc --noEmit + vite build
npm run preview    # 本地预览构建产物，仍是 127.0.0.1:5173
```

## 数据与接口

| 区域 | 接口 | 用法 |
| --- | --- | --- |
| 左栏目录树 | A-13 `GET /categories` | `question_count_with_children` 计数；「未分类」固定在末尾；「全部问题」为树计数合计；改分类弹窗的目录选项同样来自这里 |
| 中栏列表 | A-08 `GET /questions` | 50/页游标；关键词 `q`、状态 `display_status`、排序；顶栏数量取 `data.summary.total`，不按已加载 items 推算 |
| 右栏预览 | A-09 `GET /questions/{id}` | 代表回答 = `occurrences[0]`，平台徽标取该片段 `platform`；回答按 600 rune 折叠；「打开原会话」新窗口打开 `conversation_url` |
| 工作台概览条 | A-20 `GET /overview` | 展示会话、问题、处理中、待重试、未分类、回答不完整与四类同步计数；全部来自接口，不按列表推算；仅当 `processing_count>0` 或 `sync_syncing_count>0` 时每 5 秒轮询，回到 0 后刷新列表/详情/目录/任务 |
| 改标题 / 改分类 | A-10 `PATCH /questions/{id}` | 人工标题按 Unicode 码点（rune）1~40，超限/纯数字/为空禁用保存并提示；分类最多 2 个，第 1 个为主目录，清空发送 `category_ids: []` 归入未分类；带 `expected_updated_at` 做乐观锁，30002 提供刷新 |
| 重新拆分 | A-12 `POST /questions/{id}/resplit` | 二次确认后提交；成功后刷新列表、详情、目录、概览与任务；`idempotent=true` 表示会话已有任务；30013 显示“该会话没有可整理的消息” |
| 移出 / 撤销 / 并入 | A-22 detach、A-23 relink | 仅 `merged_at` 非空且 `can_detach=true` 的片段可“移出”；成功后底部 5 秒撤销条只在前端计时，撤销调用 A-23（源 = 新问题 id，目标 = 原问题 id）；“查看”不关闭撤销条；“并入”打开 RelinkDialog 候选来自 A-08（排除当前问题） |
| 任务中心 `/tasks` | A-18 `GET /jobs`、A-17 `GET /jobs/{id}`、A-19 `POST /jobs/{id}/retry` | 状态多选与 `conversation_id` 过滤；20/页游标“加载更多”；详情抽屉展示 A-17 全部字段与 `can_retry`、`stats`；仅 `can_retry=true` 可点重试，在途防重复点击，`idempotent=true` 给出提示；处理中任务自动轮询 |

- 深链 `/questions/:id`：详情返回后按 `categories` 的主目录补 `?category=`，目录树与列表同步定位；URL 已有 `category` 时以 URL 为准。
- 错误处理：401/20001/20002 仍跳 `/settings?reason=auth`；30001 预览显示“问题不存在或已删除。”；10005 提示“筛选条件已失效。”并提供重置；加载失败、加载更多失败、空列表均有独立文案。
- 错误码通用文案集中在 `src/api/client.ts`（按 `docs/03` 4.6 全表，未改动）；`src/api/errors.ts` 的 `describeApiError(error, context)` 按接口语境补充操作提示：30013 在 `resplit` 下为“该会话没有可整理的消息，无需重新拆分。”，在 `retry` 下为“当前状态不可重试，只有失败或部分成功的任务可以重试。”；另覆盖 30016/30017/30019/30012/30002/10005 等语境文案。
- 写操作成功后统一刷新相关查询；Mock 与真实模式共用同一套组件与类型，切换只由 `VITE_USE_MOCK` 控制。Token 仍只从本机 `localStorage` 读取并放在请求头，界面与日志不打印。

## 目录结构

```
src/
├── api/          client、auth、errors（按接口分流提示）、类型镜像、questions/categories/conversations/health/jobs/overview
├── components/
│   ├── layout/   AppHeader、ThreeColumn
│   ├── category/ CategoryTree、CategoryRail
│   ├── overview/ OverviewBar（A-20 概览条）
│   ├── jobs/     JobDetailDrawer（A-17/A-19）
│   ├── question/ QuestionList、QuestionPreview、TitleEditor、CategoryDialog、ConfirmDialog、RelinkDialogHost、MarkdownView、PlatformBadge、StatusBadge
│   └── common/   States、Icons、Modal、ToastHost（全局提示 + UndoToast）
├── hooks/        useQuestions、useCategories、useJobs（A-18/A-17）、useOverview（A-20）、useQuestionActions（写操作与刷新）、useDebouncedValue
├── lib/          format、markdown（600 字按块折叠）、title（1~40 rune 校验）、jobs（状态/类型/耗时映射）
├── mocks/        与 03 字段一致的数据与可变 Mock 状态：支持编辑、重新拆分、移出/撤销/并入、任务与概览
├── pages/        Workspace、Conversations、Tasks、Settings、NotFound
├── store/ui.ts   展开状态、目录抽屉、普通 Toast、UndoToast、并入目标（Zustand）
└── styles/       tokens.css（04 令牌）、global、layout、category、question-list、preview、pages、workbench、tasks
```

## 响应式

| 视口 | 目录 | 列表 | 预览 |
| --- | --- | --- | --- |
| ≥1600 | 264 | 380 | ≥880 |
| 1440–1599 | 248 | 360 | ≥760 |
| 1280–1439 | 232 | 336 | ≥640 |
| 1024–1279 | 48 轨道 + 248 抽屉 | 320 | ≥560 |
| 768–1023 | 抽屉 280 | 300 | 弹性 |
| <768 | 抽屉 280 | 单栏切换 | 覆盖列表 |

## 折叠与代码块

- 回答按 600 rune 阈值折叠，以 Markdown 块为单位累积。
- 普通段落跨过阈值时会在标点处收口，首屏可见约 600 字；代码围栏与表格整块保留，因此包含大代码块时可能略多于 600 字。展开后显示完整原文。
- 代码块使用 `overflow-x: auto` 和等宽字体，不折行、不撑破三栏；表格外层横向滚动。
- 片段没有回答时显示说明文案，不渲染空 Markdown。

## 自检脚本（开发工具，不参与构建）

Vite 固定监听 `127.0.0.1:5173`，脚本默认也用这个地址；如需改端口，用 `LENS_WEB_URL` 覆盖。

```powershell
# Mock 游标分页/过滤/目录计数/summary（无重复、无遗漏）
$tmp = Join-Path $env:TEMP "lens-mock-verify.mjs"
.\node_modules\.bin\esbuild.cmd scripts/verify-mock-pagination.mjs --bundle --platform=node --format=esm --outfile=$tmp
node $tmp

# 真实模式（需要 8080 + dev-token + npm run dev）
node scripts/ui-check.mjs real

# Mock 模式（VITE_USE_MOCK=true）
node scripts/ui-check.mjs mock

# 401 跳转（真实模式）
node scripts/ui-check.mjs auth http://127.0.0.1:5173/

# 溢出检查
node scripts/ui-check.mjs measure http://127.0.0.1:5173/questions/9001 1024

# W3-01 Mock API 流程（A-10/A-12/A-17~A-20/A-22/A-23 与错误分流）
.\node_modules\.bin\esbuild.cmd scripts/verify-w301-mock.mjs --bundle --platform=node --format=esm --outfile=$env:TEMP\lens-w301-mock.mjs
node $env:TEMP\lens-w301-mock.mjs

# W3-01 浏览器验证：real 为只读（8080 + 5173）；mock 需要另起 VITE_USE_MOCK=true 的开发服务（如 5174）
node scripts/verify-w301-ui.mjs real http://127.0.0.1:5173
node scripts/verify-w301-ui.mjs mock http://127.0.0.1:5174
```

截图默认输出到 `%TEMP%\opencode\lens-shots`。`verify-w301-ui.mjs mock` 会实际提交编辑、重新拆分、移出/撤销/并入与任务重试；`real` 模式不提交任何写请求。

## 尚未实现 / 未做浏览器自动化的部分

- 删除问题（A-11）、删除数据（A-21）、目录 CRUD 未接入；会话详情 `/conversations/:id` 未开放，`/conversations` 仅只读列表。
- 真实后端（8080）只做了只读验证：未在 `ai_lens_dev` 上提交改标题/重新拆分/移出/重试；这些写入路径在 Mock 模式与独立 Mock 脚本中验证，真实写请求与状态流转待后续联调确认。
- 30016/30017/30019/30013/30001 的语境文案由 `describeApiError` 单测式断言覆盖；浏览器里未逐一注入这些错误响应来检查弹窗/Toast 的每种错误态（已覆盖表单校验、重试成功/禁用、移出/撤销/并入主流程）。
- 改分类后若当前目录筛选不再包含该问题，列表刷新后行会消失，但 docs/04 的“已移出当前目录”专用提示未单独实现。
- 扩展安装状态不做运行时探测，只给静态说明。
