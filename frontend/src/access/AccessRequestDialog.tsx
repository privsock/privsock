import { FormEvent, useEffect, useState } from 'react';
import { Loader2, Send } from 'lucide-react';
import { api, errorMessage } from '../api';
import type { AccessForm, AccessFormField, AccessRequest, Connection } from '../api';
import { Modal } from '../components/Modal';
import { t } from '../i18n';
import { defaultPeriod, fromLocalInput, periodError, toDateInput, toLocalInput } from './access';
import './access.css';

/** Initial answer of a question of the platform's form (date and time inputs always get a value). */
function initialValue(f: AccessFormField, now: Date): string {
  if (f.default) return f.default;
  switch (f.type) {
    case 'CHOICE':
      return f.required ? (f.choices[0] ?? '') : '';
    case 'BOOL':
      return 'false';
    case 'DATE':
      return toDateInput(now);
    case 'TIME':
      return toLocalInput(now).slice(11);
    case 'DATETIME':
      return toLocalInput(now);
    case 'TIMEZONE':
      return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
    default:
      return '';
  }
}

/** Input of a question of the platform's form. */
function FieldInput({ f, value, onChange }: { f: AccessFormField; value: string; onChange: (v: string) => void }) {
  const label = f.title || f.key;
  if (f.type === 'BOOL') {
    return (
      <label className="check" title={f.description || undefined}>
        <input type="checkbox" checked={value === 'true'} onChange={(e) => onChange(String(e.target.checked))} />
        {label}
      </label>
    );
  }
  let input;
  if (f.type === 'CHOICE' && f.choices.length) {
    input = (
      <select value={value} onChange={(e) => onChange(e.target.value)} required={f.required}>
        {!f.required && <option value="" />}
        {f.choices.map((c) => (
          <option key={c} value={c}>
            {c}
          </option>
        ))}
      </select>
    );
  } else if (f.type === 'TEXT') {
    input = <textarea rows={3} value={value} onChange={(e) => onChange(e.target.value)} required={f.required} />;
  } else {
    const type = { INTEGER: 'number', DATE: 'date', TIME: 'time', DATETIME: 'datetime-local' }[f.type] ?? 'text';
    input = <input type={type} value={value} onChange={(e) => onChange(e.target.value)} required={f.required} spellCheck={false} />;
  }
  return (
    <label className="field">
      <span>
        {label}
        {f.required && <span className="access-required" aria-hidden="true"> *</span>}
      </span>
      {input}
      {f.description && <small className="access-field-help">{f.description}</small>}
    </label>
  );
}

/**
 * Access request for a connection: justification (required when the
 * platform asks for one), period (now → +2 h by default), several
 * connections (vaulted accounts), ticket (when the asset has ticketing
 * systems) and the other questions of the platform's form (ZSP machines).
 */
