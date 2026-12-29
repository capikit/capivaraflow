<script lang="ts">
	// One line of a room: who wrote it (a person, or an agent with its model
	// and state), the text, what it replies to, and what can be done with it.
	import { copyText } from '#lib/copy.js';
	import ProviderIcon from '#lib/components/ProviderIcon.svelte';
	import Tip from '#lib/components/Tip.svelte';
	import {
		Copy,
		Reply,
		Pin,
		PinOff,
		ClipboardList,
		RotateCw,
		CircleAlert,
		CircleStop,
		CornerDownRight
	} from '@lucide/svelte';
	import * as ContextMenu from '#lib/components/ui/context-menu/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import StreamingText from '#lib/editor/StreamingText.svelte';
	import { t, i18n } from '#lib/i18n/index.svelte.js';
	import MessageTime from '#lib/components/MessageTime.svelte';
	import { cn } from '#lib/utils.js';
	import type { RoomMessage, RoomTask } from '#lib/types.js';
	import { mentionParts } from './mentions.js';

	let {
		m,
		live,
		quoted,
		task,
		names,
		canPost,
		busy,
		onreply,
		ondecision,
		ontask,
		onretry
	}: {
		m: RoomMessage;
		/** text streamed so far while the agent writes */
		live?: string;
		quoted?: RoomMessage;
		task?: RoomTask;
		/** names that @mentions may point to (agents and people) */
		names: string[];
		canPost: boolean;
		busy: boolean;
		onreply: (m: RoomMessage) => void;
		ondecision: (m: RoomMessage) => void;
		/** none in a workflow room: its agents act from the conversation */
		ontask?: (m: RoomMessage) => void;
		onretry: (m: RoomMessage) => void;
	} = $props();

	const agent = $derived(m.authorKind === 'agent');
	const count = (n = 0) => n.toLocaleString(i18n.locale);
	const text = $derived(m.state === 'thinking' ? (live ?? '') : m.text);
	const initials = $derived(
		m.authorName
			.split(/\s+/)
			.map((s) => s[0])
			.slice(0, 2)
			.join('')
			.toUpperCase()
	);
	const failed = $derived(m.state === 'failed' || m.state === 'stopped');
	const finished = $derived(!agent || m.state === 'answered');
	const copy = () => copyText(m.text);
	function shortModel(s: string) {
		return s.replace(/\.gguf$/i, '').replace(/[-_](ud[-_])?(i?q\d|f16|bf16|fp8)[\w.-]*$/i, '');
	}
</script>

