// Output of the terminal sessions (SSH, database command-line clients): one
// global listener per event, dispatched to the terminals by session ID. The
// "ssh:data" events carry the session's output offset after their chunk, as
// the scrollback (SSHScrollback) does: a window joining a running session
// writes the scrollback then only the output after it.
import { api } from '../api';

export interface StreamHandler {
  /** Output; end = the session's output offset just after it. */
  data: (bytes: Uint8Array, end: number) => void;
  closed: (reason: string) => void;
}

const handlers = new Map<string, StreamHandler>();
let wired = false;

export const decodeBase64 = (b64: string) => {
  const bin = atob(b64);
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  return bytes;
};

function wire() {
  if (wired) return;
  wired = true;
  api.on('ssh:data', (id: string, b64: string, end?: number) => {
    const bytes = decodeBase64(b64);
    handlers.get(id)?.data(bytes, typeof end === 'number' ? end : 0);
  });
  api.on('ssh:closed', (id: string, reason: string) => handlers.get(id)?.closed(reason));
}

/** Receives the output of a session (one handler per session and window); returns the unsubscribe. */
export function subscribeStream(id: string, h: StreamHandler): () => void {
  wire();
  handlers.set(id, h);
  return () => {
    if (handlers.get(id) === h) handlers.delete(id);
  };
}

/**
 * Joins a running session: the chunks received while the scrollback is
 * fetched are kept, then only what follows the scrollback is written (a
 * chunk straddling its end is cut). Returns a handler for the live events
 * and start(), to call with the fetched scrollback.
 */
export function joinStream(write: (bytes: Uint8Array) => void) {
  let pending: { bytes: Uint8Array; end: number }[] | null = [];
  let from = 0;
  const emit = (bytes: Uint8Array, end: number) => {
    const start = end - bytes.length;
    if (end <= from) return; // already in the scrollback
    write(start < from ? bytes.subarray(from - start) : bytes);
  };
  return {
    data: (bytes: Uint8Array, end: number) => {
      if (pending) pending.push({ bytes, end });
      else emit(bytes, end);
    },
    start: (scrollback: Uint8Array, end: number) => {
      from = end;
      if (scrollback.length) write(scrollback);
      const queued = pending || [];
      pending = null;
      for (const c of queued) emit(c.bytes, c.end);
    },
  };
}
