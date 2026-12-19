// Package orchestrator 负责窗口切分、确定性 Mock 编排与真实模型 Pipeline 组装。
//
// 窗口规则来自 docs/03 5.7 与 docs/10 7.4；真实调用只在显式 AllowNetwork=true 时出网。
package orchestrator

import (
	"fmt"
	"unicode/utf8"

	"github.com/ai-conversation-lens/backend/internal/ai"
)

// 窗口硬约束（03 5.7 / 10 7.4）。不得在别处另立阈值。
const (
	MaxWindowMessages  = 40
	MaxWindowRunes     = 12000
	OverlapMessages    = 2
	SingleMessageLimit = 8000
	TruncationMarker   = " [后文截断]"
)

// ChunkOptions 允许调用方覆盖默认值；零值字段使用默认值。
type ChunkOptions struct {
	MaxMessages        int
	MaxRunes           int
	Overlap            int
	SingleMessageLimit int
}

// DefaultChunkOptions 返回 03 5.7 的默认窗口配置。
func DefaultChunkOptions() ChunkOptions {
	return ChunkOptions{
		MaxMessages:        MaxWindowMessages,
		MaxRunes:           MaxWindowRunes,
		Overlap:            OverlapMessages,
		SingleMessageLimit: SingleMessageLimit,
	}
}

func (o ChunkOptions) normalized() (ChunkOptions, error) {
	if o.MaxMessages == 0 {
		o.MaxMessages = MaxWindowMessages
	}
	if o.MaxRunes == 0 {
		o.MaxRunes = MaxWindowRunes
	}
	if o.Overlap == 0 {
		o.Overlap = OverlapMessages
	}
	if o.SingleMessageLimit == 0 {
		o.SingleMessageLimit = SingleMessageLimit
	}
	switch {
	case o.MaxMessages < 1 || o.MaxMessages > MaxWindowMessages:
		return o, fmt.Errorf("chunk: max_messages 必须在 1~%d", MaxWindowMessages)
	case o.MaxRunes < 1:
		return o, fmt.Errorf("chunk: max_runes 必须为正")
	case o.Overlap < 0 || o.Overlap >= o.MaxMessages:
		return o, fmt.Errorf("chunk: overlap 必须在 0~%d", o.MaxMessages-1)
	case o.SingleMessageLimit < 1:
		return o, fmt.Errorf("chunk: single_message_limit 必须为正")
	case o.SingleMessageLimit > o.MaxRunes:
		return o, fmt.Errorf("chunk: single_message_limit 不能大于 max_runes")
	}
	return o, nil
}

// Window 是一个送入模型的窗口（内容已按单条上限截断）。
type Window struct {
	Index         int
	StartSeqNo    int
	EndSeqNo      int
	Messages      []ai.Msg
	OverlapPrefix int  // 开头有多少条消息属于上一窗口的上下文
	Truncated     bool // 是否有消息被截断
	OriginalRunes int  // 截断前 rune 数
	ContentRunes  int  // 实际送入 rune 数
}

// BuildWindows 按消息边界切窗：≤40 条、≤12000 rune、相邻窗口重叠至多 2 条。
//
// 窗口可以以 assistant 消息开头（重叠上下文或异常会话首条）；此时首段的
// start_seq_no 取其后首个 user，schema 校验允许这段 assistant 作为前置上下文。
func BuildWindows(messages []ai.Msg, opts ChunkOptions) ([]Window, error) {
	normalized, err := opts.normalized()
	if err != nil {
		return nil, err
	}
	if len(messages) == 0 {
		return nil, nil
	}
	for i := 1; i < len(messages); i++ {
		if messages[i].SeqNo <= messages[i-1].SeqNo {
			return nil, fmt.Errorf("chunk: seq_no 必须严格递增（%d 之后是 %d）", messages[i-1].SeqNo, messages[i].SeqNo)
		}
	}

	windows := make([]Window, 0, len(messages)/normalized.MaxMessages+1)
	start := 0
	for start < len(messages) {
		end := start
		runes := 0
		truncated := false
		prepared := make([]ai.Msg, 0, normalized.MaxMessages)
		originalRunes := 0

		for end < len(messages) && end-start < normalized.MaxMessages {
			msg := messages[end]
			content, cut := truncateMessage(msg.Content, normalized.SingleMessageLimit)
			count := utf8.RuneCountInString(content)
			if end > start && runes+count > normalized.MaxRunes {
				break
			}
			originalRunes += utf8.RuneCountInString(msg.Content)
			copied := msg
			copied.Content = content
			prepared = append(prepared, copied)
			runes += count
			truncated = truncated || cut
			end++
		}

		window := Window{
			Index:         len(windows),
			StartSeqNo:    prepared[0].SeqNo,
			EndSeqNo:      prepared[len(prepared)-1].SeqNo,
			Messages:      prepared,
			Truncated:     truncated,
			OriginalRunes: originalRunes,
			ContentRunes:  runes,
		}
		if len(windows) > 0 {
			prevEnd := windows[len(windows)-1].EndSeqNo
			for _, msg := range prepared {
				if msg.SeqNo > prevEnd {
					break
				}
				window.OverlapPrefix++
			}
		}
		windows = append(windows, window)

		if end >= len(messages) {
			break
		}
		next := end - normalized.Overlap
		if next <= start {
			next = start + 1
		}
		start = next
	}
	return windows, nil
}

// truncateMessage 把单条消息截到 limit rune，并追加截断标注。
func truncateMessage(content string, limit int) (string, bool) {
	if limit <= 0 || utf8.RuneCountInString(content) <= limit {
		return content, false
	}
	cut := make([]rune, 0, limit)
	for _, r := range content {
		if len(cut) == limit {
			break
		}
		cut = append(cut, r)
	}
	return string(cut) + TruncationMarker, true
}

// ToSplitRequest 把一个窗口转换为 ai.SplitRequest。
func (w Window) ToSplitRequest(conversationID int64, title string, tail []ai.Msg) ai.SplitRequest {
	return ai.SplitRequest{
		ConversationID:    conversationID,
		ConversationTitle: title,
		FromSeqNo:         w.StartSeqNo,
		Messages:          append([]ai.Msg(nil), w.Messages...),
		TailContext:       append([]ai.Msg(nil), tail...),
		MaxSegments:       MaxWindowMessages,
	}
}
