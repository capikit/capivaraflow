<script lang="ts">
	import { goto } from '$app/navigation';
	import { onMount } from 'svelte';
	import { Plus, Search, ArrowUp, FolderKanban, ChevronRight, Sparkles, Workflow as WorkflowIcon } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { onAssistantChange } from '#lib/assistant/dock.svelte.js';
	import { wsPath, can } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { WorkflowSummary, Workflow, ProjectSummary, Project } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as InputGroup from '#lib/components/ui/input-group/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import Failing from '#lib/workspace/Failing.svelte';
	import WorkflowCard from '#lib/workspace/WorkflowCard.svelte';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import NameDialog from '#lib/workspace/NameDialog.svelte';
	import MoveDialog from '#lib/workspace/MoveDialog.svelte';
	import { scope, inScope, newProjectId, refreshProjects, setScope, scopeLabel, NONE } from '#lib/workspace/scope.svelte.js';

	let projects = $state<ProjectSummary[] | null>(null);
	let list = $state<WorkflowSummary[] | null>(null);
	let q = $state('');
	// The list shows every workflow, or only the active ones.
	let onlyActive = $state(false);
	let prompt = $state('');
	let creating = $state(false);
	let newProject = $state(false);
	let moving = $state<WorkflowSummary | null>(null);
	let moveOpen = $state(false);

	const projectName = $derived(new Map((projects ?? []).map((p) => [p.id, p.name])));
	// The projects and workflows of the project chosen for the panel.
	const cards = $derived((projects ?? []).filter((p) => scope.project !== NONE && inScope(p.id)));
	const inView = $derived((list ?? []).filter((w) => inScope(w.projectId)));
	// Every workflow of the project in view, the most recently changed first;
	// the search and the Active filter narrow it.
	const shown = $derived(
		inView.filter(
			(w) =>
				(!onlyActive || w.active) &&
				(!q || (w.name + ' ' + w.description).toLowerCase().includes(q.toLowerCase()))
		)
	);
	/** What a project holds, for its card: workflows and folders, then the other layers it has. */
	function holds(p: ProjectSummary): string {
		const parts = [
			t(p.workflows === 1 ? '1 workflow' : '{n} workflows', { n: p.workflows }),
			t(p.folders === 1 ? '1 folder' : '{n} folders', { n: p.folders })
		];
		if (p.tables) parts.push(t(p.tables === 1 ? '1 table' : '{n} tables', { n: p.tables }));
		if (p.apps) parts.push(t(p.apps === 1 ? '1 app' : '{n} apps', { n: p.apps }));
		if (p.infra) parts.push(t(p.infra === 1 ? '1 infrastructure resource' : '{n} infrastructure resources', { n: p.infra }));
		return parts.join(', ');
	}

	async function load() {
		[projects, list] = await Promise.all([
			api.get<ProjectSummary[]>(wsPath('/projects')),
			api.get<WorkflowSummary[]>(wsPath('/workflows'))
		]);
	}
	onMount(load);
	onAssistantChange(load);

	async function create(withPrompt = '') {
		creating = true;
		try {
			const wf = await api.post<Workflow>(wsPath('/workflows'), { name: t('Untitled workflow'), projectId: newProjectId() });
			if (withPrompt) sessionStorage.setItem('capivaraflow.prompt.' + wf.id, withPrompt);
			goto(`/workflow/${wf.id}`);
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
			creating = false;
		}
	}

	async function createProject(name: string, description: string) {
		try {
			const p = await api.post<Project>(wsPath('/projects'), { name, description });
			await refreshProjects();
			setScope(p.id);
			goto(`/project/${p.id}`);
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
			throw e;
		}
	}

	// Enter sends on a keyboard; on a touch screen it starts a new line, and the
	// button sends (a phone's keyboard has no Shift+Enter).
	const touch = typeof matchMedia !== 'undefined' && matchMedia('(pointer: coarse)').matches;
	function onKey(e: KeyboardEvent) {
		if (e.key === 'Enter' && !e.shiftKey && !touch && prompt.trim()) {
			e.preventDefault();
			create(prompt.trim());
		}
	}
</script>

