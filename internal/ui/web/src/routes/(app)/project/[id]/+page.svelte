<script lang="ts">
	import { confirmAction, askText } from '#lib/ask/ask.svelte.js';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { Plus, Folder as FolderIcon, FolderOpen, FolderPlus, FolderKanban, MoreHorizontal, Pencil, Trash2, Search, Workflow as WorkflowIcon } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { onAssistantChange } from '#lib/assistant/dock.svelte.js';
	import { wsPath, can } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ProjectView, Folder, Workflow, WorkflowSummary } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Breadcrumb from '#lib/components/ui/breadcrumb/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as InputGroup from '#lib/components/ui/input-group/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import WorkflowCard from '#lib/workspace/WorkflowCard.svelte';
	import NameDialog from '#lib/workspace/NameDialog.svelte';
	import MoveDialog from '#lib/workspace/MoveDialog.svelte';
	import { folderPath, childrenOf } from '#lib/workspace/folders.js';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import ActivityLog from '#lib/audit/ActivityLog.svelte';
	import { refreshProjects, setScope } from '#lib/workspace/scope.svelte.js';

	// A project is browsed like a repository: a folder tree on the left, the
	// current folder's subfolders and workflows on the right. The open folder
	// lives in the URL (?folder=) so it survives reloads and can be linked.
	const id = $derived(page.params.id!);
	const folderId = $derived(page.url.searchParams.get('folder') ?? '');
	const tab = $derived(page.url.searchParams.get('tab') === 'activity' ? 'activity' : 'workflows');
	let view = $state<ProjectView | null>(null);
	let q = $state('');
	let failed = $state('');

	let nameDialog = $state<{ open: boolean; title: string; action: string; name: string; description?: string; submit: (n: string, d: string) => Promise<void> }>({
		open: false, title: '', action: '', name: '', submit: async () => {}
	});
	let moving = $state<WorkflowSummary | null>(null);
	let moveOpen = $state(false);

	async function load() {
		try {
			view = await api.get<ProjectView>(wsPath(`/projects/${id}`));
			// Inside a project, the panel shows that project.
			setScope(id);
		} catch (e) {
			failed = e instanceof ApiError ? e.message : t('error.generic');
		}
	}
	$effect(() => {
		id;
		load();
	});
	onAssistantChange(load);

	const folders = $derived(view?.folders ?? []);
	const path = $derived(folderPath(folders, folderId));
	const current = $derived(path.at(-1));
	const subfolders = $derived(childrenOf(folders, folderId));
	const workflows = $derived(
		(view?.workflows ?? []).filter((w) =>
			q ? (w.name + ' ' + w.description).toLowerCase().includes(q.toLowerCase()) : w.folderId === folderId
		)
	);
	function countIn(f: Folder): number {
		return (view?.workflows ?? []).filter((w) => w.folderId === f.id).length + childrenOf(folders, f.id).length;
	}
	function open(f: string) {
		q = '';
		goto(f ? `?folder=${f}` : `/project/${id}`);
	}
	function fail(e: unknown): never {
		toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		throw e;
	}

	async function newWorkflow() {
		try {
			const wf = await api.post<Workflow>(wsPath('/workflows'), { name: t('Untitled workflow'), projectId: id, folderId });
			goto(`/workflow/${wf.id}`);
		} catch (e) {
			fail(e);
		}
	}
	function ask(title: string, action: string, name: string, submit: (n: string, d: string) => Promise<void>, description?: string) {
		nameDialog = { open: true, title, action, name, description, submit };
	}
	function newFolder() {
		ask(t('New folder'), t('Create'), '', async (name) => {
			await api.post(wsPath(`/projects/${id}/folders`), { name, parentId: folderId }).catch(fail);
			await load();
		});
	}
	function renameFolder(f: Folder) {
		ask(t('Rename folder'), t('Save'), f.name, async (name) => {
			await api.patch(wsPath(`/projects/${id}/folders/${f.id}`), { name }).catch(fail);
			await load();
		});
	}
	async function deleteFolder(f: Folder) {
		if (!(await confirmAction({ title: t('confirm.delete', { name: f.name }), action: t('Delete'), destructive: true }))) return;
		await api.del(wsPath(`/projects/${id}/folders/${f.id}`)).catch(fail);
		if (path.some((p) => p.id === f.id)) open(f.parentId);
		await load();
	}
	function editProject() {
		if (!view) return;
		ask(t('Edit project'), t('Save'), view.project.name, async (name, description) => {
			await api.patch(wsPath(`/projects/${id}`), { name, description }).catch(fail);
			await load();
			await refreshProjects();
		}, view.project.description);
	}
	async function deleteProject() {
		if (!view || !(await confirmAction({ title: t('confirm.delete', { name: view.project.name }), action: t('Delete'), destructive: true }))) return;
		try {
			await api.del(wsPath(`/projects/${id}`));
		} catch (e) {
			// Refused while the project still holds tables, apps or infrastructure.
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
			return;
		}
		await refreshProjects();
		goto('/');
	}