export default function AccessRequestDialog({ conn, onClose, onCreated }: { conn: Connection; onClose: () => void; onCreated: (r: AccessRequest) => void }) {
  const [form, setForm] = useState<AccessForm | null>(null);
  const [loadError, setLoadError] = useState('');
  const [reason, setReason] = useState('');
  const [period, setPeriod] = useState(defaultPeriod);
  const [multiple, setMultiple] = useState(false);
  const [ticketingSystem, setTicketingSystem] = useState('');
  const [ticketId, setTicketId] = useState('');
  const [values, setValues] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    let live = true;
    api
      .accessRequestForm(conn.id)
      .then((f) => {
        if (!live) return;
        const now = new Date();
        setForm(f);
        setTicketingSystem(f.ticketingSystems[0] ?? '');
        setValues(Object.fromEntries(f.fields.filter((x) => !x.managed).map((x) => [x.key, initialValue(x, now)])));
      })
      .catch((e) => live && setLoadError(errorMessage(e)));
    return () => {
      live = false;
    };
  }, [conn.id]);

  const questions = form?.fields.filter((x) => !x.managed) ?? [];
  const reasonRequired = !!form?.requireReason || conn.requireReason;
  const badPeriod = periodError(period.from, period.to);
  const missing = questions.find((x) => x.required && x.type !== 'BOOL' && !(values[x.key] ?? '').trim());
  const invalid = !form || (reasonRequired && !reason.trim()) || !!badPeriod || !!missing;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!form || invalid || busy) return;
    const from = fromLocalInput(period.from);
    const to = fromLocalInput(period.to);
    if (!from || !to) return;
    setBusy(true);
    setError('');
    try {
      const r = await api.requestAccess(conn.id, {
        reason: reason.trim(),
        from: from.toISOString(),
        to: to.toISOString(),
        multiple: form.kind === 'vault' && multiple,
        ticketingSystem: ticketId.trim() ? ticketingSystem : '',
        ticketId: ticketId.trim(),
        fields: Object.fromEntries(Object.entries(values).filter(([, v]) => v !== '')),
      });
      onCreated(r);
    } catch (err) {
      setError(errorMessage(err) || t('common.error'));
      setBusy(false);
    }
  };

  const formId = `access-request-${conn.id}`;
  return (
    <Modal
      title={t('access.request_title', { name: conn.name })}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            {t('common.cancel')}
          </button>
          <button type="submit" form={formId} className="btn primary" disabled={invalid || busy}>
            {busy ? <Loader2 size={16} className="spin" /> : <Send size={16} />} {t('access.send')}
          </button>
        </>
      }
    >
      {loadError ? (
        <div className="alert error" role="alert">
          {t('access.form_failed')} — {loadError}
        </div>
      ) : !form ? (
        <p className="muted">
          <Loader2 size={14} className="spin" /> {t('access.loading_form')}
        </p>
      ) : (
        <form id={formId} onSubmit={submit} className="access-form">
          <label className="field">
            <span>
              {t('access.reason')}
              {reasonRequired && <span className="access-required" aria-hidden="true"> *</span>}
            </span>
            <textarea rows={3} value={reason} onChange={(e) => setReason(e.target.value)} required={reasonRequired} autoFocus aria-label={t('access.reason')} />
          </label>
          <div className="form-grid">
            <label className="field">
              <span>{t('access.from')}</span>
              {/* Never empty: an empty datetime-local shows today's date greyed out. */}
              <input type="datetime-local" value={period.from} onChange={(e) => e.target.value && setPeriod((p) => ({ ...p, from: e.target.value }))} aria-label={t('access.from')} />
            </label>
            <label className="field">
              <span>{t('access.to')}</span>
              <input type="datetime-local" value={period.to} onChange={(e) => e.target.value && setPeriod((p) => ({ ...p, to: e.target.value }))} aria-label={t('access.to')} />
            </label>
          </div>
          {badPeriod && <p className="access-invalid">{badPeriod}</p>}
          {form.multiple && (
            <label className="check">
              <input type="checkbox" checked={multiple} onChange={(e) => setMultiple(e.target.checked)} />
              {t('access.multiple')}
            </label>
          )}
          {form.ticketingSystems.length > 0 && (
            <div className="form-grid">
              <label className="field">
                <span>{t('access.ticketing_system')}</span>
                <select value={ticketingSystem} onChange={(e) => setTicketingSystem(e.target.value)}>
                  {form.ticketingSystems.map((s) => (
                    <option key={s} value={s}>
                      {s}
                    </option>
                  ))}
                </select>
              </label>
              <label className="field">
                <span>{t('access.ticket_id')}</span>
                <input value={ticketId} onChange={(e) => setTicketId(e.target.value)} spellCheck={false} />
              </label>
            </div>
          )}
          {questions.map((f) => (
            <FieldInput key={f.key} f={f} value={values[f.key] ?? ''} onChange={(v) => setValues((m) => ({ ...m, [f.key]: v }))} />
          ))}
          {missing && <p className="access-invalid">{t('access.field_required', { name: missing.title || missing.key })}</p>}
          {error && (
            <div className="alert error" role="alert">
              {error}
            </div>
          )}
        </form>
      )}
    </Modal>
  );
}

/** Justification of a PSM connection with a ticket (assets with ticketing systems). */
export function JustificationDialog({
  conn,
  onDone,
}: {
  conn: Connection;
  onDone: (v: { reason: string; ticketingSystem: string; ticketId: string } | null) => void;
}) {
  const systems = conn.ticketingSystems ?? [];
  const [reason, setReason] = useState('');
  const [system, setSystem] = useState(systems[0] ?? '');
  const [ticketId, setTicketId] = useState('');
  const invalid = conn.requireReason && !reason.trim();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!invalid) onDone({ reason: reason.trim(), ticketingSystem: ticketId.trim() ? system : '', ticketId: ticketId.trim() });
  };
  const formId = `psm-justification-${conn.id}`;
  return (
    <Modal
      size="sm"
      title={t('app.psm_reason_title', { name: conn.name })}
      onClose={() => onDone(null)}
      footer={
        <>
          <button type="button" className="btn" onClick={() => onDone(null)}>
            {t('common.cancel')}
          </button>
          <button type="submit" form={formId} className="btn primary" disabled={invalid}>
            {t('common.open_session')}
          </button>
        </>
      }
    >
      <form id={formId} onSubmit={submit}>
        <label className="field">
          <span>
            {t('app.psm_reason_label')}
            {conn.requireReason && <span className="access-required" aria-hidden="true"> *</span>}
          </span>
          <input value={reason} onChange={(e) => setReason(e.target.value)} autoFocus spellCheck={false} />
        </label>
        <label className="field">
          <span>{t('access.ticketing_system')}</span>
          <select value={system} onChange={(e) => setSystem(e.target.value)}>
            {systems.map((s) => (
              <option key={s} value={s}>
                {s}
              </option>
            ))}
          </select>
        </label>
        <label className="field">
          <span>{t('access.ticket_id')}</span>
          <input value={ticketId} onChange={(e) => setTicketId(e.target.value)} spellCheck={false} />
        </label>
      </form>
    </Modal>
  );
}
