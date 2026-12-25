// The first start after the account (ONB1, ORB-ONB-001 to -005, docs/UI.md "Access states").
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import App from '../App.svelte';
import { adoptAdmin, clearAdmin } from '../lib/adminState.svelte';
import { genericArm64, piZero2W, unsupportedX86 } from '../lib/device.fixtures';
import { FakeEventSource } from '../lib/eventsource.fake';
import { msg, t } from '../lib/i18n';
import { piMetrics } from '../lib/metrics.fixtures';
import { overviewOf, probeEntry } from '../lib/plugins.fixtures';
import { forgetPlugins } from '../lib/plugins.svelte';
import { forgetSession } from '../lib/session';
import { loginRequired, setupRequired, signedIn } from '../lib/session.fixtures';
import { lanOff, lanOn, lanOnFromLan, waiting, withName } from '../lib/settings.fixtures';

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

let routes: Record<string, () => Response | Promise<Response>>;
let calls: string[];

function serve(table: Partial<Record<'settings' | 'device' | 'metrics' | 'plugins', () => Response | Promise<Response>>> = {}): void {
  const settings = table.settings ?? (() => json(200, lanOn));
  const device = table.device ?? (() => json(200, piZero2W));
  const metrics = table.metrics ?? (() => json(200, { ...piMetrics, hostname: 'oarfish-test' }));
  const plugins = table.plugins ?? (() => json(200, overviewOf([probeEntry('available')])));
  routes = {
    'GET /api/v1/session': () => json(200, setupRequired),
    'GET /healthz': () => json(200, { status: 'ok' }),
    'POST /api/v1/setup': () => json(200, signedIn),
    'GET /api/v1/settings': settings,
    'GET /api/v1/device': device,
    'GET /api/v1/metrics': metrics,
    'GET /api/v1/plugins': plugins,
    'GET /api/v1/plugins?fresh=1': plugins,
    'GET /api/v1/account/user': () => json(200, { schema_version: 1, reason: '', name: '', made: false }),
  };
  calls = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init: RequestInit = {}) => {
      const key = `${init.method ?? 'GET'} ${url}`;
      calls.push(key);
      return routes[key]?.() ?? json(404, {});
    }),
  );
}

/** Creates the account and leaves the choice of a user for later. */
async function createAccount(): Promise<void> {
  await toUserStep();
  await screen.findByText(t.huUseExisting!);
  await click(t.onbNextNoUser);
}

async function toUserStep(): Promise<void> {
  render(App);
  await screen.findByTestId('setup');
  for (const [label, value] of [
    [t.setupTokenLabel, '0'.repeat(32)],
    [t.usernameLabel, 'admin-test'],
    [t.passwordLabel, 'Sentinel-Pw-3e9f1c7a'],
    [t.passwordRepeatLabel, 'Sentinel-Pw-3e9f1c7a'],
  ] as const) {
    await fireEvent.input(screen.getByLabelText(label), { target: { value } });
  }
  await fireEvent.submit((screen.getByLabelText(t.setupTokenLabel) as HTMLInputElement).form!);
  await screen.findByTestId('onboarding');
}

const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }));
const heading = (name: string) => screen.getByRole('heading', { level: 1, name });
const current = () => document.querySelector('[aria-current="step"]')?.textContent;

