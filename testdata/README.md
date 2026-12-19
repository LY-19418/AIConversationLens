# testdata：构造数据与黄金集

> 维护：测试与代码审查工程师　版本：v0（2026-12-15）
> 依据：`docs/05` v1.3.0 §4.2/§4.3、`docs/02` AC-06/09/13、`docs/11` Q1-01。
> 目录所有权：`testdata/**` 只由测试与代码审查工程师修改。

---

## 1. 数据来源与隐私

| 项 | 内容 |
| --- | --- |
| 来源 | **全部为人工构造**（`source: "synthetic"`），不是真实采集 |
| 真实用户数据 | 无。没有真实账号、真实会话、真实平台消息 ID、真实 Token |
| ID 规则 | 会话 `G-01`~`G-06`、消息 `G0x-mNNN`、问题 `G-0x-Qn`，均为本地编号 |
| 用途限制 | 其中 ID 只是标注编号，**不是**开发库主键；不要用它反查数据库 |
| 可复用性 | 可用于开发、测试、演示与文档示例 |

## 2. 目录与文件

```
testdata/
├─ README.md                 本文件
└─ gold/
   ├─ index.json              清单：版本、来源、目录字典、AC 覆盖说明、6 个房间索引
   └─ rooms/
      ├─ G-01.json            单主题 + 追问密集（12 条，1 个问题）
      ├─ G-02.json            单主题 + 报错追问（16 条，3 个问题，含编辑）
      ├─ G-03.json            React 状态 → CSS → 构建（18 条，4 个问题）
      ├─ G-04.json            Docker → Nginx → HTTPS → 网络 → 健康检查（20 条，5 个问题）
      ├─ G-05.json            简历 → 面试 → 薪资 → 英文自我介绍（18 条，4 个问题）
      └─ G-06.json            装饰器 → asyncio → 打包 → 回到 asyncio（24 条，6 个问题，含重生成）
```

合计 **6 个会话、108 条消息、23 个问题标注**。每个会话 ≥10 条消息，`seq_no` 从 0 连续递增。

## 3. 字段说明

### 3.1 `gold/index.json`

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `schema_version` | string | 本文件格式版本，当前 `gold-set-0.1` |
| `source` | string | 固定 `synthetic`；出现 `real` 必须先脱敏并单独评审 |
| `scope` | object | 会话/消息/问题计数，供脚本断言 |
| `categories` | array | 目录字典，取值与 `docs/08` §6.3 种子一致（1~8 + 未分类 9） |
| `coverage` | object | AC-06 / AC-09 / AC-13 的目标、本样本覆盖点、未覆盖点、是否已执行 |
| `rooms[].file` | string | 相对 `testdata/gold/` 的会话文件路径 |
| `special_cases` | object | 代码块、长回答、编辑、重生成、英文消息、未分类样本的位置索引 |

### 3.2 `rooms/G-xx.json`

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `conversation_id` | string | 稳定编号，如 `G-01` |
| `shape` | string | 形态：单主题、多主题、追问密集、非技术、回退主题 |
| `platform` | string | 固定 `deepseek`；构造数据只用 M1 已实现平台 |
| `platform_conversation_id` | string | 本地编造值，供 A-03 同步测试使用 |
| `url` | string | 编造的 `chat.deepseek.com` 形态地址，只用于「打开原会话」 |
| `messages[].seq_no` | int | 会话内从 0 连续递增；gold 区间以此为坐标 |
| `messages[].role` | string | `user` / `assistant`（构造数据没有 system） |
| `messages[].content` | string | 正文；代码块用 Markdown 围栏 |
| `messages[].edited` | bool，可选 | 该消息在平台上被编辑过（`G-02#4`） |
| `messages[].regenerated` | bool，可选 | 该回答被重新生成过（`G-06#21`） |
| `mutations[]` | array | 变体脚本：`type`（edit/regenerate）、`seq_no`、`before`、`after`、`note`；`after` 必须等于对应消息正文 |
| `questions[]` | array | 标注主体，见下表 |

### 3.3 `questions[]`（问题标注）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `gold_id` | string | 标注唯一 ID，如 `G-02-Q3` |
| `conversation_id` | string | 所属会话，必须与文件名一致 |
| `start_seq_no` / `end_seq_no` | int | 片段边界（含两端）：`start` 为该问题首条 user，`end` 为该问题最后一条 assistant |
| `title` | string | gold 标题，供 AC-09 评分与标题对比 |
| `topic` | string | 主题短语，便于人工核对 |
| `primary_category_id` | int | 主目录，必须 ∈ `acceptable_category_ids` |
| `acceptable_category_ids` | int[] | 可接受目录，1~2 个；用于 AC-13 的「至少命中 1 个」 |
| `note` | string | 标注依据、可接受的另一种切分口径 |

