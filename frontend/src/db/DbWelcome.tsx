// Content of a database tab without inner tab: a new console, the explorer's shortcuts.
import { SquareTerminal } from 'lucide-react';
import { t } from '../i18n';
import { shortcutLabel } from '../shortcuts';

export default function DbWelcome({ connected, db, onNewConsole }: { connected: boolean; db: string; onNewConsole: () => void }) {
  return (
    <div className="db-welcome">
      <SquareTerminal size={20} />
      <strong>{t('db.no_open_tabs')}</strong>
      <span className="muted">{t('db.double_click_table_to')}</span>
      <button className="btn small primary" disabled={!connected} onClick={onNewConsole}>
        <SquareTerminal size={14} /> {t('db.new_console_in', { db })}
      </button>
      <ul className="db-shortcuts muted">
        <li><kbd>{shortcutLabel('Enter')}</kbd> {t('db.open_selected_item')}</li>
        <li><kbd>{shortcutLabel('F4')}</kbd> {t('db.data_or_ddl')}</li>
        <li><kbd>{shortcutLabel('Mod+Enter')}</kbd> {t('db.new_console_2')}</li>
        <li><kbd>{shortcutLabel('F5')}</kbd> {t('db.refresh_node')}</li>
        <li><kbd>{shortcutLabel('F2')}</kbd> {t('db.rename')}</li>
      </ul>
    </div>
  );
}
