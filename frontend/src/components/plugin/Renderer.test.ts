import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, within } from '@testing-library/svelte';
import Elements from './lazy/Elements.svelte';
import { probeEntry } from '../../lib/plugins.fixtures';
import { fieldProblem, parsePluginHash, ptext, type Elem } from '../../lib/plugins.svelte';
import { fmt, t } from '../../lib/i18n';
import { setLang } from '../../lib/lang.svelte';

afterEach(() => vi.unstubAllGlobals());

const plugin = probeEntry();

function show(elems: Elem[], onaction = vi.fn(), onmore?: (c: string) => void) {
  const r = render(Elements, { elems, plugin, level: 3, prefix: 'x', onaction, onmore });
  return { ...r, onaction };
}

// One element of each kind of contract table C-4.
const every: Elem[] = [
  { type: 'text', text_key: 'plg.probe.text', params: { who: '<b>alle</b>' } },
  { type: 'status', tone: 'success', label_key: 'plg.probe.status.ready' },
  { type: 'key_value', rows: [{ label_key: 'plg.probe.label', value: '<i>roh</i>', mono: true }] },
  {
    type: 'table',
    columns: ['plg.probe.col'],
    table_rows: [{ cells: [{ data: '<script>x</script>' }], actions: [{ type: 'action', action: 'ping', label_key: 'plg.probe.action.ping' }] }],
    cursor: 'next1',
  },
  { type: 'meter', value: 0.42, label_key: 'plg.probe.meter', level: 'relevant', value_text: '42 %' },
  { type: 'notice', tone: 'warning', text_key: 'plg.probe.notice' },
  { type: 'empty', title_key: 'plg.probe.empty' },
  { type: 'group', title_key: 'plg.probe.group', children: [{ type: 'text', data: 'im Inneren' }] },
  { type: 'action', action: 'ping', label_key: 'plg.probe.action.ping', tone: 'critical' },
  {
    type: 'form',
    action: 'save',
    submit_key: 'plg.probe.form.save',
    fields: [
      { name: 'name', kind: 'text', label_key: 'plg.probe.field', required: true, max_length: 8, pattern_id: 'simple_name' },
      { name: 'key', kind: 'secret', label_key: 'plg.probe.secret', value: 'never-shown' },
    ],
  },
  { type: 'plan', lines: [{ kind: 'data', text_key: 'plg.probe.plan', data: '/var/x' }] },
  { type: 'progress', operation: 'abc', phase_key: 'plg.probe.phase' },
  { type: 'output', data: 'line 1\n<b>line 2</b>' },
  { type: 'value_copy', label_key: 'plg.probe.copy', copy: 'ABCD-1234' },
  { type: 'link_external', label_key: 'plg.probe.ext', url: 'https://example.invalid/help' },
  { type: 'link_internal', label_key: 'plg.probe.link', view: 'start' },
];

