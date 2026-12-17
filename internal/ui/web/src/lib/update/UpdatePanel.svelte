<script lang="ts">
	import { confirmAction, askText } from '#lib/ask/ask.svelte.js';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { RefreshCw, ExternalLink, Download } from '@lucide/svelte';
	import { ApiError } from '#lib/api.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import { markdown } from '#lib/editor/markdown.js';
	import { updates } from './updates.svelte.js';
	import AutoUpdate from './AutoUpdate.svelte';

	let root = $state<HTMLElement>();
	onMount(async () => {
		await updates.load();
		// Arriving from the banner: the section loads after navigation, so scroll now.
		if (location.hash === '#updates') root?.scrollIntoView({ block: 'center' });
	});
	const s = $derived(updates.status);

	async function install(version: string) {
		if (!(await confirmAction({ title: t('update.confirm', { version }), action: t('Update') }))) return;
		try {
			await updates.install(version);
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		}
	}
</script>

<div class="rounded-xl border bg-card p-4" bind:this={root}>
	{#if !s}
		<p class="text-sm text-muted-foreground">{t('update.unavailable')}</p>
	{:else}
		<div class="flex flex-wrap items-center gap-x-6 gap-y-2 text-sm">
			<div>
				<div class="text-xs text-muted-foreground">{t('update.installed')}</div>
				<div class="font-mono">{s.current}</div>
			</div>
			{#if s.latest}
				<div>
					<div class="text-xs text-muted-foreground">{t('update.latest')}</div>
					<div class="font-mono">{s.latest.version}</div>
				</div>
			{/if}
			<div class="flex-1"></div>
			{#if !s.disabled}
				<Button variant="ghost" size="sm" disabled={updates.checking} onclick={() => updates.load(true)}>
					{#if updates.checking}<Spinner />{:else}<RefreshCw data-icon="inline-start" />{/if}{t('update.check')}
				</Button>
			{/if}
		</div>

		<p class="mt-3 text-[13px] text-muted-foreground">
			{#if s.disabled}
				{t('update.disabled')}
			{:else if s.error}
				{t('update.error')} <span class="font-mono text-xs">{s.error}</span>
			{:else if s.available}
				{t('update.available', { version: s.latest?.version ?? '' })}
			{:else if s.latest}
				{t('update.upToDate')}
			{/if}
			{#if s.checkedAt}<span> · {t('update.checked', { when: relTime(s.checkedAt) })}</span>{/if}
		</p>

		{#if s.available && s.latest}
			{#if s.latest.notes.trim()}
				<div class="prose-agent mt-3 max-h-64 overflow-y-auto rounded-lg bg-muted/50 p-3 text-sm">{@html markdown(s.latest.notes)}</div>
			{/if}
			<div class="mt-3 flex flex-wrap items-center gap-2">
				{#if updates.installing}
					<span class="flex items-center gap-2 text-sm"><Spinner />{t('update.installing', { version: updates.installing })}</span>
				{:else if s.canApply}
					<Button onclick={() => install(s.latest!.version)}><Download data-icon="inline-start" />{t('update.install', { version: s.latest.version })}</Button>
				{:else}
					<p class="text-[13px] text-muted-foreground">{t('update.manual')}</p>
					<code class="w-full overflow-x-auto rounded-md bg-muted px-2 py-1 text-xs">curl -fsSL https://raw.githubusercontent.com/iagobragadasilva/capivaraflow/main/deploy/install.sh | sudo sh -s -- --server</code>
				{/if}
				<Button variant="link" size="sm" href={s.latest.url} target="_blank" rel="noopener noreferrer">{t('update.notes')}<ExternalLink data-icon="inline-end" /></Button>
			</div>
			{#if s.last && !s.last.ok}
				<div class="mt-3 rounded-lg border border-destructive/40 bg-destructive/5 p-3 text-[13px]" role="alert">
					<p class="font-medium">{t(s.last.rolledBack ? 'update.rolledBack' : 'update.broken', { version: s.last.version, from: s.last.from })}</p>
					{#if s.last.error}<p class="mt-1 font-mono text-xs break-words text-muted-foreground">{s.last.error}</p>{/if}
					<p class="mt-1 text-muted-foreground">{t('update.backupKept')}</p>
				</div>
			{:else if updates.failed}
				<p class="mt-2 text-[13px] text-destructive">{t('update.failed', { version: updates.failed })}</p>
			{/if}
		{/if}
		<AutoUpdate />
	{/if}
</div>
