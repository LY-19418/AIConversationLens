import { USE_MOCK } from '../config';
import { apiRequest, toQueryString } from './client';
import type { ConversationListData } from './types';
import { mockFetchConversations } from '../mocks/api';

export async function fetchConversations(signal?: AbortSignal): Promise<ConversationListData> {
  if (USE_MOCK) return mockFetchConversations(signal);
  return apiRequest<ConversationListData>(`/conversations${toQueryString({ page_size: 50 })}`, { signal });
}
