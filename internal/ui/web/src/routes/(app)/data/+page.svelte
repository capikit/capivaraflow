<script lang="ts">
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import {
		Plus,
		Database,
		Download,
		Upload,
		Trash2,
		Ellipsis,
		Columns3,
		Pencil,
		Copy,
		ArrowUp,
		ArrowDown,
		ChevronLeft,
		ChevronRight,
		Table2,
		FolderKanban,
		Folder as FolderIcon,
		FolderInput
	} from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api.js';
	import { wsPath, can } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as ContextMenu from '#lib/components/ui/context-menu/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import { cn } from '#lib/utils.js';
	import { confirmAction, askText } from '#lib/ask/ask.svelte.js';
	import RowEditor from '#lib/data/RowEditor.svelte';
	import { show } from '#lib/data/format.js';
	import type { ColumnType, DataColumn, DataRow, DataTable, Folder, ProjectSummary, ProjectView } from '#lib/types.js';
	import PlacePicker from '#lib/workspace/PlacePicker.svelte';
	import MoveDialog from '#lib/workspace/MoveDialog.svelte';
	import { flatTree, folderPath } from '#lib/workspace/folders.js';

	const SIZES = ['25', '50', '100'];
	const savedSize = typeof localStorage === 'undefined' ? null : localStorage.getItem('data.pageSize');
	let pageSize = $state(savedSize && SIZES.includes(savedSize) ? savedSize : '50');
	const PAGE = $derived(Number(pageSize));
	/** Ids of the rows ticked on this page. */
	let picked = $state<DataRow['id'][]>([]);
	const types: ColumnType[] = ['text', 'number', 'boolean', 'date', 'json'];

	let tables = $state<DataTable[] | null>(null);
	let current = $state<DataTable | null>(null);
	let rows = $state<DataRow[]>([]);
	let total = $state(0);
	let offset = $state(0);
	let sort = $state<{ column: string; desc: boolean } | null>(null);
	let loadingRows = $state(false);
	const editable = $derived(can('edit'));

	const selectedName = $derived(page.url.searchParams.get('table') ?? '');
	/** The project shown: '' every one, 'none' tables in no project, or an id. */
	const projectFilter = $derived(page.url.searchParams.get('project') ?? '');

	// Projects and their folders, to group the tables the way the
	// Automations page groups workflows.
	let projects = $state<ProjectSummary[]>([]);
	let folders = $state<Record<string, Folder[]>>({});
	async function loadProjects() {
		projects = await api.get<ProjectSummary[]>(wsPath('/projects'));
		const views = await Promise.all(projects.map((p) => api.get<ProjectView>(wsPath(`/projects/${p.id}`))));
		folders = Object.fromEntries(views.map((v) => [v.project.id, v.folders]));
	}

	async function loadTables() {
		tables = await api.get<DataTable[]>(wsPath('/tables'));
	}
	onMount(() => {
		loadTables();
		loadProjects();
	});

	type Group = { key: string; name: string; sections: { folder: string; tables: DataTable[] }[]; count: number };
	// Tables by project (in the projects' order, "No project" last), then by
	// folder (the project root first, then each folder by its path).
	const groups = $derived.by<Group[]>(() => {
		if (!tables) return [];
		const known = new Set(projects.map((p) => p.id));
		const list = [
			...projects.map((p) => ({ key: p.id, name: p.name })),
			{ key: 'none', name: t('No project') }
		].filter((g) => !projectFilter || g.key === projectFilter);
		return list
			.map((g) => {
				const mine = tables!.filter((x) => (g.key === 'none' ? !x.projectId || !known.has(x.projectId) : x.projectId === g.key));
				const fs = g.key === 'none' ? [] : (folders[g.key] ?? []);
				const ids = new Set(fs.map((f) => f.id));
				const sections = [
					{ folder: '', tables: mine.filter((x) => !x.folderId || !ids.has(x.folderId)) },
					...flatTree(fs).map(({ folder }) => ({
						folder: folderPath(fs, folder.id).map((f) => f.name).join(' / '),
						tables: mine.filter((x) => x.folderId === folder.id)
					}))
				].filter((sec) => sec.tables.length);
				return { ...g, sections, count: mine.length };
			})
			.filter((g) => g.count || g.key === projectFilter);
	});
	const visible = $derived(groups.flatMap((g) => g.sections.flatMap((sec) => sec.tables)));
	const projectName = $derived(new Map(projects.map((p) => [p.id, p.name])));

	function setFilter(v: string) {
		const q = new URLSearchParams();
		if (v) q.set('project', v);
		goto(`/data${q.size ? '?' + q : ''}`);
	}

	// The table in the address bar, or the first one shown.
	$effect(() => {
		if (!tables) return;
		const want = selectedName || visible[0]?.name || '';
		const found = tables.find((x) => x.name === want) ?? null;
		if (found?.name !== current?.name) {
			current = found;
			offset = 0;
			sort = null;
		} else if (found) current = found;
	});
	$effect(() => {
		if (current) loadRows(current.name, offset, sort);
		else rows = [];
	});

	async function loadRows(name: string, off: number, s: typeof sort) {
		loadingRows = true;
		const q = new URLSearchParams({ limit: String(PAGE), offset: String(off) });
		picked = [];
		if (s) q.set('sort', (s.desc ? '-' : '') + s.column);
		try {
			const res = await api.get<{ rows: DataRow[]; total: number }>(
				wsPath(`/tables/${name}/rows?${q}`)
			);
			if (current?.name === name) {
				rows = res.rows;
				total = res.total;
			}
		} finally {
			loadingRows = false;
		}
	}
	const reload = async () => {
		await loadTables();
		if (current) await loadRows(current.name, offset, sort);
	};

	/** Selects a table, leaving the project shown when the table is in it. */
	function reveal(tb: DataTable) {
		const fits = projectFilter === 'none' ? !tb.projectId : tb.projectId === projectFilter;
		const q = new URLSearchParams();
		if (projectFilter && fits) q.set('project', projectFilter);
		q.set('table', tb.name);
		goto(`/data?${q}`);
	}
	async function moved() {
		const name = moving?.name;
		await loadTables();
		const tb = tables?.find((x) => x.name === name);
		if (tb) reveal(tb);
	}

	function pick(name: string) {
		const q = new URLSearchParams();
		if (projectFilter) q.set('project', projectFilter);
		q.set('table', name);
		goto(`/data?${q}`);
	}

	function sortBy(column: string) {
		sort =
			sort?.column === column
				? sort.desc
					? null
					: { column, desc: true }
				: { column, desc: false };
		offset = 0;
	}

	// New table
	let newOpen = $state(false);
	let newName = $state('');
	let newCols = $state<DataColumn[]>([{ name: '', type: 'text' }]);
	let newError = $state('');
	let newProject = $state('');
	let newFolder = $state('');
	// A new table goes into the project shown, if one is.
	function openNew() {
		newProject = projectFilter && projectFilter !== 'none' ? projectFilter : '';
		newFolder = '';
		newError = '';
		newOpen = true;
	}
	async function createTable(e: Event) {
		e.preventDefault();
		newError = '';
		try {
			const tb = await api.post<DataTable>(wsPath('/tables'), {
				name: newName,
				projectId: newProject,
				folderId: newFolder,
				columns: newCols
					.filter((c) => c.name.trim())
					.map((c) => ({ name: slug(c.name), type: c.type }))
			});
			newOpen = false;
			newName = '';
			newCols = [{ name: '', type: 'text' }];
			await loadTables();
			reveal(tb);
		} catch (err: any) {
			newError = err.message;
		}
	}
	function slug(s: string) {
		return s
			.normalize('NFD')
			.replace(/[̀-ͯ]/g, '')
			.toLowerCase()
			.replace(/[^a-z0-9]+/g, '_')
			.replace(/^_+|_+$/g, '');
	}

	// Moving to another project or folder.
	let moveOpen = $state(false);
	/** The table being moved, kept apart from current, which follows the list. */
	let moving = $state<DataTable | null>(null);
	const where = $derived.by(() => {
		if (!current?.projectId) return t('No project');
		const f = current.folderId ? folderPath(folders[current.projectId] ?? [], current.folderId) : [];
		return [projectName.get(current.projectId) ?? t('No project'), ...f.map((x) => x.name)].join(' / ');
	});

	// Columns
	let colOpen = $state(false);
	let col = $state<DataColumn>({ name: '', type: 'text' });
	let colError = $state('');
	async function addColumn(e: Event) {
		e.preventDefault();
		if (!current) return;
		colError = '';
		try {
			await api.patch(wsPath(`/tables/${current.name}`), {
				add: [{ name: slug(col.name), type: col.type }]
			});
			colOpen = false;
			col = { name: '', type: 'text' };
			await reload();
		} catch (err: any) {
			colError = err.message;
		}
	}
	async function dropColumn(name: string) {
		if (
			!current ||
			!(await confirmAction({
				title: t('data.dropColumn', { name }),
				action: t('Delete column'),
				destructive: true
			}))
		)
			return;
		try {
			await api.patch(wsPath(`/tables/${current.name}`), { drop: [name] });
			await reload();
		} catch (err: any) {
			toast.error(err.message);
		}
	}
	async function renameColumn(name: string) {
		if (!current) return;
		const to = await askText({
			title: t('Rename column'),
			label: t('Name'),
			value: name,
			action: t('Rename')
		});
		if (!to || slug(to) === name) return;
		try {
			await api.patch(wsPath(`/tables/${current.name}`), { rename: { [name]: slug(to) } });
			await reload();
		} catch (err: any) {
			toast.error(err.message);
		}
	}

	// Rows
	let rowOpen = $state(false);
	let editing = $state<DataRow | null>(null);
	function openRow(r: DataRow | null) {
		editing = r;
		rowOpen = true;
	}
	async function saveRow(values: Record<string, unknown>) {
		if (!current) return;
		if (editing) await api.patch(wsPath(`/tables/${current.name}/rows/${editing.id}`), values);
		else await api.post(wsPath(`/tables/${current.name}/rows`), values);
		await reload();
	}
	async function duplicateRow(r: DataRow) {
		if (!current) return;
		const copy: Record<string, unknown> = {};
		for (const c of current.columns) copy[c.name] = r[c.name];
		try {
			await api.post(wsPath(`/tables/${current.name}/rows`), copy);
			await reload();
		} catch (err: any) {
			toast.error(err.message);
		}
	}
	async function deleteRow(r: DataRow) {
		if (
			!current ||
			!(await confirmAction({
				title: t('data.deleteRow', { id: r.id }),
				action: t('Delete row'),
				destructive: true
			}))
		)
			return;
		await api.del(wsPath(`/tables/${current.name}/rows/${r.id}`));
		await reload();
	}
	const allPicked = $derived(rows.length > 0 && picked.length === rows.length);
	function togglePick(id: DataRow['id'], on: boolean) {
		picked = on ? [...picked.filter((x) => x !== id), id] : picked.filter((x) => x !== id);
	}
	function setPageSize(v: string) {
		pageSize = v;
		localStorage.setItem('data.pageSize', v);
		offset = 0;
	}
	async function deletePicked() {
		const ids = [...picked];
		if (
			!current ||
			!ids.length ||
			!(await confirmAction({
				title: t('data.deleteRows', { n: ids.length }),
				body: t('data.deleteRows.body'),
				action: t('Delete rows'),
				destructive: true
			}))
		)
			return;
		const name = current.name;
		try {
			for (let i = 0; i < ids.length; i += 8)
				await Promise.all(ids.slice(i, i + 8).map((id) => api.del(wsPath(`/tables/${name}/rows/${id}`))));
			toast.success(t('data.rowsDeleted', { n: ids.length }));
		} catch (err: any) {
			toast.error(err.message);
		}
		if (offset > 0 && ids.length === rows.length) offset = Math.max(0, offset - PAGE);
		await reload();
	}
	const copyPicked = () => copyValue(rows.filter((r) => picked.includes(r.id)));
	async function copyValue(v: unknown) {
		await navigator.clipboard.writeText(
			typeof v === 'object' && v !== null ? JSON.stringify(v) : String(v ?? '')
		);
		toast.success(t('Copied'));
	}

	async function dropTable() {
		if (
			!current ||
			!(await confirmAction({
				title: t('data.dropTable', { name: current.name, n: current.rows }),
				action: t('Delete table'),
				destructive: true
			}))
		)
			return;
		await api.del(wsPath(`/tables/${current.name}`));
		toast.success(t('Deleted'));
		await loadTables();
		goto('/data');
	}

	// CSV
	let fileInput = $state<HTMLInputElement>();
	async function importCSV(e: Event) {
		const f = (e.currentTarget as HTMLInputElement).files?.[0];
		if (!f || !current) return;
		const res = await fetch('/api/v1' + wsPath(`/tables/${current.name}/import`), {
			method: 'POST',
			credentials: 'same-origin',
			headers: { 'Content-Type': 'text/csv', 'X-Requested-With': 'capivaraflow' },
			body: f
		});
		const data = await res.json().catch(() => ({}));
		(e.currentTarget as HTMLInputElement).value = '';
		if (!res.ok) return toast.error(data?.error?.message ?? res.statusText);
		toast.success(t('{n} rows imported', { n: data.imported }));
		await reload();
	}

	const typeOf = (name: string): ColumnType | undefined =>
		current?.columns.find((c) => c.name === name)?.type ??
		(name === 'id' ? 'number' : name.endsWith('_at') ? 'date' : undefined);
