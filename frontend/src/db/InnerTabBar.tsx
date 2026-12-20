// Tab bar of the inner tabs of a database tab (consoles, data editors, DDL,
// properties, role editors), in the session bar.
import { KeyboardEvent as ReactKeyboardEvent, useEffect, useRef } from 'react';
import { FileCode, SquareTerminal, Table2, TableProperties, User, X } from 'lucide-react';
import { t } from '../i18n';
import { useDialect } from './dialect';
import { dataTabHint, InnerTab } from './tab-state';

export default function InnerTabBar({ tabs, current, onSelect, onClose }: { tabs: InnerTab[]; current: string | null; onSelect: (id: string) => void; onClose: (id: string) => void }) {
  const dialect = useDialect();
  const tabBar = useRef<HTMLDivElement>(null);

  // Keep the current inner tab visible in the bar.
  useEffect(() => {
    if (!current) return;
    tabBar.current?.querySelector<HTMLElement>(`[data-tab="${CSS.escape(current)}"]`)?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  }, [current, tabs.length]);

  const tabLabel = (x: InnerTab): { label: string; hint?: string } => {
    switch (x.kind) {
      case 'console':
        return { label: t('db.console_2', { n: x.n, db: x.db }) };
      case 'data':
        return { label: x.table, hint: dataTabHint(dialect, x.db, x.schema) };
      case 'ddl':
        return { label: x.target.kind === 'database' || x.target.kind === 'role' || x.target.kind === 'schema' ? x.target.name : x.target.name.replace(/\(.*$/, '()'), hint: t('db.ddl') };
      case 'props':
        return { label: x.table, hint: t('db.properties') };
      case 'role':
        return { label: x.role === null ? t('db.new_role') : x.role, hint: t('db.role') };
    }
  };

  const tabIcon = (x: InnerTab) => {
    switch (x.kind) {
      case 'console':
        return <SquareTerminal size={14} className="db-ico-console" />;
      case 'data':
        return <Table2 size={14} className="db-ico-table" />;
      case 'ddl':
        return <FileCode size={14} className="db-ico-ddl" />;
      case 'props':
        return <TableProperties size={14} className="db-ico-table" />;
      case 'role':
        return <User size={14} className="db-ico-role" />;
    }
  };

  // Keyboard of the inner tabs: arrows / Home / End move, Delete closes.
  const focusInner = (id: string) => {
    onSelect(id);
    requestAnimationFrame(() => tabBar.current?.querySelector<HTMLElement>(`[data-tab="${CSS.escape(id)}"]`)?.focus());
  };
  const onTabKey = (e: ReactKeyboardEvent, id: string) => {
    if (e.target !== e.currentTarget) return;
    const ids = tabs.map((x) => x.id);
    const i = ids.indexOf(id);
    switch (e.key) {
      case 'ArrowRight':
        focusInner(ids[(i + 1) % ids.length]);
        break;
      case 'ArrowLeft':
        focusInner(ids[(i - 1 + ids.length) % ids.length]);
        break;
      case 'Home':
        focusInner(ids[0]);
        break;
      case 'End':
        focusInner(ids[ids.length - 1]);
        break;
      case 'Delete':
        onClose(id);
        break;
      default:
        return;
    }
    e.preventDefault();
  };

  return (
    <div
      className="db-tabbar"
      role="tablist"
      aria-label={t('db.open_tabs')}
      ref={tabBar}
      onWheel={(e) => {
        if (Math.abs(e.deltaY) > Math.abs(e.deltaX)) e.currentTarget.scrollLeft += e.deltaY;
      }}
    >
      {tabs.map((x) => {
        const { label, hint } = tabLabel(x);
        const on = current === x.id;
        return (
          <div
            key={x.id}
            data-tab={x.id}
            role="tab"
            aria-selected={on}
            tabIndex={on ? 0 : -1}
            className={`db-itab ${on ? 'on' : ''}`}
            title={hint ? `${label} — ${hint}` : label}
            onKeyDown={(e) => onTabKey(e, x.id)}
            onMouseDown={(e) => {
              if (e.button === 1) {
                e.preventDefault();
                onClose(x.id);
              } else if (e.button === 0) onSelect(x.id);
            }}
          >
            {tabIcon(x)}
            <span className="db-itab-label">{label}</span>
            {hint && <span className="db-itab-hint">{hint}</span>}
            <button
              className="db-itab-close"
              tabIndex={-1}
              title={t('common.close')}
              aria-label={t('common.close')}
              onMouseDown={(e) => e.stopPropagation()}
              onClick={() => onClose(x.id)}
            >
              <X size={12} />
            </button>
          </div>
        );
      })}
    </div>
  );
}
