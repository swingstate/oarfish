<script lang="ts">
  import { onMount } from 'svelte';
  import Badge from '../Badge.svelte';
  import Card from '../Card.svelte';
  import EmptyState from '../EmptyState.svelte';
  import { changeKinds, fetchChanges, kindOf, type ChangeKind, type Changes } from '../../lib/changes';
  import { formatDateTime } from '../../lib/format';
  import { fmt, has, msg, t } from '../../lib/i18n';

  // The audit file as a list (ORB-SEC-006; D-C164). Read once on opening.
  // Nothing here can be changed or deleted.
  const page = 50;

  let data = $state<Changes | null>(null);
  let failed = $state(false);
  let kind = $state<ChangeKind>('all');
  let limit = $state(page);

  async function load(): Promise<void> {
    failed = false;
    const r = await fetchChanges();
    data = r;
    failed = r === null;
  }

  onMount(() => void load());

  const rows = $derived((data?.changes ?? []).filter((c) => kind === 'all' || kindOf(c.action) === kind));

  const actionText = (a: string) => (has(`auditAction.${a}`) ? msg(`auditAction.${a}`) : has(`accAct.${a}`) ? msg(`accAct.${a}`) : a);

  function targetText(target: string): string {
    const slash = target.indexOf('/');
    const head = slash < 0 ? target : target.slice(0, slash);
    const rest = slash < 0 ? '' : target.slice(slash + 1);
    if (head === 'service' || head === 'update' || head === 'plugin') return rest;
    if (head === 'files') return rest && `/${rest}`;
    if (head === 'settings' && has(`actSetting.${rest}`)) return msg(`actSetting.${rest}`);
    return '';
  }
</script>

<div data-testid="activity-changes">
  {#if failed}
    <EmptyState icon="warning" tone="warning" title={t.actChangesError} role="alert">
      <button type="button" onclick={() => void load()}>{t.dashboardRetry}</button>
    </EmptyState>
  {:else if data === null}
    <EmptyState icon="clock" title={t.actChangesLoading} role="status" />
  {:else}
    <Card id="changes" title={t.actTabChanges} plain>
      <div class="bar">
        <label class="visually-hidden" for="act-kind">{t.actKindLabel}</label>
        <select id="act-kind" bind:value={kind} onchange={() => (limit = page)} data-testid="chg-kind">
          {#each changeKinds as k (k)}<option value={k}>{msg(`actKind.${k}`)}</option>{/each}
        </select>
      </div>
      {#if rows.length === 0}
        <p class="fill" data-testid="chg-empty">{t.accActivityNone}</p>
      {:else}
        <div class="scroll fill">
          <table>
            <thead>
              <tr>
                <th scope="col">{t.actColTime}</th>
                <th scope="col">{t.actColAccount}</th>
                <th scope="col">{t.actColWhat}</th>
                <th scope="col">{t.actColTarget}</th>
                <th scope="col">{t.actColResult}</th>
              </tr>
            </thead>
            <tbody>
              {#each rows.slice(0, limit) as c, i (i)}
                <tr data-testid="chg-row">
                  <td class="num">{formatDateTime(c.time) ?? t.unknownValue}</td>
                  <td>{c.user === '-' ? '–' : c.user}</td>
                  <td class="what">{actionText(c.action)}{#if c.count > 1}{' · '}{fmt('accTimes', { count: c.count })}{/if}</td>
                  <td class="quiet">{targetText(c.target)}</td>
                  <td><Badge tone={c.result === 'success' ? 'success' : 'critical'}>{c.result === 'success' ? t.actDone : t.actNotDone}</Badge></td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
      <div class="foot">
        <p class="hint" data-testid="chg-count">{fmt(data.truncated ? 'actChangesNewest' : 'actChangesShown', { shown: Math.min(limit, rows.length), total: rows.length })}</p>
        {#if rows.length > limit}<button type="button" onclick={() => (limit += page)} data-testid="chg-more">{t.actShowMore}</button>{/if}
      </div>
    </Card>
  {/if}
</div>

<style>
  .bar {
    display: flex;
    justify-content: flex-end;
  }

  .scroll {
    overflow-x: auto;
  }

  table {
    width: 100%;
    border-collapse: collapse;
    font-size: var(--text-sm);
  }

  th,
  td {
    padding: 0.25rem var(--space-3) 0.25rem 0;
    text-align: start;
    white-space: nowrap;
  }

  td {
    border-top: 1px solid var(--color-border);
  }

  th {
    font-weight: var(--weight-semibold);
    color: var(--color-text-secondary);
  }

  .what {
    font-weight: var(--weight-semibold);
    white-space: normal;
  }

  .quiet {
    color: var(--color-text-secondary);
  }

  .foot {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }
</style>