</script>

<svelte:head><title>{t('Data')} · capivaraflow</title></svelte:head>

{#snippet rowMenu(r: DataRow, Menu: typeof DropdownMenu | typeof ContextMenu)}
		<Menu.Group>
			<Menu.Item onSelect={() => openRow(r)}>
				<Pencil />{editable ? t('Edit row') : t('Open')}
			</Menu.Item>
			{#if editable}<Menu.Item onSelect={() => duplicateRow(r)}>
					<Copy />{t('Duplicate')}
				</Menu.Item>{/if}
			<Menu.Item onSelect={() => copyValue(r)}><Copy />{t('Copy as JSON')}</Menu.Item>
		</Menu.Group>
		{#if editable}
			<Menu.Separator />
			<Menu.Group>
				<Menu.Item variant="destructive" onSelect={() => deleteRow(r)}>
					<Trash2 />{t('Delete row')}
				</Menu.Item>
			</Menu.Group>
		{/if}
{/snippet}

<div class="flex h-full min-h-0 flex-col md:flex-row">
	<!-- Tables -->
	<aside class="flex shrink-0 flex-col border-b md:min-h-0 md:w-64 md:border-r md:border-b-0">
		<div class="flex items-center justify-between gap-2 px-4 pt-7 pb-3 sm:pt-10">
			<h1 class="page-title">
				{t('Data')}
			</h1>
			{#if editable}
				<Button size="sm" variant="outline" onclick={openNew}>
					<Plus data-icon="inline-start" />{t('Table')}
				</Button>
			{/if}
		</div>
		{#if tables?.length}
			<div class="px-3 pb-2">
				<OptionSelect
					size="sm"
					value={projectFilter}
					aria-label={t('data.filter')}
					options={[
						{ value: '', label: t('All projects') },
						...projects.map((p) => ({ value: p.id, label: p.name })),
						{ value: 'none', label: t('No project') }
					]}
					onValueChange={setFilter}
				/>
			</div>
			<nav class="flex max-h-56 flex-col gap-3 overflow-y-auto px-3 pb-3 md:max-h-none md:min-h-0 md:flex-1" aria-label={t('Tables')}>
				{#each groups as g (g.key)}
					<section class="flex flex-col gap-0.5" aria-label={g.name}>
						<h2 class="flex items-center gap-1.5 px-2 pt-1 pb-0.5 text-xs font-medium text-muted-foreground">
							<FolderKanban class="size-3.5 shrink-0 text-layer-flow" />
							<span class="min-w-0 flex-1 truncate">{g.name}</span>
							<span class="tabular-nums">{g.count}</span>
						</h2>
						{#if !g.count}
							<p class="px-2 py-1 text-xs text-muted-foreground">{t('data.none.inProject')}</p>
						{/if}
						{#each g.sections as sec (sec.folder)}
							{#if sec.folder}
								<div class="flex items-center gap-1.5 px-2 pt-1 text-xs text-muted-foreground">
									<FolderIcon class="size-3.5 shrink-0" />
									<span class="min-w-0 truncate">{sec.folder}</span>
								</div>
							{/if}
							{#each sec.tables as x (x.name)}
								{@const active = x.name === current?.name}
								<Button
									variant={active ? 'secondary' : 'ghost'}
									size="sm"
									class={cn('relative w-full shrink-0 justify-start', sec.folder && 'pl-5', !active && 'text-muted-foreground')}
									aria-current={active ? 'page' : undefined}
									onclick={() => pick(x.name)}
								>
									{#if active}<span
											class="absolute top-1.5 bottom-1.5 left-0 w-[3px] rounded-r bg-layer-data"
										></span>{/if}
									<Table2 data-icon="inline-start" class="text-layer-data" />
									<span class="min-w-0 flex-1 truncate text-left font-mono">{x.name}</span>
									<Badge variant="outline" class="tabular-nums">{x.rows}</Badge>
								</Button>
							{/each}
						{/each}
					</section>
				{/each}
			</nav>
		{/if}
		<p class="hidden px-4 pb-4 text-xs leading-relaxed text-muted-foreground md:block">
			{t('data.apart')}
		</p>
	</aside>

	<!-- Rows -->
	<section class="flex min-h-0 min-w-0 flex-1 flex-col">
		{#if tables && !tables.length}
			<div class="p-4 sm:p-8">
				<Empty.Root class="border border-dashed">
					<Empty.Header>
						<Empty.Media variant="icon"><Database /></Empty.Media>
						<Empty.Title>{t('data.empty.title')}</Empty.Title>
						<Empty.Description>{t('data.empty.body')}</Empty.Description>
					</Empty.Header>
					{#if editable}<Empty.Content>
							<Button onclick={openNew}>
								<Plus data-icon="inline-start" />{t('New table')}
							</Button>
						</Empty.Content>{/if}
				</Empty.Root>
			</div>
		{:else if current}
			<header class="flex flex-wrap items-end gap-2 border-b px-4 pt-7 pb-3 sm:px-6 sm:pt-10">
				<div class="min-w-0 flex-1">
					<div class="truncate font-mono text-[15px] font-medium">{current.name}</div>
					<div class="text-xs text-muted-foreground">
						<span class="inline-flex items-center gap-1"><FolderKanban class="size-3 text-layer-flow" />{where}</span> ·
						{t('{n} rows', { n: current.rows })} · {t('{n} columns', { n: current.columns.length })} ·
						{t('updated {when}', { when: relTime(current.updatedAt) })}
					</div>
				</div>
				{#if editable}
					<Button size="sm" onclick={() => openRow(null)}>
						<Plus data-icon="inline-start" />{t('Add row')}
					</Button>
				{/if}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger>
						{#snippet child({ props })}<Button
								{...props}
								size="icon-sm"
								variant="outline"
								aria-label={t('More')}
							>
								<Ellipsis />
							</Button>{/snippet}
					</DropdownMenu.Trigger>
					<DropdownMenu.Content align="end" class="w-52">
						<DropdownMenu.Group>
							{#if editable}
								<DropdownMenu.Item onSelect={() => (colOpen = true)}>
									<Columns3 />{t('Add column')}
								</DropdownMenu.Item>
								<DropdownMenu.Item onSelect={() => fileInput?.click()}>
									<Upload />{t('Import CSV')}
								</DropdownMenu.Item>
								<DropdownMenu.Item onSelect={() => ((moving = current), (moveOpen = true))}>
									<FolderInput />{t('Move to…')}
								</DropdownMenu.Item>
							{/if}
							<DropdownMenu.Item
								onSelect={() =>
									(location.href = '/api/v1' + wsPath(`/tables/${current!.name}/export.csv`))}
							>
								<Download />{t('Export CSV')}
							</DropdownMenu.Item>
						</DropdownMenu.Group>
						{#if editable}
							<DropdownMenu.Separator />
							<DropdownMenu.Group>
								<DropdownMenu.Item variant="destructive" onSelect={dropTable}>
									<Trash2 />{t('Delete table')}
								</DropdownMenu.Item>
							</DropdownMenu.Group>
						{/if}
					</DropdownMenu.Content>
				</DropdownMenu.Root>
				<input
					bind:this={fileInput}
					type="file"
					accept=".csv,text/csv"
					class="hidden"
					onchange={importCSV}
				/>
			</header>

			{#if !rows.length && !loadingRows}
				<Empty.Root class="flex-1">
					<Empty.Header>
						<Empty.Media variant="icon"><Table2 /></Empty.Media>
						<Empty.Description>{t('data.noRows')}</Empty.Description>
					</Empty.Header>
				</Empty.Root>
			{:else}
				<!-- Phones: one card per row -->
				<Item.Group class="min-h-0 flex-1 gap-2 overflow-y-auto p-3 md:hidden">
					{#each rows as r (r.id)}
						<Item.Root variant="outline" size="sm" class="bg-card">
							{#snippet child({ props })}
								<button {...props} onclick={() => openRow(r)}>
									<Item.Content class="min-w-0">
										<Item.Description class="tabular-nums">#{r.id}</Item.Description>
										<dl
											class="grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-x-3 gap-y-1 text-left"
										>
											{#each current!.columns.slice(0, 6) as c (c.name)}
												<dt class="truncate font-mono text-xs text-muted-foreground">{c.name}</dt>
												<dd class="truncate">{show(c.type, r[c.name]) || '—'}</dd>
											{/each}
										</dl>
									</Item.Content>
								</button>
							{/snippet}
						</Item.Root>
					{/each}
				</Item.Group>

				<!-- Larger screens: a grid -->
				<div class="hidden min-h-0 flex-1 overflow-auto md:block">
					<Table.Root class="w-max min-w-full">
						<Table.Header class="sticky top-0 bg-background">
							<Table.Row>
								{#if editable}
									<Table.Head class="w-9 px-3">
										<Checkbox
											checked={allPicked}
											indeterminate={picked.length > 0 && !allPicked}
											onCheckedChange={(v) => (picked = v ? rows.map((r) => r.id) : [])}
											aria-label={t('Select all')}
										/>
									</Table.Head>
								{/if}
								{#each ['id', ...current.columns.map((c) => c.name), 'updated_at'] as name (name)}
									{@const own = name !== 'id' && name !== 'updated_at'}
									<Table.Head class="px-3">
										<ContextMenu.Root>
											<ContextMenu.Trigger>
												{#snippet child({ props })}
													<Button
														{...props}
														variant="ghost"
														size="xs"
														class="-ml-2 font-mono font-normal text-muted-foreground"
														onclick={() => sortBy(name)}
													>
														{name}
														{#if own}<Badge variant="outline" class="font-sans">
																{t('coltype.' + typeOf(name))}
															</Badge>{/if}
														{#if sort?.column === name}
															{#if sort.desc}<ArrowDown data-icon="inline-end" />{:else}<ArrowUp
																	data-icon="inline-end"
																/>{/if}
														{/if}
													</Button>
												{/snippet}
											</ContextMenu.Trigger>
											<ContextMenu.Content class="w-52">
												<ContextMenu.Group>
													<ContextMenu.Item onSelect={() => (sort = { column: name, desc: false })}>
														<ArrowUp />{t('Sort ascending')}
													</ContextMenu.Item>
													<ContextMenu.Item onSelect={() => (sort = { column: name, desc: true })}>
														<ArrowDown />{t('Sort descending')}
													</ContextMenu.Item>
												</ContextMenu.Group>
												{#if own && editable}
													<ContextMenu.Separator />
													<ContextMenu.Group>
														<ContextMenu.Item onSelect={() => renameColumn(name)}>
															<Pencil />{t('Rename column')}
														</ContextMenu.Item>
														<ContextMenu.Item
															variant="destructive"
															onSelect={() => dropColumn(name)}
														>
															<Trash2 />{t('Delete column')}
														</ContextMenu.Item>
													</ContextMenu.Group>
												{/if}
											</ContextMenu.Content>
										</ContextMenu.Root>
									</Table.Head>
								{/each}
								<Table.Head class="w-9"><span class="sr-only">{t('Actions')}</span></Table.Head>
							</Table.Row>
						</Table.Header>
						<Table.Body>
							{#each rows as r (r.id)}
								<ContextMenu.Root>
									<ContextMenu.Trigger>
										{#snippet child({ props })}
											<Table.Row
												{...props}
												class="cursor-default"
												data-state={picked.includes(r.id) ? 'selected' : undefined}
												ondblclick={() => openRow(r)}
											>
												{#if editable}
													<Table.Cell class="w-9 px-3">
														<Checkbox
															checked={picked.includes(r.id)}
															onCheckedChange={(v) => togglePick(r.id, v)}
															aria-label={t('data.selectRow', { id: r.id })}
														/>
													</Table.Cell>
												{/if}
												<Table.Cell
													class="px-3 font-mono text-xs text-muted-foreground tabular-nums"
												>
													{r.id}
												</Table.Cell>
												{#each current!.columns as c (c.name)}
													<Table.Cell
														class={cn(
															'max-w-80 truncate px-3',
															c.type === 'number' && 'text-right tabular-nums',
															c.type === 'json' && 'font-mono text-xs'
														)}
													>
														{show(c.type, r[c.name])}
													</Table.Cell>
												{/each}
												<Table.Cell class="px-3 text-xs text-muted-foreground">
													{relTime(r.updated_at)}
												</Table.Cell>
												<Table.Cell class="sticky right-0 w-9 bg-background px-1">
													<DropdownMenu.Root>
														<DropdownMenu.Trigger>
															{#snippet child({ props })}
																<Button {...props} variant="ghost" size="icon-sm" aria-label={t('data.rowActions', { id: r.id })}>
																	<Ellipsis />
																</Button>
															{/snippet}
														</DropdownMenu.Trigger>
														<DropdownMenu.Content align="end" class="w-52">{@render rowMenu(r, DropdownMenu)}</DropdownMenu.Content>
													</DropdownMenu.Root>
												</Table.Cell>
											</Table.Row>
										{/snippet}
									</ContextMenu.Trigger>
									<ContextMenu.Content class="w-52">{@render rowMenu(r, ContextMenu)}</ContextMenu.Content>
								</ContextMenu.Root>
							{/each}
						</Table.Body>
					</Table.Root>
				</div>

				<footer class="flex flex-wrap items-center gap-x-4 gap-y-2 border-t px-4 py-2 text-xs text-muted-foreground">
					{#if picked.length}
						<span class="font-medium text-foreground tabular-nums">{t('{n} selected', { n: picked.length })}</span>
						<Button size="sm" variant="outline" onclick={copyPicked}><Copy data-icon="inline-start" />{t('Copy as JSON')}</Button>
						<Button size="sm" variant="destructive" onclick={deletePicked}><Trash2 data-icon="inline-start" />{t('Delete rows')}</Button>
						<Button size="sm" variant="ghost" onclick={() => (picked = [])}>{t('Clear selection')}</Button>
					{/if}
					<div class="ml-auto flex items-center gap-2">
						<span class="hidden sm:inline">{t('Rows per page')}</span>
						<div class="hidden w-20 sm:block">
							<OptionSelect
								value={pageSize}
								options={SIZES.map((v) => ({ value: v, label: v }))}
								onValueChange={setPageSize}
								aria-label={t('Rows per page')}
							/>
						</div>
						<span class="tabular-nums">
							{total ? offset + 1 : 0}–{Math.min(offset + PAGE, total)} / {total}
						</span>
						<Button
							size="icon-sm"
							variant="ghost"
							disabled={offset === 0}
							onclick={() => (offset = Math.max(0, offset - PAGE))}
							aria-label={t('Previous')}
						>
							<ChevronLeft />
						</Button>
						<Button
							size="icon-sm"
							variant="ghost"
							disabled={offset + PAGE >= total}
							onclick={() => (offset += PAGE)}
							aria-label={t('Next')}
						>
							<ChevronRight />
						</Button>
					</div>
				</footer>
			{/if}
		{/if}
	</section>
</div>

{#if current}
	<RowEditor
		bind:open={rowOpen}
		table={current}
		row={editing}
		readonly={!editable}
		onsave={saveRow}
	/>
{/if}

<Dialog.Root bind:open={newOpen}>
	<Dialog.Content class="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
		<Dialog.Header>
			<Dialog.Title>{t('New table')}</Dialog.Title>
			<Dialog.Description>{t('data.new.body')}</Dialog.Description>
		</Dialog.Header>
		<form onsubmit={createTable}>
			<Field.FieldGroup>
				<Field.Field>
					<Field.FieldLabel for="table-name">{t('Name')}</Field.FieldLabel>
					<Input
						id="table-name"
						bind:value={newName}
						placeholder={t('table.example')}
						required
						autocomplete="off"
					/>
					{#if newName && slug(newName) !== newName}<Field.FieldDescription class="font-mono">
							{slug(newName)}
						</Field.FieldDescription>{/if}
				</Field.Field>
				<PlacePicker bind:projectId={newProject} bind:folderId={newFolder} allowNone idPrefix="new-table" />
				<Field.FieldSet>
					<Field.FieldLegend variant="label">{t('Columns')}</Field.FieldLegend>
					{#each newCols as c, i (i)}
						<Field.Field orientation="horizontal">
							<Input
								class="min-w-0 flex-1"
								bind:value={c.name}
								placeholder={t('column name')}
								aria-label={t('column name')}
							/>
							<OptionSelect
								class="w-32 shrink-0"
								bind:value={c.type}
								aria-label={t('Type')}
								options={types.map((ty) => ({ value: ty, label: t('coltype.' + ty) }))}
							/>
							<Button
								type="button"
								size="icon-sm"
								variant="ghost"
								onclick={() => newCols.splice(i, 1)}
								aria-label={t('Remove')}
							>
								<Trash2 />
							</Button>
						</Field.Field>
					{/each}
					<Button
						type="button"
						size="sm"
						variant="ghost"
						class="self-start"
						onclick={() => newCols.push({ name: '', type: 'text' })}
					>
						<Plus data-icon="inline-start" />{t('Add column')}
					</Button>
				</Field.FieldSet>
				{#if newError}<Field.FieldError>{newError}</Field.FieldError>{/if}
				<Dialog.Footer>
					<Button variant="outline" type="button" onclick={() => (newOpen = false)}>
						{t('Cancel')}
					</Button>
					<Button type="submit">{t('Create table')}</Button>
				</Dialog.Footer>
			</Field.FieldGroup>
		</form>
	</Dialog.Content>
</Dialog.Root>

<Dialog.Root bind:open={colOpen}>
	<Dialog.Content class="sm:max-w-md">
		<Dialog.Header><Dialog.Title>{t('Add column')}</Dialog.Title></Dialog.Header>
		<form onsubmit={addColumn}>
			<Field.FieldGroup>
				<Field.Field orientation="horizontal">
					<Input
						class="min-w-0 flex-1"
						bind:value={col.name}
						placeholder={t('column name')}
						aria-label={t('column name')}
						required
					/>
					<OptionSelect
						class="w-32 shrink-0"
						bind:value={col.type}
						aria-label={t('Type')}
						options={types.map((ty) => ({ value: ty, label: t('coltype.' + ty) }))}
					/>
				</Field.Field>
				{#if colError}<Field.FieldError>{colError}</Field.FieldError>{/if}
				<Dialog.Footer>
					<Button variant="outline" type="button" onclick={() => (colOpen = false)}>
						{t('Cancel')}
					</Button>
					<Button type="submit">{t('Add column')}</Button>
				</Dialog.Footer>
			</Field.FieldGroup>
		</form>
	</Dialog.Content>
</Dialog.Root>

<MoveDialog
	bind:open={moveOpen}
	item={moving}
	path={moving ? `/tables/${moving.name}` : ''}
	allowNone
	description={t('data.move.body')}
	onmoved={moved}
/>