### 3.4 与 `docs/05` §4.2 字段的映射

`docs/05` 建议的 `segments / titles / categories` 三组字段在本 v0 合并进 `questions[]`，便于一个文件同时表达边界与分类：

| docs/05 字段 | 本文件对应 |
| --- | --- |
| `segments[].start_seq_no` / `end_seq_no` | `questions[].start_seq_no` / `end_seq_no` |
| `segments[].topic` / `note` | `questions[].topic` / `note` |
| `titles[]` | `questions[].title` |
| `categories.primary` | `questions[].primary_category_id` |
| `categories.acceptable[]` | `questions[].acceptable_category_ids` |

需要严格 `docs/05` 形态时，由读取方按上表投影即可，不需要改数据。

## 4. 标注口径（与 docs/05 §4.3 一致）

1. 边界以消息为单位，`start` = 首条 user，`end` = 最后一条 assistant。
2. 相邻片段首尾相接、不留空隙；整段会话必须被完整覆盖（0 到 `len(messages)-1`）。
3. 主题切换、追问、回到旧主题按 `docs/02` BR-4.1/BR-4.2 判断。
4. 标题按 BR-5.1~5.5：4~40 rune、汉字 ≥4（纯英文 ≥2 词）、无问号、不以「如何/怎么/请问/帮我/我想」开头。
5. 目录按 `docs/08` 种子目录，每问题最多 2 个；确实无合适目录时标「未分类」（9）。

## 5. 覆盖说明（本样本能证明什么、不能证明什么）

| AC | 本样本覆盖 | **未执行/不能证明** |
| --- | --- | --- |
| AC-06 | 标注格式可被脚本读取；单主题、多主题、追问密集、回退主题四类各至少 1 例；边界连续覆盖 | 无真实会话；无 >40 条跨窗口会话；**未计算 IoU，未判定 75% 命中率** |
| AC-09 | 23 个标题的长度、汉字数、问号、开头词可机器校验 | **未做 5 分制人工评分**；未覆盖禁用词全表；未使用真实模型输出 |
| AC-13 | 23 个问题均有 primary + acceptable，均 ≤2 个；含 1 个「未分类」 | 未训练/调用分类器；**未计算 top-1 与命中率**；未覆盖 15 个目录的完整树 |

> 本文件是 **最小样本**，不是 AC-06/09/13 的验收结论。AC-06 的 75% 与 AC-13 的 60%/80% 必须在真实会话与真实模型输出上另行执行。

## 6. 如何使用

### 6.1 校验数据本身（离线，秒级）

```powershell
cd D:\code\AIConversationLens\tests
go test ./api -run TestGoldenSet -v
```

校验项：JSON 可解析、6 个会话、每会话 ≥10 条消息、≥20 个问题、seq 连续、标注区间连续且完整覆盖、标题规则、目录合法、编辑/重生成样例存在。

### 6.2 作为 A-03 同步输入（需要服务在 8080）

黑盒用例 `TestA03_SyncGoldenConversation` 会把 `G-01` 投影成一次真实 `POST /conversations/sync`，断言 `inserted` 与 seq 分配。它使用独立的 `platform_conversation_id` 后缀，不会与已有数据冲突。

### 6.3 作为拆分/标题/分类评测输入（第二批）

按 `room.questions[]` 逐条比对预测片段：用 `docs/05` §4.3 的 IoU ≥0.8 贪心一对一匹配，命中数除以 23 得到本样本命中率；样本量不足，不能替代 60 片段的正式验收。

**Q3-01 起可用脚本自动评分**（`tests/tools/gold_eval`，独立 main，不进入 `go test`）：设置 `AILENS_BASE_URL`、`AILENS_TOKEN` 后 `cd tests && go run ./tools/gold_eval`，默认对 G-01/G-03/G-06（共 11 个金标段）同步→等 job 终态→拉 A-09 片段计算 IoU（≥0.8 记命中），输出每段与汇总并只清理自己创建的会话；工具不读取、不打印任何模型 API key。用法与指标口径见 `docs/05` §5.15 与 `tests/README.md` §2.2。

## 7. 已知限制

- 未包含真实 DeepSeek 页面结构或 DOM 片段；适配器测试请用扩展侧夹具。
- 未包含 `system` 角色消息与中断回答（`is_incomplete=true`）；这两类在第二批补样本。
- 未包含 120 条以上的长会话，跨窗口续拆（`extends_previous_segment`）未覆盖。
- 标题全部由人工编写，偏「理想输出」；AC-09 的真实评分必须用模型生成结果。
