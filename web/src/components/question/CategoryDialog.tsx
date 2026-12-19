import { useMemo, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { ApiError } from '../../api/client';
import { describeApiError } from '../../api/errors';
import type { CategoryNode, QuestionDetail } from '../../api/types';
import { useCategories } from '../../hooks/useCategories';
import { usePatchQuestion } from '../../hooks/useQuestionActions';
import { useUiStore } from '../../store/ui';
import { Modal } from '../common/Modal';
import { CloseIcon, SearchIcon } from '../common/Icons';
import { ErrorState, Skeleton } from '../common/States';

interface FlatCategory {
  id: number;
  name: string;
  path: string;
  level: number;
  isSystem: boolean;
}

function flattenTree(nodes: CategoryNode[], skipId: number, trail: string[] = []): FlatCategory[] {
  const result: FlatCategory[] = [];
  for (const node of nodes) {
    if (node.id === skipId) continue;
    const names = [...trail, node.name];
    result.push({
      id: node.id,
      name: node.name,
      path: names.join(' / '),
      level: node.level,
      isSystem: node.is_system,
    });
    result.push(...flattenTree(node.children, skipId, names));
  }
  return result;
}

/** FL-07 修改分类：最多 2 个，第 1 个为主目录；清空保存发送 category_ids=[]，归入未分类。 */
export function CategoryDialog({
  detail,
  onClose,
}: {
  detail: QuestionDetail;
  onClose: () => void;
}) {
  const queryClient = useQueryClient();
  const categoriesQuery = useCategories();
  const mutation = usePatchQuestion();
  const showToast = useUiStore((state) => state.showToast);
  const uncategorizedId = categoriesQuery.data?.uncategorized_id ?? 9;
  const [initialIds] = useState<number[]>(() =>
    detail.categories
      .map((item) => item.id)
      .filter((id) => id !== (categoriesQuery.data?.uncategorized_id ?? 9))
      .slice(0, 2),
  );
  const [selected, setSelected] = useState<number[]>(initialIds);
  const [keyword, setKeyword] = useState('');
  const [saveError, setSaveError] = useState<{ code: number | null; message: string } | null>(null);
  const searchRef = useRef<HTMLInputElement | null>(null);
  const pending = mutation.isPending;

  const rows = useMemo(
    () => flattenTree(categoriesQuery.data?.tree ?? [], uncategorizedId),
    [categoriesQuery.data, uncategorizedId],
  );
  const rowById = useMemo(() => new Map(rows.map((row) => [row.id, row])), [rows]);
  const fallbackName = (id: number) =>
    detail.categories.find((item) => item.id === id)?.name ?? `目录 ${id}`;
  const filteredRows = useMemo(() => {
    const needle = keyword.trim().toLowerCase();
    if (!needle) return rows;
    return rows.filter(
      (row) => row.name.toLowerCase().includes(needle) || row.path.toLowerCase().includes(needle),
    );
  }, [rows, keyword]);

  const changed =
    selected.length !== initialIds.length || selected.some((id, index) => id !== initialIds[index]);

  const toggle = (id: number) => {
    if (pending) return;
    setSaveError(null);
    setSelected((current) => {
      if (current.includes(id)) return current.filter((item) => item !== id);
      if (current.length >= 2) return current;
      return [...current, id];
    });
  };

  const requestClose = () => {
    if (pending) return;
    if (changed && !window.confirm('放弃修改？')) return;
    onClose();
  };

  const handleSave = () => {
    if (pending) return;
    setSaveError(null);
    mutation.mutate(
      {
        id: detail.id,
        payload: { category_ids: selected, expected_updated_at: detail.updated_at },
      },
      {
        onSuccess: (data) => {
          queryClient.setQueryData<QuestionDetail>(['question', detail.id], (previous) =>
            previous
              ? {
                  ...previous,
                  title: data.title,
                  title_source: data.title_source,
                  categories: data.categories,
                  updated_at: data.updated_at,
                }
              : previous,
          );
          showToast('分类已更新');
          onClose();
        },
        onError: (error) => {
          setSaveError({
            code: error instanceof ApiError ? error.code : null,
            message: describeApiError(error, 'patch'),
          });
        },
      },
    );
  };

  const refreshAfterConflict = () => {
    void queryClient.invalidateQueries({ queryKey: ['question', detail.id] });
    void queryClient.invalidateQueries({ queryKey: ['questions'] });
    onClose();
  };

  return (
    <Modal
      title="修改分类"
      subtitle="最多选择 2 个目录，第 1 个作为主目录。"
      size="md"
      onClose={pending ? undefined : requestClose}
      initialFocusRef={searchRef}
      className="category-dialog"
      footer={
        <>
          <button
            type="button"
            className="btn btn-ghost btn-sm"
            onClick={() => {
              setSaveError(null);
              setSelected([]);
            }}
            disabled={pending || selected.length === 0}
          >
            清空，归入未分类
          </button>
          <span className="modal-foot-spacer" />
          <button type="button" className="btn btn-secondary" onClick={requestClose} disabled={pending}>
            取消
          </button>
          <button
            type="button"
            className="btn btn-primary"
            onClick={handleSave}
            disabled={pending}
            data-testid="category-save-btn"
          >
            {pending ? <span className="spinner" aria-hidden="true" /> : null}
            {pending ? '保存中…' : '保存'}
          </button>
        </>
      }
    >
      {saveError ? (
        <div className="dialog-error" role="alert">
          <span>{saveError.message}</span>
          {saveError.code === 30002 ? (
            <button type="button" className="btn btn-secondary btn-sm" onClick={refreshAfterConflict}>
              刷新
            </button>
          ) : null}
        </div>
      ) : null}

      <div className="cat-picked" aria-label="已选目录">
        {selected.length === 0 ? (
          <span className="muted cat-picked-empty">尚未选择目录，保存后归入“未分类”。</span>
        ) : (
          selected.map((id, index) => (
            <span className="cat-chip" key={id}>
              <span className="cat-chip-order">{index + 1}</span>
              <span className="cat-chip-name">{rowById.get(id)?.name ?? fallbackName(id)}</span>
              {index === 0 ? <span className="cat-primary">主目录</span> : null}
              <button
                type="button"
                className="cat-chip-remove"
                aria-label={`移除 ${rowById.get(id)?.name ?? fallbackName(id)}`}
                onClick={() => toggle(id)}
                disabled={pending}
              >
                <CloseIcon size={12} />
              </button>
            </span>
          ))
        )}
      </div>

      <div className="search-field cat-search">
        <SearchIcon size={16} />
        <input
          ref={searchRef}
          type="text"
          value={keyword}
          placeholder="搜索目录"
          aria-label="搜索目录"
          onChange={(event) => setKeyword(event.target.value)}
        />
        {keyword ? (
          <button
            type="button"
            className="search-clear"
            aria-label="清空目录搜索"
            onClick={() => setKeyword('')}
          >
            <CloseIcon size={14} />
          </button>
        ) : null}
      </div>

      <div className="cat-pick-list" role="listbox" aria-multiselectable="true" aria-label="目录">
        {categoriesQuery.isPending ? (
          <div className="cat-pick-skeleton" aria-hidden="true">
            {Array.from({ length: 5 }, (_, index) => (
              <div className="cat-pick-skeleton-row" key={index}>
                <Skeleton width="16px" height={16} />
                <Skeleton width={`${48 + (index % 3) * 12}%`} height={12} />
              </div>
            ))}
          </div>
        ) : null}
        {categoriesQuery.isError ? (
          <ErrorState
            title="目录加载失败。"
            message={categoriesQuery.error instanceof Error ? categoriesQuery.error.message : undefined}
            onRetry={() => void categoriesQuery.refetch()}
          />
        ) : null}
        {!categoriesQuery.isPending && !categoriesQuery.isError && filteredRows.length === 0 ? (
          <p className="cat-pick-empty">没有匹配的目录。</p>
        ) : null}
        {filteredRows.map((row) => {
          const checked = selected.includes(row.id);
          const disabled = pending || (!checked && selected.length >= 2);
          return (
            <button
              type="button"
              key={row.id}
              role="option"
              aria-selected={checked}
              className={`cat-pick-row${checked ? ' is-checked' : ''}`}
              style={{ paddingLeft: 12 + Math.max(0, row.level - 1) * 18 }}
              disabled={disabled}
              title={!checked && selected.length >= 2 ? '一个问题最多 2 个目录' : undefined}
              onClick={() => toggle(row.id)}
              data-category-id={row.id}
            >
              <span className="cat-check" aria-hidden="true">
                {checked ? '✓' : ''}
              </span>
              <span className="cat-pick-name">{row.name}</span>
              {checked && selected.indexOf(row.id) === 0 ? (
                <span className="cat-primary">主目录</span>
              ) : checked ? (
                <span className="cat-chip-order">{selected.indexOf(row.id) + 1}</span>
              ) : null}
            </button>
          );
        })}
      </div>
      <p className="form-hint cat-dialog-hint">
        取消已选目录后重选，可以调整主目录顺序；保存后列表、预览与目录计数会同步刷新。
      </p>
    </Modal>
  );
}
