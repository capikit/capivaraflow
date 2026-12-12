<script lang="ts">
	import { goto } from '$app/navigation';
	import { onMount } from 'svelte';
	import { Plus, Search, MoreHorizontal, Trash2, Copy, Sparkles, ArrowUp } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { session, wsPath, can, nodeType } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { iconFor, catColor } from '#lib/node-meta.js';
	import type { WorkflowSummary, Workflow } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import StatusDot from '#lib/editor/StatusDot.svelte';

	let list = $state<WorkflowSummary[] | null>(null);
	let q = $state('');
	let prompt = $state('');
	let creating = $state(false);

	const filtered = $derived(
		(list ?? []).filter((w) => !q || (w.name + ' ' + w.description).toLowerCase().includes(q.toLowerCase()))
	);

	async function load() {
		list = await api.get<WorkflowSummary[]>(wsPath('/workflows'));
	}
	onMount(load);

	async function create(withPrompt = '') {
		creating = true;
		try {
			const wf = await api.post<Workflow>(wsPath('/workflows'), { name: t('Untitled workflow') });
			if (withPrompt) sessionStorage.setItem('llmflow.prompt.' + wf.id, withPrompt);
			goto(`/workflow/${wf.id}`);
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
			creating = false;
		}
	}

	async function toggle(w: WorkflowSummary, active: boolean) {
		if (active && !w.publishedVersionId) {
			toast.info(t('publish.needed'));
			return;
		}
		try {
			await api.post(wsPath(`/workflows/${w.id}/activate`), { active });
			w.active = active;
			toast.success(active ? t('activated.toast') : t('deactivated.toast'));
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		}
	}

	async function remove(w: WorkflowSummary) {
		if (!confirm(t('confirm.delete', { name: w.name }))) return;
		await api.del(wsPath(`/workflows/${w.id}`));
		toast.success(t('Deleted'));
		load();
	}

	async function duplicate(w: WorkflowSummary) {
		const full = await api.get<Workflow>(wsPath(`/workflows/${w.id}`));
		await api.post(wsPath('/workflows'), { name: full.name + ' (copy)', description: full.description, graph: full.graph });
		load();
	}

	function onKey(e: KeyboardEvent) {
		if (e.key === 'Enter' && !e.shiftKey && prompt.trim()) {
			e.preventDefault();
			create(prompt.trim());
		}
	}
</script>

