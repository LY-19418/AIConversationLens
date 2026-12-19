import { USE_MOCK } from '../config';
import { apiRequest } from './client';
import type { OverviewData } from './types';
import { mockFetchOverview } from '../mocks/api';

/** A-20 GET /overview：只读，计数全部由后端按口径返回，前端不自行推算。 */
export async function fetchOverview(signal?: AbortSignal): Promise<OverviewData> {
  if (USE_MOCK) return mockFetchOverview(signal);
  return apiRequest<OverviewData>('/overview', { signal });
}
