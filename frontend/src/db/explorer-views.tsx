// Read-only views of the database tab: DDL of an object, properties of a table.
import { ReactNode, useEffect, useState } from 'react';
import { Check, Copy, FileCode, KeyRound, Link2, Loader2, RefreshCw, SquareTerminal, Table2 } from 'lucide-react';
import { api, errorMessage } from '../api';
import { t } from '../i18n';
import { dbapi, TableDetails } from './dbapi';
import { qualifiedFor, useDialect } from './dialect';
import { constraintKindLabel, list, relationKindLabel } from './explorer-model';
import './explorer.css';

function useCopied(): [boolean, (text: string) => void] {
  const [copied, setCopied] = useState(false);
  const copy = (text: string) => {
    api.copy(text);
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  };
  return [copied, copy];
}

// ---------------------------------------------------------------- DDL

export interface DdlViewProps {
  tabId: string;
  db: string;
  kind: string;
  schema: string;
  name: string;
  active: boolean;
  onOpenConsole: (db: string, sql: string) => void;
}

export function DdlView({ tabId, db, kind, schema, name, active, onOpenConsole }: DdlViewProps) {
  const [text, setText] = useState('');
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [reload, setReload] = useState(0);
  const [copied, copy] = useCopied();

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError('');
    dbapi
      .ddl(tabId, db, kind, schema, name)
      .then((s) => {
        if (cancelled) return;
        setText(s);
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
  }, [tabId, db, kind, schema, name, reload]);

  return (
    <div className="db-view" style={{ display: active ? 'flex' : 'none' }}>
      <div className="db-view-toolbar">
        <FileCode size={15} className="db-ico-ddl" />
        <strong className="db-view-title">{schema && schema !== name ? `${schema}.${name}` : name}</strong>
        <span className="muted db-view-sub">{t('db.ddl')} · {db}</span>
        <span className="spacer" />
        <button className="icon-btn small" title={t('db.reload')} onClick={() => setReload((n) => n + 1)}>
          <RefreshCw size={14} />
        </button>
        <button className="btn small" disabled={!text} onClick={() => copy(text)}>
          {copied ? <Check size={13} className="ok" /> : <Copy size={13} />} {t('common.copy')}
        </button>
        <button className="btn small" disabled={!text} onClick={() => onOpenConsole(db, text)}>
          <SquareTerminal size={13} /> {t('db.open_in_console')}
        </button>
      </div>
      {loading ? (
        <div className="db-view-empty"><Loader2 size={18} className="spin" /> {t('db.loading')}</div>
      ) : error ? (
        <div className="db-view-body"><div className="db-error-box">{error}</div></div>
      ) : (
        <pre className="db-ddl">{text || t('db.empty_ddl')}</pre>
      )}
    </div>
  );
}

// ---------------------------------------------------------------- properties

export interface PropertiesViewProps {
  tabId: string;
  db: string;
  schema: string;
  table: string;
  active: boolean;
  onOpenData: (details: TableDetails) => void;
  onOpenDdl: (kind: string) => void;
}

function Section({ title, count, children }: { title: string; count: number; children: ReactNode }) {
  return (
    <section className="db-props-section">
      <h4>
        {title} <span className="db-count">{count}</span>
      </h4>
      {count === 0 ? <div className="muted db-props-empty">{t('db.no_items')}</div> : <div className="db-props-table-wrap">{children}</div>}
    </section>
  );
}

const yes = (b: boolean) => (b ? <Check size={13} className="ok" /> : null);

