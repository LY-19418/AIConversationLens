package prompt

import (
	"encoding/json"
	"strings"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

// BuildEnrich 组装 enrich-1.0 提示词。
//
// skillBody 来自 skills/conversation-enrichment/SKILL.md，schemaJSON 来自同目录
// schema.json；两者缺失返回 40007。提示只送片段问题、代表回答与目录树，
// 不送完整消息列表，也不含平台字段。
func BuildEnrich(skillBody string, schemaJSON []byte, req ai.PipelineRequest) (Built, error) {
	if strings.TrimSpace(skillBody) == "" {
		return Built{}, apperr.NewDetail(apperr.CodeSkillMissing, "skill", "enrich 技能正文为空")
	}
	if len(schemaJSON) == 0 || !json.Valid(schemaJSON) {
		return Built{}, apperr.NewDetail(apperr.CodeSkillMissing, "schema", "enrich 输出 schema 缺失或不是合法 JSON")
	}
	if len(req.Segments) == 0 {
		return Built{}, apperr.NewDetail(apperr.CodeInvalidParam, "segments", "片段不能为空")
	}

	system := strings.TrimSpace(skillBody) +
		"\n\n## 输出 JSON Schema\n\n```json\n" + strings.TrimSpace(string(schemaJSON)) + "\n```\n\n" +
		"只输出一个 JSON 对象，不要解释，不要 Markdown 代码块围栏。"

	var b strings.Builder
	b.WriteString("请为下面 ")
	b.WriteString(itoa(len(req.Segments)))
	b.WriteString(" 个片段生成标题、摘要、关键词与目录建议。\n\n")

	b.WriteString("目录树（category_ids 只能从这里选，最多 2 个；没有合适目录就返回空数组）：\n")
	if len(req.CategoryTree) == 0 {
		b.WriteString("（空）\n")
	} else {
		for _, node := range req.CategoryTree {
			b.WriteString("- id=")
			b.WriteString(itoa64(node.ID))
			b.WriteString(" name=")
			b.WriteString(node.Name)
			b.WriteString(" level=")
			b.WriteString(itoa(node.Level))
			b.WriteString(" parent_id=")
			b.WriteString(itoa64(node.ParentID))
			if node.IsSystem {
				b.WriteString(" system=1")
			}
			b.WriteString("\n")
		}
	}

	remaining := req.Budget.MaxNewCategories - req.Budget.UsedToday
	if remaining < 0 {
		remaining = 0
	}
	b.WriteString("\nnew_categories 预算：本次最多 ")
	b.WriteString(itoa(remaining))
	b.WriteString(" 个（整个 job 合计）。能复用现有目录就不要新建。\n\n")

	b.WriteString("硬规则：\n")
	b.WriteString("1. 标题 4~40 rune；含中文时汉字至少 4 个；纯英文至少 2 个词。\n")
	b.WriteString("2. 标题不以“如何/怎么/请问/帮我/我想”开头，不含问号，不是纯数字，不照抄模型原始输出。\n")
	b.WriteString("3. 摘要 1~200 rune，不臆造、不复制整段回答、不与回答矛盾。\n")
	b.WriteString("4. 关键词 3~8 个，小写，不含空格，每个 1~32 rune。\n")
	b.WriteString("5. category_ids 0~2 个，必须存在于上面的目录树；不要选系统目录「未分类」。\n")
	b.WriteString("6. new_categories 只在确实需要时给，名称 2~12 字符无标点，parent_id 必须是树内节点或 0；单个问题优先复用目录。\n")
	b.WriteString("7. 无法归类时 category_ids 返回空数组，fallback 返回 \"uncategorized\"；不要猜目录。\n")
	b.WriteString("8. items 必须与片段一一对应，segment_index 从 0 开始，不重不漏。\n\n")

	b.WriteString("片段：\n")
	for i, view := range req.Segments {
		b.WriteString("\n[片段 ")
		b.WriteString(itoa(i))
		b.WriteString("]\n问题：")
		b.WriteString(truncateRunes(view.QuestionText, 2000))
		b.WriteString("\n回答：")
		b.WriteString(truncateRunes(view.AnswerText, 1200))
		if hint := strings.TrimSpace(view.Segment.TitleHint); hint != "" {
			b.WriteString("\n标题提示（仅参考）：")
			b.WriteString(hint)
		}
		b.WriteString("\n")
	}

	return Built{System: system, User: b.String(), Version: EnrichVersion}, nil
}

func itoa64(n int64) string {
	return itoa(int(n))
}
