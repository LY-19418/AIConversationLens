import { create } from 'zustand';

export type ToastTone = 'success' | 'info' | 'warning' | 'error';

export interface ToastState {
  id: number;
  message: string;
  tone: ToastTone;
}

export interface UndoToastState {
  key: number;
  phase: 'active' | 'undoing' | 'success' | 'error';
  newQuestionId: number;
  occurrenceId: number;
  originalQuestionId: number;
  originalTitle: string;
  message: string;
  tone: 'success' | 'error';
  /** 错误态的可执行动作：30019 可改并入其他问题；30016/30001 刷新。 */
  action: 'relink' | 'refresh' | null;
  createdAt: number;
  durationMs: number;
}

export interface RelinkTarget {
  questionId: number;
  occurrenceId: number;
}

interface UiState {
  expandedCategoryIds: number[];
  toggleCategoryExpanded: (id: number) => void;
  setCategoryExpanded: (id: number, expanded: boolean) => void;
  drawerOpen: boolean;
  openDrawer: () => void;
  closeDrawer: () => void;

  toast: ToastState | null;
  showToast: (message: string, tone?: ToastTone) => void;
  hideToast: () => void;

  undoToast: UndoToastState | null;
  showUndoToast: (payload: {
    newQuestionId: number;
    occurrenceId: number;
    originalQuestionId: number;
    originalTitle: string;
  }) => void;
  updateUndoToast: (patch: Partial<UndoToastState>) => void;
  hideUndoToast: () => void;

  relinkTarget: RelinkTarget | null;
  requestRelink: (questionId: number, occurrenceId: number) => void;
  clearRelink: () => void;
}

/** 默认展开 8 个顶层与「编程开发」分组，与 04 的「默认展开 2 层」一致。 */
const DEFAULT_EXPANDED = [1, 2, 3, 4, 5, 6, 7, 8, 10, 13];

let toastSeq = 0;
let toastTimer: ReturnType<typeof setTimeout> | undefined;
let undoSeq = 0;

export const useUiStore = create<UiState>((set) => ({
  expandedCategoryIds: DEFAULT_EXPANDED,
  toggleCategoryExpanded: (id) =>
    set((state) => ({
      expandedCategoryIds: state.expandedCategoryIds.includes(id)
        ? state.expandedCategoryIds.filter((item) => item !== id)
        : [...state.expandedCategoryIds, id],
    })),
  setCategoryExpanded: (id, expanded) =>
    set((state) => {
      const has = state.expandedCategoryIds.includes(id);
      if (expanded && !has) return { expandedCategoryIds: [...state.expandedCategoryIds, id] };
      if (!expanded && has) {
        return { expandedCategoryIds: state.expandedCategoryIds.filter((item) => item !== id) };
      }
      return state;
    }),
  drawerOpen: false,
  openDrawer: () => set({ drawerOpen: true }),
  closeDrawer: () => set({ drawerOpen: false }),

  toast: null,
  showToast: (message, tone = 'success') => {
    if (toastTimer) clearTimeout(toastTimer);
    const id = ++toastSeq;
    set({ toast: { id, message, tone } });
    toastTimer = setTimeout(() => {
      set((state) => (state.toast?.id === id ? { toast: null } : state));
    }, 4000);
  },
  hideToast: () => {
    if (toastTimer) clearTimeout(toastTimer);
    set({ toast: null });
  },

  undoToast: null,
  showUndoToast: ({ newQuestionId, occurrenceId, originalQuestionId, originalTitle }) =>
    set({
      // 单例：5 秒内再次移出直接替换旧 Toast。
      undoToast: {
        key: ++undoSeq,
        phase: 'active',
        newQuestionId,
        occurrenceId,
        originalQuestionId,
        originalTitle,
        message: `已移出《${originalTitle}》，将作为新问题`,
        tone: 'success',
        action: null,
        createdAt: Date.now(),
        durationMs: 5000,
      },
    }),
  updateUndoToast: (patch) =>
    set((state) => (state.undoToast ? { undoToast: { ...state.undoToast, ...patch } } : state)),
  hideUndoToast: () => set({ undoToast: null }),

  relinkTarget: null,
  requestRelink: (questionId, occurrenceId) => set({ relinkTarget: { questionId, occurrenceId } }),
  clearRelink: () => set({ relinkTarget: null }),
}));
