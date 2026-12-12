<script lang="ts">
	import { goto } from '$app/navigation';
	import { onMount } from 'svelte';
	import { Plus, Search, MoreHorizontal, Trash2, Copy, Sparkles, ArrowUp, Workflow as WorkflowIcon } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { session, wsPath, can, nodeType } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { iconFor, catColor } from '#lib/node-meta.js';
	import type { WorkflowSummary, Workflow } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as InputGroup from '#lib/components/ui/input-group/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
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
	<!-- The starting point: describe an automation; the editor opens and the
	     assistant starts on it right away. -->
	{#if can('edit')}
		<section class="border-b bg-card">
			<div class="mx-auto max-w-6xl px-6 pt-12 pb-10 sm:px-10">
				<h1 class="max-w-2xl text-[32px] leading-[1.1] font-semibold tracking-tight text-balance">{t('home.title')}</h1>
				<p class="mt-3 max-w-xl text-[15px] text-pretty text-muted-foreground">{t('hero.body')}</p>
				<div class="mt-7 max-w-3xl rounded-[calc(var(--radius)+8px)] border bg-background p-2 transition-[border-color,box-shadow] focus-within:border-agent/60 focus-within:ring-4 focus-within:ring-agent/10">
					<div class="flex items-start gap-3 px-3 pt-2.5">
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
					<div class="flex items-center justify-between gap-2 px-1">
						<Button variant="ghost" size="sm" class="text-muted-foreground" onclick={() => create()} disabled={creating}>
							<Plus data-icon="inline-start" />{t('Start from a blank canvas')}
						</Button>
						<Button size="icon-sm" class="rounded-full" disabled={!prompt.trim() || creating} onclick={() => create(prompt.trim())} aria-label={t('Send')}>
							<ArrowUp />
						</Button>
					</div>
				</div>
			</div>
		</section>
	{/if}

	<div class="mx-auto max-w-6xl px-6 pt-8 pb-16 sm:px-10">
		<div class="flex flex-wrap items-center gap-3">
			<h2 class="text-lg font-semibold tracking-tight">{t('Your workflows')}</h2>
			<Badge variant="secondary" class="tabular-nums">{filtered.length}</Badge>
			<div class="flex-1"></div>
			<InputGroup.Root class="w-full max-w-xs">
				<InputGroup.Input placeholder={t('Search')} bind:value={q} aria-label={t('Search')} />
				<InputGroup.Addon><Search /></InputGroup.Addon>
			</InputGroup.Root>
		</div>

		{#if list === null}
			<div class="mt-5 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
				{#each [1, 2, 3] as _}<Skeleton class="h-44 rounded-xl" />{/each}
			</div>
		{:else if list.length === 0}
			<Empty.Root class="mt-8 border border-dashed">
				<Empty.Header>
					<Empty.Media variant="icon"><WorkflowIcon /></Empty.Media>
					<Empty.Title>{t('empty.workflows.title')}</Empty.Title>
					<Empty.Description>{t('empty.workflows.body')}</Empty.Description>
				</Empty.Header>
			</Empty.Root>
		{:else}
			<ul class="mt-5 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
				{#each filtered as w (w.id)}
					<li>
						<Card.Root class="group/card relative h-full gap-4 py-4 transition-[border-color,box-shadow] hover:border-foreground/20 hover:shadow-[var(--node-shadow)]">
							<a href="/workflow/{w.id}" class="absolute inset-0 rounded-xl" aria-label="{t('Open')} {w.name}"></a>
							<Card.Header class="px-4">
								<Card.Title class="truncate text-[15px]">{w.name}</Card.Title>
								<Card.Description class="flex items-center gap-2 text-xs">
									{#if w.publishedVersionId}
										<span class="flex items-center gap-1.5"><span class="size-1.5 rounded-full {w.active ? 'bg-success' : 'bg-muted-foreground/50'}"></span>{w.active ? t('Active') : t('Published')}</span>
									{:else}
										<span>{t('Draft')}</span>
									{/if}
									<span>{t('Updated {time}', { time: relTime(w.updatedAt) })}</span>
								</Card.Description>
								{#if can('edit')}
									<Card.Action class="relative z-10">
										<DropdownMenu.Root>
											<DropdownMenu.Trigger class="grid size-7 place-items-center rounded-md text-muted-foreground hover:bg-accent" aria-label={t('More')}>
												<MoreHorizontal class="size-4" />
											</DropdownMenu.Trigger>
											<DropdownMenu.Content align="end">
												<DropdownMenu.Group>
													<DropdownMenu.Item onclick={() => duplicate(w)}><Copy />{t('Duplicate')}</DropdownMenu.Item>
													<DropdownMenu.Item variant="destructive" onclick={() => remove(w)}><Trash2 />{t('Delete')}</DropdownMenu.Item>
												</DropdownMenu.Group>
											</DropdownMenu.Content>
										</DropdownMenu.Root>
									</Card.Action>
								{/if}
							</Card.Header>
							<Card.Content class="px-4">
								<!-- the workflow's own steps, top to bottom, in category colours -->
								<div class="flex flex-col items-start" aria-label="{w.nodeCount} {t('nodes')}">
									{#each (w.nodeTypes ?? []).slice(0, 4) as nt, i}
										{@const d = nodeType(nt)}
										{@const Icon = iconFor(d?.icon)}
										{#if i > 0}<span class="ml-[11px] h-2 w-px bg-border"></span>{/if}
										<span class="flex items-center gap-2 text-xs text-muted-foreground">
											<span class="grid size-6 place-items-center rounded-md" style:background="color-mix(in oklch, {catColor(d?.category)} 14%, var(--card))" style:color={catColor(d?.category)}>
												<Icon class="size-3.5" strokeWidth={2.1} />
											</span>
											{d?.displayName ?? nt}
										</span>
									{/each}
									{#if (w.nodeTypes?.length ?? 0) > 4}
										<span class="mt-1 ml-8 text-xs text-muted-foreground">+{(w.nodeTypes?.length ?? 0) - 4}</span>
									{/if}
								</div>
							</Card.Content>
							<Card.Footer class="relative z-10 mt-auto justify-between px-4">
								<span class="flex items-center gap-1.5 text-xs text-muted-foreground">
									{#if w.lastStatus}<StatusDot status={w.lastStatus} />{t('Last run {time}', { time: relTime(w.lastRunAt) })}{:else}{t('Never run')}{/if}
								</span>
								<Switch checked={w.active} disabled={!can('edit')} onCheckedChange={(v) => toggle(w, v)} aria-label={t('Active')} />
							</Card.Footer>
						</Card.Root>
					</li>
				{/each}
			</ul>
		{/if}
	</div>
</div>
