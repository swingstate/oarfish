// One sentence for each refusal of the settings routes (ADR 0012 A5). The
// server's English text is never shown.
import { t, type Texts } from './i18n';

const texts: Record<string, keyof Texts> = {
  path_required: 'setErrPath',
  change_pending: 'setErrPending',
  nothing_pending: 'setErrNothingPending',
  already_in_state: 'setErrAlready',
  lan_off: 'setErrLanOff',
  admin_required: 'setErrAdmin',
  admin_unavailable: 'setErrAdmin',
  apply_failed: 'setErrApply',
  io_error: 'setErrStorage',
  settings_unavailable: 'setErrUnavailable',
  network: 'setErrNetwork',
  tailnet_on: 'setErrTailnetOn',
  tailnet_unavailable: 'setErrTailnetUnavailable',
};

export function settingsErrorText(code: string): string {
  return t[texts[code] ?? 'setErrUnknown'];
}
