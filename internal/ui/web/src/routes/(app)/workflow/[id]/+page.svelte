<script lang="ts">
	import { providersLink } from '#lib/settings-links.js';
	import Tip from '#lib/components/Tip.svelte';
	import { page } from '$app/state';
	import { onMount, onDestroy } from 'svelte';
	import { SvelteFlowProvider } from '@xyflow/svelte';
	import {
		Play,
		Plus,
		Square,
		Upload,
		Sparkles,
		ArrowUp,
		Maximize,
		ChevronRight,
		LayoutPanelTop,
		StickyNote,
		Undo2,
		Redo2,
		Workflow as WorkflowIcon,
		ListOrdered,
		CircleAlert,
		X,
		ListChecks,
		Settings2,
		Boxes,
		Ellipsis,
		Check
	} from '@lucide/svelte';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as Resizable from '#lib/components/ui/resizable/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import Logo from '../../../Logo.svelte';
	import { can, session, wsPath } from '#lib/session.svelte.js';
	import { api } from '#lib/api.js';
	import type { ProjectView } from '#lib/types.js';
	import { folderPath } from '#lib/workspace/folders.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Editor } from '#lib/editor/editor.svelte.js';
	import { setEditorUI } from '#lib/editor/context.js';
	import Canvas from '#lib/editor/Canvas.svelte';
	import AgentPanel from '#lib/editor/AgentPanel.svelte';
	import NodePalette from '#lib/editor/NodePalette.svelte';
	import NodeInspector from '#lib/editor/NodeInspector.svelte';
	import StepList from '#lib/editor/StepList.svelte';
	import ExecutionsMenu from '#lib/editor/ExecutionsMenu.svelte';
	import ResourcesSheet from '#lib/editor/ResourcesSheet.svelte';
	import PlanPanel from '#lib/editor/PlanPanel.svelte';
	import WorkflowSettings from '#lib/editor/WorkflowSettings.svelte';
	import SaveControl from '#lib/components/SaveControl.svelte';
	import { guardUnsaved } from '#lib/autosave.svelte.js';
	import { reveal, show } from '#lib/motion.js';
	import { IsMobile } from '#lib/hooks/is-mobile.svelte.js';

	// Phones get one pane at a time, switched from a bottom bar: the steps as a
	// readable list (the default), the canvas, or the assistant; a step's
	// settings open over the whole screen.
	const mobile = new IsMobile();
	type MobileView = 'steps' | 'canvas' | 'assistant';
	let mobileView = $state<MobileView>('steps');
	function showMobile(v: MobileView) {
		mobileView = v;
		if (v === 'canvas') setTimeout(() => canvas?.center(), 60);
	}

	const ed = new Editor(page.params.id!);
	const editable = can('edit');
	let ready = $state(false);
	let failed = $state('');
	let paletteOpen = $state(false);
	let settingsOpen = $state(false);
	let resourcesOpen = $state(false);
	let paletteCtx: {
		connectFrom?: { source: string; port: string };
		position?: { x: number; y: number };
	} = {};
	let heroText = $state('');
	let canvas: Canvas | undefined = $state();
	let panel: AgentPanel | undefined = $state();
	let inspector: NodeInspector | undefined = $state();
	// The assistant's pane can be folded away to give the canvas the whole width.
	let assistantPane: ReturnType<typeof Resizable.Pane> | undefined = $state();
	let assistantHidden = $state(false);
	// Opened or closed by a button, the assistant glides; while it does, the
	// panes ease their width (dragging the divider stays direct).
	let gliding = $state(false);
	let glideTimer: ReturnType<typeof setTimeout> | undefined;
	// The panel keeps its full width for the whole move (the pane clips it),
	// so its text is laid out once and only uncovered, never re-wrapped.
	let assistantBox: HTMLElement | undefined = $state();
	let assistantWidth = $state(0);
	function glideAssistant(open: boolean) {
		const pane = assistantBox?.parentElement;
		const now = pane?.getBoundingClientRect().width ?? 0;
		if (!open && now > 0) assistantWidth = now;
		// opened for the first time here: the width the group gives it by default
		if (open && !assistantWidth) assistantWidth = (pane?.parentElement?.getBoundingClientRect().width ?? 0) * 0.28;
		gliding = true;
		clearTimeout(glideTimer);
		glideTimer = setTimeout(() => (gliding = false), 520);
		if (open) assistantPane?.expand();
		else assistantPane?.collapse();
	}
	// Where the workflow lives, for the breadcrumb.
	let where = $state<{
		project: { id: string; name: string };
		folders: { id: string; name: string }[];
	} | null>(null);

	setEditorUI({
		ed,
		openPalette: (opts = {}) => {
			paletteCtx = opts;
			paletteOpen = true;
		}
	});

	onMount(async () => {
		try {
			await ed.load();
			ready = true;
			if (ed.wf?.projectId) {
				api
					.get<ProjectView>(wsPath(`/projects/${ed.wf.projectId}`))
					.then(
						(v) =>
							(where = {
								project: v.project,
								folders: folderPath(v.folders, ed.wf?.folderId ?? '')
							})
					)
					.catch(() => {});
			}
			const ex = page.url.searchParams.get('execution');
			if (ex) ed.showExecution(ex);
			const key = 'capivaraflow.prompt.' + ed.id;
			const initial = sessionStorage.getItem(key);
			if (initial) {
				sessionStorage.removeItem(key);
				if (session.providers.length) ed.send(initial);
				else heroText = initial;
			}
		} catch (e: any) {
			failed = e?.message ?? 'error';
		}
	});
	// A reload does not destroy components; keep the undo history anyway.
	const keep = () => ed.saveHistory();
	window.addEventListener('pagehide', keep);
	const unguard = guardUnsaved(
		() => ed.unsaved,
		() => ed.save()
	);
	const warn = (e: BeforeUnloadEvent) => ed.unsaved && e.preventDefault();
	window.addEventListener('beforeunload', warn);
	onDestroy(() => {
		unguard();
		window.removeEventListener('beforeunload', warn);
		window.removeEventListener('pagehide', keep);
		ed.destroy();
	});

	function pick(type: string, preset?: { params?: Record<string, unknown>; name?: string }) {
		ed.addNode(type, paletteCtx.position, paletteCtx.connectFrom, preset);
	}

	const empty = $derived(ready && ed.graph.nodes.length === 0);
	const published = $derived(!!ed.wf?.publishedVersionId);
	// A workflow started by a schedule or a web call only runs on its own once
	// published and active; say so, since otherwise nothing seems to happen.
	const autoTrigger = $derived(
		ed.graph.nodes.some((n) => ['trigger.schedule', 'trigger.webhook', 'trigger.git'].includes(n.type))
	);
	// The notice can be closed; it stays closed for this workflow and state
	// (a draft, or published but off) on this browser.
	const idleKey = $derived(`capivaraflow.idle.${ed.wf?.id}.${published ? 'off' : 'draft'}`);
	let idleClosed = $state<Record<string, boolean>>({});
	function closeIdle() {
		idleClosed = { ...idleClosed, [idleKey]: true };
		try {
			localStorage.setItem(idleKey, '1');
		} catch {
			/* private mode: closed for this visit only */
		}
	}
	const idleHidden = $derived(
		idleClosed[idleKey] || (typeof localStorage !== 'undefined' && localStorage.getItem(idleKey) === '1')
	);
	const idle = $derived(ready && autoTrigger && (!published || !ed.wf?.active) && !idleHidden);

	function heroSubmit() {
		const v = heroText.trim();
		if (!v) return;
		heroText = '';
		ed.send(v);
	}

	function onKey(e: KeyboardEvent) {
		const tag = (e.target as HTMLElement)?.tagName;
		if (
			tag === 'INPUT' ||
			tag === 'TEXTAREA' ||
			tag === 'SELECT' ||
			(e.target as HTMLElement)?.isContentEditable
		)
			return;
		if (paletteOpen || document.querySelector('[role=dialog]')) return;
		const mod = e.ctrlKey || e.metaKey;
		if (mod && editable && e.key.toLowerCase() === 'z') {
			e.preventDefault();
			if (e.shiftKey) ed.redo();
			else ed.undo();
			return;
		}
		if (mod && editable && e.key.toLowerCase() === 'y') {
			e.preventDefault();
			ed.redo();
			return;
		}
		if (e.key === 'Escape' && ed.openNode) {
			ed.openNode = null;
		} else if (e.key === 'Tab' && editable && !paletteOpen) {
			e.preventDefault();
			paletteCtx = {};
			paletteOpen = true;
		} else if (e.key === 'Enter' && ed.selected) {
			ed.openNode = ed.selected;
		} else if ((e.ctrlKey || e.metaKey) && e.key === 'Enter' && editable) {
			e.preventDefault();
			ed.run();
		}
	}
