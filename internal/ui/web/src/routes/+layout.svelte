<script lang="ts">
	import './layout.css';
	import favicon from '#lib/assets/favicon.svg';
	import { ModeWatcher } from 'mode-watcher';
	import { Toaster } from '#lib/components/ui/sonner/index.js';
	import { i18n } from '#lib/i18n/index.svelte.js';
	let { children } = $props();
	$effect(() => {
		document.documentElement.lang = i18n.locale;
	});
</script>

<svelte:head>
	<link rel="icon" href={favicon} />
</svelte:head>

<ModeWatcher defaultMode="system" defaultTheme="porcelain" themeStorageKey="llmflow.theme" />
<Toaster position="bottom-center" richColors />
{@render children()}
