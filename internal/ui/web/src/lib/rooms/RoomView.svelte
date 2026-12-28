<script lang="ts">
	// The body of a room: who is in it, its decisions and tasks, the
	// messages and the composer. The Rooms page and the workflow editor's
	// panel both show it; they load the room (RoomState) and give the title.
	import ProviderIcon from '#lib/components/ProviderIcon.svelte';
	import { providerKind } from '#lib/provider-kind.js';
	import { untrack, type Snippet } from 'svelte';
	import { toast } from 'svelte-sonner';
	import {
		Bot,
		Users,
		Pin,
		ClipboardList,
		ShieldAlert,
		Globe,
		Server,
		ChevronDown,
		MessagesSquare,
		Check,
		X
	} from '@lucide/svelte';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Collapsible from '#lib/components/ui/collapsible/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import { api, ApiError } from '#lib/api.js';
	import { session, wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { newDay } from '#lib/i18n/chatTime.js';
	import DaySeparator from '#lib/components/DaySeparator.svelte';
	import { StickToBottom } from '#lib/chat/stick-to-bottom.svelte.js';
	import ScrollToBottom from '#lib/chat/ScrollToBottom.svelte';
	import { cn } from '#lib/utils.js';
	import type { Interaction, RoomMessage } from '#lib/types.js';
	import type { RoomState } from './room.svelte.js';
	import { personHandles } from './mentions.js';
	import RoomMessageItem from './RoomMessageItem.svelte';
	import RoomComposer from './RoomComposer.svelte';
	import ParticipantsDialog from './ParticipantsDialog.svelte';
	import TaskDialog from './TaskDialog.svelte';
	import Tip from '#lib/components/Tip.svelte';
	import { dock } from '#lib/assistant/dock.svelte.js';

	let {
		rs,
		agentsOpen = $bindable(false),
		embedded = false,
		title,
		actions,
		approval
	}: {
		rs: RoomState;
		agentsOpen?: boolean;
		/** shown in a side panel: narrower, no page frame */
		embedded?: boolean;
		title?: Snippet;
		actions?: Snippet;
		/** how a task's pending approval is shown (default: a plain card) */
		approval?: Snippet<[Interaction]>;
	} = $props();

	let taskOpen = $state(false);
	let taskFrom = $state<RoomMessage | null>(null);
	let taskScope = $state('');
	let replyTo = $state<RoomMessage | null>(null);
	let agreed = $state(false);
	const chat = new StickToBottom();
	// The assistant's round button stays over what is at the bottom of the room.
	let bottom = $state(0);
	$effect(() => {
		if (embedded) return;
		dock.above = `calc(var(--lift) + ${bottom}px)`;
		return () => (dock.above = '');
	});
	// On a phone (or in a side panel) the strips start closed, so the
	// messages keep the space.
	const wide =
		untrack(() => !embedded) && typeof window !== 'undefined' && window.innerWidth >= 640;
	let decisionsOpen = $state(wide);
	let tasksOpen = $state(wide);

	const byId = $derived(new Map(rs.messages.map((m) => [m.id, m])));
	const names = $derived([
		...rs.participants.map((p) => p.name),
		...rs.people.flatMap((p) => personHandles(p.name))
	]);
	const taskOf = $derived(
		new Map(rs.tasks.filter((x) => x.messageId).map((x) => [x.messageId!, x]))
	);
	const agentName = (id: string) =>
		rs.participants.find((p) => p.id === id)?.name ?? t('Removed agent');
	const answered = $derived(
		rs.messages.some((m) => m.authorKind === 'agent' && m.state === 'answered')
	);

	function fail(err: unknown) {
		if (err instanceof ApiError && err.code === 'acknowledge') {
			toast.error(t('room.providers.first'));
			return;
		}
		toast.error(err instanceof ApiError ? err.message : t('error.generic'));
	}
	async function send(text: string): Promise<boolean> {
		try {
			chat.toBottom(false);
			await api.post(rs.path('/messages'), {
				text,
				replyTo: replyTo?.id ?? '',
				acknowledge: agreed
			});
			replyTo = null;
			return true;
		} catch (err) {
			fail(err);
			return false;
		}
	}
	async function comment() {
		try {
			chat.toBottom(false);
			await api.post(rs.path('/comment'), { acknowledge: agreed });
		} catch (err) {
			fail(err);
		}
	}
	async function stopRound() {
		await api.post(rs.path('/stop')).catch(fail);
	}
	async function retry(m: RoomMessage) {
		await api.post(rs.path(`/messages/${m.id}/retry`), { acknowledge: agreed }).catch(fail);
	}
	async function decision(m: RoomMessage) {
		await api.post(rs.path(`/messages/${m.id}/decision`), { decision: !m.decision }).catch(fail);
	}
	function assign(m: RoomMessage | null) {
		taskFrom = m;
		taskScope = m?.text ?? '';
		taskOpen = true;
	}
	async function approve(id: string) {
		try {
			await api.post(rs.path(`/tasks/${id}/approve`));
		} catch (err) {
			fail(err);
		}
	}
	// Approvals of a running task: only the room's creator or an
	// administrator answers them (the server checks it too).
	let answers = $state<Record<string, string>>({});
	async function resolve(id: string, approved: boolean, questions?: { id: string }[]) {
		const body: Record<string, unknown> = { approved };
		if (questions)
			body.answers = Object.fromEntries(questions.map((q) => [q.id, answers[id + q.id] ?? '']));
		try {
			await api.post(wsPath(`/interactions/${id}`), body);
		} catch (err) {
			fail(err);
		}
	}
</script>

{#if rs.room}
	<div class={cn('flex h-full min-h-0 w-full flex-col', !embedded && 'mx-auto max-w-4xl')}>
		<header class="flex shrink-0 flex-col gap-2 border-b px-3 py-2.5 sm:px-5">
			<div class="flex min-w-0 items-center gap-2">
				{#if embedded}
					<!-- in the editor's side panel the workflow names the room: the
					     line holds the agents (names only) to leave room for text -->
					<div class="flex min-w-0 flex-1 flex-wrap gap-1">
						{#each rs.participants as p (p.id)}
							<Tip text={p.model || t('Agent')}>
								{#snippet trigger(tip)}<Badge {...tip} variant="outline" class="max-w-full">
										<ProviderIcon kind={providerKind(p.providerId)} />@{p.name}
									</Badge>{/snippet}
							</Tip>
						{:else}
							<span class="text-[12.5px] text-muted-foreground">{t('No agents yet')}</span>
						{/each}
					</div>
				{:else if title}{@render title()}{:else}<span
						class="min-w-0 flex-1 truncate text-[13px] font-medium"
					>
						{rs.room.name}
					</span>{/if}
				{#if rs.busy}<Badge variant="secondary">
						<Spinner /><span class={embedded ? 'sr-only' : ''}>
							{t('Answering')}
						</span>
					</Badge>{/if}
				<Button variant="outline" size="sm" onclick={() => (agentsOpen = true)}>
					<Users data-icon="inline-start" /><span class={embedded ? 'sr-only' : 'hidden sm:inline'}>
						{t('Agents')}
					</span>
				</Button>
				{@render actions?.()}
			</div>
			{#if !embedded}
				<div class="flex min-w-0 flex-wrap gap-1.5 pb-0.5">
					{#each rs.participants as p (p.id)}
						<Badge variant="outline" class="max-w-full">
							<ProviderIcon kind={providerKind(p.providerId)} />@{p.name}{#if p.model}<span
									class="truncate text-muted-foreground"
								>
									· {p.model}
								</span>{/if}
						</Badge>
					{:else}
						<span class="text-[12.5px] text-muted-foreground">{t('No agents yet')}</span>
					{/each}
				</div>
			{/if}
		</header>

		{#if rs.decisions.length}
			<Collapsible.Root
				bind:open={decisionsOpen}
				class="shrink-0 border-b bg-muted/30 px-3 sm:px-5"
			>
				<Collapsible.Trigger
					class="group flex w-full items-center gap-2 py-2 text-[12.5px] font-medium"
				>
					<Pin class="size-3.5" />{t('Decisions')} ({rs.decisions.length})
					<ChevronDown
						class="ml-auto size-3.5 transition-transform group-data-[state=closed]:-rotate-90"
					/>
				</Collapsible.Trigger>
				<Collapsible.Content>
					<ul class="flex max-h-32 flex-col gap-1 overflow-y-auto pb-2 text-[12.5px]">
						{#each rs.decisions as d (d.id)}
							<li class="line-clamp-2">
								<span class="font-medium">
									{d.authorKind === 'agent' ? '@' : ''}{d.authorName}:
								</span>
								{d.text}
							</li>
						{/each}
					</ul>
				</Collapsible.Content>
			</Collapsible.Root>
		{/if}

		{#if rs.tasks.length}
			<Collapsible.Root bind:open={tasksOpen} class="shrink-0 border-b px-3 sm:px-5">
				<Collapsible.Trigger
					class="group flex w-full items-center gap-2 py-2 text-[12.5px] font-medium"
				>
					<ClipboardList class="size-3.5" />{t('Tasks')} ({rs.tasks.length})
					<ChevronDown
						class="ml-auto size-3.5 transition-transform group-data-[state=closed]:-rotate-90"
					/>
				</Collapsible.Trigger>
				<Collapsible.Content class="flex max-h-56 flex-col gap-1.5 overflow-y-auto pb-2">
					{#each rs.tasks as task (task.id)}
						<div class="flex min-w-0 flex-wrap items-center gap-2 text-[12.5px]">
							<ClipboardList class="size-3.5 shrink-0 text-muted-foreground" />
							<span class="font-medium">@{agentName(task.assigneeId)}</span>
							<span class="min-w-0 flex-1 truncate text-muted-foreground">{task.scope}</span>
							<Badge
								variant={task.state === 'failed'
									? 'destructive'
									: task.state === 'done'
										? 'default'
										: 'secondary'}
							>
								{#if task.state === 'running'}<Spinner />{/if}{t('task.' + task.state)}
							</Badge>
							{#if task.state === 'assigned' && !task.approvedBy}
								{#if rs.canManage}
									<Button size="xs" onclick={() => approve(task.id)}>{t('Approve')}</Button>
								{:else}
									<span class="text-muted-foreground">{t('Waiting for approval')}</span>
								{/if}
							{:else if task.state === 'assigned'}
								<span class="text-muted-foreground">{t('room.task.noRun')}</span>
							{/if}
						</div>
					{/each}
				</Collapsible.Content>
			</Collapsible.Root>
		{/if}

		<div class="relative flex min-h-0 flex-1 flex-col">
			<div {@attach chat.attach} class="min-h-0 flex-1 overflow-y-auto px-3 py-3 sm:px-5">
				{#if rs.hasMore}
					<div class="flex justify-center pb-2">
						<Button variant="ghost" size="sm" onclick={() => rs.older()}>
							{t('Show older messages')}
						</Button>
					</div>
				{/if}
				{#if !rs.messages.length}
					<Empty.Root>
						<Empty.Header>
							<Empty.Media variant="icon"><MessagesSquare /></Empty.Media>
							<Empty.Title>{t('room.empty')}</Empty.Title>
							<Empty.Description>{t('room.empty.d')}</Empty.Description>
						</Empty.Header>
						{#if rs.canManage && !rs.participants.length}
							<Empty.Content>
								<Button onclick={() => (agentsOpen = true)}>
									<Bot data-icon="inline-start" />{t('Add agent')}
								</Button>
							</Empty.Content>
						{/if}
					</Empty.Root>
				{/if}
				<div class="flex flex-col">
					{#each rs.messages as m, i (m.id)}
						{@const q = m.replyTo ? byId.get(m.replyTo) : undefined}
						{#if newDay(rs.messages, i)}<DaySeparator at={m.createdAt} />{/if}
						<RoomMessageItem
							{m}
							live={rs.live[m.id]}
							quoted={q && (m.authorKind === 'person' || m.kind === 'task') ? q : undefined}
							task={taskOf.get(m.id)}
							{names}
							canPost={rs.canPost}
							busy={rs.busy}
							onreply={(x) => (replyTo = x)}
							ondecision={decision}
							ontask={rs.room.workflowId ? undefined : assign}
							onretry={retry}
						/>
					{/each}
				</div>
			</div>
			<ScrollToBottom {chat} />
		</div>

		{#if rs.canPost}
			<div
				bind:clientHeight={bottom}
				class="shrink-0 border-t px-3 pt-2.5 pb-[max(0.75rem,env(safe-area-inset-bottom))] sm:px-5"
			>
				<!-- what the agents wait on (a change to approve, a question),
				     above the box, where the person is looking -->
				{#if rs.pending.length}
					<div class="mb-2 flex max-h-[45dvh] flex-col gap-2 overflow-y-auto">
						{#each rs.pending as it (it.id)}
							{#if approval}{@render approval(it)}{:else}
								<Alert.Root>
									<ShieldAlert />
									<Alert.Title>{t('room.pending.title')}</Alert.Title>
									<Alert.Description class="flex flex-col gap-2">
										<span>{it.summary ?? it.reason ?? t('interaction.' + it.kind)}</span>
										{#if it.questions}
											{#each it.questions as q (q.id)}
												<label class="flex flex-col gap-1">
													<span>{q.question}</span>
													<Input bind:value={answers[it.id + q.id]} disabled={!rs.canManage} />
												</label>
											{/each}
										{/if}
										{#if rs.canManage}
											<div class="flex gap-2">
												<Button size="sm" onclick={() => resolve(it.id, true, it.questions)}>
													<Check data-icon="inline-start" />{t('Approve')}
												</Button>
												<Button size="sm" variant="outline" onclick={() => resolve(it.id, false)}>
													<X data-icon="inline-start" />{t('Reject')}
												</Button>
											</div>
										{:else}
											<span class="text-muted-foreground">{t('room.pending.who')}</span>
										{/if}
									</Alert.Description>
								</Alert.Root>
							{/if}
						{/each}
					</div>
				{/if}
				{#if rs.unconfirmed.length && !agreed && rs.participants.length}
					<Alert.Root class="mb-2">
						<ShieldAlert />
						<Alert.Title>{t('room.providers.title')}</Alert.Title>
						<Alert.Description class="flex flex-col gap-2">
							<span>{t('room.providers.d')}</span>
							<!-- one chip per provider; whether it is remote or kept by you
							     shows on hover, so the notice stays short in a side panel -->
							<ul class="flex flex-wrap gap-1.5">
								{#each rs.unconfirmed as p (p.id)}
									<li>
										<Tip text={p.remote ? t('room.provider.remote') : t('room.provider.local')}>
											{#snippet trigger(tip)}<Badge {...tip} variant="outline">
													{#if p.remote}<Globe />{:else}<Server />{/if}
													{p.found ? p.name || p.kind : t('Unknown provider')}
												</Badge>{/snippet}
										</Tip>
									</li>
								{/each}
							</ul>
							<div>
								<Button size="sm" onclick={() => (agreed = true)}>
									{t('room.providers.agree')}
								</Button>
							</div>
						</Alert.Description>
					</Alert.Root>
				{/if}
				<RoomComposer
					compact={embedded}
					agents={rs.participants}
					people={rs.people.filter((p) => p.id !== session.user?.id)}
					{replyTo}
					busy={rs.busy}
					plainCalls={rs.room.plainCalls}
					canComment={answered && rs.participants.length > 0}
					onsend={send}
					onstop={stopRound}
					oncomment={comment}
					oncancelreply={() => (replyTo = null)}
				/>
			</div>
		{:else}
			<p
				bind:clientHeight={bottom}
				class="shrink-0 border-t px-5 py-3 text-center text-[12.5px] text-muted-foreground"
			>
				{t('room.readonly')}
			</p>
		{/if}
	</div>

	<ParticipantsDialog bind:open={agentsOpen} {rs} />
	<TaskDialog bind:open={taskOpen} {rs} from={taskFrom} scope={taskScope} />
{/if}
