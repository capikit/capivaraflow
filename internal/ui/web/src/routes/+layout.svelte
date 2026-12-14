<script lang="ts">
	import './layout.css';
	import favicon from '#lib/assets/favicon.svg';
	import { ModeWatcher } from 'mode-watcher';
	import { Toaster } from '#lib/components/ui/sonner/index.js';
	import { i18n } from '#lib/i18n/index.svelte.js';
	import { onMount } from 'svelte';
	import * as Tooltip from '#lib/components/ui/tooltip/index.js';
	let { children } = $props();
	// The app started, so a later stale-build failure may reload again (see hooks.client.ts).
	onMount(() => setTimeout(() => sessionStorage.removeItem('llmflow.reloaded'), 5000));
	$effect(() => {
		document.documentElement.lang = i18n.locale;
	});
</script>

<svelte:head>
	<link rel="icon" href={favicon} />
</svelte:head>

<ModeWatcher defaultMode="system" />
<Toaster position="bottom-center" richColors />
<Tooltip.Provider delayDuration={300}>
	{@render children()}
</Tooltip.Provider>
