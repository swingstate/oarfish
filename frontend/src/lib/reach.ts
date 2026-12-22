// Where the page was opened from decides which sentences are true (ADR 0012 N7
// item 5, docs/UI.md "Text rules"): the sentences about an SSH tunnel and
// "loopback only" belong to a page opened over loopback.

/** Whether a host name or literal address (with or without brackets) is loopback. */
export function isLoopbackHost(host: string): boolean {
  const h = host.replace(/^\[|\]$/g, '').toLowerCase();
  return h === 'localhost' || h === '::1' || /^127\.\d{1,3}\.\d{1,3}\.\d{1,3}$/.test(h);
}

/** Whether this page was opened over the loopback listener (or a tunnel to it). */
export function overLoopback(): boolean {
  return isLoopbackHost(location.hostname);
}
