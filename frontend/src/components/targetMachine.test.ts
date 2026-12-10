import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Connection, ConnectionDetails } from '../api';
import { chooseMachine, resetMachines, validMachine } from './targetMachine';

afterEach(resetMachines);

const conn = { id: 'pam:acme:31_6', name: 'CORP.LOCAL', targetUser: 'adm1', source: 'pam', protocol: 'rdp', accessMethod: 'vaulted' } as Connection;
const details = (extra: Partial<ConnectionDetails> = {}): ConnectionDetails => ({
  psmComponents: [],
  approvalScope: 'none',
  chooseMachine: true,
  remoteMachines: ['dc01.corp.local', 'srv01.corp.local'],
  remoteMachinesOnly: false,
  ...extra,
});

describe('validMachine', () => {
  it('takes host names and addresses, nothing that could break a connection string', () => {
    for (const v of ['srv01', 'srv01.corp.local', 'ispss-tgtsvr01.cyberarklab.com', '10.0.0.4', 'fe80::1']) expect(validMachine(v)).toBe(true);
    for (const v of ['', 'srv 01', 'srv01 /u admin', 'a/b', '-srv', 'a..b', 'x;y', 'a%20b']) expect(validMachine(v)).toBe(false);
  });
});

describe('chooseMachine', () => {
  it('asks nothing for an account with no machine to choose', async () => {
    const ask = { choose: vi.fn(), prompt: vi.fn() };
    expect(await chooseMachine(ask, conn, null)).toBe('');
    expect(await chooseMachine(ask, conn, details({ chooseMachine: false }))).toBe('');
    expect(ask.choose).not.toHaveBeenCalled();
    expect(ask.prompt).not.toHaveBeenCalled();
  });

  it('takes any machine, the remote machines offered, the last one used first next time', async () => {
    const ask = { choose: vi.fn(), prompt: vi.fn().mockResolvedValue('app07.corp.local') };
    expect(await chooseMachine(ask, conn, details())).toBe('app07.corp.local');
    let o = ask.prompt.mock.calls[0][0];
    expect(o.initial).toBe('dc01.corp.local');
    expect(o.suggestions).toEqual(['dc01.corp.local', 'srv01.corp.local']);
    expect(o.validate('srv 01')).toBeTruthy();
    expect(o.validate('srv01.corp.local')).toBe('');

    ask.prompt.mockResolvedValue(null);
    expect(await chooseMachine(ask, conn, details())).toBeNull();
    o = ask.prompt.mock.calls[1][0];
    expect(o.initial).toBe('app07.corp.local');
    expect(o.suggestions).toEqual(['app07.corp.local', 'dc01.corp.local', 'srv01.corp.local']);
  });

  it('picks among the remote machines when the account is restricted to them', async () => {
    const ask = { choose: vi.fn().mockResolvedValue('srv01.corp.local'), prompt: vi.fn() };
    expect(await chooseMachine(ask, conn, details({ remoteMachinesOnly: true }))).toBe('srv01.corp.local');
    expect(ask.prompt).not.toHaveBeenCalled();
    expect(ask.choose.mock.calls[0][0].choices.map((x: { value: string }) => x.value)).toEqual(['dc01.corp.local', 'srv01.corp.local']);
    await chooseMachine(ask, conn, details({ remoteMachinesOnly: true }));
    expect(ask.choose.mock.calls[1][0].initial).toBe('srv01.corp.local');
  });
});
