<script lang="ts">
	// The message box of a room: @ suggests the agents, the people and @all
	// (Popover + Command, driven from the keyboard of the box itself), a
	// "Reply to" strip, and Send, Stop and "Comment on proposals".
	import Tip from '#lib/components/Tip.svelte';
	import { tick } from 'svelte';
	import {
		ArrowUp,
		Square,
		MessagesSquare,
		X,
		Bot,
		User,
		Users,
		CornerDownRight,
		ClipboardList
	} from '@lucide/svelte';
	import * as Popover from '#lib/components/ui/popover/index.js';
	import * as Command from '#lib/components/ui/command/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { RoomMessage, RoomParticipant } from '#lib/types.js';
	import { personHandles, typingMention } from './mentions.js';
	import type { Person } from './room.svelte.js';

	let {
		agents,
		people,
		replyTo,
		busy,
		plainCalls,
		canComment,
		onsend,
		onstop,
		oncomment,
		oncancelreply,
		ondelegate,
		compact = false
	}: {
		agents: RoomParticipant[];
		people: Person[];
		replyTo: RoomMessage | null;
		busy: boolean;
		plainCalls: 'everyone' | 'nobody';
		canComment: boolean;
		onsend: (text: string) => Promise<boolean>;
		onstop: () => void;
		oncomment: () => void;
		oncancelreply: () => void;
		/** a workflow room: the text becomes a task for one agent */
		ondelegate?: (text: string) => void;
		/** a narrow panel: the hint shows only when replying */
		compact?: boolean;
	} = $props();

	let text = $state('');
	let box: HTMLTextAreaElement | undefined = $state();
	let anchor: HTMLDivElement | undefined = $state();
	let sending = $state(false);

	type Suggestion = {
		value: string;
		insert: string;
		label: string;
		hint: string;
		kind: 'agent' | 'person' | 'all';
	};
	let typing = $state<{ start: number; query: string } | null>(null);
	let selected = $state('');
	const suggestions = $derived.by((): Suggestion[] => {
		if (!typing) return [];
		const q = typing.query.toLowerCase();
		const out: Suggestion[] = [];
		if ('all'.startsWith(q) || 'todos'.startsWith(q))
			out.push({
				value: 'all',
				insert: 'all',
				label: '@all',
				hint: t('room.mention.all'),
				kind: 'all'
			});
		for (const a of agents)
			if (a.name.toLowerCase().startsWith(q))
				out.push({
					value: 'a:' + a.id,
					insert: a.name,
					label: '@' + a.name,
					hint: a.model || t('Agent'),
					kind: 'agent'
				});
		for (const p of people) {
			const handle = personHandles(p.name)[0];
			if (handle && personHandles(p.name).some((h) => h.toLowerCase().startsWith(q)))
				out.push({
					value: 'p:' + p.id,
					insert: handle,
					label: p.name,
					hint: t('room.mention.person'),
					kind: 'person'
				});
		}
		return out.slice(0, 8);
	});
	const open = $derived(!!typing && suggestions.length > 0);
	$effect(() => {
		if (open && !suggestions.some((s) => s.value === selected))
			selected = suggestions[0]?.value ?? '';
	});

	function track() {
		if (!box) return;
		typing =
			box.selectionStart === box.selectionEnd ? typingMention(text, box.selectionStart ?? 0) : null;
	}
	async function pick(s: Suggestion) {
		if (!typing || !box) return;
		const end = typing.start + 1 + typing.query.length;
		text = text.slice(0, typing.start) + '@' + s.insert + ' ' + text.slice(end);
		const caret = typing.start + s.insert.length + 2;
		typing = null;
		await tick();
		box.focus();
		box.setSelectionRange(caret, caret);
	}
	async function send() {
		const v = text.trim();
		if (!v || sending) return;
		sending = true;
		try {
			if (await onsend(v)) text = '';
		} finally {
			sending = false;
		}
	}
	function key(e: KeyboardEvent) {
		if (open) {
			const i = suggestions.findIndex((s) => s.value === selected);
			if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
				e.preventDefault();
				const n = suggestions.length;
				selected = suggestions[(i + (e.key === 'ArrowDown' ? 1 : n - 1)) % n].value;
				return;
			}
			if (e.key === 'Enter' || e.key === 'Tab') {
				e.preventDefault();
				const s = suggestions[i] ?? suggestions[0];
				if (s) pick(s);
				return;
			}
			if (e.key === 'Escape') {
				e.preventDefault();
				typing = null;
				return;
			}
		}
		if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
			e.preventDefault();
			send();
		}
	}
	export function focus() {
		box?.focus();
	}
	const hint = $derived(
		replyTo
			? replyTo.authorKind === 'agent'
				? t('room.hint.reply', { name: replyTo.authorName })
				: t('room.hint.plain.' + plainCalls)
			: t('room.hint.plain.' + plainCalls)
	);
