import type { CategoryNode } from '../api/types';

export const UNCATEGORIZED_ID = 9;

export interface CategoryDef {
  id: number;
  name: string;
  parentId: number;
  level: number;
  sortOrder: number;
  isSystem?: boolean;
}

/** 与 backend/migrations/0003_seed_categories.up.sql 的 8 个业务顶层一致，另加「未分类」。 */
export const CATEGORY_DEFS: CategoryDef[] = [
  { id: 1, name: '编程开发', parentId: 0, level: 1, sortOrder: 0 },
  { id: 2, name: '数据库', parentId: 0, level: 1, sortOrder: 1 },
  { id: 3, name: 'AI 与模型', parentId: 0, level: 1, sortOrder: 2 },
  { id: 4, name: '工具与环境', parentId: 0, level: 1, sortOrder: 3 },
  { id: 5, name: '学习与文档', parentId: 0, level: 1, sortOrder: 4 },
  { id: 6, name: '工作与项目', parentId: 0, level: 1, sortOrder: 5 },
  { id: 7, name: '生活与其他', parentId: 0, level: 1, sortOrder: 6 },
  { id: 8, name: '阅读与写作', parentId: 0, level: 1, sortOrder: 7 },
  { id: 10, name: 'Go 开发', parentId: 1, level: 2, sortOrder: 0 },
  { id: 11, name: 'Gin', parentId: 10, level: 3, sortOrder: 0 },
  { id: 12, name: 'GORM', parentId: 10, level: 3, sortOrder: 1 },
  { id: 13, name: '前端开发', parentId: 1, level: 2, sortOrder: 1 },
  { id: 14, name: 'React', parentId: 13, level: 3, sortOrder: 0 },
  { id: 15, name: 'TypeScript', parentId: 13, level: 3, sortOrder: 1 },
  { id: 20, name: 'MySQL', parentId: 2, level: 2, sortOrder: 0 },
  { id: 21, name: 'Redis', parentId: 2, level: 2, sortOrder: 1 },
  { id: 30, name: 'Prompt 工程', parentId: 3, level: 2, sortOrder: 0 },
  { id: 31, name: '模型服务', parentId: 3, level: 2, sortOrder: 1 },
  { id: 40, name: 'Docker', parentId: 4, level: 2, sortOrder: 0 },
  { id: 41, name: 'Git', parentId: 4, level: 2, sortOrder: 1 },
  {
    id: UNCATEGORIZED_ID,
    name: '未分类',
    parentId: 0,
    level: 1,
    sortOrder: 2147483647,
    isSystem: true,
  },
];

const DEF_BY_ID = new Map(CATEGORY_DEFS.map((def) => [def.id, def]));

export function getCategoryDef(id: number): CategoryDef | undefined {
  return DEF_BY_ID.get(id);
}

/** /1/10/11/ 形式的路径，与 03 契约一致。 */
export function categoryPath(id: number): string {
  const parts: number[] = [];
  let current = DEF_BY_ID.get(id);
  let guard = 0;
  while (current && guard < 10) {
    parts.unshift(current.id);
    current = current.parentId ? DEF_BY_ID.get(current.parentId) : undefined;
    guard += 1;
  }
  return `/${parts.join('/')}/`;
}

export function categorySubtreeIds(id: number): number[] {
  const result = [id];
  for (const def of CATEGORY_DEFS) {
    if (def.parentId === id) result.push(...categorySubtreeIds(def.id));
  }
  return result;
}

export function buildMockCategoryTree(countDirect: Map<number, number>, countWithChildren: Map<number, number>): CategoryNode[] {
  const byParent = new Map<number, CategoryDef[]>();
  for (const def of CATEGORY_DEFS) {
    const list = byParent.get(def.parentId) ?? [];
    list.push(def);
    byParent.set(def.parentId, list);
  }

  const build = (parentId: number): CategoryNode[] => {
    const defs = (byParent.get(parentId) ?? []).slice().sort((a, b) => a.sortOrder - b.sortOrder);
    return defs.map((def) => ({
      id: def.id,
      name: def.name,
      parent_id: def.parentId,
      level: def.level,
      path: categoryPath(def.id),
      sort_order: def.sortOrder,
      is_system: Boolean(def.isSystem),
      source: 'seed',
      question_count: countDirect.get(def.id) ?? 0,
      question_count_with_children: countWithChildren.get(def.id) ?? 0,
      children: build(def.id),
    }));
  };

  return build(0);
}
