import { PAGE_SIZE, USE_MOCK } from '../config';
import { apiRequest, toQueryString } from './client';
import type {
  DetachData,
  DetachRequest,
  QuestionDetail,
  QuestionListData,
  QuestionListQuery,
  QuestionPatchData,
  QuestionPatchRequest,
  RelinkData,
  ResplitData,
  ResplitRequest,
} from './types';
import {
  mockDetachOccurrence,
  mockFetchQuestionDetail,
  mockFetchQuestions,
  mockPatchQuestion,
  mockRelinkOccurrence,
  mockResplitQuestion,
} from '../mocks/api';

export async function fetchQuestions(
  query: QuestionListQuery,
  signal?: AbortSignal,
): Promise<QuestionListData> {
  if (USE_MOCK) {
    return (await mockFetchQuestions(query, signal)) as QuestionListData;
  }

  const search = toQueryString({
    category_id: query.category_id && query.category_id !== 0 ? query.category_id : undefined,
    include_children: query.include_children,
    uncategorized: query.uncategorized || undefined,
    q: query.q,
    display_status: query.display_status,
    conversation_id: query.conversation_id,
    sort: query.sort,
    cursor: query.cursor,
    page_size: query.page_size ?? PAGE_SIZE,
  });
  return apiRequest<QuestionListData>(`/questions${search}`, { signal });
}

export async function fetchQuestionDetail(id: number, signal?: AbortSignal): Promise<QuestionDetail> {
  if (USE_MOCK) return mockFetchQuestionDetail(id, signal);
  return apiRequest<QuestionDetail>(`/questions/${id}`, { signal });
}

/** A-10 PATCH /questions/{id}：title 与/或 category_ids，至少一个；可带 expected_updated_at。 */
export async function patchQuestion(
  id: number,
  payload: QuestionPatchRequest,
  signal?: AbortSignal,
): Promise<QuestionPatchData> {
  if (USE_MOCK) return mockPatchQuestion(id, payload, signal);
  const body: QuestionPatchRequest = {};
  if (payload.title !== undefined) body.title = payload.title;
  if (payload.category_ids !== undefined) body.category_ids = payload.category_ids;
  if (payload.expected_updated_at !== undefined) body.expected_updated_at = payload.expected_updated_at;
  return apiRequest<QuestionPatchData>(`/questions/${id}`, { method: 'PATCH', body, signal });
}

/** A-12 POST /questions/{id}/resplit：会话已有 queued/running 任务时幂等返回该任务。 */
export async function resplitQuestion(
  id: number,
  body: ResplitRequest = {},
  signal?: AbortSignal,
): Promise<ResplitData> {
  if (USE_MOCK) return mockResplitQuestion(id, body, signal);
  return apiRequest<ResplitData>(`/questions/${id}/resplit`, { method: 'POST', body, signal });
}

/** A-22 POST /questions/{id}/occurrences/{occurrence_id}/detach：移出为独立问题。 */
export async function detachOccurrence(
  questionId: number,
  occurrenceId: number,
  body: DetachRequest = {},
  signal?: AbortSignal,
): Promise<DetachData> {
  if (USE_MOCK) return mockDetachOccurrence(questionId, occurrenceId, body, signal);
  return apiRequest<DetachData>(`/questions/${questionId}/occurrences/${occurrenceId}/detach`, {
    method: 'POST',
    body,
    signal,
  });
}

/** A-23 POST /questions/{id}/occurrences/{occurrence_id}/relink：并入目标问题，{id} 为片段当前所属问题。 */
export async function relinkOccurrence(
  questionId: number,
  occurrenceId: number,
  targetQuestionId: number,
  signal?: AbortSignal,
): Promise<RelinkData> {
  if (USE_MOCK) return mockRelinkOccurrence(questionId, occurrenceId, targetQuestionId, signal);
  return apiRequest<RelinkData>(`/questions/${questionId}/occurrences/${occurrenceId}/relink`, {
    method: 'POST',
    body: { target_question_id: targetQuestionId },
    signal,
  });
}
