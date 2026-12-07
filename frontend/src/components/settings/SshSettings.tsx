import { t } from '../../i18n';
import TerminalThemeSettings from '../../terminal/TerminalThemeSettings';
import { Advanced, markup, SettingsTabProps } from './common';

/** Settings → SSH: embedded or external terminal, engine, fonts, themes. */
export default function SshSettings({ s, set, setS }: SettingsTabProps) {
  return (
    <>
      <h4>{t('dialogs.opening_ssh_sessions')}</h4>
      <div className="segmented">
        <button className={s.sshMode === 'embedded' ? 'on' : ''} onClick={() => set('sshMode', 'embedded')}>{t('dialogs.embedded_tab')}</button>
        <button className={s.sshMode === 'external' ? 'on' : ''} onClick={() => set('sshMode', 'external')}>{t('dialogs.external_terminal_openssh')}</button>
      </div>
      {s.sshMode === 'embedded' ? (
        <>
        <div className="form-grid">
          <label className="field">
            <span>{t('dialogs.font_size')}</span>
            <input type="number" min={8} max={32} value={s.terminalFontSize} onChange={(e) => set('terminalFontSize', parseInt(e.target.value) || 14)} />
          </label>
          <label className="field">
            <span>{t('dialogs.font')}</span>
            <input value={s.terminalFont} onChange={(e) => set('terminalFont', e.target.value)} />
          </label>
        </div>
        <TerminalThemeSettings s={s} update={(p) => setS((prev) => ({ ...prev, ...p }))} />
        <Advanced>
        <div className="field">
          <span>{t('dialogs.ssh_engine_for_tabs')}</span>
          <div className="segmented">
            <button className={s.sshEngine !== 'native' ? 'on' : ''} onClick={() => set('sshEngine', 'openssh')}>{t('dialogs.system_openssh_recommended')}</button>
            <button className={s.sshEngine === 'native' ? 'on' : ''} onClick={() => set('sshEngine', 'native')}>{t('dialogs.native_go')}</button>
          </div>
        </div>
        {s.sshEngine !== 'native' && (
          <label className="field">
            <span>{t('dialogs.ssh_executable')}</span>
            <input className="mono" value={s.sshPath} onChange={(e) => set('sshPath', e.target.value)} spellCheck={false} />
          </label>
        )}
        </Advanced>
        </>
      ) : (
        <>
          <label className="field">
            <span>{t('dialogs.ssh_executable')}</span>
            <input className="mono" value={s.sshPath} onChange={(e) => set('sshPath', e.target.value)} spellCheck={false} />
          </label>
          <label className="field">
            <span>{t('dialogs.custom_terminal_command_empty')}</span>
            <input className="mono" value={s.sshTerminal} onChange={(e) => set('sshTerminal', e.target.value)} placeholder="wezterm start -- {ssh}" spellCheck={false} />
          </label>
          <p className="hint">
            {markup(t('dialogs.replaced_by_full_ssh'), {
              ssh: <code>{'{ssh}'}</code>,
              title: <code>{'{title}'}</code>,
            })}
          </p>
        </>
      )}
    </>
  );
}
