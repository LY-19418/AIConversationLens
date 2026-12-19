import type { ReactNode } from 'react';
import { NoteIcon, RefreshIcon } from './Icons';

export function EmptyState({
  title,
  description,
  action,
  icon,
}: {
  title: string;
  description?: ReactNode;
  action?: ReactNode;
  icon?: ReactNode;
}) {
  return (
    <div className="empty-state">
      <div className="empty-state-icon">{icon ?? <NoteIcon size={40} />}</div>
      <p className="empty-state-title">{title}</p>
      {description ? <p className="empty-state-desc">{description}</p> : null}
      {action ? <div className="empty-state-action">{action}</div> : null}
    </div>
  );
}

export function ErrorState({
  title,
  message,
  onRetry,
  retryLabel = '重试',
}: {
  title: string;
  message?: string;
  onRetry?: () => void;
  retryLabel?: string;
}) {
  return (
    <div className="error-state" role="alert">
      <p className="error-state-title">{title}</p>
      {message ? <p className="error-state-desc">{message}</p> : null}
      {onRetry ? (
        <button type="button" className="btn btn-secondary" onClick={onRetry}>
          <RefreshIcon size={14} />
          {retryLabel}
        </button>
      ) : null}
    </div>
  );
}

export function Skeleton({ width, height = 12, radius = 4 }: { width?: number | string; height?: number | string; radius?: number }) {
  return (
    <span
      className="skeleton"
      style={{ width: width ?? '100%', height, borderRadius: radius }}
      aria-hidden="true"
    />
  );
}