{#snippet act(label: string, Icon: typeof Copy, run: () => void, disabled = false)}
	<Tip text={label}>
		{#snippet trigger(tip)}<button
				{...tip}
				type="button"
				class="grid size-7 place-items-center rounded-md [@media(hover:none)]:size-10 hover:bg-accent hover:text-foreground disabled:pointer-events-none disabled:opacity-40"
				aria-label={label}
				{disabled}
				onclick={run}
			>
				<Icon class="size-3.5" />
			</button>{/snippet}
	</Tip>
{/snippet}

<ContextMenu.Root>
	<ContextMenu.Trigger
		class="group/msg relative flex min-w-0 gap-2.5 rounded-md py-1 hover:bg-muted/40"
		data-message={m.id}
	>
		<span
			class={cn(
				'mt-0.5 grid size-7 shrink-0 place-items-center rounded-full text-[11px] font-semibold',
				agent ? 'bg-agent-soft text-agent' : 'bg-muted text-muted-foreground'
			)}
			aria-hidden="true"
		>
			{#if agent}<ProviderIcon kind={m.provider} class="size-3.5" />{:else}{initials}{/if}
		</span>
		<div class="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)] gap-1">
			<div class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5 text-[12.5px]">
				<span class="font-semibold text-foreground">
					{agent ? '@' + m.authorName : m.authorName}
				</span>
				{#if agent && m.model}<span class="min-w-0 truncate text-muted-foreground">
						{shortModel(m.model)}
					</span>{/if}
				{#if agent && m.state === 'thinking'}
					<Badge variant="secondary"><Spinner />{t('Thinking')}</Badge>
				{:else if m.state === 'failed'}
					<Badge variant="destructive"><CircleAlert />{t('Failed')}</Badge>
				{:else if m.state === 'stopped'}
					<Badge variant="outline"><CircleStop />{t('Stopped')}</Badge>
				{/if}
				{#if m.kind === 'comment'}<Badge variant="outline">{t('Comment')}</Badge>{/if}
				{#if m.kind === 'task'}<Badge variant="outline">
						<ClipboardList />{t('Task result')}
					</Badge>{/if}
				{#if m.decision}<Badge><Pin />{t('Decision')}</Badge>{/if}
				{#if task && m.kind !== 'task'}<Badge variant="secondary">
						<ClipboardList />{t('task.' + task.state)}
					</Badge>{/if}
				<MessageTime at={m.createdAt} class="text-muted-foreground" />
				{#if agent && (m.inputTokens || m.outputTokens)}
					<Tip text={t('room.tokens.of', { in: count(m.inputTokens), out: count(m.outputTokens) })}>
						{#snippet trigger(tip)}<span {...tip} class="text-muted-foreground">
								{t('room.tokens', { n: count((m.inputTokens ?? 0) + (m.outputTokens ?? 0)) })}
							</span>{/snippet}
					</Tip>
				{/if}
			</div>
			{#if quoted}
				<div
					class="flex min-w-0 items-start gap-1.5 border-l-2 pl-2 text-[12.5px] text-muted-foreground"
				>
					<CornerDownRight class="mt-0.5 size-3 shrink-0" />
					<span class="line-clamp-2 min-w-0">
						<span class="font-medium">
							{quoted.authorKind === 'agent' ? '@' : ''}{quoted.authorName}:
						</span>
						{quoted.text}
					</span>
				</div>
			{/if}
			{#if agent}
				{#if text}
					<StreamingText {text} animate={m.state === 'thinking'} />
				{:else if m.state === 'thinking'}
					<span class="text-[13px] text-muted-foreground">{t('room.thinking')}</span>
				{/if}
				{#if m.error}<p class="text-[12.5px] text-pretty text-destructive">{m.error}</p>{/if}
			{:else}
				<p class="text-[13.5px] leading-relaxed break-words whitespace-pre-wrap">
					{#each mentionParts(m.text, names) as part}{#if part.mention}<span
								class="rounded bg-agent-soft px-0.5 font-medium text-agent"
							>
								{part.text}
							</span>{:else}{part.text}{/if}{/each}
				</p>
			{/if}
			<!-- Floating over the message on hover or focus, so it takes no room;
			     always in the flow on touch screens, which have no hover. -->
			<div
				class="absolute -top-3 right-1 z-10 hidden items-center gap-0.5 rounded-md border bg-popover p-0.5 text-muted-foreground shadow-sm group-focus-within/msg:flex group-hover/msg:flex [@media(hover:none)]:static [@media(hover:none)]:flex [@media(hover:none)]:border-0 [@media(hover:none)]:bg-transparent [@media(hover:none)]:p-0 [@media(hover:none)]:shadow-none"
			>
				{@render act(t('Copy'), Copy, copy, !m.text)}
				{#if canPost}
					{@render act(t('Reply to'), Reply, () => onreply(m), !finished)}
					{@render act(
						m.decision ? t('Unmark decision') : t('Mark as decision'),
						m.decision ? PinOff : Pin,
						() => ondecision(m),
						!finished
					)}
					{#if ontask}{@render act(t('Assign task'), ClipboardList, () => ontask?.(m), !finished)}{/if}
					{#if agent && failed && m.kind !== 'task'}{@render act(
							t('Retry'),
							RotateCw,
							() => onretry(m),
							busy
						)}{/if}
				{/if}
			</div>
		</div>
	</ContextMenu.Trigger>
	<ContextMenu.Content class="w-52">
		<ContextMenu.Group>
			<ContextMenu.Item disabled={!m.text} onclick={copy}><Copy />{t('Copy')}</ContextMenu.Item>
			{#if canPost}
				<ContextMenu.Item disabled={!finished} onclick={() => onreply(m)}>
					<Reply />{t('Reply to')}
				</ContextMenu.Item>
				<ContextMenu.Item disabled={!finished} onclick={() => ondecision(m)}>
					{#if m.decision}<PinOff />{t('Unmark decision')}{:else}<Pin />{t('Mark as decision')}{/if}
				</ContextMenu.Item>
				{#if ontask}
					<ContextMenu.Item disabled={!finished} onclick={() => ontask?.(m)}>
						<ClipboardList />{t('Assign task')}
					</ContextMenu.Item>
				{/if}
				{#if agent && failed && m.kind !== 'task'}
					<ContextMenu.Item disabled={busy} onclick={() => onretry(m)}>
						<RotateCw />{t('Retry')}
					</ContextMenu.Item>
				{/if}
			{/if}
		</ContextMenu.Group>
	</ContextMenu.Content>
</ContextMenu.Root>
