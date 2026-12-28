<script lang="ts">
	// Personal links to a restricted app: one per person, shown once when
	// made, each taken back on its own.
	import { onMount } from 'svelte';
	import { Copy, Plus, Trash2 } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import type { AppLink } from '#lib/types.js';

	let { appId }: { appId: string } = $props();

	let links = $state<AppLink[] | null>(null);
	let label = $state('');
	let busy = $state(false);
	/** The link just made: the only moment it can be copied. */
	let fresh = $state<{ label: string; url: string } | null>(null);

	const path = (rest = '') => wsPath(`/apps/${appId}/links${rest}`);
	const load = async () => (links = await api.get<AppLink[]>(path()).catch(() => []));
	onMount(load);

	async function create(e: SubmitEvent) {
		e.preventDefault();
		if (!label.trim()) return;
		busy = true;
		try {
			const res = await api.post<{ link: AppLink; path: string; url?: string }>(path(), { label: label.trim() });
			// url: at the app's own domain, when one leads to it.
			fresh = { label: res.link.label, url: res.url ?? location.origin + res.path };
			label = '';
			load();
		} catch (err) {
			toast.error(err instanceof ApiError ? err.message : t('error.generic'));
		} finally {
			busy = false;
		}
	}

	async function copy() {
		if (!fresh) return;
		await navigator.clipboard.writeText(fresh.url);
		toast.success(t('Copied'));
	}

	async function remove(l: AppLink) {
		if (!(await confirmAction({ title: t('app.links.remove', { name: l.label }), action: t('Delete'), destructive: true }))) return;
		await api.del(path('/' + l.id));
		if (fresh?.label === l.label) fresh = null;
		load();
	}
</script>

<div class="flex flex-col gap-3">
	<form class="flex gap-2" onsubmit={create}>
		<Input bind:value={label} placeholder={t('app.links.for')} aria-label={t('app.links.for')} maxlength={200} class="min-w-0 flex-1" />
		<Button type="submit" variant="outline" disabled={busy || !label.trim()}><Plus data-icon="inline-start" />{t('app.links.create')}</Button>
	</form>

	{#if fresh}
		<div class="flex flex-col gap-2 rounded-md border border-primary/40 bg-primary/5 p-2.5" role="status">
			<p class="text-xs">{t('app.links.fresh', { name: fresh.label })}</p>
			<p class="rounded border bg-background px-2 py-1.5 font-mono text-xs break-all select-all">{fresh.url}</p>
			<Button size="sm" class="self-start" onclick={copy}><Copy data-icon="inline-start" />{t('Copy link')}</Button>
		</div>
	{/if}

	{#if links?.length}
		<ul class="divide-y rounded-md border">
			{#each links as l (l.id)}
				<li class="flex items-center gap-2 px-2.5 py-1.5">
					<div class="min-w-0 flex-1">
						<div class="truncate text-sm">{l.label}</div>
						<div class="text-xs text-muted-foreground">
							{l.lastUsedAt ? t('app.links.used', { when: relTime(l.lastUsedAt) }) : t('app.links.unused')}
						</div>
					</div>
					<Button variant="ghost" size="icon-sm" onclick={() => remove(l)} aria-label={t('Delete')}><Trash2 /></Button>
				</li>
			{/each}
		</ul>
	{:else if links}
		<p class="text-xs text-muted-foreground">{t('app.links.none')}</p>
	{/if}
</div>
