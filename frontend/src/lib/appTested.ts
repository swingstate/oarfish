import { formatDay } from './format';
import { fmt, t } from './i18n';
import type { VerifiedApps } from './plugins.svelte';

/** On what and when an app was tested, or that it was not on this hardware (ADR 0023 C). */
export function testedText(v: VerifiedApps, app: string | undefined): string {
  const date = app ? v.apps[app] : undefined;
  return date ? fmt('appsTestedOn', { hardware: v.hardware, system: v.system, date: formatDay(date) ?? date }) : t.appsTestedNot;
}
