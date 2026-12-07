// Connection progress of the tabs and of the connection detail, from the
// "connect:stage" events of the backend (stages.go): credentials from the PAM
// platform, the PAM gateway, the target session, done. Stages only move
// forward (a path may skip one: the next one implies it); a failure stays
// until the next attempt resets the progress.
import { useSyncExternalStore } from 'react';
import { api } from '../api';

export const STAGES = ['credentials', 'gateway', 'session', 'done'] as const;
export type Stage = (typeof STAGES)[number];

/** Payload of the "connect:stage" event (Go: ConnectStage). */
export interface StageEvent {
  tabId?: string;
  connectionId?: string;
  stage: string;
  error?: string;
}

export interface Progress {
  stage: Stage;
  /** Failure at that stage. */
  error?: string;
}

export const stageIndex = (s: string) => STAGES.indexOf(s as Stage);

/**
 * Progress after an event: later stages only (an event arriving late is
 * ignored), nothing after the end (done or a failure); a failure is shown at
 * the furthest stage reached.
 */
export function advance(prev: Progress | undefined, ev: StageEvent): Progress | undefined {
  const i = stageIndex(ev.stage);
  if (i < 0 || prev?.error || prev?.stage === 'done') return prev;
  const reached = prev ? stageIndex(prev.stage) : -1;
  if (ev.error) return { stage: STAGES[Math.max(i, reached, 0)], error: ev.error };
  return i > reached ? { stage: STAGES[i] } : prev;
}

/** What a progress is about: a tab, a connection (before its tab exists), or both. */
export interface StageKey {
  tabId?: string;
  connectionId?: string;
}

class StageStore {
  private tabs = new Map<string, Progress>();
  private conns = new Map<string, Progress>();
  private listeners = new Set<() => void>();

  private update(map: Map<string, Progress>, key: string | undefined, next: (p: Progress | undefined) => Progress | undefined): boolean {
    if (!key) return false;
    const prev = map.get(key);
    const p = next(prev);
    if (p === prev) return false;
    if (p) map.set(key, p);
    else map.delete(key);
    return true;
  }

  private changed() {
    this.listeners.forEach((l) => l());
  }

  handle(ev: StageEvent) {
    const a = this.update(this.tabs, ev.tabId, (p) => advance(p, ev));
    const b = this.update(this.conns, ev.connectionId, (p) => advance(p, ev));
    if (a || b) this.changed();
  }

  /** Forgets the progress (a new attempt starts, or the tab closed). */
  reset(k: StageKey) {
    const a = this.update(this.tabs, k.tabId, () => undefined);
    const b = this.update(this.conns, k.connectionId, () => undefined);
    if (a || b) this.changed();
  }

  /** Failure seen by the interface (the call failed): kept unless the backend already reported one. */
  fail(k: StageKey, error: string) {
    const f = (p: Progress | undefined): Progress | undefined => (p?.error ? p : { stage: p && p.stage !== 'done' ? p.stage : 'credentials', error });
    const a = this.update(this.tabs, k.tabId, f);
    const b = this.update(this.conns, k.connectionId, f);
    if (a || b) this.changed();
  }

  tab(id: string): Progress | undefined {
    return this.tabs.get(id);
  }

  conn(id: string): Progress | undefined {
    return this.conns.get(id);
  }

  subscribe = (l: () => void) => {
    this.listeners.add(l);
    return () => void this.listeners.delete(l);
  };
}

export const connectStages = new StageStore();

/** Feeds the store with the backend's events (once, in the main window). */
export const listenConnectStages = () => api.on('connect:stage', (ev: StageEvent) => connectStages.handle(ev));

/**
 * Progress of a tab. An embedded RDP tab opened before its session exists
 * ("pending-…") follows its connection until the backend gives the session.
 */
export function useTabProgress(tabId: string, connectionId?: string): Progress | undefined {
  return useSyncExternalStore(connectStages.subscribe, () =>
    connectStages.tab(tabId) ?? (tabId.startsWith('pending-') && connectionId ? connectStages.conn(connectionId) : undefined),
  );
}

/** Progress of a connection being opened (connection detail). */
export function useConnProgress(connectionId: string): Progress | undefined {
  return useSyncExternalStore(connectStages.subscribe, () => connectStages.conn(connectionId));
}
