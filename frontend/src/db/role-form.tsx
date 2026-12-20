// What the role editor (PostgreSQL) and the account editor (MySQL / Oracle)
// share: loading the role, the edited definition, the save through the SQL
// preview (create_role / alter_role: the engine emits only the differences),
// and the inner tab around the form.
import { ReactNode, useState } from 'react';
import { Loader2, RefreshCw, Save } from 'lucide-react';
import { t } from '../i18n';
import { dbapi, Operation, Role, RoleDef, roleKey } from './dbapi';
import { list } from './explorer-model';
import { SqlPreview } from './SqlPreview';
import { useLoad } from './useLoad';
import './explorer.css';

export interface RoleEditorProps {
  tabId: string;
  /** Role edited (its roleKey); null creates a role. */
  role: string | null;
  /** Database used to run the statements. */
  db: string;
  active: boolean;
  /** After a successful creation / modification (name of the role). */
  onSaved: (name: string) => void;
  onOpenConsole: (db: string, sql: string) => void;
}

interface RoleFormOptions {
  /** Definition of a new role. */
  blank: () => RoleDef;
  /** Definition of an existing role. */
  toDef: (r: Role) => RoleDef;
  /** Name reported to onSaved. */
  savedName: (r: RoleDef) => string;
  /** The edited role was (re)loaded. */
  onLoaded?: (d: RoleDef) => void;
}

/** State of a role editor: the server's roles, the edited definition and its save. */
export function useRoleForm(p: RoleEditorProps, o: RoleFormOptions) {
  const { tabId, role } = p;
  const creating = role === null;
  const [roles, setRoles] = useState<Role[]>([]);
  const [original, setOriginal] = useState<RoleDef | null>(null);
  const [def, setDef] = useState<RoleDef>(o.blank);
  const [confirm, setConfirm] = useState('');
  const [op, setOp] = useState<Operation | null>(null);

  const load = useLoad(
    () => dbapi.roles(tabId),
    [tabId, role],
    (r) => {
      const all = list(r);
      setRoles(all);
      if (creating) return;
      const found = all.find((x) => roleKey(x) === role);
      if (!found) {
        load.setError(t('db.role_no_longer_exists', { name: role }));
        return;
      }
      const d = o.toDef(found);
      setOriginal(d);
      setDef(d);
      o.onLoaded?.(d);
    },
  );

  const set = <K extends keyof RoleDef>(k: K, v: RoleDef[K]) => setDef((d) => ({ ...d, [k]: v }));
  const passwordMismatch = def.password !== confirm;
  const dirty = creating || !original || JSON.stringify({ ...def, password: '' }) !== JSON.stringify({ ...original, password: '' }) || !!def.password;
  /** Named, passwords matching, changed and loaded without error. */
  const canSave = !!def.name.trim() && !passwordMismatch && dirty && !load.error;

  /** Opens the SQL preview of the role (name: the role altered). */
  const submit = (r: RoleDef, name = r.name) => setOp({ kind: creating ? 'create_role' : 'alter_role', role: r, name });

  const saved = (done: Operation) => {
    setDef((d) => ({ ...d, password: '' }));
    setConfirm('');
    p.onSaved(done.role ? o.savedName(done.role) : '');
    if (!creating) load.reload();
  };

  return { creating, roles, original, def, set, confirm, setConfirm, passwordMismatch, canSave, submit, op, setOp, saved, load };
}

export type RoleForm = ReturnType<typeof useRoleForm>;

/** The inner tab of a role editor: toolbar (title, reload, save), the form once loaded, the SQL preview. */
export function RoleFormShell({
  p,
  form,
  icon,
  title,
  canSave,
  onSave,
  previewTitle,
  children,
}: {
  p: RoleEditorProps;
  form: RoleForm;
  icon: ReactNode;
  title: string;
  canSave: boolean;
  onSave: () => void;
  previewTitle: string;
  children: ReactNode;
}) {
  const { creating, load, op } = form;
  return (
    <div className="db-view" style={{ display: p.active ? 'flex' : 'none' }}>
      <div className="db-view-toolbar">
        {icon}
        <strong>{title}</strong>
        <span className="spacer" />
        {!creating && (
          <button className="icon-btn small" title={t('db.reload')} onClick={load.reload}>
            <RefreshCw size={14} />
          </button>
        )}
        <button className="btn small primary" disabled={!canSave || load.loading} onClick={onSave}>
          <Save size={13} /> {creating ? t('db.create') : t('db.apply')}
        </button>
      </div>
      {load.loading ? (
        <div className="db-view-empty"><Loader2 size={18} className="spin" /> {t('db.loading')}</div>
      ) : load.error ? (
        <div className="db-view-body"><div className="db-error-box">{load.error}</div></div>
      ) : (
        <div className="db-view-body">
          <div className="db-role-form">{children}</div>
        </div>
      )}
      {op && (
        <SqlPreview
          tabId={p.tabId}
          db={p.db}
          op={op}
          title={previewTitle}
          onClose={() => form.setOp(null)}
          onDone={() => form.saved(op)}
          onOpenConsole={p.onOpenConsole}
        />
      )}
    </div>
  );
}
