import { USE_MOCK } from '../config';
import { apiRequest } from './client';
import type { CategoryTreeData } from './types';
import { mockFetchCategories } from '../mocks/api';

export async function fetchCategories(signal?: AbortSignal): Promise<CategoryTreeData> {
  if (USE_MOCK) return mockFetchCategories(signal);
  return apiRequest<CategoryTreeData>('/categories', { signal });
}
