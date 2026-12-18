import { Copy, Download, Palette, Trash2 } from 'lucide-react';
import { api, Settings } from '../api';
import { useAsk } from '../components/Ask';
import { useToast } from '../components/Toasts';
import { t } from '../i18n';
import {
  AUTO, autoTheme, BUILTIN_THEMES, BuiltinTheme, COLOR_KEYS, ColorKey, customColors, CustomTheme, exportTheme,
  importTheme, isColor, newCustomTheme, resolveTerminalTheme, ThemeColors, toInputColor,
} from './themes';

// Names of the built-in themes that are translated (the others are proper names).
const translated: Record<string, () => string> = {
  'pam-dark': () => t('terminal.theme_pam_dark'),
  'pam-light': () => t('terminal.theme_pam_light'),
  'ide-light': () => t('terminal.theme_ide_light'),
  'solarized-dark': () => t('terminal.theme_solarized_dark'),
  'solarized-light': () => t('terminal.theme_solarized_light'),
  'high-contrast': () => t('terminal.theme_high_contrast'),
};

export const builtinLabel = (th: BuiltinTheme) => translated[th.id]?.() ?? th.name ?? th.id;

/** Labels of the color keys, in the editor. */
function colorLabel(k: ColorKey): string {
  const names: Record<string, () => string> = {
    background: () => t('terminal.color_background'),
    foreground: () => t('terminal.color_foreground'),
    cursor: () => t('terminal.color_cursor'),
    selectionBackground: () => t('terminal.color_selection'),
    black: () => t('terminal.color_black'),
    red: () => t('terminal.color_red'),
    green: () => t('terminal.color_green'),
    yellow: () => t('terminal.color_yellow'),
    blue: () => t('terminal.color_blue'),
    magenta: () => t('terminal.color_magenta'),
    cyan: () => t('terminal.color_cyan'),
    white: () => t('terminal.color_white'),
  };
  const bright = /^bright(.)(.*)$/.exec(k);
  if (bright) return t('terminal.color_bright', { color: names[bright[1].toLowerCase() + bright[2]]() });
  return names[k]();
}

type Patch = Partial<Pick<Settings, 'terminalTheme' | 'terminalThemes'>>;

