// Package prompt 负责组装提示词，不发起模型调用。
//
// 提示词的语义由 skills/*/SKILL.md 定义；本包只做上下文渲染与版本标记。
// prompt_version 必须随提示逻辑变化而升级（docs/03 5.8）。
package prompt

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

// 提示词版本。03 5.8：prompt_version 必须写入 split_jobs。
const (
	// SegmentationVersion 随边界规则变化递增（A3-01：强化子话题边界；A3-02：补 G-03/G-06 对照边界）。
	SegmentationVersion = "seg-1.2.0"
	EnrichVersion       = "enrich-1.0.0"
	MatchVersion        = "match-1.0.0"
)

// Built 是渲染好的提示词。
type Built struct {
	System  string
	User    string
	Version string
}

type promptMessage struct {
	SeqNo        int    `json:"seq_no"`
	Role         string `json:"role"`
	Content      string `json:"content"`
	IsIncomplete bool   `json:"is_incomplete,omitempty"`
}

// BuildSegmentation 组装问题拆分提示词。
//
// skillBody 来自 skills/conversation-segmentation/SKILL.md 的正文；
// schemaJSON 来自同目录 schema.json。两者缺失都会返回 40007。
func BuildSegmentation(skillBody string, schemaJSON []byte, req ai.SplitRequest) (Built, error) {
	if strings.TrimSpace(skillBody) == "" {
		return Built{}, apperr.NewDetail(apperr.CodeSkillMissing, "skill", "拆分技能正文为空")
	}
	if len(schemaJSON) == 0 || !json.Valid(schemaJSON) {
		return Built{}, apperr.NewDetail(apperr.CodeSkillMissing, "schema", "拆分输出 schema 缺失或不是合法 JSON")
	}
	if len(req.Messages) == 0 {
		return Built{}, apperr.NewDetail(apperr.CodeInvalidParam, "messages", "窗口不能为空")
	}

	system := strings.TrimSpace(skillBody) +
		"\n\n## 输出 JSON Schema\n\n```json\n" + strings.TrimSpace(string(schemaJSON)) + "\n```\n\n" +
		"只输出一个 JSON 对象，不要解释，不要 Markdown 代码块围栏。"

	var b strings.Builder
	b.WriteString("请拆分下面这一窗口的对话。\n\n")
	b.WriteString("会话标题：")
	if strings.TrimSpace(req.ConversationTitle) == "" {
		b.WriteString("（未命名）")
	} else {
		b.WriteString(req.ConversationTitle)
	}
	b.WriteString("\n窗口范围：start_seq_no=")
	b.WriteString(itoa(req.Messages[0].SeqNo))
	b.WriteString("，end_seq_no=")
	b.WriteString(itoa(req.Messages[len(req.Messages)-1].SeqNo))
	b.WriteString("，最多 ")
	b.WriteString(itoa(maxSegments(req.MaxSegments)))
	b.WriteString(" 个片段。\n\n")

	b.WriteString("边界判定（先判“是不是新问题”，再判边界）：\n")
	b.WriteString("1. 新开一段：出现新的独立目标、对象、API、比较对象、技术栈或工具链；即使仍在同一大主题、同一种语言或同一个框架下，也切开（同一工具链的连续排障见第 3 条）。\n")
	b.WriteString("2. 留在同段：同一对象、同一目标下的追问、澄清、补充条件、举例、代码修订/重试、同一机制的不同写法/配置变体，以及对同一方案的清理、边界和失败场景追问。\n")
	b.WriteString("3. 留同段（同一工具链/构建链的症状变化）：同一条构建/打包/运行链路上连续排障，症状从环境变量替换，转到运行时配置，再换到产物体积或产物缺文件，只要工具链与产物没变，就留在同段；换症状、换报错、换指标都不是切分理由。\n")
	b.WriteString("4. 新开一段（同一技术点换到另一套做法或新机制层）：上一段在解决一个具体需求或故障，新消息转为对比另一套具名做法、或追问该技术点更深的机制，比如从“怎么保留 __name__”转到“wraps 与直接赋值的区别”“带参装饰器为什么多一层”；答案无法补全上一问、也无法共用同一个标题时，切开，之后围绕这套做法或机制的连续追问留在新段内。同一库、同一语言不是合并理由。\n")
	b.WriteString("5. 留同段（针对刚给出的回答细节）：追问上一段回答里刚提到的属性、参数、配置项或分支，比如“__wrapped__ 有什么用”“auto-fill 与 auto-fit 的区别”“proxy_pass 带不带斜杠”，即使出现新的具名名词，也留在同段。\n")
	b.WriteString("6. 同一语言、同一框架、同一关键词、同一技术栈都不是合并理由；“主题相关”不等于同一个问题。\n")
	b.WriteString("7. 不要把两个独立问题合成一段，也不要把同一问题的后续追问拆开；回到已经结束的旧主题必须新开一段。\n\n")

	b.WriteString("自检（输出前对相邻段各做一次）：\n")
	b.WriteString("1. 标题自检：两段能共用同一个标题（如“Vite 构建配置”）说明可能该合并；只能各起一个标题（如“装饰器保留元信息”与“wraps 与带参装饰器结构”）说明该切开。\n")
	b.WriteString("2. 症状自检：新消息是同一链路上的新症状（体积变大、产物缺文件、订阅泄漏换依赖数组），还是另一个独立目标？前者合并，后者切开。\n\n")

	b.WriteString("边界对照（正例=该切，反例=不该切）：\n")
	b.WriteString("- 正例：Python 装饰器。保留 __name__/docstring → __wrapped__ 有什么用，留同段；随后“wraps 与直接赋值有什么区别”“带参装饰器为什么多一层”另起一段，两条合在这个新段。\n")
	b.WriteString("- 反例：Vite 构建。process.env 是 undefined → 运行时配置怎么给 → 打包体积突然变大从哪里查，全部留在一段；不要因为“体积”看起来像新主题就切开。\n")
	b.WriteString("- 反例：React effect。订阅泄漏 → 依赖数组里的 ref，同一 effect 的细节，留同段。\n")
	b.WriteString("- 反例：Go 泛型约束。comparable 与 any 的差别 → map key 为什么不能用 slice → ~int 与 int 的区别，同一对象上的连续追问，全部留在一段。\n")
	b.WriteString("- 正例：Docker 部署。镜像瘦身 → CGO 副作用（留）→ Nginx upstream 配置 → proxy_pass 斜杠（留）→ 本地自签证书（换关注点，另起一段）。\n\n")

	b.WriteString("硬规则：\n")
	b.WriteString("1. 边界只能落在消息之间，用 seq_no 表示；start_seq_no 必须是 role=user 的消息。\n")
	b.WriteString("2. 片段连续、不重叠、不遗漏：首段 start 等于窗口首条，末段 end 等于窗口末条，prev.end+1 == next.start。\n")
	b.WriteString("3. 一条 user 消息内含多个领域时不切分；代码块不从中间切断。\n")
	b.WriteString("4. 片段数必须小于消息条数，不允许每条消息一个片段。\n")
	b.WriteString("5. 窗口开头的重叠消息仅用于判断是否延续上一片段；若延续，第 0 段 extends_previous_segment=true。\n")
	b.WriteString("6. answer_seq_no 取段内最后一条 assistant，没有则 -1。\n")
	b.WriteString("7. anchor_user_seq_no 必须等于 start_seq_no。\n\n")

	if len(req.TailContext) > 0 {
		b.WriteString("上一已确认片段的尾部（仅用于判断延续，不要重复输出）：\n")
		writeMessages(&b, req.TailContext)
		b.WriteString("\n")
	}

	b.WriteString("待拆分消息：\n")
	writeMessages(&b, req.Messages)

	return Built{System: system, User: b.String(), Version: SegmentationVersion}, nil
}

