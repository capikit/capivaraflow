<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import { onMount, onDestroy } from 'svelte';
	import { dock, onAssistantChange } from '#lib/assistant/dock.svelte.js';
	import { MediaQuery } from 'svelte/reactivity';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { toast } from 'svelte-sonner';
	import {
		ArrowLeft,
		ArrowUp,
		ArrowDown,
		Ellipsis,
		Plus,
		Settings2,
		ExternalLink,
		Globe,
		Lock,
		FilePlus2,
		Pencil,
		Trash2,
		Undo2,
		Redo2,
		Monitor,
		Tablet,
		Smartphone,
		Layers as LayersIcon,
		Palette,
		Copy,
		ChevronUp,
		ChevronDown,
		Rows3,
		History as HistoryIcon,
		SlidersHorizontal,
		X
	} from '@lucide/svelte';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath, can } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { confirmAction, askText } from '#lib/ask/ask.svelte.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as ContextMenu from '#lib/components/ui/context-menu/index.js';
	import * as Sheet from '#lib/components/ui/sheet/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import { Button, buttonVariants } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import SaveControl from '#lib/components/SaveControl.svelte';
	import { autosave, guardUnsaved } from '#lib/autosave.svelte.js';
	import AppPageView from '#lib/apps/AppPageView.svelte';
	import BlockSettings from '#lib/apps/BlockSettings.svelte';
	import BlockSize from '#lib/apps/BlockSize.svelte';
	import StylePanel from '#lib/apps/StylePanel.svelte';
	import ThemePanel from '#lib/apps/ThemePanel.svelte';
	import PageSettings from '#lib/apps/PageSettings.svelte';
	import Layers from '#lib/apps/Layers.svelte';
	import AppLinks from '#lib/apps/AppLinks.svelte';
	import AppVersions from '#lib/apps/AppVersions.svelte';
	import MediaPicker from '#lib/media/MediaPicker.svelte';
	import { squareIcon } from '#lib/media/upload.js';
	import { Link2 } from '@lucide/svelte';
	import { BLOCKS, BLOCK_GROUPS, blockKind } from '#lib/apps/blocks.js';
	import { provideSite } from '#lib/apps/links.js';
	import { preview } from '#lib/apps/preview.js';
	import { provideSource } from '#lib/apps/source.js';
	import { groupsOf } from '#lib/apps/reading.js';
	import { TEMPLATES, fromTemplate, type SectionTemplate } from '#lib/apps/templates.js';
	import { History } from '#lib/apps/history.svelte.js';
	import { cn } from '#lib/utils.js';
	import { clip, copyBlock } from '#lib/apps/clipboard.svelte.js';
	import { themeClass, themeStyle } from '#lib/apps/style.js';
	import { bottom, reading, resize, settle, shift, toSide } from '#lib/apps/layout.js';
	import { columnsOf, provideColumns } from '#lib/data/columns.js';
	import type { App, AppBlock, AppPage, AppSection, AppStyle, DataTable } from '#lib/types.js';

	// Edits an app: its pages, their sections, the blocks in them, how each
	// looks and the theme they share. The canvas draws the page exactly as
	// visitors get it, at the width of the screen chosen in the toolbar.
	let app = $state<App | null>(null);
	let pageId = $state('');
	let selected = $state('');
	let sectionId = $state('');
	let version = $state(0);
	let status = $state<'saved' | 'saving' | 'unsaved' | 'error'>('saved');
	let settingsOpen = $state(false);
	let settingsTab = $state('general');
	let layersOpen = $state(false);
	let versionsOpen = $state(false);
	// When the app on the screen was saved, by the server's clock.
	let savedAt = '';
	let panelTab = $state('content');
	let device = $state<'desktop' | 'tablet' | 'phone'>('desktop');
	// From this width on the inspector sits beside the canvas; below it, it is
	// docked under the canvas. Either way the element being edited stays in view.
	const wide = new MediaQuery('min-width: 768px');
	let tall = $state(false);
	/** The settings of the page, asked for where they have no place of their own. */
	let pageOpen = $state(false);
	const roomy = new MediaQuery('min-width: 1280px');
	const history = new History();
	const rid = () => Math.random().toString(36).slice(2, 10);

	const unsavedNow = () => status === 'unsaved' || status === 'error';
	const unguard = guardUnsaved(unsavedNow, save);
	const warn = (e: BeforeUnloadEvent) => unsavedNow() && e.preventDefault();
	window.addEventListener('beforeunload', warn);
	onDestroy(() => {
		unguard();
		window.removeEventListener('beforeunload', warn);
	});

	onMount(async () => {
		try {
			app = await api.get<App>(wsPath(`/apps/${page.params.slug}`));
			pageId = app.pages[0]?.id ?? '';
			savedAt = app.updatedAt;
			history.reset(app);
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
			goto('/apps', { replaceState: true });
		}
	});

	/** Shows the app as something else saved it, as one step of Undo. */
	function show(next: App, by: string) {
		clearTimeout(timer);
		app = next;
		savedAt = next.updatedAt;
		if (!next.pages.some((p) => p.id === pageId)) pageId = next.pages[0]?.id ?? '';
		history.push($state.snapshot(app), by);
		status = 'saved';
		version++;
	}

	// What the settings that ask for a column choose from: the columns of the
	// block's table or, for the filters, those of every table on the page.
	let tables = $state<DataTable[]>([]);
	const loadTables = async () => (tables = await api.get<DataTable[]>(wsPath('/tables')).catch(() => tables));
	onMount(loadTables);

	// The assistant saved this app (from the dock): show its version, unless
	// changes made here wait to be saved; then say so and keep them.
	onAssistantChange(async () => {
		loadTables();
		if (!app) return;
		try {
			const next = await api.get<App>(wsPath(`/apps/${app.id}`));
			if (next.updatedAt === savedAt) return; // it changed something else
			if (status === 'saved') show(next, `assistant ${dock.turns}`);
			else toast.info(t('apps.assistant.changed'));
		} catch {
			/* deleted or out of reach: the page stays as it is */
		}
	});

	const current = $derived(app?.pages.find((p) => p.id === pageId) ?? app?.pages[0]);
	// The index of pages is drawn here too; its links lead nowhere while editing.
	provideSite(() => (app ? { pages: app.pages, address: () => '#' } : undefined));
	// The canvas shows what the page on the screen would, saved or not.
	provideSource(preview(() => app?.id ?? '', () => current?.filters ?? []));
	const section = $derived(current?.sections.find((s) => s.id === sectionId));
	const block = $derived(current?.sections.flatMap((s) => s.blocks).find((b) => b.id === selected));
	const columns = $derived(columnsOf(tables, block ? [block.props.table] : (current?.sections ?? []).flatMap((s) => s.blocks.map((b) => b.props.table))));
	provideColumns(() => columns);
	const editable = $derived(can('edit'));
	/** What the side panel is about. */
	const focus = $derived(block ? 'block' : section ? 'section' : 'page');
	const panelName = $derived(t(focus === 'page' ? 'Page settings' : focus === 'section' ? 'Section settings' : 'Block settings'));

	// Selecting something (in the layers, or when the docked panel opens and
	// the canvas shrinks) brings it into view.
	$effect(() => {
		if (selected || sectionId) reveal(selected, sectionId);
	});
	const reveal = (id: string, sec = '') =>
		requestAnimationFrame(() => {
			const el = document.querySelector(id ? `[data-block="${id}"]` : `[data-section="${sec}"]`);
			el?.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
		});

	let timer: ReturnType<typeof setTimeout> | undefined;
	function changed(record = true) {
		if (record && app) history.push($state.snapshot(app));
		clearTimeout(timer);
		if (!autosave.on) {
			status = 'unsaved';
			return;
		}
		status = 'saving';
		timer = setTimeout(save, 500);
	}
	async function save() {
		if (!app) return;
		clearTimeout(timer);
		status = 'saving';
		try {
			const now = $state.snapshot(app) as App;
			// A filter is saved once it says which column it looks at.
			for (const p of now.pages) p.filters = p.filters?.filter((f) => f.column);
			const out = await api.put<App>(wsPath(`/apps/${app.id}`), now);
			app.slug = out.slug;
			savedAt = out.updatedAt;
			status = 'saved';
			version++;
		} catch (e) {
			status = 'error';
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		}
	}
	function travel(to: App | null) {
		if (!to || !app) return;
		app = to;
		if (!to.pages.some((p) => p.id === pageId)) pageId = to.pages[0]?.id ?? '';
		changed(false);
	}

	// Sections.
	function setSections(sections: AppSection[]) {
		if (!current) return;
		current.sections = sections;
		changed();
	}
	/** The section new blocks go to: the selected one, or the last, made if the page has none. */
	function target(): AppSection | undefined {
		if (!current) return;
		let sec = current.sections.find((s) => s.id === sectionId) ?? current.sections.at(-1);
		if (!sec) {
			current.sections.push({ id: 's' + rid(), style: {}, blocks: [] });
			sec = current.sections[0];
		}
		return sec;
	}
	function addSection(tpl: SectionTemplate) {
		if (!current) return;
		const sec = fromTemplate(tpl, t);
		const at = current.sections.findIndex((s) => s.id === sectionId);
		const next = [...current.sections];
		next.splice(at < 0 ? next.length : at + 1, 0, sec);
		setSections(next);
		sectionId = sec.id;
		selected = '';
	}
	function moveSection(id: string, by: number) {
		if (!current) return;
		const i = current.sections.findIndex((s) => s.id === id);
		const j = i + by;
		if (i < 0 || j < 0 || j >= current.sections.length) return;
		const next = [...current.sections];
		[next[i], next[j]] = [next[j], next[i]];
		setSections(next);
	}
	function duplicateSection(id: string) {
		if (!current) return;
		const i = current.sections.findIndex((s) => s.id === id);
		if (i < 0) return;
		const copy: AppSection = structuredClone($state.snapshot(current.sections[i]));
		copy.id = 's' + rid();
		copy.blocks.forEach((b) => (b.id = rid()));
		const next = [...current.sections];
		next.splice(i + 1, 0, copy);
		setSections(next);
		sectionId = copy.id;
		selected = '';
	}
	async function removeSection(id: string) {
		const sec = current?.sections.find((s) => s.id === id);
		if (!current || !sec) return;
		if (sec.blocks.length && !(await confirmAction({ title: t('apps.section.delete', { n: sec.blocks.length }), action: t('Delete'), destructive: true }))) return;
		setSections(current.sections.filter((s) => s.id !== id));
		if (sectionId === id) sectionId = '';
		selected = '';
	}
	function patchSection(patch: Partial<AppSection>) {
		if (!section) return;
		Object.assign(section, patch);
		changed();
	}

	// Blocks.
	function place(b: AppBlock, into = target()) {
		if (!into) return;
		into.blocks = settle([...into.blocks, b], b.id);
		sectionId = into.id;
		selected = b.id;
		changed();
	}
	function addBlock(type: string, into?: string) {
		const k = blockKind(type);
		const sec = (into && current?.sections.find((s) => s.id === into)) || target();
		if (!k || !sec) return;
		place({ id: rid(), type, x: 0, y: bottom(sec.blocks), w: k.size.w, h: k.size.h, props: structuredClone(k.props) }, sec);
	}
	function setProps(props: Record<string, any>) {
		if (!block) return;
		block.props = props;
		changed();
	}
	function setBlockStyle(style: AppStyle) {
		if (!block) return;
		block.style = style;
		changed();
	}
	const home = (id: string) => current?.sections.find((s) => s.blocks.some((b) => b.id === id));
	/** The blocks beside the selected one, as they are read. */
	const order = $derived(reading(home(selected)?.blocks ?? []));
	/** Moves the selected block, or gives it another size, in its section. */
	function arrange(by: (blocks: AppBlock[], id: string) => AppBlock[]) {
		const sec = home(selected);
		if (!sec) return;
		sec.blocks = by($state.snapshot(sec.blocks) as AppBlock[], selected);
		reveal(selected);
		changed();
	}
	function duplicate() {
		const sec = home(selected);
		if (!sec || !block) return;
		place({ ...structuredClone($state.snapshot(block)), id: rid(), y: block.y + block.h }, sec);
	}
	function removeBlock() {
		const sec = home(selected);
		if (!sec) return;
		sec.blocks = sec.blocks.filter((b) => b.id !== selected);
		selected = '';
		changed();
	}
	function paste() {
		const sec = target();
		if (!clip.block || !sec) return;
		place({ ...structuredClone($state.snapshot(clip.block)), id: rid(), x: 0, y: bottom(sec.blocks) }, sec);
	}

	function keys(e: KeyboardEvent) {
		if (!editable || !app) return;
		const el = e.target as HTMLElement;
		if (el.closest('input, textarea, select, [contenteditable], [role="dialog"], .cm-editor')) return;
		const mod = e.ctrlKey || e.metaKey;
		const k = e.key.toLowerCase();
		if (mod && k === 'z') travel(e.shiftKey ? history.redo<App>() : history.undo<App>());
		else if (mod && k === 'y') travel(history.redo<App>());
		else if (mod && k === 'c' && block && !getSelection()?.toString()) copyBlock($state.snapshot(block));
		else if (mod && k === 'v' && clip.block) paste();
		else if (mod && k === 'd' && block) duplicate();
		else if ((k === 'delete' || k === 'backspace') && block) removeBlock();
		else if (k === 'escape') selected = '';
		else return;
		e.preventDefault();
	}

	// Pages.
	function patchPage(patch: Partial<AppPage>) {
		if (!current) return;
		Object.assign(current, patch);
		changed();
	}
	async function addPage() {
		if (!app) return;
		const title = await askText({ title: t('New page'), label: t('Title'), action: t('Add page') });
		if (!title) return;
		let path =
			title
				.toLowerCase()
				.normalize('NFD')
				.replace(/[̀-ͯ]/g, '')
				.replace(/[^a-z0-9]+/g, '-')
				.replace(/^-|-$/g, '') || 'page';
		while (path === 'edit' || app.pages.some((p) => p.path === path)) path += '-2';
		const p: AppPage = { id: rid(), title, path, sections: [{ id: 's' + rid(), style: {}, blocks: [] }] };
		app.pages.push(p);
		pageId = p.id;
		selected = sectionId = '';
		changed();
	}
	function openPage(id: string) {
		pageId = id;
		selected = sectionId = '';
	}
	async function renamePage(id: string) {
		const p = app?.pages.find((x) => x.id === id);
		if (!p) return;
		const title = await askText({ title: t('Rename page'), label: t('Title'), value: p.title, action: t('Rename') });
		if (title) {
			p.title = title;
			changed();
		}
	}
	async function removePage(id: string) {
		if (!app || app.pages.length < 2) return;
		const p = app.pages.find((x) => x.id === id)!;
		if (!(await confirmAction({ title: t('confirm.delete', { name: p.title }), action: t('Delete'), destructive: true }))) return;
		app.pages = app.pages.filter((x) => x.id !== id);
		pageId = app.pages[0].id;
		selected = sectionId = '';
		changed();
	}

	/** The picture that stands for the app. Phones only take a square one, so
	 *  another is made from a picture of the library that is not. */
	async function setIcon(address: string) {
		if (!app) return;
		app.icon = address || undefined;
		changed();
		try {
			const square = await squareIcon(address);
			if (square && app?.icon === address) {
				app.icon = square;
				changed();
			}
		} catch {
			/* not a picture this browser reads: it stays as it was chosen */
		}
	}

	/** The page beside this one in the menu, which shows each group apart. */
	function neighbour(id: string, by: 1 | -1): number {
		const pages = app?.pages ?? [];
		const i = pages.findIndex((p) => p.id === id);
		const group = pages[i]?.group ?? '';
		for (let j = i + by; j >= 0 && j < pages.length; j += by) if ((pages[j].group ?? '') === group) return j;
		return -1;
	}
	function movePage(id: string, by: 1 | -1) {
		const j = neighbour(id, by);
		if (!app || j < 0) return;
		const pages = [...app.pages];
		const [p] = pages.splice(pages.findIndex((x) => x.id === id), 1);
		pages.splice(j, 0, p);
		app.pages = pages;
		changed();
	}
	function openSettings(tab: 'general' | 'theme') {
		settingsTab = tab;
		settingsOpen = true;
	}
	/** More tabs than fit: the pages are chosen from a list instead. */
	const listed = $derived((app?.pages.length ?? 0) > 6);

	/** On a small screen: what is being edited is in a panel under the page. */
	const docked = $derived(!wide.current && editable && !!(block || section || pageOpen));
	$effect(() => {
		dock.above = docked ? `calc(${tall ? 70 : 42}dvh + 1rem)` : '';
		return () => (dock.above = '');
	});
	function openPageSettings() {
		selected = sectionId = '';
		pageOpen = tall = true;
	}
	function closePanel() {
		selected = sectionId = '';
		pageOpen = tall = false;
	}

	const frame = $derived(device === 'phone' ? 'max-w-[390px]' : device === 'tablet' ? 'max-w-[820px]' : 'max-w-none');
