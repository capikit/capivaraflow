<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { Plus, Database, Download, Upload, Trash2, Ellipsis, Columns3, Pencil, Copy, ArrowUp, ArrowDown, ChevronLeft, ChevronRight, Table2 } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api.js';
	import { wsPath, can } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as ContextMenu from '#lib/components/ui/context-menu/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import RowEditor from '#lib/data/RowEditor.svelte';
	import { show } from '#lib/data/format.js';
	import type { ColumnType, DataColumn, DataRow, DataTable } from '#lib/types.js';

	const PAGE = 100;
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

	async function loadTables() {
		tables = await api.get<DataTable[]>(wsPath('/tables'));
	}
	onMount(loadTables);

	// The table in the address bar, or the first one.
	$effect(() => {
		if (!tables) return;
		const want = selectedName || tables[0]?.name || '';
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
		if (s) q.set('sort', (s.desc ? '-' : '') + s.column);
		try {
			const res = await api.get<{ rows: DataRow[]; total: number }>(wsPath(`/tables/${name}/rows?${q}`));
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

	function pick(name: string) {
		goto(`/data?table=${encodeURIComponent(name)}`);
	}

	function sortBy(column: string) {
		sort = sort?.column === column ? (sort.desc ? null : { column, desc: true }) : { column, desc: false };
		offset = 0;
	}

	// New table
	let newOpen = $state(false);
	let newName = $state('');
	let newCols = $state<DataColumn[]>([{ name: '', type: 'text' }]);
	let newError = $state('');
	async function createTable(e: Event) {
		e.preventDefault();
		newError = '';
		try {
			const tb = await api.post<DataTable>(wsPath('/tables'), {
				name: newName,
				columns: newCols.filter((c) => c.name.trim()).map((c) => ({ name: slug(c.name), type: c.type }))
			});
			newOpen = false;
			newName = '';
			newCols = [{ name: '', type: 'text' }];
			await loadTables();
			pick(tb.name);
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

	// Columns
	let colOpen = $state(false);
	let col = $state<DataColumn>({ name: '', type: 'text' });
	let colError = $state('');
	async function addColumn(e: Event) {
		e.preventDefault();
		if (!current) return;
		colError = '';
		try {
			await api.patch(wsPath(`/tables/${current.name}`), { add: [{ name: slug(col.name), type: col.type }] });
			colOpen = false;
			col = { name: '', type: 'text' };
			await reload();
		} catch (err: any) {
			colError = err.message;
		}
	}
	async function dropColumn(name: string) {
		if (!current || !confirm(t('data.dropColumn', { name }))) return;
		try {
			await api.patch(wsPath(`/tables/${current.name}`), { drop: [name] });
			await reload();
		} catch (err: any) {
			toast.error(err.message);
		}
	}
	async function renameColumn(name: string) {
		if (!current) return;
		const to = prompt(t('New name'), name);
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
		if (!current || !confirm(t('data.deleteRow', { id: r.id }))) return;
		await api.del(wsPath(`/tables/${current.name}/rows/${r.id}`));
		await reload();
	}
	async function copyValue(v: unknown) {
		await navigator.clipboard.writeText(typeof v === 'object' && v !== null ? JSON.stringify(v) : String(v ?? ''));
		toast.success(t('Copied'));
	}

	async function dropTable() {
		if (!current || !confirm(t('data.dropTable', { name: current.name, n: current.rows }))) return;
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
			headers: { 'Content-Type': 'text/csv', 'X-Requested-With': 'llmflow' },
			body: f
		});
		const data = await res.json().catch(() => ({}));
		(e.currentTarget as HTMLInputElement).value = '';
		if (!res.ok) return toast.error(data?.error?.message ?? res.statusText);
		toast.success(t('{n} rows imported', { n: data.imported }));
		await reload();
	}

	const typeOf = (name: string): ColumnType | undefined => current?.columns.find((c) => c.name === name)?.type ?? (name === 'id' ? 'number' : name.endsWith('_at') ? 'date' : undefined);
	const inputCls =
		'w-full rounded-md border border-input bg-background px-2.5 py-1.5 text-sm shadow-xs outline-none focus:border-ring focus:ring-3 focus:ring-ring/30';
</script>

<svelte:head><title>{t('Data')} · llmflow</title></svelte:head>

{#snippet rowMenu(r: DataRow, v?: unknown)}
	<ContextMenu.Content class="w-52">
		{#if v !== undefined}
			<ContextMenu.Item onSelect={() => copyValue(v)}><Copy />{t('Copy value')}</ContextMenu.Item>
			<ContextMenu.Separator />
		{/if}
		<ContextMenu.Item onSelect={() => openRow(r)}><Pencil />{editable ? t('Edit row') : t('Open')}</ContextMenu.Item>
		{#if editable}
			<ContextMenu.Item onSelect={() => duplicateRow(r)}><Copy />{t('Duplicate')}</ContextMenu.Item>
			<ContextMenu.Separator />
			<ContextMenu.Item variant="destructive" onSelect={() => deleteRow(r)}><Trash2 />{t('Delete row')}</ContextMenu.Item>
		{/if}
	</ContextMenu.Content>
{/snippet}

<div class="flex h-full min-h-0 flex-col md:flex-row">
	<!-- Tables -->
	<aside class="shrink-0 border-b md:w-60 md:border-r md:border-b-0">
		<div class="flex items-center justify-between gap-2 px-4 pt-5 pb-3 md:pt-7">
			<h1 class="font-display text-[26px] leading-none font-semibold tracking-tight md:text-[28px]">{t('Data')}</h1>
			{#if editable}
				<Button size="sm" variant="outline" onclick={() => (newOpen = true)}><Plus data-icon="inline-start" />{t('Table')}</Button>
			{/if}
		</div>
		{#if tables?.length}
			<nav class="flex gap-1 overflow-x-auto px-3 pb-3 md:flex-col md:overflow-visible" aria-label={t('Tables')}>
				{#each tables as x (x.name)}
					<button
						class="relative flex shrink-0 items-center gap-2 rounded-[var(--radius)] px-2.5 py-1.5 text-left text-sm hover:bg-accent md:w-full {x.name === current?.name ? 'bg-accent font-medium' : 'text-muted-foreground'}"
						onclick={() => pick(x.name)}
					>
						{#if x.name === current?.name}<span class="absolute top-1.5 bottom-1.5 left-0 w-[3px] rounded-r bg-layer-data"></span>{/if}
						<Table2 class="size-4 shrink-0 text-layer-data" />
						<span class="min-w-0 flex-1 truncate font-mono text-[13px]">{x.name}</span>
						<span class="text-xs text-muted-foreground tabular-nums">{x.rows}</span>
					</button>
				{/each}
			</nav>
		{/if}
		<p class="hidden px-4 pb-4 text-xs leading-relaxed text-muted-foreground md:block">{t('data.apart')}</p>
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
					{#if editable}<Empty.Content><Button onclick={() => (newOpen = true)}><Plus data-icon="inline-start" />{t('New table')}</Button></Empty.Content>{/if}
				</Empty.Root>
			</div>
		{:else if current}
			<header class="flex flex-wrap items-center gap-2 border-b px-4 py-3">
				<div class="min-w-0 flex-1">
					<div class="truncate font-mono text-[15px] font-medium">{current.name}</div>
					<div class="text-xs text-muted-foreground">
						{t('{n} rows', { n: current.rows })} · {t('{n} columns', { n: current.columns.length })} · {t('updated {when}', { when: relTime(current.updatedAt) })}
					</div>
				</div>
				{#if editable}
					<Button size="sm" onclick={() => openRow(null)}><Plus data-icon="inline-start" />{t('Add row')}</Button>
				{/if}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger>
						{#snippet child({ props })}<Button {...props} size="icon-sm" variant="outline" aria-label={t('More')}><Ellipsis /></Button>{/snippet}
					</DropdownMenu.Trigger>
					<DropdownMenu.Content align="end" class="w-52">
						{#if editable}
							<DropdownMenu.Item onSelect={() => (colOpen = true)}><Columns3 />{t('Add column')}</DropdownMenu.Item>
							<DropdownMenu.Item onSelect={() => fileInput?.click()}><Upload />{t('Import CSV')}</DropdownMenu.Item>
						{/if}
						<DropdownMenu.Item onSelect={() => (location.href = '/api/v1' + wsPath(`/tables/${current!.name}/export.csv`))}><Download />{t('Export CSV')}</DropdownMenu.Item>
						{#if editable}
							<DropdownMenu.Separator />
							<DropdownMenu.Item variant="destructive" onSelect={dropTable}><Trash2 />{t('Delete table')}</DropdownMenu.Item>
						{/if}
					</DropdownMenu.Content>
				</DropdownMenu.Root>
				<input bind:this={fileInput} type="file" accept=".csv,text/csv" class="hidden" onchange={importCSV} />
			</header>

			{#if !rows.length && !loadingRows}
				<div class="grid flex-1 place-items-center p-8 text-center text-sm text-muted-foreground">
					<p class="max-w-sm text-pretty">{t('data.noRows')}</p>
				</div>
			{:else}
				<!-- Phones: one card per row -->
				<ul class="grid min-h-0 flex-1 auto-rows-min gap-2 overflow-y-auto p-3 md:hidden">
					{#each rows as r (r.id)}
						<li>
							<button class="w-full rounded-[var(--radius-panel)] border bg-card p-3 text-left" onclick={() => openRow(r)}>
								<div class="mb-1.5 text-xs text-muted-foreground tabular-nums">#{r.id}</div>
								<dl class="grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-x-3 gap-y-1 text-sm">
									{#each current.columns.slice(0, 6) as c (c.name)}
										<dt class="truncate font-mono text-[12px] text-muted-foreground">{c.name}</dt>
										<dd class="truncate">{show(c.type, r[c.name]) || '—'}</dd>
									{/each}
								</dl>
							</button>
						</li>
					{/each}
				</ul>

				<!-- Larger screens: a grid -->
				<div class="hidden min-h-0 flex-1 overflow-auto md:block">
					<table class="w-max min-w-full border-separate border-spacing-0 text-sm">
						<thead class="sticky top-0 z-10 bg-background">
							<tr>
								{#each ['id', ...current.columns.map((c) => c.name), 'updated_at'] as name (name)}
									{@const own = name !== 'id' && name !== 'updated_at'}
									<th class="border-b px-3 py-2 text-left font-normal whitespace-nowrap">
										<ContextMenu.Root>
											<ContextMenu.Trigger>
												<button class="flex items-center gap-1.5 font-mono text-[12.5px] text-muted-foreground hover:text-foreground" onclick={() => sortBy(name)}>
													{name}
													{#if own}<span class="font-sans text-[11px] opacity-60">{t('coltype.' + typeOf(name))}</span>{/if}
													{#if sort?.column === name}
														{#if sort.desc}<ArrowDown class="size-3.5" />{:else}<ArrowUp class="size-3.5" />{/if}
													{/if}
												</button>
											</ContextMenu.Trigger>
											<ContextMenu.Content class="w-52">
												<ContextMenu.Item onSelect={() => (sort = { column: name, desc: false })}><ArrowUp />{t('Sort ascending')}</ContextMenu.Item>
												<ContextMenu.Item onSelect={() => (sort = { column: name, desc: true })}><ArrowDown />{t('Sort descending')}</ContextMenu.Item>
												{#if own && editable}
													<ContextMenu.Separator />
													<ContextMenu.Item onSelect={() => renameColumn(name)}><Pencil />{t('Rename column')}</ContextMenu.Item>
													<ContextMenu.Item variant="destructive" onSelect={() => dropColumn(name)}><Trash2 />{t('Delete column')}</ContextMenu.Item>
												{/if}
											</ContextMenu.Content>
										</ContextMenu.Root>
									</th>
								{/each}
							</tr>
						</thead>
						<tbody>
							{#each rows as r (r.id)}
								<ContextMenu.Root>
									<ContextMenu.Trigger>
										{#snippet child({ props })}
											<tr {...props} class="cursor-default hover:bg-accent/50" ondblclick={() => openRow(r)}>
												<td class="border-b px-3 py-1.5 font-mono text-[12px] text-muted-foreground tabular-nums">{r.id}</td>
												{#each current!.columns as c (c.name)}
													<td class="max-w-80 truncate border-b px-3 py-1.5 {c.type === 'number' ? 'text-right tabular-nums' : ''} {c.type === 'json' ? 'font-mono text-[12px]' : ''}">{show(c.type, r[c.name])}</td>
												{/each}
												<td class="border-b px-3 py-1.5 text-xs whitespace-nowrap text-muted-foreground">{relTime(r.updated_at)}</td>
											</tr>
										{/snippet}
									</ContextMenu.Trigger>
									{@render rowMenu(r)}
								</ContextMenu.Root>
							{/each}
						</tbody>
					</table>
				</div>

				{#if total > PAGE}
					<footer class="flex items-center justify-end gap-2 border-t px-4 py-2 text-xs text-muted-foreground">
						<span class="tabular-nums">{offset + 1}–{Math.min(offset + PAGE, total)} / {total}</span>
						<Button size="icon-sm" variant="ghost" disabled={offset === 0} onclick={() => (offset = Math.max(0, offset - PAGE))} aria-label={t('Previous')}><ChevronLeft /></Button>
						<Button size="icon-sm" variant="ghost" disabled={offset + PAGE >= total} onclick={() => (offset += PAGE)} aria-label={t('Next')}><ChevronRight /></Button>
					</footer>
				{/if}
			{/if}
		{/if}
	</section>
</div>

{#if current}
	<RowEditor bind:open={rowOpen} table={current} row={editing} onsave={saveRow} />
{/if}

<Dialog.Root bind:open={newOpen}>
	<Dialog.Content class="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
		<Dialog.Header>
			<Dialog.Title>{t('New table')}</Dialog.Title>
			<Dialog.Description>{t('data.new.body')}</Dialog.Description>
		</Dialog.Header>
		<form class="grid gap-4" onsubmit={createTable}>
			<label class="grid gap-1.5 text-sm font-medium">
				{t('Name')}
				<input class={inputCls} bind:value={newName} placeholder="quotes" required />
				{#if newName && slug(newName) !== newName}<span class="font-mono text-xs font-normal text-muted-foreground">{slug(newName)}</span>{/if}
			</label>
			<div class="grid gap-2">
				<span class="text-sm font-medium">{t('Columns')}</span>
				{#each newCols as c, i (i)}
					<div class="flex gap-2">
						<input class="{inputCls} min-w-0 flex-1" bind:value={c.name} placeholder={t('column name')} />
						<select class="{inputCls} w-32 pr-8" bind:value={c.type}>
							{#each types as ty}<option value={ty}>{t('coltype.' + ty)}</option>{/each}
						</select>
						<Button type="button" size="icon-sm" variant="ghost" onclick={() => newCols.splice(i, 1)} aria-label={t('Remove')}><Trash2 /></Button>
					</div>
				{/each}
				<Button type="button" size="sm" variant="ghost" class="justify-self-start" onclick={() => newCols.push({ name: '', type: 'text' })}><Plus data-icon="inline-start" />{t('Add column')}</Button>
			</div>
			{#if newError}<p class="text-sm text-destructive">{newError}</p>{/if}
			<Dialog.Footer>
				<Button variant="outline" type="button" onclick={() => (newOpen = false)}>{t('Cancel')}</Button>
				<Button type="submit">{t('Create table')}</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>

<Dialog.Root bind:open={colOpen}>
	<Dialog.Content class="sm:max-w-md">
		<Dialog.Header><Dialog.Title>{t('Add column')}</Dialog.Title></Dialog.Header>
		<form class="grid gap-4" onsubmit={addColumn}>
			<div class="flex gap-2">
				<input class="{inputCls} min-w-0 flex-1" bind:value={col.name} placeholder={t('column name')} required />
				<select class="{inputCls} w-32 pr-8" bind:value={col.type}>
					{#each types as ty}<option value={ty}>{t('coltype.' + ty)}</option>{/each}
				</select>
			</div>
			{#if colError}<p class="text-sm text-destructive">{colError}</p>{/if}
			<Dialog.Footer>
				<Button variant="outline" type="button" onclick={() => (colOpen = false)}>{t('Cancel')}</Button>
				<Button type="submit">{t('Add column')}</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
