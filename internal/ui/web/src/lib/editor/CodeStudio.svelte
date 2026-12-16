<script lang="ts" module>
	import type { Item, NodeRun } from '#lib/types.js';

	/** What a step gives the code window so it can run the code and show the result. */
	export interface StudioContext {
		/** Items that reach the step (from the last run). */
		input: Item[];
		/** The step's last run, if any. */
		run?: NodeRun;
		running: boolean;
		onrun: () => void;
	}
</script>

<script lang="ts">
	import { Play, WrapText, Minus, Plus, PanelLeft, PanelBottom, ChevronRight, ChevronLeft, CircleAlert, Keyboard, Braces } from '@lucide/svelte';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import * as Resizable from '#lib/components/ui/resizable/index.js';
	import { MediaQuery } from 'svelte/reactivity';
	import * as Popover from '#lib/components/ui/popover/index.js';
	import { Button, buttonVariants } from '#lib/components/ui/button/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import { Kbd } from '#lib/components/ui/kbd/index.js';
	import Tip from '#lib/components/Tip.svelte';
	import { t, duration } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';
	import CodeEditor from './CodeEditor.svelte';
	import DataTree from './DataTree.svelte';

	// The code window: a small IDE around one piece of code. The file tab and
	// the toolbar on top, the data that reaches the step on the left, the
	// result of the last run below and a status bar at the bottom.
	let {
		open = $bindable(false),
		title,
		value,
		language,
		languageLabel,
		readonly = false,
		studio,
		onchange
	}: {
		open?: boolean;
		title: string;
		value: string;
		language: string;
		languageLabel: string;
		readonly?: boolean;
		studio?: StudioContext;
		onchange: (v: string) => void;
	} = $props();

	const FILES: Record<string, string> = { javascript: 'main.js', python: 'main.py', go: 'main.go', ruby: 'main.rb', php: 'main.php', shell: 'main.sh', sql: 'query.sql', json: 'data.json', yaml: 'file.yaml', dockerfile: 'Dockerfile' };
	const KEY = 'capivaraflow.code';
	const saved = (() => {
		try {
			return JSON.parse(localStorage.getItem(KEY) ?? '{}');
		} catch {
			return {};
		}
	})();
	let size = $state<number>(saved.size ?? 13.5);
	let wrap = $state<boolean>(saved.wrap ?? false);
	let side = $state<boolean>(saved.side ?? true);
	let bottom = $state<boolean>(saved.bottom ?? true);
	$effect(() => localStorage.setItem(KEY, JSON.stringify({ size, wrap, side, bottom })));

	// The data column needs room beside the code; narrow screens go without it.
	const roomy = new MediaQuery('min-width: 768px');
	let editor = $state<ReturnType<typeof CodeEditor>>();
	let cursor = $state({ line: 1, col: 1, selected: 0, lines: 1 });
	let outTab = $state('output');

	function run() {
		if (!studio || studio.running || readonly) return;
		editor?.commit();
		bottom = true;
		studio.onrun();
	}

	const result = $derived(studio?.run);
	const outputs = $derived(Object.entries(result?.output ?? {}));
	const logs = $derived(result?.logs ?? []);
	// The line a failed run points at, when its message names one.
	const problem = $derived.by(() => {
		const msg = result?.error;
		if (!msg) return null;
		// Built-in JavaScript runs inside a wrapper that adds one line on top.
		const js = /\bcode:(\d+)/.exec(msg);
		if (js) return { message: msg, line: +js[1] - 1 };
		const m = /\bline (\d+)/i.exec(msg) ?? /main\.\w+:(\d+)/.exec(msg);
		return { message: msg, line: m ? +m[1] : 0 };
	});
	$effect(() => {
		const p = problem;
		if (!open || !editor) return;
		editor.mark(p?.line ? [p] : []);
		if (p) outTab = 'problems';
		else if (result) outTab = 'output';
	});

	// Which of the input items the side panel shows.
	let item = $state(0);
	const at = $derived(Math.min(item, Math.max(0, (studio?.input.length ?? 1) - 1)));
	const plain = (k: string) => /^[A-Za-z_$][\w$]*$/.test(k);
	/** The expression that reads a field of the current item, in the step's language. */
	function access(path: (string | number)[]): string {
		const q = (k: string | number) => (typeof k === 'number' ? String(k) : JSON.stringify(k));
		const brackets = path.map((k) => `[${q(k)}]`).join('');
		if (language === 'javascript') return '$json' + path.map((k) => (typeof k === 'string' && plain(k) ? '.' + k : `[${q(k)}]`)).join('');
		if (language === 'python' || language === 'ruby') return 'item["json"]' + brackets;
		if (language === 'php') return "$item['json']" + path.map((k) => (typeof k === 'number' ? `[${k}]` : `['${k.replace(/'/g, "\\'")}']`)).join('');
		return path.join('.');
	}
	const pretty = (v: unknown) => JSON.stringify(v, null, 2);
	const keys: [string, string][] = [
		['Ctrl+Enter', 'Run'],
		['Ctrl+S', 'Save now'],
		['Ctrl+F', 'Find and replace'],
		['Ctrl+/', 'Comment the line'],
		['Ctrl+D', 'Select the next occurrence'],
		['Ctrl+Click', 'Add a cursor'],
		['Alt+↑ / ↓', 'Move the line'],
		['Shift+Alt+↑ / ↓', 'Copy the line'],
		['Ctrl+Space', 'Suggestions'],
		['Ctrl+Shift+[ / ]', 'Fold and unfold']
	];
