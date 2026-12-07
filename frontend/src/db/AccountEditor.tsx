// MySQL / MariaDB and Oracle account editor (inner tab of a database tab),
// the counterpart of RoleEditor: 'user'@'host' (MySQL) or user / role
// (Oracle), password, lock, global privileges (ON *.*) or system privileges
// (Oracle) and granted roles, through the SQL preview (create_role /
// alter_role: the engine emits only the differences).
import { useEffect, useMemo, useState } from 'react';
import { Loader2, Lock, RefreshCw, Save, Search, Shield, User, Users } from 'lucide-react';
import { errorMessage } from '../api';
import { t } from '../i18n';
import { dbapi, Operation, Role, RoleDef, roleKey } from './dbapi';
import { list } from './explorer-model';
import { SqlPreview } from './AdminDialogs';
import type { RoleEditorProps } from './RoleEditor';
import { useDialect } from './dialect';
import './explorer.css';

/** Global privileges offered (ON *.*), by area. */
export const GLOBAL_PRIVILEGES: { group: string; privileges: string[] }[] = [
  { group: 'data', privileges: ['SELECT', 'INSERT', 'UPDATE', 'DELETE', 'LOCK TABLES', 'CREATE TEMPORARY TABLES'] },
  {
    group: 'structure',
    privileges: ['CREATE', 'DROP', 'ALTER', 'INDEX', 'REFERENCES', 'CREATE VIEW', 'SHOW VIEW', 'CREATE ROUTINE', 'ALTER ROUTINE', 'EXECUTE', 'TRIGGER', 'EVENT'],
  },
  {
    group: 'administration',
    privileges: ['CREATE USER', 'GRANT OPTION', 'SHOW DATABASES', 'PROCESS', 'RELOAD', 'FILE', 'REPLICATION CLIENT', 'REPLICATION SLAVE', 'SUPER', 'SHUTDOWN'],
  },
];

/** Oracle system privileges offered, by area. */
export const ORACLE_PRIVILEGES: { group: string; privileges: string[] }[] = [
  { group: 'data', privileges: ['CREATE SESSION', 'SELECT ANY TABLE', 'INSERT ANY TABLE', 'UPDATE ANY TABLE', 'DELETE ANY TABLE', 'EXECUTE ANY PROCEDURE', 'UNLIMITED TABLESPACE'] },
  {
    group: 'structure',
    privileges: ['CREATE TABLE', 'CREATE VIEW', 'CREATE MATERIALIZED VIEW', 'CREATE SEQUENCE', 'CREATE PROCEDURE', 'CREATE TRIGGER', 'CREATE TYPE', 'CREATE SYNONYM', 'CREATE ANY TABLE', 'ALTER ANY TABLE', 'DROP ANY TABLE'],
  },
  { group: 'administration', privileges: ['CREATE USER', 'ALTER USER', 'DROP USER', 'CREATE ROLE', 'GRANT ANY PRIVILEGE', 'GRANT ANY ROLE', 'ALTER SYSTEM', 'ALTER SESSION', 'SELECT ANY DICTIONARY'] },
];

const blank = (oracle = false): RoleDef => ({
  name: '',
  host: oracle ? '' : '%',
  login: true,
  superuser: false,
  createDb: false,
  createRole: false,
  inherit: true,
  replication: false,
  bypassRls: false,
  connLimit: -1,
  validUntil: '',
  password: '',
  memberOf: [],
  comment: '',
  privileges: [],
});

const toDef = (r: Role, oracle: boolean): RoleDef => ({
  ...blank(oracle),
  name: r.name,
  host: oracle ? '' : r.host || '%',
  login: r.login,
  superuser: r.superuser,
  // Oracle: the DBA role is the "superuser" check box.
  memberOf: list(r.memberOf).filter((x) => !(oracle && x === 'DBA')).sort(),
  privileges: list(r.privileges).slice().sort(),
  isRole: oracle ? r.isRole : undefined,
});

const groupLabel = (g: string) => (g === 'data' ? t('db.privileges_data') : g === 'structure' ? t('db.privileges_structure') : t('db.privileges_administration'));

