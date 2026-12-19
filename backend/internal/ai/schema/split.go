package schema

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

// Window 是校验时使用的请求窗口。Messages 可为空：
// 为空时只做结构校验（V8/V10 的 assistant 复核跳过，V12 因窗口大小未知不适用），
// 由 service 按 03 5.1 用 SQL 复核角色。
type Window struct {
	StartSeqNo int
	EndSeqNo   int
	Messages   []ai.Msg
}

// Range 是 split-1.0 的 range 对象。
type Range struct {
	StartSeqNo int
	EndSeqNo   int
}

// Document 是拆分输出的结构视图（已解析、未校验）。
// SegmentIndexes 与 Segments 一一对应，仅用于 V4 校验，不进入业务契约。
type Document struct {
	SchemaVersion  string
	Range          Range
	Segments       []ai.Segment
	SegmentIndexes []int
	Notes          string
}

type wireDoc struct {
	SchemaVersion *string       `json:"schema_version"`
	Range         *wireRange    `json:"range"`
	Segments      []wireSegment `json:"segments"`
	Notes         *string       `json:"notes"`
}

type wireRange struct {
	StartSeqNo *int `json:"start_seq_no"`
	EndSeqNo   *int `json:"end_seq_no"`
}

type wireSegment struct {
	SegmentIndex       *int     `json:"segment_index"`
	StartSeqNo         *int     `json:"start_seq_no"`
	EndSeqNo           *int     `json:"end_seq_no"`
	AnchorUserSeqNo    *int     `json:"anchor_user_seq_no"`
	AnswerSeqNo        *int     `json:"answer_seq_no"`
	ExtendsPrevious    *bool    `json:"extends_previous_segment"`
	TopicKey           *string  `json:"topic_key"`
	Intent             *string  `json:"intent"`
	TitleHint          *string  `json:"title_hint"`
	Confidence         *float64 `json:"confidence"`
	IsIncompleteAnswer *bool    `json:"is_incomplete_answer"`
}

var (
	topicKeyPattern = regexp.MustCompile(`^[a-z0-9-]{2,64}$`)
	validIntents    = map[string]bool{
		ai.IntentConcept: true,
		ai.IntentHowto:   true,
		ai.IntentWhy:     true,
		ai.IntentCompare: true,
		ai.IntentDebug:   true,
		ai.IntentOther:   true,
	}
)

// Parse 做容错解析与必填字段检查，不做 V1~V12 的语义校验。
//
// 语法问题返回 40003（无法解析）；字段缺失/类型不符返回 40004（不符合要求）。
func Parse(raw string) (Document, error) {
	cleaned, err := RepairJSON(raw)
	if err != nil {
		return Document{}, unparsable(err)
	}

	var wire wireDoc
	if err := json.Unmarshal(cleaned, &wire); err != nil {
		return Document{}, unparsable(err)
	}
	if wire.SchemaVersion == nil || *wire.SchemaVersion != ai.SchemaVersion10 {
		return Document{}, unparsable(nil)
	}
	if wire.Range == nil || wire.Range.StartSeqNo == nil || wire.Range.EndSeqNo == nil {
		return Document{}, unparsable(nil)
	}

	doc := Document{
		SchemaVersion: *wire.SchemaVersion,
		Range: Range{
			StartSeqNo: *wire.Range.StartSeqNo,
			EndSeqNo:   *wire.Range.EndSeqNo,
		},
		Segments: make([]ai.Segment, 0, len(wire.Segments)),
	}
	if wire.Notes != nil {
		doc.Notes = *wire.Notes
	}

	for i, ws := range wire.Segments {
		seg, err := toSegment(ws, i)
		if err != nil {
			return Document{}, err
		}
		doc.Segments = append(doc.Segments, seg)
		doc.SegmentIndexes = append(doc.SegmentIndexes, *ws.SegmentIndex)
	}
	return doc, nil
}