</script>

<svelte:head><title>{app?.name ?? t('App')} · capivaraflow</title></svelte:head>
<svelte:window onkeydown={keys} />

{#snippet iconButton(label: string, Icon: any, onclick: () => void, disabled = false)}
	<Tip text={label}>
		{#snippet trigger(tip)}<Button variant="ghost" size="icon-sm" class="max-md:size-10" {onclick} {disabled} aria-label={label} {...tip}><Icon /></Button>{/snippet}
	</Tip>
{/snippet}

{#snippet pageActions(Menu: typeof ContextMenu | typeof DropdownMenu, p: AppPage)}
	<Menu.Group>
		<Menu.Item onSelect={() => renamePage(p.id)}><Pencil />{t('Rename')}</Menu.Item>
		<Menu.Item disabled={neighbour(p.id, -1) < 0} onSelect={() => movePage(p.id, -1)}><ArrowUp />{t('Move up')}</Menu.Item>
		<Menu.Item disabled={neighbour(p.id, 1) < 0} onSelect={() => movePage(p.id, 1)}><ArrowDown />{t('Move down')}</Menu.Item>
		<Menu.Item variant="destructive" disabled={(app?.pages.length ?? 0) < 2} onSelect={() => removePage(p.id)}><Trash2 />{t('Delete')}</Menu.Item>
	</Menu.Group>
{/snippet}

{#snippet layers()}
	{#if current}
		<Layers page={current} bind:selected bind:section={sectionId} onmove={moveSection} onduplicate={duplicateSection} onremove={removeSection} />
	{/if}
{/snippet}

{#snippet inspector()}
	{#if focus === 'block' && block}
		{#key block.id}
			<Tabs.Root bind:value={panelTab}>
				<Tabs.List class="mb-4 w-full">
					<Tabs.Trigger value="content" class="flex-1">{t('Content')}</Tabs.Trigger>
					<Tabs.Trigger value="style" class="flex-1">{t('Style')}</Tabs.Trigger>
				</Tabs.List>
				<Tabs.Content value="content">
					<BlockSettings
						{block}
						first={order[0]?.id === block.id}
						last={order.at(-1)?.id === block.id}
						onchange={setProps}
						onmove={(by) => arrange((blocks, id) => shift(blocks, id, by))}
						onduplicate={duplicate}
						onremove={removeBlock}
					/>
				</Tabs.Content>
				<Tabs.Content value="style">
					<BlockSize {block} onresize={(size) => arrange((blocks, id) => resize(blocks, id, size))} onside={(side) => arrange((blocks, id) => toSide(blocks, id, side))} />
					<StylePanel style={block.style ?? {}} kind="block" onchange={setBlockStyle} />
				</Tabs.Content>
			</Tabs.Root>
		{/key}
	{:else if focus === 'section' && section && current}
		{@const at = current.sections.findIndex((s) => s.id === section.id)}
		{#key section.id}
			<div class="flex flex-col gap-4">
				<div class="flex items-center gap-2.5">
					<span class="grid size-8 place-items-center rounded-md bg-layer-apps/12 text-layer-apps"><Rows3 class="size-4" /></span>
					<div class="min-w-0">
						<h2 class="font-medium">{t('Section')}</h2>
						<p class="text-xs text-pretty text-muted-foreground">{t('apps.section.help')}</p>
					</div>
				</div>
				<Field.Field>
					<Field.FieldLabel for="sec-name">{t('Name')}</Field.FieldLabel>
					<Input id="sec-name" class="h-8 pointer-coarse:h-10" value={section.name ?? ''} placeholder={`${t('Section')} ${at + 1}`} onchange={(e) => patchSection({ name: e.currentTarget.value.trim() })} />
				</Field.Field>
				<div class="flex flex-wrap gap-1.5 [&>button]:pointer-coarse:h-10">
					<Button variant="outline" size="sm" disabled={at === 0} onclick={() => moveSection(section.id, -1)}><ChevronUp data-icon="inline-start" />{t('Move up')}</Button>
					<Button variant="outline" size="sm" disabled={at === current.sections.length - 1} onclick={() => moveSection(section.id, 1)}><ChevronDown data-icon="inline-start" />{t('Move down')}</Button>
					<Button variant="outline" size="sm" onclick={() => duplicateSection(section.id)}><Copy data-icon="inline-start" />{t('Duplicate')}</Button>
					<Button variant="ghost" size="sm" class="text-destructive" onclick={() => removeSection(section.id)}><Trash2 data-icon="inline-start" />{t('Delete')}</Button>
				</div>
				<StylePanel style={section.style ?? {}} kind="section" onchange={(style) => patchSection({ style })} />
			</div>
		{/key}
	{:else if current}
		{#key current.id}
			<div class="flex flex-col gap-4">
				<div>
					<h2 class="font-medium">{t('Page')}</h2>
					<p class="text-xs text-pretty text-muted-foreground">{t('apps.page.help')}</p>
				</div>
				<PageSettings page={current} onchange={patchPage} />
			</div>
		{/key}
	{/if}
{/snippet}

<div class="flex h-dvh flex-col bg-background">
	<header class="flex h-14 shrink-0 items-center gap-1.5 border-b px-2 max-md:gap-0.5 max-md:px-1 sm:px-3">
		<Tip text={t('Back to apps')}>
			{#snippet trigger(tip)}<a href="/apps" class={cn(buttonVariants({ variant: 'ghost', size: 'icon-sm' }), 'max-md:size-10')} aria-label={t('Back to apps')} {...tip}>
					<ArrowLeft />
				</a>{/snippet}
		</Tip>
		{#if app}
			<h1 class="min-w-0 truncate font-medium max-md:flex-1">{app.name}</h1>
			<Badge variant="secondary" class="hidden md:inline-flex">
				{#if app.access === 'public'}<Globe />{t('Anyone with the link')}{:else if app.access === 'restricted'}<Link2 />{t('Personal links')}{:else}<Lock />{t('Members only')}{/if}
			</Badge>
			{#if editable}
				<SaveControl unsaved={status === 'unsaved' || status === 'error'} saving={status === 'saving'} failed={status === 'error'} onsave={save} />
				<div class="flex items-center">
					{@render iconButton(t('Undo'), Undo2, () => travel(history.undo<App>()), !history.canUndo)}
					{#if wide.current}
						{@render iconButton(t('Redo'), Redo2, () => travel(history.redo<App>()), !history.canRedo)}
						{@render iconButton(t('Versions'), HistoryIcon, () => (versionsOpen = true))}
					{/if}
				</div>
			{/if}
			<ToggleGroup.Root type="single" variant="outline" size="sm" class="mx-auto hidden md:flex" value={device} onValueChange={(v) => v && (device = v as typeof device)}>
				{#each [['desktop', 'Computer', Monitor], ['tablet', 'Tablet', Tablet], ['phone', 'Phone', Smartphone]] as const as [value, label, Icon] (value)}
					<Tip text={t(label)}>
						{#snippet trigger(tip)}<ToggleGroup.Item {value} aria-label={t(label)} {...tip}><Icon /></ToggleGroup.Item>{/snippet}
					</Tip>
				{/each}
			</ToggleGroup.Root>
			<div class="flex shrink-0 items-center gap-1.5 max-md:gap-0.5">
				{#if editable}
					<DropdownMenu.Root>
						<DropdownMenu.Trigger class={cn(buttonVariants({ size: 'sm' }), 'max-md:size-10 max-md:p-0!')} aria-label={t('Add')}>
							<Plus data-icon="inline-start" /><span class="max-md:hidden">{t('Add')}</span>
						</DropdownMenu.Trigger>
						<DropdownMenu.Content align="end" class="max-h-[75dvh] w-72 overflow-y-auto">
							{#each BLOCK_GROUPS as g (g.id)}
								<DropdownMenu.Group>
									<DropdownMenu.Label class="text-xs text-muted-foreground">{t(g.label)}</DropdownMenu.Label>
									{#each BLOCKS.filter((k) => k.group === g.id) as k (k.type)}
										{@const Icon = k.icon}
										<DropdownMenu.Item onSelect={() => addBlock(k.type)} class="items-start">
											<Icon class="mt-0.5 text-layer-apps" />
											<span class="flex flex-col">
												<span>{t(k.label)}</span><span class="text-xs text-muted-foreground">{t(k.description)}</span>
											</span>
										</DropdownMenu.Item>
									{/each}
								</DropdownMenu.Group>
								<DropdownMenu.Separator />
							{/each}
							<DropdownMenu.Group>
								<DropdownMenu.Label class="text-xs text-muted-foreground">{t('Sections')}</DropdownMenu.Label>
								{#each TEMPLATES as tpl (tpl.id)}
									{@const Icon = tpl.icon}
									<DropdownMenu.Item onSelect={() => addSection(tpl)} class="items-start">
										<Icon class="mt-0.5 text-layer-apps" />
										<span class="flex flex-col">
											<span>{t(tpl.label)}</span><span class="text-xs text-muted-foreground">{t(tpl.description)}</span>
										</span>
									</DropdownMenu.Item>
								{/each}
							</DropdownMenu.Group>
						</DropdownMenu.Content>
					</DropdownMenu.Root>
				{/if}
				{#if editable && wide.current}
					{#if !roomy.current}{@render iconButton(t('Layers'), LayersIcon, () => (layersOpen = true))}{/if}
					{@render iconButton(t('Theme'), Palette, () => openSettings('theme'))}
					{@render iconButton(t('App settings'), Settings2, () => openSettings('general'))}
				{/if}
				{#if editable && !wide.current}
					<!-- A phone has room for what is used at every moment; the rest is here, by name. -->
					<DropdownMenu.Root>
						<DropdownMenu.Trigger class={cn(buttonVariants({ variant: 'ghost', size: 'icon' }), 'size-10')} aria-label={t('More')}><Ellipsis /></DropdownMenu.Trigger>
						<DropdownMenu.Content align="end" class="w-60 [&_[role=menuitem]]:min-h-10">
							<DropdownMenu.Group>
								<DropdownMenu.Item disabled={!history.canRedo} onSelect={() => travel(history.redo<App>())}><Redo2 />{t('Redo')}</DropdownMenu.Item>
								<DropdownMenu.Item onSelect={() => (versionsOpen = true)}><HistoryIcon />{t('Versions')}</DropdownMenu.Item>
							</DropdownMenu.Group>
							<DropdownMenu.Separator />
							<DropdownMenu.Group>
								<DropdownMenu.Item onSelect={() => (layersOpen = true)}><LayersIcon />{t('Layers')}</DropdownMenu.Item>
								<DropdownMenu.Item onSelect={() => openSettings('theme')}><Palette />{t('Theme')}</DropdownMenu.Item>
								<DropdownMenu.Item onSelect={() => openSettings('general')}><Settings2 />{t('App settings')}</DropdownMenu.Item>
							</DropdownMenu.Group>
							<DropdownMenu.Separator />
							<DropdownMenu.Group>
								<DropdownMenu.Item onSelect={() => window.open(`/apps/${app?.id}`, '_blank', 'noopener')}><ExternalLink />{t('Open app')}</DropdownMenu.Item>
							</DropdownMenu.Group>
						</DropdownMenu.Content>
					</DropdownMenu.Root>
				{:else}
					<a href="/apps/{app.id}" target="_blank" rel="noopener" class={buttonVariants({ variant: 'outline', size: 'sm' })}>
						<ExternalLink data-icon="inline-start" /><span class="hidden lg:inline">{t('Open app')}</span>
					</a>
				{/if}
			</div>
		{/if}
	</header>

	{#if !app}
		<div class="p-6"><Skeleton class="h-64 w-full" /></div>
	{:else}
		<div class="flex min-h-0 flex-1">
			{#if roomy.current && editable}
				<aside class="flex w-64 shrink-0 flex-col gap-2 overflow-y-auto border-r p-3" aria-label={t('Layers')}>
					<h2 class="px-2 text-xs font-medium text-muted-foreground">{t('Layers')}</h2>
					{@render layers()}
				</aside>
			{/if}
			<main class="flex min-w-0 flex-1 flex-col bg-canvas">
				<div class="flex shrink-0 items-center gap-2 border-b bg-background px-3 py-1.5 max-md:gap-0.5 max-md:px-2">
					<div class="min-w-0 overflow-x-auto overflow-y-hidden max-md:flex-1">
					{#if listed}
						<OptionSelect
							size="sm"
							class="w-64 max-md:h-10! max-md:w-full"
							value={current?.id}
							onValueChange={openPage}
							options={groupsOf(app.pages).flatMap((g) => g.pages.map((p) => ({ value: p.id, label: p.title, group: g.title })))}
							aria-label={t('Page')}
						/>
					{:else}
						<Tabs.Root value={current?.id} onValueChange={openPage}>
							<Tabs.List class="max-md:h-10!">
								{#each app.pages as p (p.id)}
									<ContextMenu.Root>
										<ContextMenu.Trigger>
											{#snippet child({ props })}<Tabs.Trigger {...props} value={p.id}>{p.title}</Tabs.Trigger>{/snippet}
										</ContextMenu.Trigger>
										<ContextMenu.Content class="w-48">{@render pageActions(ContextMenu, p)}</ContextMenu.Content>
									</ContextMenu.Root>
								{/each}
							</Tabs.List>
						</Tabs.Root>
					{/if}
					</div>
					{#if editable && current}
						<DropdownMenu.Root>
							<DropdownMenu.Trigger class={cn(buttonVariants({ variant: 'ghost', size: 'icon-sm' }), 'max-md:size-10')} aria-label={t('Page options')}>
								<Ellipsis />
							</DropdownMenu.Trigger>
							<DropdownMenu.Content class="w-48 max-md:[&_[role=menuitem]]:min-h-10">{@render pageActions(DropdownMenu, current)}</DropdownMenu.Content>
						</DropdownMenu.Root>
					{/if}
					{#if editable}
						<Button variant="ghost" size="sm" class="max-md:size-10 max-md:p-0!" onclick={addPage} aria-label={t('Page')}>
							<FilePlus2 data-icon="inline-start" /><span class="max-md:hidden">{t('Page')}</span>
						</Button>
						{#if !wide.current}
							{@render iconButton(t('Page settings'), SlidersHorizontal, openPageSettings)}
						{:else if selected || sectionId}
							<Button variant="ghost" size="sm" class="ml-auto" onclick={() => (selected = sectionId = '')}>{t('Page settings')}</Button>
						{/if}
					{/if}
				</div>
				<div class="min-h-0 flex-1 overflow-y-auto {device === 'desktop' ? '' : 'p-4'}">
					{#if current}
						<div
							class="app-root mx-auto min-h-full {frame} {themeClass(app.theme)} {device === 'desktop' ? '' : 'overflow-hidden rounded-[var(--radius-panel)] border shadow-sm'}"
							style={themeStyle(app.theme)}
						>
							<AppPageView
								slug={app.id}
								page={current}
								{editable}
								bind:selected
								bind:section={sectionId}
								{version}
								onchange={setSections}
								onadd={(id) => addBlock('heading', id)}
							/>
							{#if editable}
								<div class="flex justify-center px-4 py-6">
									<DropdownMenu.Root>
										<DropdownMenu.Trigger class={buttonVariants({ variant: 'outline', size: 'sm' })}>
											<Plus data-icon="inline-start" />{t('Add section')}
										</DropdownMenu.Trigger>
										<DropdownMenu.Content class="w-72">
											<DropdownMenu.Group>
												{#each TEMPLATES as tpl (tpl.id)}
													{@const Icon = tpl.icon}
													<DropdownMenu.Item
														onSelect={() => {
															sectionId = '';
															addSection(tpl);
														}}
														class="items-start"
													>
														<Icon class="mt-0.5 text-layer-apps" />
														<span class="flex flex-col">
															<span>{t(tpl.label)}</span><span class="text-xs text-muted-foreground">{t(tpl.description)}</span>
														</span>
													</DropdownMenu.Item>
												{/each}
											</DropdownMenu.Group>
										</DropdownMenu.Content>
									</DropdownMenu.Root>
								</div>
							{/if}
						</div>
					{/if}
				</div>
			</main>
			{#if wide.current && editable}
				<!-- The room at the end is for the assistant's round button. -->
				<aside class="w-72 shrink-0 overflow-y-auto border-l p-4 pb-24 lg:w-80" aria-label={panelName}>{@render inspector()}</aside>
			{/if}
		</div>
		{#if docked}
			<!-- Small screens: docked under the canvas, which stays visible and usable. -->
			<aside class="flex shrink-0 flex-col border-t bg-background {tall ? 'h-[70dvh]' : 'h-[42dvh]'}" aria-label={panelName}>
				<div class="flex shrink-0 items-center justify-end gap-1 border-b px-2 py-1">
					{@render iconButton(tall ? t('Smaller panel') : t('Larger panel'), tall ? ChevronDown : ChevronUp, () => (tall = !tall))}
					{@render iconButton(t('Close'), X, closePanel)}
				</div>
				<div class="min-h-0 flex-1 overflow-y-auto p-4">{@render inspector()}</div>
			</aside>
		{/if}
	{/if}
</div>

{#if !roomy.current && editable}
	<Sheet.Root bind:open={layersOpen}>
		<Sheet.Content side="left" class="overflow-y-auto">
			<Sheet.Header><Sheet.Title>{t('Layers')}</Sheet.Title></Sheet.Header>
			<div class="px-3 pb-6">{@render layers()}</div>
		</Sheet.Content>
	</Sheet.Root>
{/if}

{#if app && editable}
	<AppVersions
		bind:open={versionsOpen}
		appId={app.id}
		before={async () => {
			if (status === 'saving') await save();
		}}
		onback={(next) => show(next, `version ${next.updatedAt}`)}
	/>
{/if}

{#if app}
	<Dialog.Root bind:open={settingsOpen}>
		<Dialog.Content class="block max-h-[85dvh] gap-0 overflow-y-auto p-0 sm:max-w-lg max-sm:h-dvh max-sm:max-h-dvh max-sm:max-w-none max-sm:rounded-none">
			<Dialog.Header class="p-4 pr-12">
				<Dialog.Title>{t('App settings')}</Dialog.Title>
				<Dialog.Description>{t(autosave.on ? 'apps.settings.help' : 'apps.settings.help.manual')}</Dialog.Description>
			</Dialog.Header>
			<Tabs.Root bind:value={settingsTab} class="px-4 pb-6">
				<Tabs.List class="mb-4 w-full">
					<Tabs.Trigger value="general" class="flex-1">{t('General')}</Tabs.Trigger>
					<Tabs.Trigger value="theme" class="flex-1">{t('Theme')}</Tabs.Trigger>
				</Tabs.List>
				<Tabs.Content value="general">
					<Field.FieldGroup>
						<Field.Field>
							<Field.FieldLabel for="a-name">{t('Name')}</Field.FieldLabel>
							<Input id="a-name" bind:value={app.name} oninput={() => changed()} />
						</Field.Field>
						<Field.Field>
							<Field.FieldLabel for="a-slug">{t('app.shortName')}</Field.FieldLabel>
							<Input id="a-slug" class="font-mono" bind:value={app.slug} onchange={() => changed()} />
							<Field.FieldDescription>{t('app.shortName.help')}</Field.FieldDescription>
						</Field.Field>
						<Field.Field>
							<Field.FieldLabel>{t('Address')}</Field.FieldLabel>
							{#each [app.url, `${location.origin}/apps/${app.id}`] as at (at)}
								{#if at}<p class="rounded-md border bg-muted/40 px-2.5 py-1.5 font-mono text-xs break-all">{at}</p>{/if}
							{/each}
							<Field.FieldDescription>{t(app.url ? 'app.address.both' : 'app.address.help')}</Field.FieldDescription>
						</Field.Field>
						<Field.Field>
							<Field.FieldLabel for="a-desc">{t('Description')}</Field.FieldLabel>
							<Textarea id="a-desc" bind:value={app.description} oninput={() => changed()} />
						</Field.Field>
						<Field.Field>
							<Field.FieldLabel for="a-icon">{t('app.icon')}</Field.FieldLabel>
							<MediaPicker id="a-icon" value={app.icon ?? ''} onchange={setIcon} />
							<Field.FieldDescription>{t('app.icon.help')}</Field.FieldDescription>
						</Field.Field>
						<Field.Field>
							<Field.FieldLabel>{t('Who can open it')}</Field.FieldLabel>
							<ToggleGroup.Root
								type="single"
								variant="outline"
								orientation="vertical"
								value={app.access}
								onValueChange={(v) => {
									if (v && app) {
										app.access = v as App['access'];
										changed();
									}
								}}
								class="w-full"
							>
								<ToggleGroup.Item value="internal" class="w-full justify-start">
									<Lock />{t('Members only')}
								</ToggleGroup.Item>
								<ToggleGroup.Item value="restricted" class="w-full justify-start">
									<Link2 />{t('Personal links')}
								</ToggleGroup.Item>
								<ToggleGroup.Item value="public" class="w-full justify-start">
									<Globe />{t('Anyone with the link')}
								</ToggleGroup.Item>
							</ToggleGroup.Root>
							<Field.FieldDescription>
								{t('app.access.' + app.access)}
							</Field.FieldDescription>
						</Field.Field>
						{#if app.access === 'restricted'}
							<Field.Field>
								<Field.FieldLabel>{t('Personal links')}</Field.FieldLabel>
								<AppLinks appId={app.id} />
							</Field.Field>
						{/if}
					</Field.FieldGroup>
				</Tabs.Content>
				<Tabs.Content value="theme">
					<ThemePanel
						theme={app.theme ?? {}}
						onchange={(th) => {
							app!.theme = th;
							changed();
						}}
					/>
				</Tabs.Content>
			</Tabs.Root>
		</Dialog.Content>
	</Dialog.Root>
{/if}