/** Terminal theme section of the SSH settings: choice, preview, custom themes. */
export default function TerminalThemeSettings({ s, update }: { s: Settings; update: (p: Patch) => void }) {
  const ask = useAsk();
  const toast = useToast();
  const customs = s.terminalThemes ?? [];
  const selected = s.terminalTheme || AUTO;
  const custom = customs.find((th) => th.id === selected);
  const colors = resolveTerminalTheme(s);

  const replace = (th: CustomTheme) => update({ terminalThemes: customs.map((c) => (c.id === th.id ? th : c)) });

  // Copy of the current theme, selected and ready to edit.
  // An unknown ID (a theme removed meanwhile) counts as the automatic one.
  const customize = () => {
    const builtin = BUILTIN_THEMES.find((b) => b.id === selected);
    const base = custom ? custom.base : builtin ? builtin.id : autoTheme(s.theme).id;
    const from = custom?.name ?? (builtin ? builtinLabel(builtin) : t('terminal.theme_auto'));
    const th = newCustomTheme(t('terminal.copy_of', { name: from }), base, colors);
    update({ terminalThemes: [...customs, th], terminalTheme: th.id });
  };

  const remove = async () => {
    if (!custom) return;
    const ok = await ask.confirm({ title: t('terminal.delete_theme'), message: t('terminal.delete_theme_confirm', { name: custom.name }), confirmLabel: t('common.delete'), danger: true });
    if (ok) update({ terminalThemes: customs.filter((c) => c.id !== custom.id), terminalTheme: AUTO });
  };

  const copyJson = async () => {
    if (!custom) return;
    await api.copy(exportTheme(custom));
    toast('success', t('terminal.theme_copied'), custom.name);
  };

  const importJson = async () => {
    try {
      const th = importTheme(await api.clipboardText(), t('terminal.imported_theme'));
      update({ terminalThemes: [...customs, th], terminalTheme: th.id });
      toast('success', t('terminal.theme_imported'), th.name);
    } catch {
      toast('error', t('terminal.import_failed'), t('terminal.import_failed_hint'));
    }
  };

  const setColor = (k: ColorKey, v: string) => custom && replace({ ...custom, colors: { ...customColors(custom), [k]: v } });

  return (
    <>
      <h4>{t('terminal.theme')}</h4>
      <div className="form-grid">
        <label className="field">
          <span>{t('terminal.theme')}</span>
          <select value={selected} onChange={(e) => update({ terminalTheme: e.target.value })}>
            <option value={AUTO}>{t('terminal.theme_auto')}</option>
            <optgroup label={t('terminal.builtin_themes')}>
              {BUILTIN_THEMES.map((th) => (
                <option key={th.id} value={th.id}>{builtinLabel(th)}</option>
              ))}
            </optgroup>
            {customs.length > 0 && (
              <optgroup label={t('terminal.custom_themes')}>
                {customs.map((th) => (
                  <option key={th.id} value={th.id}>{th.name}</option>
                ))}
              </optgroup>
            )}
          </select>
        </label>
        <div className="field">
          <span>&nbsp;</span>
          <div className="theme-actions">
            <button className="btn small" onClick={customize} title={t('terminal.customize_hint')}>
              <Palette size={14} /> {t('terminal.customize')}
            </button>
            <button className="btn small ghost" onClick={importJson} title={t('terminal.import_hint')}>
              <Download size={14} /> {t('terminal.import')}
            </button>
          </div>
        </div>
      </div>

      <ThemePreview colors={colors} />

      {custom && (
        <div className="theme-editor">
          <div className="theme-editor-head">
            <label className="field">
              <span>{t('terminal.theme_name')}</span>
              <input value={custom.name} onChange={(e) => replace({ ...custom, name: e.target.value })} />
            </label>
            <button className="btn small ghost" onClick={copyJson} title={t('terminal.export_hint')}>
              <Copy size={14} /> {t('terminal.export')}
            </button>
            <button className="btn small ghost danger-text" onClick={remove}>
              <Trash2 size={14} /> {t('common.delete')}
            </button>
          </div>
          <div className="theme-colors">
            {COLOR_KEYS.map((k) => {
              const v = customColors(custom)[k];
              return (
                <label key={k} className="theme-color">
                  <input type="color" value={toInputColor(v)} onChange={(e) => setColor(k, e.target.value)} />
                  <span>{colorLabel(k)}</span>
                  <input
                    className="mono"
                    value={custom.colors[k] ?? v}
                    spellCheck={false}
                    onChange={(e) => replace({ ...custom, colors: { ...custom.colors, [k]: e.target.value.trim() } })}
                    aria-invalid={!isColor(custom.colors[k] ?? v)}
                  />
                </label>
              );
            })}
          </div>
        </div>
      )}
    </>
  );
}

/** A sample terminal output in the theme's colors. */
export function ThemePreview({ colors }: { colors: ThemeColors }) {
  const c = (k: ColorKey, text: string) => <span style={{ color: colors[k] }}>{text}</span>;
  const normal: ColorKey[] = ['black', 'red', 'green', 'yellow', 'blue', 'magenta', 'cyan', 'white'];
  return (
    <div className="theme-preview mono" style={{ background: colors.background, color: colors.foreground }}>
      <div>
        {c('green', 'admin@srv-web01')}:{c('blue', '~/app')}$ ls -l
      </div>
      <div>
        drwxr-xr-x 2 admin admin 4096 {c('blue', 'config')} {c('cyan', 'current -> releases/42')} {c('green', 'deploy.sh')} {c('red', 'backup.tar.gz')}
      </div>
      <div>
        {c('yellow', 'WARN')} disk 87% · {c('brightRed', 'ERROR')} timeout · {c('magenta', 'v1.4.2')}{' '}
        <span style={{ background: colors.selectionBackground }}>{t('terminal.preview_selection')}</span>
        <span style={{ background: colors.cursor, color: colors.background }}> </span>
      </div>
      <div className="theme-swatches">
        {normal.map((k) => (
          <span key={k} style={{ background: colors[k] }} title={k} />
        ))}
        {normal.map((k) => {
          const b = ('bright' + k[0].toUpperCase() + k.slice(1)) as ColorKey;
          return <span key={b} style={{ background: colors[b] }} title={b} />;
        })}
      </div>
    </div>
  );
}
