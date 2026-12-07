// History of the notifications (every toast) for the session of the
// application: kept in memory (at most HISTORY_CAP, the oldest dropped),
// shown by the notifications panel. Entries added while the panel is closed
// are unread; opening it reads them.
import { useSyncExternalStore } from 'react';

export type NoticeKind = 'success' | 'error' | 'info' | 'warning';

export interface Notice {
  id: number;
  /** Date.now() when it was shown. */
  time: number;
  kind: NoticeKind;
  title: string;
  detail?: string;
  /** Connection or tab the notification is about, when known. */
  source?: string;
}

/** Filters of the panel: errors, warnings, the rest (information and successes). */
export type NoticeFilter = 'all' | 'errors' | 'warnings' | 'info';

export const HISTORY_CAP = 500;

export interface HistoryState {
  /** Oldest first. */
  entries: Notice[];
  unread: number;
}

export class NoticeHistory {
  private state: HistoryState = { entries: [], unread: 0 };
  private listeners = new Set<() => void>();
  private open = false;
  private nextId = 1;

  constructor(private cap = HISTORY_CAP) {}

  private set(state: HistoryState) {
    this.state = state;
    this.listeners.forEach((l) => l());
  }

  add(n: Omit<Notice, 'id' | 'time'> & { time?: number }): Notice {
    const notice: Notice = { ...n, id: this.nextId++, time: n.time ?? Date.now() };
    const entries = [...this.state.entries, notice].slice(-this.cap);
    this.set({ entries, unread: this.open ? 0 : Math.min(this.state.unread + 1, entries.length) });
    return notice;
  }

  /** The panel is open (its entries are read) or closed. */
  setOpen(open: boolean) {
    this.open = open;
    if (open) this.markRead();
  }

  markRead() {
    if (this.state.unread) this.set({ ...this.state, unread: 0 });
  }

  clear() {
    this.set({ entries: [], unread: 0 });
  }

  get = () => this.state;

  subscribe = (l: () => void) => {
    this.listeners.add(l);
    return () => void this.listeners.delete(l);
  };
}

/** The history of this window (the toasts add to it). */
export const notices = new NoticeHistory();

export const useNotices = (history: NoticeHistory = notices) => useSyncExternalStore(history.subscribe, history.get);

const kinds: Record<NoticeFilter, NoticeKind[] | null> = {
  all: null,
  errors: ['error'],
  warnings: ['warning'],
  info: ['info', 'success'],
};

/** Entries of a filter matching a search (title, detail, source; any case), newest first. */
export function filterNotices(entries: Notice[], filter: NoticeFilter, query: string): Notice[] {
  const k = kinds[filter];
  const q = query.trim().toLowerCase();
  return entries
    .filter((n) => (!k || k.includes(n.kind)) && (!q || [n.title, n.detail, n.source].some((x) => x?.toLowerCase().includes(q))))
    .reverse();
}

/** Time of an entry, HH:MM:SS. */
export const noticeTime = (n: Notice) => {
  const d = new Date(n.time);
  return [d.getHours(), d.getMinutes(), d.getSeconds()].map((x) => String(x).padStart(2, '0')).join(':');
};

/** An entry as text (copy): "[date time] KIND source — title", then the detail. */
export function formatNotice(n: Notice): string {
  const d = new Date(n.time);
  const date = [d.getFullYear(), d.getMonth() + 1, d.getDate()].map((x) => String(x).padStart(2, '0')).join('-');
  const head = `[${date} ${noticeTime(n)}] ${n.kind.toUpperCase()} ${n.source ? `${n.source} — ` : ''}${n.title}`;
  return n.detail ? `${head}\n${n.detail}` : head;
}
