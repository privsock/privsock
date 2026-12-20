// Page of an inner tab of a database tab: SQL console, data editor, DDL,
// table properties or role editor.
import type { DdlTarget } from './Explorer';
import type { RelationKind } from './dbapi';
import SqlConsole from './SqlConsole';
import DataEditor from './DataEditor';
import RoleEditor from './RoleEditor';
import AccountEditor from './AccountEditor';
import { DdlView, PropertiesView } from './explorer-views';
import { capsOf, useDialect } from './dialect';
import { ConsoleState, InnerTab } from './tab-state';

export interface InnerTabPageProps {
  tabId: string;
  tab: InnerTab;
  /** The current inner tab (shown). */
  shown: boolean;
  /** Shown and its database tab active: takes the focus. */
  active: boolean;
  dbNames: string[];
  /** Database of the role editors. */
  roleDb: string;
  /** Snapshot accessors of the consoles, by console ID. */
  consoleStates: Map<string, () => ConsoleState>;
  updateTab: (id: string, patch: (t: InnerTab) => InnerTab) => void;
  markDirty: (id: string, dirty: boolean) => void;
  onOpenConsole: (db: string, sql?: string) => void;
  onOpenData: (db: string, schema: string, table: string, relKind: RelationKind) => void;
  onOpenDdl: (target: DdlTarget) => void;
  /** A role editor saved its role (named `name`). */
  onRoleSaved: (tab: Extract<InnerTab, { kind: 'role' }>, name: string) => void;
}

export default function InnerTabPage({ tabId, tab: x, shown, active: on, dbNames, roleDb, consoleStates, updateTab, markDirty, onOpenConsole: openConsole, onOpenData: openData, onOpenDdl: openDdl, onRoleSaved }: InnerTabPageProps) {
  // Role editor of the dialect: PostgreSQL roles, MySQL / Oracle accounts.
  const Editor = capsOf(useDialect()).accounts ? AccountEditor : RoleEditor;
  return (
    <div className="db-page" style={{ display: shown ? 'flex' : 'none' }}>
      {x.kind === 'console' && (
        <SqlConsole
          tabId={tabId}
          consoleId={x.consoleId}
          db={x.db}
          databases={dbNames.includes(x.db) ? dbNames : [x.db, ...dbNames]}
          onDbChange={(db) => updateTab(x.id, (tab) => (tab.kind === 'console' ? { ...tab, db } : tab))}
          initialSql={x.initialSql}
          initialAutoCommit={x.autoCommit}
          initialTx={x.txStatus}
          stateRef={(get) => (get ? consoleStates.set(x.consoleId, get) : consoleStates.delete(x.consoleId))}
          active={on}
        />
      )}
      {x.kind === 'data' && (
        <DataEditor
          tabId={tabId}
          db={x.db}
          schema={x.schema}
          table={x.table}
          active={on}
          onOpenConsole={(sql) => openConsole(x.db, sql)}
          onDirty={(d) => markDirty(x.id, d)}
        />
      )}
      {x.kind === 'ddl' && <DdlView tabId={tabId} db={x.target.db} kind={x.target.kind} schema={x.target.schema} name={x.target.name} active onOpenConsole={openConsole} />}
      {x.kind === 'props' && (
        <PropertiesView
          tabId={tabId}
          db={x.db}
          schema={x.schema}
          table={x.table}
          active
          onOpenData={(d) => openData(x.db, d.schema, d.name, d.kind)}
          onOpenDdl={(kind) => openDdl({ db: x.db, kind, schema: x.schema, name: x.table })}
        />
      )}
      {x.kind === 'role' && <Editor tabId={tabId} role={x.role} db={roleDb} active onSaved={(name) => onRoleSaved(x, name)} onOpenConsole={openConsole} />}
    </div>
  );
}
