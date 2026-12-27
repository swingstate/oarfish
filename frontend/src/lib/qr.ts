import qrcode from 'qrcode-generator';

/** The dark modules of a QR code as one SVG path, with its quiet zone. */
export function qrPath(text: string): { path: string; size: number } {
  const q = qrcode(0, 'M');
  q.addData(text);
  q.make();
  const n = q.getModuleCount();
  let path = '';
  for (let y = 0; y < n; y++) for (let x = 0; x < n; x++) if (q.isDark(y, x)) path += `M${x + 4} ${y + 4}h1v1h-1z`;
  return { path, size: n + 8 };
}
