<script lang="ts">
	import {
		FolderInput,
		CalendarClock,
		History,
		MoreHorizontal,
		Pause,
		Pencil,
		Play,
		Plus,
		Timer,
		Trash2
	} from '@lucide/svelte';
	import { api } from '#lib/api.js';
	import { wsPath, can } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import type { JobView, ParamOption } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as ContextMenu from '#lib/components/ui/context-menu/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import StateDot from './StateDot.svelte';
	import ResourceSheet from './ResourceSheet.svelte';
	import MoveDialog from '#lib/workspace/MoveDialog.svelte';
	import ProjectHeading from '#lib/workspace/ProjectHeading.svelte';
	import { byProject, newProjectId } from '#lib/workspace/scope.svelte.js';
	import { connectionOptions, type ConnectionChoices } from './connections.js';
	import JobRunsSheet from './JobRunsSheet.svelte';
	import { act, fail, remove } from './actions.js';
	import { runState, pendingRetry, attempt } from './jobs.js';
	import { jobFromForm, jobSpecs, jobToForm, type Values } from './resources.js';

	// Jobs: containers that run until they finish, on demand or on a schedule.
	let {
		jobs,
		projects,
		reload
	}: { jobs: JobView[] | null; projects: ParamOption[]; reload: () => unknown } = $props();

	// The connections env values and files can come from, and the registry
	// logins images can be pulled with (names only).
	let connections = $state<ConnectionChoices>({ all: [], registries: [] });
	let form = $state<{ open: boolean; editing?: JobView; values: Values }>({
		open: false,
		values: {}
	});
	let history = $state<{ open: boolean; job: JobView | null }>({ open: false, job: null });

	function edit(j?: JobView) {
		form = { open: true, editing: j, values: jobToForm(j, newProjectId()) };
		connectionOptions().then((c) => (connections = c));
	}
	async function save(v: Values) {
		const body = jobFromForm(v, form.editing);
		if (form.editing) await api.put(wsPath(`/jobs/${form.editing.id}`), body);
		else await api.post(wsPath('/jobs'), body);
		await reload();
	}
	async function togglePause(j: JobView) {
		try {
			await api.put(wsPath(`/jobs/${j.id}`), { ...j, paused: !j.paused });
			await reload();
		} catch (e) {
			fail(e);
		}
	}
	// The jobs of the project chosen for the panel, by project.
	const groups = $derived(byProject(jobs ?? [], (x) => x.projectId));
	let moving = $state<JobView | null>(null);
	let moveOpen = $state(false);
	function run(j: JobView) {
		act(`/jobs/${j.id}/run`, t('Running {name}', { name: j.name }), reload);
	}
</script>

