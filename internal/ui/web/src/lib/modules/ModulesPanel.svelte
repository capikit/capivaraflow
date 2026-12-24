<script lang="ts">
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { Trash2, Download, Globe } from '@lucide/svelte';
	import { api, ApiError } from '#lib/api.js';
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { loadCatalog, nodeType } from '#lib/session.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import StepIcon from '#lib/components/StepIcon.svelte';
	import Tip from '#lib/components/Tip.svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';

	type ModuleInfo = {
		module: string;
		version: string;
		name: string;
		description?: string;
		license?: string;
		icon?: string;
		logo?: string;
		logoDark?: string;
		brand?: string;
		hosts: string[];
		nodes: string[];
		credentials: string[];
		source?: string;
		/** It comes with capivaraflow: always there, updated with it. */
		included?: boolean;
		error?: string;
	};

	let mods = $state<ModuleInfo[]>([]);
	let source = $state('');
	let busy = $state(false);

	async function load() {
		mods = await api.get<ModuleInfo[]>('/modules');
	}
	onMount(load);

	async function install(e: SubmitEvent) {
		e.preventDefault();
		if (!source.trim()) return;
		busy = true;
		try {
			const m = await api.post<ModuleInfo>('/modules', { source: source.trim() });
			toast.success(t('module.installed', { name: m.name, version: m.version }));
			source = '';
			await Promise.all([load(), loadCatalog()]);
		} catch (err) {
			toast.error(err instanceof ApiError ? err.message : t('error.generic'));
		} finally {
			busy = false;
		}
	}

	async function remove(m: ModuleInfo) {
		if (!(await confirmAction({ title: t('module.remove.confirm', { name: m.name }), body: t('module.remove.body'), action: t('Remove'), destructive: true })))
			return;
		try {
			await api.del(`/modules/${m.module}`);
			await Promise.all([load(), loadCatalog()]);
		} catch (err) {
			toast.error(err instanceof ApiError ? err.message : t('error.generic'));
		}
	}
</script>

<div class="flex flex-col gap-4">
	{#if mods.length}
		<ul class="max-h-[32rem] divide-y overflow-y-auto rounded-xl border bg-card">
			{#each mods as m (m.module)}
				<li class="flex items-start gap-3 px-4 py-3 text-sm">
					<StepIcon type={{ type: m.module, icon: m.icon || 'puzzle', logo: m.logo, logoDark: m.logoDark, brand: m.brand, params: [] }} class="mt-0.5 size-5 shrink-0 text-muted-foreground" />
					<div class="min-w-0 flex-1">
						<div class="flex flex-wrap items-baseline gap-x-2">
							<span class="font-medium">{m.name}</span>
							{#if m.version}<span class="font-mono text-xs text-muted-foreground">{m.version}</span>{/if}
							{#if m.included}<Badge variant="secondary">{t('module.included')}</Badge>{/if}
						</div>
						{#if m.error}
							<p class="text-[13px] text-destructive">{m.error}</p>
						{:else}
							{#if m.description}<p class="text-[13px] text-muted-foreground">{tn(m.description)}</p>{/if}
							<p class="mt-1 text-xs text-muted-foreground">
								{m.nodes.map((n) => nodeType(n)?.displayName ?? n).join(', ')}
							</p>
							<p class="mt-1 flex flex-wrap items-center gap-1 text-xs text-muted-foreground">
								<Globe class="size-3" />
								{#each m.hosts as h (h)}<code class="rounded bg-muted px-1">{h}</code>{/each}
							</p>
							{#if m.source}<p class="mt-1 truncate font-mono text-xs text-muted-foreground">{m.source}</p>{/if}
						{/if}
					</div>
					{#if !m.included}
					<Tip text={t('Remove')}>
						{#snippet trigger(props)}
							<Button {...props} variant="ghost" size="icon-sm" aria-label={t('Remove')} onclick={() => remove(m)}><Trash2 /></Button>
						{/snippet}
					</Tip>
					{/if}
				</li>
			{/each}
		</ul>
	{:else}
		<p class="text-sm text-muted-foreground">{t('module.empty')}</p>
	{/if}
	<form class="flex flex-col gap-2 sm:flex-row" onsubmit={install}>
		<Input class="flex-1 font-mono text-sm" placeholder="owner/repo/modules/name@main" bind:value={source} aria-label={t('module.source')} />
		<Button type="submit" variant="outline" disabled={busy || !source.trim()}>
			{#if busy}<Spinner />{:else}<Download data-icon="inline-start" />{/if}{t('module.install')}
		</Button>
	</form>
	<p class="text-xs text-muted-foreground">{t('module.hint')}</p>
</div>
