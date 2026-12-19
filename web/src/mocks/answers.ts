export type AnswerGroup = 'go' | 'database' | 'frontend' | 'ai' | 'ops' | 'general';

export function resolveAnswerGroup(categoryIds: number[]): AnswerGroup {
  const primary = categoryIds[0] ?? 0;
  if ([10, 11, 12].includes(primary)) return 'go';
  if ([2, 20, 21].includes(primary)) return 'database';
  if ([13, 14, 15].includes(primary)) return 'frontend';
  if ([3, 30, 31].includes(primary)) return 'ai';
  if ([4, 40, 41].includes(primary)) return 'ops';
  return 'general';
}

function goAnswer(title: string): string {
  return [
    `## 结论`,
    `关于「${title}」，关键不是记住结论，而是先分清控制流和数据流：控制流决定下一步执行哪段代码，数据流决定后续处理器还能读到什么。`,
    ``,
    `## 执行顺序`,
    `1. 进入中间件 A，执行放行之前的逻辑。`,
    `2. 调用下一个处理器，直到业务 handler 返回。`,
    `3. 回到 A，继续执行放行之后的收尾逻辑。`,
    `4. 如果中途截断请求链，后续处理器不再执行，但当前函数仍会继续往下走。`,
    ``,
    `| 场景 | 推荐写法 | 原因 |`,
    `| --- | --- | --- |`,
    `| 鉴权失败 | 立即终止并返回 401 | 避免后续处理器写响应 |`,
    `| 记录耗时 | 放行后 defer 统计 | 需要拿到完整调用链 |`,
    `| 注入请求 ID | 放行前写入上下文 | 后续处理器都能读到 |`,
    ``,
    '```go',
    'func Trace() gin.HandlerFunc {',
    '    return func(c *gin.Context) {',
    '        requestID := c.GetHeader("X-Request-Id")',
    '        if requestID == "" {',
    '            requestID = newRequestID()',
    '        }',
    '        c.Set("middleware.trace.request_id", requestID)',
    '        c.Set("middleware.trace.component.name", "auth.middleware.gin.v1.request-context.propagation")',
    '        started := time.Now()',
    '        c.Next()',
    '        log.Printf("request_id=%s path=%s cost=%s", requestID, c.FullPath(), time.Since(started))',
    '    }',
    '}',
    '```',
    ``,
    `> 注意：截断请求链之后不会自动中断当前函数，仍然要显式 return；否则后面的代码会继续执行，甚至重复写响应。`,
    ``,
    `## 常见坑`,
    `- 截断后继续写响应，出现响应头重复写入。`,
    `- 放行之后才读取请求体，此时内容可能已经被业务层读空。`,
    `- 用猜测代替状态判断，建议直接检查响应是否已经写入。`,
    `- 在中间件里做长耗时操作，拖慢整条请求链。`,
    ``,
    `## 落地建议`,
    `把中间件按职责拆小：鉴权、追踪、恢复各自独立，顺序在启动处集中注册并写注释；单测里用最小路由验证“放行”和“截断”两条路径。`,
  ].join('\n');
}

function databaseAnswer(title: string): string {
  return [
    `## 结论`,
    `「${title}」这类问题先看执行计划，再谈索引和参数。没有 EXPLAIN 结论的优化，多数只是换一种写法。`,
    ``,
    `## 排查步骤`,
    `1. 用 EXPLAIN 看 type、key、rows 与 Extra，确认是否走到目标索引。`,
    `2. 检查查询条件顺序与联合索引的最左前缀是否匹配。`,
    `3. 把范围条件放到最后，避免它后面的列失去定位能力。`,
    `4. 对比改写前后的扫描行数，而不是只看耗时。`,
    ``,
    `## 索引与写法`,
    '```sql',
    'CREATE INDEX idx_questions_user_category_time',
    '    ON questions (user_id, primary_category_id, last_discussed_at DESC, id DESC)',
    '    USING BTREE COMMENT \'列表按目录与最近讨论排序\';',
    '```',
    ``,
    `| 现象 | 可能原因 | 处理 |`,
    `| --- | --- | --- |`,
    `| 走了索引但扫描行数很大 | 区分度低或范围条件过早 | 调整列顺序或补覆盖列 |`,
    `| 排序出现 filesort | 排序字段与索引顺序不一致 | 让排序字段跟索引尾部一致 |`,
    `| 查询偶发变慢 | 长事务或锁等待 | 看锁等待与慢日志，避开长事务 |`,
    ``,
    `## 数据一致性`,
    `写库与缓存更新要定一个顺序，失败进入补偿队列；不要用延时双删掩盖竞态，先保证最终一致，再谈实时性。`,
    ``,
    `> 排序与分页建议用“时间 + id”的游标，不要用 offset：翻页过程中插入新数据会让 offset 分页重复或漏行。`,
  ].join('\n');
}

