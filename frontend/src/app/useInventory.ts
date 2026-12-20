// The connections of the tree: PAM inventory and local entries, their
// loading (latest answer wins), the folders shown open, and the edits of a
// connection (favourite, vault details, deletion).
import { MutableRefObject, useCallback, useEffect, useRef, useState } from 'react';
import { api, Connection, ConnectionDetails, errorMessage, InventoryProgress, isVaultedAccount, Settings } from '../api';
import { useAsk } from '../components/Ask';
import { runAction } from '../components/runAction';
import { useToast } from '../components/Toasts';
import { t } from '../i18n';
import { connectionDetails } from '../psm/psmComponent';
import { buildTree, ROOT_LOCAL, ROOT_PAM, tenantRoot, TreeNode } from '../tree';

interface Options {
  settingsRef: MutableRefObject<Settings | null>;
  /** Keys of the signed-in tenants: their roots start open. */
  tenantKeys: string[];
  /** Connection selected (a vaulted account's details are read when shown). */
  selectedId: string | null;
  /** A local entry was deleted (the backend removed it from the views too). */
  onDeleted: (id: string) => void;
}

export function useInventory({ settingsRef, tenantKeys, selectedId, onDeleted }: Options) {
  const toast = useToast();
  const ask = useAsk();
  const [connections, setConnections] = useState<Connection[]>([]);
  const [loading, setLoading] = useState(false);
  // Accounts read so far per tenant while its portal is read (status bar).
  const [inventory, setInventory] = useState<Record<string, number>>({});
  // Last failure of the inventory (tree banner).
  const [inventoryError, setInventoryError] = useState('');
  const [expanded, setExpanded] = useState<Set<string>>(new Set([ROOT_PAM, ROOT_LOCAL]));
  const autoExpanded = useRef(false);
  // Latest connections, for the system tray's events.
  const connectionsRef = useRef<Connection[]>([]);
  connectionsRef.current = connections;

  // The root of each signed-in tenant starts open, like the "PAM" root.
  const tenants = tenantKeys.join(' ');
  useEffect(() => {
    if (tenants) setExpanded((s) => new Set([...s, ...tenants.split(' ').map(tenantRoot)]));
  }, [tenants]);

  // Latest request for the list: an older answer (a partial list asked while
  // the portal was read) never replaces a newer one.
  const listSeq = useRef(0);
  // Latest inventory load (refresh, retry): only its outcome sets or clears the inventory error.
  const loadSeq = useRef(0);
  const loadConnections = useCallback(
    async (refresh: boolean) => {
      setLoading(true);
      const seq = ++listSeq.current;
      const load = ++loadSeq.current;
      try {
        const list = await api.connections(refresh);
        if (load === loadSeq.current) setInventoryError('');
        // Partial lists shown meanwhile: the backend sends the last word itself.
        if (seq !== listSeq.current) return;
        setConnections(list);
        // First sync of a small inventory: open every group.
        if (!autoExpanded.current && list.length > 0) {
          autoExpanded.current = true;
          if (list.length <= 60) {
            const ids = new Set<string>([ROOT_PAM, ROOT_LOCAL]);
            const walk = (nodes: TreeNode[]) =>
              nodes.forEach((n) => {
                if (n.kind === 'folder') {
                  ids.add(n.id);
                  walk(n.children);
                }
              });
            walk(buildTree(list, settingsRef.current?.groupBy || 'domain', 'all', ''));
            setExpanded(ids);
          }
        }
      } catch (e) {
        if (load !== loadSeq.current) return;
        // Local entries are still returned alongside the error, shown at the top of the tree.
        setInventoryError(errorMessage(e));
        const fallback = ++listSeq.current;
        const list = await api.connections(false).catch(() => null);
        // Neither list: the tree keeps what it shows.
        if (list && fallback === listSeq.current) setConnections(list);
      } finally {
        setLoading(false);
      }
    },
    [],
  );

  useEffect(() => {
    const offs = [
      // Accounts read so far from a portal (first fetch), or the access
      // workflow read from the vault: the list again, without the skeleton.
      api.on('connections:updated', () => {
        const seq = ++listSeq.current;
        api
          .connections(false)
          .then((list) => seq === listSeq.current && setConnections(list))
          .catch(() => {});
      }),
      api.on('inventory:progress', (p: InventoryProgress) => {
        setInventory((m) => {
          const { [p.tenant]: _, ...rest } = m;
          return p.done ? rest : { ...rest, [p.tenant]: p.read };
        });
      }),
    ];
    return () => offs.forEach((off) => off());
  }, []);

  /** Changes some fields of a connection. */
  const patchConnection = useCallback((id: string, patch: Partial<Connection>) => {
    setConnections((list) => list.map((x) => (x.id === id ? { ...x, ...patch } : x)));
  }, []);

  // What the vault says of the vaulted account shown (its components for the
  // user, what its approval is for): read at once, so that opening it through
  // PSM asks nothing more; the connection is updated with it.
  const applyDetails = useCallback((id: string, d: ConnectionDetails) => {
    setConnections((list) =>
      list.map((x) =>
        x.id === id ? { ...x, psmComponents: d.psmComponents.length ? d.psmComponents.map((cc) => cc.id) : x.psmComponents, approvalScope: d.approvalScope } : x,
      ),
    );
  }, []);
  const selectedConn = connections.find((c) => c.id === selectedId) || null;
  useEffect(() => {
    const c = selectedConn;
    if (!c || !isVaultedAccount(c)) return;
    let live = true;
    void connectionDetails(c.id).then((d) => live && d && applyDetails(c.id, d));
    return () => {
      live = false;
    };
  }, [selectedConn?.id, applyDetails]);

  const toggleFolder = (id: string) =>
    setExpanded((s) => {
      const n = new Set(s);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });

  const toggleFavorite = (c: Connection) =>
    runAction(toast, c.favorite ? t('app.remove_from_favourites') : t('app.add_to_favourites'), async () => {
      const fav = await api.toggleFavorite(c.id);
      patchConnection(c.id, { favorite: fav });
    });

  /** Deletes a local entry, after confirmation. */
  const deleteEntry = (c: Connection) =>
    runAction(toast, t('app.delete_entry'), async () => {
      if (c.source !== 'local') return;
      if (!(await ask.confirm({ title: t('app.delete_entry'), message: t("app.delete_entry_2", { name: c.name }), confirmLabel: t('common.delete'), danger: true }))) return;
      await api.deleteEntry(c.id);
      onDeleted(c.id);
      setConnections((list) => list.filter((x) => x.id !== c.id));
    });

  return {
    connections,
    setConnections,
    connectionsRef,
    selectedConn,
    loading,
    inventory,
    inventoryError,
    loadConnections,
    expanded,
    setExpanded,
    toggleFolder,
    patchConnection,
    applyDetails,
    toggleFavorite,
    deleteEntry,
  };
}
