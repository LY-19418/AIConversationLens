import { useRef, type ReactNode } from 'react';
import { Modal } from '../common/Modal';

export interface ConfirmDialogProps {
  title: string;
  children: ReactNode;
  confirmLabel: string;
  pendingLabel?: string;
  pending?: boolean;
  error?: string | null;
  errorAction?: ReactNode;
  tone?: 'primary' | 'danger';
  onConfirm: () => void;
  onCancel: () => void;
  testId?: string;
}

/** 确认弹窗 C-36：默认焦点在取消；提交中锁定；错误在弹窗内展示。 */
export function ConfirmDialog({
  title,
  children,
  confirmLabel,
  pendingLabel = '处理中…',
  pending = false,
  error,
  errorAction,
  tone = 'primary',
  onConfirm,
  onCancel,
  testId,
}: ConfirmDialogProps) {
  const cancelRef = useRef<HTMLButtonElement | null>(null);

  return (
    <Modal
      title={title}
      size="sm"
      onClose={pending ? undefined : onCancel}
      initialFocusRef={cancelRef}
      className="confirm-dialog"
      footer={
        <>
          <button
            ref={cancelRef}
            type="button"
            className="btn btn-secondary"
            onClick={onCancel}
            disabled={pending}
          >
            取消
          </button>
          <button
            type="button"
            className={`btn ${tone === 'danger' ? 'btn-danger' : 'btn-primary'}`}
            onClick={onConfirm}
            disabled={pending}
            data-testid={testId ? `${testId}-confirm` : undefined}
          >
            {pending ? <span className="spinner" aria-hidden="true" /> : null}
            {pending ? pendingLabel : confirmLabel}
          </button>
        </>
      }
    >
      <div className="confirm-body">{children}</div>
      {error ? (
        <div className="dialog-error" role="alert">
          <span>{error}</span>
          {errorAction}
        </div>
      ) : null}
    </Modal>
  );
}
