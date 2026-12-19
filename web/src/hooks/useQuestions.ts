import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { fetchQuestions, fetchQuestionDetail } from '../api/questions';
import { PAGE_SIZE } from '../config';
import type { DisplayStatus, QuestionSort } from '../api/types';

export interface UseQuestionsParams {
  categoryId: number;
  keyword: string;
  sort: QuestionSort;
  status?: DisplayStatus;
  uncategorized?: boolean;
}

export function useQuestions({ categoryId, keyword, sort, status, uncategorized }: UseQuestionsParams) {
  return useInfiniteQuery({
    queryKey: ['questions', categoryId, keyword, sort, status ?? 'all', Boolean(uncategorized)],
    queryFn: ({ pageParam, signal }) =>
      fetchQuestions(
        {
          category_id: categoryId || undefined,
          include_children: true,
          uncategorized,
          q: keyword || undefined,
          display_status: status,
          sort,
          cursor: pageParam ?? undefined,
          page_size: PAGE_SIZE,
        },
        signal,
      ),
    initialPageParam: null as string | null,
    getNextPageParam: (lastPage) =>
      lastPage.page.has_more && lastPage.page.next_cursor ? lastPage.page.next_cursor : undefined,
  });
}

export function useQuestionDetail(id: number | null) {
  return useQuery({
    queryKey: ['question', id],
    queryFn: ({ signal }) => fetchQuestionDetail(id as number, signal),
    enabled: typeof id === 'number' && Number.isFinite(id) && id > 0,
  });
}
