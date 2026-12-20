// Access requests (dual control): which connections need one, statuses,
// default periods and datetime-local values.
import type { AccessRequest, AccessStatus, Connection } from '../api';
import { locale, t } from '../i18n';

/** Approval state of a portal connection, from its dual control status. */
export type ApprovalState = 'none' | 'required' | 'pending' | 'approved' | 'rejected' | 'expired';

/**
 * Reads the portal's dual control status ("Not_Required", "Pending",
 * "Approved"… only "Not_Required" was seen on a tenant): any other value
 * means an approval is required.
 */
export function approvalState(status: string): ApprovalState {
  const s = (status || '').toLowerCase().replace(/[^a-z]/g, '');
  if (!s || s === 'notrequired' || s === 'none' || s === 'disabled') return 'none';
  if (s.includes('required') || s.includes('needed')) return 'required';
  if (s.includes('pend') || s.includes('wait') || s.includes('progress')) return 'pending';
  if (s.includes('reject') || s.includes('denied') || s.includes('declin')) return 'rejected';
  if (s.includes('expir')) return 'expired';
  if (s.includes('approved') || s.includes('confirmed') || s.includes('granted') || s.includes('active')) return 'approved';
  return 'required';
}

/**
 * Approval state of a connection: the portal's, unless the vault said the
 * approval of the vaulted account is not needed by the user, or is for
 * showing the password only (Connection.approvalScope "none" / "password").
 */
export function approvalOf(c: Connection): ApprovalState {
  if (c.approvalScope === 'none' || c.approvalScope === 'password') return 'none';
  return approvalState(c.approvalStatus);
}

/** Connection access can be requested for: a vaulted account or a ZSP machine (RDP, SSH). */
export const canRequestAccess = (c: Connection) =>
  c.source === 'pam' &&
  ((c.accessMethod === 'vaulted' && /^[0-9]+_[0-9]+$/.test(c.assetId)) || (c.accessMethod === 'zsp' && (c.protocol === 'rdp' || c.protocol === 'ssh')));

/** The connection requires an approval it does not have (yet). */
export const needsAccessRequest = (c: Connection) => {
  const s = approvalOf(c);
  return s !== 'none' && s !== 'approved' && canRequestAccess(c);
};

/** The most relevant request of a connection: pending first, then the latest. */
export function requestFor(list: AccessRequest[], connectionId: string): AccessRequest | undefined {
  const own = list.filter((r) => r.connectionId === connectionId);
  return own.find((r) => r.status === 'pending') ?? own.find((r) => r.status === 'approved') ?? own[0];
}

/** Status of an access request or of a target's approval, as a word. */
export function accessStatusLabel(s: AccessStatus | ApprovalState): string {
  switch (s) {
    case 'pending':
      return t('access.status_pending');
    case 'approved':
      return t('access.status_approved');
    case 'rejected':
      return t('access.status_rejected');
    case 'expired':
      return t('access.status_expired');
    case 'canceled':
      return t('access.status_canceled');
    case 'failed':
      return t('access.status_failed');
    case 'required':
      return t('access.status_required');
    default:
      return t('access.status_unknown');
  }
}

/** Colour of a status badge. */
export function statusTone(s: AccessStatus | ApprovalState): 'ok' | 'warn' | 'danger' | 'muted' {
  switch (s) {
    case 'approved':
      return 'ok';
    case 'pending':
    case 'required':
      return 'warn';
    case 'rejected':
    case 'failed':
      return 'danger';
    default:
      return 'muted';
  }
}

const pad = (n: number) => String(n).padStart(2, '0');

/** Value of a datetime-local input (local time, minutes). */
export const toLocalInput = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;

/** Value of a date input. */
export const toDateInput = (d: Date) => toLocalInput(d).slice(0, 10);

/** Value of a datetime-local input → Date (null when invalid). */
export function fromLocalInput(v: string): Date | null {
  if (!v) return null;
  const d = new Date(v);
  return isNaN(d.getTime()) ? null : d;
}

/** Default period of a request: now (to the minute) → two hours later. */
export function defaultPeriod(now = new Date()): { from: string; to: string } {
  const from = new Date(now);
  from.setSeconds(0, 0);
  return { from: toLocalInput(from), to: toLocalInput(new Date(from.getTime() + 2 * 3600_000)) };
}

