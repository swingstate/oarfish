<script lang="ts">
  import Dialog from '../../Dialog.svelte';
  import KeyValueList from '../../KeyValueList.svelte';
  import { formatBytes } from '../../../lib/format';
  import { fmt, has, msg, t } from '../../../lib/i18n';
  import { pluginName, ptext, publisherText, type PluginDetail } from '../../../lib/plugins.svelte';
  import type { KeyValueItem } from '../../../lib/ui';

  // The install and approval dialog of the core (specification 7.3): first in
  // plain words what the extension may do, after an update only what is new;
  // everything else stands behind "Details" (D-C154). A change of packages,
  // services or the network is always named in the first part.
  interface Props {
    kind: 'install' | 'approve';
    detail: PluginDetail;
    busy: boolean;
    onconfirm: () => void;
    onclose: () => void;
  }
  let { kind, detail: d, busy, onconfirm, onclose }: Props = $props();
  const p = $derived(d.plugin);
  const added = $derived(d.capabilities.filter((c) => !c.granted));
  // An answer without a missing capability shows all of them, never an empty list.
  const update = $derived(kind === 'approve' && added.length > 0 && added.length < d.capabilities.length);

  const hostRef: Record<string, string> = { firewall_backend: 'hostFirewall.', network_backend: 'hostBackend.', manager: 'hostManager.' };

  /** A fact of the host in plain words. An active unit only means that its service runs: a firewall may still be off. */
  function hostFact(f: PluginDetail['host_facts'][number]): string {
    const key = (hostRef[f.kind] ?? '') + f.ref;
    const state = has('plgHostState.' + f.state) ? msg('plgHostState.' + f.state) : f.state;
    const name = f.kind === 'unit' ? fmt('plgDialogUnit', { name: f.ref.replace(/\.service$/, '') }) : f.ref;
    return fmt('hostNamed', { name: hostRef[f.kind] && has(key) ? msg(key) : name, state });
  }

  /** What the details say besides the capabilities (specification 7.3). */
  function dialogItems(d: PluginDetail): KeyValueItem[] {
    // The extension itself brings no package; its software follows in a step of its own.
    const later = d.capabilities.some((c) => c.id.startsWith('package.install:'));
    const codes = (list: string[], none: string) => (list.length > 0 ? list.join(', ') : none);
    return [
      { label: t.plgDialogPlatforms, value: [...d.platforms.arch, ...d.platforms.os_adapters.map((a) => (has('adapter.' + a) ? msg('adapter.' + a) : a))].join(', ') },
      { label: t.plgDialogPackages, value: codes(d.packages, later ? t.plgDialogLaterPackages : t.plgDialogNoPackages) },
      { label: t.plgDialogEffects, value: codes(d.effects, later ? t.plgDialogLaterEffects : t.plgDialogNoEffects) },
      {
        label: t.plgDialogHost,
        value: d.host_read !== 'known' ? t.plgDialogHostUnknown : d.host_facts.length === 0 ? t.plgDialogNoHost : d.host_facts.map(hostFact).join(', '),
        testid: 'plg-dialog-host',
      },
      { label: t.plgDialogData, value: fmt('plgDialogDataLine', { size: formatBytes(d.state_max_bytes ?? 0) ?? '' }) },
      { label: t.plgDialogRemoval, value: d.keeps_packages && (later || d.packages.length > 0) ? `${t.plgDialogRemovalLine} ${t.plgDialogRemovalPackages}` : t.plgDialogRemovalLine },
    ];
  }

  const capText = (id: string) => (has('plgCap.' + id) ? msg('plgCap.' + id) : id);
</script>

<Dialog id="plg-{kind}" title={fmt(kind === 'install' ? 'plgDialogInstall' : 'plgDialogApprove', { name: pluginName(p) })} {busy} {onclose}>
  <p>{fmt(update ? 'plgDialogNew' : 'plgDialogCan', { name: pluginName(p) })}</p>
  <ul data-testid="plg-dialog-caps">
    {#each update ? added : d.capabilities as c (c.id)}
      <li>{capText(c.id)}</li>
    {/each}
  </ul>
  <p class="hint">{t.plgDialogOnlyYou}</p>
  <details data-testid="plg-dialog-details">
    <summary>{t.plgDialogDetails}</summary>
    <div class="more">
      <p>{ptext(p, p.summary_key)}</p>
      <p class="hint" data-testid="plg-dialog-origin">{t.plgPublisher}: {publisherText(d) || t.unavailableValue} · {t.plgVersion} {p.version ?? t.unavailableValue}</p>
      <h3 class="overline">{t.plgDialogCaps}</h3>
      <ul class="reasons">
        {#each d.capabilities as c (c.id)}
          <li>{ptext(p, c.reason_key)} <code>{c.id}</code></li>
        {/each}
      </ul>
      <KeyValueList lined aligned items={dialogItems(d)} />
    </div>
  </details>
  <div class="buttons">
    <button type="button" class="primary" disabled={busy} onclick={onconfirm} data-testid="plg-dialog-confirm">{kind === 'install' ? t.plgConfirmInstall : t.plgConfirmApprove}</button>
    <button type="button" disabled={busy} onclick={onclose}>{t.plgCancel}</button>
  </div>
</Dialog>

<style>
  .more {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
    padding-top: var(--space-2);
  }

  summary {
    min-height: var(--target-min);
    align-content: center;
    font-weight: var(--weight-medium);
    cursor: pointer;
  }

  ul {
    display: grid;
    gap: var(--space-1);
    padding-inline-start: var(--space-4);
    list-style: disc;
  }

  .reasons {
    font-size: var(--text-sm);
  }

  code {
    color: var(--color-text-secondary);
    overflow-wrap: anywhere;
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }
</style>
