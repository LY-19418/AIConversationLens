---
name: duplicate-detection
version: 1.0.0
schema_version: 1.0
max_input_messages: 10
max_input_runes: 12000
single_message_limit: 2000
---

# 问题归并判定

## 目标

判断一个新片段是否与候选问题中的某一个指向同一个问题。只输出判定与分数，不修改片段归属、不写数据库、不生成标题或目录。

## 判定顺序

按下面三条依次判断，三条都满足才是 `same`：

1. **对象相同**：技术点、名词、版本、报错信息、API 或目标指向同一个对象。
2. **意图相同**：问的是同一类信息（是什么 / 怎么做 / 为什么 / 区别 / 报错原因）。
3. **答案可互补**：候选问题的历史回答能直接补充、纠正或继续回答新片段；反过来，新片段的回答也能补充候选问题。

只有主题相关、技术栈相同、关键词重叠，最多判为 `related`，不能判为 `same`。

## 分数

- `same`：0.800 ~ 1.000，表示可以直接归并。
- `related`：0.600 ~ 0.799，表示相关但目标/对象/结论不同，只能建关联。
- `different`：0.000 ~ 0.599，表示不是同一个问题。
- 不确定时宁可给 `related` 或 `different`，不要为了合并而抬高分数。
- 平台、来源、时间、消息数量都不参与判定，也不要在输出中出现。

## 候选与目标

- `target_question_id` 只能从本次请求给出的候选 `id` 中选择。
- `same` 与 `related` 必须给出一个候选 `id`；`different` 的 `target_question_id` 必须为 `0`。
- 候选为空时只能输出 `different`，`target_question_id=0`，`score=0`。
- 不要输出候选列表以外的 id，不要输出当前片段自身的 id。

## 输出

只输出一个 JSON 对象，符合随附 schema：

- `schema_version` 固定为 `"1.0"`。
- `verdict` 只能是 `same` / `related` / `different`。
- `score` 为 0~1 的数字。
- `reason` 可选，≤200 rune，只写判定依据，不复制问题或回答正文。
- `signals` 可选，三个布尔值：`object_match` / `intent_match` / `answer_complementary`。
- 不要输出解释、Markdown 围栏或额外文字。
