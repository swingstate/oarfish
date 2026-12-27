// What the dialogs of the page Dateien work on (ADR 0017 A3).
import type { TrashItem } from './files.svelte';

export type ChangeKind = 'new' | 'rename' | 'copy' | 'move' | 'delete' | 'newfile' | 'link' | 'chmod' | 'pack' | 'unpack';

export interface Job {
  kind: ChangeKind;
  root: string;
  path: string;
  names: string[];
  destRoot: string;
  destPath: string;
  /** The entries and bytes the count found, null while it runs. */
  counted: { entries: number; bytes: number; skipped: number } | null;
  text: string;
  replace: boolean;
  permanent: boolean;
  error: string | null;
  busy: boolean;
  target: string;
  /** chmod: the permission bits, whether a folder is chosen and whether what is inside changes too. */
  mode: number;
  folders: boolean;
  recursive: boolean;
  /** The name that is taken: the second question before anything is replaced. */
  taken: string | null;
}

/** These are counted before they run. */
export const counts = (j: { kind: ChangeKind; recursive: boolean }): boolean => ['copy', 'move', 'delete', 'pack'].includes(j.kind) || (j.kind === 'chmod' && j.recursive);

export interface Trash {
  root: string;
  path: string;
  items: TrashItem[] | null;
  chosen: string[];
  /** Emptying is asked a second time. */
  sure: boolean;
  error: string | null;
}
