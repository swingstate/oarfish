import { afterEach, describe, expect, it, vi } from 'vitest';
import Toaster from '../Toaster.svelte';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import PluginsPage from './lazy/PluginsPage.svelte';
import { adoptAdmin, clearAdmin } from '../../lib/adminState.svelte';
import { filesAvailable, forgetFiles } from '../../lib/files.svelte';
import { fmt, msg, t } from '../../lib/i18n';
import { overviewOf, probeDetail, probeEntry } from '../../lib/plugins.fixtures';
import { forgetPlugins, type PluginEntry } from '../../lib/plugins.svelte';

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

function stub(entries: PluginEntry[], system = 'ok', detail = probeDetail()) {
  const posts: unknown[] = [];
  const fetchFn = vi.fn(async (url: string, init?: RequestInit) => {
    if (url === '/api/v1/plugins/manage') {
      posts.push(JSON.parse(String(init?.body)));
      return json({ schema_version: 1, code: 'success' });
    }
    if (url.startsWith('/api/v1/plugins/detail')) return json(detail);
    if (url.startsWith('/api/v1/plugins')) return json(overviewOf(entries, system));
    return Promise.reject(new TypeError('offline'));
  });
  vi.stubGlobal('fetch', fetchFn);
  return { fetchFn, posts };
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  forgetPlugins();
  forgetFiles();
  clearAdmin();
});

describe('page "Erweiterungen" (specification 7.2, 7.3)', () => {
  it('reads the registry when it opens and shows each plugin with state and reason in the core words', async () => {
    const { fetchFn } = stub([{ ...probeEntry('installed'), reason: 'new_capabilities', state: 'needs_approval' }]);
    render(PluginsPage);
    expect(await screen.findByTestId('plg-state-probe')).toBeTruthy();
    expect(fetchFn.mock.calls.some((c) => c[0] === '/api/v1/plugins?fresh=1')).toBe(true);
    expect(screen.getByTestId('plg-state-probe').textContent).toBe(msg('plgState.needs_approval'));
    expect(screen.getByTestId('plg-reason-probe').textContent).toBe(msg('plgReason.new_capabilities'));
    expect(screen.getByTestId('plg-approve')).toBeTruthy();
  });

  it('says that extensions are switched off and offers no change (fail closed)', async () => {
    stub([probeEntry('active')], 'disabled');
    render(PluginsPage);
    expect(await screen.findByTestId('plg-disabled')).toBeTruthy();
    expect(screen.getByRole('alert').textContent).toContain(t.plgDisabled);
    await screen.findByTestId('plg-state-probe');
    expect(screen.queryByTestId('plg-deactivate')).toBeNull();
    expect(screen.queryByTestId('plg-remove')).toBeNull();
  });

  it('installs through the dialog of the core with the capabilities, packages, effects and host facts', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    const { posts } = stub([probeEntry('available')]);
    render(PluginsPage);
    await fireEvent.click(await screen.findByTestId('plg-install'));
    const dialog = await screen.findByTestId('plg-install-dialog');
    expect(within(dialog).getByRole('heading', { level: 2, name: fmt('plgDialogInstall', { name: 'Probe' }) })).toBeTruthy();
    expect(within(dialog).getByTestId('plg-dialog-caps').textContent).toContain(msg('plgCap.system.read'));
    expect(dialog.textContent).toContain('Zeigt den Arbeitsspeicher.');
    // the operating systems by their names, never their ids
    expect(dialog.textContent).toContain('arm64, Raspberry Pi OS, Ubuntu');
    expect(dialog.textContent).not.toContain('raspberry_pi_os');
    expect(dialog.textContent).toContain(t.plgDialogNoPackages);
    expect(dialog.textContent).toContain(t.plgDialogNoEffects);
    expect(within(dialog).getByTestId('plg-dialog-host').textContent).toContain(t.plgDialogNoHost);
    expect(dialog.textContent).toContain(t.plgDialogRemovalLine);
    await fireEvent.click(within(dialog).getByTestId('plg-dialog-confirm'));
    await waitFor(() => expect(posts).toEqual([{ id: 'probe', op: 'install' }]));
  });

  it('says of an extension that installs software later what happens now, and the host facts in plain words', async () => {
    const { fetchFn } = stub([probeEntry('available')]);
    const answer = fetchFn.getMockImplementation()!;
    fetchFn.mockImplementation(async (url: string, init?: RequestInit) => {
      if (!String(url).startsWith('/api/v1/plugins/detail')) return answer(url, init);
      const d = probeDetail('available');
      const preflight = 'a'.repeat(64);
      return new Response(
        JSON.stringify({
          ...d,
          capabilities: [...d.capabilities, { id: 'package.install:tailscale', reason_key: 'plg.probe.why', granted: false }],
          host_facts: [
            { kind: 'unit', ref: 'tailscaled.service', state: 'absent', preflight },
            { kind: 'firewall_backend', ref: 'ufw', state: 'active', preflight },
          ],
        }),
      );
    });
    render(PluginsPage);
    await fireEvent.click(await screen.findByTestId('plg-install'));
    const dialog = await screen.findByTestId('plg-install-dialog');
    expect(dialog.textContent).toContain(t.plgDialogLaterPackages);
    expect(dialog.textContent).toContain(t.plgDialogLaterEffects);
    expect(dialog.textContent).toContain(t.plgDialogRemovalPackages);
    // A running service of a firewall is not an active firewall.
    expect(within(dialog).getByTestId('plg-dialog-host').textContent).toContain('Dienst tailscaled (nicht vorhanden), UFW (Dienst läuft)');
  });

  it('removes with the data by default, and keeps it when the person chooses', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    const { posts } = stub([probeEntry('installed')]);
    render(Toaster);
    render(PluginsPage);
    await fireEvent.click(await screen.findByTestId('plg-remove'));
    expect(((await screen.findByTestId('plg-remove-data')) as HTMLInputElement).checked).toBe(true);
    await fireEvent.click(screen.getByTestId('plg-remove-confirm'));
    await waitFor(() => expect(posts).toEqual([{ id: 'probe', op: 'remove' }]));
    expect(await screen.findByText(t.plgDone)).toBeTruthy();
    await waitFor(() => expect((screen.getByTestId('plg-remove') as HTMLButtonElement).disabled).toBe(false));
    await fireEvent.click(screen.getByTestId('plg-remove'));
    await fireEvent.click(await screen.findByTestId('plg-remove-data'));
    await fireEvent.click(screen.getByTestId('plg-remove-confirm'));
    await waitFor(() => expect(posts).toEqual([{ id: 'probe', op: 'remove' }, { id: 'probe', op: 'remove_keep' }]));
  });

  it('offers "Erneut versuchen" for a failed plugin, without the administration mode', async () => {
    const { posts } = stub([{ ...probeEntry('failed'), reason: 'failures', failures: 3 }]);
    render(PluginsPage);
    await fireEvent.click(await screen.findByTestId('plg-retry'));
    await waitFor(() => expect(posts).toEqual([{ id: 'probe', op: 'retry' }]));
  });

  it('shows the self-test of diagnostic.probe on the plugin entry only', async () => {
    stub([probeEntry('active')], 'ok', { ...probeDetail('active'), diagnostic: { state: 'ready', version: '0.2.0' } });
    render(PluginsPage);
    const entry = await screen.findByTestId('plg-entry-probe');
    await waitFor(() => expect(entry.textContent).toContain(t.plgDiagnosticReady));
    expect(within(entry).getByRole('link', { name: fmt('plgOpenPageOf', { name: 'Probe' }) }).getAttribute('href')).toBe('#/x/probe/start');
  });
});

