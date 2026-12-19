// Package category 实现 A-13 目录树的只读用例。
package category

import (
	"context"
	"sort"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	catrepo "github.com/ai-conversation-lens/backend/internal/repository/category"
)

// MaxLevel 是目录层级上限（docs/03 2.4.7）。
const MaxLevel = 3

// Service 是目录只读服务。
type Service struct {
	db   *gorm.DB
	cats *catrepo.Repo
}

// NewService 用数据库句柄构造服务。
func NewService(db *gorm.DB) *Service {
	return &Service{db: db, cats: catrepo.New(db)}
}

// node 是建树用的中间结构。
type node struct {
	cat      model.Category
	children []*node
	links    map[uint64]struct{}
}

// Tree 返回 A-13 的完整目录树；未分类固定在最后一位。
func (s *Service) Tree(ctx context.Context, userID uint64, withImpact bool) (*dto.CategoryTreeData, error) {
	tree, err := s.loadTree(ctx, userID)
	if err != nil {
		return nil, err
	}

	data := &dto.CategoryTreeData{Tree: []dto.CategoryNode{}, UncategorizedID: 0}
	for _, n := range tree.roots {
		built, _ := s.build(n, withImpact)
		if n.cat.IsSystem && data.UncategorizedID == 0 {
			data.UncategorizedID = n.cat.ID
		}
		data.Tree = append(data.Tree, built)
	}
	return data, nil
}

// treeData 是一次加载后的节点索引。
type treeData struct {
	roots []*node
	nodes map[uint64]*node
}

// loadTree 读目录与关联并建树（写接口复用同一套排序与计数口径）。
func (s *Service) loadTree(ctx context.Context, userID uint64) (*treeData, error) {
	rows, err := s.cats.ListByUser(ctx, userID)
	if err != nil {
		return nil, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	links, err := s.cats.Links(ctx, userID)
	if err != nil {
		return nil, apperr.New(apperr.CodeDatabase).WithCause(err)
	}

	nodes := make(map[uint64]*node, len(rows))
	order := make([]uint64, 0, len(rows))
	for _, c := range rows {
		nodes[c.ID] = &node{cat: c, links: map[uint64]struct{}{}}
		order = append(order, c.ID)
	}
	// 关联表是计数唯一来源，避免依赖可能漂移的 question_count 冗余列。
	for _, link := range links {
		if n, ok := nodes[link.CategoryID]; ok {
			n.links[link.QuestionID] = struct{}{}
		}
	}

	roots := make([]*node, 0, 8)
	for _, id := range order {
		n := nodes[id]
		parent, ok := nodes[n.cat.ParentID]
		// parent_id=0 或父节点缺失（孤儿）都按根处理，避免数据未展示。
		if n.cat.ParentID == 0 || !ok {
			roots = append(roots, n)
			continue
		}
		parent.children = append(parent.children, n)
	}

	sortNodes(roots)
	for _, n := range roots {
		sortNodes(n.children)
	}
	return &treeData{roots: roots, nodes: nodes}, nil
}

// Node 返回单个目录（含子树）的 A-13 形态，供 A-14/A-15 回显。
func (s *Service) Node(ctx context.Context, userID, id uint64) (*dto.CategoryNode, error) {
	tree, err := s.loadTree(ctx, userID)
	if err != nil {
		return nil, err
	}
	n, ok := tree.nodes[id]
	if !ok {
		return nil, apperr.New(apperr.CodeNotFound).WithMessage("目录不存在")
	}
	built, _ := s.build(n, false)
	return &built, nil
}

// build 递归构造节点，返回节点与子目录数（不含自身）。
// question_count 为直接关联数；question_count_with_children 为整棵子树去重问题数。
func (s *Service) build(n *node, withImpact bool) (dto.CategoryNode, int64) {
	questions := make(map[uint64]struct{}, len(n.links))
	for id := range n.links {
		questions[id] = struct{}{}
	}

	children := make([]dto.CategoryNode, 0, len(n.children))
	descendants := int64(0)
	for _, child := range n.children {
		built, sub := s.build(child, withImpact)
		children = append(children, built)
		descendants += sub + 1
		collectQuestions(child, questions)
	}

	out := dto.CategoryNode{
		ID:                        n.cat.ID,
		Name:                      n.cat.Name,
		ParentID:                  n.cat.ParentID,
		Level:                     n.cat.Level,
		Path:                      n.cat.Path,
		SortOrder:                 n.cat.SortOrder,
		IsSystem:                  n.cat.IsSystem,
		Source:                    n.cat.Source,
		QuestionCount:             int64(len(n.links)),
		QuestionCountWithChildren: int64(len(questions)),
		Children:                  children,
	}
	if withImpact {
		out.DeleteImpact = &dto.CategoryDeleteImpact{
			SubtreeCount:          descendants,
			AffectedQuestionCount: int64(len(questions)),
		}
	}
	return out, descendants
}

// collectQuestions 把子树内全部问题 id 并入 out。
func collectQuestions(n *node, out map[uint64]struct{}) {
	for id := range n.links {
		out[id] = struct{}{}
	}
	for _, child := range n.children {
		collectQuestions(child, out)
	}
}

// sortNodes 按 sort_order、id 升序；系统目录（未分类）固定最后。
func sortNodes(nodes []*node) {
	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].cat.IsSystem != nodes[j].cat.IsSystem {
			return !nodes[i].cat.IsSystem
		}
		if nodes[i].cat.SortOrder != nodes[j].cat.SortOrder {
			return nodes[i].cat.SortOrder < nodes[j].cat.SortOrder
		}
		return nodes[i].cat.ID < nodes[j].cat.ID
	})
}
