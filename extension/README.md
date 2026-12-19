# AI Conversation Lens · 浏览器扩展（M1 第一批）

Chrome/Edge MV3 扩展，M1 只有 DeepSeek 适配器。职责：读取**当前已渲染**的对话、规范化、
本地去重与切批、写入 IndexedDB 队列，由 Background 唯一出网点同步到本地 Go 后端。

## 构建与加载

```powershell
cd extension
npm install
npm run build          # 产出 dist/，可直接「加载已解压的扩展程序」
```

- `dist/` 是完整可加载目录：`manifest.json`、`background.js`、`content.js`、`popup.html`、`options.html`、`onboarding.html`。
- Content Script 必须是单文件 IIFE，所以构建分两次 Vite（`vite.config.ts` + `vite.content.config.ts`）。
- CSS 页面入口在根目录（`popup.html` 等），组件在 `src/*/`，与 `docs/03` 3.3 的目录示意略有差异，已回报。

## 首次使用

1. 安装后自动打开引导页（3 步）：隐私告知 → 填服务地址与令牌并测试连接 → 完成。
2. 未点「同意并开启 DeepSeek 采集」前：**不写授权、不读取消息、不发任何请求**。
3. 打开 `https://chat.deepseek.com/` 的对话页，右下角出现「采集」浮层，点击即可采集当前页已加载的消息。

## 关键边界

| 约束 | 实现 |
| --- | --- |
| 唯一出网点 | 只有 `src/background/api.ts` 调 `fetch`；构建时检查 |
| Token 存放 | `src/shared/tokenStore.ts`，只被 `background/**`、`options/**` 引用 |
| Content Script | 不持 Token、不联网、不读写页面 `localStorage` / Cookie |
| 采集范围 | 只读当前已渲染消息；不触发无限滚动、不点任何按钮 |
| 上滚守卫 | 提交前比较「页面已渲染条数」与「本地已同步条数」；缺消息时禁止提交并提示上滚，未到顶部可在页内浮层或 Popup 点「仍然同步」确认 |
| 冲突分类 | 30011 可重试并回滚本地计数；30015 按 Retry-After 退避；进入 paused_failed 保留原 key 与 payload |
| 浮层隔离 | Shadow DOM + `all: initial`，不改页面正文样式 |
| Token 不回显 | 设置页留空表示不修改；只写不读回界面 |

> 说明：MV3 下同一扩展的 Content Script 与 Background 共享 `chrome.storage` 权限，浏览器不提供
> 单键访问控制。因此 Token 隔离靠「模块分层 + 构建期检查 + 永不进入消息通道/DOM/日志」，
> 不是密码学隔离。

## 测试

```powershell
npm run typecheck
npm test                     # 73 个用例：适配器夹具、去重、切批、退避、顺序守卫、冲突分类、队列端到端、出网边界、契约、假服务、真实后端
npm run check:token-boundary # Token 与出网边界
node tools/e2e-sync.mjs --base http://127.0.0.1:8080 --token dev-token
node tools/fake-sync-server.mjs --port 8099 --token fake-token
```

- `tests/fixtures/deepseek/*.html` 是构造的 DOM 夹具，**不代表真实 DeepSeek 页面**。
- `tests/integration/queue-e2e.test.ts` 用 `tests/support/memory-indexeddb.ts` 的最小内存桩跑 `flushQueue` 全链路，不需要额外的 IndexedDB 依赖。
- `tests/integration/real-backend.test.ts` 在 `127.0.0.1:8080` 不可达时自动 skip，不伪造通过。

## 版本

- 扩展 `0.1.0`，适配器选择器表 **`ds-1.0.0` 是当前真实版本**，`dom_locator.schema_version = 1`。
- 任务书里的 `ds-1.0.3` 只是目标版本，**不是当前代码版本**；等真实 DeepSeek 页面加载 `extension/dist` 采集并校准滚动容器、消息节点后再升版，不为了对齐文档提前改版本号。
- 真实 DeepSeek 页面**尚未验证**：上滚守卫、顶部检测（scrollTop）与选择器只在 DOM 夹具上测过；真实页面的“是否到顶”与更早消息加载方式仍需实测。
- 队列执行链（入队 → 取批 → 发送 → 写库）已有内存 IndexedDB 桩的端到端用例；它不替代真实浏览器里的 IndexedDB 与 Service Worker 回收验证。
