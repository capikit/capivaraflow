<script lang="ts">
	import {
		History,
		MoreHorizontal,
		Pencil,
		Play,
		Plus,
		RotateCw,
		ScrollText,
		Server,
		Square,
		Trash2, SquareTerminal, FolderInput } from '@lucide/svelte';
	import { api } from '#lib/api.js';
	import { wsPath, can } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ParamOption, ServiceReplica, ServiceView, UsageReport } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as ContextMenu from '#lib/components/ui/context-menu/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import Tip from '#lib/components/Tip.svelte';
	import StateDot from './StateDot.svelte';
	import EventsSection from './EventsSection.svelte';
	import ResourceSheet from './ResourceSheet.svelte';
	import MoveDialog from '#lib/workspace/MoveDialog.svelte';
	import ProjectHeading from '#lib/workspace/ProjectHeading.svelte';
	import { byProject, newProjectId } from '#lib/workspace/scope.svelte.js';
	import RevisionsSheet from './RevisionsSheet.svelte';
	import RolloutNote from './RolloutNote.svelte';
	import { connectionOptions, type ConnectionChoices } from './connections.js';
	import { act, remove } from './actions.js';
	import { cpu, memory } from './usage.js';
	import { serviceFromForm, serviceSpecs, serviceToForm, type Values } from './resources.js';

	// Applications: long-running services capivaraflow keeps in their desired state.
	let {
		services,
		projects,
		usage = null,
		reload,
		onlogs,
		onshell
	}: {
		services: ServiceView[] | null;
		projects: ParamOption[];
		usage?: UsageReport | null;
		reload: () => unknown;
		onlogs: (title: string, path: string) => void;
		onshell: (title: string, container: string) => void;
	} = $props();

	// The copy a terminal opens in: the first one running.
	const running = (s: ServiceView) => s.status.replicas?.find((r) => r.state === 'running');

	// The connections env values and files can come from, and the registry
	// logins images can be pulled with (names only).
	let connections = $state<ConnectionChoices>({ all: [], registries: [] });
	let form = $state<{ open: boolean; editing?: ServiceView; values: Values }>({
		open: false,
		values: {}
	});
	function edit(s?: ServiceView) {
		form = { open: true, editing: s, values: serviceToForm(s, newProjectId()) };
		connectionOptions().then((c) => (connections = c));
	}
	async function save(v: Values) {
		const body = serviceFromForm(v, form.editing);
		if (form.editing) await api.put(wsPath(`/services/${form.editing.id}`), body);
		else await api.post(wsPath('/services'), body);
		await reload();
	}

	// The applications of the project chosen for the panel, by project.
	const groups = $derived(byProject(services ?? [], (x) => x.projectId));
	let moving = $state<ServiceView | null>(null);
	let moveOpen = $state(false);

	// The revision history sheet (RevisionsSheet.svelte).
	let history = $state<{ open: boolean; service: ServiceView | null }>({
		open: false,
		service: null
	});

	function replicaState(r: ServiceReplica): string {
		if (r.ready) return t('Ready');
		if (r.check === 'unready') return t('Not ready: failing its readiness check');
		if (r.check === 'unhealthy') return t('Failed its checks; restarting');
		return t('Starting');
	}

	// What an application's running copies use, summed (only when the
	// engine can measure containers).
	const used = (s: ServiceView) => usage?.applications.find((a) => a.id === s.id);

	function health(s: ServiceView): { label: string; tone: 'ok' | 'busy' | 'bad' | 'off' } {
		if (s.stopped) return { label: t('Stopped'), tone: 'off' };
		if (s.status.lastError && s.status.ready < s.status.desired)
			return { label: t('Failing'), tone: 'bad' };
		if (s.status.updating || s.status.ready < s.status.desired)
			return { label: t('Starting'), tone: 'busy' };
		return { label: t('Running'), tone: 'ok' };
	}
</script>

