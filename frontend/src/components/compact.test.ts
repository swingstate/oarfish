// FoldCard, Switch and StepList (docs/UI.md, "Shared components").
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import FoldCard from './FoldCard.svelte';
import StepList from './StepList.svelte';
import Switch from './Switch.svelte';
import { t } from '../lib/i18n';

afterEach(cleanup);
const snippet = (html: string) => createRawSnippet(() => ({ render: () => html }));

describe('FoldCard', () => {
  it('is a named region, closed at first, with its aside in the head', () => {
    render(FoldCard, { id: 'demo', title: 'Demo', aside: snippet('<span>3 von 5</span>'), children: snippet('<p>Inhalt</p>') });
    const card = screen.getByRole('region', { name: 'Demo' });
    expect(card.querySelector('details')!.open).toBe(false);
    expect(card.querySelector('summary')!.textContent).toContain('3 von 5');
    expect(card.querySelector('summary h2')!.textContent).toBe('Demo');
  });
});

describe('Switch', () => {
  it('is a native checkbox with the role switch, its name and its state in words', () => {
    render(Switch, { label: 'Hinweise', checked: true, onchange: () => {} });
    const box = screen.getByRole('switch', { name: 'Hinweise' }) as HTMLInputElement;
    expect(box.type).toBe('checkbox');
    expect(box.checked).toBe(true);
    expect(box.closest('label')!.textContent).toContain(t.setOn);
  });

  it('reports the wanted value and shows the old one until the page gives the new one', async () => {
    const onchange = vi.fn();
    const { rerender } = render(Switch, { label: 'Hinweise', checked: false, onchange });
    const box = screen.getByRole('switch') as HTMLInputElement;
    await fireEvent.click(box);
    expect(onchange).toHaveBeenCalledExactlyOnceWith(true);
    expect(box.checked).toBe(false);
    await rerender({ checked: true });
    expect(box.checked).toBe(true);
  });
});

describe('StepList', () => {
  it('is an ordered list that says the state of each step in words and marks the current one', () => {
    render(StepList, { label: 'Schritte', steps: ['a', 'b', 'c'].map((id) => ({ id, text: id })), current: 1 });
    const items = Array.from(screen.getByRole('list', { name: 'Schritte' }).querySelectorAll('li'));
    expect(items.map((li) => li.getAttribute('aria-current'))).toEqual([null, 'step', null]);
    expect(items.map((li) => li.querySelector('.state')!.textContent)).toEqual([t.updStepDone, t.updStepCurrent, t.updStepPending]);
  });
});
