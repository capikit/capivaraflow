<script lang="ts">
	import { goto } from '$app/navigation';
	import { onMount } from 'svelte';
	import { Plus, Search, ArrowUp, FolderKanban, ChevronRight, Workflow as WorkflowIcon } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath, can } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { WorkflowSummary, Workflow, ProjectSummary, Project } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as InputGroup from '#lib/components/ui/input-group/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import WorkflowCard from '#lib/workspace/WorkflowCard.svelte';
	import NameDialog from '#lib/workspace/NameDialog.svelte';
	import MoveDialog from '#lib/workspace/MoveDialog.svelte';
	import { scope, inScope, newProjectId, refreshProjects, setScope, scopeLabel, NONE } from '#lib/workspace/scope.svelte.js';

	let projects = $state<ProjectSummary[] | null>(null);
	let list = $state<WorkflowSummary[] | null>(null);
	let q = $state('');
	let prompt = $state('');
	let creating = $state(false);
	let newProject = $state(false);
	let moving = $state<WorkflowSummary | null>(null);
	let moveOpen = $state(false);

	const projectName = $derived(new Map((projects ?? []).map((p) => [p.id, p.name])));
	// The projects and workflows of the project chosen for the panel.
	const cards = $derived((projects ?? []).filter((p) => scope.project !== NONE && inScope(p.id)));
	const inView = $derived((list ?? []).filter((w) => inScope(w.projectId)));
	// Without a search: the most recently changed workflows. With one: every match.
	const shown = $derived(
		q
			? inView.filter((w) => (w.name + ' ' + w.description).toLowerCase().includes(q.toLowerCase()))
			: inView.slice(0, 6)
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

	function onKey(e: KeyboardEvent) {
		if (e.key === 'Enter' && !e.shiftKey && prompt.trim()) {
			e.preventDefault();
			create(prompt.trim());
		}
	}
</script>

<svelte:head><title>{t('Automations')} · capivaraflow</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="page-frame">
		<header class="max-w-2xl">
			<h1 class="page-title">{t('Automations')}</h1>
			<p class="mt-2 text-[16px] text-pretty text-muted-foreground">{t('automations.lead')}</p>
		</header>

		<!-- The starting point: describe an automation; the editor opens and the
		     assistant starts on it right away. -->
		{#if can('edit')}
			<section class="mt-6 rounded-[var(--radius-panel)] border bg-card p-1.5 transition-[border-color,box-shadow] focus-within:border-agent focus-within:ring-4 focus-within:ring-agent-soft" aria-label={t('home.title')}>
				<label for="home-prompt" class="flex items-center gap-2 px-3 pt-2.5 text-[14px] font-medium">
					<span class="size-2 rounded-full bg-agent shadow-[0_0_0_3px_var(--agent-soft)]" aria-hidden="true"></span>{t('home.title')}
				</label>
				<textarea
					id="home-prompt"
					bind:value={prompt}
					onkeydown={onKey}
					rows="2"
					class="mt-1 min-h-14 w-full resize-none border-0 bg-transparent px-3 py-1.5 text-[16px] leading-relaxed placeholder:text-muted-foreground/80 focus:ring-0"
					placeholder={t('hero.placeholder')}
				></textarea>
				<div class="flex items-center justify-between gap-2 border-t px-1.5 pt-1.5">
					<Button variant="ghost" size="sm" class="text-muted-foreground" onclick={() => create()} disabled={creating}>
						<Plus data-icon="inline-start" />{t('Start from a blank canvas')}
					</Button>
					<Button size="sm" disabled={!prompt.trim() || creating} onclick={() => create(prompt.trim())}>
						{t('Build it')}<ArrowUp data-icon="inline-end" />
					</Button>
				</div>
			</section>
		{/if}

		<section class="mt-10">
			<div class="flex flex-wrap items-center gap-3">
				<h2 class="font-display text-[22px] font-semibold tracking-tight">{t('Projects')}</h2>
				<span class="text-[15px] text-muted-foreground tabular-nums">{projects ? cards.length : ''}</span>
				<div class="flex-1"></div>
				{#if can('edit')}
					<Button variant="outline" size="sm" onclick={() => (newProject = true)}><Plus data-icon="inline-start" />{t('New project')}</Button>
				{/if}
			</div>
			{#if projects === null}
				<Skeleton class="mt-4 h-32 rounded-[var(--radius-panel)]" />
			{:else if !cards.length}
				<p class="mt-4 rounded-[var(--radius-panel)] border border-dashed px-4 py-3.5 text-[14px] text-muted-foreground">
					{t('scope.noProject.workflows')}
				</p>
			{:else}
				<ul class="mt-4 grid gap-px overflow-hidden rounded-[var(--radius-panel)] border bg-border sm:grid-cols-2">
					{#each cards as p (p.id)}
						<li class="bg-card">
							<a href="/project/{p.id}" onclick={() => setScope(p.id)} class="flex h-full items-center gap-3.5 px-4 py-3.5 transition-colors hover:bg-accent/60">
								<FolderKanban class="size-5 shrink-0 text-layer-flow" />
								<span class="grid min-w-0 flex-1 gap-0.5">
									<span class="truncate text-[15px] font-semibold">{p.name}</span>
									<span class="truncate text-[13px] text-muted-foreground tabular-nums">
										{#if p.description}{p.description} · {/if}{holds(p)}
									</span>
								</span>
								<ChevronRight class="size-4 shrink-0 text-muted-foreground" />
							</a>
						</li>
					{/each}
					{#if cards.length % 2 === 1}<li class="hidden bg-card sm:block" aria-hidden="true"></li>{/if}
				</ul>
			{/if}
		</section>

		<section class="mt-10">
			<div class="flex flex-wrap items-center gap-3">
				<h2 class="font-display text-[22px] font-semibold tracking-tight">{q ? t('Search results') : t('Recently changed')}</h2>
				<div class="flex-1"></div>
				<InputGroup.Root class="w-full sm:max-w-xs">
					<InputGroup.Input placeholder={t('Search all workflows')} bind:value={q} aria-label={t('Search')} />
					<InputGroup.Addon><Search /></InputGroup.Addon>
				</InputGroup.Root>
			</div>
			{#if list === null}
				<Skeleton class="mt-4 h-44 rounded-[var(--radius-panel)]" />
			{:else if inView.length === 0 && list.length}
				<p class="mt-4 rounded-[var(--radius-panel)] border border-dashed px-4 py-3.5 text-[14px] text-muted-foreground">
					{t('scope.empty.title', { project: scopeLabel() })}
				</p>
			{:else if inView.length === 0}
				<Empty.Root class="mt-4 border border-dashed">
					<Empty.Header>
						<Empty.Media variant="icon"><WorkflowIcon /></Empty.Media>
						<Empty.Title>{t('empty.workflows.title')}</Empty.Title>
						<Empty.Description>{t('empty.workflows.body')}</Empty.Description>
					</Empty.Header>
				</Empty.Root>
			{:else}
				<ul class="mt-4 divide-y overflow-hidden rounded-[var(--radius-panel)] border bg-card">
					{#each shown as w (w.id)}
						<li><WorkflowCard {w} project={projectName.get(w.projectId)} onchanged={load} onmove={(x) => ((moving = x), (moveOpen = true))} /></li>
					{/each}
				</ul>
			{/if}
		</section>
	</div>
</div>

<NameDialog bind:open={newProject} title={t('New project')} action={t('Create')} description="" onsubmit={createProject} />
<MoveDialog bind:open={moveOpen} item={moving} path={moving ? `/workflows/${moving.id}` : ''} onmoved={load} />
