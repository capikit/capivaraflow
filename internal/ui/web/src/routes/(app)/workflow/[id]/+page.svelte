<script lang="ts">
	import { page } from '$app/state';
	import { onMount, onDestroy } from 'svelte';
	import { SvelteFlowProvider } from '@xyflow/svelte';
	import { Play, Plus, Square, Upload, Sparkles, ArrowUp, Maximize, ChevronRight, LayoutPanelTop, Undo2, Redo2 } from '@lucide/svelte';
	import * as Resizable from '#lib/components/ui/resizable/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Separator } from '#lib/components/ui/separator/index.js';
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
	import ExecutionsMenu from '#lib/editor/ExecutionsMenu.svelte';

	const ed = new Editor(page.params.id!);
	const editable = can('edit');
	let ready = $state(false);
	let failed = $state('');
	let paletteOpen = $state(false);
	let paletteCtx: { connectFrom?: { source: string; port: string }; position?: { x: number; y: number } } = {};
	let heroText = $state('');
	let canvas: Canvas | undefined = $state();
	let panel: AgentPanel | undefined = $state();
	// Where the workflow lives, for the breadcrumb.
	let where = $state<{ project: { id: string; name: string }; folders: { id: string; name: string }[] } | null>(null);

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
				api.get<ProjectView>(wsPath(`/projects/${ed.wf.projectId}`))
					.then((v) => (where = { project: v.project, folders: folderPath(v.folders, ed.wf?.folderId ?? '') }))
					.catch(() => {});
			}
			const ex = page.url.searchParams.get('execution');
			if (ex) ed.showExecution(ex);
			const key = 'llmflow.prompt.' + ed.id;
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
	onDestroy(() => ed.destroy());

	function pick(type: string) {
		ed.addNode(type, paletteCtx.position, paletteCtx.connectFrom);
	}

	const empty = $derived(ready && ed.graph.nodes.length === 0);
	const published = $derived(!!ed.wf?.publishedVersionId);

	function heroSubmit() {
		const v = heroText.trim();
		if (!v) return;
		heroText = '';
		ed.send(v);
	}

	function onKey(e: KeyboardEvent) {
		const tag = (e.target as HTMLElement)?.tagName;
		if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || (e.target as HTMLElement)?.isContentEditable) return;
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

<svelte:head><title>{ed.wf?.name ?? t('Workflow')} · llmflow</title></svelte:head>
<svelte:window onkeydown={onKey} />

