import type { PlatformCode } from '../../api/types';
import { platformLabel } from '../../lib/format';

/** C-47 PlatformBadge：中性样式，不使用平台品牌色。 */
export function PlatformBadge({ platform, compact = false }: { platform: PlatformCode | string; compact?: boolean }) {
  const label = platformLabel(platform);
  return (
    <span
      className={`platform-badge${compact ? ' is-compact' : ''}`}
      role="img"
      aria-label={`来源平台 ${label}`}
      title={`来源平台：${label}`}
    >
      <span className="platform-dot" aria-hidden="true" />
      <span aria-hidden="true">{label}</span>
    </span>
  );
}