function frontendAnswer(title: string): string {
  return [
    `## 结论`,
    `「${title}」可以拆成三件事：状态放在哪、请求何时发、渲染如何避免抖动。先把这三件事分开，再写组件。`,
    ``,
    `## 推荐结构`,
    `- 服务端数据交给请求缓存层，组件不自己保存副本。`,
    `- 选中项、展开状态这类纯 UI 状态放本地或轻量 store。`,
    `- 列表 key 用后端稳定 id，分页合并时按 id 去重。`,
    ``,
    `## 示例`,
    '```tsx',
    'const query = useInfiniteQuery({',
    "  queryKey: ['questions', categoryId, keyword],",
    '  queryFn: ({ pageParam, signal }) =>',
    '    fetchQuestions({ category_id: categoryId, q: keyword, cursor: pageParam, page_size: 20 }, signal),',
    '  initialPageParam: null as string | null,',
    '  getNextPageParam: (last) => (last.page.has_more ? last.page.next_cursor : undefined),',
    '});',
    '```',
    ``,
    `| 问题 | 建议 |`,
    `| --- | --- |`,
    `| 切换筛选后列表闪烁 | 保留旧数据 120ms，再用骨架替换 |`,
    `| 加载更多出现重复项 | 合并前按 id 去重，游标由服务端给 |`,
    `| 窄屏三栏挤压 | 目录收成图标轨道，预览保持弹性 |`,
    ``,
    `## 可访问性`,
    `列表项用真实链接，天然支持新标签打开；当前项加 aria-current，切换后用 aria-live 播报标题和讨论次数。`,
    ``,
    `> 不要把请求错误直接渲染成异常堆栈。面向用户的文案只说结果与下一步，例如“列表加载失败”，旁边给重试。`,
  ].join('\n');
}

function aiAnswer(title: string): string {
  return [
    `## 结论`,
    `「${title}」的稳定做法是：提示词约束 + 服务端校验 + 失败降级，三层都要有，不能只靠模型自觉。`,
    ``,
    `## 提示词骨架`,
    '```json',
    '{',
    '  "task": "conversation-segmentation",',
    '  "schema_version": "split-1.0",',
    '  "rules": ["按消息边界切分", "区间连续且不重叠", "只输出 JSON"],',
    '  "output": { "segments": [{ "start_seq_no": 0, "end_seq_no": 2 }] }',
    '}',
    '```',
    ``,
    `| 层次 | 做什么 | 失败后 |`,
    `| --- | --- | --- |`,
    `| 提示层 | 说明拆分规则与输出格式 | 模型返回不合规 |`,
    `| 解析层 | 去代码块、取首个完整对象、去尾逗号 | 重试一次 |`,
    `| 校验层 | 字段类型、区间连续、覆盖完整 | 降级为新建问题 |`,
    ``,
    `## 阈值与取舍`,
    `同题判定建议分档：高分直接归并，中间区间降为关联，低分或调用失败一律新建。阈值调整必须用标注集验证，不能凭感觉。`,
    ``,
    `## 可重复性`,
    `流程测试用确定性 Mock，固定输入对应固定输出；真实模型调用单独做抽样评估，两者不要混在同一组单测里。`,
    ``,
    `> 长对话按消息边界切窗，保留少量重叠用于衔接；单条过长时截断并标注，不要悄悄丢掉后半段。`,
  ].join('\n');
}

