<script lang="ts">
	import { providersLink } from '#lib/settings-links.js';
	import Mascot from '#lib/components/Mascot.svelte';
	import ProviderIcon from '#lib/components/ProviderIcon.svelte';
	import Tip from '#lib/components/Tip.svelte';
	import {
		ArrowUp,
		Square,
		Sparkles,
		ChevronRight,
		Check,
		X,
		Loader,
		MoreHorizontal,
		Trash2,
		Settings2,
		Plug,
		Brain,
		BookOpenText,
		FlaskConical,
		ShieldCheck,
		ListChecks,
		MessageCircleQuestion,
		Zap,
		Layers,
		ChevronDown,
		RotateCw,
		Copy,
		Pencil,
		Minus,
		MessagesSquare
	} from '@lucide/svelte';
	import { Progress } from '#lib/components/ui/progress/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as ContextMenu from '#lib/components/ui/context-menu/index.js';
	import { toast } from 'svelte-sonner';
	import { Button } from '#lib/components/ui/button/index.js';
	import { session, can } from '#lib/session.svelte.js';
	import { groupProviders } from '#lib/providers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { newDay } from '#lib/i18n/chatTime.js';
	import DaySeparator from '#lib/components/DaySeparator.svelte';
	import MessageTime from '#lib/components/MessageTime.svelte';
	import { StickToBottom } from '#lib/chat/stick-to-bottom.svelte.js';
	import ScrollToBottom from '#lib/chat/ScrollToBottom.svelte';
	import type {
		AgentEffort,
		AgentMode,
		ChatMessage,
		Part,
		SubagentRecord,
		SubagentRole
	} from '#lib/types.js';
	import { api } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { askText, confirmAction } from '#lib/ask/ask.svelte.js';
	import { sends } from '#lib/touch.js';
	import * as Collapsible from '#lib/components/ui/collapsible/index.js';
	import type { Chat } from '#lib/assistant/chat.svelte.js';
	import { setChat } from '#lib/assistant/context.js';
	import { subjectOf } from '#lib/assistant/toolline.js';
	import DockRooms from '#lib/assistant/DockRooms.svelte';
	import { markdown, mdActions } from './markdown';
	import StreamingText from './StreamingText.svelte';
	import InteractionCard from './InteractionCard.svelte';
	import WorkflowRoom from '#lib/rooms/WorkflowRoom.svelte';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import ContextMeter from './ContextMeter.svelte';
	import ModelPicker from '#lib/components/ModelPicker.svelte';

	// conv: the conversation shown (a workflow's, or the workspace
	// assistant's); workflowId: the workflow it is about, whose room the Room
	// view shows (without one, the Rooms view lists the workspace's rooms);
	// onhide: closes the panel.
	let {
		conv,
		workflowId = '',
		view = $bindable('assistant'),
		onhide
	}: {
		conv: Chat;
		workflowId?: string;
		view?: 'assistant' | 'room';
		onhide?: () => void;
	} = $props();
	// The dock shows a new panel when the conversation changes ({#key}).
	// svelte-ignore state_referenced_locally
	setChat(conv);
	const editable = can('edit');
	let text = $state('');
	const chat = new StickToBottom();

	const modes: AgentMode[] = ['plan', 'ask', 'auto'];
	const modeIcons = { plan: ListChecks, ask: MessageCircleQuestion, auto: Zap };
	// Where to get an AI, for someone who has none yet.
	const providerHelp = [
		{ kind: 'anthropic', name: 'Claude', note: 'agent.setup.anthropic' },
		{ kind: 'openai', name: 'OpenAI', note: 'agent.setup.openai' },
		{ kind: 'nvidia', name: 'NVIDIA', note: 'agent.setup.nvidia' },
		{ kind: 'groq', name: 'Groq', note: 'agent.setup.groq' },
		{ kind: 'gemini', name: 'Gemini', note: 'agent.setup.gemini' },
		{ kind: 'cerebras', name: 'Cerebras', note: 'agent.setup.cerebras' },
		{ kind: 'openrouter', name: 'OpenRouter', note: 'agent.setup.openrouter' },
		{ kind: 'ollama', name: 'Ollama', note: 'agent.setup.ollama' }
	];
	// A provider this browser remembers but the workspace does not have (one
	// deleted, or saved for another server) is forgotten: the default answers.
	$effect(() => {
		if (session.loaded) conv.dropMissingProviders(session.providers.map((p) => p.id));
	});
	const provider = $derived(
		session.providers.find((p) => p.id === conv.providerId) ?? session.providers[0]
	);

	// Tool results arrive as separate "user" messages; index them by call id
	// so each call line can show its outcome.
	const results = $derived.by(() => {
		const m = new Map<string, Part>();
		for (const msg of conv.messages)
			for (const p of msg.parts) if (p.type === 'tool_result' && p.id) m.set(p.id, p);
		return m;
	});
	const persistedCalls = $derived.by(() => {
		const s = new Set<string>();
		for (const msg of conv.messages)
			for (const p of msg.parts) if (p.type === 'tool_call' && p.id) s.add(p.id);
		return s;
	});
	const roles: SubagentRole[] = ['researcher', 'tester', 'reviewer'];
	const roleIcon = { researcher: BookOpenText, tester: FlaskConical, reviewer: ShieldCheck };
	function subRecord(p: Part): SubagentRecord | null {
		const r = p.id ? results.get(p.id) : undefined;
		if (r?.meta) return r.meta;
		const live = p.id ? conv.subagents[p.id] : undefined;
		if (live) return live;
		const input = (p.input ?? {}) as Record<string, any>;
		return input.role
			? {
					role: input.role,
					title: input.title,
					status: r ? (r.isError ? 'error' : 'done') : 'running',
					steps: []
				}
			: null;
	}
	// The calls of the newest assistant message: only these can still be running.
	const lastCalls = $derived.by(() => {
		const s = new Set<string>();
		for (let i = conv.messages.length - 1; i >= 0; i--) {
			const m = conv.messages[i];
			if (m.role !== 'assistant') continue;
			for (const p of m.parts) if (p.type === 'tool_call' && p.id) s.add(p.id);
			break;
		}
		return s;
	});
	function liveStatus(p: Part): string | undefined {
		if (!p.id || results.has(p.id)) return undefined;
		// No result and nothing running it: the turn was stopped, or the
		// person wrote a new message instead of answering.
		if (!conv.busy || !lastCalls.has(p.id)) return 'stopped';
		return conv.tools.find((x) => x.id === p.id)?.status ?? 'running';
	}
	function setSubagent(role: string, providerId: string) {
		const next = { ...conv.subagentModels };
		if (providerId) next[role] = { providerId, model: '' };
		else delete next[role];
		conv.subagentModels = next;
		localStorage.setItem('capivaraflow.subagents', JSON.stringify(next));
	}
	const visible = $derived(
		conv.messages.filter((m) =>
			m.parts.some(
				(p) =>
					!p.hidden &&
					(p.type === 'text' ||
						p.type === 'tool_call' ||
						p.type === 'thinking' ||
						p.type === 'summary')
			)
		)
	);

	export async function submit(value = text) {
		const v = value.trim();
		if (!v || conv.busy) return;
		text = '';
		chat.toBottom(false);
		await conv.send(v);
	}
	function onKey(e: KeyboardEvent) {
		if (sends(e)) {
			e.preventDefault();
			submit();
		}
	}
	function toolLabel(p: Part, running = false): string {
		const input = (p.input ?? {}) as Record<string, any>;
		if (p.name === 'apply_patch' && input.summary) return input.summary;
		// Tools without a label of their own (from a coding tool) get a plain
		// one; those that take long say what they are doing while they run.
		const key = 'tool.' + p.name;
		const now = running ? t(key + '.now') : key + '.now';
		const label = now === key + '.now' ? t(key) : now;
		if (label === key) return t('tool.other');
		const about = subjectOf(p.name ?? '', input, p.id ? results.get(p.id)?.content : '');
		return about ? `${label}: ${about}` : label;
	}
	// What the person answered to the assistant's questions, for the history.
	function asked(p: Part): { q: string; a: string }[] | 'skipped' | null {
		const r = p.id ? results.get(p.id) : undefined;
		if (p.name !== 'ask_user' || !r || r.isError) return null;
		try {
			const out = JSON.parse(r.content ?? '{}');
			if (out.skipped) return 'skipped';
			let qs = (p.input as any)?.questions;
			if (typeof qs === 'string') qs = JSON.parse(qs);
			const answers = out.answers ?? {};
			return (Array.isArray(qs) ? qs : [])
				.filter((q: any) => answers[q.id] !== undefined && answers[q.id] !== '')
				.map((q: any) => {
					const a = answers[q.id];
					return { q: String(q.question ?? q.id), a: Array.isArray(a) ? a.join(', ') : String(a) };
				});
		} catch {
			return null;
		}
	}
	function connectionMade(p: Part): string | null {
		const r = p.id ? results.get(p.id) : undefined;
		if (p.name !== 'request_credential' || !r || r.isError) return null;
		try {
			return JSON.parse(r.content ?? '{}').name ?? null;
		} catch {
			return null;
		}
	}
	// A plain sentence for the outcomes people cause themselves.
	function problem(p: Part, text: string): string {
		if (text.startsWith('interrupted')) return t('chat.tool.stopped');
		if (p.name === 'request_credential' && text.includes('without creating'))
			return t('chat.tool.noConnection');
		return text;
	}
	function runStatus(p: Part): string | null {
		const r = p.id ? results.get(p.id) : undefined;
		if (!r || p.name !== 'run_workflow' || r.isError) return null;
		try {
			return JSON.parse(r.content ?? '{}').status ?? null;
		} catch {
			return null;
		}
	}
	function setMode(m: AgentMode) {
		conv.mode = m;
		localStorage.setItem('capivaraflow.mode', m);
	}
	// Local model files carry their quantization (qwen3.5-4b-ud-q4_k_xl);
	// the bar shows the model's name, the menu the full one.
	function shortModel(m: string) {
		return m.replace(/\.gguf$/i, '').replace(/[-_](ud[-_])?(i?q\d|f16|bf16|fp8)[\w.-]*$/i, '');
	}
	const efforts: AgentEffort[] = ['', 'off', 'low', 'medium', 'high', 'max'];
	function setEffort(e: AgentEffort) {
		conv.effort = e;
		localStorage.setItem('capivaraflow.effort', e);
	}
	// One window chooses the model (ModelPicker).
	let modelsOpen = $state(false);
	function openModels() {
		modelsOpen = true;
	}

	// --- what a person can do with a message --------------------------------
	function plain(m: ChatMessage) {
		return m.parts
			.filter((p) => p.type === 'text' && !p.hidden)
			.map((p) => p.text)
			.join('\n');
	}
	const isAsk = (m: ChatMessage) =>
		m.role === 'user' && !!plain(m) && !m.parts.some((p) => p.type === 'summary');
	// An answer is every assistant message up to the person's next one; its
	// actions sit under the last of them.
	const answerEnd = $derived.by(() => {
		const s = new Set<string>();
		visible.forEach((m, i) => {
			if (m.role !== 'assistant' || !plain(m)) return;
			const next = visible
				.slice(i + 1)
				.find((x) => isAsk(x) || (x.role === 'assistant' && plain(x)));
			if (!next || isAsk(next)) s.add(m.id);
		});
		return s;
	});
	async function copy(text: string) {
		try {
			await navigator.clipboard.writeText(text);
			toast.success(t('Copied'));
		} catch {
			toast.error(t('error.generic'));
		}
	}
	let editing = $state('');
	let draft = $state('');
	function startEdit(m: ChatMessage) {
		editing = m.id;
		draft = plain(m);
	}
	async function saveEdit() {
		const v = draft.trim();
		if (!v || conv.busy) return;
		const id = editing;
		editing = '';
		chat.toBottom(false);
		await conv.send(v, id);
	}
	function editKey(e: KeyboardEvent) {
		if (e.key === 'Escape') editing = '';
		else if (sends(e)) {
			e.preventDefault();
			saveEdit();
		}
	}
	// Asks again for the answer that holds m: the person's message before it
	// is sent anew, and what followed it leaves the conversation.
	async function retry(m: ChatMessage) {
		if (conv.busy) return;
		const i = conv.messages.findIndex((x) => x.id === m.id);
		const ask = conv.messages.slice(0, i + 1).findLast((x) => isAsk(x));
		if (!ask) return;
		chat.toBottom(false);
		await conv.send(plain(ask), ask.id);
	}
	const canAct = $derived(editable && !conv.busy && !!session.providers.length);
	// Ticks while a retry waits, for its countdown.
	let now = $state(Date.now());
	$effect(() => {
		if (!conv.retry) return;
		now = Date.now();
		const id = setInterval(() => (now = Date.now()), 500);
		return () => clearInterval(id);
	});
	// The context meter follows the chosen model and every new message.
	$effect(() => {
		conv.providerId;
		conv.model;
		conv.messages.length;
		conv.busy;
		const id = setTimeout(() => conv.loadContext(), 400);
		return () => clearTimeout(id);
	});
	async function clearConversation() {
		const yes = await confirmAction({
			title: t('chat.clear.title'),
			body: t('chat.clear.body'),
			action: t('Clear conversation'),
			destructive: true
		});
		if (yes) await conv.clearConversation();
	}
	async function compact() {
		const focus = await askText({
			title: t('chat.compact.title'),
			label: t('chat.compact.focus'),
			action: t('chat.compact.action'),
			optional: true
		});
		if (focus !== null) conv.compact(focus.trim());
	}
	function setProvider(id: string, model = '') {
		conv.providerId = id;
		conv.model = model;
		localStorage.setItem('capivaraflow.provider', id);
		localStorage.setItem('capivaraflow.model', model);
	}
