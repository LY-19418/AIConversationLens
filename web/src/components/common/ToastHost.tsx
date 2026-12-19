import { useEffect, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { ApiError } from '../../api/client';
import { describeApiError } from '../../api/errors';
import { relinkOccurrence } from '../../api/questions';
import { invalidateAllLensQueries } from '../../hooks/useQuestionActions';
import { useUiStore, type UndoToastState } from '../../store/ui';

/** 全局普通提示 + 移出后的 5 秒撤销条（C-46，仅前端计时）。 */
export function ToastHost() {
  const toast = useUiStore((state) => state.toast);
  const undoToast = useUiStore((state) => state.undoToast);
  return (
    <>
      {toast ? (
        <div className={`toast-host${undoToast ? ' with-undo' : ''}`}>
          <div
            className={`app-toast toast-${toast.tone}`}
            role={toast.tone === 'error' ? 'alert' : 'status'}
            aria-live="polite"
            data-testid="app-toast"
          >
            {toast.message}
          </div>
        </div>
      ) : null}
      <UndoToast />
    </>
  );
}

function UndoToast() {
  const toast = useUiStore((state) => state.undoToast);
  const update = useUiStore((state) => state.updateUndoToast);
  const hide = useUiStore((state) => state.hideUndoToast);
  const requestRelink = useUiStore((state) => state.requestRelink);
  const navigate = useNavigate();
  const location = useLocation();
  const queryClient = useQueryClient();
  const [leaving, setLeaving] = useState(false);

  const key = toast?.key;
  const phase = toast?.phase;
  const createdAt = toast?.createdAt;
  const durationMs = toast?.durationMs;

  useEffect(() => {
    setLeaving(false);
  }, [key]);

  // 5 秒撤销窗口是纯前端计时；撤销中暂停；成功 4 秒、错误 6 秒后消失。
  useEffect(() => {
    if (key === undefined || phase === undefined) return;
    let ms: number;
    if (phase === 'active') ms = Math.max(0, (createdAt ?? Date.now()) + (durationMs ?? 5000) - Date.now());
    else if (phase === 'success') ms = 4000;
    else if (phase === 'error') ms = 6000;
    else return;
    const fadeTimer = window.setTimeout(() => setLeaving(true), ms);
    const hideTimer = window.setTimeout(() => hide(), ms + 200);
    return () => {
      window.clearTimeout(fadeTimer);
      window.clearTimeout(hideTimer);
    };
  }, [key, phase, createdAt, durationMs, hide]);

  useEffect(() => {
    if (key === undefined) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      const current = useUiStore.getState().undoToast;
      if (current && current.phase !== 'undoing') hide();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [key, hide]);

  if (!toast) return null;

  const patchCurrent = (targetKey: number, patch: Partial<UndoToastState>) => {
    const latest = useUiStore.getState().undoToast;
    if (latest && latest.key === targetKey) update(patch);
  };

  const handleUndo = async () => {
    const current = toast;
    if (current.phase !== 'active') return;
    update({ phase: 'undoing' });
    try {
      // A-23：{id} 是片段当前所属的新问题，target 才是原问题 id。
      const data = await relinkOccurrence(
        current.newQuestionId,
        current.occurrenceId,
        current.originalQuestionId,
      );
      patchCurrent(current.key, {
        phase: 'success',
        tone: 'success',
        action: null,
        message: data.already_linked
          ? `这条讨论已回到《${current.originalTitle}》`
          : `已撤销，讨论已回到《${current.originalTitle}》`,
      });
      invalidateAllLensQueries(queryClient);
      if (
        data.source_question_deleted &&
        location.pathname === `/questions/${current.newQuestionId}`
      ) {
        navigate(`/questions/${current.originalQuestionId}`);
      }
    } catch (error) {
      const code = error instanceof ApiError ? error.code : null;
      if (code === 30019) {
        patchCurrent(current.key, {
          phase: 'error',
          tone: 'error',
          action: 'relink',
          message: '原问题已不存在，可改为并入其他问题。',
        });
      } else if (code === 30016 || code === 30001) {
        patchCurrent(current.key, {
          phase: 'error',
          tone: 'error',
          action: 'refresh',
          message: '讨论归属已变化，请刷新后重试。',
        });
      } else {
        patchCurrent(current.key, {
          phase: 'error',
          tone: 'error',
          action: null,
          message: describeApiError(error, 'relink'),
        });
      }
    }
  };

  const handleView = () => {
    navigate(`/questions/${toast.newQuestionId}`);
  };

  const handleRelinkAction = () => {
    const current = toast;
    hide();
    navigate(`/questions/${current.newQuestionId}`);
    requestRelink(current.newQuestionId, current.occurrenceId);
  };

  const handleRefreshAction = () => {
    hide();
    invalidateAllLensQueries(queryClient);
  };

  const showProgress = toast.phase === 'active' || toast.phase === 'undoing';

  return (
    <div
      className={`undo-toast${leaving ? ' is-leaving' : ''}${toast.phase === 'error' ? ' is-error' : ''}${
        toast.phase === 'success' ? ' is-success' : ''
      }`}
      role={toast.phase === 'error' ? 'alert' : 'status'}
      aria-live={toast.phase === 'error' ? 'assertive' : 'polite'}
      aria-atomic="true"
      data-testid="undo-toast"
      data-phase={toast.phase}
      data-new-question-id={toast.newQuestionId}
      data-occurrence-id={toast.occurrenceId}
      data-target-question-id={toast.originalQuestionId}
    >
      <span className="undo-toast-icon" aria-hidden="true">
        {toast.phase === 'error' ? '!' : '✓'}
      </span>
      <span className="undo-toast-text" title={toast.message}>
        {toast.message}
      </span>
      <span className="undo-toast-actions">
        {toast.phase === 'active' ? (
          <>
            <button type="button" className="btn btn-ghost btn-sm" onClick={handleView}>
              查看
            </button>
            <button
              type="button"
              className="btn btn-ghost btn-sm undo-btn"
              onClick={() => void handleUndo()}
              data-testid="undo-btn"
            >
              撤销
            </button>
          </>
        ) : null}
        {toast.phase === 'undoing' ? (
          <>
            <button type="button" className="btn btn-ghost btn-sm" disabled>
              查看
            </button>
            <button type="button" className="btn btn-ghost btn-sm undo-btn" disabled>
              撤销中…
            </button>
          </>
        ) : null}
        {toast.phase === 'error' && toast.action === 'relink' ? (
          <button type="button" className="btn btn-secondary btn-sm" onClick={handleRelinkAction}>
            并入其他问题
          </button>
        ) : null}
        {toast.phase === 'error' && toast.action === 'refresh' ? (
          <button type="button" className="btn btn-secondary btn-sm" onClick={handleRefreshAction}>
            刷新
          </button>
        ) : null}
      </span>
      {showProgress ? (
        <span
          key={toast.key}
          className="undo-progress"
          style={{
            animationDuration: `${toast.durationMs}ms`,
            animationPlayState: toast.phase === 'undoing' ? 'paused' : 'running',
          }}
          aria-hidden="true"
        />
      ) : null}
    </div>
  );
}
