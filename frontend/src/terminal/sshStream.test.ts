import { describe, expect, it } from 'vitest';
import { joinStream } from './sshStream';

const enc = (s: string) => new TextEncoder().encode(s);
const dec = (parts: Uint8Array[]) => parts.map((p) => new TextDecoder().decode(p)).join('');

describe('joinStream', () => {
  it('writes the scrollback, then only the output after it, without gap nor duplicate', () => {
    const out: Uint8Array[] = [];
    const j = joinStream((b) => out.push(b));
    // Received while the scrollback is fetched: one chunk already in it, one
    // straddling its end, one after.
    j.data(enc('hello '), 6);
    j.data(enc('wor'), 9);
    j.data(enc('ld!'), 12);
    expect(out).toHaveLength(0);
    j.start(enc('hello wo'), 8);
    expect(dec(out)).toBe('hello world!');
    // Live output afterwards.
    j.data(enc('\r\n$ '), 15);
    expect(dec(out)).toBe('hello world!\r\n$ ');
  });

  it('drops late chunks the scrollback already had', () => {
    const out: Uint8Array[] = [];
    const j = joinStream((b) => out.push(b));
    j.start(enc('abcdef'), 106);
    j.data(enc('ef'), 106);
    j.data(enc('gh'), 108);
    expect(dec(out)).toBe('abcdefgh');
  });

  it('starts empty when the session is gone', () => {
    const out: Uint8Array[] = [];
    const j = joinStream((b) => out.push(b));
    j.start(new Uint8Array(), 0);
    expect(out).toHaveLength(0);
  });
});
