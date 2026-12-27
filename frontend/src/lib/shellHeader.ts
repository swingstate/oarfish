// What the app shell hands to the header strip of every page (VR1a): the user
// menu and the update notice. PageHeader reads it from the Svelte context;
// outside the shell (sign-in, setup) there is none.
import type { Snippet } from 'svelte';

export const SHELL_HEADER = Symbol('oarfish.shell-header');

export interface ShellHeader {
  readonly account?: Snippet;
  readonly notice?: Snippet;
  /** On a phone, where the back link of the top bar leads; none on the pages of the tab bar. */
  readonly back?: string;
}
