// Role editor (inner tab of a database tab): creation and edition of a role,
// through the SQL preview (create_role / alter_role; the engine emits only
// the differences for alter_role).
import { useEffect, useMemo, useState } from 'react';
import { Loader2, RefreshCw, Save, Search, Shield, User, Users } from 'lucide-react';
import { errorMessage } from '../api';
import { t } from '../i18n';
import { dbapi, Operation, Role, RoleDef } from './dbapi';
import { list } from './explorer-model';
import { SqlPreview } from './AdminDialogs';
import './explorer.css';

export interface RoleEditorProps {
  tabId: string;
  /** Role edited; null creates a role. */
  role: string | null;
  /** Database used to run the statements. */
  db: string;
  active: boolean;
  /** After a successful creation / modification (name of the role). */
  onSaved: (name: string) => void;
  onOpenConsole: (db: string, sql: string) => void;
}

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

export default function RoleEditor({ tabId, role, db, active, onSaved, onOpenConsole }: RoleEditorProps) {
  const creating = role === null;
  const [roles, setRoles] = useState<Role[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [original, setOriginal] = useState<RoleDef | null>(null);
  const [def, setDef] = useState<RoleDef>(blankRole());
  const [confirm, setConfirm] = useState('');
  const [validLocal, setValidLocal] = useState('');
  const [memberFilter, setMemberFilter] = useState('');
  const [showSystem, setShowSystem] = useState(false);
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
        setRoles(all);
        if (!creating) {
          const found = all.find((x) => x.name === role);
          if (!found) {
            setError(t('Le rôle « {name} » n’existe plus.', { name: role }));
          } else {
            const d = toDef(found);
            setOriginal(d);
            setDef(d);
            setValidLocal(toLocalInput(d.validUntil));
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

  const candidates = useMemo(
    () =>
      roles
        .filter((r) => r.name !== def.name || creating)
        .filter((r) => showSystem || !r.system || def.memberOf.includes(r.name))
        .filter((r) => !memberFilter || r.name.toLowerCase().includes(memberFilter.toLowerCase()))
        .sort((a, b) => a.name.localeCompare(b.name)),
    [roles, def.name, def.memberOf, creating, showSystem, memberFilter],
  );

  const passwordMismatch = def.password !== confirm;
  const dirty = creating || !original || JSON.stringify({ ...def, password: '' }) !== JSON.stringify({ ...original, password: '' }) || !!def.password;
  const valid = !!def.name.trim() && !passwordMismatch && dirty && !error;

  const save = () => {
    // Keep the server's text when the date was not changed (no spurious ALTER).
    const validUntil = original && validLocal === toLocalInput(original.validUntil) ? original.validUntil : fromLocalInput(validLocal);
    const r: RoleDef = { ...def, name: def.name.trim(), validUntil, memberOf: [...def.memberOf].sort() };
    setOp({ kind: creating ? 'create_role' : 'alter_role', role: r, name: r.name });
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
    <div className="db-view" style={{ display: active ? 'flex' : 'none' }}>
      <div className="db-view-toolbar">
        {def.login ? <User size={15} className="db-ico-role" /> : <Users size={15} className="db-ico-group" />}
        <strong>{creating ? t('Nouveau rôle') : t('Rôle « {name} »', { name: role })}</strong>
        <span className="spacer" />
        {!creating && (
          <button className="icon-btn small" title={t('Recharger')} onClick={() => setReload((n) => n + 1)}>
            <RefreshCw size={14} />
          </button>
        )}
        <button className="btn small primary" disabled={!valid || loading} onClick={save}>
          <Save size={13} /> {creating ? t('Créer…') : t('Appliquer…')}
        </button>
      </div>
      {loading ? (
        <div className="db-view-empty"><Loader2 size={18} className="spin" /> {t('Chargement…')}</div>
      ) : error ? (
        <div className="db-view-body"><div className="db-error-box">{error}</div></div>
      ) : (
        <div className="db-view-body">
          <div className="db-role-form">
            <section>
              <h4>{t('Identité')}</h4>
              <label className="field">
                <span>{t('Nom')}</span>
                <input value={def.name} disabled={!creating} autoFocus={creating} onChange={(e) => set('name', e.target.value)} spellCheck={false} />
              </label>
              {!creating && <p className="hint">{t('Pour renommer le rôle, utilisez le menu contextuel de l’explorateur.')}</p>}
              <div className="form-grid">
                <label className="field">
                  <span>{creating ? t('Mot de passe') : t('Nouveau mot de passe')}</span>
                  <input type="password" value={def.password} autoComplete="new-password" placeholder={creating ? t('aucun') : t('inchangé')} onChange={(e) => set('password', e.target.value)} />
                </label>
                <label className="field">
                  <span>{t('Confirmation')}</span>
                  <input type="password" value={confirm} autoComplete="new-password" onChange={(e) => setConfirm(e.target.value)} className={passwordMismatch ? 'invalid' : ''} />
                </label>
              </div>
              {passwordMismatch && <p className="hint db-hint-error">{t('Les mots de passe ne correspondent pas.')}</p>}
              <div className="form-grid">
                <label className="field">
                  <span>{t('Limite de connexions (-1 = illimitée)')}</span>
                  <input type="number" min={-1} value={def.connLimit} onChange={(e) => set('connLimit', e.target.value === '' ? -1 : Math.max(-1, parseInt(e.target.value, 10) || 0))} />
                </label>
                <div className="field">
                  <span>{t('Valide jusqu’au')}</span>
                  {/* An empty datetime-local shows today's date greyed in WebKit: hidden when there is no limit. */}
                  <label className="check">
                    <input
                      type="checkbox"
                      checked={!validLocal}
                      onChange={(e) => setValidLocal(e.target.checked ? '' : toLocalInput(new Date(Date.now() + 90 * 86400e3).toISOString()))}
                    />{' '}
                    {t('Sans date d’expiration')}
                  </label>
                  {validLocal && <input type="datetime-local" value={validLocal} onChange={(e) => setValidLocal(e.target.value)} />}
                </div>
              </div>
              <label className="field">
                <span>{t('Commentaire')}</span>
                <textarea rows={2} value={def.comment} onChange={(e) => set('comment', e.target.value)} />
              </label>
            </section>

            <section>
              <h4>{t('Attributs')}</h4>
              <div className="db-role-flags">
                {flag('login', t('Connexion (LOGIN)'), t('Le rôle peut se connecter : c’est un utilisateur.'))}
                {flag('inherit', t('Hérite des privilèges (INHERIT)'), t('Le rôle dispose des privilèges des rôles dont il est membre.'))}
                {flag('createDb', t('Créer des bases (CREATEDB)'), t('Le rôle peut créer des bases de données.'))}
                {flag('createRole', t('Créer des rôles (CREATEROLE)'), t('Le rôle peut créer, modifier et supprimer des rôles.'))}
                {flag('replication', t('Réplication (REPLICATION)'), t('Le rôle peut lancer la réplication en continu.'))}
                {flag('bypassRls', t('Ignorer la sécurité des lignes (BYPASSRLS)'), t('Les politiques de sécurité au niveau des lignes ne s’appliquent pas au rôle.'))}
                {flag('superuser', t('Superutilisateur (SUPERUSER)'), t('Le rôle contourne toutes les vérifications de droits.'))}
              </div>
              {def.superuser && (
                <p className="hint db-hint-warn">
                  <Shield size={12} /> {t('Un superutilisateur a tous les droits sur le serveur.')}
                </p>
              )}

              <h4>{t('Membre de')}</h4>
              <div className="db-member-tools">
                <div className="db-search small">
                  <Search size={13} />
                  <input value={memberFilter} placeholder={t('Filtrer')} onChange={(e) => setMemberFilter(e.target.value)} spellCheck={false} />
                </div>
                <label className="check db-inline-check">
                  <input type="checkbox" checked={showSystem} onChange={(e) => setShowSystem(e.target.checked)} />
                  {t('Rôles système')}
                </label>
              </div>
              <div className="db-multi tall">
                {candidates.length === 0 && <div className="muted db-multi-empty">{t('Aucun rôle')}</div>}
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
                  {t('Membres : {names}', { names: list(roles.find((r) => r.name === role)?.members).join(', ') })}
                </p>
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
          title={creating ? t('Créer le rôle') : t('Modifier le rôle')}
          onClose={() => setOp(null)}
          onDone={() => {
            const name = op.role?.name || '';
            setDef((d) => ({ ...d, password: '' }));
            setConfirm('');
            onSaved(name);
            if (!creating) setReload((n) => n + 1);
          }}
          onOpenConsole={onOpenConsole}
        />
      )}
    </div>
  );
}
