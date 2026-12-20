// PostgreSQL role editor (inner tab of a database tab): creation and edition
// of a role (attributes, memberships, validity), on the shared role form.
import { useMemo, useState } from 'react';
import { Search, Shield, User, Users } from 'lucide-react';
import { t } from '../i18n';
import { Role, RoleDef } from './dbapi';
import { list } from './explorer-model';
import { RoleEditorProps, RoleFormShell, useRoleForm } from './role-form';

export type { RoleEditorProps } from './role-form';

const blankRole = (): RoleDef => ({
  name: '',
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
});

const toDef = (r: Role): RoleDef => ({
  name: r.name,
  login: r.login,
  superuser: r.superuser,
  createDb: r.createDb,
  createRole: r.createRole,
  inherit: r.inherit,
  replication: r.replication,
  bypassRls: r.bypassRls,
  connLimit: r.connLimit,
  validUntil: r.validUntil || '',
  password: '',
  memberOf: list(r.memberOf).slice().sort(),
  comment: r.comment || '',
});

const pad = (n: number) => String(n).padStart(2, '0');

/** RFC 3339 → value of a datetime-local input ('' if empty or not a date). */
function toLocalInput(v: string): string {
  if (!v) return '';
  const d = new Date(v);
  if (isNaN(d.getTime())) return '';
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** Value of a datetime-local input → RFC 3339. */
function fromLocalInput(v: string): string {
  if (!v) return '';
  const d = new Date(v);
  return isNaN(d.getTime()) ? '' : d.toISOString();
}

export default function RoleEditor(p: RoleEditorProps) {
  const { role } = p;
  const [validLocal, setValidLocal] = useState('');
  const [memberFilter, setMemberFilter] = useState('');
  const [showSystem, setShowSystem] = useState(false);
  const form = useRoleForm(p, { blank: blankRole, toDef, savedName: (r) => r.name || '', onLoaded: (d) => setValidLocal(toLocalInput(d.validUntil)) });
  const { roles, original, def, set, confirm, setConfirm, passwordMismatch } = form;
  // Here too, so that TypeScript narrows `role` in the titles.
  const creating = role === null;

  const candidates = useMemo(
    () =>
      roles
        .filter((r) => r.name !== def.name || creating)
        .filter((r) => showSystem || !r.system || def.memberOf.includes(r.name))
        .filter((r) => !memberFilter || r.name.toLowerCase().includes(memberFilter.toLowerCase()))
        .sort((a, b) => a.name.localeCompare(b.name)),
    [roles, def.name, def.memberOf, creating, showSystem, memberFilter],
  );

  const save = () => {
    // Keep the server's text when the date was not changed (no spurious ALTER).
    const validUntil = original && validLocal === toLocalInput(original.validUntil) ? original.validUntil : fromLocalInput(validLocal);
    form.submit({ ...def, name: def.name.trim(), validUntil, memberOf: [...def.memberOf].sort() });
  };

  const toggleMember = (name: string) =>
    set('memberOf', def.memberOf.includes(name) ? def.memberOf.filter((x) => x !== name) : [...def.memberOf, name]);

  const flag = (k: 'login' | 'superuser' | 'createDb' | 'createRole' | 'inherit' | 'replication' | 'bypassRls', label: string, hint: string) => (
    <label className="check db-role-flag" title={hint}>
      <input type="checkbox" checked={def[k]} onChange={(e) => set(k, e.target.checked)} />
      <span>{label}</span>
    </label>
  );

  return (
    <RoleFormShell
      p={p}
      form={form}
      icon={def.login ? <User size={15} className="db-ico-role" /> : <Users size={15} className="db-ico-group" />}
      title={creating ? t('db.new_role') : t('db.role_2', { name: role })}
      canSave={form.canSave}
      onSave={save}
      previewTitle={creating ? t('db.create_role') : t('db.modify_role')}
    >
      <section>
        <h4>{t('db.identity')}</h4>
        <label className="field">
          <span>{t('common.name')}</span>
          <input value={def.name} disabled={!creating} autoFocus={creating} onChange={(e) => set('name', e.target.value)} spellCheck={false} />
        </label>
        {!creating && <p className="hint">{t('db.to_rename_role_use')}</p>}
        <div className="form-grid">
          <label className="field">
            <span>{creating ? t('common.password') : t('common.new_password')}</span>
            <input type="password" value={def.password} autoComplete="new-password" placeholder={creating ? t('db.none') : t('db.unchanged')} onChange={(e) => set('password', e.target.value)} />
          </label>
          <label className="field">
            <span>{t('db.confirmation')}</span>
            <input type="password" value={confirm} autoComplete="new-password" onChange={(e) => setConfirm(e.target.value)} className={passwordMismatch ? 'invalid' : ''} />
          </label>
        </div>
        {passwordMismatch && <p className="hint db-hint-error">{t('db.passwords_do_not_match')}</p>}
        <div className="form-grid">
          <label className="field">
            <span>{t('db.connection_limit_1_unlimited')}</span>
            <input type="number" min={-1} value={def.connLimit} onChange={(e) => set('connLimit', e.target.value === '' ? -1 : Math.max(-1, parseInt(e.target.value, 10) || 0))} />
          </label>
          <div className="field">
            <span>{t('db.valid_until')}</span>
            {/* An empty datetime-local shows today's date greyed in WebKit: hidden when there is no limit. */}
            <label className="check">
              <input
                type="checkbox"
                checked={!validLocal}
                onChange={(e) => setValidLocal(e.target.checked ? '' : toLocalInput(new Date(Date.now() + 90 * 86400e3).toISOString()))}
              />{' '}
              {t('db.no_expiry_date')}
            </label>
            {validLocal && <input type="datetime-local" value={validLocal} onChange={(e) => setValidLocal(e.target.value)} />}
          </div>
        </div>
        <label className="field">
          <span>{t('db.comment')}</span>
          <textarea rows={2} value={def.comment} onChange={(e) => set('comment', e.target.value)} />
        </label>
      </section>

      <section>
        <h4>{t('db.attributes')}</h4>
        <div className="db-role-flags">
          {flag('login', t('db.can_login_login'), t('db.role_can_log_in'))}
          {flag('inherit', t('db.inherit_privileges_inherit'), t('db.role_has_privileges_roles'))}
          {flag('createDb', t('db.create_databases_createdb'), t('db.role_can_create_databases'))}
          {flag('createRole', t('db.create_roles_createrole'), t('db.role_can_create_alter'))}
          {flag('replication', t('db.replication_replication'), t('db.role_can_initiate_streaming'))}
          {flag('bypassRls', t('db.bypass_row_level_security'), t('db.row_level_security_policies'))}
          {flag('superuser', t('db.superuser_superuser'), t('db.role_bypasses_all_permission'))}
        </div>
        {def.superuser && (
          <p className="hint db-hint-warn">
            <Shield size={12} /> {t('db.superuser_has_all_privileges')}
          </p>
        )}

        <h4>{t('db.member')}</h4>
        <div className="db-member-tools">
          <div className="db-search small">
            <Search size={13} />
            <input value={memberFilter} placeholder={t('db.filter')} onChange={(e) => setMemberFilter(e.target.value)} spellCheck={false} />
          </div>
          <label className="check db-inline-check">
            <input type="checkbox" checked={showSystem} onChange={(e) => setShowSystem(e.target.checked)} />
            {t('db.system_roles')}
          </label>
        </div>
        <div className="db-multi tall">
          {candidates.length === 0 && <div className="muted db-multi-empty">{t('db.no_roles')}</div>}
          {candidates.map((r) => (
            <label key={r.name} className={`db-multi-item ${def.memberOf.includes(r.name) ? 'on' : ''}`}>
              <input type="checkbox" checked={def.memberOf.includes(r.name)} onChange={() => toggleMember(r.name)} />
              {r.login ? <User size={13} className="db-ico-role" /> : <Users size={13} className="db-ico-group" />}
              <span>{r.name}</span>
            </label>
          ))}
        </div>
        {!creating && list(roles.find((r) => r.name === role)?.members).length > 0 && (
          <p className="hint">
            {t('db.members', { names: list(roles.find((r) => r.name === role)?.members).join(', ') })}
          </p>
        )}
      </section>
    </RoleFormShell>
  );
}
