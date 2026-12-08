// One-time requests of the PSM HTML5 gateway, between ConnectPSM (App) and the
// PSM tab that posts them: kept in memory only (never in the tabs' state nor
// in the DOM), taken once by the tab.

export interface PsmRequest {
  /** The HTML5 gateway (form action). */
  url: string;
  /** The one-time token (form field PSMGWRequest). */
  token: string;
}

const pending = new Map<string, PsmRequest>();

/** Hands the gateway request of a tab over to it. */
export function putPsmRequest(tabId: string, r: PsmRequest) {
  pending.set(tabId, r);
}

/** Takes the gateway request of a tab (once: it is forgotten here). */
export function takePsmRequest(tabId: string): PsmRequest | undefined {
  const r = pending.get(tabId);
  pending.delete(tabId);
  return r;
}

/** Forgets the gateway request of a tab (closed before posting it). */
export function dropPsmRequest(tabId: string) {
  pending.delete(tabId);
}
