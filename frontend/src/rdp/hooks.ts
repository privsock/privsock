// Hooks shared by the remote desktop tab and its detached window.
import { useCallback, useEffect, useState } from 'react';
import { api, errorMessage } from '../api';
import { useToast } from '../components/Toasts';
import { t } from '../i18n';

type KeyboardInfo = { layouts: { id: number; name: string }[]; detected: number };
let keyboardInfo: Promise<KeyboardInfo> | null = null;

/** Keyboard layouts known by the application (names in the current language). */
export function useKeyboardInfo(): KeyboardInfo | null {
  const [info, setInfo] = useState<KeyboardInfo | null>(null);
  useEffect(() => {
    let live = true;
    const p = (keyboardInfo ??= api.keyboardInfo());
    p.then((k) => live && setInfo(k)).catch(() => {
      // Asked again by the next one (a failed answer is not kept).
      if (keyboardInfo === p) keyboardInfo = null;
    });
    return () => {
      live = false;
    };
  }, []);
  return info;
}

/**
 * Initial layout of the remote session: the one announced in the settings,
 * otherwise the local one (Windows adopts it when installed).
 */
function initialServerLayout(setting: string, info: KeyboardInfo | null): number {
  if (setting && setting !== 'none') return parseInt(setting, 16) || 0;
  return info?.detected || 0;
}

/** Server layout for "characters" mode: initialised once the layouts are known. */
export function useServerLayout(setting: string | undefined) {
  const info = useKeyboardInfo();
  const [layout, setLayout] = useState(0);
  useEffect(() => {
    if (!layout && info && setting !== undefined) setLayout(initialServerLayout(setting, info));
  }, [info, setting]);
  return [layout, setLayout] as const;
}

/**
 * Copies files dropped on a session into the exchange folder, redirected in
 * the session as EXCHANGE_SHARE.
 */
export function useDropToSession() {
  const toast = useToast();
  return useCallback(
    (paths: string[]) => {
      api
        .rdpDropFiles(paths)
        .then((r) =>
          toast(
            'success',
            t('rdp.item_s_copied_to', { count: r.count }),
            t('rdp.available_in', { share: r.share, dir: r.dir }),
          ),
        )
        .catch((e) => toast('error', t('rdp.unable_to_copy_to'), errorMessage(e)));
    },
    [toast],
  );
}