describe('renderer (contract table C-4)', () => {
  it('draws every element kind with core components; data is text, never markup', () => {
    const { container } = show(every);
    expect(screen.getByText('Ein Absatz für <b>alle</b>.')).toBeTruthy();
    expect(screen.getByText('Bereit')).toBeTruthy();
    expect(screen.getByText('<i>roh</i>')).toBeTruthy();
    expect(screen.getByRole('table')).toBeTruthy();
    expect(screen.getByText('<script>x</script>')).toBeTruthy();
    expect(screen.getByRole('progressbar', { name: 'Arbeitsspeicher' })).toBeTruthy();
    expect(screen.getByText('Ein Hinweis.')).toBeTruthy();
    expect(screen.getByText('Nichts gefunden')).toBeTruthy();
    expect(screen.getByRole('heading', { level: 3, name: 'Gruppe' })).toBeTruthy();
    expect(screen.getByText('im Inneren')).toBeTruthy();
    expect(screen.getByRole('heading', { level: 3, name: t.plgPlanTitle })).toBeTruthy();
    expect(container.querySelectorAll('progress')).toHaveLength(2); // the meter and the progress element
    expect(container.querySelector('pre')?.textContent).toBe('line 1\n<b>line 2</b>');
    expect(screen.getByText('ABCD-1234')).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Zur Startansicht' }).getAttribute('href')).toBe('#/x/probe/start');
    // nothing a plugin sent became an element
    expect(container.querySelector('b, i, script')).toBeNull();
  });

  it('opens an external address only through the dialog "Sie verlassen Oarfish"', async () => {
    const { container } = show([every[14]]);
    expect(container.querySelector('a[href^="https"]')).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Zur Anleitung' }));
    const dialog = screen.getByTestId('x-leave-dialog');
    expect(within(dialog).getByRole('heading', { name: t.plgLeaveTitle })).toBeTruthy();
    expect(dialog.textContent).toContain('https://example.invalid/help');
    expect(dialog.textContent).toContain(fmt('plgLeaveText', { name: 'Probe' }));
    const open = within(dialog).getByRole('link', { name: t.plgLeaveOpen });
    expect(open.getAttribute('target')).toBe('_blank');
    expect(open.getAttribute('rel')).toBe('noopener noreferrer');
  });

  it('keeps a secret field write-only, with the core line naming the plugin', async () => {
    const { onaction } = show([every[9]]);
    const secret = screen.getByLabelText('Schlüssel des Dienstes') as HTMLInputElement;
    expect(secret.type).toBe('password');
    expect(secret.value).toBe('');
    expect(screen.getByText(fmt('plgSecretLine', { name: 'Probe' }))).toBeTruthy();
    // validation of the closed set: required, then the pattern
    await fireEvent.click(screen.getByRole('button', { name: 'Speichern' }));
    expect(screen.getByText(t.plgFieldRequired)).toBeTruthy();
    expect(onaction).not.toHaveBeenCalled();
    const name = screen.getByLabelText('Name') as HTMLInputElement;
    await fireEvent.input(name, { target: { value: 'Bad Name' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Speichern' }));
    expect(screen.getByText(t.plgFieldPattern)).toBeTruthy();
    await fireEvent.input(name, { target: { value: 'good' } });
    await fireEvent.input(secret, { target: { value: 's3cret' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Speichern' }));
    expect(onaction).toHaveBeenCalledWith(expect.objectContaining({ action: 'save' }), { name: 'good', key: 's3cret' });
    // the secret is gone from the field after sending
    expect(secret.value).toBe('');
  });

  it('sends actions with their name only, and the cursor for the next part', async () => {
    const onmore = vi.fn();
    const { onaction } = show([every[3], every[8]], vi.fn(), onmore);
    const buttons = screen.getAllByRole('button', { name: 'Ping senden' });
    await fireEvent.click(buttons[0]);
    await fireEvent.click(screen.getByRole('button', { name: t.plgLoadMore }));
    expect(onaction).toHaveBeenCalledWith(expect.objectContaining({ action: 'ping' }), {});
    expect(onmore).toHaveBeenCalledWith('next1');
  });

  it('copies a value with its own button', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText } });
    show([every[13]]);
    await fireEvent.click(screen.getByRole('button', { name: `${t.plgCopy}: Code` }));
    expect(writeText).toHaveBeenCalledWith('ABCD-1234');
  });

  it('uses the plugin texts of the chosen language and never the core texts', () => {
    setLang('en');
    expect(ptext(plugin, 'plg.probe.name')).toBe('EN plg.probe.name');
    expect(ptext(plugin, 'navDashboard')).toBe('');
    setLang('de');
  });

  it('checks form values with the closed validators', () => {
    expect(fieldProblem({ name: 'n', kind: 'number', label_key: 'k', min: 1, max: 5 }, '9')?.key).toBe('plgFieldRange');
    expect(fieldProblem({ name: 'n', kind: 'number', label_key: 'k' }, '1.5')?.key).toBe('plgFieldNumber');
    expect(fieldProblem({ name: 'n', kind: 'text', label_key: 'k', max_length: 3 }, 'abcd')?.key).toBe('plgFieldTooLong');
    expect(fieldProblem({ name: 'n', kind: 'select', label_key: 'k', options: [{ value: 'a', label_key: 'k' }] }, 'b')).not.toBeNull();
    expect(fieldProblem({ name: 'n', kind: 'text', label_key: 'k', pattern_id: 'digits' }, '123')).toBeNull();
  });

  it('reads only plugin page addresses of the closed form', () => {
    expect(parsePluginHash('#/x/probe/start')).toEqual({ id: 'probe', view: 'start' });
    for (const h of ['#/x/Probe/start', '#/x/probe/../settings', '#/x/probe', '#/x/p/start', '#/x/probe/start?x=1']) expect(parsePluginHash(h)).toBeNull();
  });
});
