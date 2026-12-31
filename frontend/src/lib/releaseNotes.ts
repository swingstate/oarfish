/**
 * The release notes of the version that serves this page. The build embeds
 * them as /release-notes.txt (vite.config.ts, from release/notes/<version>.md,
 * the same file the release publishes); a build without a notes file of its
 * own (a development build, CI) has none. Returns null when anything goes
 * wrong or the text is empty: the dialog shows the empty hint rather than an
 * error, like the version line (fetchVersion). The notes are shown as text,
 * never as markup, like the notes of the update page (ADR 0010 U9).
 */
export async function fetchReleaseNotes(fetchFn: typeof fetch = fetch, timeoutMs = 5000): Promise<string | null> {
  try {
    const res = await fetchFn('/release-notes.txt', { cache: 'no-cache', credentials: 'same-origin', signal: AbortSignal.timeout(timeoutMs) });
    if (!res.ok) return null;
    const text = (await res.text()).trim();
    return text === '' ? null : text;
  } catch {
    return null;
  }
}
