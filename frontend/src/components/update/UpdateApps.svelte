<script lang="ts">
  import { onMount } from 'svelte';
  import Dialog from '../Dialog.svelte';
  import FormMessage from '../FormMessage.svelte';
  import { withAdmin } from '../../lib/admin.svelte';
  import { checkAppList, type AppListResult } from '../../lib/appList';
  import { appName } from '../../lib/appTemplates';
  import { fmt, has, t } from '../../lib/i18n';
  import { showToast } from '../../lib/toast.svelte';
  import { appsPage, fetchContainers, fetchPackageOperation, pluginErrorKey, updateApp, type Container, type ContainerList } from '../../lib/plugins.svelte';

  // The apps with a newer version, updated from here as on the page Apps.
  let { pollMs = 1500 }: { pollMs?: number } = $props();

  const plugin = $derived(appsPage()?.plugin ?? null);
  let list = $state<ContainerList | null>(null);
  let failed = $state(false);
  let asked = $state<Container | null>(null);
  let updating = $state<string | null>(null);
  let searching = $state(false);
  let searched = $state<AppListResult | null>(null);
  let message = $state<{ text: string; tone: 'critical' } | null>(null);
  let alive = true;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let readFor = '';

  const searchedKeys = { current: 'appsListCurrent', missing: 'appsListMissing', refused: 'appsListRefused', later: 'appsListLater', unavailable: 'appsListUnavailable' } as const;
  const rows = $derived(list?.engines.filter((e) => e.engine === 'podman').flatMap((e) => e.rows.filter((r) => r.update)) ?? []);
  const may = $derived(!!list?.control && !!list.deploy);

  async function load(id: string): Promise<void> {
    const r = await fetchContainers(id);
    if (!alive) return;
    list = r.ok ? r.value : null;
    failed = !r.ok;
  }

  // The plugins are known a moment after the page opens.
  $effect(() => {
    const id = plugin?.id;
    if (id && id !== readFor) {
      readFor = id;
      void load(id);
    }
  });

  async function search(): Promise<void> {
    searching = true;
    searched = null;
    const r = await checkAppList();
    if (!alive) return;
    searching = false;
    searched = r;
    if (r === 'current' && plugin) await load(plugin.id);
  }

  const errorText = (code: string, name: string): string => (has('hostErr.' + code) ? fmt('hostErr.' + code, { object: name }) : t[pluginErrorKey(code)]);

  async function update(row: Container): Promise<void> {
    const id = plugin?.id;
    asked = null;
    if (!id) return;
    const name = appName(row);
    updating = name;
    message = null;
    const r = await withAdmin(
      () => updateApp(id, row.id, 'update'),
      (x) => !x.ok && x.code === 'admin_required',
    );
    if (!alive) return;
    if (r === null || !r.ok) {
      updating = null;
      if (r) message = { text: errorText(r.code, name), tone: 'critical' };
      return;
    }
    follow(id, r.value, name);
  }

  function follow(id: string, operation: string, name: string): void {
    timer = setTimeout(async () => {
      const r = await fetchPackageOperation(id, operation);
      if (!alive) return;
      if ((r.ok && !r.value.done) || (!r.ok && ['network', 'unavailable', 'rate_limited'].includes(r.code))) return follow(id, operation, name);
      const code = r.ok ? (r.value.result ?? 'internal') : r.code;
      if (code === 'success') showToast(fmt('updAppDone', { name }), 'upd-app-message');
      else message = { text: errorText(code, name), tone: 'critical' };
      await load(id);
      updating = null;
    }, pollMs);
  }

  onMount(() => () => {
    alive = false;
    clearTimeout(timer);
  });
</script>

{#if plugin}
  <section aria-labelledby="upd-apps-heading" data-testid="upd-apps">
    <div class="head">
      <h3 id="upd-apps-heading">{t.updAppsHeading}</h3>
      {#if list?.deploy}
        <button type="button" disabled={searching || updating !== null} onclick={() => void search()} data-testid="upd-apps-search">{t.appsListCheck}</button>
      {/if}
    </div>
    {#if searched && searched !== 'current'}<p class="secondary">{t[searchedKeys[searched]]}</p>{/if}
    {#if failed}
      <p class="secondary">{t.updAppsUnknown}</p>
    {:else if list === null}
      <p class="secondary" role="status">{t.osLoading}</p>
    {:else if rows.length === 0}
      <p class="secondary" data-testid="upd-apps-none">{t.updAppsNone}</p>
    {:else}
      <ul>
        {#each rows as row (row.id)}
          <li>
            <span class="name">{appName(row)}</span>
            {#if may}<button type="button" disabled={updating !== null} onclick={() => (asked = row)} data-testid="upd-app-update">{t.appsUpdate}</button>{/if}
          </li>
        {/each}
      </ul>
    {/if}
    {#if updating}<p role="status" class="secondary">{fmt('updAppWorking', { name: updating })}</p>{/if}
    {#if message}<FormMessage tone={message.tone} testid="upd-app-message">{message.text}</FormMessage>{/if}
  </section>
{/if}

{#if asked}
  {@const row = asked}
  <Dialog id="upd-app-confirm" title={t.appsUpdate} onclose={() => (asked = null)}>
    <p>{fmt('appsUpdateText', { name: appName(row) })}</p>
    <div class="head">
      <button type="button" class="primary" onclick={() => void update(row)} data-testid="upd-app-confirm">{t.appsUpdate}</button>
      <button type="button" onclick={() => (asked = null)}>{t.updCancel}</button>
    </div>
  </Dialog>
{/if}

<style>
  section {
    display: grid;
    gap: var(--space-2);
  }

  h3 {
    font-size: var(--text-md);
  }

  .head,
  li {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }

  li + li {
    margin-top: var(--space-2);
  }

  .secondary {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }
</style>
