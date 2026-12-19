import { useMemo, useRef, useState, type KeyboardEvent } from 'react';
import type { CategoryNode, CategoryTreeData } from '../../api/types';
import { useUiStore } from '../../store/ui';
import { ErrorState } from '../common/States';
import { ChevronIcon } from '../common/Icons';

interface FlatRow {
  key: string;
  kind: 'node' | 'divider';
  id: number;
  name: string;
  count: number;
  directCount: number;
  depth: number;
  ariaLevel: number;
  parentId: number;
  hasChildren: boolean;
  expanded: boolean;
  isSystem: boolean;
  siblingIndex: number;
  siblingCount: number;
}

function collectVisible(
  nodes: CategoryNode[],
  expandedIds: Set<number>,
  depth: number,
  parentId: number,
  ariaLevel: number,
  out: FlatRow[],
) {
  nodes.forEach((node, index) => {
    const hasChildren = node.children.length > 0;
    const expanded = hasChildren && expandedIds.has(node.id);
    out.push({
      key: `node-${node.id}`,
      kind: 'node',
      id: node.id,
      name: node.name,
      count: node.question_count_with_children,
      directCount: node.question_count,
      depth,
      ariaLevel,
      parentId,
      hasChildren,
      expanded,
      isSystem: node.is_system,
      siblingIndex: index + 1,
      siblingCount: nodes.length,
    });
    if (expanded) {
      collectVisible(node.children, expandedIds, depth + 1, node.id, ariaLevel + 1, out);
    }
  });
}

export interface CategoryTreeProps {
  data: CategoryTreeData | undefined;
  loading: boolean;
  error: string | null;
  onRetry: () => void;
  selectedId: number;
  onSelect: (id: number) => void;
}

