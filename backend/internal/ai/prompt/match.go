package prompt

import (
	"encoding/json"
	"strings"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

// BuildMatch 组装 match-1.0 归并判定提示词。
//
// 输入只含片段问题、代表回答摘要与候选问题的标题/摘要/关键词，不送完整消息、
// 平台、用户或时间字段；候选 id 是模型唯一可输出的 target。
func BuildMatch(skillBody string, schemaJSON []byte, req ai.MatchRequest) (Built, error) {
	if strings.TrimSpace(skillBody) == "" {
		return Built{}, apperr.NewDetail(apperr.CodeSkillMissing, "skill", "match 技能正文为空")
	}
	if len(schemaJSON) == 0 || !json.Valid(schemaJSON) {
		return Built{}, apperr.NewDetail(apperr.CodeSkillMissing, "schema", "match 输出 schema 缺失或不是合法 JSON")
	}
	if len(req.Candidates) == 0 {
		return Built{}, apperr.NewDetail(apperr.CodeInvalidParam, "candidates", "候选不能为空")
	}

	system := strings.TrimSpace(skillBody) +
		"\n\n## 输出 JSON Schema\n\n```json\n" + strings.TrimSpace(string(schemaJSON)) + "\n```\n\n" +
		"只输出一个 JSON 对象，不要解释，不要 Markdown 代码块围栏。"

	var b strings.Builder
	b.WriteString("请判断下面的新片段是否与候选问题中的某一个属于同一个问题。\n\n")
	b.WriteString("片段问题：\n")
	b.WriteString(truncateRunes(strings.TrimSpace(req.QuestionText), 2000))
	b.WriteString("\n\n代表回答摘要：\n")
	if answer := strings.TrimSpace(req.AnswerDigest); answer != "" {
		b.WriteString(truncateRunes(answer, 500))
	} else {
		b.WriteString("（无）")
	}
	b.WriteString("\n\n候选问题（target_question_id 只能从下面的 id 中选择）：\n")
	for _, cand := range req.Candidates {
		b.WriteString("- id=")
		b.WriteString(itoa64(cand.QuestionID))
		b.WriteString(" title=")
		b.WriteString(truncateRunes(strings.TrimSpace(cand.Title), 60))
		b.WriteString(" keywords=")
		b.WriteString(formatCandidateKeywords(cand.Keywords))
		b.WriteString(" summary=")
		b.WriteString(truncateRunes(strings.TrimSpace(cand.Summary), 120))
		b.WriteString("\n")
	}

	b.WriteString("\n判定规则：\n")
	b.WriteString("1. 三条都满足才是 same：对象相同、意图相同、答案可互补。\n")
	b.WriteString("2. 只有主题相关、技术栈相同或关键词重叠，最多 related，不能 same。\n")
	b.WriteString("3. 同一 API 的不同用法、同一主题的不同报错、同一技术栈的不同目标，按 related 或 different 处理。\n")
	b.WriteString("4. same 的 score 必须在 0.800~1.000；related 在 0.600~0.799；different 在 0.000~0.599。\n")
	b.WriteString("5. 不确定时宁可给 related 或 different，不要为了合并抬高分数。\n")
	b.WriteString("6. target_question_id 必须是候选 id；different 时 target_question_id=0。\n")
	b.WriteString("7. 不要输出平台、用户、时间、消息 ID 或候选以外的字段。\n")

	return Built{System: system, User: b.String(), Version: MatchVersion}, nil
}

// BuildMatchRepair 在 match-1.0 解析/校验失败后请求模型修复一次（总调用 ≤2）。
func BuildMatchRepair(previous, reason string) Built {
	var b strings.Builder
	b.WriteString("上一次归并判定输出不符合 match-1.0 要求，请只做格式修复，不要改变判定结论。\n")
	b.WriteString("失败原因：")
	b.WriteString(strings.TrimSpace(reason))
	b.WriteString("\n\n上一次输出：\n")
	b.WriteString(truncateRunes(previous, 4000))
	b.WriteString("\n\n请重新输出一个完整的 JSON 对象。")
	return Built{
		System:  "你是 JSON 修复器。只输出修正后的 match-1.0 JSON 对象，不输出解释。",
		User:    b.String(),
		Version: MatchVersion + "+repair",
	}
}

func formatCandidateKeywords(keywords []string) string {
	if len(keywords) == 0 {
		return "（无）"
	}
	out := make([]string, 0, len(keywords))
	for _, kw := range keywords {
		kw = strings.TrimSpace(kw)
		if kw == "" {
			continue
		}
		out = append(out, truncateRunes(kw, 32))
		if len(out) == 8 {
			break
		}
	}
	if len(out) == 0 {
		return "（无）"
	}
	return strings.Join(out, ",")
}