</script>

<div class="@container flex flex-col gap-1.5">
	{#if replyTo}
		<div
			class="flex min-w-0 items-center gap-2 rounded-md border bg-muted/50 px-2.5 py-1.5 text-[12.5px]"
		>
			<CornerDownRight class="size-3.5 shrink-0 text-muted-foreground" />
			<span class="min-w-0 flex-1 truncate">
				<span class="font-medium">
					{t('Reply to')}
					{replyTo.authorKind === 'agent' ? '@' : ''}{replyTo.authorName}:
				</span>
				<span class="text-muted-foreground">{replyTo.text}</span>
			</span>
			<Button variant="ghost" size="icon-sm" aria-label={t('Cancel')} onclick={oncancelreply}>
				<X />
			</Button>
		</div>
	{/if}
	<div
		bind:this={anchor}
		class="rounded-xl border bg-background focus-within:ring-2 focus-within:ring-ring/40"
	>
		<textarea
			bind:this={box}
			bind:value={text}
			oninput={track}
			onclick={track}
			onkeyup={(e) => {
				if (e.key.startsWith('Arrow') && !open) track();
			}}
			onkeydown={key}
			onblur={() => setTimeout(() => (typing = null), 150)}
			rows="2"
			placeholder={t('room.placeholder')}
			aria-label={t('Message')}
			class="block max-h-48 min-h-[56px] w-full resize-none border-0 bg-transparent px-3 pt-2.5 text-[13.5px] outline-none focus:ring-0 max-md:text-base"
		></textarea>
		<div class="flex flex-wrap items-center gap-2 px-2 pb-2">
			{#if !compact || replyTo}
				<span class="min-w-0 flex-1 pl-1 text-[11.5px] text-pretty text-muted-foreground @max-[30rem]:basis-full">
					{hint}
				</span>
			{:else}
				<span class="flex-1"></span>
			{/if}
			<Tip text={t('room.comment.d')}>
				{#snippet trigger(tip)}<Button
						{...tip}
						size="sm"
						variant="outline"
						disabled={busy || !canComment}
						onclick={oncomment}
					>
						<MessagesSquare data-icon="inline-start" /><span class="@max-[30rem]:sr-only">
							{t('Comment on proposals')}
						</span>
					</Button>{/snippet}
			</Tip>
			{#if ondelegate}
				<Tip text={t('room.delegate.d')}>
					{#snippet trigger(tip)}<Button
							{...tip}
							size="sm"
							variant="outline"
							disabled={!text.trim()}
							onclick={() => {
								// the text moves into the task dialog's scope
								ondelegate?.(text.trim());
								text = '';
							}}
						>
							<ClipboardList data-icon="inline-start" /><span class="@max-[30rem]:sr-only">
								{t('Delegate')}
							</span>
						</Button>{/snippet}
				</Tip>
			{/if}
			{#if busy}
				<Button size="sm" variant="secondary" onclick={onstop}>
					<Square data-icon="inline-start" /><span class="@max-[30rem]:sr-only">{t('Stop')}</span>
				</Button>
			{/if}
			<Button
				size="icon-sm"
				aria-label={t('Send')}
				disabled={!text.trim() || sending}
				onclick={send}
			>
				<ArrowUp />
			</Button>
		</div>
	</div>
</div>

<Popover.Root {open}>
	<Popover.Content
		customAnchor={anchor}
		side="top"
		align="start"
		trapFocus={false}
		onOpenAutoFocus={(e) => e.preventDefault()}
		onCloseAutoFocus={(e) => e.preventDefault()}
		onInteractOutside={() => (typing = null)}
		class="w-72 p-0"
	>
		<Command.Root shouldFilter={false} bind:value={selected} label={t('Mention')}>
			<Command.List>
				<Command.Group heading={t('Mention')}>
					{#each suggestions as s (s.value)}
						<Command.Item
							value={s.value}
							onSelect={() => pick(s)}
							onmousedown={(e: MouseEvent) => e.preventDefault()}
						>
							{#if s.kind === 'agent'}<Bot />{:else if s.kind === 'person'}<User />{:else}<Users
								/>{/if}
							<span class="min-w-0 flex-1 truncate">{s.label}</span>
							<span class="max-w-28 truncate text-xs text-muted-foreground">{s.hint}</span>
						</Command.Item>
					{/each}
				</Command.Group>
			</Command.List>
		</Command.Root>
	</Popover.Content>
</Popover.Root>