</script>

{#snippet tool(label: string, Icon: any, onclick: () => void, on = false)}
	<Tip text={label}>
		{#snippet trigger(tip)}<Button variant="ghost" size="icon-sm" class={cn(on && 'bg-accent')} {onclick} aria-label={label} aria-pressed={on} {...tip}><Icon /></Button>{/snippet}
	</Tip>
{/snippet}

<Dialog.Root bind:open>
	<Dialog.Content class="flex h-[92dvh] max-w-[min(1400px,97vw)] flex-col gap-0 overflow-hidden p-0 sm:max-w-[min(1400px,97vw)]" showCloseButton={false}>
		<Dialog.Header class="sr-only">
			<Dialog.Title>{title}</Dialog.Title>
			<Dialog.Description>{t('code.editor.help')}</Dialog.Description>
		</Dialog.Header>

		<!-- File tab and toolbar. -->
		<div class="flex h-11 shrink-0 items-center gap-1 border-b bg-muted/40 pr-2">
			<div class="flex h-full items-center gap-2 border-r bg-background px-3.5 font-mono text-[12.5px]">
				<span class="size-2 rounded-full bg-ring" aria-hidden="true"></span>
				{FILES[language] ?? 'code.txt'}
			</div>
			<span class="hidden truncate px-2 text-xs text-muted-foreground sm:block">{title}</span>
			<div class="ml-auto flex items-center gap-0.5">
				{#if studio}
					{@render tool(t('Input data'), PanelLeft, () => (side = !side), side)}
					{@render tool(t('Result'), PanelBottom, () => (bottom = !bottom), bottom)}
				{/if}
				{@render tool(t('Wrap long lines'), WrapText, () => (wrap = !wrap), wrap)}
				{@render tool(t('Smaller text'), Minus, () => (size = Math.max(11, size - 1)))}
				{@render tool(t('Larger text'), Plus, () => (size = Math.min(20, size + 1)))}
				<Popover.Root>
					<Tip text={t('Keyboard shortcuts')}>
						{#snippet trigger(tip)}<Popover.Trigger class={buttonVariants({ variant: 'ghost', size: 'icon-sm' })} aria-label={t('Keyboard shortcuts')} {...tip}><Keyboard /></Popover.Trigger>{/snippet}
					</Tip>
					<Popover.Content align="end" class="w-80">
						<ul class="flex flex-col gap-1.5 text-sm">
							{#each keys.filter(([k]) => studio || k !== 'Ctrl+Enter') as [k, label] (k)}
								<li class="flex items-center justify-between gap-3"><span>{t(label)}</span><Kbd>{k}</Kbd></li>
							{/each}
						</ul>
					</Popover.Content>
				</Popover.Root>
				{#if studio && !readonly}
					<Button size="sm" class="ml-1.5" onclick={run} disabled={studio.running}>
						{#if studio.running}<Spinner data-icon="inline-start" />{:else}<Play data-icon="inline-start" />{/if}{t('Run')}
					</Button>
				{/if}
				<Button variant="outline" size="sm" class="ml-1" onclick={() => (open = false)}>{t('Close')}</Button>
			</div>
		</div>

		<!-- Every divider can be dragged; the sizes are remembered. -->
		<Resizable.PaneGroup direction="horizontal" class="min-h-0 flex-1" autoSaveId="capivaraflow.code.columns">
			{#if studio && side && roomy.current}
				<Resizable.Pane id="data" order={1} defaultSize={20} minSize={12} maxSize={45}>
				<aside class="flex h-full flex-col">
					<div class="flex h-[37px] shrink-0 items-center gap-1 border-b bg-muted/40 pr-1 pl-3">
						<h3 class="text-xs font-medium">{t('Input data')}</h3>
						{#if studio.input.length > 1}
							<span class="ml-auto text-xs text-muted-foreground tabular-nums">{at + 1} / {studio.input.length}</span>
							<Button variant="ghost" size="icon-sm" class="size-6" disabled={at === 0} onclick={() => (item = at - 1)} aria-label={t('Previous item')}><ChevronLeft /></Button>
							<Button variant="ghost" size="icon-sm" class="size-6" disabled={at >= studio.input.length - 1} onclick={() => (item = at + 1)} aria-label={t('Next item')}><ChevronRight /></Button>
						{/if}
					</div>
					{#if studio.input.length}
						<ul role="tree" class="min-h-0 flex-1 overflow-auto py-1.5 font-mono text-xs" aria-label={t('Input data')}>
							{#each Object.entries(studio.input[at] ?? {}) as [k, v] (k)}
								<DataTree name={k} value={v} path={[k]} disabled={readonly} onpick={(path) => editor?.insert(access(path))} />
							{/each}
						</ul>
						<p class="shrink-0 border-t px-3 py-2 text-xs text-pretty text-muted-foreground">{t('code.input.help')}</p>
					{:else}
						<div class="flex flex-1 flex-col items-center justify-center gap-2 px-5 text-center">
							<Braces class="size-5 text-muted-foreground" />
							<p class="text-xs text-pretty text-muted-foreground">{t('code.input.empty')}</p>
						</div>
					{/if}
				</aside>
				</Resizable.Pane>
				<Resizable.Handle withHandle />
			{/if}

			<Resizable.Pane id="code" order={2} minSize={30}>
			<Resizable.PaneGroup direction="vertical" autoSaveId="capivaraflow.code.rows">
				<Resizable.Pane id="editor" order={1} minSize={20}>
				{#if open}
					<CodeEditor
						bind:this={editor}
						{value}
						{language}
						{readonly}
						{wrap}
						class="h-full rounded-none border-0 shadow-none! [&_.cm-editor]:h-full"
						style="font-size: {size}px"
						{onchange}
						oncursor={(c) => (cursor = c)}
						onrun={studio ? run : undefined}
					/>
				{/if}
				</Resizable.Pane>

				{#if studio && bottom}
					<Resizable.Handle withHandle />
					<Resizable.Pane id="result" order={2} defaultSize={34} minSize={12} maxSize={75}>
					<div class="flex h-full flex-col">
						<Tabs.Root bind:value={outTab} class="flex min-h-0 flex-1 flex-col gap-0">
							<div class="flex shrink-0 items-center gap-2 border-b bg-muted/40 px-2 py-1">
								<Tabs.List class="h-7">
									<Tabs.Trigger value="output" class="text-xs">{t('Output')}</Tabs.Trigger>
									<Tabs.Trigger value="logs" class="text-xs">{t('Logs')}{#if logs.length}<span class="ml-1 tabular-nums text-muted-foreground">{logs.length}</span>{/if}</Tabs.Trigger>
									<Tabs.Trigger value="problems" class="text-xs">
										{t('Problems')}{#if problem}<span class="ml-1 size-1.5 rounded-full bg-destructive"></span>{/if}
									</Tabs.Trigger>
								</Tabs.List>
								<span class="ml-auto text-xs text-muted-foreground tabular-nums">
									{#if studio.running}{t('Running…')}{:else if result}{t('status.' + result.status)} · {duration(result.durationMs)}{/if}
								</span>
							</div>
							<Tabs.Content value="output" class="min-h-0 flex-1 overflow-auto p-3 font-mono text-xs">
								{#if !result}
									<p class="font-sans text-muted-foreground">{t('code.output.empty')}</p>
								{:else if !outputs.length}
									<p class="font-sans text-muted-foreground">{t('no.output')}</p>
								{:else}
									{#each outputs as [port, items] (port)}
										{#if outputs.length > 1}<div class="mb-1 font-sans text-muted-foreground">{port} · {items.length}</div>{/if}
										<pre class="mb-3 whitespace-pre-wrap break-words">{pretty(items)}</pre>
									{/each}
								{/if}
							</Tabs.Content>
							<Tabs.Content value="logs" class="min-h-0 flex-1 overflow-auto p-3 font-mono text-xs">
								{#each logs as l, i (i)}
									<div class="flex gap-3"><span class="shrink-0 text-muted-foreground tabular-nums">{new Date(l.time).toLocaleTimeString()}</span><span class="whitespace-pre-wrap break-words">{l.message}</span></div>
								{:else}
									<p class="font-sans text-muted-foreground">{t('code.logs.empty')}</p>
								{/each}
							</Tabs.Content>
							<Tabs.Content value="problems" class="min-h-0 flex-1 overflow-auto p-3 text-xs">
								{#if problem}
									<button
										class="flex w-full items-start gap-2 rounded-md p-1.5 text-left hover:bg-accent"
										onclick={() => problem.line && editor?.goto(problem.line)}
									>
										<CircleAlert class="mt-0.5 size-3.5 shrink-0 text-destructive" />
										<span class="min-w-0 flex-1 font-mono whitespace-pre-wrap break-words">{problem.message}</span>
										{#if problem.line}<span class="flex shrink-0 items-center text-muted-foreground">{t('Line {n}', { n: problem.line })}<ChevronRight class="size-3.5" /></span>{/if}
									</button>
								{:else}
									<p class="text-muted-foreground">{t('code.problems.empty')}</p>
								{/if}
							</Tabs.Content>
						</Tabs.Root>
					</div>
					</Resizable.Pane>
				{/if}
			</Resizable.PaneGroup>
			</Resizable.Pane>
		</Resizable.PaneGroup>

		<!-- Status bar. -->
		<div class="flex h-7 shrink-0 items-center gap-4 border-t bg-muted/40 px-3 text-xs text-muted-foreground tabular-nums">
			<span>{t('Line {line}, column {col}', { line: cursor.line, col: cursor.col })}</span>
			{#if cursor.selected}<span>{t('{n} selected', { n: cursor.selected })}</span>{/if}
			<span class="hidden sm:inline">{t('{n} lines', { n: cursor.lines })}</span>
			<span class="ml-auto hidden sm:inline">{readonly ? t('Read only') : t('Saved as you type')}</span>
			<span>{language === 'go' ? 'Tab' : language === 'python' || language === 'php' ? t('4 spaces') : t('2 spaces')}</span>
			<span class="font-medium text-foreground">{languageLabel}</span>
		</div>
	</Dialog.Content>
</Dialog.Root>