{#if failed}
	<div class="grid h-dvh place-items-center text-sm text-muted-foreground">{failed}</div>
{:else if !ready}
	<div class="grid h-dvh place-items-center"><Spinner class="text-muted-foreground" /></div>
{:else}
	<div class="flex h-dvh flex-col">
		<header class="flex h-14 shrink-0 items-center gap-2 border-b bg-card px-3">
			<a href="/" class="flex items-center gap-2 rounded-md px-1 py-1 hover:bg-accent" aria-label={t('Workflows')}>
				<Logo class="size-7" />
			</a>
			<ChevronRight class="size-4 text-muted-foreground/60" />
			{#if where}
				<nav class="hidden shrink-0 items-center gap-1 text-sm text-muted-foreground xl:flex" aria-label={t('Location')}>
					<a href="/project/{where.project.id}" class="max-w-40 truncate rounded-md px-1.5 py-1 hover:bg-accent hover:text-foreground">{where.project.name}</a>
					{#each where.folders as f (f.id)}
						<ChevronRight class="size-3.5 shrink-0 text-muted-foreground/60" />
						<a href="/project/{where.project.id}?folder={f.id}" class="max-w-32 truncate rounded-md px-1.5 py-1 hover:bg-accent hover:text-foreground">{f.name}</a>
					{/each}
					<ChevronRight class="size-4 shrink-0 text-muted-foreground/60" />
				</nav>
			{/if}
			<input
				class="w-[min(36vw,340px)] truncate rounded-md border-0 bg-transparent px-1.5 py-1 text-[15px] font-semibold hover:bg-accent focus:bg-accent focus:ring-0"
				value={ed.wf?.name}
				disabled={!editable}
				onchange={(e) => ed.rename(e.currentTarget.value)}
				aria-label={t('Rename')}
			/>
			<Badge variant={published ? 'secondary' : 'outline'} class="hidden sm:inline-flex">
				{#if published}<span class="size-1.5 rounded-full bg-success"></span>{/if}
				{published ? t('Published') : t('Draft')}
			</Badge>
			<div class="flex-1"></div>
			<ExecutionsMenu />
			{#if editable}
				<div class="flex items-center">
					<Button variant="ghost" size="icon-sm" disabled={!ed.canUndo} onclick={() => ed.undo()} aria-label={t('Undo')} title="{t('Undo')} (Ctrl+Z)"><Undo2 /></Button>
					<Button variant="ghost" size="icon-sm" disabled={!ed.canRedo} onclick={() => ed.redo()} aria-label={t('Redo')} title="{t('Redo')} (Ctrl+Shift+Z)"><Redo2 /></Button>
				</div>
				<Button variant="ghost" size="sm" onclick={() => ((paletteCtx = {}), (paletteOpen = true))}><Plus data-icon="inline-start" />{t('Add step')}</Button>
				<Separator orientation="vertical" class="mx-1 h-6" />
				{#if ed.running}
					<Button variant="secondary" size="sm" onclick={() => ed.stopExecution()}><Square data-icon="inline-start" class="fill-current" />{t('Stop')}</Button>
				{:else}
					<Button variant="outline" size="sm" onclick={() => ed.run()} disabled={empty} title="Ctrl+Enter"><Play data-icon="inline-start" />{t('Test run')}</Button>
				{/if}
				<label class="ml-1 flex items-center gap-2 text-[13px] text-muted-foreground" title={published ? '' : t('publish.needed')}>
					<Switch checked={!!ed.wf?.active} disabled={!published} onCheckedChange={(v) => ed.setActive(v)} aria-label={t('Active')} />
					<span class="hidden lg:inline">{ed.wf?.active ? t('Active') : t('Inactive')}</span>
				</label>
				<Button size="sm" onclick={() => ed.publish()} disabled={empty}><Upload data-icon="inline-start" />{t('Publish')}</Button>
			{/if}
		</header>

		<Resizable.PaneGroup direction="horizontal" class="min-h-0 flex-1" autoSaveId="llmflow.editor.v2">
			<Resizable.Pane order={1} defaultSize={28} minSize={20} maxSize={45}>
				<AgentPanel bind:this={panel} />
			</Resizable.Pane>
			<Resizable.Handle />
			<Resizable.Pane order={2} defaultSize={72} minSize={30} class="relative">
				<SvelteFlowProvider>
					<Canvas bind:this={canvas} />
				</SvelteFlowProvider>

				{#if !empty}
					<div class="absolute top-3 left-3 z-10 flex gap-1.5">
						<Button variant="outline" size="icon-sm" class="bg-card" onclick={() => canvas?.center()} aria-label={t('Fit view')} title={t('Fit view')}>
							<Maximize />
						</Button>
						{#if editable}
							<Button variant="outline" size="sm" class="bg-card" onclick={() => { ed.tidy(); setTimeout(() => canvas?.center(), 60); }} title={t('Arrange steps from top to bottom')}>
								<LayoutPanelTop data-icon="inline-start" />{t('Arrange')}
							</Button>
						{/if}
					</div>
				{/if}

				<!-- empty canvas: the prompt is the starting point -->
				{#if empty && editable}
					<div class="pointer-events-none absolute inset-0 z-10 grid place-items-center p-6">
						<div class="pointer-events-auto w-full max-w-xl">
							{#if ed.busy}
								<div class="flex items-center justify-center gap-2.5 text-[15px] text-agent-foreground">
									<span class="size-2.5 rounded-full bg-agent agent-breathe"></span>{t('Working')}…
								</div>
							{:else}
								<h2 class="text-center text-[28px] leading-tight font-semibold tracking-tight text-balance">{t('hero.title')}</h2>
								<p class="mx-auto mt-2 max-w-md text-center text-[14px] text-balance text-muted-foreground">{t('hero.body')}</p>
								<div class="mt-6 rounded-[calc(var(--radius)+8px)] border bg-card p-2 shadow-[var(--node-shadow)] transition-colors focus-within:border-agent/60 focus-within:ring-4 focus-within:ring-agent/10">
									<div class="flex items-start gap-3 px-3 pt-2.5">
										<Sparkles class="mt-0.5 size-[18px] shrink-0 text-agent" />
										<textarea
											bind:value={heroText}
											rows="3"
											class="w-full resize-none border-0 bg-transparent p-0 text-[15px] leading-relaxed placeholder:text-muted-foreground focus:ring-0"
											placeholder={t('hero.placeholder')}
											aria-label={t('hero.title')}
											onkeydown={(e) => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); heroSubmit(); } }}
										></textarea>
									</div>
									<div class="flex justify-end px-1">
										<Button size="icon-sm" class="rounded-full" disabled={!heroText.trim() || !session.providers.length} onclick={heroSubmit} aria-label={t('Send')}><ArrowUp /></Button>
									</div>
								</div>
								{#if !session.providers.length}
									<p class="mt-3 text-center text-[13px] text-muted-foreground">{t('provider.missing.body')} <a class="font-medium text-foreground underline underline-offset-2" href="/settings">{t('Open settings')}</a></p>
								{/if}
								<div class="mt-5 text-center">
									<Button variant="link" size="sm" class="text-muted-foreground" onclick={() => ((paletteCtx = { position: { x: 0, y: 0 } }), (paletteOpen = true))}>{t('hero.manual')}</Button>
								</div>
							{/if}
						</div>
					</div>
				{/if}
			</Resizable.Pane>
			{#if ed.openNode}
				<Resizable.Handle />
				<Resizable.Pane order={3} defaultSize={30} minSize={22} maxSize={50}>
					<NodeInspector />
				</Resizable.Pane>
			{/if}
		</Resizable.PaneGroup>
	</div>

	<NodePalette bind:open={paletteOpen} onpick={pick} />
{/if}
