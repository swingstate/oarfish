// The sentences that depend on where the page was opened (ADR 0012 N7 item 5).
import { afterEach, describe, expect, it, vi } from 'vitest';
import { de, en } from './i18n';
import { isLoopbackHost, lanAddresses, overLoopback, reachText } from './reach';
import { criticalNote } from './serviceErrors';
import { setLang } from './lang.svelte';

function openedAt(hostname: string, host = hostname): void {
  vi.stubGlobal('location', { hostname, host, pathname: '/', search: '' });
}

afterEach(() => {
  vi.unstubAllGlobals();
  setLang('de');
});

describe('isLoopbackHost', () => {
  it.each([
    ['127.0.0.1', true],
    ['127.12.0.9', true],
    ['localhost', true],
    ['LOCALHOST', true],
    ['[::1]', true],
    ['::1', true],
    ['192.0.2.7', false],
    ['oarfish-test.local', false],
    ['2001:db8::1', false],
    ['127.0.0.1.example', false],
  ])('%s', (host, want) => expect(isLoopbackHost(host)).toBe(want));
});

describe('reachText', () => {
  it('names the tunnel on a loopback page without LAN', () => {
    openedAt('127.0.0.1', '127.0.0.1:8484');
    expect(overLoopback()).toBe(true);
    expect(reachText([])).toBe(de.setupBinding);
    expect(reachText([])).toContain('SSH-Tunnel');
  });

  it('names the LAN addresses on a loopback page when the LAN is on', () => {
    openedAt('127.0.0.1', '127.0.0.1:8484');
    const text = reachText(['https://192.0.2.7:8484', 'https://[2001:db8::7]:8484']);
    expect(text).toContain('https://192.0.2.7:8484, https://[2001:db8::7]:8484');
    expect(text).not.toBe(de.setupBinding);
  });

  it('says nothing of a tunnel or of loopback on a LAN page, in both languages', () => {
    openedAt('192.0.2.7', '192.0.2.7:8484');
    expect(overLoopback()).toBe(false);
    for (const l of ['de', 'en'] as const) {
      setLang(l);
      const text = reachText(['https://192.0.2.7:8484']);
      expect(text).toContain('192.0.2.7:8484');
      expect(text).not.toMatch(/tunnel|loopback|127\.0\.0\.1/i);
    }
  });
});

describe('the critical note of the SSH service', () => {
  it('keeps the tunnel sentence on loopback and drops it on the LAN', () => {
    openedAt('localhost', 'localhost:8484');
    expect(criticalNote('ssh')).toBe(de['actCritical.ssh']);
    openedAt('oarfish-test.local', 'oarfish-test.local:8484');
    expect(criticalNote('ssh')).toBe(de['actCritical.sshLan']);
    expect(criticalNote('ssh')).not.toMatch(/Tunnel/);
    setLang('en');
    expect(criticalNote('ssh')).toBe(en['actCritical.sshLan']);
  });
});

describe('lanAddresses', () => {
  const answer = (body: unknown, ok = true) => vi.stubGlobal('fetch', vi.fn(async () => ({ ok, json: async () => body })));

  it('turns the addresses of /healthz into links', async () => {
    answer({ status: 'ok', lan: { addresses: ['192.0.2.7', '2001:db8::7'], cert_sha256: '' } });
    expect(await lanAddresses()).toEqual(['https://192.0.2.7:8484', 'https://[2001:db8::7]:8484']);
  });

  it('is empty when the LAN is off, unknown, malformed or the request fails', async () => {
    answer({ status: 'ok' });
    expect(await lanAddresses()).toEqual([]);
    answer({ lan: { addresses: 'x' } });
    expect(await lanAddresses()).toEqual([]);
    answer({ lan: { addresses: ['<script>', 7] } });
    expect(await lanAddresses()).toEqual([]);
    answer({}, false);
    expect(await lanAddresses()).toEqual([]);
    vi.stubGlobal('fetch', vi.fn(async () => { throw new Error('offline'); }));
    expect(await lanAddresses()).toEqual([]);
  });
});
