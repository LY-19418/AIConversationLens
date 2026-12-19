import { Link } from 'react-router-dom';
import { GearIcon, GridIcon, MenuIcon } from '../common/Icons';

export function CategoryRail({
  selectedId,
  drawerOpen,
  onOpenDrawer,
  onSelect,
}: {
  selectedId: number;
  drawerOpen: boolean;
  onOpenDrawer: () => void;
  onSelect: (id: number) => void;
}) {
  return (
    <div className="category-rail">
      <button
        type="button"
        className="rail-btn"
        aria-label="展开目录"
        aria-expanded={drawerOpen}
        title="展开目录"
        onClick={onOpenDrawer}
      >
        <MenuIcon size={18} />
      </button>
      <button
        type="button"
        className={`rail-btn${selectedId === 0 ? ' is-active' : ''}`}
        aria-label="全部问题"
        title="全部问题"
        onClick={() => onSelect(0)}
      >
        <GridIcon size={18} />
      </button>
      {selectedId !== 0 ? <span className="rail-active-mark" aria-hidden="true" /> : null}
      <span className="rail-spacer" />
      <Link className="rail-btn" to="/settings" aria-label="设置" title="设置">
        <GearIcon size={18} />
      </Link>
    </div>
  );
}