describe('the button "Öffnen" of an extension without a page of its own', () => {
  it('leads to its part of the page Netzwerk, and is not there while it is off', async () => {
    const entry = (state: string): PluginEntry => ({ ...probeEntry(state), id: 'tailscale', contributions: state === 'active' ? [{ point: 'section', page: 'network', view: 'network' }] : [] });
    stub([entry('active')]);
    render(PluginsPage);
    expect((await screen.findByText(t.plgOpenPage)).getAttribute('href')).toBe('#/network/tailscale');
    cleanup();
    forgetPlugins();
    stub([entry('installed')]);
    render(PluginsPage);
    await screen.findByTestId('plg-activate');
    expect(screen.queryByText(t.plgOpenPage)).toBeNull();
  });
});

describe('the extension Files (ADR 0017 A4)', () => {
  const entry = (state: string): PluginEntry => ({ ...probeEntry(state), id: 'files', contributions: state === 'active' ? [{ point: 'page', group: 'system', view: 'manager' }] : [] });

  /** A service whose answer to "are there files" follows the plugin. */
  function service(on: boolean, shares?: unknown) {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url === '/api/v1/files') return json({ schema_version: 1, available: on });
        if (url === '/api/v1/plugins/manage') {
          on = !on;
          return json({ schema_version: 1, code: 'success', shares });
        }
        if (url.startsWith('/api/v1/plugins/detail')) return json(probeDetail());
        return json(overviewOf([entry(on ? 'active' : 'installed')]));
      }),
    );
  }

  it('brings its page when it is switched on, and takes it away again', async () => {
    service(false);
    render(PluginsPage);
    await fireEvent.click(await screen.findByTestId('plg-activate'));
    await waitFor(() => expect(filesAvailable()).toBe(true));
    // Its page is the page Dateien of the core, not one drawn from elements.
    expect((await screen.findByText(t.plgOpenPage)).getAttribute('href')).toBe('#/files');
    await fireEvent.click(screen.getByTestId('plg-deactivate'));
    await waitFor(() => expect(filesAvailable()).toBe(false));
  });

  it('names the shares that are still connected, and says when that is not known', async () => {
    service(true, { known: true, connected: ['nas', 'archiv'] });
    render(PluginsPage);
    await fireEvent.click(await screen.findByTestId('plg-deactivate'));
    expect(await screen.findByText(fmt('plgSharesLeft', { names: 'nas, archiv' }))).toBeTruthy();
    cleanup();
    forgetPlugins();
    service(true, { known: false, connected: [] });
    render(PluginsPage);
    await fireEvent.click(await screen.findByTestId('plg-deactivate'));
    expect(await screen.findByText(t.plgSharesUnknown)).toBeTruthy();
  });
});