<svelte:head><title>{t('Automations')} · capivaraflow</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="px-4 pt-6 pb-6 sm:px-8 sm:pt-7">
		<PageHeader icon={WorkflowIcon} title={t('Automations')} count={list ? inView.length : null} lead={t('automations.lead')} />
		<Failing list={inView.filter((w) => w.failing)} />

		<!-- The starting point: describe an automation; the editor opens and the
		     assistant starts on it right away. -->
		{#if can('edit')}
			<!-- A box for a description in several lines, as in the assistant's panel:
			     what to automate is usually more than one sentence. -->
			<section
				class="mt-6 max-w-3xl rounded-xl border bg-card transition-[border-color,box-shadow] focus-within:border-agent focus-within:ring-4 focus-within:ring-agent-soft"
				aria-label={t('home.title')}
			>
				<label for="home-prompt" class="sr-only">{t('home.title')}</label>
				<textarea
					id="home-prompt"
					bind:value={prompt}
					onkeydown={onKey}
					rows="3"
					autocomplete="off"
					class="block max-h-60 min-h-[84px] w-full resize-none border-0 bg-transparent px-3.5 pt-3 text-[16px] leading-relaxed placeholder:text-muted-foreground/80 focus:ring-0 sm:text-[15px]"
					placeholder={t('hero.placeholder')}
				></textarea>
				<div class="flex items-center gap-2 px-2.5 pb-2.5">
					<Sparkles class="ml-1 size-4 shrink-0 text-agent" aria-hidden="true" />
					<span class="min-w-0 flex-1 truncate text-[12.5px] text-muted-foreground">{t('home.title')}</span>
					<Button disabled={!prompt.trim() || creating} onclick={() => create(prompt.trim())}>
						{t('Build it')}<ArrowUp data-icon="inline-end" />
					</Button>
				</div>
			</section>
		{/if}

		<!-- Tools over the list: find, filter, create. -->
		<div class="mt-6 flex flex-wrap items-center gap-2.5">
			<InputGroup.Root class="h-10 w-full sm:w-80">
				<InputGroup.Input placeholder={t('Search all workflows')} bind:value={q} aria-label={t('Search')} />
				<InputGroup.Addon><Search /></InputGroup.Addon>
			</InputGroup.Root>
			<div class="flex h-10 overflow-hidden rounded-lg border" role="group" aria-label={t('Status')}>
				<button
					class="px-4 text-[14px] {onlyActive ? 'bg-foreground font-medium text-background' : 'text-muted-foreground hover:text-foreground'}"
					aria-pressed={onlyActive}
					onclick={() => (onlyActive = true)}>{t('filter.active')}</button
				>
				<button
					class="px-4 text-[14px] {!onlyActive ? 'bg-foreground font-medium text-background' : 'text-muted-foreground hover:text-foreground'}"
					aria-pressed={!onlyActive}
					onclick={() => (onlyActive = false)}>{t('filter.all')}</button
				>
			</div>
			<div class="flex-1"></div>
			{#if can('edit')}
				<Button variant="outline" class="h-10" onclick={() => create()} disabled={creating}><Plus data-icon="inline-start" />{t('New workflow')}</Button>
			{/if}
		</div>
	</div>

	<!-- The list runs edge to edge, like a table, with its column names on top. -->
	<section aria-label={t('Workflows')}>
		{#if list === null}
			<div class="px-4 sm:px-8"><Skeleton class="h-44 rounded-lg" /></div>
		{:else if inView.length === 0 && list.length}
			<p class="mx-4 rounded-lg border border-dashed px-4 py-3.5 text-[14px] text-muted-foreground sm:mx-8">
				{t('scope.empty.title', { project: scopeLabel() })}
			</p>
		{:else if inView.length === 0}
			<div class="px-4 sm:px-8">
				<Empty.Root class="border border-dashed">
					<Empty.Header>
						<Empty.Media variant="icon"><WorkflowIcon /></Empty.Media>
						<Empty.Title>{t('empty.workflows.title')}</Empty.Title>
						<Empty.Description>{t('empty.workflows.body')}</Empty.Description>
					</Empty.Header>
				</Empty.Root>
			</div>
		{:else}
			<div
				class="hidden grid-cols-[minmax(0,1.3fr)_minmax(0,1fr)_11rem_5.5rem] gap-x-6 border-y bg-muted px-8 py-3 text-[12px] font-semibold tracking-wide text-muted-foreground uppercase md:grid"
				aria-hidden="true"
			>
				<span>{t('Name')}</span><span>{t('Steps')}</span><span>{t('Last run')}</span><span>{t('Active')}</span>
			</div>
			<ul class="divide-y border-b max-md:border-t">
				{#each shown as w (w.id)}
					<li><WorkflowCard {w} project={projectName.get(w.projectId)} onchanged={load} onmove={(x) => ((moving = x), (moveOpen = true))} /></li>
				{:else}
					<li class="px-8 py-6 text-[14px] text-muted-foreground">{t('Nothing found')}</li>
				{/each}
			</ul>
		{/if}
	</section>

	<section class="px-4 pt-10 pb-16 sm:px-8">
		<div class="flex items-center gap-2.5">
			<h2 class="section-title">{t('Projects')}</h2>
			<span class="text-[14px] text-muted-foreground tabular-nums">{projects ? cards.length : ''}</span>
			<div class="flex-1"></div>
			{#if can('edit')}
				<Button variant="outline" size="sm" onclick={() => (newProject = true)}><Plus data-icon="inline-start" />{t('New project')}</Button>
			{/if}
		</div>
		{#if projects === null}
			<Skeleton class="mt-3 h-20 rounded-lg" />
		{:else if !cards.length}
			<p class="mt-3 rounded-lg border border-dashed px-4 py-3.5 text-[14px] text-muted-foreground">
				{t('scope.noProject.workflows')}
			</p>
		{:else}
			<ul class="mt-3 grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
				{#each cards as p (p.id)}
					<li>
						<a href="/project/{p.id}" onclick={() => setScope(p.id)} class="flex h-full items-center gap-3.5 rounded-lg border bg-card px-4 py-3.5 transition-colors hover:bg-accent/60">
							<span class="grid size-9 shrink-0 place-items-center rounded-md bg-accent text-layer-flow"><FolderKanban class="size-[18px]" /></span>
							<span class="grid min-w-0 flex-1 gap-0.5">
								<span class="truncate text-[15px] font-medium">{p.name}</span>
								<span class="truncate text-[13px] text-muted-foreground tabular-nums">
									{#if p.description}{p.description} · {/if}{holds(p)}
								</span>
							</span>
							<ChevronRight class="size-4 shrink-0 text-muted-foreground" />
						</a>
					</li>
				{/each}
			</ul>
		{/if}
	</section>
</div>

<NameDialog bind:open={newProject} title={t('New project')} action={t('Create')} description="" onsubmit={createProject} />
<MoveDialog bind:open={moveOpen} item={moving} path={moving ? `/workflows/${moving.id}` : ''} onmoved={load} />