</script>

<svelte:head><title>{view?.project.name ?? t('Project')} · capivaraflow</title></svelte:head>

{#snippet tree(parent: string, depth: number)}
	{#each childrenOf(folders, parent) as f (f.id)}
		{@const active = f.id === folderId}
		{@const inPath = path.some((p) => p.id === f.id)}
		<li>
			<button
				class="flex w-full items-center gap-2 rounded-md py-1.5 pr-2 text-left text-sm transition-colors hover:bg-accent aria-[current=true]:bg-accent aria-[current=true]:font-medium"
				style:padding-left="{0.5 + depth * 0.875}rem"
				aria-current={active}
				onclick={() => open(f.id)}
			>
				{#if inPath}<FolderOpen class="size-4 shrink-0 text-primary" />{:else}<FolderIcon class="size-4 shrink-0 text-muted-foreground" />{/if}
				<span class="truncate">{f.name}</span>
			</button>
			{#if inPath && childrenOf(folders, f.id).length}
				<ul>{@render tree(f.id, depth + 1)}</ul>
			{/if}
		</li>
	{/each}
{/snippet}

<div class="flex h-full">
	<aside class="hidden w-60 shrink-0 overflow-y-auto border-r bg-card/50 p-3 md:block" aria-label={t('Folders')}>
		<button
			class="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm font-semibold transition-colors hover:bg-accent aria-[current=true]:bg-accent"
			aria-current={!folderId}
			onclick={() => open('')}
		>
			<FolderKanban class="size-4 shrink-0 text-primary" /><span class="truncate">{view?.project.name ?? ''}</span>
		</button>
		<ul class="mt-1">{@render tree('', 1)}</ul>
	</aside>

	<div class="min-w-0 flex-1 overflow-y-auto">
		<div class="page-frame">
			{#if failed}
				<Empty.Root class="mt-8"><Empty.Header><Empty.Title>{failed}</Empty.Title></Empty.Header></Empty.Root>
			{:else if !view}
				<Skeleton class="h-8 w-64" />
				<div class="mt-6 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">{#each [1, 2, 3] as _}<Skeleton class="h-44 rounded-xl" />{/each}</div>
			{:else}
				<Breadcrumb.Root>
					<Breadcrumb.List>
						<Breadcrumb.Item><Breadcrumb.Link href="/">{t('Projects')}</Breadcrumb.Link></Breadcrumb.Item>
						<Breadcrumb.Separator />
						<Breadcrumb.Item>
							{#if path.length}
								<Breadcrumb.Link href="/project/{id}">{view.project.name}</Breadcrumb.Link>
							{:else}
								<Breadcrumb.Page>{view.project.name}</Breadcrumb.Page>
							{/if}
						</Breadcrumb.Item>
						{#each path as f, i (f.id)}
							<Breadcrumb.Separator />
							<Breadcrumb.Item>
								{#if i < path.length - 1}
									<Breadcrumb.Link href="?folder={f.id}">{f.name}</Breadcrumb.Link>
								{:else}
									<Breadcrumb.Page>{f.name}</Breadcrumb.Page>
								{/if}
							</Breadcrumb.Item>
						{/each}
					</Breadcrumb.List>
				</Breadcrumb.Root>

				<div class="mt-3 flex flex-wrap items-start gap-3">
					<div class="min-w-0 basis-full sm:basis-0 sm:flex-1">
						<h1 class="truncate page-title">{current?.name ?? view.project.name}</h1>
						{#if !current && view.project.description}<p class="mt-1 text-sm text-muted-foreground">{view.project.description}</p>{/if}
						{#if !current && view.counts}
							{@const c = view.counts}
							<!-- What else the project holds: each opens its page showing this project. -->
							<p class="mt-1 flex flex-wrap gap-x-3 text-sm text-muted-foreground">
								<a class="touch-area relative hover:text-foreground hover:underline" href="/data?project={id}" onclick={() => setScope(id)}>{t(c.tables === 1 ? '1 table' : '{n} tables', { n: c.tables })}</a>
								<a class="touch-area relative hover:text-foreground hover:underline" href="/apps?project={id}" onclick={() => setScope(id)}>{t(c.apps === 1 ? '1 app' : '{n} apps', { n: c.apps })}</a>
								<a class="touch-area relative hover:text-foreground hover:underline" href="/infra?project={id}" onclick={() => setScope(id)}>{t(c.infra === 1 ? '1 infrastructure resource' : '{n} infrastructure resources', { n: c.infra })}</a>
							</p>
						{/if}
					</div>
					{#if can('edit')}
						<Button variant="outline" size="sm" onclick={newFolder}><FolderPlus data-icon="inline-start" />{t('New folder')}</Button>
						<Button size="sm" onclick={newWorkflow}><Plus data-icon="inline-start" />{t('New workflow')}</Button>
						<DropdownMenu.Root>
							<DropdownMenu.Trigger class="grid size-8 place-items-center rounded-md text-muted-foreground hover:bg-accent" aria-label={t('More')}>
								<MoreHorizontal class="size-4" />
							</DropdownMenu.Trigger>
							<DropdownMenu.Content align="end">
								<DropdownMenu.Group>
									{#if current}
										<DropdownMenu.Item onclick={() => renameFolder(current)}><Pencil />{t('Rename folder')}</DropdownMenu.Item>
										<DropdownMenu.Item variant="destructive" onclick={() => deleteFolder(current)}><Trash2 />{t('Delete folder')}</DropdownMenu.Item>
									{:else}
										<DropdownMenu.Item onclick={editProject}><Pencil />{t('Edit project')}</DropdownMenu.Item>
										<DropdownMenu.Item variant="destructive" onclick={deleteProject}><Trash2 />{t('Delete project')}</DropdownMenu.Item>
									{/if}
								</DropdownMenu.Group>
							</DropdownMenu.Content>
						</DropdownMenu.Root>
					{/if}
				</div>

				{#if !current}
					<Tabs.Root value={tab} onValueChange={(v) => goto(v === 'activity' ? '?tab=activity' : `/project/${id}`)} class="mt-4">
						<Tabs.List variant="line">
							<Tabs.Trigger value="workflows">{t('Workflows')}</Tabs.Trigger>
							<Tabs.Trigger value="activity">{t('Activity')}</Tabs.Trigger>
						</Tabs.List>
					</Tabs.Root>
				{/if}

				{#if tab === 'activity' && !current}
					<div class="mt-5"><ActivityLog projectId={id} /></div>
				{:else}
				<InputGroup.Root class="mt-5 max-w-xs">
					<InputGroup.Input placeholder={t('Search this project')} bind:value={q} aria-label={t('Search')} />
					<InputGroup.Addon><Search /></InputGroup.Addon>
				</InputGroup.Root>

				{#if !q && subfolders.length}
					<ul class="mt-5 grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
						{#each subfolders as f (f.id)}
							<li class="group/folder relative flex items-center gap-3 rounded-lg border bg-card px-3 py-2.5 transition-colors hover:border-foreground/20">
								<button class="absolute inset-0 rounded-lg" aria-label="{t('Open')} {f.name}" onclick={() => open(f.id)}></button>
								<FolderIcon class="size-5 shrink-0 text-primary" />
								<span class="min-w-0 flex-1">
									<span class="block truncate text-sm font-medium">{f.name}</span>
									<span class="block text-xs text-muted-foreground tabular-nums">{t(countIn(f) === 1 ? '1 item' : '{n} items', { n: countIn(f) })}</span>
								</span>
								{#if can('edit')}
									<DropdownMenu.Root>
										<DropdownMenu.Trigger class="relative z-10 grid size-7 place-items-center rounded-md text-muted-foreground hover:bg-accent" aria-label={t('More')}>
											<MoreHorizontal class="size-4" />
										</DropdownMenu.Trigger>
										<DropdownMenu.Content align="end">
											<DropdownMenu.Group>
												<DropdownMenu.Item onclick={() => renameFolder(f)}><Pencil />{t('Rename')}</DropdownMenu.Item>
												<DropdownMenu.Item variant="destructive" onclick={() => deleteFolder(f)}><Trash2 />{t('Delete')}</DropdownMenu.Item>
											</DropdownMenu.Group>
										</DropdownMenu.Content>
									</DropdownMenu.Root>
								{/if}
							</li>
						{/each}
					</ul>
				{/if}

				{#if workflows.length}
					<ul class="mt-5 divide-y overflow-hidden rounded-[var(--radius-panel)] border bg-card">
						{#each workflows as w (w.id)}
							<li><WorkflowCard {w} onchanged={load} onmove={(x) => ((moving = x), (moveOpen = true))} /></li>
						{/each}
					</ul>
				{:else if q || !subfolders.length}
					<Empty.Root class="mt-6 border border-dashed">
						<Empty.Header>
							<Empty.Media variant="icon"><WorkflowIcon /></Empty.Media>
							<Empty.Title>{q ? t('No workflow matches') : t('empty.folder.title')}</Empty.Title>
							{#if !q}<Empty.Description>{t('empty.folder.body')}</Empty.Description>{/if}
						</Empty.Header>
					</Empty.Root>
				{/if}
				{/if}
			{/if}
		</div>
	</div>
</div>

<NameDialog bind:open={nameDialog.open} title={nameDialog.title} action={nameDialog.action} name={nameDialog.name} description={nameDialog.description} onsubmit={nameDialog.submit} />
<MoveDialog bind:open={moveOpen} item={moving} path={moving ? `/workflows/${moving.id}` : ''} onmoved={load} />
