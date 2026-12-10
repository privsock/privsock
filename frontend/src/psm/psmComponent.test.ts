import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Connection } from '../api';
import { canUsePSM } from '../api';
import { choosePsmComponent, resetPsmChoices } from './psmComponent';

afterEach(resetPsmChoices);

const conn = (extra: Partial<Connection> = {}): Connection =>
  ({
    id: 'pam:acme:31_6',
    name: 'admin2',
    source: 'pam',
    assetId: '31_6',
    protocol: 'rdp',
    accessMethod: 'vaulted',
    psmComponents: null,
    ...extra,
  }) as Connection;

describe('choosePsmComponent', () => {
  it('asks only with several components, the last choice preselected', async () => {
    const choose = vi.fn().mockResolvedValue('PSM-ADUC');
    expect(await choosePsmComponent({ choose }, conn(), null)).toBe('');
    expect(await choosePsmComponent({ choose }, conn({ psmComponents: ['PSM-RDP'] }), null)).toBe('');
    expect(choose).not.toHaveBeenCalled();

    const c = conn({ psmComponents: ['PSM-RDP', 'PSM-ADUC'] });
    expect(await choosePsmComponent({ choose }, c, null)).toBe('PSM-ADUC');
    expect(choose.mock.calls[0][0].choices.map((x: { value: string }) => x.value)).toEqual(['PSM-RDP', 'PSM-ADUC']);
    expect(choose.mock.calls[0][0].choices[0].badge).toBeTruthy();
    expect(choose.mock.calls[0][0].initial).toBeUndefined();
    await choosePsmComponent({ choose }, c, null);
    expect(choose.mock.calls[1][0].initial).toBe('PSM-ADUC');

    choose.mockResolvedValue(null);
    expect(await choosePsmComponent({ choose }, c, null)).toBeNull();
    expect(await choosePsmComponent({ choose: vi.fn().mockResolvedValue('PSM-RDP') }, c, null)).toBe('PSM-RDP');
  });

  it("offers the vault's components with their names when known", async () => {
    const choose = vi.fn().mockResolvedValue('PSM-SQL-Win');
    const c = conn({ psmComponents: ['PSM-RDP', 'PSM-RDP-LA', 'PSM-WinSCP'] });
    const d = {
      chooseMachine: false,
      remoteMachines: [],
      remoteMachinesOnly: false,
      approvalScope: 'password' as const,
      psmComponents: [
        { id: 'PSM-RDP-LA', name: 'PSM-RDP-LA' },
        { id: 'PSM-SQL-Win', name: 'SQL Server Mgmt Studio' },
      ],
    };
    expect(await choosePsmComponent({ choose }, c, d)).toBe('PSM-SQL-Win');
    expect(choose.mock.calls[0][0].choices).toEqual([
      { value: 'PSM-RDP-LA', label: 'PSM-RDP-LA', detail: undefined, badge: expect.any(String) },
      { value: 'PSM-SQL-Win', label: 'SQL Server Mgmt Studio', detail: 'PSM-SQL-Win', badge: undefined },
    ]);
    // One vault component: nothing to ask, whatever the portal lists.
    expect(await choosePsmComponent({ choose }, c, { ...d, psmComponents: [d.psmComponents[0]] })).toBe('');
  });
});

describe('canUsePSM', () => {
  it('takes vaulted RDP / SSH accounts and any account with session components', () => {
    expect(canUsePSM(conn())).toBe(true);
    expect(canUsePSM(conn({ protocol: 'psm', psmComponents: ['PSM-WebAppSample'] }))).toBe(true);
    expect(canUsePSM(conn({ protocol: 'postgres' }))).toBe(false);
    expect(canUsePSM(conn({ protocol: 'postgres', psmComponents: ['PSM-SQLServerMgmtStudio'] }))).toBe(true);
    expect(canUsePSM(conn({ accessMethod: 'zsp' }))).toBe(false);
  });
});

describe('menu of a PSM-only account', () => {
  it('opens through PSM, without the gateway strings nor the network', async () => {
    const { connectionMenu } = await import('../app/treeMenus');
    const { t } = await import('../i18n');
    const connect = vi.fn();
    const actions = { connect, sftp: vi.fn(), psql: vi.fn(), toggleFavorite: vi.fn(), info: vi.fn(), edit: vi.fn(), remove: vi.fn(), setNetwork: vi.fn() };
    const labels = connectionMenu(conn({ protocol: 'psm', psmComponents: ['PSM-WebAppSample'] }), actions).map((x) => x.label);
    expect(labels).toContain(t('common.open_session'));
    expect(labels).not.toContain(t('app.open_through_psm'));
    expect(labels).not.toContain(t('app.pam_connection_string'));
    expect(labels).not.toContain(t('network.set_network'));
    expect(connectionMenu(conn(), actions).map((x) => x.label)).toContain(t('app.open_through_psm'));
  });
});
