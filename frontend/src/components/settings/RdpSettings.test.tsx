import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Settings } from '../../api';
import { t } from '../../i18n';
import RdpSettings from './RdpSettings';

afterEach(cleanup);

/** The tab over an edited copy; `concurrent` is applied in the same batch as each whole-object update. */
function Harness({ initial, onChange, concurrent }: { initial: Partial<Settings>; onChange: (s: Settings) => void; concurrent?: Partial<Settings> }) {
  const [s, setS] = useState({ rdpClient: 'embedded', rdpDrives: [], rdpDropFolder: true, rdpDropDir: '', ...initial } as unknown as Settings);
  onChange(s);
  const set = <K extends keyof Settings>(k: K, v: Settings[K]) => setS((prev) => ({ ...prev, [k]: v }));
  const setAll: typeof setS = (a) => {
    if (concurrent) setS((prev) => ({ ...prev, ...concurrent }));
    setS(a);
  };
  return <RdpSettings s={s} set={set} setS={setAll} rdpEmbedded detect={null} runDetect={() => {}} kbd={{ layouts: [], detected: 0 }} />;
}

describe('RdpSettings', () => {
  it('changing the resolution keeps the changes made in the same event', () => {
    const onChange = vi.fn();
    // Another field changed in the same batch: not reverted by a stale copy.
    render(<Harness initial={{ rdpResolution: 'auto', rdpNoHiDpi: true, rdpClipboard: false }} concurrent={{ rdpClipboard: true }} onChange={onChange} />);
    fireEvent.click(screen.getByRole('button', { name: t('dialogs.hidpi_sharp') }));
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ rdpResolution: 'hidpi', rdpNoHiDpi: false, rdpClipboard: true }));
  });

  it('names the inputs that only show a placeholder', () => {
    render(<Harness initial={{ rdpDrives: [{ name: 'share', path: '/tmp/share' }] }} onChange={() => {}} />);
    expect(screen.getByRole('textbox', { name: t('common.exchange_folder') })).toBeTruthy();
    expect((screen.getByRole('textbox', { name: t('common.name') }) as HTMLInputElement).value).toBe('share');
    expect((screen.getByRole('textbox', { name: t('dialogs.folder_path') }) as HTMLInputElement).value).toBe('/tmp/share');
  });
});
