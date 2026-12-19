import { useEffect, type ReactNode } from 'react';
import { useUiStore } from '../../store/ui';
import { CloseIcon } from '../common/Icons';

export interface ThreeColumnProps {
  category: ReactNode;
  rail: ReactNode;
  list: ReactNode;
  preview: ReactNode;
  hasPreview: boolean;
}

/**
 * 三栏骨架：栏宽与断点全部由 styles/layout.css 控制。
 * ≥1280 常驻目录；1024–1279 收为 48px 轨道 + 抽屉；<1024 目录进抽屉。
 */
export function ThreeColumn({ category, rail, list, preview, hasPreview }: ThreeColumnProps) {
  const drawerOpen = useUiStore((state) => state.drawerOpen);
  const closeDrawer = useUiStore((state) => state.closeDrawer);

  useEffect(() => {
    if (!drawerOpen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') closeDrawer();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [drawerOpen, closeDrawer]);

  return (
    <div className={`three-column${hasPreview ? ' has-preview' : ''}`}>
      <aside className="col-category" aria-label="目录栏">
        <div className="category-inline">{category}</div>
        <div className="category-rail-wrap">{rail}</div>
      </aside>

      <section className="col-list" aria-label="问题列表">
        {list}
      </section>

      <section className="col-preview" aria-label="答案预览">
        {preview}
      </section>

      {drawerOpen ? (
        <>
          <div className="drawer-overlay" onClick={closeDrawer} aria-hidden="true" />
          <aside className="category-drawer" role="dialog" aria-modal="true" aria-label="目录">
            <button
              type="button"
              className="drawer-close icon-btn"
              aria-label="关闭目录"
              onClick={closeDrawer}
            >
              <CloseIcon size={16} />
            </button>
            <div className="drawer-body">{category}</div>
          </aside>
        </>
      ) : null}
    </div>
  );
}
