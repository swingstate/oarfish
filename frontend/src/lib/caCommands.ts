// The commands of the card "Eigenes Zertifikat" (ADR 0012 A9). Each command
// carries the certificate itself, so it loads nothing: what becomes trusted is
// what the page holds. The argument is the DER file in base64, which has no
// character a shell reads.

export const caSystems = ['mac', 'iphone', 'windows', 'linux', 'android'] as const;
export type CaSystem = (typeof caSystems)[number];

/** The tab that fits the browser the page runs in. */
export function caSystemOf(userAgent: string): CaSystem {
  if (/iPhone|iPad/.test(userAgent)) return 'iphone';
  if (/Android/.test(userAgent)) return 'android';
  if (/Windows/.test(userAgent)) return 'windows';
  if (/Mac/.test(userAgent)) return 'mac';
  if (/Linux/.test(userAgent)) return 'linux';
  return 'mac';
}

/** macOS: into the keychain of the person, trusted for web pages only. */
export const macCommand = (der: string) =>
  `f=$(mktemp) && echo ${der} | base64 --decode > "$f" && security add-trusted-cert -r trustRoot -p ssl -k ~/Library/Keychains/login.keychain-db "$f"`;

/** Windows PowerShell: into the store of the person; Windows asks once. */
export const windowsCommand = (der: string) =>
  `$f="$env:TEMP\\oarfish-ca.cer"; [IO.File]::WriteAllBytes($f,[Convert]::FromBase64String('${der}')); certutil -user -addstore Root $f`;

/** Debian and Ubuntu: into the store of the system. */
export const linuxCommand = (der: string) =>
  `echo ${der} | base64 --decode | openssl x509 -inform der | sudo tee /usr/local/share/ca-certificates/oarfish.crt >/dev/null && sudo update-ca-certificates`;

/** Chrome on Linux keeps its own list. */
export const linuxChromeCommand = 'certutil -d sql:$HOME/.pki/nssdb -A -a -t C,, -n Oarfish -i /usr/local/share/ca-certificates/oarfish.crt';

/** The certificate of the authority in base64, or null when it cannot be read. */
export async function fetchCaBase64(fetchFn: typeof fetch = fetch): Promise<string | null> {
  try {
    const res = await fetchFn('/ca.crt', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(10000) });
    if (!res.ok) return null;
    const bytes = new Uint8Array(await res.arrayBuffer());
    return bytes.length > 0 ? btoa(String.fromCharCode(...bytes)) : null;
  } catch {
    return null;
  }
}