function opsAnswer(title: string): string {
  return [
    `## 结论`,
    `「${title}」优先确认环境边界：端口、数据目录、配置文件分别属于哪个实例，再动手改。`,
    ``,
    `## 检查顺序`,
    `1. 看进程实际使用的命令行参数，不只看进程名。`,
    `2. 确认端口监听地址与占用者，避免连到系统实例。`,
    `3. 核对数据目录与配置文件路径，再决定启动或停止。`,
    `4. 改动前留一份可回滚的备份或快照。`,
    ``,
    `## 常用命令`,
    '```bash',
    '# 只查看本项目实例，避免误伤系统服务',
    'netstat -ano | findstr :3307',
    'docker compose ps',
    'docker compose logs --tail=100 mysql',
    '```',
    ``,
    `| 现象 | 常见原因 | 处理 |`,
    `| --- | --- | --- |`,
    `| 端口被占用 | 已有实例或系统服务 | 换端口或先确认占用者 |`,
    `| 容器启动后立即退出 | 数据目录权限或配置错误 | 看日志首行错误 |`,
    `| 时区不对 | 容器未设置 TZ | 显式设置时区与环境变量 |`,
    ``,
    `## 安全边界`,
    `开发库只监听 127.0.0.1，不使用弱口令暴露到局域网；脚本停止实例前做二次校验，避免结束同名的其他进程。`,
    ``,
    `> 运行数据、日志和本地数据库目录应写进忽略规则，不进入版本库。`,
  ].join('\n');
}

function generalAnswer(title: string): string {
  return [
    `## 结论`,
    `「${title}」先明确目标和约束，再选方法。没有约束的方案通常只是在转移成本。`,
    ``,
    `## 拆解`,
    `1. 写下这次要解决的具体问题，避免把几个问题混在一起。`,
    `2. 列出不能改变的条件，例如时间、预算、已有工具。`,
    `3. 选一个最小可验证的做法，先跑一轮。`,
    `4. 根据结果调整，不重写整份计划。`,
    ``,
    `| 维度 | 要问的问题 |`,
    `| --- | --- |`,
    `| 目标 | 完成后能判断成功吗 |`,
    `| 成本 | 时间与维护成本由谁承担 |`,
    `| 风险 | 最坏情况能否回退 |`,
    ``,
    `## 执行建议`,
    `把任务拆到半天以内能完成的程度，每项写清交付物；每天留一段缓冲处理意外，比把计划排满更可靠。`,
    ``,
    `> 记录结论时同时写下适用条件。脱离条件的“最佳实践”，换一个场景就可能变成坑。`,
  ].join('\n');
}

export function buildAnswerPreview(group: AnswerGroup, title: string): string {
  switch (group) {
    case 'go':
      return goAnswer(title);
    case 'database':
      return databaseAnswer(title);
    case 'frontend':
      return frontendAnswer(title);
    case 'ai':
      return aiAnswer(title);
    case 'ops':
      return opsAnswer(title);
    default:
      return generalAnswer(title);
  }
}

export function buildShortAnswer(group: AnswerGroup, title: string): string {
  const shared = `简单说，「${title}」先按最小范围验证，再决定是否扩大。`;
  switch (group) {
    case 'go':
      return `${shared}\n\n- 放行与截断是两条不同路径，截断后仍要 return。\n- 请求体只读一次，需要复用就先缓存再还原。\n- 中间件顺序在启动处集中注册，别散落在各处。`;
    case 'database':
      return `${shared}\n\n- 先 EXPLAIN，再看索引顺序与扫描行数。\n- 范围条件后面的列通常失去定位能力。\n- 分页用时间加 id 的游标，别用 offset。`;
    case 'frontend':
      return `${shared}\n\n- 服务端数据交给请求缓存，组件不存副本。\n- 列表 key 用稳定 id，分页合并先按 id 去重。\n- 窄屏优先折叠目录，不压缩预览。`;
    case 'ai':
      return `${shared}\n\n- 提示词给 schema，服务端仍要逐字段校验。\n- 解析失败先重试一次，再降级新建。\n- 流程测试用确定性 Mock，真实调用单独抽样。`;
    case 'ops':
      return `${shared}\n\n- 先确认端口、数据目录和配置文件属于哪个实例。\n- 停止服务前做二次校验，避免误伤系统进程。\n- 本地数据目录写进忽略规则，不进版本库。`;
    default:
      return `${shared}\n\n- 先写清目标与不能改变的条件。\n- 选一个最小可验证的做法先跑一轮。\n- 根据结果调整，不重写整份计划。`;
  }
}
