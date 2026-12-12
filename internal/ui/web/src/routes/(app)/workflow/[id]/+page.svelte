<script lang="ts">
	import { page } from '$app/state';
	import { onMount, onDestroy } from 'svelte';
	import { SvelteFlowProvider } from '@xyflow/svelte';
	import { ArrowLeft, Play, Plus, Square, Upload, Sparkles, ArrowUp, Maximize } from '@lucide/svelte';
	import * as Resizable from '#lib/components/ui/resizable/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import { can, session } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Editor } from '#lib/editor/editor.svelte.js';
	import { setEditorUI } from '#lib/editor/context.js';
	import Canvas from '#lib/editor/Canvas.svelte';
	import AgentPanel from '#lib/editor/AgentPanel.svelte';
	import NodePalette from '#lib/editor/NodePalette.svelte';
	import NodeDialog from '#lib/editor/NodeDialog.svelte';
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
		if (paletteOpen || ed.openNode || document.querySelector('[role=dialog]')) return;
		if (e.key === 'Tab' && editable && !paletteOpen && !ed.openNode) {
			e.preventDefault();
			paletteCtx = {};
			paletteOpen = true;
		} else if (e.key === 'Enter' && ed.selected && !ed.openNode) {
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
	<div class="grid h-full place-items-center text-sm text-muted-foreground">{failed}</div>
{:else if !ready}
	<div class="grid h-full place-items-center"><Spinner class="size-5 text-muted-foreground" /></div>
{:else}
	<div class="flex h-full flex-col">
		<header class="flex h-12 shrink-0 items-center gap-2 border-b bg-card px-2">
			<a href="/" class="grid size-8 place-items-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground" aria-label={t('Back')}>
				<ArrowLeft class="size-4" />
			</a>
			<input
				class="w-[min(40vw,360px)] truncate rounded-md border-0 bg-transparent px-1.5 py-1 text-[14px] font-semibold hover:bg-accent focus:bg-accent focus:ring-0"
				value={ed.wf?.name}
				disabled={!editable}
				onchange={(e) => ed.rename(e.currentTarget.value)}
				aria-label={t('Rename')}
			/>
			<span class="hidden rounded-md px-1.5 py-0.5 text-[11px] sm:inline {published ? 'bg-success/12 text-success' : 'bg-muted text-muted-foreground'}">
				{published ? t('Published') : t('Draft')}
			</span>
			<div class="flex-1"></div>
			<ExecutionsMenu />
			{#if editable}
				<Button variant="ghost" size="sm" onclick={() => ((paletteCtx = {}), (paletteOpen = true))}><Plus />{t('Add node')}</Button>
				<label class="ml-1 flex items-center gap-2 text-[13px] text-muted-foreground" title={published ? '' : t('publish.needed')}>
					<span class="hidden md:inline">{ed.wf?.active ? t('Active') : t('Inactive')}</span>
					<Switch checked={!!ed.wf?.active} disabled={!published} onCheckedChange={(v) => ed.setActive(v)} />
				</label>
				<Button variant="outline" size="sm" onclick={() => ed.publish()} disabled={empty}><Upload />{t('Publish')}</Button>
			{/if}
		</header>

		<Resizable.PaneGroup direction="horizontal" class="min-h-0 flex-1" autoSaveId="llmflow.editor">
			<Resizable.Pane defaultSize={70} minSize={35} class="relative">
				<SvelteFlowProvider>
					<Canvas bind:this={canvas} />
				</SvelteFlowProvider>

				<!-- floating run controls -->
				{#if !empty && editable}
					<div class="absolute bottom-5 left-1/2 z-10 flex -translate-x-1/2 items-center gap-2">
						{#if ed.running}
							<Button size="lg" variant="secondary" class="rounded-full shadow-md" onclick={() => ed.stopExecution()}><Square class="size-3.5 fill-current" />{t('Stop')}</Button>
						{:else}
							<Button size="lg" class="rounded-full shadow-md" onclick={() => ed.run()}><Play class="size-4 fill-current" />{t('Test workflow')}</Button>
						{/if}
					</div>
				{/if}
				{#if !empty}
					<button class="absolute top-3 right-3 z-10 grid size-8 place-items-center rounded-md border bg-card text-muted-foreground shadow-xs hover:text-foreground" onclick={() => canvas?.center()} aria-label="Fit view">
						<Maximize class="size-4" />
					</button>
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
								<h2 class="text-center text-[26px] font-semibold tracking-tight text-balance">{t('hero.title')}</h2>
								<p class="mx-auto mt-2 max-w-md text-center text-[14px] text-balance text-muted-foreground">{t('hero.body')}</p>
								<div class="mt-6 rounded-2xl border bg-card p-1.5 shadow-lg shadow-black/5 transition-colors focus-within:border-agent/60">
									<div class="flex items-start gap-3 px-3 pt-3">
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
									<div class="flex justify-end px-2 pb-1">
										<Button size="icon-sm" class="rounded-full" disabled={!heroText.trim() || !session.providers.length} onclick={heroSubmit} aria-label={t('Send')}><ArrowUp /></Button>
									</div>
								</div>
								{#if !session.providers.length}
									<p class="mt-3 text-center text-[13px] text-muted-foreground">{t('provider.missing.body')} <a class="font-medium text-foreground underline underline-offset-2" href="/settings">{t('Open settings')}</a></p>
								{/if}
								<div class="mt-5 text-center">
									<button class="text-[13px] text-muted-foreground underline-offset-2 hover:text-foreground hover:underline" onclick={() => ((paletteCtx = { position: { x: 0, y: 0 } }), (paletteOpen = true))}>{t('hero.manual')}</button>
								</div>
							{/if}
						</div>
					</div>
				{/if}
			</Resizable.Pane>
			<Resizable.Handle />
			<Resizable.Pane defaultSize={30} minSize={22} maxSize={50}>
				<AgentPanel bind:this={panel} />
			</Resizable.Pane>
		</Resizable.PaneGroup>
	</div>

	<NodePalette bind:open={paletteOpen} onpick={pick} />
	<NodeDialog />
{/if}
