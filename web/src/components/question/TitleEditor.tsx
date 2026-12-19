import { useEffect, useRef, useState, type FormEvent, type KeyboardEvent } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { ApiError } from '../../api/client';
import { describeApiError } from '../../api/errors';
import type { QuestionDetail } from '../../api/types';
import { usePatchQuestion } from '../../hooks/useQuestionActions';
import { validateManualTitle } from '../../lib/title';
import { PencilIcon } from '../common/Icons';

/** FL-06 修改标题：人工 1~40 rune（按码点），超限禁用保存并提示。 */
export function TitleEditor({ detail }: { detail: QuestionDetail }) {
  const queryClient = useQueryClient();
  const mutation = usePatchQuestion();
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(detail.title);
  const [touched, setTouched] = useState(false);
  const [serverError, setServerError] = useState<{ code: number | null; message: string } | null>(null);
  const [savedNote, setSavedNote] = useState(false);
  const inputRef = useRef<HTMLInputElement | null>(null);
  const editButtonRef = useRef<HTMLButtonElement | null>(null);

  useEffect(() => {
    if (editing) return;
    setDraft(detail.title);
    setTouched(false);
    setServerError(null);
  }, [detail.id, detail.title, editing]);

  useEffect(() => {
    if (!editing) return;
    inputRef.current?.focus();
    inputRef.current?.select();
  }, [editing]);

  useEffect(() => {
    if (!savedNote) return;
    const timer = window.setTimeout(() => setSavedNote(false), 4000);
    return () => window.clearTimeout(timer);
  }, [savedNote]);

  const validation = validateManualTitle(draft);
  const overLimit = validation.count > 40;
  const showError = Boolean(validation.error) && (touched || overLimit);
  const pending = mutation.isPending;

  const startEdit = () => {
    setDraft(detail.title);
    setTouched(false);
    setServerError(null);
    setSavedNote(false);
    setEditing(true);
  };

  const cancelEdit = () => {
    if (pending) return;
    setEditing(false);
    setServerError(null);
    setDraft(detail.title);
    window.requestAnimationFrame(() => editButtonRef.current?.focus());
  };

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault();
    setTouched(true);
    if (validation.error || pending) return;
    mutation.mutate(
      {
        id: detail.id,
        payload: { title: validation.trimmed, expected_updated_at: detail.updated_at },
      },
      {
        onSuccess: (data) => {
          queryClient.setQueryData<QuestionDetail>(['question', detail.id], (previous) =>
            previous
              ? {
                  ...previous,
                  title: data.title,
                  title_source: data.title_source,
                  categories: data.categories,
                  updated_at: data.updated_at,
                }
              : previous,
          );
          setEditing(false);
          setServerError(null);
          setSavedNote(true);
          window.requestAnimationFrame(() => editButtonRef.current?.focus());
        },
        onError: (error) => {
          const code = error instanceof ApiError ? error.code : null;
          setServerError({ code, message: describeApiError(error, 'patch') });
        },
      },
    );
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'Escape') {
      event.stopPropagation();
      cancelEdit();
      return;
    }
    if (event.key === 'Enter' && event.nativeEvent.isComposing) {
      event.preventDefault();
    }
  };

  const refreshAfterConflict = () => {
    setEditing(false);
    setServerError(null);
    setDraft(detail.title);
    void queryClient.invalidateQueries({ queryKey: ['question', detail.id] });
    void queryClient.invalidateQueries({ queryKey: ['questions'] });
  };

  if (!editing) {
    return (
      <div className="preview-title-row">
        <h1 className="preview-title" title={detail.title}>
          {detail.title}
        </h1>
        {detail.title_source === 'manual' ? (
          <span className="manual-tag" title="已手动修改，自动流程不会覆盖">
            人工
          </span>
        ) : null}
        <button
          ref={editButtonRef}
          type="button"
          className="icon-btn title-edit-btn"
          aria-label="修改标题"
          title="修改标题"
          onClick={startEdit}
        >
          <PencilIcon size={15} />
        </button>
        {savedNote ? (
          <span className="inline-note title-saved-note" role="status">
            标题已保存，后续不会被自动覆盖
          </span>
        ) : null}
      </div>
    );
  }

  return (
    <form className="title-editor" onSubmit={handleSubmit} noValidate>
      <div className="title-editor-row">
        <input
          ref={inputRef}
          className={`text-input title-input${showError ? ' has-error' : ''}`}
          type="text"
          aria-label="问题标题"
          aria-invalid={showError}
          aria-describedby={showError ? 'title-editor-error' : undefined}
          value={draft}
          autoComplete="off"
          spellCheck={false}
          onChange={(event) => {
            setDraft(event.target.value);
            setTouched(true);
            if (serverError) setServerError(null);
          }}
          onKeyDown={handleKeyDown}
        />
        <span
          className={`title-count${overLimit ? ' is-over' : ''}${showError ? ' has-error' : ''}`}
          aria-live="polite"
        >
          {validation.count}/40
        </span>
      </div>
      {showError && validation.error ? (
        <p className="field-error" id="title-editor-error" role="alert">
          {validation.error}
        </p>
      ) : null}
      {serverError ? (
        <div className="field-error server-error" role="alert">
          <span>{serverError.message}</span>
          {serverError.code === 30002 ? (
            <span className="field-error-actions">
              <button type="button" className="btn btn-secondary btn-sm" onClick={refreshAfterConflict}>
                刷新
              </button>
              <button
                type="button"
                className="btn btn-ghost btn-sm"
                onClick={() => setServerError(null)}
              >
                继续编辑
              </button>
            </span>
          ) : null}
        </div>
      ) : null}
      <div className="title-editor-actions">
        <button
          type="submit"
          className="btn btn-primary btn-sm"
          disabled={Boolean(validation.error) || pending}
          data-testid="title-save-btn"
        >
          {pending ? <span className="spinner" aria-hidden="true" /> : null}
          {pending ? '保存中…' : '保存'}
        </button>
        <button type="button" className="btn btn-secondary btn-sm" onClick={cancelEdit} disabled={pending}>
          取消
        </button>
        <span className="title-editor-hint">人工标题 1~40 个字符，保存后不会被自动覆盖。</span>
      </div>
    </form>
  );
}
