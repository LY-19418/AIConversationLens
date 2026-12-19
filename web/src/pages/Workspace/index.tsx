import { useEffect } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import type { CategoryNode } from '../../api/types';
import { useCategories } from '../../hooks/useCategories';
import { useQuestionDetail } from '../../hooks/useQuestions';
import { useUiStore } from '../../store/ui';
import { CategoryTree } from '../../components/category/CategoryTree';
import { CategoryRail } from '../../components/category/CategoryRail';
import { ThreeColumn } from '../../components/layout/ThreeColumn';
import { OverviewBar } from '../../components/overview/OverviewBar';
import { QuestionList } from '../../components/question/QuestionList';
import { QuestionPreview } from '../../components/question/QuestionPreview';

function findPath(nodes: CategoryNode[], id: number, trail: CategoryNode[] = []): CategoryNode[] | null {
  for (const node of nodes) {
    const nextTrail = [...trail, node];
    if (node.id === id) return nextTrail;
    const found = findPath(node.children, id, nextTrail);
    if (found) return found;
  }
  return null;
}

export default function Workspace() {
  const { id } = useParams();
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const categoriesQuery = useCategories();
  const drawerOpen = useUiStore((state) => state.drawerOpen);
  const openDrawer = useUiStore((state) => state.openDrawer);
  const closeDrawer = useUiStore((state) => state.closeDrawer);

  const parsedCategory = Number(searchParams.get('category') ?? 0);
  const categoryId = Number.isFinite(parsedCategory) && parsedCategory > 0 ? parsedCategory : 0;

  const parsedQuestionId = id ? Number(id) : null;
  const questionId =
    parsedQuestionId !== null && Number.isFinite(parsedQuestionId) && parsedQuestionId > 0
      ? parsedQuestionId
      : null;

  const tree = categoriesQuery.data?.tree ?? [];
  const path = categoryId !== 0 ? findPath(tree, categoryId) : null;
  const selectedNode = path ? path[path.length - 1] : null;

  // 深链 /questions/:id 未带目录时，按详情的主目录补到 URL；
  // 已带 category（用户自己选的筛选）则以 URL 为准，不覆盖。
  const hasCategoryParam = searchParams.has('category');
  const detailQuery = useQuestionDetail(questionId);
  useEffect(() => {
    if (questionId === null || hasCategoryParam || categoryId !== 0) return;
    const detail = detailQuery.data;
    if (!detail) return;
    const primary = detail.categories.find((item) => item.is_primary) ?? detail.categories[0];
    if (!primary) return;
    navigate(`/questions/${questionId}?category=${primary.id}`, { replace: true });
  }, [questionId, hasCategoryParam, categoryId, detailQuery.data, navigate]);

  const handleSelectCategory = (nextId: number) => {
    closeDrawer();
    navigate(nextId === 0 ? '/' : `/?category=${nextId}`);
  };

  const categoryTree = (
    <CategoryTree
      data={categoriesQuery.data}
      loading={categoriesQuery.isPending}
      error={
        categoriesQuery.isError
          ? categoriesQuery.error instanceof Error
            ? categoriesQuery.error.message
            : '请稍后重试。'
          : null
      }
      onRetry={() => void categoriesQuery.refetch()}
      selectedId={categoryId}
      onSelect={handleSelectCategory}
    />
  );

  const backTo = categoryId !== 0 ? `/?category=${categoryId}` : '/';

  return (
    <div className="workspace">
      <OverviewBar />
      <ThreeColumn
        hasPreview={questionId !== null}
        category={categoryTree}
        rail={
          <CategoryRail
            selectedId={categoryId}
            drawerOpen={drawerOpen}
            onOpenDrawer={openDrawer}
            onSelect={handleSelectCategory}
          />
        }
        list={
          <QuestionList
            categoryId={categoryId}
            categoryName={selectedNode?.name ?? '全部问题'}
            categoryPath={path ?? []}
            categoryCount={selectedNode?.question_count_with_children}
            selectedId={questionId}
            onOpenCategories={openDrawer}
          />
        }
        preview={<QuestionPreview questionId={questionId} backTo={backTo} />}
      />
    </div>
  );
}