func toSegment(ws wireSegment, index int) (ai.Segment, error) {
	prefix := "segments[" + itoa(index) + "]"
	switch {
	case ws.SegmentIndex == nil:
		return ai.Segment{}, invalid(prefix+".segment_index", "缺失")
	case ws.StartSeqNo == nil:
		return ai.Segment{}, invalid(prefix+".start_seq_no", "缺失")
	case ws.EndSeqNo == nil:
		return ai.Segment{}, invalid(prefix+".end_seq_no", "缺失")
	case ws.AnchorUserSeqNo == nil:
		return ai.Segment{}, invalid(prefix+".anchor_user_seq_no", "缺失")
	case ws.AnswerSeqNo == nil:
		return ai.Segment{}, invalid(prefix+".answer_seq_no", "缺失")
	case ws.ExtendsPrevious == nil:
		return ai.Segment{}, invalid(prefix+".extends_previous_segment", "缺失")
	case ws.TopicKey == nil:
		return ai.Segment{}, invalid(prefix+".topic_key", "缺失")
	case ws.Intent == nil:
		return ai.Segment{}, invalid(prefix+".intent", "缺失")
	case ws.TitleHint == nil:
		return ai.Segment{}, invalid(prefix+".title_hint", "缺失")
	case ws.Confidence == nil:
		return ai.Segment{}, invalid(prefix+".confidence", "缺失")
	case ws.IsIncompleteAnswer == nil:
		return ai.Segment{}, invalid(prefix+".is_incomplete_answer", "缺失")
	}

	return ai.Segment{
		StartSeqNo:      *ws.StartSeqNo,
		EndSeqNo:        *ws.EndSeqNo,
		AnchorUserSeqNo: *ws.AnchorUserSeqNo,
		AnswerSeqNo:     *ws.AnswerSeqNo,
		ExtendsPrevious: *ws.ExtendsPrevious,
		Confidence:      *ws.Confidence,
		TopicKey:        *ws.TopicKey,
		Intent:          *ws.Intent,
		TitleHint:       *ws.TitleHint,
	}, nil
}

// ParseAndValidate 是 service 的入口：容错解析 + V1~V12。
func ParseAndValidate(raw string, win Window, maxSegments int) (ai.SplitResult, error) {
	doc, err := Parse(raw)
	if err != nil {
		return ai.SplitResult{}, err
	}
	return Validate(doc, win, maxSegments)
}