</script>

<svelte:head><title>{ed.wf?.name ?? t('Workflow')} · capivaraflow</title></svelte:head>
<svelte:window onkeydown={onKey} />

{#snippet stage()}
	<SvelteFlowProvider>
		<Canvas bind:this={canvas} />
	</SvelteFlowProvider>

	{#snippet showAssistant()}
		{#if assistantHidden && !mobile.current}
			<span in:show={{ delay: 240 }} class="inline-flex">
			<Tip text={t('Show assistant')}>
				{#snippet trigger(tip)}<Button
						{...tip}
						variant="outline"
						size="sm"
						class="bg-card"
						onclick={() => glideAssistant(true)}
						aria-label={t('Show assistant')}
					>
						<Sparkles data-icon="inline-start" class="text-agent" />{t('Assistant')}{#if ed.busy}<span
								class="agent-breathe size-2 rounded-full bg-agent"
							></span>{/if}
					</Button>{/snippet}
			</Tip>
			</span>
		{/if}
	{/snippet}
	<!-- the assistant at work: the flow stays in view, only editing waits. It sits
	     in the row of canvas buttons, after them, so it never covers one. -->
	{#snippet working()}
		{#if ed.busy}
			<div
				class="pointer-events-none flex items-center gap-2 rounded-full border bg-card px-3 py-1.5 text-[12.5px] text-agent-foreground shadow-sm"
				role="status"
				transition:show
			>
				<span class="agent-breathe size-2 shrink-0 rounded-full bg-agent"></span>{editable && !empty
					? t('assistant.working.locked')
					: t('Working') + '…'}
			</div>
		{/if}
	{/snippet}
	{#if empty}
		<div class="absolute top-3 right-3 left-3 z-10 flex flex-wrap items-center gap-1.5 pointer-events-none [&>*]:pointer-events-auto">{@render showAssistant()}{@render working()}</div>
	{:else}
		<div class="absolute top-3 right-3 left-3 z-10 flex flex-wrap items-center gap-1.5 pointer-events-none [&>*]:pointer-events-auto">
			{@render showAssistant()}
			<Tip text={t('Fit view')}>
				{#snippet trigger(tip)}<Button
						variant="outline"
						size="icon-sm"
						class="bg-card"
						onclick={() => canvas?.center()}
						aria-label={t('Fit view')}
						{...tip}
					>
						<Maximize />
					</Button>{/snippet}
			</Tip>
			{#if editable}
				<Tip text={t('Arrange steps from left to right')}>
					{#snippet trigger(tip)}<Button
							variant="outline"
							size="sm"
							class="bg-card"
							onclick={() => canvas?.arrange()}
							{...tip}
						>
							<LayoutPanelTop data-icon="inline-start" />{t('Arrange')}
						</Button>{/snippet}
				</Tip>
				<Tip text={t('note.add.hint')}>
					{#snippet trigger(tip)}<Button
							variant="outline"
							size="sm"
							class="bg-card"
							onclick={() => canvas?.addNote()}
							{...tip}
						>
							<StickyNote data-icon="inline-start" />{t('Note')}
						</Button>{/snippet}
				</Tip>
			{/if}
			{@render working()}
		</div>
	{/if}

	<!-- empty canvas: the prompt is the starting point -->

	{#if empty && editable && !ed.busy}
		<div class="pointer-events-none absolute inset-0 z-10 grid place-items-center p-6">
			<div class="pointer-events-auto w-full max-w-xl">
					<h2
						class="text-center text-[28px] leading-tight font-semibold tracking-tight text-balance"
					>
						{t('hero.title')}
					</h2>
					<p
						class="mx-auto mt-2 max-w-md text-center text-[14px] text-balance text-muted-foreground"
					>
						{t('hero.body')}
					</p>
					<div
						class="mt-6 rounded-[calc(var(--radius)+8px)] border bg-card p-2 shadow-[var(--node-shadow)] transition-colors focus-within:border-agent/60 focus-within:ring-4 focus-within:ring-agent/10"
					>
						<div class="flex items-start gap-3 px-3 pt-2.5">
							<Sparkles class="mt-0.5 size-[18px] shrink-0 text-agent" />
							<textarea
								bind:value={heroText}
								disabled={!session.providers.length}
								rows="3"
								class="w-full resize-none border-0 bg-transparent p-0 text-[15px] leading-relaxed placeholder:text-muted-foreground focus:ring-0"
								placeholder={t(session.providers.length ? 'hero.placeholder' : 'agent.setup.placeholder')}
								aria-label={t('hero.title')}
								onkeydown={(e) => {
									if (e.key === 'Enter' && !e.shiftKey) {
										e.preventDefault();
										heroSubmit();
									}
								}}></textarea>
						</div>
						<div class="flex justify-end px-1">
							<Button
								size="icon-sm"
								class="rounded-full"
								disabled={!heroText.trim() || !session.providers.length}
								onclick={heroSubmit}
								aria-label={t('Send')}
							>
								<ArrowUp />
							</Button>
						</div>
					</div>
					{#if !session.providers.length}
						<p class="mt-3 text-center text-[13px] text-muted-foreground">
							{t('provider.missing.body')}
							<a class="font-medium text-foreground underline underline-offset-2" href={providersLink}>
								{t('Connect an AI provider')}
							</a>
						</p>
					{/if}
					<div class="mt-5 text-center">
						<Button
							variant="link"
							size="sm"
							class="text-muted-foreground"
							onclick={() => ((paletteCtx = { position: { x: 0, y: 0 } }), (paletteOpen = true))}
						>
							{t('hero.manual')}
						</Button>
					</div>
			</div>
		</div>
	{/if}
{/snippet}

{#if failed}
	<div class="grid h-dvh place-items-center text-sm text-muted-foreground">{failed}</div>
{:else if !ready}
	<div class="grid h-dvh place-items-center"><Spinner class="text-muted-foreground" /></div>
{:else}
	<div class="flex h-dvh flex-col">
		<header class="flex h-14 shrink-0 items-center gap-2 border-b bg-card px-3">
			<a
				href="/"
				class="flex items-center gap-2 rounded-md px-1 py-1 hover:bg-accent"
				aria-label={t('Workflows')}
			>
				<Logo class="size-7" />
			</a>
			<ChevronRight class="hidden size-4 text-muted-foreground/60 sm:block" />
			{#if where}
				<nav
					class="hidden shrink-0 items-center gap-1 text-sm text-muted-foreground xl:flex"
					aria-label={t('Location')}
				>
					<a
						href="/project/{where.project.id}"
						class="max-w-40 truncate rounded-md px-1.5 py-1 hover:bg-accent hover:text-foreground"
					>
						{where.project.name}
					</a>
					{#each where.folders as f (f.id)}
						<ChevronRight class="size-3.5 shrink-0 text-muted-foreground/60" />
						<a
							href="/project/{where.project.id}?folder={f.id}"
							class="max-w-32 truncate rounded-md px-1.5 py-1 hover:bg-accent hover:text-foreground"
						>
							{f.name}
						</a>
					{/each}
					<ChevronRight class="size-4 shrink-0 text-muted-foreground/60" />
				</nav>
			{/if}
			<input
				class="min-w-16 flex-1 truncate rounded-md border-0 bg-transparent px-1.5 py-1 text-[15px] font-semibold hover:bg-accent focus:bg-accent focus:ring-0"
				value={ed.wf?.name}
				disabled={!editable}
				onchange={(e) => ed.rename(e.currentTarget.value)}
				aria-label={t('Rename')}
			/>
			<!-- What is done here, in words, most used first. What does not fit
			     the width keeps its place in the "More" menu, never off the edge. -->
			<div class="flex shrink-0 items-center gap-1.5">
				{#if editable}
					<SaveControl class="hidden sm:flex" unsaved={ed.unsaved} saving={ed.saving} onsave={() => ed.save()} />
					<div class="hidden items-center xl:flex">
						<Tip text={`${t('Undo')} (Ctrl+Z)`}>
							{#snippet trigger(tip)}<Button variant="ghost" size="icon-sm" disabled={!ed.canUndo} onclick={() => ed.undo()} aria-label={t('Undo')} {...tip}>
									<Undo2 />
								</Button>{/snippet}
						</Tip>
						<Tip text={`${t('Redo')} (Ctrl+Shift+Z)`}>
							{#snippet trigger(tip)}<Button variant="ghost" size="icon-sm" disabled={!ed.canRedo} onclick={() => ed.redo()} aria-label={t('Redo')} {...tip}>
									<Redo2 />
								</Button>{/snippet}
						</Tip>
					</div>
					<Tip text={`${t('Add step')} (Tab)`}>
						{#snippet trigger(tip)}<Button
								variant="outline"
								size="sm"
								class="hidden sm:inline-flex"
								onclick={() => ((paletteCtx = {}), (paletteOpen = true))}
								aria-label={t('Add step')}
								{...tip}
							>
								<Plus data-icon="inline-start" /><span class="hidden md:inline">{t('step.short')}</span>
							</Button>{/snippet}
					</Tip>
					<!-- running it: test now, then publish and switch on -->
					{#if ed.running}
						<Button variant="secondary" size="sm" onclick={() => ed.stopExecution()} aria-label={t('Stop')}>
							<Square data-icon="inline-start" class="fill-current" /><span class="hidden sm:inline">{t('Stop')}</span>
						</Button>
					{:else}
						<Tip text={`${t('test.hint')} (Ctrl+Enter)`}>
							{#snippet trigger(tip)}<Button variant="outline" size="sm" onclick={() => ed.run()} disabled={empty} {...tip} aria-label={t('Test run')}>
									<Play data-icon="inline-start" /><span class="hidden sm:inline">{t('Test run')}</span>
								</Button>{/snippet}
						</Tip>
					{/if}
					{#if published}
						<Tip text={ed.wf?.active ? t('active.on.hint') : t('active.off.hint')}>
							{#snippet trigger(tip)}<label class="flex h-8 cursor-pointer items-center gap-2 rounded-md border px-2 text-[13px] whitespace-nowrap" {...tip}>
									<Switch checked={!!ed.wf?.active} onCheckedChange={(v) => ed.setActive(v)} aria-label={t('Active')} />
									<span class="hidden sm:inline">{ed.wf?.active ? t('Active') : t('Inactive')}</span>
								</label>{/snippet}
						</Tip>
					{/if}
					<Tip text={!published ? t('publish.first.hint') : ed.dirty ? t('publish.again.hint') : t('publish.same.hint')}>
						{#snippet trigger(tip)}<span {...tip} class="inline-flex">
								<Button
									size="sm"
									variant={ed.dirty ? 'default' : 'ghost'}
									class={ed.dirty ? '' : 'text-muted-foreground disabled:opacity-100'}
									onclick={() => ed.publish()}
									disabled={empty || !ed.dirty}
									aria-label={ed.dirty ? (published ? t('Publish changes') : t('Publish')) : t('Published')}
								>
									{#if ed.dirty}<Upload data-icon="inline-start" />{:else}<Check data-icon="inline-start" />{/if}
									<span class="hidden sm:inline">
										{#if !ed.dirty}{t('Published')}{:else if published}<span class="lg:hidden">{t('Publish')}</span><span class="max-lg:hidden">{t('Publish changes')}</span>{:else}{t('Publish')}{/if}
									</span>
								</Button>
							</span>{/snippet}
					</Tip>
				{/if}
				<Tip text={t('Resources')}>
					{#snippet trigger(tip)}
						<Button {...tip} variant="ghost" size="icon-sm" class="max-sm:hidden" aria-label={t('Resources')} onclick={() => (resourcesOpen = true)}>
							<Boxes />
						</Button>
					{/snippet}
				</Tip>
				<ExecutionsMenu />
				<DropdownMenu.Root>
					<Tip text={t('More')}>
						{#snippet trigger(tip)}
							<!-- the tooltip sits on a wrapper: on the button its handlers would replace the menu's -->
							<span {...tip} class="inline-flex">
								<DropdownMenu.Trigger>
									{#snippet child({ props })}
										<Button {...props} variant="ghost" size="icon-sm" aria-label={t('More')}><Ellipsis /></Button>
									{/snippet}
								</DropdownMenu.Trigger>
							</span>
						{/snippet}
					</Tip>
					<DropdownMenu.Content align="end" class="w-72">
						{#if editable}
							<DropdownMenu.Group class="xl:hidden">
								<DropdownMenu.Item disabled={!ed.canUndo} onclick={() => ed.undo()}>
									<Undo2 />{t('Undo')}<DropdownMenu.Shortcut>Ctrl+Z</DropdownMenu.Shortcut>
								</DropdownMenu.Item>
								<DropdownMenu.Item disabled={!ed.canRedo} onclick={() => ed.redo()}>
									<Redo2 />{t('Redo')}<DropdownMenu.Shortcut>Ctrl+Shift+Z</DropdownMenu.Shortcut>
								</DropdownMenu.Item>
							</DropdownMenu.Group>
							<DropdownMenu.Separator class="xl:hidden" />
							<DropdownMenu.Group>
								<DropdownMenu.Item class="sm:hidden" onclick={() => ((paletteCtx = {}), (paletteOpen = true))}>
									<Plus />{t('Add step')}
								</DropdownMenu.Item>
								<DropdownMenu.Item disabled={empty || ed.running} onclick={() => ed.run(undefined, true)}>
									<ListChecks />
									<span>
										<span class="block">{t('Check run')}</span>
										<span class="block text-xs text-muted-foreground">{t('check.menu.hint')}</span>
									</span>
								</DropdownMenu.Item>
							</DropdownMenu.Group>
							<DropdownMenu.Separator />
						{/if}
						<DropdownMenu.Group>
							<DropdownMenu.Item class="sm:hidden" onclick={() => (resourcesOpen = true)}><Boxes />{t('Resources')}</DropdownMenu.Item>
							<DropdownMenu.Item onclick={() => (settingsOpen = true)}><Settings2 />{t('wf.settings')}</DropdownMenu.Item>
						</DropdownMenu.Group>
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			</div>
		</header>
		{#if idle}
			<div
				transition:reveal
				class="flex shrink-0 items-center gap-2 border-b bg-[color-mix(in_oklch,var(--warning)_12%,var(--background))] px-3 py-1.5 text-[13px]"
				role="status"
			>
				<CircleAlert class="size-4 shrink-0 text-warning" />
				<span class="min-w-0 flex-1">{published ? t('idle.inactive') : t('idle.draft')}</span>
				{#if editable && !empty}
					<Button size="sm" variant="outline" class="shrink-0 bg-background" onclick={() => (published ? ed.setActive(true) : ed.publish())}>
						{published ? t('Switch on') : t('Publish')}
					</Button>
				{/if}
				<Button variant="ghost" size="icon-sm" class="shrink-0" aria-label={t('Close')} onclick={closeIdle}>
					<X />
				</Button>

			</div>
		{/if}
		<PlanPanel />

		{#if mobile.current}
			<div class="relative min-h-0 flex-1">
				<!-- An empty workflow has no steps to list: the Steps view shows the
				     stage's starter (describe it, or add a step by hand) instead. -->
				<div class="absolute inset-0" class:invisible={mobileView !== 'canvas' && !(empty && mobileView === 'steps')}>
					{@render stage()}
				</div>
				{#if mobileView === 'steps' && !empty}
					<div class="absolute inset-0"><StepList {editable} /></div>
				{/if}
				<div class="absolute inset-0 bg-background" class:hidden={mobileView !== 'assistant'}>
					<AgentPanel bind:this={panel} />
				</div>
				{#if ed.openNode}
					<div class="absolute inset-0 z-30 bg-background"><NodeInspector /></div>
				{/if}
			</div>
			<nav
				class="grid shrink-0 grid-cols-3 border-t bg-card pb-[env(safe-area-inset-bottom)]"
				aria-label={t('View')}
			>
				<button
					class="flex items-center justify-center gap-2 py-3 text-sm text-muted-foreground aria-[current=true]:font-medium aria-[current=true]:text-agent-foreground"
					aria-current={mobileView === 'assistant'}
					onclick={() => showMobile('assistant')}
				>
					<Sparkles class="size-4" />{t('Assistant')}{#if ed.busy}<span
							class="agent-breathe size-2 rounded-full bg-agent"
						></span>{/if}
				</button>
				<button
					class="flex items-center justify-center gap-2 py-3 text-sm text-muted-foreground aria-[current=true]:font-medium aria-[current=true]:text-foreground"
					aria-current={mobileView === 'steps'}
					onclick={() => showMobile('steps')}
				>
					<ListOrdered class="size-4" />{t('Steps')}
				</button>
				<button
					class="flex items-center justify-center gap-2 py-3 text-sm text-muted-foreground aria-[current=true]:font-medium aria-[current=true]:text-foreground"
					aria-current={mobileView === 'canvas'}
					onclick={() => showMobile('canvas')}
				>
					<WorkflowIcon class="size-4" />{t('Canvas')}
				</button>
			</nav>
		{:else}
			<Resizable.PaneGroup
				direction="horizontal"
				class={gliding ? 'pane-glide min-h-0 flex-1' : 'min-h-0 flex-1'}
				autoSaveId="capivaraflow.editor.v2"
			>
				<Resizable.Pane
					order={1}
					defaultSize={28}
					minSize={20}
					maxSize={45}
					collapsible
					collapsedSize={0}
					bind:this={assistantPane}
					onCollapse={() => (assistantHidden = true)}
					onExpand={() => (assistantHidden = false)}
				>
					<div
						bind:this={assistantBox}
						class="h-full transition-opacity duration-[380ms] motion-reduce:transition-none {assistantHidden ? 'opacity-0' : 'opacity-100'}"
						style:width={gliding && assistantWidth ? `${assistantWidth}px` : undefined}
					>
						<AgentPanel bind:this={panel} onhide={() => glideAssistant(false)} />
					</div>
				</Resizable.Pane>
				<Resizable.Handle class={assistantHidden ? 'hidden' : ''} />
				<Resizable.Pane order={2} defaultSize={72} minSize={30} class="relative">
					{@render stage()}
				</Resizable.Pane>
			</Resizable.PaneGroup>
			<Dialog.Root
				open={!!ed.openNode}
				onOpenChange={(o) => {
					if (!o) inspector?.close();
				}}
			>
				<Dialog.Content
					showCloseButton={false}
					class="flex h-[min(86dvh,860px)] w-[min(1240px,calc(100vw-3rem))] max-w-none flex-col gap-0 overflow-hidden p-0 sm:max-w-none"
					aria-describedby={undefined}
				>
					<Dialog.Title class="sr-only">{t('Edit')}</Dialog.Title>
					<NodeInspector bind:this={inspector} wide />
				</Dialog.Content>
			</Dialog.Root>
		{/if}
	</div>

	<NodePalette bind:open={paletteOpen} onpick={pick} />
	{#if ed.wf}<WorkflowSettings bind:open={settingsOpen} wf={ed.wf} readonly={!editable} />{/if}
	{#if ed.wf}<ResourcesSheet bind:open={resourcesOpen} workflowId={ed.wf.id} />{/if}
{/if}
