// The areas of the page Einstellungen (D-C135). The update controls are an area of
// that page, not a page of their own: `#/settings` is the general area and
// `#/settings/update` the update area. Both are the one route "settings".

export type SettingsArea = 'general' | 'update';

export const SETTINGS_GENERAL_HASH = '#/settings';
export const SETTINGS_UPDATE_HASH = '#/settings/update';

/** The area an address fragment asks for; anything else is the general area. */
export function settingsArea(hash: string): SettingsArea {
  return hash === SETTINGS_UPDATE_HASH ? 'update' : 'general';
}
