import { cleanup, render, screen } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
import { publishEntry, publishScenarios, setupAnswer } from '../../../lib/publish.fixtures';
import PublishCard from './PublishCard.svelte';

// The card "Veröffentlichen" of the Dashboard (PUB2): state, update warning,
// link to the page, and no actions (ORB-DASH-007).

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function answer(pub: unknown, status = 200): void {
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(pub), { status })));
}

const plugin = publishEntry();

test('shows the state and the link to the page', async () => {
  answer(setupAnswer());
  render(PublishCard, { plugin, view: 'start' });
  expect((await screen.findByTestId('publish-card-state')).textContent).toBe('Eingerichtet');
  expect(screen.getByTestId('publish-card-link').getAttribute('href')).toBe('#/x/publish/start');
  // No actions on the Dashboard.
  expect(screen.queryByRole('button')).toBeNull();
});

test('shows not set up, switched off and the update warning', async () => {
  const scenarios = publishScenarios();
  answer(scenarios['publish-not-setup']!);
  const first = render(PublishCard, { plugin, view: 'start' });
  expect((await screen.findByTestId('publish-card-state')).textContent).toBe('Nicht eingerichtet');
  first.unmount();

  answer(scenarios['publish-off']!);
  const second = render(PublishCard, { plugin, view: 'start' });
  expect((await screen.findByTestId('publish-card-state')).textContent).toBe('Abgeschaltet');
  expect((await screen.findByTestId('publish-card-off')).textContent).toContain('abgeschaltet');
  second.unmount();

  answer(scenarios['publish-update']!);
  render(PublishCard, { plugin, view: 'start' });
  expect(await screen.findByTestId('publish-card-update')).toBeTruthy();
  expect((screen.getByTestId('publish-card-state')).textContent).toBe('Eingerichtet');
});

test('shows not available when the state cannot be read', async () => {
  answer(publishScenarios()['publish-error']!);
  render(PublishCard, { plugin, view: 'start' });
  expect((await screen.findByTestId('publish-card-state')).textContent).toBe('Nicht verfügbar');
  cleanup();
  answer({}, 503);
  render(PublishCard, { plugin, view: 'start' });
  expect((await screen.findByTestId('publish-card-state')).textContent).toBe('Nicht verfügbar');
});
