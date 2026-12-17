<script lang="ts">
	import { page } from '$app/state';
	import { RefreshCw } from '@lucide/svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Mascot from '#lib/components/Mascot.svelte';

	const missing = $derived(page.status === 404);
</script>

<svelte:head><title>{missing ? t('error.notFound.title') : t('error.page.title')} · capivaraflow</title></svelte:head>

<main class="grid min-h-dvh place-items-center bg-background p-6">
	<div class="grid max-w-md justify-items-center gap-4 text-center">
		<Mascot pose="oops" class="w-36 sm:w-44" />
		<h1 class="text-xl font-semibold tracking-tight">{missing ? t('error.notFound.title') : t('error.page.title')}</h1>
		<p class="text-sm text-pretty text-muted-foreground">{missing ? t('error.notFound.body') : t('error.page.body')}</p>
		{#if !missing && page.error?.message && page.error.message !== 'reloading'}
			<code class="max-w-full truncate rounded-md bg-muted px-2 py-1 text-xs text-muted-foreground">{page.error.message}</code>
		{/if}
		<div class="flex gap-2">
			{#if !missing}<Button onclick={() => location.reload()}><RefreshCw data-icon="inline-start" />{t('Reload')}</Button>{/if}
			<Button variant={missing ? 'default' : 'outline'} href="/">{t('Go to projects')}</Button>
		</div>
	</div>
</main>
