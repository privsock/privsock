// Transaction mode of a SQL console's connection: auto-commit or manual, the
// transaction state the server reports, COMMIT / ROLLBACK.
import { useState } from 'react';
import { errorMessage } from '../api';
import { useToast } from '../components/Toasts';
import { t } from '../i18n';
import { dbapi, QueryResult } from './dbapi';
import { OutputEntry, setMessage } from './console-results';
import type { TxStatus } from './tab-state';

export type ConsoleLog = (entries: Omit<OutputEntry, 'id' | 'time'>[]) => void;

export interface ConsoleTx {
  autoCommit: boolean;
  txStatus: QueryResult['txStatus'];
  /** Transaction state after a statement. */
  setTx: (s: QueryResult['txStatus']) => void;
  /** A COMMIT / ROLLBACK is running. */
  txBusy: boolean;
  /** A transaction is open (or failed): commit or roll back first. */
  inTx: boolean;
  changeMode: (auto: boolean) => Promise<void>;
  endTx: (commit: boolean) => Promise<void>;
}

export function useConsoleTx(tabId: string, consoleId: string, log: ConsoleLog, initialAutoCommit?: boolean, initialTx?: TxStatus): ConsoleTx {
  const toast = useToast();
  const [autoCommit, setAuto] = useState(initialAutoCommit ?? true);
  const [txStatus, setTx] = useState<QueryResult['txStatus']>(initialTx ?? '');
  const [txBusy, setTxBusy] = useState(false);

  const changeMode = async (auto: boolean) => {
    if (auto === autoCommit) return;
    try {
      await dbapi.setAutoCommit(tabId, consoleId, auto);
      setAuto(auto);
      setTx(auto ? '' : 'idle');
      log([{ kind: 'info', text: auto ? t('db.auto_commit_mode') : t('db.manual_transaction_mode') }]);
    } catch (e) {
      toast('error', t('db.unable_to_change_mode'), errorMessage(e));
    }
  };

  const endTx = async (commit: boolean) => {
    setTxBusy(true);
    try {
      const r = commit ? await dbapi.commit(tabId, consoleId) : await dbapi.rollback(tabId, consoleId);
      if (r.txStatus) setTx(r.txStatus);
      if (r.error) {
        log([{ kind: 'error', text: r.error.message }]);
        toast('error', commit ? t('db.commit_failed') : t('db.rollback_failed'), r.error.message);
      } else {
        log([{ kind: 'stmt', text: commit ? 'COMMIT' : 'ROLLBACK', summary: r.sets?.[0] ? setMessage(r.sets[0]) : undefined }]);
      }
    } catch (e) {
      toast('error', commit ? t('db.commit_failed') : t('db.rollback_failed'), errorMessage(e));
    } finally {
      setTxBusy(false);
    }
  };

  const inTx = txStatus === 'transaction' || txStatus === 'failed';
  return { autoCommit, txStatus, setTx, txBusy, inTx, changeMode, endTx };
}
