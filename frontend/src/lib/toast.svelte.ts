// Success messages of the whole application. A page says what was done and the
// Toaster shows it at the bottom right; it outlives the page that said it.
// Errors and warnings stay where they happened (FormMessage, Notice).

export interface Toast {
  id: number;
  text: string;
  testid?: string;
}

let seq = 0;
let list = $state.raw<Toast[]>([]);

export function toasts(): Toast[] {
  return list;
}

/** At most three at a time: the oldest one goes. */
export function showToast(text: string, testid?: string): void {
  list = [...list.slice(-2), { id: ++seq, text, testid }];
}

export function dismissToast(id: number): void {
  list = list.filter((t) => t.id !== id);
}

export function clearToasts(): void {
  list = [];
}
