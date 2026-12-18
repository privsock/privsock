// In-memory event bus for the tests: the shape of api.on (several listeners
// per event, a real unsubscribe) plus emit, to play the backend's events.

// eslint-disable-next-line @typescript-eslint/no-explicit-any
export type Listener = (...args: any[]) => void;

export interface EventBus {
  /** Same contract as api.on: returns the unsubscribe. */
  on: (name: string, cb: Listener) => () => void;
  /** Calls every listener of the event, in subscription order. */
  emit: (name: string, ...args: unknown[]) => void;
  /** Number of listeners of an event (checks that a component unsubscribed). */
  count: (name: string) => number;
  /** Forgets every listener. */
  clear: () => void;
}

export function createEventBus(): EventBus {
  const listeners = new Map<string, Set<Listener>>();
  return {
    on(name, cb) {
      // A wrapper per subscription: the same callback subscribed twice gets two calls and two unsubscribes.
      const entry: Listener = (...args) => cb(...args);
      let set = listeners.get(name);
      if (!set) listeners.set(name, (set = new Set()));
      set.add(entry);
      return () => void listeners.get(name)?.delete(entry);
    },
    emit(name, ...args) {
      for (const l of [...(listeners.get(name) ?? [])]) l(...args);
    },
    count: (name) => listeners.get(name)?.size ?? 0,
    clear: () => listeners.clear(),
  };
}
