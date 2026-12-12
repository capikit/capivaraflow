<script lang="ts">
	import { goto } from '$app/navigation';
	import { onMount } from 'svelte';
	import { Plus, Search, Sparkles, ArrowUp, FolderKanban, Workflow as WorkflowIcon } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath, can } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { WorkflowSummary, Workflow, ProjectSummary, Project } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as InputGroup from '#lib/components/ui/input-group/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import WorkflowCard from '#lib/workspace/WorkflowCard.svelte';
	import NameDialog from '#lib/workspace/NameDialog.svelte';
	import MoveDialog from '#lib/workspace/MoveDialog.svelte';

	let projects = $state<ProjectSummary[] | null>(null);
	let list = $state<WorkflowSummary[] | null>(null);
	let q = $state('');
	let prompt = $state('');
	let creating = $state(false);
	let newProject = $state(false);
	let moving = $state<WorkflowSummary | null>(null);
	let moveOpen = $state(false);

	const projectName = $derived(new Map((projects ?? []).map((p) => [p.id, p.name])));
	// Without a search: the most recently changed workflows. With one: every match.
	const shown = $derived(
		q
			? (list ?? []).filter((w) => (w.name + ' ' + w.description).toLowerCase().includes(q.toLowerCase()))
			: (list ?? []).slice(0, 6)
	);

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
			const wf = await api.post<Workflow>(wsPath('/workflows'), { name: t('Untitled workflow') });
			if (withPrompt) sessionStorage.setItem('llmflow.prompt.' + wf.id, withPrompt);
			goto(`/workflow/${wf.id}`);
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
			creating = false;
		}
	}

	async function createProject(name: string, description: string) {
		try {
			const p = await api.post<Project>(wsPath('/projects'), { name, description });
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

<svelte:head><title>{t('Projects')} · llmflow</title></svelte:head>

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
			<h2 class="text-lg font-semibold tracking-tight">{t('Projects')}</h2>
			<Badge variant="secondary" class="tabular-nums">{projects?.length ?? 0}</Badge>
			<div class="flex-1"></div>
			{#if can('edit')}
				<Button variant="outline" size="sm" onclick={() => (newProject = true)}><Plus data-icon="inline-start" />{t('New project')}</Button>
			{/if}
		</div>

		{#if projects === null}
			<div class="mt-5 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
				{#each [1, 2, 3] as _}<Skeleton class="h-28 rounded-xl" />{/each}
			</div>
		{:else}
			<ul class="mt-5 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
				{#each projects as p (p.id)}
					<li>
						<a href="/project/{p.id}" class="flex h-full gap-3.5 rounded-xl border bg-card p-4 transition-[border-color,box-shadow] hover:border-foreground/20 hover:shadow-[var(--node-shadow)]">
							<span class="grid size-10 shrink-0 place-items-center rounded-lg bg-primary/10 text-primary"><FolderKanban class="size-5" /></span>
							<span class="grid min-w-0 content-start gap-1">
								<span class="truncate text-[15px] font-semibold">{p.name}</span>
								{#if p.description}<span class="line-clamp-2 text-sm text-muted-foreground">{p.description}</span>{/if}
								<span class="text-xs text-muted-foreground tabular-nums">
									{t(p.workflows === 1 ? '1 workflow' : '{n} workflows', { n: p.workflows })}, {t(p.folders === 1 ? '1 folder' : '{n} folders', { n: p.folders })}
								</span>
							</span>
						</a>
					</li>
				{/each}
			</ul>
		{/if}

		<div class="mt-12 flex flex-wrap items-center gap-3">
			<h2 class="text-lg font-semibold tracking-tight">{q ? t('Search results') : t('Recently changed')}</h2>
			<div class="flex-1"></div>
			<InputGroup.Root class="w-full max-w-xs">
				<InputGroup.Input placeholder={t('Search all workflows')} bind:value={q} aria-label={t('Search')} />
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
				{#each shown as w (w.id)}
					<li class="grid grid-rows-[auto_1fr] gap-1.5">
						<a href="/project/{w.projectId}" class="truncate text-xs text-muted-foreground hover:text-foreground">{projectName.get(w.projectId) ?? ''}</a>
						<WorkflowCard {w} onchanged={load} onmove={(x) => ((moving = x), (moveOpen = true))} />
					</li>
				{/each}
			</ul>
		{/if}
	</div>
</div>

<NameDialog bind:open={newProject} title={t('New project')} action={t('Create')} description="" onsubmit={createProject} />
<MoveDialog bind:open={moveOpen} workflow={moving} onmoved={load} />
