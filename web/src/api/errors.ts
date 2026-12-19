import { ApiError, ERROR_MESSAGES, NETWORK_ERROR_CODE } from './client';

/** 接口语境：同一错误码在不同接口下给不同中文提示（03 4.6 v1.3.4 注：按接口分流文案）。 */
export type ApiErrorContext = 'default' | 'patch' | 'resplit' | 'detach' | 'relink' | 'retry' | 'jobs';

const CONTEXT_MESSAGES: Partial<Record<ApiErrorContext, Record<number, string>>> = {
  patch: {
    10001: '标题或分类不符合要求，请检查后重试。',
    30001: '问题或目录不存在，可能已被删除，请刷新后重试。',
    30002: '数据已被修改，请刷新后重试。',
    30005: '一个问题的目录数量超出限制，最多选择 2 个。',
    30014: '标题不符合要求，请检查后重试。',
  },
  resplit: {
    30001: '问题不存在，可能已被删除，请刷新列表后重试。',
    30008: '所属会话不存在或已被删除，无法重新拆分。',
    // A-12：30013 表示该会话没有可整理的消息，不是“任务不可重试”。
    30013: '该会话没有可整理的消息，无需重新拆分。',
  },
  retry: {
    10001: '任务编号不正确。',
    30012: '任务不存在，可能已被删除。',
    // A-19：30013 表示当前状态不可重试。
    30013: '当前状态不可重试，只有失败或部分成功的任务可以重试。',
  },
  detach: {
    30001: '问题或讨论不存在，可能已被删除，请刷新后重试。',
    30016: '该讨论不属于当前问题，请刷新后重试。',
    30017: '这条讨论不能移出：只有被自动归并、且当前问题还有其他讨论时可移出。',
    30002: '数据已被修改，请刷新后重试。',
  },
  relink: {
    30001: '目标问题不存在，可能已被删除。',
    30016: '该讨论不属于当前问题，请刷新后重试。',
    30019: '原问题已不存在，无法完成该操作，可改为并入其他问题。',
    30002: '数据已被修改，请刷新后重试。',
  },
  jobs: {
    10005: '分页游标不正确，请重置筛选后重试。',
    10001: '筛选参数不正确，请检查会话 ID 与状态。',
  },
};

/** 把 API / 网络错误转成当前操作语境下的中文提示。 */
export function describeApiError(error: unknown, context: ApiErrorContext = 'default'): string {
  if (error instanceof ApiError) {
    const contextual = CONTEXT_MESSAGES[context]?.[error.code];
    if (contextual) return contextual;
    if (error.code === NETWORK_ERROR_CODE) return '连不上本地服务，请确认服务已启动。';
    return ERROR_MESSAGES[error.code] ?? (error.message || '操作失败，请稍后重试。');
  }
  if (error instanceof Error && error.message) return error.message;
  return '操作失败，请稍后重试。';
}
