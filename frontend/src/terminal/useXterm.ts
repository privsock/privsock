import { RefObject, useEffect, useRef, useState } from 'react';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { WebLinksAddon } from '@xterm/addon-web-links';
import { Browser } from '@wailsio/runtime';
import { api, Settings } from '../api';
import { resolveTerminalTheme } from './themes';

/** Creates an xterm terminal with the settings of the application. */
function createTerminal(settings: Settings) {
  const xt = new Terminal({
    fontFamily: settings.terminalFont,
    fontSize: settings.terminalFontSize || 14,
    cursorBlink: true,
    allowProposedApi: true,
    scrollback: 10000,
    theme: resolveTerminalTheme(settings),
  });
  const fit = new FitAddon();
  xt.loadAddon(fit);
  xt.loadAddon(new WebLinksAddon((_e, uri) => Browser.OpenURL(uri)));
  return { xt, fit };
}

/**
 * xterm terminal of an SSH (or command-line client) session, shared by the
 * tab and the detached window: created in `host` once the settings are known,
 * typed keys sent to the session, fitted to its host, following the settings
 * changes, disposed on unmount. `drives()` tells whether this terminal sets
 * the session's size (a detached tab leaves it to its window).
 */
export function useXterm(host: RefObject<HTMLDivElement | null>, sessionId: string, settings: Settings | null, drives: () => boolean = () => true) {
  const term = useRef<Terminal | null>(null);
  const fit = useRef<FitAddon | null>(null);
  const drivesRef = useRef(drives);
  drivesRef.current = drives;
  // The terminal exists (effects using it wait for it).
  const [created, setCreated] = useState(false);

  const ready = !!settings;
  useEffect(() => {
    if (!settings || !host.current) return;
    const { xt, fit: f } = createTerminal(settings);
    xt.open(host.current);
    term.current = xt;
    fit.current = f;
    setCreated(true);
    const dataSub = xt.onData((d) => api.sshWrite(sessionId, d).catch(() => {}));
    const resizeSub = xt.onResize(({ cols, rows }) => {
      if (drivesRef.current()) api.sshResize(sessionId, cols, rows).catch(() => {});
    });
    const ro = new ResizeObserver(() => {
      if (host.current && host.current.offsetWidth > 0) f.fit();
    });
    ro.observe(host.current);
    return () => {
      ro.disconnect();
      dataSub.dispose();
      resizeSub.dispose();
      xt.dispose();
    };
  }, [ready]); // eslint-disable-line react-hooks/exhaustive-deps

  // Live settings changes.
  useEffect(() => {
    const xt = term.current;
    if (!xt || !settings) return;
    xt.options.fontSize = settings.terminalFontSize || 14;
    xt.options.fontFamily = settings.terminalFont;
    xt.options.theme = resolveTerminalTheme(settings);
    if (drivesRef.current()) fit.current?.fit();
  }, [settings?.terminalFontSize, settings?.terminalFont, settings?.theme, settings?.terminalTheme, settings?.terminalThemes]);

  return { term, fit, created };
}
