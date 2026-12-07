// Stand-in for @wailsio/runtime in the demo build (vite.demo.config.ts): no Go
// backend, no Wails transport. The generated bindings call
// Call.ByName("privsock/internal/app.App.<Method>", ...args): the calls are
// answered by the fictional backend of demo/backend.ts, events go through a
// local bus (emit() below, used by the backend to push terminal output,
// connection stages, transfers...).
import { CancellablePromise } from '@wailsio/runtime/cancellable';
// @ts-expect-error: plain JS module of the runtime (no declaration file), used as is.
import * as CreateHelpers from '../node_modules/@wailsio/runtime/dist/create.js';
import { handle } from './backend';

export * from '@wailsio/runtime/cancellable';
export const Create = CreateHelpers;

// ------------------------------------------------------------------ calls

function call(method: string, args: unknown[]): CancellablePromise<unknown> {
  return new CancellablePromise((resolve, reject) => {
    try {
      Promise.resolve(handle(method, args)).then(resolve, reject);
    } catch (e) {
      reject(e);
    }
  });
}

export const Call = {
  /** "privsock/internal/app.App.Method": dispatched on the method name. */
  ByName: (name: string, ...args: unknown[]) => call(name.slice(name.lastIndexOf('.') + 1), args),
  /** Bindings generated without -names: unknown, answered with an empty value. */
  ByID: (_id: number, ..._args: unknown[]) => call('', []),
  Call: (opts: { methodName?: string }, ...args: unknown[]) => call((opts.methodName || '').split('.').pop() || '', args),
};

// ------------------------------------------------------------------ events

type Listener = (ev: { name: string; data: unknown; sender?: string }) => void;
const listeners = new Map<string, Set<Listener>>();

function on(name: string, cb: Listener) {
  let set = listeners.get(name);
  if (!set) listeners.set(name, (set = new Set()));
  set.add(cb);
  return () => void set!.delete(cb);
}

/** Sends an event to the interface as the Go side does: its arguments as one array. */
export function emit(name: string, ...args: unknown[]) {
  for (const cb of [...(listeners.get(name) ?? [])]) {
    try {
      cb({ name, data: args });
    } catch (e) {
      console.error('[demo] listener of', name, e);
    }
  }
}

export const Events = {
  On: on,
  Once: (name: string, cb: Listener) => {
    const off = on(name, (ev) => {
      off();
      cb(ev);
    });
    return off;
  },
  OnMultiple: (name: string, cb: Listener, _max: number) => on(name, cb),
  Off: (...names: string[]) => names.forEach((n) => listeners.delete(n)),
  OffAll: () => listeners.clear(),
  Emit: (name: string, data?: unknown) => Promise.resolve(emit(name, data)),
  Types: {},
};

// ------------------------------------------------------------------ the rest

/** Any method of an object (Window, System…) answers a resolved promise. */
const inert = (values: Record<string, unknown> = {}): any =>
  new Proxy(
    {},
    {
      get: (_t, prop: string) => (prop in values ? values[prop] : () => Promise.resolve(undefined)),
    },
  );

export const Window = inert({
  Name: () => Promise.resolve('main'),
  IsFullscreen: () => Promise.resolve(false),
  IsMaximised: () => Promise.resolve(false),
  Get: () => Window,
});

let clipboard = '';
export const Clipboard = {
  SetText: (text: string) => Promise.resolve(void (clipboard = text)),
  Text: () => Promise.resolve(clipboard),
};

export const Browser = { OpenURL: (_url: string | URL) => Promise.resolve() };
export const System = inert({
  IsMac: () => true,
  IsWindows: () => false,
  IsLinux: () => false,
  IsDarkMode: () => Promise.resolve(false),
  Environment: () => Promise.resolve({ OS: 'darwin', Arch: 'arm64', Debug: false }),
});
export const Application = inert();
export const Dialogs = inert();
export const Screens = inert();
export const Flags = inert({ GetFlag: () => undefined });
export const WML = inert();
export const IOS = inert();
export const Android = inert();
export const Updater = inert();
export const Stream = inert();
export const JSONStream = inert();
export const WailsSocket = inert();
export const setTransport = () => {};
export const getTransport = () => null;
export const objectNames = {};
export const clientId = 'demo';
export const loadOptionalScript = () => Promise.resolve();
