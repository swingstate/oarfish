import { expect, test, vi } from 'vitest';
import * as metrics from './metrics';
import { readSystemDrive, systemPlaceText } from './systemDrive.svelte';

test('names a microSD system drive with its free share', async () => {
  expect(systemPlaceText()).toBe('Systemlaufwerk');
  vi.spyOn(metrics, 'fetchMetrics').mockResolvedValue({
    ok: true,
    metrics: { storage: [{ mount_point: '/', disk: 'mmcblk0', total_bytes: 100, available_bytes: 63 }] },
  } as unknown as Awaited<ReturnType<typeof metrics.fetchMetrics>>);
  await readSystemDrive();
  expect(systemPlaceText()).toBe('System-microSD (63 % frei)');
});