{#if can('edit') && services?.length}
	<div class="mb-4 flex justify-end">
		<Button size="sm" onclick={() => edit()}>
			<Plus data-icon="inline-start" />{t('New application')}
		</Button>
	</div>
{/if}

{#if services === null}
	<Skeleton class="h-40 rounded-xl" />
{:else if !services.length}
	<Empty.Root class="border border-dashed">
		<Empty.Header>
			<Empty.Media variant="icon"><Server /></Empty.Media>
			<Empty.Title>{t('infra.services.empty.title')}</Empty.Title>
			<Empty.Description>{t('infra.services.empty.body')}</Empty.Description>
		</Empty.Header>
		{#if can('edit')}
			<Empty.Content>
				<Button size="sm" onclick={() => edit()}>
					<Plus data-icon="inline-start" />{t('New application')}
				</Button>
			</Empty.Content>
		{/if}
	</Empty.Root>
{:else}
	{#each groups as g, gi (g.key)}
	<ProjectHeading group={g} first={gi === 0} />
	{#if g.items.length}
	<ul class="grid gap-3">
		{#each g.items as s (s.id)}
			{@const h = health(s)}
			{#snippet menu(Menu: typeof DropdownMenu | typeof ContextMenu)}
								<Menu.Group>
									<Menu.Item onclick={() => edit(s)}>
										<Pencil />{t('Edit')}
									</Menu.Item>
									{#if running(s)}
										<Menu.Item onclick={() => onshell(s.name, running(s)!.id)}>
											<SquareTerminal />{t('Terminal')}
										</Menu.Item>
									{/if}
									<Menu.Item
										onclick={() =>
											act(
												`/services/${s.id}/restart`,
												t('Restarting {name}', { name: s.name }),
												reload
											)}
									>
										<RotateCw />{t('Restart')}
									</Menu.Item>
									<Menu.Item onclick={() => ((moving = s), (moveOpen = true))}>
										<FolderInput />{t('Move to…')}
									</Menu.Item>
									{#if s.stopped}
										<Menu.Item
											onclick={() =>
												act(
													`/services/${s.id}/start`,
													t('Starting {name}', { name: s.name }),
													reload
												)}
										>
											<Play />{t('Start')}
										</Menu.Item>
									{:else}
										<Menu.Item
											onclick={() =>
												act(
													`/services/${s.id}/stop`,
													t('Stopping {name}', { name: s.name }),
													reload
												)}
										>
											<Square />{t('Stop')}
										</Menu.Item>
									{/if}
								</Menu.Group>
								<Menu.Separator />
								<Menu.Item
									variant="destructive"
									onclick={() => remove(`/services/${s.id}`, s.name, reload)}
								>
									<Trash2 />{t('Delete')}
								</Menu.Item>
			{/snippet}
			<ContextMenu.Root><ContextMenu.Trigger>{#snippet child({ props })}
			<li {...props} class="rounded-xl border bg-card p-4">
				<div class="flex flex-wrap items-start gap-3">
					<div class="min-w-0 flex-1">
						<div class="flex flex-wrap items-center gap-x-3 gap-y-1">
							<h2 class="font-semibold">{s.name}</h2>
							<StateDot tone={h.tone} label={h.label} />
							<span class="text-xs text-muted-foreground tabular-nums">
								{t('{ready} of {desired} ready', {
									ready: s.status.ready,
									desired: s.status.desired
								})}
							</span>
						</div>
						<p class="mt-0.5 truncate font-mono text-xs text-muted-foreground">{s.image}</p>
					</div>
					<Button
						variant="outline"
						size="sm"
						onclick={() => onlogs(s.name, `/services/${s.id}/logs`)}
					>
						<ScrollText data-icon="inline-start" />{t('Logs')}
					</Button>
					<Button
						variant="outline"
						size="sm"
						onclick={() => (history = { open: true, service: s })}
					>
						<History data-icon="inline-start" /><span class="max-sm:sr-only">{t('History')}</span>
					</Button>
					{#if can('edit')}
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
				</div>
				<dl
					class={[
						'mt-3 grid gap-x-6 gap-y-2 text-sm',
						usage?.available ? 'sm:grid-cols-2 lg:grid-cols-4' : 'sm:grid-cols-3'
					]}
				>
					<div>
						<dt class="text-xs text-muted-foreground">{t('Address')}</dt>
						<dd class="font-mono text-xs">
							{#each s.status.endpoints as e}
								<Tip text={e.error}>
									{#snippet trigger(tip)}
										<span {...tip} class="block" class:text-destructive={e.error}>
											{e.address || '—'} → {e.target}
										</span>
									{/snippet}
								</Tip>
							{:else}
								<span class="text-muted-foreground">{t('Only through routes')}</span>
							{/each}
						</dd>
					</div>
					<div>
						<dt class="text-xs text-muted-foreground">{t('Copies')}</dt>
						<dd class="flex flex-wrap gap-1">
							{#each s.status.replicas as r (r.id)}
								<Tip text={r.current ? replicaState(r) : t('Previous version')}>
									{#snippet trigger(tip)}
										<Badge
											{...tip}
											variant={r.ready ? 'secondary' : 'outline'}
											class="font-mono text-[10px]"
										>
											{r.name}{r.current ? '' : ' ↺'}
										</Badge>
									{/snippet}
								</Tip>
							{:else}
								<span class="text-xs text-muted-foreground">—</span>
							{/each}
						</dd>
					</div>
					<div>
						<dt class="text-xs text-muted-foreground">{t('Restarts')}</dt>
						<dd class="text-xs tabular-nums">
							{s.status.restarts}
							{#if s.status.healthRestarts}
								<span class="text-muted-foreground">
									({t('{n} by health checks', { n: s.status.healthRestarts })})
								</span>
							{/if}
						</dd>
					</div>
					{#if usage?.available}
						{@const u = used(s)}
						<div>
							<dt class="text-xs text-muted-foreground">{t('Usage')}</dt>
							<dd class="text-xs tabular-nums">
								{#if u}
									<Tip text={t('infra.usage.tip')}>
										{#snippet trigger(tip)}
											<span {...tip}>
												{t('CPU')}
												{cpu(u.cpuPercent)} · {memory(u.memoryBytes, u.memoryLimitBytes)}
											</span>
										{/snippet}
									</Tip>
								{:else}
									<span class="text-muted-foreground">—</span>
								{/if}
							</dd>
						</div>
					{/if}
				</dl>
				{#if s.status.lastError}
					<p class="mt-3 rounded-md bg-destructive/10 px-3 py-2 font-mono text-xs text-destructive">
						{s.status.lastError}
					</p>
				{/if}
				<RolloutNote rollout={s.status.rollout} />
				<EventsSection path={`/services/${s.id}/events`} />
			</li>
			{/snippet}</ContextMenu.Trigger>
			{#if can('edit')}<ContextMenu.Content>{@render menu(ContextMenu)}</ContextMenu.Content>{/if}
			</ContextMenu.Root>
		{/each}
	</ul>
	{/if}
	{/each}
{/if}

<RevisionsSheet
	bind:open={history.open}
	service={services?.find((s) => s.id === history.service?.id) ?? history.service}
	{reload}
/>

<ResourceSheet
	bind:open={form.open}
	bind:values={form.values}
	title={form.editing ? t('Edit {name}', { name: form.editing.name }) : t('New application')}
	description={t('infra.service.form.body')}
	specs={serviceSpecs(projects, !!form.editing, connections.all, connections.registries)}
	action={form.editing ? t('Save') : t('Create')}
	onsave={save}
/>
<MoveDialog bind:open={moveOpen} item={moving} path={moving ? `/services/${moving.id}` : ''} projectOnly onmoved={reload} />