export default function AccountEditor({ tabId, role, db, active, onSaved, onOpenConsole }: RoleEditorProps) {
  const creating = role === null;
  const oracle = useDialect() === 'oracle';
  const [accounts, setAccounts] = useState<Role[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [original, setOriginal] = useState<RoleDef | null>(null);
  const [def, setDef] = useState<RoleDef>(blank(oracle));
  const [confirm, setConfirm] = useState('');
  const [roleFilter, setRoleFilter] = useState('');
  const [op, setOp] = useState<Operation | null>(null);
  const [reload, setReload] = useState(0);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError('');
    dbapi
      .roles(tabId)
      .then((r) => {
        if (cancelled) return;
        const all = list(r);
        setAccounts(all);
        if (!creating) {
          const found = all.find((x) => roleKey(x) === role);
          if (!found) setError(t('db.role_no_longer_exists', { name: role }));
          else {
            const d = toDef(found, oracle);
            setOriginal(d);
            setDef(d);
          }
        }
        setLoading(false);
      })
      .catch((e) => {
        if (cancelled) return;
        setError(errorMessage(e));
        setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [tabId, role, reload]);

  const set = <K extends keyof RoleDef>(k: K, v: RoleDef[K]) => setDef((d) => ({ ...d, [k]: v }));
  const privileges = def.privileges || [];
  const togglePrivilege = (p: string) => set('privileges', privileges.includes(p) ? privileges.filter((x) => x !== p) : [...privileges, p].sort());
  const toggleRole = (k: string) => set('memberOf', def.memberOf.includes(k) ? def.memberOf.filter((x) => x !== k) : [...def.memberOf, k].sort());

  // Privileges of the server not in the offered list stay visible.
  const groups = oracle ? ORACLE_PRIVILEGES : GLOBAL_PRIVILEGES;
  const known = new Set(groups.flatMap((g) => g.privileges));
  const others = privileges.filter((p) => !known.has(p));

  const self = def.host ? `${def.name}@${def.host}` : def.name;
  const roles = useMemo(
    () =>
      accounts
        .filter((a) => (a.isRole || def.memberOf.includes(roleKey(a))) && roleKey(a) !== self && !(oracle && a.name === 'DBA'))
        .filter((a) => !roleFilter || roleKey(a).toLowerCase().includes(roleFilter.toLowerCase()))
        .sort((a, b) => roleKey(a).localeCompare(roleKey(b))),
    [accounts, def.memberOf, self, roleFilter],
  );

  const passwordMismatch = def.password !== confirm;
  const dirty = creating || !original || JSON.stringify({ ...def, password: '' }) !== JSON.stringify({ ...original, password: '' }) || !!def.password;
  // An Oracle user is created with a password (a role may have none).
  const passwordMissing = oracle && creating && !def.isRole && !def.password;
  const valid = !!def.name.trim() && !passwordMismatch && !passwordMissing && dirty && !error;
  const isRole = oracle && !!def.isRole;

  const save = () => {
    const r: RoleDef = { ...def, name: def.name.trim(), host: oracle ? '' : (def.host || '%').trim(), memberOf: [...def.memberOf].sort() };
    if (isRole) r.login = false;
    setOp({ kind: creating ? 'create_role' : 'alter_role', role: r, name: creating ? r.name : role || r.name });
  };

  return (
    <div className="db-view" style={{ display: active ? 'flex' : 'none' }}>
      <div className="db-view-toolbar">
        {isRole ? <Users size={15} className="db-ico-group" /> : def.login ? <User size={15} className="db-ico-role" /> : <Lock size={15} className="db-ico-group" />}
        <strong>{creating ? (isRole ? t('db.new_role') : t('db.new_account')) : isRole ? t('db.role_name', { name: role }) : t('db.account', { name: role })}</strong>
        <span className="spacer" />
        {!creating && (
          <button className="icon-btn small" title={t('db.reload')} onClick={() => setReload((n) => n + 1)}>
            <RefreshCw size={14} />
          </button>
        )}
        <button className="btn small primary" disabled={!valid || loading} onClick={save}>
          <Save size={13} /> {creating ? t('db.create') : t('db.apply')}
        </button>
      </div>
      {loading ? (
        <div className="db-view-empty"><Loader2 size={18} className="spin" /> {t('db.loading')}</div>
      ) : error ? (
        <div className="db-view-body"><div className="db-error-box">{error}</div></div>
      ) : (
        <div className="db-view-body">
          <div className="db-role-form">
            <section>
              <h4>{t('db.identity')}</h4>
              {oracle && creating && (
                <div className="segmented db-role-kind">
                  <button className={!def.isRole ? 'on' : ''} onClick={() => set('isRole', false)}>
                    <User size={13} /> {t('db.user')}
                  </button>
                  <button className={def.isRole ? 'on' : ''} onClick={() => set('isRole', true)}>
                    <Users size={13} /> {t('db.role')}
                  </button>
                </div>
              )}
              <div className="form-grid">
                <label className="field">
                  <span>{isRole ? t('db.name') : t('db.user')}</span>
                  <input value={def.name} disabled={!creating} autoFocus={creating} onChange={(e) => set('name', e.target.value)} spellCheck={false} />
                </label>
                {!oracle && (
                  <label className="field">
                    <span>{t('db.host')}</span>
                    <input value={def.host} disabled={!creating} placeholder="%" onChange={(e) => set('host', e.target.value)} spellCheck={false} />
                  </label>
                )}
              </div>
              {creating ? <p className="hint">{oracle ? t('db.oracle_name_hint') : t('db.host_hint')}</p> : <p className="hint">{t('db.to_rename_role_use')}</p>}
              <div className="form-grid">
                <label className="field">
                  <span>{creating ? t('common.password') : t('common.new_password')}</span>
                  <input type="password" value={def.password} autoComplete="new-password" placeholder={creating ? (passwordMissing ? t('db.required') : t('db.none')) : t('db.unchanged')} onChange={(e) => set('password', e.target.value)} />
                </label>
                <label className="field">
                  <span>{t('db.confirmation')}</span>
                  <input type="password" value={confirm} autoComplete="new-password" onChange={(e) => setConfirm(e.target.value)} className={passwordMismatch ? 'invalid' : ''} />
                </label>
              </div>
              {passwordMismatch && <p className="hint db-hint-error">{t('db.passwords_do_not_match')}</p>}
              {!isRole && (
                <label className="check db-role-flag" title={t('db.account_locked_hint')}>
                  <input type="checkbox" checked={!def.login} onChange={(e) => set('login', !e.target.checked)} />
                  <span>{t('db.account_locked')}</span>
                </label>
              )}
              <label className="check db-role-flag" title={oracle ? t('db.oracle_dba_hint') : t('db.all_privileges_hint')}>
                <input type="checkbox" checked={def.superuser} onChange={(e) => set('superuser', e.target.checked)} />
                <span>{oracle ? t('db.oracle_dba') : t('db.all_privileges')}</span>
              </label>
              {def.superuser && (
                <p className="hint db-hint-warn">
                  <Shield size={12} /> {t('db.all_privileges_warning')}
                </p>
              )}

              <h4>{t('db.granted_roles')}</h4>
              <div className="db-member-tools">
                <div className="db-search small">
                  <Search size={13} />
                  <input value={roleFilter} placeholder={t('db.filter')} onChange={(e) => setRoleFilter(e.target.value)} spellCheck={false} />
                </div>
              </div>
              <div className="db-multi">
                {roles.length === 0 && <div className="muted db-multi-empty">{t('db.no_roles')}</div>}
                {roles.map((a) => (
                  <label key={roleKey(a)} className={`db-multi-item ${def.memberOf.includes(roleKey(a)) ? 'on' : ''}`}>
                    <input type="checkbox" checked={def.memberOf.includes(roleKey(a))} onChange={() => toggleRole(roleKey(a))} />
                    <Users size={13} className="db-ico-group" />
                    <span>{roleKey(a)}</span>
                  </label>
                ))}
              </div>
            </section>

            <section>
              <h4>{oracle ? t('db.system_privileges') : t('db.global_privileges')}</h4>
              {def.superuser && !oracle ? (
                <p className="hint">{t('db.all_privileges_granted')}</p>
              ) : (
                <>
                  {groups.map((g) => (
                    <div key={g.group} className="db-priv-group">
                      <span className="muted">{groupLabel(g.group)}</span>
                      <div className="db-role-flags">
                        {g.privileges.map((p) => (
                          <label key={p} className="check db-role-flag">
                            <input type="checkbox" checked={privileges.includes(p)} onChange={() => togglePrivilege(p)} />
                            <span className="mono">{p}</span>
                          </label>
                        ))}
                      </div>
                    </div>
                  ))}
                  {others.length > 0 && (
                    <div className="db-priv-group">
                      <span className="muted">{t('db.privileges_other')}</span>
                      <div className="db-role-flags">
                        {others.map((p) => (
                          <label key={p} className="check db-role-flag">
                            <input type="checkbox" checked onChange={() => togglePrivilege(p)} />
                            <span className="mono">{p}</span>
                          </label>
                        ))}
                      </div>
                    </div>
                  )}
                  <p className="hint">{oracle ? t('db.oracle_privileges_hint') : t('db.privileges_hint')}</p>
                </>
              )}
            </section>
          </div>
        </div>
      )}
      {op && (
        <SqlPreview
          tabId={tabId}
          db={db}
          op={op}
          title={creating ? t('db.create_account') : t('db.modify_account')}
          onClose={() => setOp(null)}
          onDone={() => {
            const r = op.role;
            setDef((d) => ({ ...d, password: '' }));
            setConfirm('');
            onSaved(r ? (oracle ? r.name : `${r.name}@${r.host || '%'}`) : '');
            if (!creating) setReload((n) => n + 1);
          }}
          onOpenConsole={onOpenConsole}
        />
      )}
    </div>
  );
}
