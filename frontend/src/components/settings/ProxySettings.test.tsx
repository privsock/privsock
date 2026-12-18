import { act, cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Settings } from '../../api';
import { t } from '../../i18n';
import { plain } from '../../testText';
import ProxySettings, { proxySummary } from './ProxySettings';

const mocks = vi.hoisted(() => ({
  checkProxy: vi.fn(),
  proxyTarget: vi.fn(),
}));
vi.mock('../../api', async (orig) => ({ ...(await orig<typeof import('../../api')>()), api: mocks }));

afterEach(cleanup);
beforeEach(() => {
  mocks.checkProxy.mockReset();
  mocks.proxyTarget.mockReset().mockResolvedValue('acme.example.cloud');
});

/** The tab over an edited copy of the settings, as in the settings dialog. */
function Harness({ initial, onChange }: { initial: Partial<Settings>; onChange?: (s: Settings) => void }) {
  const [s, setS] = useState({ proxyMode: 'system', proxyUrl: '', proxyBypass: '', ...initial } as Settings);
  const set = <K extends keyof Settings>(k: K, v: Settings[K]) =>
    setS((prev) => {
      const next = { ...prev, [k]: v };
      onChange?.(next);
      return next;
    });
  return <ProxySettings s={s} set={set} setS={setS} />;
}

describe('ProxySettings', () => {
  it('shows the address and exceptions only for a manual proxy', async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(<Harness initial={{}} onChange={onChange} />);
    expect(screen.getByText(plain(t('proxy.system_hint')))).toBeTruthy();
    expect(screen.queryByText(t('proxy.url'))).toBeNull();
    await user.click(screen.getByRole('button', { name: t('proxy.mode_manual') }));
    await user.type(screen.getByPlaceholderText('http://proxy.example:3128'), 'https://proxy.corp:8443');
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ proxyMode: 'manual', proxyUrl: 'https://proxy.corp:8443' }));
    await user.click(screen.getByRole('button', { name: t('proxy.mode_none') }));
    expect(screen.queryByText(t('proxy.url'))).toBeNull();
    expect(screen.getByText(plain(t('proxy.none_hint')))).toBeTruthy();
  });

  it('tests the edited values and shows the route', async () => {
    const user = userEvent.setup();
    mocks.checkProxy.mockResolvedValue({ target: 'acme.ssh.example.cloud:22', proxy: 'http://proxy.corp:3128', source: 'manual', ok: true, error: '', millis: 42 });
    render(<Harness initial={{ proxyMode: 'manual', proxyUrl: 'http://proxy.corp:3128', proxyBypass: '.intra' }} />);
    expect(await screen.findByPlaceholderText('acme.example.cloud')).toBeTruthy();
    await user.type(screen.getByPlaceholderText('acme.example.cloud'), 'acme.ssh.example.cloud:22');
    await user.click(screen.getByRole('button', { name: t('proxy.test_button') }));
    expect(mocks.checkProxy).toHaveBeenCalledWith('manual', 'http://proxy.corp:3128', '.intra', 'acme.ssh.example.cloud:22');
    const status = await screen.findByRole('status');
    expect(status.textContent).toContain(plain(t('proxy.test_ok_proxy', { target: 'acme.ssh.example.cloud:22', proxy: 'http://proxy.corp:3128', ms: 42 })));
    expect(status.textContent).toContain(t('proxy.source_manual'));
  });

  it('shows the reason of a failed test', async () => {
    const user = userEvent.setup();
    mocks.checkProxy.mockResolvedValue({ target: 'db.example:5432', proxy: 'http://proxy.corp:3128', source: 'system', ok: false, error: 'refused: 403 Forbidden', millis: 12 });
    render(<Harness initial={{}} />);
    await user.click(screen.getByRole('button', { name: t('proxy.test_button') }));
    expect((await screen.findByRole('status')).textContent).toContain('refused: 403 Forbidden');
  });

  it('ignores a test still running when the values change', async () => {
    const user = userEvent.setup();
    let answer!: (v: unknown) => void;
    mocks.checkProxy.mockReturnValueOnce(new Promise((r) => (answer = r)));
    render(<Harness initial={{ proxyMode: 'manual', proxyUrl: 'http://old.proxy:3128' }} />);
    await user.click(screen.getByRole('button', { name: t('proxy.test_button') }));
    await user.type(screen.getByPlaceholderText('http://proxy.example:3128'), '9');
    await act(async () => answer({ target: 'acme.example.cloud:443', proxy: 'http://old.proxy:3128', source: 'manual', ok: true, error: '', millis: 5 }));
    expect(screen.queryByRole('status')).toBeNull();
    // The button is free again, for a test of the new values.
    expect((screen.getByRole('button', { name: t('proxy.test_button') }) as HTMLButtonElement).disabled).toBe(false);
  });

  it('summarizes the settings for the login page', () => {
    expect(proxySummary({ proxyMode: 'system', proxyUrl: '' })).toBe(t('proxy.summary_system'));
    expect(proxySummary({ proxyMode: 'manual', proxyUrl: 'http://p:1' })).toBe(t('proxy.summary_manual', { url: 'http://p:1' }));
    expect(proxySummary({ proxyMode: 'none', proxyUrl: 'http://p:1' })).toBe(t('proxy.summary_none'));
  });
});
