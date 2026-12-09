// PAM network of a connection, chosen on this computer (the platform's
// network of a target can only be changed by its administration).
import { FormEvent, useEffect, useId, useState } from 'react';
import { Loader2, Pencil } from 'lucide-react';
import { api, errorMessage } from '../api';
import type { Connection, PamNetwork } from '../api';
import { t } from '../i18n';
import { IconButton } from './IconButton';
import { Modal } from './Modal';

/** Whether the network of a connection can be chosen here: not for a portal network, nor Oracle (unknown format). */
export const canSetNetwork = (c: Connection) => c.protocol !== 'oracle' && c.protocol !== 'psm' && !(c.source === 'pam' && c.networkSource === 'portal');

/** Where the network of a connection comes from, as shown to the user ("" without network). */
export function networkSourceLabel(c: Connection): string {
  switch (c.networkSource) {
    case 'portal':
      return c.source === 'local' ? t('network.from_entry') : t('network.from_portal');
    case 'override':
      return t('network.from_override');
    case 'default':
      return t('network.from_default');
    default:
      return '';
  }
}

/** Value of the "Network" row of the connection detail: network, source, edit button. */
export function NetworkValue({ c, onEdit }: { c: Connection; onEdit?: (c: Connection) => void }) {
  const source = networkSourceLabel(c);
  return (
    <span className="kv-network">
      {c.networkName ? <span className="mono">{c.networkName}</span> : <span className="muted">{t('network.none')}</span>}
      {source && <span className="muted">· {source}</span>}
      {onEdit && canSetNetwork(c) && <IconButton small icon={<Pencil size={12} />} label={t('network.edit')} onClick={() => onEdit(c)} />}
    </span>
  );
}

const OTHER = '\u0000other';

/**
 * Network chooser: the tenant's networks in a list (with "None" and "Other…"),
 * or a text field when the platform refuses the list (end users) or has none.
 */
export function NetworkField({ tenant, value, onChange, label, autoFocus }: { tenant: string; value: string; onChange: (v: string) => void; label: string; autoFocus?: boolean }) {
  const [networks, setNetworks] = useState<PamNetwork[] | null>(null);
  const [unavailable, setUnavailable] = useState(false);
  const [typing, setTyping] = useState(false);
  const id = useId();

  useEffect(() => {
    let alive = true;
    setNetworks(null);
    setUnavailable(false);
    api
      .listNetworks(tenant)
      .then((l) => {
        if (!alive) return;
        setNetworks(l);
        setUnavailable(l.length === 0);
      })
      .catch(() => {
        if (!alive) return;
        setNetworks([]);
        setUnavailable(true);
      });
    return () => {
      alive = false;
    };
  }, [tenant]);

  if (networks === null) {
    return (
      <div className="field">
        <span>{label}</span>
        <span className="muted" role="status">
          <Loader2 size={14} className="spin" /> {t('network.loading')}
        </span>
      </div>
    );
  }

  if (unavailable || typing) {
    return (
      <label className="field">
        <span>{label}</span>
        <input id={id} autoFocus={autoFocus || typing} className="mono" value={value} onChange={(e) => onChange(e.target.value)} placeholder={t('network.name_placeholder')} spellCheck={false} />
        {unavailable && <span className="hint">{t('network.list_unavailable')}</span>}
      </label>
    );
  }

  const known = value === '' || networks.some((n) => n.name === value);
  return (
    <label className="field">
      <span>{label}</span>
      <select
        autoFocus={autoFocus}
        value={value}
        onChange={(e) => {
          if (e.target.value === OTHER) setTyping(true);
          else onChange(e.target.value);
        }}
      >
        <option value="">{t('network.none')}</option>
        {networks.map((n) => (
          <option key={n.id || n.name} value={n.name}>
            {n.pools.length ? `${n.name} (${n.pools.join(', ')})` : n.name}
          </option>
        ))}
        {!known && <option value={value}>{value}</option>}
        <option value={OTHER}>{t('network.other')}</option>
      </select>
    </label>
  );
}

/** Dialog choosing the network of a connection (saved on this computer only). */
export default function NetworkDialog({ conn, onClose, onSaved }: { conn: Connection; onClose: () => void; onSaved: () => void }) {
  // The tenant default is not the connection's own choice: "None" keeps it.
  const [value, setValue] = useState(conn.networkSource === 'default' ? '' : conn.networkName);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const formId = useId();

  const save = async (ev?: FormEvent) => {
    ev?.preventDefault();
    if (busy) return;
    setBusy(true);
    setError('');
    try {
      await api.setNetworkOverride(conn.id, value.trim());
      onSaved();
    } catch (e) {
      setError(errorMessage(e));
      setBusy(false);
    }
  };

  return (
    <Modal
      size="sm"
      title={t('network.dialog_title', { name: conn.name })}
      onClose={onClose}
      footer={
        <>
          <span className="spacer" />
          <button type="button" className="btn" onClick={onClose}>{t('common.cancel')}</button>
          <button type="submit" form={formId} className="btn primary" disabled={busy}>
            {busy && <Loader2 size={16} className="spin" />} {t('dialogs.save')}
          </button>
        </>
      }
    >
      <form
        id={formId}
        onSubmit={save}
        onKeyDown={(ev) => {
          // Enter in the name field saves (implicit submission does not reach the footer button everywhere).
          if (ev.key === 'Enter' && (ev.target as HTMLElement).tagName === 'INPUT' && !ev.nativeEvent.isComposing) {
            ev.preventDefault();
            save();
          }
        }}
      >
        <NetworkField tenant={conn.tenant} value={value} onChange={setValue} label={t('network.network')} autoFocus />
        {conn.networkSource === 'default' && <p className="hint">{t('network.default_applies', { network: conn.networkName })}</p>}
        <p className="hint">{conn.source === 'local' ? t('network.entry_hint') : t('network.local_only_hint')}</p>
        {error && <div className="alert error">{error}</div>}
      </form>
    </Modal>
  );
}
