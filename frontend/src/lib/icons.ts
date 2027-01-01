// Own icon set: 24 by 24 outline icons drawn as plain SVG paths, no icon
// library and no third-party licence. Icons are decorative; text carries the
// meaning (WCAG 1.4.1), so Icon.svelte always renders them aria-hidden.

export const iconPaths = {
  // Four tiles (the entry Apps).
  apps: ['M4 4h6v6H4z', 'M14 4h6v6h-6z', 'M4 14h6v6H4z', 'M14 14h6v6h-6z'],
  home: ['M3 11l9-8 9 8', 'M5 10v10h14V10', 'M10 20v-6h4v6'],
  device: ['M3 5h18a1 1 0 0 1 1 1v12a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1z', 'M6 9h5', 'M6 13h12', 'M18 9h.01'],
  chip: [
    'M7 6h10a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H7a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1z',
    'M10 10h4v4h-4z',
    'M9 3v3M15 3v3M9 18v3M15 18v3M3 9h3M3 15h3M18 9h3M18 15h3',
  ],
  memory: ['M3 7h18a1 1 0 0 1 1 1v8a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1V8a1 1 0 0 1 1-1z', 'M7 17v3M12 17v3M17 17v3', 'M6 11h2M11 11h2M16 11h2'],
  thermometer: ['M14 14.8V5a2 2 0 0 0-4 0v9.8a4 4 0 1 0 4 0z'],
  drive: ['M3 14h18a1 1 0 0 1 1 1v4a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1v-4a1 1 0 0 1 1-1z', 'M5 14l2.5-9h9L19 14', 'M6 17h.01M10 17h4'],
  // Kinds of drives and the marks of the page Speicher (ST2).
  nvme: ['M4 9h16a1 1 0 0 1 1 1v4a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1v-4a1 1 0 0 1 1-1z', 'M7 15v3M12 15v3M17 15v3'],
  usb: ['M9 11V5a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v6', 'M8 11h8a1 1 0 0 1 1 1v7a1 1 0 0 1-1 1H8a1 1 0 0 1-1-1v-7a1 1 0 0 1 1-1z'],
  card: ['M8 3h8l4 5v12a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1V6z', 'M9 8v3M12 8v3M15 8v3'],
  more: ['M5 12h.01M12 12h.01M19 12h.01'],
  plus: ['M12 5v14M5 12h14'],
  folder: ['M3 6a1 1 0 0 1 1-1h5l2 2h9a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1z'],
  file: ['M6 3h8l5 5v12a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1z', 'M14 3v5h5'],
  link: ['M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1', 'M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1'],
  up: ['M12 19V5', 'M6 11l6-6 6 6'],
  // The page Dateien.
  upload: ['M12 16V5', 'M7 9.5l5-5 5 5', 'M4 20h16'],
  foldernew: ['M3 6a1 1 0 0 1 1-1h5l2 2h9a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1z', 'M12 10v6M9 13h6'],
  connect: ['M4 6c0-1.6 3.6-2.8 8-2.8S20 4.4 20 6s-3.6 2.8-8 2.8S4 7.6 4 6z', 'M4 6v12c0 1.6 3.6 2.8 8 2.8s8-1.2 8-2.8V6', 'M12 12v6M9 15h6'],
  copy: ['M5 4h9a1 1 0 0 1 1 1v9a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1z', 'M9 20h10a1 1 0 0 0 1-1V9'],
  move: ['M4 12h15', 'M13.5 6.5L19 12l-5.5 5.5'],
  search: ['M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14z', 'M20 20l-4-4'],
  list: ['M4 6h16M4 12h16M4 18h16'],
  filter: ['M4 6h16M7 12h10M10 18h4'],
  select: ['M5 4h14a1 1 0 0 1 1 1v14a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1z', 'M8 12l3 3 5-6'],
  trash: ['M4 7h16', 'M9 7V4h6v3', 'M6 7l1 13h10l1-13', 'M10 11v5M14 11v5'],
  close: ['M6 6l12 12M18 6L6 18'],
  image: ['M4 5h16a1 1 0 0 1 1 1v12a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1z', 'M8.5 8.5a1.5 1.5 0 1 0 0 3 1.5 1.5 0 0 0 0-3z', 'M4 18l6-5 3 2.5 3-3 5 4.5'],
  music: ['M9 18V6l11-2v12', 'M6.5 15.5a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5z', 'M17.5 13.5a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5z'],
  video: ['M4 6h11a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1z', 'M16 10l5-3v10l-5-3'],
  archive: ['M4 8l8-4.5L20 8v8l-8 4.5L4 16z', 'M4 8l8 4.5L20 8', 'M12 12.5V20'],
  code: ['M8 8l-4 4 4 4', 'M16 8l4 4-4 4', 'M13.5 5l-3 14'],
  download: ['M12 4v11', 'M7 10.5l5 5 5-5', 'M4 20h16'],
  network: ['M12 3a2 2 0 1 0 0 4 2 2 0 0 0 0-4z', 'M5 17a2 2 0 1 0 0 4 2 2 0 0 0 0-4z', 'M19 17a2 2 0 1 0 0 4 2 2 0 0 0 0-4z', 'M12 7v4M12 11l-6 6M12 11l6 6'],
  wifi: ['M5 12.55a11 11 0 0 1 14.08 0', 'M1.42 9a16 16 0 0 1 21.16 0', 'M8.53 16.11a6 6 0 0 1 6.95 0', 'M12 20h.01'],
  ethernet: ['M5 8h14a1 1 0 0 1 1 1v8a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V9a1 1 0 0 1 1-1z', 'M8 11v3M12 11v3M16 11v3', 'M12 18v3'],
  info: ['M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18z', 'M12 11v5', 'M12 8h.01'],
  warning: ['M10.3 3.9L2.4 17.5A2 2 0 0 0 4.1 20.5h15.8a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z', 'M12 9.5v4', 'M12 17h.01'],
  critical: ['M8 2.5h8L21.5 8v8L16 21.5H8L2.5 16V8z', 'M12 7.5v5', 'M12 16h.01'],
  success: ['M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18z', 'M8 12.5l2.7 2.7L16 9.5'],
  clock: ['M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18z', 'M12 7v5l3 2'],
  user: ['M12 4a4 4 0 1 0 0 8 4 4 0 0 0 0-8z', 'M4 21a8 8 0 0 1 16 0'],
  lock: ['M6 11h12a1 1 0 0 1 1 1v8a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1v-8a1 1 0 0 1 1-1z', 'M8 11V8a4 4 0 0 1 8 0v3', 'M12 15v2'],
  update: ['M20 12a8 8 0 0 1-14 5.3', 'M4 12a8 8 0 0 1 14-5.3', 'M18 2.5v4.2h-4.2', 'M6 21.5v-4.2h4.2'],
  // Two sliders (the Settings entry, SET1).
  settings: ['M4 8h9M17 8h3', 'M4 16h3M11 16h9', 'M15 6a2 2 0 1 0 0 4 2 2 0 0 0 0-4z', 'M9 14a2 2 0 1 0 0 4 2 2 0 0 0 0-4z'],
  // A heartbeat trace (the Activity entry, mockup V3.1).
  activity: ['M3 12h4l2.5-7 4 14 2.5-7h5'],
  // A cog wheel (the choice of the drive on the Dashboard).
  gear: [
    'M12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6z',
    'M10.5 3h3l.5 2.3 1.8.8 2-1.3 2.1 2.1-1.3 2 .8 1.8 2.3.5v3l-2.3.5-.8 1.8 1.3 2-2.1 2.1-2-1.3-1.8.8-.5 2.3h-3l-.5-2.3-1.8-.8-2 1.3-2.1-2.1 1.3-2-.8-1.8-2.3-.5v-3l2.3-.5.8-1.8-1.3-2 2.1-2.1 2 1.3 1.8-.8z',
  ],
  // A puzzle piece (the Erweiterungen entry, VR1a).
  puzzle: ['M9 5a2 2 0 0 1 4 0v1h4a1 1 0 0 1 1 1v4h1a2 2 0 0 1 0 4h-1v4a1 1 0 0 1-1 1h-4v-1a2 2 0 0 0-4 0v1H5a1 1 0 0 1-1-1v-4h1a2 2 0 0 0 0-4H4V7a1 1 0 0 1 1-1h4z'],
  // The actions of an app on a phone (the page Apps).
  start: ['M8 5l11 7-11 7z'],
  stop: ['M7 6h10a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H7a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1z'],
  restart: ['M20 12a8 8 0 1 1-2.4-5.7', 'M20 3.5V8h-4.5'],
  open: ['M14 4h6v6', 'M20 4l-9 9', 'M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5'],
  // A power symbol: an open ring with a bar (the restart and shutdown card, G7.5).
  power: ['M12 3v8', 'M7.05 6.05a7 7 0 1 0 9.9 0'],
} as const satisfies Record<string, readonly string[]>;

export type IconName = keyof typeof iconPaths;

/**
 * The icon for an interface kind from the API (`wifi`, `ethernet`, `other`).
 * A kind this version does not know gets the neutral generic icon, never a
 * guess from the name of the interface.
 */
export function kindIcon(kind: string): IconName {
  return kind === 'wifi' ? 'wifi' : kind === 'ethernet' ? 'ethernet' : 'network';
}
