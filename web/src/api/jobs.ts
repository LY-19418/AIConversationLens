import { USE_MOCK } from '../config';
import { apiRequest, toQueryString } from './client';
import type { JobDetail, JobListData, JobListQuery, JobRetryData } from './types';
import { mockFetchJob, mockFetchJobs, mockRetryJob } from '../mocks/api';

/** A-18 GET /jobs：status 可重复，游标为 base64(created_at_ms|id)。 */
export async function fetchJobs(query: JobListQuery, signal?: AbortSignal): Promise<JobListData> {
  if (USE_MOCK) return mockFetchJobs(query, signal);

  const search = new URLSearchParams();
  if (query.conversation_id !== undefined) search.set('conversation_id', String(query.conversation_id));
  for (const status of query.status ?? []) search.append('status', status);
  if (query.cursor) search.set('cursor', query.cursor);
  if (query.page_size !== undefined) search.set('page_size', String(query.page_size));
  const text = search.toString();
  return apiRequest<JobListData>(`/jobs${text ? `?${text}` : ''}`, { signal });
}

/** A-17 GET /jobs/{id}。 */
export async function fetchJob(id: number, signal?: AbortSignal): Promise<JobDetail> {
  if (USE_MOCK) return mockFetchJob(id, signal);
  return apiRequest<JobDetail>(`/jobs/${id}`, { signal });
}

/** A-19 POST /jobs/{id}/retry：queued/running 幂等返回当前任务；其余仅 failed/partial 可重试。 */
export async function retryJob(id: number, signal?: AbortSignal): Promise<JobRetryData> {
  if (USE_MOCK) return mockRetryJob(id, signal);
  return apiRequest<JobRetryData>(`/jobs/${id}/retry`, { method: 'POST', signal });
}

/** 仅用于需要拼接查询串的场景（保留给调用方）。 */
export function jobsQueryString(query: JobListQuery): string {
  return toQueryString({
    conversation_id: query.conversation_id,
    cursor: query.cursor,
    page_size: query.page_size,
  });
}
