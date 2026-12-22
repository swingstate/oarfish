// The sentences that depend on where the page was opened (ADR 0012 N7 item 5).
import { afterEach, describe, expect, it, vi } from 'vitest';
import { de, en } from './i18n';
import { isLoopbackHost } from './reach';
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