export function PropertiesView({ tabId, db, schema, table, active, onOpenData, onOpenDdl }: PropertiesViewProps) {
  const dialect = useDialect();
  const [d, setD] = useState<TableDetails | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [reload, setReload] = useState(0);
  const [copied, copy] = useCopied();

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError('');
    dbapi
      .tableDetails(tabId, db, schema, table)
      .then((r) => {
        if (cancelled) return;
        setD(r);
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
  }, [tabId, db, schema, table, reload]);

  const pk = new Set(list(d?.primaryKey));
  const fkCols = new Set(list(d?.constraints).filter((c) => c.kind === 'foreign').flatMap((c) => list(c.columns)));
  const keys = list(d?.constraints).filter((c) => c.kind !== 'foreign');
  const fks = list(d?.constraints).filter((c) => c.kind === 'foreign');

  return (
    <div className="db-view" style={{ display: active ? 'flex' : 'none' }}>
      <div className="db-view-toolbar">
        <Table2 size={15} className="db-ico-table" />
        <strong className="db-view-title">{schema}.{table}</strong>
        <span className="muted db-view-sub">{d ? relationKindLabel(d.kind) : ''} · {db}</span>
        <span className="spacer" />
        <button className="icon-btn small" title={t('db.reload')} onClick={() => setReload((n) => n + 1)}>
          <RefreshCw size={14} />
        </button>
        <button className="btn small" onClick={() => copy(qualifiedFor(dialect, schema, table))}>
          {copied ? <Check size={13} className="ok" /> : <Copy size={13} />} {t('db.copy_name')}
        </button>
        <button className="btn small" disabled={!d} onClick={() => d && onOpenDdl(d.kind)}>
          <FileCode size={13} /> {t('db.ddl')}
        </button>
        <button className="btn small" disabled={!d || d.kind === 'sequence'} onClick={() => d && onOpenData(d)}>
          <Table2 size={13} /> {t('db.data')}
        </button>
      </div>
      {loading && !d ? (
        <div className="db-view-empty"><Loader2 size={18} className="spin" /> {t('db.loading')}</div>
      ) : error ? (
        <div className="db-view-body"><div className="db-error-box">{error}</div></div>
      ) : d ? (
        <div className="db-view-body db-props">
          {d.comment && <p className="db-props-comment">{d.comment}</p>}
          <Section title={t('db.columns')} count={list(d.columns).length}>
            <table className="db-props-table">
              <thead>
                <tr>
                  <th className="num">#</th>
                  <th>{t('common.name')}</th>
                  <th>{t('db.type')}</th>
                  <th>{t('db.null')}</th>
                  <th>{t('db.default')}</th>
                  <th>{t('db.comment')}</th>
                </tr>
              </thead>
              <tbody>
                {list(d.columns).map((c) => (
                  <tr key={c.name}>
                    <td className="num muted">{c.position}</td>
                    <td className="mono">
                      <span className="db-props-name">
                        {pk.has(c.name) && <KeyRound size={12} className="db-ico-pk" />}
                        {fkCols.has(c.name) && <Link2 size={12} className="db-ico-fk" />}
                        {c.name}
                      </span>
                    </td>
                    <td className="mono db-type">{c.type}</td>
                    <td>{yes(c.nullable)}</td>
                    <td className="mono">
                      {c.identity ? t('db.identity_3', { mode: c.identity }) : c.generated ? t('db.generated', { expr: c.default }) : c.default}
                    </td>
                    <td className="muted">{c.comment}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </Section>
          <Section title={t('db.keys_and_constraints')} count={keys.length}>
            <table className="db-props-table">
              <thead>
                <tr>
                  <th>{t('common.name')}</th>
                  <th>{t('db.type')}</th>
                  <th>{t('db.columns')}</th>
                  <th>{t('db.definition')}</th>
                </tr>
              </thead>
              <tbody>
                {keys.map((c) => (
                  <tr key={c.name}>
                    <td className="mono">{c.name}</td>
                    <td>{constraintKindLabel(c.kind)}</td>
                    <td className="mono">{list(c.columns).join(', ')}</td>
                    <td className="mono db-def">{c.definition}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </Section>
          <Section title={t('db.index')} count={list(d.indexes).length}>
            <table className="db-props-table">
              <thead>
                <tr>
                  <th>{t('common.name')}</th>
                  <th>{t('db.columns')}</th>
                  <th>{t('db.unique')}</th>
                  <th>{t('db.method')}</th>
                  <th>{t('db.definition')}</th>
                </tr>
              </thead>
              <tbody>
                {list(d.indexes).map((i) => (
                  <tr key={i.name}>
                    <td className="mono">{i.name}</td>
                    <td className="mono">{list(i.columns).join(', ')}</td>
                    <td>{yes(i.unique)}</td>
                    <td>{i.method}</td>
                    <td className="mono db-def">{i.definition}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </Section>
          <Section title={t('db.foreign_keys')} count={fks.length}>
            <table className="db-props-table">
              <thead>
                <tr>
                  <th>{t('common.name')}</th>
                  <th>{t('db.columns')}</th>
                  <th>{t('db.references')}</th>
                  <th>{t('db.definition')}</th>
                </tr>
              </thead>
              <tbody>
                {fks.map((c) => (
                  <tr key={c.name}>
                    <td className="mono">{c.name}</td>
                    <td className="mono">{list(c.columns).join(', ')}</td>
                    <td className="mono">
                      {c.refSchema}.{c.refTable}({list(c.refColumns).join(', ')})
                    </td>
                    <td className="mono db-def">{c.definition}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </Section>
          <Section title={t('db.triggers')} count={list(d.triggers).length}>
            <table className="db-props-table">
              <thead>
                <tr>
                  <th>{t('common.name')}</th>
                  <th>{t('db.enabled')}</th>
                  <th>{t('db.definition')}</th>
                </tr>
              </thead>
              <tbody>
                {list(d.triggers).map((tr) => (
                  <tr key={tr.name}>
                    <td className="mono">{tr.name}</td>
                    <td>{yes(tr.enabled)}</td>
                    <td className="mono db-def">{tr.definition}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </Section>
        </div>
      ) : null}
    </div>
  );
}