{#if can('edit') && jobs?.length}
	<div class="mb-4 flex justify-end">
		<Button size="sm" onclick={() => edit()}>
			<Plus data-icon="inline-start" />{t('New job')}
		</Button>
	</div>
{/if}

{#if jobs === null}
	<Skeleton class="h-40 rounded-xl" />
{:else if !jobs.length}
	<Empty.Root class="border border-dashed">
		<Empty.Header>
			<Empty.Media variant="icon"><Timer /></Empty.Media>
			<Empty.Title>{t('infra.jobs.empty.title')}</Empty.Title>
			<Empty.Description>{t('infra.jobs.empty.body')}</Empty.Description>
		</Empty.Header>
		{#if can('edit')}
			<Empty.Content>
				<Button size="sm" onclick={() => edit()}>
					<Plus data-icon="inline-start" />{t('New job')}
				</Button>
			</Empty.Content>
		{/if}
	</Empty.Root>
{:else}
	{#each groups as g, gi (g.key)}
	<ProjectHeading group={g} first={gi === 0} />
	{#if g.items.length}
	<Item.Group class="rounded-xl border bg-card">
		{#each g.items as j, i (j.id)}
			{#if i > 0}<Item.Separator />{/if}
			{#snippet menu(Menu: typeof DropdownMenu | typeof ContextMenu)}
								<Menu.Group>
									<Menu.Item onclick={() => edit(j)}>
										<Pencil />{t('Edit')}
									</Menu.Item>
									{#if j.schedule}
										<Menu.Item onclick={() => togglePause(j)}>
											{#if j.paused}<Play />{t('Resume schedule')}{:else}<Pause />{t(
													'Pause schedule'
												)}{/if}
										</Menu.Item>
									{/if}
									<Menu.Item onclick={() => ((moving = j), (moveOpen = true))}><FolderInput />{t('Move to…')}</Menu.Item>
								</Menu.Group>
								<Menu.Separator />
								<Menu.Item
									variant="destructive"
									onclick={() => remove(`/jobs/${j.id}`, j.name, reload)}
								>
									<Trash2 />{t('Delete')}
								</Menu.Item>
			{/snippet}
			<ContextMenu.Root><ContextMenu.Trigger>{#snippet child({ props })}
			<Item.Root {...props} class="flex-wrap">
				<Item.Content class="min-w-0 basis-full sm:basis-0">
					<Item.Title class="flex-wrap">
						{j.name}
						{#if j.lastRun && (j.lastRun.status === 'running' || pendingRetry(j.lastRun, true) || !j.running)}
							{@const st = runState(j.lastRun, pendingRetry(j.lastRun, true))}
							{@const a = attempt(j.lastRun)}
							<StateDot
								tone={st.tone}
								label={a ? `${t(st.label)} · ${t('attempt {n}/{total}', a)}` : t(st.label)}
							/>
						{:else if j.running}
							<StateDot tone="busy" label={t('Running')} />
						{/if}
					</Item.Title>
					<Item.Description class="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs">
						<span class="truncate font-mono">{j.image}</span>
						{#if j.schedule}
							<span class="inline-flex items-center gap-1">
								<CalendarClock class="size-3.5" /><span class="font-mono">{j.schedule}</span>
							</span>
							{#if j.paused}<span>{t('paused')}</span>{:else if j.nextRun}<span>
									{t('next {when}', { when: relTime(j.nextRun) })}
								</span>{/if}
						{/if}
						{#if j.lastRun}<span>
								{t('last run {when}', { when: relTime(j.lastRun.startedAt) })}
							</span>{/if}
					</Item.Description>
				</Item.Content>
				<Item.Actions>
					<Button variant="outline" size="sm" onclick={() => (history = { open: true, job: j })}>
						<History data-icon="inline-start" />{t('Runs')}
					</Button>
					{#if can('edit')}
						<Button variant="outline" size="sm" onclick={() => run(j)}>
							<Play data-icon="inline-start" />{t('Run now')}
						</Button>
						<DropdownMenu.Root>
							<DropdownMenu.Trigger>
								{#snippet child({ props })}
									<Button {...props} variant="ghost" size="icon-sm" aria-label={t('More')}>
										<MoreHorizontal />
									</Button>
								{/snippet}
							</DropdownMenu.Trigger>
							<DropdownMenu.Content align="end">{@render menu(DropdownMenu)}</DropdownMenu.Content>
						</DropdownMenu.Root>
					{/if}
				</Item.Actions>
			</Item.Root>
			{/snippet}</ContextMenu.Trigger>
			{#if can('edit')}<ContextMenu.Content>{@render menu(ContextMenu)}</ContextMenu.Content>{/if}
			</ContextMenu.Root>
		{/each}
	</Item.Group>
	{/if}
	{/each}
{/if}

<ResourceSheet
	bind:open={form.open}
	bind:values={form.values}
	title={form.editing ? t('Edit {name}', { name: form.editing.name }) : t('New job')}
	description={t('infra.job.form.body')}
	specs={jobSpecs(projects, !!form.editing, connections.all, connections.registries)}
	action={form.editing ? t('Save') : t('Create')}
	onsave={save}
/>
<JobRunsSheet bind:open={history.open} job={history.job} />
<MoveDialog bind:open={moveOpen} item={moving} path={moving ? `/jobs/${moving.id}` : ''} projectOnly onmoved={reload} />
