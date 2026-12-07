import { KeyboardEvent, useRef, useState } from 'react';
import { Home, X } from 'lucide-react';
import { SessionIcon, statusLabel } from '../components/icons';
import { t } from '../i18n';
import type { SessionTab } from '../sessions';

/** In-page drag of a tab in the tab bar. */
const TAB_DRAG = 'application/x-pam-tab';

export interface TabBarProps {
  tabs: SessionTab[];
  activeTab: string;
  onActivate: (tabId: string) => void;
  onClose: (tabId: string) => void;
  onMove: (id: string, target: string, side: 'before' | 'after') => void;
}

/**
 * Tab bar of the main window: the dashboard, then the sessions. Keyboard:
 * arrows / Home / End move between the tabs, Delete closes one; tabs can be
 * reordered by drag and drop, closed with the middle button. Each session
 * shows its kind icon tinted by its status (connecting, connected, ended).
 */
export default function TabBar({ tabs, activeTab, onActivate, onClose, onMove }: TabBarProps) {
  const [drop, setDrop] = useState<{ id: string; side: 'before' | 'after' } | null>(null);
  const bar = useRef<HTMLDivElement>(null);
  const ids = ['dashboard', ...tabs.map((x) => x.tabId)];

  const focusTab = (id: string) => {
    onActivate(id);
    requestAnimationFrame(() => bar.current?.querySelector<HTMLElement>(`[data-tab="${CSS.escape(id)}"]`)?.focus());
  };

  const onKeyDown = (e: KeyboardEvent, id: string) => {
    if (e.target !== e.currentTarget) return;
    const i = ids.indexOf(id);
    switch (e.key) {
      case 'ArrowRight':
        focusTab(ids[(i + 1) % ids.length]);
        break;
      case 'ArrowLeft':
        focusTab(ids[(i - 1 + ids.length) % ids.length]);
        break;
      case 'Home':
        focusTab(ids[0]);
        break;
      case 'End':
        focusTab(ids[ids.length - 1]);
        break;
      case 'Enter':
      case ' ':
        onActivate(id);
        break;
      case 'Delete':
        if (id === 'dashboard') return;
        onClose(id);
        break;
      default:
        return;
    }
    e.preventDefault();
  };

  return (
    <div className="tabbar" role="tablist" ref={bar}>
      <button
        role="tab"
        data-tab="dashboard"
        aria-selected={activeTab === 'dashboard'}
        tabIndex={activeTab === 'dashboard' ? 0 : -1}
        className={`tab ${activeTab === 'dashboard' ? 'active' : ''}`}
        onClick={() => onActivate('dashboard')}
        onKeyDown={(e) => onKeyDown(e, 'dashboard')}
      >
        <Home size={14} /> {t('app.dashboard')}
      </button>
      {tabs.map((tab) => (
        <div
          key={tab.tabId}
          role="tab"
          data-tab={tab.tabId}
          aria-selected={activeTab === tab.tabId}
          tabIndex={activeTab === tab.tabId ? 0 : -1}
          title={`${tab.title} — ${statusLabel(tab.status)}`}
          className={`tab ${activeTab === tab.tabId ? 'active' : ''} ${drop?.id === tab.tabId ? `drop-${drop.side}` : ''}`}
          onClick={() => onActivate(tab.tabId)}
          onKeyDown={(e) => onKeyDown(e, tab.tabId)}
          onMouseDown={(e) => e.button === 1 && e.preventDefault()}
          onAuxClick={(e) => e.button === 1 && onClose(tab.tabId)}
          draggable
          onDragStart={(e) => {
            e.dataTransfer.setData(TAB_DRAG, tab.tabId);
            e.dataTransfer.effectAllowed = 'move';
          }}
          onDragOver={(e) => {
            if (!e.dataTransfer.types.includes(TAB_DRAG)) return;
            e.preventDefault();
            const r = e.currentTarget.getBoundingClientRect();
            setDrop({ id: tab.tabId, side: e.clientX < r.left + r.width / 2 ? 'before' : 'after' });
          }}
          onDragLeave={() => setDrop((d) => (d?.id === tab.tabId ? null : d))}
          onDrop={(e) => {
            const moved = e.dataTransfer.getData(TAB_DRAG);
            if (moved && drop) onMove(moved, tab.tabId, drop.side);
            setDrop(null);
          }}
          onDragEnd={() => setDrop(null)}
        >
          <SessionIcon kind={tab.kind} status={tab.status} protocol={tab.protocol} />
          <span className="tab-title">{tab.title}</span>
          <button
            className="tab-close"
            tabIndex={-1}
            aria-label={t('common.close')}
            title={t('common.close')}
            onClick={(e) => {
              e.stopPropagation();
              onClose(tab.tabId);
            }}
          >
            <X size={14} />
          </button>
        </div>
      ))}
    </div>
  );
}
