import { t } from './i18n';

/** The names of the five steps of the first start, in order (ONB1). */
export function onboardingSteps(): string[] {
  return [t.onbStepAccount, t.onbStepAccess, t.onbStepDevice, t.onbStepPlugins, t.onbStepDone];
}
