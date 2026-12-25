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
	import { Play, ChevronRight, ChevronLeft, CircleAlert, TriangleAlert, Braces, Search, Check, Menu, X } from '@lucide/svelte';
	import * as Menubar from '#lib/components/ui/menubar/index.js';
	import * as Command from '#lib/components/ui/command/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { toast } from 'svelte-sonner';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import * as Resizable from '#lib/components/ui/resizable/index.js';
	import { MediaQuery } from 'svelte/reactivity';
	import { untrack } from 'svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import { Kbd } from '#lib/components/ui/kbd/index.js';
	import Tip from '#lib/components/Tip.svelte';
	import { t, duration } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';
	import CodeEditor, { type EditorCommand, type Problem } from './CodeEditor.svelte';
	import { COMMANDS, MENUS, type Command as Cmd } from './code/commands.js';
	import { LANGUAGES, language as langOf, type Indent } from './code/languages.js';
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
		filename,
		readonly = false,
		studio,
		onchange
	}: {
		open?: boolean;
		title: string;
		value: string;
		language: string;
		languageLabel?: string;
		/** The file's own name, when the text is a file (it also names the download). */
		filename?: string;
		readonly?: boolean;
		studio?: StudioContext;
		onchange: (v: string) => void;
	} = $props();

	const KEY = 'capivaraflow.code';
	const saved = (() => {
		try {
			return JSON.parse(localStorage.getItem(KEY) ?? '{}');
		} catch {
			return {};
		}
	})();
	const SIZE = 13.5;
	let size = $state<number>(saved.size ?? SIZE);
	// On a phone long lines wrap unless the person chose otherwise: the screen
	// shows too few characters to read code that runs off its edge.
	const narrow = typeof matchMedia !== 'undefined' && matchMedia('(max-width: 639px)').matches;
	let wrap = $state<boolean>(saved.wrap ?? narrow);
	let side = $state<boolean>(saved.side ?? true);
	let bottom = $state<boolean>(saved.bottom ?? true);
	let minimap = $state<boolean>(saved.minimap ?? true);
	let whitespace = $state<boolean>(saved.whitespace ?? false);
	let guides = $state<boolean>(saved.guides ?? true);
	$effect(() => localStorage.setItem(KEY, JSON.stringify({ size, wrap, side, bottom, minimap, whitespace, guides })));

	// Text with no language of its own (a file's content) can be read as any of them.
	let picked = $state('');
	const lang = $derived(language === 'plain' && picked ? picked : language);
	const info = $derived(langOf(lang));
	let indent = $state<Indent | undefined>();
	const how = $derived(indent ?? info.indent);
	const file = $derived(filename?.split('/').pop() || info.file);
	// What the window opened with, for "Discard changes".
	const original = untrack(() => value);
	let problems = $state<Problem[]>([]);
	let palette = $state(false);
	let shortcuts = $state(false);
	let picker: HTMLInputElement;

	// The data column needs room beside the code; narrow screens go without it.
	const roomy = new MediaQuery('min-width: 768px');
	let editor = $state<ReturnType<typeof CodeEditor>>();
	let cursor = $state({ line: 1, col: 1, selected: 0, lines: 1 });
	let outTab = $state('output');

	const toggles = $derived<Record<string, boolean>>({ wrap, minimap, whitespace, guides, side, bottom });
	const usable = (c: Cmd) => !(c.edits && readonly) && !(c.studio && !studio);
	async function exec(id: Cmd['id']) {
		switch (id) {
			case 'open': picker.click(); break;
			case 'download': {
				const a = document.createElement('a');
				a.href = URL.createObjectURL(new Blob([editor?.text() ?? value], { type: 'text/plain' }));
				a.download = file;
				a.click();
				URL.revokeObjectURL(a.href);
				break;
			}
			case 'copyAll':
				await navigator.clipboard.writeText(editor?.text() ?? value);
				toast.success(t('Copied'));
				break;
			case 'discard': editor?.replace(original); break;
			case 'close': open = false; break;
			case 'palette': palette = true; break;
			case 'shortcuts': shortcuts = true; break;
			case 'wrap': wrap = !wrap; break;
			case 'minimap': minimap = !minimap; break;
			case 'whitespace': whitespace = !whitespace; break;
			case 'guides': guides = !guides; break;
			case 'side': side = !side; break;
			case 'bottom': bottom = !bottom; break;
			case 'larger': size = Math.min(22, size + 1); break;
			case 'smaller': size = Math.max(10, size - 1); break;
			case 'resetSize': size = SIZE; break;
			case 'run': run(); break;
			default:
				if (editor?.run(id as EditorCommand) === false && id === 'format') toast.error(t('code.format.failed'));
		}
	}
	async function openFile(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		const f = input.files?.[0];
		input.value = '';
		if (!f) return;
		if (f.size > 1024 * 1024) return void toast.error(t('code.open.tooBig'));
		editor?.replace(await f.text());
	}
	// Opened from the palette or a menu, the command runs once that has closed
	// and given the focus back.
	const later = (id: Cmd['id']) => setTimeout(() => exec(id), 60);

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
		// Only touch the marks when a run put one there: clearing them otherwise
		// would wipe what the checks as you type found.
		if (p?.line) (editor.mark([{ line: p.line, message: p.message }]), (marked = true));
		else if (marked) (editor.mark([]), (marked = false));
		if (p) outTab = 'problems';
		else if (result) outTab = 'output';
	});

	let marked = false;
	// A failed run that names no line still belongs in the list.
	const listed = $derived<Problem[]>([...(problem && !problem.line ? [{ line: 0, message: problem.message, severity: 'error' as const }] : []), ...problems]);
	const errors = $derived(listed.filter((p) => p.severity === 'error').length);
	const showBottom = $derived(bottom && (!!studio || listed.length > 0));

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
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="flex h-[92dvh] max-w-[min(1400px,97vw)] flex-col gap-0 overflow-hidden p-0 sm:max-w-[min(1400px,97vw)] max-sm:h-dvh max-sm:max-h-dvh max-sm:max-w-full max-sm:rounded-none max-sm:ring-0" showCloseButton={false}>
		<Dialog.Header class="sr-only">
			<Dialog.Title>{title}</Dialog.Title>
			<Dialog.Description>{t('code.editor.help')}</Dialog.Description>
		</Dialog.Header>

		<input bind:this={picker} type="file" class="hidden" onchange={openFile} tabindex="-1" aria-hidden="true" />
		<!-- Menus, the file's tab and what is used most. -->
		<div class="flex h-11 min-w-0 shrink-0 items-center gap-1 border-b bg-muted/40 pr-2 pl-1">
			<!-- A phone has no room for the menu bar: the same menus open from one button. -->
			<DropdownMenu.Root>
				<DropdownMenu.Trigger>
					{#snippet child({ props })}
						<Button {...props} variant="ghost" size="sm" class="gap-2 sm:hidden"><Menu />{t('Menu')}</Button>
					{/snippet}
				</DropdownMenu.Trigger>
				<DropdownMenu.Content align="start" class="min-w-52">
					{#each MENUS as m (m.id)}
						<DropdownMenu.Sub>
							<DropdownMenu.SubTrigger>{t(m.label)}</DropdownMenu.SubTrigger>
							<DropdownMenu.SubContent class="min-w-56">
								<!-- The minimap and the data column need a wide screen: not offered here. -->
								{#each COMMANDS.filter((c) => c.menu === m.id && !(c.studio && !studio) && c.id !== 'minimap' && c.id !== 'side') as c, i (c.id)}
									{#if c.sep && i > 0}<DropdownMenu.Separator />{/if}
									{#if c.toggle}
										<DropdownMenu.CheckboxItem checked={toggles[c.id]} onCheckedChange={() => exec(c.id)}>{t(c.label)}</DropdownMenu.CheckboxItem>
									{:else}
										<DropdownMenu.Item disabled={!usable(c)} onSelect={() => later(c.id)}>{t(c.label)}</DropdownMenu.Item>
									{/if}
								{/each}
							</DropdownMenu.SubContent>
						</DropdownMenu.Sub>
					{/each}
				</DropdownMenu.Content>
			</DropdownMenu.Root>
			<Menubar.Root class="h-8 border-0 bg-transparent p-0 shadow-none max-sm:hidden">
				{#each MENUS as m (m.id)}
					<Menubar.Menu>
						<Menubar.Trigger class="px-2 text-[13px] font-normal">{t(m.label)}</Menubar.Trigger>
						<Menubar.Content class="min-w-60">
							{#each COMMANDS.filter((c) => c.menu === m.id && !(c.studio && !studio)) as c, i (c.id)}
								{#if c.sep && i > 0}<Menubar.Separator />{/if}
								{#if c.toggle}
									<Menubar.CheckboxItem checked={toggles[c.id]} onCheckedChange={() => exec(c.id)}>{t(c.label)}</Menubar.CheckboxItem>
								{:else}
									<Menubar.Item disabled={!usable(c)} onSelect={() => later(c.id)}>
										{t(c.label)}{#if c.keys}<Menubar.Shortcut>{c.keys}</Menubar.Shortcut>{/if}
									</Menubar.Item>
								{/if}
							{/each}
						</Menubar.Content>
					</Menubar.Menu>
				{/each}
			</Menubar.Root>
			<div class="ml-1 hidden h-full items-center gap-2 border-x bg-background px-3.5 font-mono text-[12.5px] sm:flex">
				<span class="size-2 rounded-full bg-ring" aria-hidden="true"></span>
				{file}
			</div>
			<span class="hidden truncate px-2 text-xs text-muted-foreground lg:block">{title}</span>
			<div class="ml-auto flex items-center gap-1">
				<Button variant="outline" size="sm" class="hidden gap-2 text-muted-foreground md:flex" onclick={() => (palette = true)}>
					<Search />{t('Commands')}<Kbd>F1</Kbd>
				</Button>
				{#if studio && !readonly}
					<Button size="sm" onclick={run} disabled={studio.running}>
						{#if studio.running}<Spinner data-icon="inline-start" />{:else}<Play data-icon="inline-start" />{/if}<span class="max-sm:sr-only">{t('Run')}</span>
					</Button>
				{/if}
				<Button variant="outline" size="sm" class="max-sm:hidden" onclick={() => (open = false)}>{t('Close')}</Button>
				<Button variant="ghost" size="icon-sm" class="sm:hidden" onclick={() => (open = false)} aria-label={t('Close')}><X /></Button>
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
						language={lang}
						{readonly}
						{wrap}
						{indent}
						{whitespace}
						{guides}
						minimap={minimap && roomy.current}
						onproblems={(l) => (problems = l)}
						onpalette={() => (palette = true)}
						class="h-full rounded-none border-0 shadow-none! [&_.cm-editor]:h-full"
						style="font-size: {size}px"
						{onchange}
						oncursor={(c) => (cursor = c)}
						onrun={studio ? run : undefined}
					/>
				{/if}
				</Resizable.Pane>

				{#if showBottom}
					<Resizable.Handle withHandle />
					<Resizable.Pane id="result" order={2} defaultSize={34} minSize={12} maxSize={75}>
					<div class="flex h-full flex-col">
						<Tabs.Root value={studio ? outTab : 'problems'} onValueChange={(v) => (outTab = v)} class="flex min-h-0 flex-1 flex-col gap-0">
							<div class="flex shrink-0 items-center gap-2 border-b bg-muted/40 px-2 py-1">
								<Tabs.List class="h-7">
									{#if studio}
										<Tabs.Trigger value="output" class="text-xs">{t('Output')}</Tabs.Trigger>
										<Tabs.Trigger value="logs" class="text-xs">{t('Logs')}{#if logs.length}<span class="ml-1 tabular-nums text-muted-foreground">{logs.length}</span>{/if}</Tabs.Trigger>
									{/if}
									<Tabs.Trigger value="problems" class="text-xs">
										{t('Problems')}{#if listed.length}<span class="ml-1 tabular-nums text-muted-foreground">{listed.length}</span>{/if}
									</Tabs.Trigger>
								</Tabs.List>
								<span class="ml-auto text-xs text-muted-foreground tabular-nums">
									{#if studio?.running}{t('Running…')}{:else if result}{t('status.' + result.status)} · {duration(result.durationMs)}{/if}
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
								{#each listed as p, i (i)}
									<button class="flex w-full items-start gap-2 rounded-md p-1.5 text-left hover:bg-accent" onclick={() => p.line && editor?.goto(p.line)}>
										{#if p.severity === 'error'}<CircleAlert class="mt-0.5 size-3.5 shrink-0 text-destructive" />{:else}<TriangleAlert class="mt-0.5 size-3.5 shrink-0 text-warning" />{/if}
										<span class="min-w-0 flex-1 font-mono whitespace-pre-wrap break-words">{p.message}</span>
										{#if p.line}<span class="flex shrink-0 items-center text-muted-foreground">{t('Line {n}', { n: p.line })}<ChevronRight class="size-3.5" /></span>{/if}
									</button>
								{:else}
									<p class="text-muted-foreground">{t('code.problems.empty')}</p>
								{/each}
							</Tabs.Content>
						</Tabs.Root>
					</div>
					</Resizable.Pane>
				{/if}
			</Resizable.PaneGroup>
			</Resizable.Pane>
		</Resizable.PaneGroup>

		<!-- Status bar: where the cursor is, what is wrong, and how the text is written. -->
		<div class="flex h-7 shrink-0 items-center gap-1 border-t bg-muted/40 px-1.5 text-xs text-muted-foreground tabular-nums">
			<button class="rounded px-1.5 py-0.5 hover:bg-accent hover:text-accent-foreground" onclick={() => exec('gotoLine')}>
				{t('Line {line}, column {col}', { line: cursor.line, col: cursor.col })}
			</button>
			{#if cursor.selected}<span class="px-1.5">{t('{n} selected', { n: cursor.selected })}</span>{/if}
			<button
				class="flex items-center gap-1 rounded px-1.5 py-0.5 hover:bg-accent hover:text-accent-foreground"
				onclick={() => ((bottom = true), (outTab = 'problems'))}
				aria-label={t('Problems')}
			>
				<CircleAlert class={cn('size-3.5', errors && 'text-destructive')} />{errors}
				<TriangleAlert class="ml-1 size-3.5" />{listed.length - errors}
			</button>
			<span class="hidden px-1.5 sm:inline">{t(cursor.lines === 1 ? '1 line' : '{n} lines', { n: cursor.lines })}</span>
			<span class="ml-auto hidden px-1.5 sm:inline">{readonly ? t('Read only') : t('Saved as you type')}</span>
			<DropdownMenu.Root>
				<DropdownMenu.Trigger class="rounded px-1.5 py-0.5 hover:bg-accent hover:text-accent-foreground">
					{how === 'tab' ? 'Tab' : t(how === '4' ? '4 spaces' : '2 spaces')}
				</DropdownMenu.Trigger>
				<DropdownMenu.Content align="end">
					<DropdownMenu.RadioGroup value={how} onValueChange={(v) => (indent = v as Indent)}>
						<DropdownMenu.RadioItem value="2">{t('2 spaces')}</DropdownMenu.RadioItem>
						<DropdownMenu.RadioItem value="4">{t('4 spaces')}</DropdownMenu.RadioItem>
						<DropdownMenu.RadioItem value="tab">Tab</DropdownMenu.RadioItem>
					</DropdownMenu.RadioGroup>
				</DropdownMenu.Content>
			</DropdownMenu.Root>
			{#if language === 'plain'}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger class="rounded px-1.5 py-0.5 font-medium text-foreground hover:bg-accent">{t(info.label)}</DropdownMenu.Trigger>
					<DropdownMenu.Content align="end" class="max-h-72 overflow-y-auto">
						<DropdownMenu.RadioGroup value={lang} onValueChange={(v) => (picked = v)}>
							{#each LANGUAGES as l (l.id)}<DropdownMenu.RadioItem value={l.id}>{t(l.label)}</DropdownMenu.RadioItem>{/each}
						</DropdownMenu.RadioGroup>
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			{:else}
				<span class="px-1.5 font-medium text-foreground">{languageLabel ?? info.label}</span>
			{/if}
		</div>
	</Dialog.Content>
</Dialog.Root>

<!-- Every command by name, as F1 gives it. -->
<Command.Dialog bind:open={palette} title={t('Command palette…')} description={t('code.palette.help')}>
	<Command.Input placeholder={t('code.palette.placeholder')} />
	<Command.List>
		<Command.Empty>{t('No command found')}</Command.Empty>
		{#each MENUS as m (m.id)}
			<Command.Group heading={t(m.label)}>
				{#each COMMANDS.filter((c) => c.menu === m.id && c.id !== 'palette' && usable(c)) as c (c.id)}
					<Command.Item value={t(m.label) + ' ' + t(c.label)} onSelect={() => ((palette = false), later(c.id))}>
						{#if c.toggle}<Check class={cn(!toggles[c.id] && 'opacity-0')} />{/if}
						{t(c.label)}
						{#if c.keys}<Command.Shortcut>{c.keys}</Command.Shortcut>{/if}
					</Command.Item>
				{/each}
			</Command.Group>
		{/each}
	</Command.List>
</Command.Dialog>

<Dialog.Root bind:open={shortcuts}>
	<Dialog.Content class="sm:max-w-md">
		<Dialog.Header><Dialog.Title>{t('Keyboard shortcuts')}</Dialog.Title></Dialog.Header>
		<ul class="flex max-h-[60dvh] flex-col gap-1.5 overflow-y-auto text-sm">
			{#each COMMANDS.filter((c) => c.keys && usable(c)) as c (c.id)}
				<li class="flex items-center justify-between gap-3"><span>{t(c.label)}</span><Kbd>{c.keys}</Kbd></li>
			{/each}
			<li class="flex items-center justify-between gap-3"><span>{t('Add a cursor')}</span><Kbd>Ctrl+Click</Kbd></li>
			<li class="flex items-center justify-between gap-3"><span>{t('Suggestions')}</span><Kbd>Ctrl+Space</Kbd></li>
		</ul>
	</Dialog.Content>
</Dialog.Root>
