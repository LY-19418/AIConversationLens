import { useEffect, useMemo, useRef, useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import type { DisplayStatus, QuestionListItem, QuestionSort } from '../../api/types';
import { ApiError } from '../../api/client';
import { useQuestions } from '../../hooks/useQuestions';
import { useDebouncedValue } from '../../hooks/useDebouncedValue';
import { formatRelativeTime, joinPlatforms, truncateCodepoints } from '../../lib/format';
import { EmptyState, ErrorState, Skeleton } from '../common/States';
import { CloseIcon, FolderIcon, SearchIcon } from '../common/Icons';
import { StatusBadge } from './StatusBadge';

const STATUS_OPTIONS: { value: DisplayStatus | 'all'; label: string }[] = [
  { value: 'all', label: '全部状态' },
  { value: 'processing', label: '处理中' },
  { value: 'needs_retry', label: '待重试' },
  { value: 'incomplete', label: '回答不完整' },
];

function QuestionRow({
  item,
  selected,
  categoryId,
  showCategory,
}: {
  item: QuestionListItem;
  selected: boolean;
  categoryId: number;
  showCategory: boolean;
}) {
  const summary =
    item.summary && item.summary.trim() && item.summary !== item.title ? item.summary : null;
  const showSummary = Boolean(summary) && item.display_status !== 'processing';
  const metaParts = [
    joinPlatforms(item.source_platforms),
    formatRelativeTime(item.last_discussed_at),
    `讨论 ${item.occurrence_count} 次`,
  ];
  if (showCategory && item.primary_category) metaParts.push(item.primary_category.name);

  return (
    <Link
      className={`question-row${selected ? ' is-selected' : ''}${
        item.display_status === 'processing' ? ' is-processing' : ''
      }`}
      to={`/questions/${item.id}${categoryId !== 0 ? `?category=${categoryId}` : ''}`}
      aria-current={selected ? 'true' : undefined}
    >
      <span className="question-row-top">
        <span className="question-row-title" title={item.title}>
          {item.title}
        </span>
        <StatusBadge status={item.display_status} />
      </span>
      {showSummary && summary ? (
        <span className="question-row-summary" title={summary}>
          {truncateCodepoints(summary, 60)}
        </span>
      ) : null}
      <span className="question-row-meta">
        {metaParts.map((part, index) => (
          <span className="meta-part" key={`${part}-${index}`}>
            {index > 0 ? <span className="dot" aria-hidden="true">·</span> : null}
            {part}
          </span>
        ))}
      </span>
    </Link>
  );
}

function ListSkeleton() {
  return (
    <div className="list-skeleton" aria-hidden="true">
      {Array.from({ length: 6 }, (_, index) => (
        <div className="list-skeleton-row" key={index}>
          <Skeleton width={`${72 - (index % 3) * 8}%`} height={14} />
          <Skeleton width={`${88 - (index % 2) * 10}%`} height={12} />
          <Skeleton width="46%" height={11} />
        </div>
      ))}
    </div>
  );
}

export interface QuestionListProps {
  categoryId: number;
  categoryName: string;
  categoryPath: { id: number; name: string }[];
  categoryCount?: number;
  selectedId: number | null;
  onOpenCategories: () => void;
}

export function QuestionList({
  categoryId,
  categoryName,
  categoryPath,
  categoryCount,
  selectedId,
  onOpenCategories,
}: QuestionListProps) {
  const navigate = useNavigate();
  const [keyword, setKeyword] = useState('');
  const [status, setStatus] = useState<DisplayStatus | 'all'>('all');
  const [sort, setSort] = useState<QuestionSort>('last_discussed_at');
  const debouncedKeyword = useDebouncedValue(keyword.trim(), 300);
  const query = useQuestions({
    categoryId,
    keyword: debouncedKeyword,
    sort,
    status: status === 'all' ? undefined : status,
  });
  const bodyRef = useRef<HTMLDivElement | null>(null);
  const sentinelRef = useRef<HTMLDivElement | null>(null);
  const searchRef = useRef<HTMLInputElement | null>(null);

  const resetFilters = () => {
    setKeyword('');
    setStatus('all');
    setSort('last_discussed_at');
    if (categoryId !== 0) navigate('/');
  };

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== '/' || event.metaKey || event.ctrlKey || event.altKey) return;
      const target = event.target as HTMLElement | null;
      if (
        target &&
        (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)
      ) {
        return;
      }
      event.preventDefault();
      searchRef.current?.focus();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  useEffect(() => {
    setKeyword('');
  }, [categoryId]);

  useEffect(() => {
    if (bodyRef.current) bodyRef.current.scrollTop = 0;
  }, [categoryId, debouncedKeyword, status, sort]);

  const items = useMemo(() => {
    const seen = new Set<number>();
    const merged: QuestionListItem[] = [];
    for (const page of query.data?.pages ?? []) {
      for (const item of page.items) {
        if (seen.has(item.id)) continue;
        seen.add(item.id);
        merged.push(item);
      }
    }
    return merged;
  }, [query.data]);

  // 顶栏数量以 A-08 的 data.summary 为准，不按已加载 items 推算。
  const summary = query.data?.pages[0]?.summary;
  const total = summary?.total ?? query.data?.pages[0]?.page.total;
  const statusCount = summary
    ? [
        summary.processing > 0 ? `处理中 ${summary.processing}` : null,
        summary.needs_retry > 0 ? `待重试 ${summary.needs_retry}` : null,
        summary.incomplete > 0 ? `回答不完整 ${summary.incomplete}` : null,
      ]
        .filter(Boolean)
        .join(' · ')
    : '';

  useEffect(() => {
    const sentinel = sentinelRef.current;
    if (!sentinel || !query.hasNextPage || query.isError) return;

    const observer = new IntersectionObserver(
      (entries) => {
        if (entries[0]?.isIntersecting && !query.isFetchingNextPage && !query.isFetching) {
          void query.fetchNextPage();
        }
      },
      { root: bodyRef.current, rootMargin: '200px 0px' },
    );
    observer.observe(sentinel);
    return () => observer.disconnect();
  }, [query.hasNextPage, query.isFetchingNextPage, query.isFetching, query.isError, query.fetchNextPage]);

  // 深链进入时把选中项滚到中栏可视区。
  useEffect(() => {
    if (selectedId === null) return;
    const body = bodyRef.current;
    if (!body) return;
    const row = body.querySelector<HTMLElement>(`.question-row[aria-current="true"]`);
    if (row) row.scrollIntoView({ block: 'nearest' });
  }, [selectedId, items.length]);

  const filtersActive = Boolean(debouncedKeyword) || status !== 'all';
  const countValue = filtersActive ? total : total ?? categoryCount;
  const countLabel =
    query.isPending || (query.isError && countValue === undefined)
      ? '—'
      : `${countValue ?? 0} 个`;
  const breadcrumb = categoryPath.length > 0 ? categoryPath.map((item) => item.name).join(' / ') : '全部问题';
  const showCategory = categoryId === 0 && !debouncedKeyword;

  const error = query.error;
  const errorCode = error instanceof ApiError ? error.code : null;
  const cursorInvalid = errorCode === 10005;
  const moreFailed = Boolean(error) && items.length > 0;

  return (
    <div className="question-list-pane" data-total={total ?? ''} data-status-counts={statusCount}>
      <header className="list-header">
        <div className="list-head-top">
          <button
            type="button"
            className="category-trigger"
            onClick={onOpenCategories}
            aria-label="打开目录"
          >
            <FolderIcon size={15} />
            目录
          </button>
          <p className="list-breadcrumb" title={breadcrumb}>
            {breadcrumb}
          </p>
          <span className="list-count" title={statusCount ? `状态分布：${statusCount}` : undefined}>
            {countLabel}
          </span>
        </div>
        <h1 className="list-title" title={categoryName}>
          {categoryName}
        </h1>
        <div className="list-tools">
          <div className="search-field">
            <SearchIcon size={16} />
            <input
              ref={searchRef}
              type="search"
              value={keyword}
              placeholder="搜索标题或关键词"
              aria-label="搜索标题或关键词"
              onChange={(event) => setKeyword(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === 'Escape') setKeyword('');
              }}
            />
            {keyword ? (
              <button
                type="button"
                className="search-clear"
                aria-label="清空搜索"
                onClick={() => setKeyword('')}
              >
                <CloseIcon size={14} />
              </button>
            ) : null}
          </div>
          <label className="sort-field">
            <span className="sr-only">按状态筛选</span>
            <select
              value={status}
              aria-label="按状态筛选"
              onChange={(event) => setStatus(event.target.value as DisplayStatus | 'all')}
            >
              {STATUS_OPTIONS.map((option) => (
                <option value={option.value} key={option.value}>
                  {option.label}
                </option>
              ))}
            </select>
          </label>
          <label className="sort-field">
            <span className="sr-only">排序方式</span>
            <select
              value={sort}
              aria-label="排序方式"
              onChange={(event) => setSort(event.target.value as QuestionSort)}
            >
              <option value="last_discussed_at">最近讨论</option>
              <option value="created_at">创建时间</option>
            </select>
          </label>
        </div>
      </header>

      <div className="question-list-body" ref={bodyRef}>
        {query.isPending ? <ListSkeleton /> : null}

        {query.isError && items.length === 0 ? (
          cursorInvalid ? (
            <ErrorState
              title="筛选条件已失效。"
              message="分页游标或筛选参数已过期，重置后可以继续浏览。"
              onRetry={resetFilters}
              retryLabel="重置筛选"
            />
          ) : (
            <ErrorState
              title="列表加载失败。"
              message={query.error instanceof Error ? query.error.message : undefined}
              onRetry={() => void query.refetch()}
            />
          )
        ) : null}

        {!query.isPending && !query.isError && items.length === 0 ? (
          debouncedKeyword || status !== 'all' ? (
            <EmptyState
              icon={<SearchIcon size={36} />}
              title="没有符合筛选条件的问题。"
              description="换个关键词或状态，也可以清空筛选。"
              action={
                <button type="button" className="btn btn-secondary" onClick={resetFilters}>
                  清空筛选
                </button>
              }
            />
          ) : categoryId !== 0 ? (
            <EmptyState
              title="这个目录下还没有问题。"
              description="可以查看全部问题，或换一个目录。"
              action={
                <Link className="btn btn-secondary" to="/">
                  查看全部问题
                </Link>
              }
            />
          ) : (
            <EmptyState
              title="还没有问题。"
              description="采集由浏览器扩展完成。打开 DeepSeek 对话，点工具栏的 Lens 图标采集后，问题会出现在这里。"
            />
          )
        ) : null}

        {items.length > 0 ? (
          <>
            <ul className="question-list" role="list">
              {items.map((item) => (
                <li key={item.id}>
                  <QuestionRow
                    item={item}
                    selected={item.id === selectedId}
                    categoryId={categoryId}
                    showCategory={showCategory}
                  />
                </li>
              ))}
            </ul>

            <div className="list-footer" ref={sentinelRef}>
              {query.isFetchingNextPage ? <span className="list-loading">加载中…</span> : null}
              {moreFailed ? (
                <button
                  type="button"
                  className="btn btn-ghost btn-sm"
                  onClick={() =>
                    cursorInvalid ? resetFilters() : void query.fetchNextPage()
                  }
                >
                  {cursorInvalid ? '筛选条件已失效，点击重置' : '加载失败，点击重试'}
                </button>
              ) : null}
              {!query.hasNextPage && !query.isFetchingNextPage && !moreFailed ? (
                <span className="list-end">已经到底了</span>
              ) : null}
            </div>
          </>
        ) : null}
      </div>
    </div>
  );
}