beforeEach(() => {
  FakeEventSource.reset();
  vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => {
  cleanup();
  clearAdmin();
  forgetSession();
  forgetPlugins();
  vi.unstubAllGlobals();
  location.hash = '';
});

describe('first start', () => {
  it('names the six steps before the account exists and asks for nothing of the device', async () => {
    serve();
    render(App);
    await screen.findByTestId('setup');
    const list = screen.getByRole('list', { name: t.onbStepsLabel });
    expect([...list.querySelectorAll('li')].map((li) => li.textContent)).toEqual([t.onbStepAccount, t.onbStepUser, t.onbStepAccess, t.onbStepDevice, t.onbStepPlugins, t.onbStepDone]);
    expect(current()).toBe(t.onbStepAccount);
    expect(calls.filter((c) => c !== 'GET /healthz')).toEqual(['GET /api/v1/session']);
  });

  it('walks all six steps, forwards and back, with the focus on each new heading, and only reads', async () => {
    serve();
    await createAccount();
    await waitFor(() => expect(document.activeElement).toBe(heading(t.onbStepAccess)));
    expect(current()).toBe(t.onbStepAccess);
    await waitFor(() => expect(screen.getByTestId('onb-access').textContent).toContain('https://192.0.2.7:8484'));

    await click(t.onbNext);
    await waitFor(() => expect(document.activeElement).toBe(heading(t.onbStepDevice)));
    expect(screen.getByTestId('onb-hostname').textContent).toContain('oarfish-test');
    expect(screen.getByTestId('onb-support').textContent).toContain(msg('tier.compatible'));

    await click(t.onbNext);
    await waitFor(() => expect(document.activeElement).toBe(heading(t.onbStepPlugins)));
    expect(screen.getByTestId('onb-plugin-probe').textContent).toContain(msg('plgState.available'));
    await click(t.onbBack);
    expect(current()).toBe(t.onbStepDevice);
    await click(t.onbNext);
    await click(t.onbNext);
    await waitFor(() => expect(document.activeElement).toBe(heading(t.onbDoneTitle)));
    expect(screen.getAllByRole('button')).toHaveLength(1);
    // ORB-ONB-004 and -005: the only request that changes anything is the setup.
    expect(calls.filter((c) => !c.startsWith('GET '))).toEqual(['POST /api/v1/setup']);
    await click(t.onbToDashboard);
    expect(await screen.findByTestId('dashboard')).toBeTruthy();
    expect(screen.queryByTestId('onboarding')).toBeNull();
  });

  it('says "this device only" while LAN access is off', async () => {
    serve({ settings: () => json(200, lanOff) });
    await createAccount();
    await waitFor(() => expect(screen.getByTestId('onb-access').textContent).toBe(t.onbLanOff));
  });

  it('shows the addresses when the page was opened from the local network', async () => {
    serve({ settings: () => json(200, lanOnFromLan) });
    await createAccount();
    await waitFor(() => expect(screen.getByTestId('onb-access').textContent).toContain('https://[fd00::7]:8484'));
  });

  it.each([
    ['verified', { ...piZero2W, support: { ...piZero2W.support, tier: 'verified' } }],
    ['community', { ...piZero2W, support: { ...piZero2W.support, tier: 'community' } }],
    ['experimental', { ...piZero2W, support: { ...piZero2W.support, tier: 'experimental' } }],
    ['generic', genericArm64],
    ['unsupported', unsupportedX86],
  ])('shows the support tier %s with its sentence', async (tier, device) => {
    serve({ device: () => json(200, device) });
    await createAccount();
    await click(t.onbNext);
    await waitFor(() => expect(screen.getByTestId('onb-support').textContent).toContain(msg('tier.' + tier)));
    expect(screen.getByTestId('onb-support').textContent).toContain(msg(device.support.explanation_key));
    expect(screen.queryByTestId('onb-generic')?.textContent).toBe(tier === 'generic' ? t.onbGeneric : undefined);
  });

  it.each(['available', 'installed', 'active', 'needs_approval', 'incompatible', 'failed'])('lists a plugin in the state %s', async (state) => {
    serve({ plugins: () => json(200, overviewOf([probeEntry(state)])) });
    await createAccount();
    await click(t.onbNext);
    await click(t.onbNext);
    await waitFor(() => expect(screen.getByTestId('onb-plugin-probe').textContent).toContain(msg('plgState.' + state)));
    expect(screen.getByRole('link', { name: t.onbPluginsLink })).toBeTruthy();
  });

  it('says so when no plugin fits', async () => {
    serve({ plugins: () => json(200, overviewOf([probeEntry('unavailable')])) });
    await createAccount();
    await click(t.onbNext);
    await click(t.onbNext);
    expect(await screen.findByTestId('onb-no-plugin')).toBeTruthy();
    expect(screen.queryByRole('link', { name: t.onbPluginsLink })).toBeNull();
  });

  it('says on each step that it is loading or cannot be read, and goes on', async () => {
    const never = () => new Promise<Response>(() => {});
    serve({ settings: never, device: () => json(500, {}), metrics: () => json(500, {}), plugins: () => json(500, {}) });
    await createAccount();
    expect(screen.getByText(t.onbLoading)).toBeTruthy();
    await click(t.onbNext);
    expect(await screen.findByText(t.onbError)).toBeTruthy();
    await waitFor(() => expect(screen.getByTestId('onb-hostname').textContent).toContain(t.unknownValue));
    await click(t.onbNext);
    expect(await screen.findByText(t.onbError)).toBeTruthy();
    await click(t.onbNext);
    expect(heading(t.onbDoneTitle)).toBeTruthy();
  });

  it('is left for the Dashboard with "skip"', async () => {
    serve();
    await createAccount();
    await click(t.onbSkip);
    expect(await screen.findByTestId('dashboard')).toBeTruthy();
    expect(location.hash).toBe('#/');
  });

  it('is left by its link to Einstellungen', async () => {
    serve();
    await createAccount();
    location.hash = '#/settings';
    window.dispatchEvent(new HashChangeEvent('hashchange'));
    expect(await screen.findByRole('heading', { level: 1, name: t.navSettings })).toBeTruthy();
    expect(screen.queryByTestId('onboarding')).toBeNull();
  });

  it('is not shown after a reload or to an existing account', async () => {
    serve();
    await createAccount();
    cleanup();
    forgetSession();
    routes['GET /api/v1/session'] = () => json(200, signedIn);
    render(App);
    expect(await screen.findByTestId('dashboard')).toBeTruthy();
    expect(screen.queryByTestId('onboarding')).toBeNull();
    cleanup();
    forgetSession();
    routes['GET /api/v1/session'] = () => json(200, loginRequired);
    render(App);
    expect(await screen.findByTestId('login')).toBeTruthy();
    expect(screen.queryByTestId('onboarding')).toBeNull();
  });

  // The mode is closed right after the account is made, and the assistant is not in AppShell.
  async function givePassword(): Promise<void> {
    const input = await screen.findByTestId('adm-password');
    await fireEvent.input(input, { target: { value: 'Sentinel-Pw-3e9f1c7a' } });
    await fireEvent.submit((input as HTMLInputElement).form!);
  }

  it('asks for the password before the device name is changed, and the change goes on', async () => {
    serve({ settings: () => json(200, withName(lanOn)) });
    routes['POST /api/v1/admin'] = () => json(200, { schema_version: 1, admin: { open: true, remaining_seconds: 900 } });
    routes['POST /api/v1/settings'] = () => json(200, waiting('hostname', withName(lanOn, { name: 'oarfish-test-a' })));
    await createAccount();
    await click(t.onbNext);
    await screen.findByTestId('device-name-value');
    await click(t.hnDialogTitle);
    await fireEvent.input(screen.getByLabelText(t.hnField), { target: { value: 'oarfish-test-a' } });
    await click(t.hnSubmit);
    expect(calls).not.toContain('POST /api/v1/settings');
    await givePassword();
    await screen.findByTestId('device-name-pending');
    expect(calls.filter((c) => !c.startsWith('GET '))).toEqual(['POST /api/v1/setup', 'POST /api/v1/admin', 'POST /api/v1/settings']);
  });

  it('says in the step Benutzer that going on without one changes nothing, and only while there is a choice', async () => {
    serve();
    await toUserStep();
    expect((await screen.findByTestId('onb-user-later')).textContent).toBe(t.onbUserLater);
    expect(screen.queryByRole('button', { name: t.onbNext })).toBeNull();
    cleanup();
    forgetSession();
    serve();
    routes['GET /api/v1/account/user'] = () => json(200, { schema_version: 1, reason: '', name: 'user-test', made: false });
    await toUserStep();
    await screen.findByTestId('user-linked');
    expect(screen.queryByTestId('onb-user-later')).toBeNull();
    expect(screen.getByRole('button', { name: t.onbNext })).toBeTruthy();
  });

  it('asks for the password in the step Benutzer, and cancelling gives the choice back', async () => {
    serve();
    await toUserStep();
    await screen.findByText(t.huUseExisting!);
    const choice = screen.getByText(t.huUseExisting!).closest('button')!;
    await fireEvent.click(choice);
    await screen.findByTestId('adm-password');
    await fireEvent.click(screen.getByTestId('adm-cancel'));
    await waitFor(() => expect(screen.queryByTestId('adm-password')).toBeNull());
    expect(choice.disabled).toBe(false);
    expect(calls.filter((c) => !c.startsWith('GET '))).toEqual(['POST /api/v1/setup']);
  });

  it('lets the person change the device name in the step Hardware, and goes on meanwhile (ONB2)', async () => {
    serve({ settings: () => json(200, withName(lanOn)) });
    routes['GET /api/v1/session'] = () => json(200, setupRequired);
    routes['POST /api/v1/settings'] = () => json(200, waiting('hostname', withName(lanOn, { name: 'oarfish-test-a' })));
    await createAccount();
    await click(t.onbNext);
    expect((await screen.findByTestId('device-name-value')).textContent).toBe('oarfish-test');
    expect(screen.queryByTestId('onb-hostname')).toBeNull();
    adoptAdmin({ open: true, remaining_seconds: 900 });
    await click(t.hnDialogTitle);
    await fireEvent.input(screen.getByLabelText(t.hnField), { target: { value: 'oarfish-test-a' } });
    await click(t.hnSubmit);
    await screen.findByTestId('device-name-pending');
    expect(calls.filter((c) => !c.startsWith('GET '))).toEqual(['POST /api/v1/setup', 'POST /api/v1/settings']);
    // The next step does not wait for the confirmation, and going back shows it again.
    await click(t.onbNext);
    expect(heading(t.onbStepPlugins)).toBeTruthy();
    routes['GET /api/v1/settings'] = () => json(200, waiting('hostname', withName(lanOn, { name: 'oarfish-test-a' }), 60));
    await click(t.onbBack);
    expect(screen.getByTestId('device-name-pending')).toBeTruthy();
    // The seconds left are read again, not counted from the first visit.
    await waitFor(() => expect(screen.getByTestId('device-name-countdown').textContent).toContain('60'));
  });
});
