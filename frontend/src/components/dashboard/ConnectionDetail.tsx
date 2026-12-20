// Detail of a connection in the home tab: open, menu, progress, sessions, properties.
import { ReactNode } from 'react';
import { Play, RotateCw, ShieldCheck, Star, X } from 'lucide-react';
import { isDatabase } from '../../api';
import type { Connection } from '../../api';
import { accessGated, AccessNotices, AccessPrimaryButton } from '../../access/AccessParts';
import { needsAccessRequest } from '../../access/access';
import { componentName } from '../../psm/psmComponent';
import { PROTOCOLS } from '../../protocols';
import { t } from '../../i18n';
import { ConnectStepper } from '../ConnectStepper';
import { useConnProgress } from '../connectStages';
import { MenuButton } from '../ContextMenu';
import { IconButton } from '../IconButton';
import { accessLabel, defaultPort, ProtocolIcon, protocolLabel } from '../icons';
import { menu } from '../menu';
import { NetworkValue } from '../NetworkDialog';
import { DashboardProps, Section, SessionList, since } from './parts';

/** Failure of the last attempt to open a connection, with Retry. */
function ConnectError({
  c,
  message,
  onRetry,
  onDismiss,
  onRequest,
}: {
  c: Connection;
  message: string;
  onRetry: () => void;
  onDismiss: () => void;
  onRequest?: () => void;
}) {
  return (
    <div className="inline-banner" role="alert">
      <span className="inline-banner-text">
        <strong>{t('app.unable_to_connect_to', { name: c.name })}</strong>
        {message}
      </span>
      <button type="button" className="btn small" onClick={onRetry}>
        <RotateCw size={14} /> {t('common.retry')}
      </button>
      {/* The platform asks for an approval (vaulted accounts are not gated: it may be for the password only). */}
      {onRequest && (
        <button type="button" className="btn small" onClick={onRequest}>
          <ShieldCheck size={14} /> {t('access.request_access')}
        </button>
      )}
      <IconButton small icon={<X size={14} />} label={t('common.close')} onClick={onDismiss} />
    </div>
  );
}

type Prop = [label: string, value: ReactNode, mono?: boolean];

/** Sectioned key / value list; empty values (and empty sections) are left out. */
function Properties({ sections }: { sections: [string, Prop[]][] }) {
  return (
    <div className="props">
      {sections.map(([title, props]) => {
        const shown = props.filter(([, v]) => v !== undefined && v !== '' && v !== 0);
        if (!shown.length) return null;
        return (
          <section key={title}>
            <h3 className="section-title">{title}</h3>
            <dl className="kv">
              {shown.map(([label, value, mono]) => (
                <div key={label} className="kv-row">
                  <dt>{label}</dt>
                  <dd className={mono ? 'mono' : ''}>{value}</dd>
                </div>
              ))}
            </dl>
          </section>
        );
      })}
    </div>
  );
}

/** Key / value rows of a connection's detail, by section (empty values are left out when shown). */
function connectionProperties(c: Connection, onSetNetwork?: (c: Connection) => void): [string, Prop[]][] {
  return [
    [
      t('common.general'),
      [
        [t('dashboard.host'), c.address, true],
        [t('common.port'), c.port || (defaultPort(c.protocol) ? t('dashboard.default', { port: defaultPort(c.protocol) }) : '')],
        [t('common.description'), c.description],
      ],
    ],
    [
      t('dashboard.credentials'),
      [
        [t('common.target_account'), c.targetUser || (c.accessMethod === 'zsp' ? t('dashboard.ephemeral_account_zsp') : ''), true],
        [t('common.domain'), c.domain],
        [t('dashboard.access_method'), c.accessMethod ? accessLabel(c) : ''],
        [
          t('dashboard.authentication'),
          c.protocol === 'rdp'
            ? t('dashboard.pam_mfa_caching_password')
            : isDatabase(c.protocol)
              ? t('dashboard.database_mfa_caching_token')
              : c.protocol === 'psm'
                ? t('dashboard.psm_html5_gateway')
                : t('dashboard.pam_mfa_caching_ssh'),
        ],
      ],
    ],
    [
      t('dashboard.pam_section'),
      [
        [t('dashboard.source'), c.source === 'pam' ? t('dashboard.pam_portal') : t('common.local_entry')],
        [t('dashboard.platform'), c.platformId || c.platformType || c.osType],
        [t('dashboard.psm_components'), c.psmComponents?.map(componentName).join(', ')],
        [t('dashboard.network'), PROTOCOLS[c.protocol]?.networks ? <NetworkValue c={c} onEdit={onSetNetwork} /> : c.networkName],
        [t('dashboard.last_opened'), c.lastUsed ? since(c.lastUsed) : ''],
      ],
    ],
  
  ];
}

export default function ConnectionDetail({ c, p }: { c: Connection; p: DashboardProps }) {
  const busy = p.connecting.has(c.id);
  const error = p.errors[c.id];
  const progress = useConnProgress(c.id);
  const own = p.tabs.filter((x) => x.connectionId === c.id);
  const external = p.sessions.filter((x) => x.connectionId === c.id);
  return (
    <div className="dashboard detail">
      <div className="detail-head">
        <ProtocolIcon protocol={c.protocol} size={20} box={40} />
        <div className="detail-title">
          <h2>
            {c.name}
            {c.favorite && <Star size={16} className="fav-fill" aria-label={t('common.favourite')} />}
          </h2>
          <div className="muted">
            {protocolLabel(c.protocol)} · {c.address}
            {c.port ? `:${c.port}` : ''}
          </div>
        </div>
      </div>

      <div className="detail-actions">
        {/* An approval is required first: "Request access" replaces Open (kept in the menu). */}
        {p.access && accessGated(c, p.access) ? (
          <AccessPrimaryButton c={c} a={p.access} />
        ) : (
          <button type="button" className="btn primary" disabled={busy} onClick={() => p.onConnect(c)}>
            <Play size={16} /> {busy ? t('dashboard.connecting') : t('common.open')}
          </button>
        )}
        <MenuButton
          className="btn icon-only"
          label={t('dashboard.more_actions')}
          items={() => menu(accessGated(c, p.access) && { label: t('common.open_session'), icon: <Play size={14} />, disabled: busy, onClick: () => p.onConnect(c) }, ...p.menuFor(c))}
          align="start"
        />
      </div>

      {p.access && <AccessNotices c={c} a={p.access} />}

      {/* Steps of the connection being opened (or of its failure, explained below). */}
      {(busy || (error && progress?.error)) && (
        <div className="detail-progress">
          <ConnectStepper progress={progress} kind={c.protocol === 'rdp' || c.protocol === 'ssh' || c.protocol === 'psm' ? c.protocol : 'db'} />
        </div>
      )}

      {error && (
        <ConnectError
          c={c}
          message={error}
          onRetry={() => p.onConnect(c)}
          onDismiss={() => p.onDismissError(c.id)}
          onRequest={p.access && needsAccessRequest(c) ? () => p.access?.request(c) : undefined}
        />
      )}

      {(own.length > 0 || external.length > 0) && (
        <Section title={t('dashboard.active_sessions')} count={own.length + external.length}>
          <SessionList tabs={own} sessions={external} p={p} />
        </Section>
      )}

      <Properties sections={connectionProperties(c, p.onSetNetwork)} />
    </div>
  );
}
