// State of the explorer's tree: the loaded nodes, their load state and errors,
// the expansion; loading (only the latest answer of a node applies), refresh
// and expansion.
import { useCallback, useEffect, useRef, useState } from 'react';
import { errorMessage } from '../api';
import { Database, dbapi, ServerInfo, TableDetails } from './dbapi';
import { Dialect } from './dialect';
import { Fetched, fetchChildren, serverNode } from './explorer-fetch';
import { DATABASES_ID, loadable, ROOT_ID, Tree, TreeNode } from './explorer-model';

export interface ExplorerTreeOptions {
  tabId: string;
  server: ServerInfo | null;
  dialect: Dialect;
  /** Expansion restored at mount (the tab came from another window). */
  initialExpanded?: string[];
  onDatabases: (dbs: Database[]) => void;
}

export function useExplorerTree({ tabId, server, dialect, initialExpanded, onDatabases }: ExplorerTreeOptions) {
  const [tree, setTree] = useState<Tree>({ nodes: { [ROOT_ID]: serverNode(server) }, children: {} });
  const [loading, setLoading] = useState<Record<string, boolean>>({});
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [expanded, setExpanded] = useState<Set<string>>(() => new Set(initialExpanded ? [ROOT_ID, ...initialExpanded] : [ROOT_ID, DATABASES_ID]));
  const treeRef = useRef(tree);
  treeRef.current = tree;
  const expandedRef = useRef(expanded);
  expandedRef.current = expanded;
  const requests = useRef<Record<string, number>>({});
  /** Details of the relations read so far (column lists of the menus). */
  const details = useRef<Record<string, TableDetails>>({});
  const onDatabasesRef = useRef(onDatabases);
  onDatabasesRef.current = onDatabases;

  const fetch = useCallback(
    (n: TreeNode) =>
      fetchChildren(
        {
          tabId,
          dialect,
          api: dbapi,
          onDatabases: (dbs) => onDatabasesRef.current(dbs),
          onDetails: (id, d) => (details.current[id] = d),
        },
        n,
      ),
    [tabId, dialect],
  );

  const load = useCallback(
    async (id: string) => {
      const n = treeRef.current.nodes[id];
      if (!n || !loadable(n)) return;
      const req = (requests.current[id] || 0) + 1;
      requests.current[id] = req;
      setLoading((l) => ({ ...l, [id]: true }));
      setErrors((e) => {
        if (!e[id]) return e;
        const c = { ...e };
        delete c[id];
        return c;
      });
      let fetched: Fetched;
      try {
        fetched = await fetch(n);
      } catch (e) {
        if (requests.current[id] !== req) return;
        setLoading((l) => ({ ...l, [id]: false }));
        setErrors((x) => ({ ...x, [id]: errorMessage(e) }));
        return;
      }
      if (requests.current[id] !== req) return;
      // Replace the subtree: descendants are dropped, expansion is kept.
      const cur = treeRef.current;
      const nodes = { ...cur.nodes };
      const children = { ...cur.children };
      const drop = (pid: string) => {
        for (const c of children[pid] || []) {
          drop(c);
          delete nodes[c];
        }
        delete children[pid];
      };
      drop(id);
      for (const x of fetched.nodes) nodes[x.id] = x;
      Object.assign(children, fetched.children);
      const next = { nodes, children };
      treeRef.current = next;
      setTree(next);
      setLoading((l) => ({ ...l, [id]: false }));
      let exp = expandedRef.current;
      if (fetched.expand?.length) {
        exp = new Set(exp);
        fetched.expand.forEach((x) => exp.add(x));
        expandedRef.current = exp;
        setExpanded(exp);
      }
      // Reload the expanded descendants (refresh keeps the tree open).
      for (const x of fetched.nodes) {
        if (exp.has(x.id) && loadable(x) && !children[x.id]) load(x.id);
      }
    },
    [fetch],
  );

  const refreshAll = useCallback(() => {
    details.current = {};
    load(ROOT_ID);
  }, [load]);

  /** Refreshes the nearest node whose children come from the server. */
  const refreshNode = useCallback(
    (id: string) => {
      let cur: TreeNode | undefined = treeRef.current.nodes[id];
      while (cur && !loadable(cur)) cur = cur.parent ? treeRef.current.nodes[cur.parent] : undefined;
      if (cur) load(cur.id);
    },
    [load],
  );

  // Connection: (re)build the tree.
  useEffect(() => {
    // The answers still expected belong to the former connection: dropped.
    for (const id of Object.keys(requests.current)) requests.current[id] += 1;
    details.current = {};
    const root = serverNode(server);
    const next: Tree = { nodes: { [ROOT_ID]: root }, children: {} };
    treeRef.current = next;
    setTree(next);
    setErrors({});
    setLoading({});
    if (server) load(ROOT_ID);
  }, [server, load]);

  const toggle = (id: string, open?: boolean) => {
    const isOpen = expandedRef.current.has(id);
    const want = open ?? !isOpen;
    if (want === isOpen) return;
    const exp = new Set(expandedRef.current);
    if (want) exp.add(id);
    else exp.delete(id);
    expandedRef.current = exp;
    setExpanded(exp);
    const n = treeRef.current.nodes[id];
    if (want && n && loadable(n) && !treeRef.current.children[id] && !loading[id]) load(id);
  };

  const collapseAll = () => {
    const exp = new Set([ROOT_ID]);
    expandedRef.current = exp;
    setExpanded(exp);
  };

  return { tree, treeRef, loading, errors, expanded, expandedRef, details, load, refreshAll, refreshNode, toggle, collapseAll };
}