<svelte:head><title>{t('Workflows')} · llmflow</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-5xl px-6 pt-10 pb-16 sm:px-10">
		<header class="flex flex-wrap items-end justify-between gap-4">
			<div>
				<h1 class="text-2xl font-semibold tracking-tight">{t('Workflows')}</h1>
				<p class="mt-1 text-sm text-muted-foreground">{session.workspaces.find((w) => w.id === session.wsId)?.name}</p>
			</div>
			{#if can('edit')}
				<Button variant="outline" onclick={() => create()} disabled={creating}><Plus />{t('New workflow')}</Button>
			{/if}
		</header>

		{#if can('edit')}
			<!-- Starting point: describe an automation; the editor opens and the
			     assistant starts on it right away. -->
			<div class="group mt-8 rounded-2xl border bg-card p-1.5 shadow-[0_1px_0_oklch(0_0_0/4%)] transition-colors focus-within:border-agent/60">
				<div class="flex items-start gap-3 px-3 pt-3">
					<Sparkles class="mt-0.5 size-[18px] shrink-0 text-agent" />
					<textarea
						bind:value={prompt}
						onkeydown={onKey}
						rows="2"
						class="min-h-12 w-full resize-none border-0 bg-transparent p-0 text-[15px] leading-relaxed placeholder:text-muted-foreground focus:ring-0"
						placeholder={t('hero.placeholder')}
						aria-label={t('hero.title')}
					></textarea>
				</div>
				<div class="flex items-center justify-between px-3 pb-1.5">
					<span class="text-xs text-muted-foreground">{t('hero.body')}</span>
					<Button size="icon-sm" class="rounded-full" disabled={!prompt.trim() || creating} onclick={() => create(prompt.trim())} aria-label={t('Send')}>
						<ArrowUp />
					</Button>
				</div>
			</div>
		{/if}

		<div class="mt-10 flex items-center gap-3">
			<div class="relative w-full max-w-xs">
				<Search class="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
				<Input class="pl-8" placeholder={t('Search')} bind:value={q} />
			</div>
			<span class="text-sm text-muted-foreground tabular-nums">{filtered.length}</span>
		</div>

		{#if list === null}
			<div class="mt-4 space-y-2">
				{#each [1, 2, 3] as _}<div class="h-[72px] animate-pulse rounded-xl bg-muted"></div>{/each}
			</div>
		{:else if list.length === 0}
			<div class="mt-12 max-w-md">
				<h2 class="text-lg font-medium">{t('empty.workflows.title')}</h2>
				<p class="mt-1 text-sm text-muted-foreground">{t('empty.workflows.body')}</p>
			</div>
		{:else}
			<ul class="mt-4 divide-y rounded-xl border bg-card">
				{#each filtered as w (w.id)}
					<li class="group/row relative flex items-center gap-4 px-4 py-3.5 hover:bg-accent/40">
						<a href="/workflow/{w.id}" class="absolute inset-0 rounded-xl" aria-label="{t('Open')} {w.name}"></a>
						<div class="min-w-0 flex-1">
							<div class="flex items-center gap-2">
								<span class="truncate font-medium">{w.name}</span>
								{#if !w.publishedVersionId}
									<span class="rounded-md bg-muted px-1.5 py-px text-[11px] text-muted-foreground">{t('Draft')}</span>
								{/if}
							</div>
							<div class="mt-1 flex items-center gap-3 text-xs text-muted-foreground">
								<!-- the workflow's own chain of blocks, in category colours -->
								<span class="flex items-center -space-x-1">
									{#each (w.nodeTypes ?? []).slice(0, 7) as nt}
										{@const d = nodeType(nt)}
										{@const Icon = iconFor(d?.icon)}
										<span
											class="grid size-5 place-items-center rounded-md border border-card"
											style="background: color-mix(in oklch, {catColor(d?.category)} 18%, var(--card)); color: {catColor(d?.category)}"
											title={d?.displayName ?? nt}
										>
											<Icon class="size-3" strokeWidth={2.2} />
										</span>
									{/each}
								</span>
								<span>{w.nodeCount} {t('nodes')}</span>
								<span>{t('Updated {time}', { time: relTime(w.updatedAt) })}</span>
								{#if w.lastStatus}
									<span class="flex items-center gap-1.5"><StatusDot status={w.lastStatus} />{relTime(w.lastRunAt)}</span>
								{/if}
							</div>
						</div>
						<div class="relative z-10 flex items-center gap-2">
							<label class="flex items-center gap-2 text-xs text-muted-foreground">
								<span class="hidden sm:inline">{w.active ? t('Active') : t('Inactive')}</span>
								<Switch checked={w.active} disabled={!can('edit')} onCheckedChange={(v) => toggle(w, v)} />
							</label>
							{#if can('edit')}
								<DropdownMenu.Root>
									<DropdownMenu.Trigger class="grid size-8 place-items-center rounded-md text-muted-foreground hover:bg-accent" aria-label="More">
										<MoreHorizontal class="size-4" />
									</DropdownMenu.Trigger>
									<DropdownMenu.Content align="end">
										<DropdownMenu.Item onclick={() => duplicate(w)}><Copy class="size-4" />{t('Duplicate')}</DropdownMenu.Item>
										<DropdownMenu.Item variant="destructive" onclick={() => remove(w)}><Trash2 class="size-4" />{t('Delete')}</DropdownMenu.Item>
									</DropdownMenu.Content>
								</DropdownMenu.Root>
							{/if}
						</div>
					</li>
				{/each}
			</ul>
		{/if}
	</div>
</div>
