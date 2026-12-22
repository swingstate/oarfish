import { lanUrl } from './settings';

// The rule of a device name (ADR 0014 A9): one DNS label of 1 to 63
// characters, lower-case letters, digits and hyphens, no hyphen at the start or
// the end, not only digits, and not `localhost`. The service and the root side
// check it again; the shared vector backend/internal/hostname/testdata/names.json
// holds the three copies together.
export function hostnameValid(name: string): boolean {
  return name.length <= 63 && /^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/.test(name) && !/^[0-9]+$/.test(name) && name !== 'localhost';
}

/** What the person typed, as the name that is sent: no spaces around it, lower case. */
export function hostnameTyped(input: string): string {
  return input.trim().toLowerCase();
}

/** The address of a name in the local network (ADR 0012 N2). */
export const localUrl = (name: string): string => lanUrl(`${name}.local`);

/** The page was opened under a `.local` name that is not this one: the service refuses it there (ADR 0012 A7 H-4). */
export function openedUnderAnotherName(name: string, host: string = location.hostname): boolean {
  return host.toLowerCase().endsWith('.local') && host.toLowerCase() !== `${name}.local`;
}
