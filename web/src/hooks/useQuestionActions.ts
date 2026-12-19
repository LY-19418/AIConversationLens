import { useMutation, useQueryClient, type QueryClient } from '@tanstack/react-query';
import {
  detachOccurrence,
  patchQuestion,
  relinkOccurrence,
  resplitQuestion,
} from '../api/questions';
import type { DetachRequest, QuestionPatchRequest, ResplitRequest } from '../api/types';

/** 编辑、纠错、重新拆分后统一刷新列表、详情、目录、概览与任务。 */
export function invalidateAllLensQueries(queryClient: QueryClient): void {
  void queryClient.invalidateQueries({ queryKey: ['questions'] });
  void queryClient.invalidateQueries({ queryKey: ['question'] });
  void queryClient.invalidateQueries({ queryKey: ['categories'] });
  void queryClient.invalidateQueries({ queryKey: ['overview'] });
  void queryClient.invalidateQueries({ queryKey: ['jobs'] });
  void queryClient.invalidateQueries({ queryKey: ['job'] });
}

export function usePatchQuestion() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ id, payload }: { id: number; payload: QuestionPatchRequest }) =>
      patchQuestion(id, payload),
    onSuccess: (_data, variables) => {
      void queryClient.invalidateQueries({ queryKey: ['questions'] });
      void queryClient.invalidateQueries({ queryKey: ['question', variables.id] });
      void queryClient.invalidateQueries({ queryKey: ['categories'] });
      void queryClient.invalidateQueries({ queryKey: ['overview'] });
    },
  });
}

export function useResplitQuestion() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: number; body?: ResplitRequest }) =>
      resplitQuestion(id, body ?? {}),
    onSuccess: () => invalidateAllLensQueries(queryClient),
  });
}

export function useDetachOccurrence() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      questionId,
      occurrenceId,
      body,
    }: {
      questionId: number;
      occurrenceId: number;
      body?: DetachRequest;
    }) => detachOccurrence(questionId, occurrenceId, body ?? {}),
    onSuccess: () => invalidateAllLensQueries(queryClient),
  });
}

export function useRelinkOccurrence() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      questionId,
      occurrenceId,
      targetQuestionId,
    }: {
      questionId: number;
      occurrenceId: number;
      targetQuestionId: number;
    }) => relinkOccurrence(questionId, occurrenceId, targetQuestionId),
    onSuccess: () => invalidateAllLensQueries(queryClient),
  });
}