// BuildRepair 在解析/校验失败后请求模型修复一次（03 5.6，总调用 ≤2 次）。
func BuildRepair(previous, reason string) Built {
	var b strings.Builder
	b.WriteString("上一次输出不符合要求，请只做格式修复，不要改变问题边界与语义。\n")
	b.WriteString("失败原因：")
	b.WriteString(strings.TrimSpace(reason))
	b.WriteString("\n\n上一次输出：\n")
	b.WriteString(truncateRunes(previous, 6000))
	b.WriteString("\n\n请重新输出一个完整的 JSON 对象。")
	return Built{
		System:  "你是 JSON 修复器。只输出修正后的 JSON 对象，不输出解释。",
		User:    b.String(),
		Version: SegmentationVersion + "+repair",
	}
}

func writeMessages(b *strings.Builder, messages []ai.Msg) {
	for _, msg := range messages {
		payload := promptMessage{
			SeqNo:        msg.SeqNo,
			Role:         msg.Role,
			Content:      msg.Content,
			IsIncomplete: msg.IsIncomplete,
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			continue
		}
		b.Write(raw)
		b.WriteString("\n")
	}
}

func maxSegments(n int) int {
	if n <= 0 || n > ai.DefaultMaxSegments {
		return ai.DefaultMaxSegments
	}
	return n
}

func truncateRunes(s string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(s) <= limit {
		return s
	}
	runes := []rune(s)
	return string(runes[:limit]) + "…"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
