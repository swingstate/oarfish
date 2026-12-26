import { fmt, t } from './i18n';
import type { Temperature } from './metrics';

/** A name a person understands for the kernel's name of a temperature sensor. */
export function sensorName(x: Temperature): string {
  if (x.cpu) return t.tempSoc;
  if (x.name === 'rp1_adc') return t.sensorRp1;
  const drive = /^nvme(\d+)( \d+)?$/.exec(x.name);
  if (drive) return fmt('sensorNvme', { n: Number(drive[1]) + 1 });
  return x.name;
}
