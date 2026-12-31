// The part of the frontend that renders plugins (contract 10 rule 7): loaded
// only when a plugin contributes or the page "Erweiterungen" opens, as one
// chunk. Nothing outside components/plugin imports it statically.
export { default as BackupPage } from './BackupPage.svelte';
export { default as AppsCard } from './AppsCard.svelte';
export { default as PublishCard } from './PublishCard.svelte';
export { default as Framed } from './Framed.svelte';
export { default as ObjectView } from './ObjectView.svelte';
export { default as PluginPage } from './PluginPage.svelte';
export { default as PluginsPage } from './PluginsPage.svelte';
