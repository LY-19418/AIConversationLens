package api

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// GoldenSet 是 testdata/gold/index.json 的结构。
// 字段事实来源：testdata/README.md §3；数据本身为人工构造。
type GoldenSet struct {
	SchemaVersion string                    `json:"schema_version"`
	Name          string                    `json:"name"`
	Version       string                    `json:"version"`
	CreatedAt     string                    `json:"created_at"`
	Source        string                    `json:"source"`
	Scope         GoldenScope               `json:"scope"`
	Categories    []GoldenCategory          `json:"categories"`
	Coverage      map[string]GoldenCoverage `json:"coverage"`
	Rooms         []GoldenRoomRef           `json:"rooms"`
	SpecialCases  GoldenSpecialCases        `json:"special_cases"`
	// Rooms 解析后的内容，由 LoadGoldenSet 填充，不参与 JSON 反序列化。
	Loaded []*GoldenRoom `json:"-"`
}

// GoldenScope 是样本规模。
type GoldenScope struct {
	Conversations int `json:"conversations"`
	Messages      int `json:"messages"`
	Questions     int `json:"questions"`
}

// GoldenCategory 是目录字典项，取值应与 docs/08 §6.3 种子一致。
type GoldenCategory struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Level    int    `json:"level"`
	IsSystem bool   `json:"is_system"`
}

// GoldenCoverage 是某个 AC 的覆盖声明。
type GoldenCoverage struct {
	Target     string `json:"target"`
	V0Sample   string `json:"v0_sample"`
	NotCovered string `json:"not_covered"`
	Executed   bool   `json:"executed"`
}

// GoldenRoomRef 是 rooms[] 的索引项。
type GoldenRoomRef struct {
	File           string `json:"file"`
	ConversationID string `json:"conversation_id"`
	Shape          string `json:"shape"`
	Messages       int    `json:"messages"`
	Questions      int    `json:"questions"`
}

// GoldenSpecialCases 指向编辑、重生成、长回答等特殊样本。
type GoldenSpecialCases struct {
	CodeBlocks           []string     `json:"code_blocks"`
	LongAnswers          []string     `json:"long_answers"`
	EditedMessage        GoldenMsgRef `json:"edited_message"`
	RegeneratedMessage   GoldenMsgRef `json:"regenerated_message"`
	EnglishMessages      []string     `json:"english_messages"`
	UnclassifiedQuestion string       `json:"unclassified_question"`
}

// GoldenMsgRef 是「会话 + seq」定位。
type GoldenMsgRef struct {
	ConversationID string `json:"conversation_id"`
	SeqNo          int    `json:"seq_no"`
	Role           string `json:"role"`
}

// GoldenRoom 是 rooms/G-xx.json 的结构。
type GoldenRoom struct {
	SchemaVersion          string           `json:"schema_version"`
	Source                 string           `json:"source"`
	ConversationID         string           `json:"conversation_id"`
	ConversationTitle      string           `json:"conversation_title"`
	Shape                  string           `json:"shape"`
	Platform               string           `json:"platform"`
	PlatformConversationID string           `json:"platform_conversation_id"`
	URL                    string           `json:"url"`
	LanguageMix            string           `json:"language_mix"`
	Tags                   []string         `json:"tags"`
	Messages               []GoldenMessage  `json:"messages"`
	Mutations              []GoldenMutation `json:"mutations"`
	Questions              []GoldenQuestion `json:"questions"`
}

// GoldenMessage 是一条构造消息。
type GoldenMessage struct {
	SeqNo             int    `json:"seq_no"`
	Role              string `json:"role"`
	Content           string `json:"content"`
	ContentFormat     string `json:"content_format"`
	PlatformMessageID string `json:"platform_message_id"`
	MessageTime       string `json:"message_time"`
	IsIncomplete      bool   `json:"is_incomplete"`
	Edited            bool   `json:"edited"`
	Regenerated       bool   `json:"regenerated"`
}

// GoldenMutation 记录编辑/重生成的前后内容。
type GoldenMutation struct {
	Type   string `json:"type"`
	SeqNo  int    `json:"seq_no"`
	Role   string `json:"role"`
	Before string `json:"before"`
	After  string `json:"after"`
	Note   string `json:"note"`
}

// GoldenQuestion 是一条问题标注。
type GoldenQuestion struct {
	GoldID                string `json:"gold_id"`
	ConversationID        string `json:"conversation_id"`
	StartSeqNo            int    `json:"start_seq_no"`
	EndSeqNo              int    `json:"end_seq_no"`
	Title                 string `json:"title"`
	Topic                 string `json:"topic"`
	PrimaryCategoryID     int    `json:"primary_category_id"`
	AcceptableCategoryIDs []int  `json:"acceptable_category_ids"`
	Note                  string `json:"note"`
}

// GoldenDir 返回黄金集目录；AILENS_GOLD_DIR 可覆盖。
func GoldenDir() string {
	if v := strings.TrimSpace(os.Getenv("AILENS_GOLD_DIR")); v != "" {
		return v
	}
	return filepath.Join("..", "..", "testdata", "gold")
}

// LoadGoldenSet 读取 index.json 与全部 room 文件。
// 这是纯离线操作：不访问网络、不依赖服务是否启动。
func LoadGoldenSet(dir string) (*GoldenSet, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "index.json"))
	if err != nil {
		return nil, fmt.Errorf("读取 index.json: %w", err)
	}
	var set GoldenSet
	if err := json.Unmarshal(raw, &set); err != nil {
		return nil, fmt.Errorf("解析 index.json: %w", err)
	}
	if len(set.Rooms) == 0 {
		return nil, fmt.Errorf("index.json 的 rooms 为空")
	}
	for _, ref := range set.Rooms {
		roomRaw, err := os.ReadFile(filepath.Join(dir, ref.File))
		if err != nil {
			return nil, fmt.Errorf("读取 %s: %w", ref.File, err)
		}
		var room GoldenRoom
		if err := json.Unmarshal(roomRaw, &room); err != nil {
			return nil, fmt.Errorf("解析 %s: %w", ref.File, err)
		}
		set.Loaded = append(set.Loaded, &room)
	}
	return &set, nil
}

// Room 按 conversation_id 取会话。
func (s *GoldenSet) Room(conversationID string) *GoldenRoom {
	for _, r := range s.Loaded {
		if r.ConversationID == conversationID {
			return r
		}
	}
	return nil
}

// AllQuestions 平铺所有问题标注。
func (s *GoldenSet) AllQuestions() []GoldenQuestion {
	out := make([]GoldenQuestion, 0, s.Scope.Questions)
	for _, r := range s.Loaded {
		out = append(out, r.Questions...)
	}
	return out
}

// CategoryByID 按 id 查目录。
func (s *GoldenSet) CategoryByID(id int) (GoldenCategory, bool) {
	for _, c := range s.Categories {
		if c.ID == id {
			return c, true
		}
	}
	return GoldenCategory{}, false
}