export function CategoryTree({ data, loading, error, onRetry, selectedId, onSelect }: CategoryTreeProps) {
  const expandedCategoryIds = useUiStore((state) => state.expandedCategoryIds);
  const toggleCategoryExpanded = useUiStore((state) => state.toggleCategoryExpanded);
  const [focusedKey, setFocusedKey] = useState<string | null>(null);
  const rowRefs = useRef(new Map<string, HTMLDivElement>());

  const visibleRows = useMemo(() => {
    if (!data) return [] as FlatRow[];
    const expandedIds = new Set(expandedCategoryIds);
    const systemNode =
      data.tree.find((node) => node.id === data.uncategorized_id) ?? data.tree.find((node) => node.is_system);
    const businessNodes = data.tree.filter((node) => node !== systemNode);
    const totalCount =
      businessNodes.reduce((sum, node) => sum + node.question_count_with_children, 0) +
      (systemNode?.question_count_with_children ?? 0);

    const rows: FlatRow[] = [
      {
        key: 'node-0',
        kind: 'node',
        id: 0,
        name: '全部问题',
        count: totalCount,
        directCount: totalCount,
        depth: 0,
        ariaLevel: 1,
        parentId: -1,
        hasChildren: false,
        expanded: false,
        isSystem: false,
        siblingIndex: 1,
        siblingCount: 1,
      },
    ];
    collectVisible(businessNodes, expandedIds, 0, 0, 2, rows);
    if (systemNode) {
      rows.push({
        key: 'divider-uncategorized',
        kind: 'divider',
        id: -1,
        name: '',
        count: 0,
        directCount: 0,
        depth: 0,
        ariaLevel: 1,
        parentId: -1,
        hasChildren: false,
        expanded: false,
        isSystem: true,
        siblingIndex: 0,
        siblingCount: 0,
      });
      rows.push({
        key: `node-${systemNode.id}`,
        kind: 'node',
        id: systemNode.id,
        name: systemNode.name,
        count: systemNode.question_count_with_children,
        directCount: systemNode.question_count,
        depth: 0,
        ariaLevel: 2,
        parentId: 0,
        hasChildren: false,
        expanded: false,
        isSystem: true,
        siblingIndex: 1,
        siblingCount: 1,
      });
    }
    return rows;
  }, [data, expandedCategoryIds]);

  const nodeRows = visibleRows.filter((row) => row.kind === 'node');
  const selectedKey = `node-${selectedId}`;
  const activeKey = focusedKey && nodeRows.some((row) => row.key === focusedKey) ? focusedKey : selectedKey;

  const focusRow = (key: string) => {
    setFocusedKey(key);
    rowRefs.current.get(key)?.focus();
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const index = nodeRows.findIndex((row) => row.key === activeKey);
    const current = nodeRows[index] ?? nodeRows[0];
    if (!current) return;

    const moveTo = (nextIndex: number) => {
      const target = nodeRows[Math.max(0, Math.min(nodeRows.length - 1, nextIndex))];
      if (target) focusRow(target.key);
    };

    switch (event.key) {
      case 'ArrowDown':
        event.preventDefault();
        moveTo(index + 1);
        break;
      case 'ArrowUp':
        event.preventDefault();
        moveTo(index - 1);
        break;
      case 'Home':
        event.preventDefault();
        moveTo(0);
        break;
      case 'End':
        event.preventDefault();
        moveTo(nodeRows.length - 1);
        break;
      case 'ArrowRight': {
        event.preventDefault();
        if (current.hasChildren && !current.expanded) {
          toggleCategoryExpanded(current.id);
        } else if (current.hasChildren) {
          const child = nodeRows.find((row) => row.parentId === current.id);
          if (child) focusRow(child.key);
        }
        break;
      }
      case 'ArrowLeft': {
        event.preventDefault();
        if (current.hasChildren && current.expanded) {
          toggleCategoryExpanded(current.id);
        } else if (current.parentId >= 0) {
          const parentKey = `node-${current.parentId}`;
          if (nodeRows.some((row) => row.key === parentKey)) focusRow(parentKey);
        }
        break;
      }
      case 'Enter':
      case ' ':
        event.preventDefault();
        onSelect(current.id);
        break;
      default:
        break;
    }
  };

  return (
    <nav className="category-tree" aria-label="目录">
      <div className="category-tree-head">
        <span>目录</span>
        {data ? (
          <span className="category-total">
            {data.tree.filter((node) => node.id !== data.uncategorized_id && !node.is_system).length} 个目录
          </span>
        ) : null}
      </div>

      {loading ? (
        <div className="category-skeleton" aria-hidden="true">
          {[0, 0, 16, 32, 16, 0, 0, 16].map((indent, index) => (
            <div className="category-skeleton-row" key={index} style={{ paddingLeft: 8 + indent }}>
              <span className="skeleton" style={{ width: `${72 - indent}%`, height: 12 }} />
            </div>
          ))}
        </div>
      ) : error ? (
        <div className="category-error">
          <ErrorState title="目录加载失败。" message={error} onRetry={onRetry} />
        </div>
      ) : (
        <div role="tree" aria-label="目录" className="category-tree-body" onKeyDown={handleKeyDown}>
          {visibleRows.map((row) => {
            if (row.kind === 'divider') {
              return <div className="tree-divider" role="presentation" key={row.key} />;
            }
            const selected = row.id === selectedId;
            return (
              <div
                key={row.key}
                ref={(element) => {
                  if (element) rowRefs.current.set(row.key, element);
                  else rowRefs.current.delete(row.key);
                }}
                role="treeitem"
                aria-level={row.ariaLevel}
                aria-selected={selected}
                aria-expanded={row.hasChildren ? row.expanded : undefined}
                aria-setsize={row.siblingCount}
                aria-posinset={row.siblingIndex}
                tabIndex={row.key === activeKey ? 0 : -1}
                className={`tree-row${selected ? ' is-selected' : ''}${row.isSystem ? ' is-system' : ''}`}
                style={{ paddingLeft: 8 + row.depth * 16 }}
                onClick={() => onSelect(row.id)}
                onFocus={() => setFocusedKey(row.key)}
                title={row.name}
              >
                {row.hasChildren ? (
                  <button
                    type="button"
                    className={`tree-chevron${row.expanded ? ' is-expanded' : ''}`}
                    aria-label={row.expanded ? `折叠 ${row.name}` : `展开 ${row.name}`}
                    tabIndex={-1}
                    onClick={(event) => {
                      event.stopPropagation();
                      toggleCategoryExpanded(row.id);
                    }}
                  >
                    <ChevronIcon size={16} />
                  </button>
                ) : (
                  <span className="tree-chevron-spacer" aria-hidden="true" />
                )}
                <span className="tree-label">{row.name}</span>
                <span
                  className="tree-count"
                  title={`含子目录 ${row.count} 个 / 当前目录 ${row.directCount} 个`}
                >
                  {row.count.toLocaleString('zh-CN')}
                </span>
              </div>
            );
          })}
        </div>
      )}
    </nav>
  );
}
