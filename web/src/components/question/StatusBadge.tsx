import type { DisplayStatus } from '../../api/types';
import { DISPLAY_STATUS_META } from '../../lib/format';

export function StatusBadge({ status }: { status: DisplayStatus }) {
  const meta = DISPLAY_STATUS_META[status];
  if (!meta) return null;
  return <span className={`status-badge tone-${meta.tone}`}>{meta.label}</span>;
}
