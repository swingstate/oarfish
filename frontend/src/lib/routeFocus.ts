// Focus on the page heading after a route change (VR1a). App.svelte asks for it
// when the address changes; the PageHeader that is mounted next takes it. The
// first page of a visit does not take the focus, so the skip link stays first.
let pending = false;

export function requestRouteFocus(): void {
  pending = true;
}

export function takeRouteFocus(): boolean {
  const was = pending;
  pending = false;
  return was;
}
