package skill

import (
	"os"
	"path/filepath"
	"sort"
	"sync"

	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

// 第一批必须存在的技能。第二批再加入 duplicate-detection 等。
var defaultSkillNames = []string{"conversation-segmentation"}

// DefaultSkillNames 返回第一批必需技能名。
func DefaultSkillNames() []string {
	out := make([]string, len(defaultSkillNames))
	copy(out, defaultSkillNames)
	return out
}

// Registry 是进程内技能注册表，只读、可并发访问。
type Registry struct {
	mu     sync.RWMutex
	root   string
	skills map[string]*Skill
}

// NewRegistry 创建空注册表。
func NewRegistry() *Registry {
	return &Registry{skills: make(map[string]*Skill)}
}

// Load 从 root 加载指定技能；names 为空时加载第一批必需技能。
//
// 任一技能缺失或格式不合法即返回 40007，启动期即失败（fail fast）。
func (r *Registry) Load(root string, names ...string) error {
	if r == nil {
		return apperr.New(apperr.CodeSkillMissing)
	}
	if root == "" {
		return apperr.NewDetail(apperr.CodeSkillMissing, "skills_root", "技能目录为空")
	}
	if len(names) == 0 {
		names = DefaultSkillNames()
	}

	loaded := make(map[string]*Skill, len(names))
	for _, name := range names {
		s, err := Load(filepath.Join(root, name))
		if err != nil {
			return err
		}
		loaded[s.Name] = s
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.root = root
	for name, s := range loaded {
		r.skills[name] = s
	}
	return nil
}

// Register 注册一个已加载的技能。
func (r *Registry) Register(s *Skill) error {
	if r == nil || s == nil {
		return apperr.NewDetail(apperr.CodeSkillMissing, "skill", "技能为空")
	}
	if s.Name == "" {
		return apperr.NewDetail(apperr.CodeSkillMissing, "skill", "技能名为空")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.skills[s.Name] = s
	return nil
}

// Get 返回指定技能。
func (r *Registry) Get(name string) (*Skill, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.skills[name]
	return s, ok
}

// MustGet 返回指定技能；缺失时返回 40007。
func (r *Registry) MustGet(name string) (*Skill, error) {
	s, ok := r.Get(name)
	if !ok {
		return nil, apperr.NewDetail(apperr.CodeSkillMissing, "skill", "未加载技能："+name)
	}
	return s, nil
}

// Root 返回加载时使用的技能根目录。
func (r *Registry) Root() string {
	if r == nil {
		return ""
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.root
}

// Names 返回已加载技能名（排序后）。
func (r *Registry) Names() []string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.skills))
	for name := range r.skills {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Default 按环境变量 AILENS_SKILLS_DIR 或向上查找 skills/ 加载第一批技能。
func Default() (*Registry, error) {
	root := os.Getenv("AILENS_SKILLS_DIR")
	if root == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, apperr.New(apperr.CodeSkillMissing).WithCause(err)
		}
		found, ok := FindRoot(cwd)
		if !ok {
			return nil, apperr.NewDetail(apperr.CodeSkillMissing, "skills_root", "从 "+cwd+" 向上未找到 skills/conversation-segmentation/SKILL.md")
		}
		root = found
	}
	reg := NewRegistry()
	if err := reg.Load(root); err != nil {
		return nil, err
	}
	return reg, nil
}

// FindRoot 从 start 向上查找包含 conversation-segmentation/SKILL.md 的 skills 目录。
func FindRoot(start string) (string, bool) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", false
	}
	for {
		candidate := filepath.Join(dir, "skills")
		if fileExists(filepath.Join(candidate, "conversation-segmentation", "SKILL.md")) {
			return candidate, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
