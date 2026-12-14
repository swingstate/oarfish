<script lang="ts">
  import Dialog from './Dialog.svelte';
  import Part from './Part.svelte';
  import { fmt, t } from '../../../lib/i18n';
  import { pluginName, ptext, type Contribution, type PluginEntry } from '../../../lib/plugins.svelte';

  // The view of an object action (contract 2.6), in a dialog of the core. The
  // core passes the object's stable reference, never its data.
  interface Props {
    plugin: PluginEntry;
    c: Contribution;
    objectRef: string;
    onclose: () => void;
  }
  let { plugin, c, objectRef, onclose }: Props = $props();
</script>

<Dialog id="plg-{plugin.id}-object" title={fmt('plgActionOf', { label: ptext(plugin, c.label_key), name: pluginName(plugin) })} {onclose}>
  <Part {plugin} query={{ id: plugin.id, point: 'object.action', view: c.view ?? '', object: c.object, ref: objectRef }} level={3} actionPoint="page" />
  <div><button type="button" onclick={onclose}>{t.plgClose}</button></div>
</Dialog>
