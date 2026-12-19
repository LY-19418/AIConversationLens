import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { fetchJob, fetchJobs } from '../api/jobs';
import type { JobStatus } from '../api/types';

export const JOBS_PAGE_SIZE = 20;

export interface UseJobsParams {
  conversationId?: number;
  statuses: JobStatus[];
  enabled?: boolean;
}

/** A-18 任务列表：游标分页；存在 queued/running 任务时每 4 秒刷新。 */
export function useJobs({ conversationId, statuses, enabled = true }: UseJobsParams) {
  return useInfiniteQuery({
    queryKey: ['jobs', conversationId ?? 'all', statuses.join(',') || 'all'],
    queryFn: ({ pageParam, signal }) =>
      fetchJobs(
        {
          conversation_id: conversationId,
          status: statuses.length > 0 ? statuses : undefined,
          cursor: pageParam ?? undefined,
          page_size: JOBS_PAGE_SIZE,
        },
        signal,
      ),
    initialPageParam: null as string | null,
    getNextPageParam: (lastPage) =>
      lastPage.page.has_more && lastPage.page.next_cursor ? lastPage.page.next_cursor : undefined,
    enabled,
    refetchInterval: (query) => {
      const pages = query.state.data?.pages ?? [];
      const active = pages.some((page) =>
        page.items.some((job) => job.status === 'queued' || job.status === 'running'),
      );
      return active ? 4000 : false;
    },
  });
}

/** A-17 任务详情：处理中时每 3 秒刷新。 */
export function useJob(id: number | null) {
  return useQuery({
    queryKey: ['job', id],
    queryFn: ({ signal }) => fetchJob(id as number, signal),
    enabled: typeof id === 'number' && Number.isFinite(id) && id > 0,
    refetchInterval: (query) => {
      const job = query.state.data;
      return job && (job.status === 'queued' || job.status === 'running') ? 3000 : false;
    },
  });
}