/** Problem with a period ('' when valid): the end after the start, and not over. */
export function periodError(from: string, to: string, now = new Date()): string {
  const f = fromLocalInput(from);
  const e = fromLocalInput(to);
  if (!f || !e || e.getTime() <= f.getTime() || e.getTime() <= now.getTime()) return t('access.invalid_period');
  return '';
}

/** Date and time of an RFC 3339 value, in the interface's language ('' if empty). */
export function formatDate(iso: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (isNaN(d.getTime())) return iso;
  return d.toLocaleString(locale(), { day: 'numeric', month: 'short', year: d.getFullYear() === new Date().getFullYear() ? undefined : 'numeric', hour: '2-digit', minute: '2-digit' });
}

/** Period of a request, as text. */
export function formatPeriod(r: Pick<AccessRequest, 'from' | 'to'>): string {
  if (r.from && r.to) return `${formatDate(r.from)} → ${formatDate(r.to)}`;
  if (r.to) return `→ ${formatDate(r.to)}`;
  return formatDate(r.from);
}

// ------------------------------------------------------------ request details

/** Details left out: codes the other fields already say in words, empty reasons. */
const HIDDEN_DETAILS = new Set(['operationtype', 'invalidrequestreason', 'requestid', 'id']);

/** Labels of the details the platforms send (keys compared without case nor "_" / "-"). */
function detailLabel(norm: string): string | null {
  switch (norm) {
    case 'accesstype':
      return t('access.detail_access_type');
    case 'confirmationsleft':
      return t('access.detail_confirmations_left');
    case 'currentconfirmationlevel':
      return t('access.detail_confirmation_level');
    case 'expirationdate':
      return t('access.detail_expiration');
    case 'operation':
      return t('access.detail_operation');
    case 'platformid':
      return t('access.detail_platform');
    case 'requestorusername':
      return t('access.detail_requestor');
    case 'safename':
      return t('access.detail_safe');
  }
  const level = /^requiredconfirmerscountlevel(\d+)$/.exec(norm);
  if (level) return t('access.detail_required_confirmers', { level: level[1] });
  return null;
}

/** "CurrentConfirmationLevel", "request_details" → "Current confirmation level", "Request details". */
export function humanizeKey(key: string): string {
  const words = key
    .replace(/[_-]+/g, ' ')
    .replace(/([a-z0-9])([A-Z])/g, '$1 $2')
    .replace(/([A-Z]+)([A-Z][a-z])/g, '$1 $2')
    .trim()
    .split(/\s+/)
    .map((w, i) => (i > 0 && !/^[A-Z0-9]{2,}$/.test(w) ? w.toLowerCase() : w));
  const s = words.join(' ');
  return s.charAt(0).toUpperCase() + s.slice(1);
}

/** A date given as epoch seconds or milliseconds ('' when it is not one). */
function epochDate(v: string): string {
  if (!/^\d{10}(\d{3})?$/.test(v)) return '';
  const n = Number(v);
  const ms = v.length === 13 ? n : n * 1000;
  return formatDate(new Date(ms).toISOString());
}

/**
 * The details of a request as shown: known fields translated, the others'
 * names made readable, dates formatted, codes and empty values left out.
 */
export function formatDetails(details: Record<string, string>): { key: string; label: string; value: string }[] {
  const out: { key: string; label: string; value: string }[] = [];
  for (const [key, raw] of Object.entries(details)) {
    const norm = key.toLowerCase().replace(/[^a-z0-9]/g, '');
    const value = (raw ?? '').trim();
    if (!value || HIDDEN_DETAILS.has(norm)) continue;
    let shown = value;
    if (/date|time|expir/.test(norm)) shown = epochDate(value) || value;
    else if (norm === 'accesstype') {
      const v = value.toLowerCase();
      if (v === 'onetime') shown = t('access.access_type_once');
      else if (v.startsWith('multiple')) shown = t('access.access_type_multiple');
    }
    out.push({ key, label: detailLabel(norm) ?? humanizeKey(key), value: shown });
  }
  return out;
}
