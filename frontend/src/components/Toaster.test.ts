import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { showToast, toasts } from '../lib/toast.svelte';
import Toaster from './Toaster.svelte';

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

describe('Toaster', () => {
  it('shows a message as a status, and it goes after 8 seconds unless the pointer is on it', async () => {
    vi.useFakeTimers();
    render(Toaster);
    expect(screen.queryByRole('status')).toBeNull();
    showToast('gespeichert');
    await tick();
    const box = screen.getByRole('status').parentElement!;
    await fireEvent.pointerEnter(box);
    vi.advanceTimersByTime(20000);
    expect(toasts()).toHaveLength(1);
    await fireEvent.pointerLeave(box);
    vi.advanceTimersByTime(8000);
    await tick();
    expect(screen.queryByRole('status')).toBeNull();
  });

  it('keeps at most three and closes on the button', async () => {
    render(Toaster);
    for (const text of ['a', 'b', 'c', 'd']) showToast(text);
    await tick();
    expect(toasts().map((m) => m.text)).toEqual(['b', 'c', 'd']);
    await fireEvent.click(screen.getAllByRole('button')[0]!);
    expect(toasts().map((m) => m.text)).toEqual(['c', 'd']);
  });
});