</script>

<ModelPicker
	bind:open={modelsOpen}
	providerId={provider?.id ?? ''}
	model={conv.model}
	onchoose={(id, m) => setProvider(id, m)}
/>

{#snippet toolLine(p: Part, live?: string)}
	{@const r = p.id ? results.get(p.id) : undefined}
	{@const status = live ?? liveStatus(p) ?? (r ? (r.isError ? 'error' : 'done') : 'done')}
	{@const rs = runStatus(p)}
	{@const qa = asked(p)}
	{@const conn = connectionMade(p)}
	{@const going = status === 'running' && p.id ? conv.tools.find((x) => x.id === p.id) : undefined}
	<div class="flex items-start gap-2 py-0.5 text-[12.5px] text-muted-foreground">
		<span class="mt-[3px] grid size-3.5 shrink-0 place-items-center">
			{#if status === 'running' || status === 'preparing'}
				<Loader class="size-3.5 animate-spin text-agent" />
			{:else if status === 'error'}
				<X class="size-3.5 text-destructive" />
			{:else if status === 'stopped'}
				<Minus class="size-3.5 opacity-60" />
			{:else}
				<Check class="size-3.5 {p.name === 'apply_patch' ? 'text-agent' : 'opacity-60'}" />
			{/if}
		</span>
		<span class="min-w-0 {p.name === 'apply_patch' ? 'text-foreground' : ''}">
			{toolLabel(p, status === 'running')}
			{#if rs}<span class="ml-1 {rs === 'success' ? 'text-success' : 'text-destructive'}">
					· {t('status.' + rs)}
				</span>{/if}
			{#if status === 'stopped'}<span class="opacity-70">· {t('chat.tool.stopped')}</span>{/if}
			{#if going?.total}
				<span class="mt-1 block" role="status" data-testid="tool-progress">
					<Progress value={going.done ?? 0} max={going.total} class="mb-1 h-1 max-w-56" />
					{t('chat.tool.pages', { n: going.done ?? 0, total: going.total })}{going.about ? ` · ${going.about}` : ''}
				</span>
			{/if}
			{#if conn}<span class="text-foreground">· {conn}</span>{/if}
			{#if qa === 'skipped'}<span class="opacity-70">· {t('chat.asked.skipped')}</span>
			{:else if qa?.length}
				<span class="mt-1 mb-1 grid gap-1.5 border-l-2 border-border pl-2.5">
					{#each qa as x}
						<span class="grid gap-0.5">
							<span>{x.q}</span>
							<span class="break-words whitespace-pre-wrap text-foreground">{x.a}</span>
						</span>
					{/each}
				</span>
			{/if}
			{#if r?.isError && r.content}
				{@const why = problem(p, r.content)}
				<Tip text={why}>
					{#snippet trigger(tip)}<span class="block truncate text-destructive/80" {...tip}>
							{why}
						</span>{/snippet}
				</Tip>{/if}
		</span>
	</div>
{/snippet}

{#snippet subagent(p: Part)}
	{@const rec = subRecord(p)}
	{#if rec}
		{@const Icon = roleIcon[rec.role] ?? Sparkles}
		{@const st = liveStatus(p) ? 'running' : rec.status}
		<div class="rounded-lg border bg-background/60 text-[12.5px]">
			<div class="flex items-center gap-2 px-2.5 py-1.5">
				<span class="grid size-5 shrink-0 place-items-center rounded bg-agent-soft">
					<Icon class="size-3 text-agent" />
				</span>
				<span class="min-w-0 flex-1 truncate">
					<span class="font-medium text-foreground">
						{t('role.' + rec.role)}
					</span>{#if rec.title}<span class="text-muted-foreground">: {rec.title}</span>{/if}
				</span>
				{#if rec.model}<Tip text={rec.model}>
						{#snippet trigger(tip)}<span
								class="max-w-28 shrink-0 truncate font-mono text-[10.5px] text-muted-foreground"
								{...tip}
							>
								{rec.model}
							</span>{/snippet}
					</Tip>{/if}
				{#if st === 'running'}<Loader class="size-3.5 shrink-0 animate-spin text-agent" />
				{:else if st === 'error'}<X class="size-3.5 shrink-0 text-destructive" />
				{:else}<Check class="size-3.5 shrink-0 opacity-60" />{/if}
			</div>
			{#if rec.steps.length || rec.report}
				<div class="grid gap-0.5 border-t px-2.5 py-1.5">
					{#each rec.steps as s (s.id)}
						{@render toolLine(
							{ type: 'tool_call', name: s.name, id: '' },
							s.status === 'running' ? 'running' : s.status
						)}
					{/each}
					{#if rec.report}
						<details class="group mt-0.5">
							<summary
								class="flex cursor-pointer list-none items-center gap-1 text-muted-foreground select-none hover:text-foreground"
							>
								<ChevronRight class="size-3.5 transition-transform group-open:rotate-90" />{t(
									'Report'
								)}
							</summary>
							<div class="prose-agent mt-1 border-l-2 pl-3 text-[12.5px] leading-relaxed">
								{@html markdown(rec.report)}
							</div>
						</details>
					{/if}
				</div>
			{/if}
		</div>
	{/if}
{/snippet}

{#snippet message(m: ChatMessage)}
	{@const fresh = conv.fresh.get(m.id)}
	{@const sum = m.parts.find((p) => p.type === 'summary')}
	{#if sum}
		<Collapsible.Root class="rounded-lg border border-dashed bg-muted/40 text-[12.5px]">
			<Collapsible.Trigger
				class="group flex w-full items-center gap-2 px-3 py-2 text-left text-muted-foreground hover:text-foreground"
			>
				<Layers class="size-3.5 shrink-0 text-agent" />
				<span class="min-w-0 flex-1">
					{sum.meta?.auto ? t('chat.summary.auto') : t('chat.summary.manual')}
				</span>
				<ChevronRight
					class="size-3.5 shrink-0 transition-transform group-data-[state=open]:rotate-90"
				/>
			</Collapsible.Trigger>
			<Collapsible.Content class="border-t px-3 py-2">
				<div class="prose-agent text-[12.5px] leading-relaxed" use:mdActions>
					{@html markdown(sum.text ?? '')}
				</div>
			</Collapsible.Content>
		</Collapsible.Root>
	{:else if m.role === 'user'}
		{@const txt = m.parts
			.filter((p) => p.type === 'text' && !p.hidden)
			.map((p) => p.text)
			.join('\n')}
		{#if txt && editing === m.id}
			<div class="rounded-xl border border-agent/60 bg-background">
				<!-- svelte-ignore a11y_autofocus -->
				<textarea
					bind:value={draft}
					onkeydown={editKey}
					rows="3"
					autofocus
					class="block max-h-48 min-h-[72px] w-full resize-none border-0 bg-transparent px-3 pt-2.5 text-[13.5px] focus:ring-0"
					aria-label={t('chat.edit')}></textarea>
				<div class="flex items-center gap-2 px-2 pb-2">
					<span class="min-w-0 flex-1 pl-1 text-[11.5px] text-pretty text-muted-foreground">
						{t('chat.edit.d')}
					</span>
					<Button size="sm" variant="ghost" onclick={() => (editing = '')}>{t('Cancel')}</Button>
					<Button size="sm" disabled={!draft.trim() || conv.busy} onclick={saveEdit}>
						{t('Send')}
					</Button>
				</div>
			</div>
		{:else if txt}
			<div class="group/msg flex flex-col items-end gap-1">
				<ContextMenu.Root>
					<ContextMenu.Trigger
						class="ml-10 max-w-[85%] rounded-2xl rounded-br-md bg-primary px-3.5 py-2 text-[13.5px] whitespace-pre-wrap text-primary-foreground"
					>
						{txt}<MessageTime at={m.createdAt} class="float-right mt-1.5 ml-3 text-primary-foreground/75" />
					</ContextMenu.Trigger>
					<ContextMenu.Content class="w-52">
						<ContextMenu.Item onclick={() => copy(txt)}><Copy />{t('Copy')}</ContextMenu.Item>
						{#if editable}
							<ContextMenu.Item disabled={!canAct} onclick={() => startEdit(m)}>
								<Pencil />{t('chat.edit')}
							</ContextMenu.Item>
							<ContextMenu.Item disabled={!canAct} onclick={() => conv.send(txt, m.id)}>
								<RotateCw />{t('chat.resend')}
							</ContextMenu.Item>
						{/if}
					</ContextMenu.Content>
				</ContextMenu.Root>
				<div class="msg-actions flex items-center gap-0.5 text-muted-foreground">
					{@render act(t('Copy'), Copy, () => copy(txt))}
					{#if editable}{@render act(t('chat.edit'), Pencil, () => startEdit(m), !canAct)}{/if}
				</div>
			</div>
		{/if}
	{:else}
		{@const answer = plain(m)}
		<ContextMenu.Root>
			<ContextMenu.Trigger class="group/msg grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1.5">
				{#each m.parts as p}
					{#if p.type === 'thinking' && p.text}
						<details class="group text-[12.5px] text-muted-foreground">
							<summary
								class="flex cursor-pointer list-none items-center gap-1.5 select-none hover:text-foreground"
							>
								<ChevronRight class="size-3.5 transition-transform group-open:rotate-90" /><Brain
									class="size-3.5"
								/>{t('Thinking')}
							</summary>
							<div class="mt-1 border-l-2 pl-3 whitespace-pre-wrap">{p.text}</div>
						</details>
					{:else if p.type === 'text' && p.text && !p.hidden}
						<StreamingText
							text={p.text}
							animate={fresh !== undefined}
							start={p === m.parts.find((x) => x.type === 'text') ? (fresh ?? 0) : 0}
						/>
					{:else if p.type === 'tool_call' && p.name === 'delegate_task'}
						{@render subagent(p)}
					{:else if p.type === 'tool_call'}
						{@render toolLine(p)}
					{/if}
				{/each}
				{#if answerEnd.has(m.id) && !(conv.busy && m === visible.at(-1))}
					<div class="flex items-center gap-0.5 text-muted-foreground">
						<MessageTime at={m.createdAt} class="mr-1" />
						<div class="msg-actions flex min-w-0 items-center gap-0.5">
						{@render act(t('Copy'), Copy, () => copy(answer))}
						{#if editable}{@render act(t('chat.retry'), RotateCw, () => retry(m), !canAct)}{/if}
						{#if m.model}<span class="ml-1 min-w-0 truncate text-[11px]">
								{shortModel(m.model)}
							</span>{/if}
						</div>
					</div>
				{/if}
			</ContextMenu.Trigger>
			<ContextMenu.Content class="w-52">
				<ContextMenu.Item disabled={!answer} onclick={() => copy(answer)}>
					<Copy />{t('Copy')}
				</ContextMenu.Item>
				{#if editable}
					<ContextMenu.Item disabled={!canAct} onclick={() => retry(m)}>
						<RotateCw />{t('chat.retry')}
					</ContextMenu.Item>
				{/if}
			</ContextMenu.Content>
		</ContextMenu.Root>
	{/if}
{/snippet}

{#snippet act(label: string, Icon: typeof Copy, run: () => void, disabled = false)}
	<Tip text={label}>
		{#snippet trigger(tip)}<button
				{...tip}
				type="button"
				class="touch-area relative grid size-7 place-items-center rounded-md hover:bg-accent hover:text-foreground disabled:pointer-events-none disabled:opacity-40"
				aria-label={label}
				{disabled}
				onclick={run}
			>
				<Icon class="size-3.5" />
			</button>{/snippet}
	</Tip>
{/snippet}

<aside class="flex h-full min-h-0 min-w-0 flex-col overflow-hidden bg-card">
	<header class="flex h-12 shrink-0 items-center gap-2 border-b px-3">
		<span class="grid size-6 place-items-center rounded-md bg-agent-soft">
			{#if view === 'room'}<MessagesSquare class="size-3.5 text-agent" />{:else}<Sparkles
					class="size-3.5 text-agent"
				/>{/if}
		</span>
		<ToggleGroup.Root
			type="single"
			size="sm"
			value={view}
			onValueChange={(v) => v && (view = v as 'assistant' | 'room')}
			aria-label={t('chat.view')}
		>
			<ToggleGroup.Item value="assistant" class="px-2.5 text-[13px]">
				{t('Assistant')}
			</ToggleGroup.Item>
			<ToggleGroup.Item value="room" class="px-2.5 text-[13px]"
				>{t(workflowId ? 'Room' : 'Rooms')}</ToggleGroup.Item
			>
		</ToggleGroup.Root>
		<div class="flex-1"></div>
		{#if onhide}
			<Tip text={t('Close')}>
				{#snippet trigger(tip)}<button
						{...tip}
						class="grid size-7 place-items-center rounded-md text-muted-foreground hover:bg-accent pointer-coarse:size-10"
						onclick={onhide}
						aria-label={t('Close')}
					>
						<X class="size-4" />
					</button>{/snippet}
			</Tip>
		{/if}
		{#if view === 'assistant'}
			<DropdownMenu.Root>
				<DropdownMenu.Trigger
					class="grid size-7 place-items-center rounded-md text-muted-foreground hover:bg-accent pointer-coarse:size-10"
					aria-label={t('More')}
				>
					<MoreHorizontal class="size-4" />
				</DropdownMenu.Trigger>
				<DropdownMenu.Content align="end" class="w-60">
					<DropdownMenu.Item disabled={conv.busy || !editable || !visible.length} onclick={compact}>
						<Layers class="size-4" />{t('chat.compact')}
					</DropdownMenu.Item>
					<DropdownMenu.Item
						disabled={conv.busy || !editable || !visible.length}
						onclick={clearConversation}
					>
						<Trash2 class="size-4" />{t('Clear conversation')}
					</DropdownMenu.Item>
					{#if session.providers.length}
						<DropdownMenu.Separator />
						<DropdownMenu.Label class="text-xs font-normal text-muted-foreground">
							{t('Subagents')}
						</DropdownMenu.Label>
						{#each roles as role}
							{@const pick = session.providers.find(
								(x) => x.id === conv.subagentModels[role]?.providerId
							)}
							{@const Icon = roleIcon[role]}
							<DropdownMenu.Sub>
								<DropdownMenu.SubTrigger>
									<Icon class="size-4 text-muted-foreground" />
									<span class="flex-1">{t('role.' + role)}</span>
									<span class="max-w-24 truncate text-xs text-muted-foreground">
										{pick?.name ?? t('Same as assistant')}
									</span>
								</DropdownMenu.SubTrigger>
								<DropdownMenu.SubContent class="w-56">
									<DropdownMenu.Label class="text-xs font-normal text-pretty text-muted-foreground">
										{t('role.' + role + '.d')}
									</DropdownMenu.Label>
									<DropdownMenu.Item onclick={() => setSubagent(role, '')}>
										<span class="flex-1">{t('Same as assistant')}</span>{#if !pick}<Check
												class="size-4"
											/>{/if}
									</DropdownMenu.Item>
									{#each groupProviders(session.providers) as g (g.access)}
										<DropdownMenu.Label class="text-xs font-normal text-muted-foreground">
											{t(g.title)}
										</DropdownMenu.Label>
										{#each g.items as p (p.id)}
											<DropdownMenu.Item
												onclick={() => setSubagent(role, p.id)}
												disabled={p.installed === false}
											>
												<span class="flex-1 truncate">
													{p.name}<span class="ml-1.5 text-xs text-muted-foreground">
														{p.defaultModel}
													</span>
												</span>
												{#if pick?.id === p.id}<Check class="size-4" />{/if}
											</DropdownMenu.Item>
										{/each}
									{/each}
								</DropdownMenu.SubContent>
							</DropdownMenu.Sub>
						{/each}
					{/if}
					<DropdownMenu.Separator />
					<DropdownMenu.Item onclick={() => (location.href = providersLink)}>
						<Settings2 class="size-4" />{t('AI providers')}
					</DropdownMenu.Item>
				</DropdownMenu.Content>
			</DropdownMenu.Root>
		{/if}
	</header>

	{#if view === 'room'}
		<div class="min-h-0 flex-1">
			{#if workflowId}<WorkflowRoom {workflowId} />{:else}<DockRooms />{/if}
		</div>
	{:else}
		<div class="relative flex min-h-0 flex-1 flex-col">
			<div
				{@attach chat.attach}
				class="min-h-0 flex-1 scrollbar-thin overflow-x-hidden overflow-y-auto px-4 py-4"
			>
				<div class="flex min-w-0 flex-col gap-4 [overflow-wrap:anywhere]">
					{#if !visible.length && !conv.busy && !session.providers.length}
						<!-- No AI yet: say what a provider is and where to get one; the
						     box below stays shut until there is one to answer. -->
						<div class="mt-2 grid justify-items-center gap-3">
							<Mascot pose="thinking" class="w-16" />
							<div class="w-full rounded-lg border bg-muted/40 p-3 text-[12.5px]">
								<div class="flex items-center gap-1.5 font-medium">
									<Plug class="size-3.5 text-agent" />{t('agent.setup.title')}
								</div>
								<p class="mt-1 text-pretty text-muted-foreground">{t('agent.setup.what')}</p>
								<p class="mt-2.5 font-medium">{t('agent.setup.where')}</p>
								<ul class="mt-1 grid gap-1 text-muted-foreground">
									{#each providerHelp as h (h.kind)}
										<li class="flex items-start gap-2">
											<ProviderIcon kind={h.kind} class="mt-0.5 size-3.5 shrink-0" />
											<span class="text-pretty"
												><span class="font-medium text-foreground">{h.name}</span>: {t(h.note)}</span
											>
										</li>
									{/each}
								</ul>
								{#if can('workspace')}
									<Button size="sm" class="mt-3" href={providersLink}>
										<Plug data-icon="inline-start" />{t('Connect an AI provider')}
									</Button>
								{:else}
									<p class="mt-2.5 text-pretty">{t('welcome.agent.missing.member')}</p>
								{/if}
							</div>
						</div>
					{:else if !visible.length && !conv.busy}
						<div class="mt-6 grid justify-items-center gap-3">
							<Mascot pose="thinking" class="w-24" />
							<p class="text-center text-[13px] text-balance text-muted-foreground">
								{t(workflowId ? 'chat.empty' : 'chat.empty.workspace')}
							</p>
						</div>
					{/if}
					{#each visible as m, i (m.id)}
						{#if newDay(visible, i)}<DaySeparator at={m.createdAt} />{/if}
						{@render message(m)}
					{/each}

					{#if conv.busy}
						<div class="grid gap-1.5">
							{#if conv.thinking && !conv.streamText}
								<div
									class="line-clamp-3 border-l-2 border-agent/40 pl-3 text-[12.5px] text-muted-foreground italic"
								>
									{conv.thinking.slice(-400)}
								</div>
							{/if}
							{#if conv.streamText}
								<StreamingText text={conv.streamText} onprogress={(n) => (conv.streamShown = n)} />
							{/if}
							{#each conv.tools.filter((x) => (x.status === 'running' || x.status === 'preparing') && !persistedCalls.has(x.id)) as tool}
								{@render toolLine({ type: 'tool_call', name: tool.name, id: tool.id }, tool.status)}
							{/each}
							{#if conv.retry}
								{@const left = Math.max(0, Math.ceil((conv.retry.until - now) / 1000))}
								<div class="flex items-start gap-2 text-[12.5px] text-warning" role="status">
									<RotateCw class="mt-0.5 size-3.5 shrink-0 {left ? '' : 'animate-spin'}" />
									<span>
										{t('retry.' + conv.retry.reason)}
										{#if conv.retry.reason !== 'context'}
											{left
												? t('retry.wait', { s: left, n: conv.retry.attempt, max: conv.retry.max })
												: t('retry.now', { n: conv.retry.attempt, max: conv.retry.max })}
										{/if}
									</span>
								</div>
							{:else if !conv.pending.length}
								<div class="flex items-center gap-2 text-[12.5px] text-agent-foreground">
									<span class="agent-breathe size-2 rounded-full bg-agent"></span>{conv.compacting
										? t('chat.compacting')
										: conv.checking
											? t('chat.checking')
											: conv.thinking && !conv.streamText
												? t('Thinking')
												: t('Working')}…
								</div>
							{/if}
						</div>
					{/if}

					{#if conv.pending.length}
						<!-- busy, but nothing happens until someone answers -->
						<div class="flex items-center gap-2 text-[12.5px] font-medium text-warning" role="status">
							<MessageCircleQuestion class="size-3.5 shrink-0" />{t('agent.waiting')}
						</div>
					{/if}
					{#each conv.pending as it (it.id)}
						<InteractionCard {it} />
					{/each}

					{#if conv.agentError}
						<div
							class="rounded-lg border border-destructive/30 bg-destructive/5 px-3 py-2 text-[12.5px] text-destructive"
						>
							{#if conv.agentWhy}
								<p class="font-medium">{t('provider.fail.' + conv.agentWhy)}</p>
								<p class="mt-1 text-[11.5px] break-words opacity-80">{conv.agentError}</p>
							{:else}
								{conv.agentError}
							{/if}
						</div>
					{/if}
				</div>
			</div>
			<ScrollToBottom {chat} />
		</div>

		{#if editable}
			<div class="shrink-0 p-3 pt-0">
				<div class="rounded-xl border bg-background transition-colors focus-within:border-agent/60">
					<textarea
						bind:value={text}
						onkeydown={onKey}
						disabled={!session.providers.length}
						rows="3"
						class="block max-h-48 min-h-[72px] w-full resize-none border-0 bg-transparent px-3 pt-2.5 text-[13.5px] placeholder:text-muted-foreground focus:ring-0"
						placeholder={t(session.providers.length ? 'chat.placeholder' : 'agent.setup.placeholder')}
						aria-label={t('chat.placeholder')}></textarea>
					<div class="flex items-center justify-end px-2 pb-2">
						{#if conv.busy}
							<Button
								size="icon-sm"
								variant="secondary"
								class="shrink-0 rounded-full"
								onclick={() => conv.stopAgent()}
								aria-label={t('Stop')}
							>
								<Square class="size-3 fill-current" />
							</Button>
						{:else}
							<Button
								size="icon-sm"
								class="shrink-0 rounded-full"
								disabled={!text.trim() || !session.providers.length}
								onclick={() => submit()}
								aria-label={t('Send')}
							>
								<ArrowUp />
							</Button>
						{/if}
					</div>
				</div>
				<!-- below the box: model and reasoning, mode, context -->
				<div
					class="@container mt-1.5 flex min-w-0 items-center gap-0.5 text-xs text-muted-foreground"
				>
					<button
						type="button"
						class="touch-area relative flex h-7 min-w-0 items-center gap-1 rounded-md px-1.5 hover:bg-accent hover:text-foreground"
						aria-label={t('Model')}
						onclick={() =>
							session.providers.length ? openModels() : (location.href = providersLink)}
					>
						{#if provider}<ProviderIcon kind={provider.kind} class="size-3.5" />{/if}
						<span class="min-w-0 truncate font-medium text-foreground/80">
							{shortModel(conv.model || provider?.defaultModel || '') ||
								provider?.name ||
								t('No AI provider configured')}
						</span>
						<ChevronDown class="size-3 shrink-0" />
					</button>
					{#if session.providers.length}
						<DropdownMenu.Root>
							<DropdownMenu.Trigger
								class="touch-area relative flex h-7 shrink-0 items-center gap-1 rounded-md px-1.5 hover:bg-accent hover:text-foreground"
								aria-label={t('chat.effort') + ': ' + t('effort.' + (conv.effort || 'default'))}
							>
								<Brain class="size-3.5" /><span class="hidden @[19rem]:inline">
									{t('effort.' + (conv.effort || 'default'))}
								</span>
								<ChevronDown class="size-3" />
							</DropdownMenu.Trigger>
							<DropdownMenu.Content align="start" side="top" class="w-72">
								<DropdownMenu.Label class="grid gap-0.5">
									{t('chat.effort')}
									<span class="text-xs font-normal text-pretty text-muted-foreground">
										{t('chat.effort.d')}
									</span>
								</DropdownMenu.Label>
								{#each efforts as e (e)}
									<DropdownMenu.Item class="items-start" onclick={() => setEffort(e)}>
										<span class="grid flex-1 gap-0.5">
											<span class="font-medium">{t('effort.' + (e || 'default'))}</span>
											<span class="text-xs text-pretty text-muted-foreground">
												{t('effort.' + (e || 'default') + '.d')}
											</span>
										</span>
										{#if conv.effort === e}<Check class="mt-0.5 size-4" />{/if}
									</DropdownMenu.Item>
								{/each}
							</DropdownMenu.Content>
						</DropdownMenu.Root>
					{/if}
					<DropdownMenu.Root>
						{@const ModeIcon = modeIcons[conv.mode]}
						<DropdownMenu.Trigger
							class="touch-area relative flex h-7 shrink-0 items-center gap-1 rounded-md px-1.5 hover:bg-accent hover:text-foreground"
							aria-label={t('Mode') + ': ' + t('mode.' + conv.mode)}
						>
							<ModeIcon class="size-3.5" /><span class="hidden @[15rem]:inline">
								{t('mode.' + conv.mode)}
							</span>
							<ChevronDown class="size-3" />
						</DropdownMenu.Trigger>
						<DropdownMenu.Content align="start" side="top" class="w-64">
							{#each modes as m (m)}
								{@const Icon = modeIcons[m]}
								<DropdownMenu.Item onclick={() => setMode(m)} class="items-start">
									<Icon class="mt-0.5 size-4" />
									<span class="grid flex-1 gap-0.5">
										<span>{t('mode.' + m)}</span>
										<span class="text-xs text-pretty text-muted-foreground">
											{t('mode.' + m + '.d')}
										</span>
									</span>
									{#if conv.mode === m}<Check class="mt-0.5 size-4" />{/if}
								</DropdownMenu.Item>
							{/each}
						</DropdownMenu.Content>
					</DropdownMenu.Root>
					<div class="flex-1"></div>
					<ContextMeter onCompact={compact} />
				</div>
			</div>
		{/if}
	{/if}
</aside>
