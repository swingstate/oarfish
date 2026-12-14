// The shared confirmation (VR1a). jsdom has no showModal and close: the stand-in
// sets and removes the open attribute; the focus trap and the inert page are the
// browser's.
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import ConfirmDialog from './ConfirmDialog.svelte';
import { t } from '../lib/i18n';

beforeAll(() => {
  const proto = HTMLDialogElement.prototype as unknown as { showModal: () => void; close: () => void };
  proto.showModal = function (this: HTMLDialogElement) {
    this.setAttribute('open', '');
  };
  proto.close = function (this: HTMLDialogElement) {
    this.removeAttribute('open');
  };
});
afterEach(() => {
  cleanup();
  document.body.innerHTML = '';
});

const settle = async () => {
  await tick();
  await tick();
};

function props(extra: Record<string, unknown> = {}) {
  return {
    id: 'act',
    title: 'Titel?',
    target: 'Ziel A',
    effect: 'Wirkung B',
    permission: 'Recht C',
    fallback: 'Weg D',
    confirmLabel: 'Tun',
    busyLabel: 'Läuft …',
    onconfirm: vi.fn(),
    onclose: vi.fn(),
    ...extra,
  };
}

const dialog = () => screen.getByTestId('act-dialog') as HTMLDialogElement;
const button = (id: string) => screen.getByTestId(id) as HTMLButtonElement;

describe('ConfirmDialog', () => {
  it('opens as a dialog with the focus on the title and the four facts as a description list', async () => {
    render(ConfirmDialog, { props: props() });
    await settle();
    expect(dialog().hasAttribute('open')).toBe(true);
    expect(document.activeElement).toBe(screen.getByRole('heading', { level: 2, name: 'Titel?' }));
    const terms = Array.from(dialog().querySelectorAll('dt')).map((d) => d.textContent);
    expect(terms).toEqual([t.confirmTarget, t.confirmEffect, t.confirmPermission, t.confirmFallback]);
    expect(Array.from(dialog().querySelectorAll('dd')).map((d) => d.textContent)).toEqual(['Ziel A', 'Wirkung B', 'Recht C', 'Weg D']);
    expect(button('act-confirm').className).toContain('primary');
  });

  it('gives the danger frame to a confirmation that cannot be taken back', async () => {
    render(ConfirmDialog, { props: props({ danger: true }) });
    await settle();
    expect(button('act-confirm').className).toContain('danger');
  });

  it('confirm, cancel, Escape and the browser cancel call the handlers; a click on the backdrop does nothing', async () => {
    const p = props();
    render(ConfirmDialog, { props: p });
    await settle();
    await fireEvent.click(button('act-confirm'));
    expect(p.onconfirm).toHaveBeenCalledTimes(1);
    await fireEvent.click(dialog());
    expect(p.onclose).not.toHaveBeenCalled();
    await fireEvent.click(button('act-cancel'));
    await fireEvent.keyDown(dialog(), { key: 'Escape' });
    await fireEvent(dialog(), new Event('cancel', { cancelable: true }));
    expect(p.onclose).toHaveBeenCalledTimes(3);
  });

  it('while busy: both buttons are off, the label says so, and Escape does not close', async () => {
    const p = props({ busy: true });
    render(ConfirmDialog, { props: p });
    await settle();
    expect(button('act-confirm').disabled).toBe(true);
    expect(button('act-confirm').textContent).toBe('Läuft …');
    expect(button('act-cancel').disabled).toBe(true);
    await fireEvent.keyDown(dialog(), { key: 'Escape' });
    await fireEvent(dialog(), new Event('cancel', { cancelable: true }));
    expect(p.onclose).not.toHaveBeenCalled();
  });

  it('shows the error as an alert', async () => {
    render(ConfirmDialog, { props: props({ error: { text: 'Fehlgeschlagen.', seq: 1 } }) });
    await settle();
    expect(screen.getByRole('alert').textContent).toBe('Fehlgeschlagen.');
  });

  it('gives the focus back to the opener when it closes, and stays in the page without content', async () => {
    const opener = document.body.appendChild(document.createElement('button'));
    opener.focus();
    const { rerender } = render(ConfirmDialog, { props: props() });
    await settle();
    expect(document.activeElement).not.toBe(opener);
    await rerender(props({ open: false }));
    await settle();
    expect(dialog().hasAttribute('open')).toBe(false);
    expect(dialog().textContent?.trim()).toBe('');
    expect(document.activeElement).toBe(opener);
  });

  it('waits for a disabled opener and takes the focus back when it is enabled again', async () => {
    const opener = document.body.appendChild(document.createElement('button'));
    opener.focus();
    const { rerender } = render(ConfirmDialog, { props: props() });
    await settle();
    opener.disabled = true;
    await rerender(props({ open: false }));
    await settle();
    expect(document.activeElement).not.toBe(opener);
    opener.disabled = false;
    await settle();
    expect(document.activeElement).toBe(opener);
  });
});
