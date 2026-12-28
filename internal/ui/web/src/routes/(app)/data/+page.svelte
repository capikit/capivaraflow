<script lang="ts">
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { onMount, untrack } from 'svelte';
	import { onAssistantChange } from '#lib/assistant/dock.svelte.js';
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
	import { slug, toQuery, type RowFilter } from '#lib/data/conditions.js';
	import { sendCSV } from '#lib/data/csv.js';
	import { usesOfColumn, usesOfTable } from '#lib/data/uses.js';
	import RowTools from '#lib/data/RowTools.svelte';
	import ColumnsDialog from '#lib/data/ColumnsDialog.svelte';
	import ExportDialog from '#lib/data/ExportDialog.svelte';
	import NewTableDialog from '#lib/data/NewTableDialog.svelte';
	import type { ColumnType, DataColumn, DataRow, DataTable, Folder, ProjectSummary, ProjectView } from '#lib/types.js';
	import MoveDialog from '#lib/workspace/MoveDialog.svelte';
	import { flatTree, folderPath } from '#lib/workspace/folders.js';
	import { scope } from '#lib/workspace/scope.svelte.js';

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
	/** What finds a row: words, as written and as asked, and filters. */
	let search = $state('');
	let words = $state('');
	let filters = $state<RowFilter[]>([]);
	const finding = $derived(!!words || filters.length > 0);
	let loadingRows = $state(false);
	const editable = $derived(can('edit'));

	const selectedName = $derived(page.url.searchParams.get('table') ?? '');
	/** The project shown (the panel's choice): '' every one, 'none' tables in no project, or an id. */
	const projectFilter = $derived(scope.project);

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
	onAssistantChange(() => reload());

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

	// The table in the address bar, or the first one shown.
	$effect(() => {
		if (!tables) return;
		const want = selectedName || visible[0]?.name || '';
		const found = tables.find((x) => x.name === want) ?? null;
		if (found?.name !== current?.name) {
			current = found;
			offset = 0;
			sort = null;
			search = words = '';
			filters = [];
		} else if (found) current = found;
	});
	// What is typed is asked once the person stops, from the first page.
	$effect(() => {
		const next = search.trim();
		if (next === untrack(() => words)) return;
		const wait = setTimeout(() => ((words = next), (offset = 0)), 250);
		return () => clearTimeout(wait);
	});
	/** The query of the rows shown, but for the page. */
	const query = $derived.by(() => {
		const q = new URLSearchParams();
		if (sort) q.set('sort', (sort.desc ? '-' : '') + sort.column);
		if (words) q.set('search', words);
		if (filters.length) q.set('where', JSON.stringify(filters.map((f) => toQuery(f, typeOf(f.column) ?? 'text'))));
		return q.toString();
	});
	$effect(() => {
		if (current) loadRows(current.name, offset, query);
		else rows = [];
	});

	let asked = 0;
	async function loadRows(name: string, off: number, q: string) {
		const mine = ++asked;
		loadingRows = true;
		picked = [];
		try {
			const res = await api.get<{ rows: DataRow[]; total: number }>(
				wsPath(`/tables/${name}/rows?limit=${PAGE}&offset=${off}&${q}`)
			);
			// An answer that arrives late does not replace a newer one.
			if (mine !== asked) return;
			rows = res.rows;
			total = res.total;
		} catch (e: any) {
			if (mine === asked) toast.error(e.message);
		} finally {
			if (mine === asked) loadingRows = false;
		}
	}
	const reload = async () => {
		await loadTables();
		if (current) await loadRows(current.name, offset, query);
	};
	function findAll() {
		search = words = '';
		filters = [];
		offset = 0;
	}

	/** Selects a table (it stays selected even when another project is shown). */
	function reveal(tb: DataTable) {
		pick(tb.name);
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

	let newOpen = $state(false);
	let columnsOpen = $state(false);
	let exportOpen = $state(false);
	async function made(name: string) {
		await loadTables();
		pick(name);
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
		if (!current) return;
		const body = await usesOfColumn(current.name, name);
		if (!(await confirmAction({ title: t('data.dropColumn', { name }), body, action: t('Delete column'), destructive: true }))) return;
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
			body: await usesOfColumn(current.name, name),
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

	/** From the list of columns: one dialog at a time, and the list again after. */
	const fromList = (act: (name: string) => Promise<unknown>) => async (name: string) => {
		columnsOpen = false;
		await act(name);
		columnsOpen = true;
	};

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
		if (!current) return;
		const { name, rows: n } = current;
		const body = await usesOfTable(name);
		if (!(await confirmAction({ title: t('data.dropTable', { name, n }), body, action: t('Delete table'), destructive: true }))) return;
		await api.del(wsPath(`/tables/${name}`));
		toast.success(t('Deleted'));
		await loadTables();
		goto('/data');
	}

	// CSV
	let fileInput = $state<HTMLInputElement>();
	async function importCSV() {
		const f = fileInput?.files?.[0];
		if (!f || !current) return;
		if (fileInput) fileInput.value = ''; // the same file may be chosen again
		try {
			toast.success(t('{n} rows imported', { n: await sendCSV(current.name, f) }));
		} catch (e: any) {
			return toast.error(e.message);
		}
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
		<div class="flex items-center justify-between gap-2 px-4 pt-6 pb-3 sm:pt-7">
			<h1 class="page-title">
				{t('Data')}
			</h1>
			{#if editable}
				<Button size="sm" class="max-sm:h-10" variant="outline" onclick={() => (newOpen = true)}>
					<Plus data-icon="inline-start" />{t('Table')}
				</Button>
			{/if}
		</div>
		{#if tables?.length}
			<!-- A phone has room for the rows or for a list of tables, not for both. -->
			{#if visible.length}<div class="px-4 pb-3 md:hidden">
				<OptionSelect
					class="font-mono data-[size=default]:h-10"
					aria-label={t('Tables')}
					value={current?.name ?? ''}
					placeholder={current?.name}
					options={groups.flatMap((g) =>
						g.sections.flatMap((sec) =>
							sec.tables.map((x) => ({ value: x.name, label: x.name, group: [g.name, sec.folder].filter(Boolean).join(' / ') }))
						)
					)}
					onValueChange={pick}
				/>
			</div>{/if}
			<nav class={cn('flex flex-col gap-3 overflow-y-auto px-3 pb-3 md:min-h-0 md:flex-1', visible.length && 'max-md:hidden')} aria-label={t('Tables')}>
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
							<Button onclick={() => (newOpen = true)}>
								<Plus data-icon="inline-start" />{t('New table')}
							</Button>
						</Empty.Content>{/if}
				</Empty.Root>
			</div>
		{:else if current}
			<header class="flex flex-wrap items-center gap-2 border-b px-4 py-3 sm:px-6 md:items-end md:pt-10">
				<div class="min-w-0 flex-1">
					<div class="truncate font-mono text-[15px] font-medium max-md:hidden">{current.name}</div>
					<div class="text-xs text-muted-foreground">
						<span class="inline-flex items-center gap-1"><FolderKanban class="size-3 text-layer-flow" />{where}</span> ·
						{t('{n} rows', { n: current.rows })} · {t('{n} columns', { n: current.columns.length })} ·
						{t('updated {when}', { when: relTime(current.updatedAt) })}
					</div>
				</div>
				{#if editable}
					<Button size="sm" class="max-sm:h-10" onclick={() => openRow(null)}>
						<Plus data-icon="inline-start" />{t('Add row')}
					</Button>
				{/if}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger>
						{#snippet child({ props })}<Button
								{...props}
								size="icon-sm"
								class="max-sm:size-10"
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
									<Plus />{t('Add column')}
								</DropdownMenu.Item>
								<DropdownMenu.Item onSelect={() => (columnsOpen = true)}>
									<Columns3 />{t('data.columns.edit')}
								</DropdownMenu.Item>
								<DropdownMenu.Item onSelect={() => fileInput?.click()}>
									<Upload />{t('Import CSV')}
								</DropdownMenu.Item>
								<DropdownMenu.Item onSelect={() => ((moving = current), (moveOpen = true))}>
									<FolderInput />{t('Move to…')}
								</DropdownMenu.Item>
							{/if}
							<DropdownMenu.Item onSelect={() => (exportOpen = true)}>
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

			{#if current.rows || finding}
				<RowTools
					columns={current.columns}
					bind:search
					bind:filters={() => filters, (v) => ((filters = v), (offset = 0))}
					bind:sort={() => sort, (v) => ((sort = v), (offset = 0))}
				/>
			{/if}
			{#if !rows.length && !loadingRows}
				<Empty.Root class="flex-1">
					<Empty.Header>
						<Empty.Media variant="icon"><Table2 /></Empty.Media>
						<Empty.Description>{t(finding ? 'data.noMatch' : 'data.noRows')}</Empty.Description>
					</Empty.Header>
					{#if finding}<Empty.Content>
							<Button variant="outline" class="max-sm:h-10" onclick={findAll}>{t('data.noMatch.all')}</Button>
						</Empty.Content>{/if}
				</Empty.Root>
			{:else}
				<!-- Phones: one card per row -->
				<Item.Group class="min-h-0 flex-1 gap-2 overflow-y-auto p-3 md:hidden">
					{#each rows as r (r.id)}
						<Item.Root variant="outline" size="sm" class="flex-nowrap items-start bg-card pr-1">
							<button type="button" class="min-w-0 flex-1 rounded-sm text-left outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50" onclick={() => openRow(r)}>
								<Item.Content class="min-w-0">
									<Item.Description class="tabular-nums">#{r.id}</Item.Description>
									<dl class="grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-x-3 gap-y-1">
										{#each current!.columns.slice(0, 6) as c (c.name)}
											<dt class="truncate font-mono text-xs text-muted-foreground">{c.name}</dt>
											<dd class="truncate">{show(c.type, r[c.name]) || '—'}</dd>
										{/each}
									</dl>
								</Item.Content>
							</button>
							<Item.Actions>
								<DropdownMenu.Root>
									<DropdownMenu.Trigger>
										{#snippet child({ props })}
											<Button {...props} variant="ghost" size="icon" class="size-10" aria-label={t('data.rowActions', { id: r.id })}><Ellipsis /></Button>
										{/snippet}
									</DropdownMenu.Trigger>
									<DropdownMenu.Content align="end" class="w-52">{@render rowMenu(r, DropdownMenu)}</DropdownMenu.Content>
								</DropdownMenu.Root>
							</Item.Actions>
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

				<!-- Room on the right for the assistant's round button, which sits over this corner. -->
				<footer class="flex flex-wrap items-center gap-x-4 gap-y-2 border-t py-2 pr-20 pl-4 text-xs text-muted-foreground md:pr-24">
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
							class="max-sm:size-10"
							variant="ghost"
							disabled={offset === 0}
							onclick={() => (offset = Math.max(0, offset - PAGE))}
							aria-label={t('Previous')}
						>
							<ChevronLeft />
						</Button>
						<Button
							size="icon-sm"
							class="max-sm:size-10"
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

{#if current}
	<ColumnsDialog bind:open={columnsOpen} table={current} onrename={fromList(renameColumn)} ondrop={fromList(dropColumn)} />
	<ExportDialog bind:open={exportOpen} table={current.name} />
{/if}
<NewTableDialog bind:open={newOpen} taken={(tables ?? []).map((x) => x.name)} onmade={made} />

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
