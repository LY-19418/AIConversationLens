import { useEffect, useRef } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { fetchOverview } from '../api/overview';

/**
 * A-20 概览：只读。只有处理中或同步中 > 0 时每 5 秒轮询（03 A-20 / BR-10.3）。
 * 处理中从 >0 回到 0 时刷新问题列表、详情、目录与任务，对应 FL-09 的“完成后刷新”。
 */
export function useOverview() {
  const queryClient = useQueryClient();
  const query = useQuery({
    queryKey: ['overview'],
    queryFn: ({ signal }) => fetchOverview(signal),
    refetchInterval: (current) => {
      const data = current.state.data;
      if (!data) return false;
      return data.processing_count > 0 || data.sync_syncing_count > 0 ? 5000 : false;
    },
  });

  const previousProcessing = useRef<number | null>(null);
  const processing = query.data?.processing_count;

  useEffect(() => {
    if (processing === undefined) return;
    const previous = previousProcessing.current;
    previousProcessing.current = processing;
    if (previous !== null && previous > 0 && processing === 0) {
      void queryClient.invalidateQueries({ queryKey: ['questions'] });
      void queryClient.invalidateQueries({ queryKey: ['question'] });
      void queryClient.invalidateQueries({ queryKey: ['categories'] });
      void queryClient.invalidateQueries({ queryKey: ['jobs'] });
      void queryClient.invalidateQueries({ queryKey: ['job'] });
    }
  }, [processing, queryClient]);

  return query;
}
