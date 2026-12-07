import { useMemo } from 'react';
import type { Connection } from '../../api';
import { useAsk } from '../../components/Ask';
import { promptAddSection } from './ViewList';
import type { ViewsState } from './useViews';
import { missingItems, removeMissing } from './viewModel';
import { ViewSelector } from './ViewSelector';

/**
 * View selector of the sidebar bound to the views state. unsure: the
 * inventory is loading or failed, so unknown connections are not offered
 * for removal.
 */
export function ViewsBar({ views, connections, unsure }: { views: ViewsState; connections: Connection[]; unsure: boolean }) {
  const ask = useAsk();
  const known = useMemo(() => new Set(connections.map((c) => c.id)), [connections]);
  const cur = views.current;
  const missing = cur && !unsure ? missingItems(cur, known).length : 0;
  const byId = (id: string) => views.views.find((v) => v.id === id);
  return (
    <ViewSelector
      views={views.views}
      currentId={views.currentId}
      missing={missing}
      onSelect={views.select}
      onNew={() => void views.create()}
      onRename={(id) => void views.rename(id)}
      onDuplicate={(id) => void views.duplicate(id)}
      onDelete={(id) => void views.remove(id)}
      onAddSection={(id) => {
        const v = byId(id);
        if (v) void promptAddSection(ask, v, views.update);
      }}
      onRemoveMissing={(id) => {
        const v = byId(id);
        if (v) views.update(removeMissing(v, known));
      }}
    />
  );
}
