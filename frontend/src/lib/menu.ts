/** One line of a menu; a head is a title between groups and cannot be chosen. */
export type MenuEntry =
  | { head: string }
  | { id: string; label: string; key?: string; checked?: boolean; run: () => void };

/** The groups without the empty ones, each under its title. */
export function grouped(groups: { title: string; entries: MenuEntry[] }[]): MenuEntry[] {
  return groups.filter((g) => g.entries.length > 0).flatMap((g) => [{ head: g.title }, ...g.entries]);
}