// Validate 逐条执行 docs/03 5.5 的 V1~V12。
//
// V1/V2 返回 40003；V3~V8/V12 返回 40004；V9/V10/V11 直接修正并累计 Normalized。
func Validate(doc Document, win Window, maxSegments int) (ai.SplitResult, error) {
	if doc.SchemaVersion != ai.SchemaVersion10 {
		return ai.SplitResult{}, unparsable(nil) // V1
	}
	if doc.Range.StartSeqNo != win.StartSeqNo || doc.Range.EndSeqNo != win.EndSeqNo {
		return ai.SplitResult{}, unparsable(nil) // V2
	}

	if maxSegments <= 0 || maxSegments > ai.DefaultMaxSegments {
		maxSegments = ai.DefaultMaxSegments
	}
	// V3
	if len(doc.Segments) == 0 || len(doc.Segments) > maxSegments {
		return ai.SplitResult{}, invalid("segments", "数量必须在 1~40 之间")
	}
	if len(doc.SegmentIndexes) != len(doc.Segments) {
		return ai.SplitResult{}, invalid("segments", "segment_index 缺失")
	}

	// V4
	for i, idx := range doc.SegmentIndexes {
		if idx != i {
			return ai.SplitResult{}, invalid("segments["+itoa(i)+"].segment_index", "必须从 0 连续递增")
		}
	}

	// V5：首段从 range.start 开始；唯一例外是前置 assistant 上下文
	// （会话首条异常为 assistant，或增量窗口以重叠的 assistant 开头）。
	first := doc.Segments[0]
	last := doc.Segments[len(doc.Segments)-1]
	if first.StartSeqNo < doc.Range.StartSeqNo {
		return ai.SplitResult{}, invalid("segments[0].start_seq_no", "不能早于 range.start_seq_no")
	}
	if first.StartSeqNo != doc.Range.StartSeqNo {
		if !hasOnlyAssistantPreamble(win.Messages, doc.Range.StartSeqNo, first.StartSeqNo) {
			return ai.SplitResult{}, invalid("segments[0].start_seq_no", "必须等于 range.start_seq_no")
		}
	}
	if last.EndSeqNo != doc.Range.EndSeqNo {
		return ai.SplitResult{}, invalid("segments[last].end_seq_no", "必须等于 range.end_seq_no")
	}

	// V6 + V7
	for i, seg := range doc.Segments {
		if seg.StartSeqNo > seg.EndSeqNo {
			return ai.SplitResult{}, invalid(segField(i, "start_seq_no"), "start 不能大于 end")
		}
		if seg.StartSeqNo < doc.Range.StartSeqNo || seg.EndSeqNo > doc.Range.EndSeqNo {
			return ai.SplitResult{}, invalid(segField(i, "start_seq_no"), "必须落在 range 内")
		}
		if i > 0 && doc.Segments[i-1].EndSeqNo+1 != seg.StartSeqNo {
			return ai.SplitResult{}, invalid(segField(i, "start_seq_no"), "相邻片段必须无缝且不重叠")
		}
	}

	// 5.2 字段约束：topic_key / intent / title_hint / confidence。
	for i, seg := range doc.Segments {
		if !topicKeyPattern.MatchString(seg.TopicKey) {
			return ai.SplitResult{}, invalid(segField(i, "topic_key"), "只允许 2~64 位小写字母、数字与连字符")
		}
		if !validIntents[seg.Intent] {
			return ai.SplitResult{}, invalid(segField(i, "intent"), "不在允许的枚举内")
		}
		if n := utf8.RuneCountInString(seg.TitleHint); n != 0 && (n < 4 || n > 40) {
			return ai.SplitResult{}, invalid(segField(i, "title_hint"), "必须为空或 4~40 rune")
		}
		if seg.Confidence < 0 || seg.Confidence > 1 {
			return ai.SplitResult{}, invalid(segField(i, "confidence"), "必须在 0~1 之间")
		}
	}

	messages := make(map[int]ai.Msg, len(win.Messages))
	for _, msg := range win.Messages {
		messages[msg.SeqNo] = msg
	}

	// V8：起点必须是 user 消息。窗口消息缺失时由 service 用 SQL 复核。
	if len(win.Messages) > 0 {
		for i, seg := range doc.Segments {
			msg, ok := messages[seg.StartSeqNo]
			if !ok {
				return ai.SplitResult{}, invalid(segField(i, "start_seq_no"), "窗口内不存在该 seq")
			}
			if !msg.IsUser() {
				return ai.SplitResult{}, invalid(segField(i, "start_seq_no"), "必须指向 role=user 的消息")
			}
		}
	}

	normalized := 0

	// V9：anchor 必须等于 start（归一化，不重试）。
	for i := range doc.Segments {
		if doc.Segments[i].AnchorUserSeqNo != doc.Segments[i].StartSeqNo {
			doc.Segments[i].AnchorUserSeqNo = doc.Segments[i].StartSeqNo
			normalized++
		}
	}

	// V10：answer 必须是段内 assistant，否则置 -1（归一化，不重试）。
	for i := range doc.Segments {
		seg := &doc.Segments[i]
		if seg.AnswerSeqNo == -1 {
			continue
		}
		bad := seg.AnswerSeqNo < seg.StartSeqNo || seg.AnswerSeqNo > seg.EndSeqNo
		if !bad && len(win.Messages) > 0 {
			msg, ok := messages[seg.AnswerSeqNo]
			if !ok || !msg.IsAssistant() {
				bad = true
			}
		}
		if bad {
			seg.AnswerSeqNo = -1
			normalized++
		}
	}

	// V11：extends_previous 只允许出现在第 0 段（归一化，不重试）。
	for i := range doc.Segments {
		if i > 0 && doc.Segments[i].ExtendsPrevious {
			doc.Segments[i].ExtendsPrevious = false
			normalized++
		}
	}

	// V12：段数必须小于窗口消息数（不允许每条消息一个问题）。
	// 仅当窗口消息数 >= 2 时适用；单条消息窗口直接放行，消息为空时不回退到
	// range 宽度猜测窗口大小（docs/03 5.5）。
	if len(win.Messages) >= 2 && len(doc.Segments) >= len(win.Messages) {
		return ai.SplitResult{}, invalid("segments", "段数必须小于窗口消息数")
	}

	notes := doc.Notes
	if utf8.RuneCountInString(notes) > 500 {
		notes = truncateRunes(notes, 500)
	}

	return ai.SplitResult{
		StartSeqNo: doc.Range.StartSeqNo,
		EndSeqNo:   doc.Range.EndSeqNo,
		Segments:   doc.Segments,
		Notes:      notes,
		Normalized: normalized,
	}, nil
}

// IsRetryable 报告该错误是否值得追加"更严格提示"重试一次（03 5.6）。
func IsRetryable(err error) bool {
	return apperr.Is(err, apperr.CodeSplitUnparsable) || apperr.Is(err, apperr.CodeSplitInvalid)
}

func unparsable(cause error) *apperr.Error {
	e := apperr.New(apperr.CodeSplitUnparsable)
	if cause != nil {
		return e.WithCause(cause)
	}
	return e
}

func invalid(field, reason string) *apperr.Error {
	return apperr.NewDetail(apperr.CodeSplitInvalid, field, reason)
}

func segField(index int, name string) string {
	return "segments[" + itoa(index) + "]." + name
}

// hasOnlyAssistantPreamble 判断 [from, to) 是否全部是 assistant 上下文。
func hasOnlyAssistantPreamble(messages []ai.Msg, from, to int) bool {
	if len(messages) == 0 || to <= from {
		return false
	}
	found := false
	for _, msg := range messages {
		if msg.SeqNo < from {
			continue
		}
		if msg.SeqNo >= to {
			break
		}
		found = true
		if msg.IsUser() {
			return false
		}
	}
	return found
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

func truncateRunes(s string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(s) <= limit {
		return s
	}
	count := 0
	for i := range s {
		if count == limit {
			return strings.TrimSpace(s[:i])
		}
		count++
	}
	return s
}
