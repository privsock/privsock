// Roles of the server for the selects of the administration forms.
import { useState } from 'react';
import { errorMessage } from '../api';
import { useToast } from '../components/Toasts';
import { t } from '../i18n';
import { dbapi } from './dbapi';
import { list } from './explorer-model';
import { useLoad } from './useLoad';

/** Names of the roles of the server (owner selects, memberships). */
export function useRoleNames(tabId: string, includeSystem = false): string[] {
  const [names, setNames] = useState<string[]>([]);
  const toast = useToast();
  useLoad(
    () => dbapi.roles(tabId),
    [tabId, includeSystem],
    (r) => setNames(list(r).filter((x) => includeSystem || !x.system).map((x) => x.name).sort()),
    // The selects still work with the current values: said, not blocking.
    (e) => toast('error', t('db.unable_to_load_roles'), errorMessage(e)),
  );
  return names;
}
