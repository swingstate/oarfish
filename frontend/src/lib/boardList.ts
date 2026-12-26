import { postJSON, type SendResult } from './session';

// Board profile lists (ADR 0026): downloaded by the service or uploaded as two
// files. Only a list signed by the owner is taken.
export type BoardListResult = 'installed' | 'current' | 'missing' | 'refused' | 'files' | 'unavailable';

const results: Record<string, BoardListResult> = {
  board_list_old: 'current',
  board_list_missing: 'missing',
  board_list_invalid: 'refused',
  board_list_signature: 'refused',
  board_list_conflict: 'refused',
};

async function answer(sent: Promise<SendResult>): Promise<BoardListResult> {
  const r = await sent;
  if (!r.ok) return results[r.code] ?? 'unavailable';
  return (r.body as { changed?: boolean } | null)?.changed ? 'installed' : 'current';
}

export function checkBoardList(fetchFn: typeof fetch = fetch): Promise<BoardListResult> {
  return answer(postJSON('/api/v1/boards/check', {}, fetchFn));
}

/** The two files boards.json and boards.json.sig, told apart by their ending. */
export async function uploadBoardList(files: File[], fetchFn: typeof fetch = fetch): Promise<BoardListResult> {
  const signature = files.find((f) => f.name.endsWith('.sig'));
  const list = files.find((f) => !f.name.endsWith('.sig'));
  if (files.length !== 2 || !signature || !list) return 'files';
  return answer(postJSON('/api/v1/boards/upload', { list: await list.text(), signature: await signature.text() }, fetchFn));
}
