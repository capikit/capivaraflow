<script lang="ts">
	import { onDestroy, onMount, tick } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { toast } from 'svelte-sonner';
	import {
		ArrowLeft,
		Bot,
		Users,
		Ellipsis,
		Trash2,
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
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { Button, buttonVariants } from '#lib/components/ui/button/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import { api, ApiError } from '#lib/api.js';
	import { session, wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import { cn } from '#lib/utils.js';
	import type { RoomMessage } from '#lib/types.js';
	import { RoomState } from '#lib/rooms/room.svelte.js';
	import { personHandles } from '#lib/rooms/mentions.js';
	import RoomMessageItem from '#lib/rooms/RoomMessageItem.svelte';
	import RoomComposer from '#lib/rooms/RoomComposer.svelte';
	import ParticipantsSheet from '#lib/rooms/ParticipantsSheet.svelte';
	import TaskDialog from '#lib/rooms/TaskDialog.svelte';

	const rs = new RoomState(page.params.id ?? '');
	let loaded = $state(false);
	let agentsOpen = $state(false);
	let taskOpen = $state(false);
	let taskFrom = $state<RoomMessage | null>(null);
	let replyTo = $state<RoomMessage | null>(null);
	let agreed = $state(false);
	let scroller: HTMLDivElement | undefined = $state();
	let stick = true;
	// On a phone the strips start closed, so the messages keep the screen.
	const wide = typeof window !== 'undefined' && window.innerWidth >= 640;
	let decisionsOpen = $state(wide);
	let tasksOpen = $state(wide);

	onMount(async () => {
		try {
			await rs.load();
		} catch (err) {
			toast.error(err instanceof ApiError ? err.message : t('error.generic'));
		}
		loaded = true;
		rs.connect();
		if (page.url.searchParams.get('agents') && rs.canManage) {
			agentsOpen = true;
			goto(page.url.pathname, { replaceState: true });
		}
	});
	onDestroy(() => rs.close());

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

	// Keep the newest line in view while it is written, unless the person
	// scrolled up to read.
	$effect(() => {
		rs.messages.length;
		Object.values(rs.live).join('').length;
		if (stick) tick().then(() => scroller?.scrollTo({ top: scroller.scrollHeight }));
	});
	function onscroll() {
		if (!scroller) return;
		stick = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 80;
	}

	function fail(err: unknown) {
		if (err instanceof ApiError && err.code === 'acknowledge') {
			toast.error(t('room.providers.first'));
			return;
		}
		toast.error(err instanceof ApiError ? err.message : t('error.generic'));
	}
	async function send(text: string): Promise<boolean> {
		try {
			stick = true;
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
			stick = true;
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
		taskOpen = true;
	}
	async function approve(id: string) {
		try {
			await api.post(rs.path(`/tasks/${id}/approve`));
		} catch (err) {
			fail(err);
		}
	}
	async function remove() {
		if (
			!(await confirmAction({
				title: t('confirm.delete', { name: rs.room?.name ?? '' }),
				body: t('room.delete.d'),
				action: t('Delete'),
				destructive: true
			}))
		)
			return;
		try {
			await api.del(rs.path());
			goto('/rooms');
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

<svelte:head><title>{rs.room?.name ?? t('Room')} · capivaraflow</title></svelte:head>

{#if !loaded}
	<div class="page-frame flex flex-col gap-3">
		<Skeleton class="h-10" /><Skeleton class="h-40" />
	</div>
{:else if rs.missing || !rs.room}
	<div class="page-frame">
		<Empty.Root class="border border-dashed">
			<Empty.Header>
				<Empty.Media variant="icon"><MessagesSquare /></Empty.Media>
				<Empty.Title>{t('room.missing')}</Empty.Title>
				<Empty.Description>{t('room.missing.d')}</Empty.Description>
			</Empty.Header>
			<Empty.Content>
				<a class={buttonVariants({ variant: 'outline' })} href="/rooms">{t('Rooms')}</a>
			</Empty.Content>
		</Empty.Root>
	</div>
{:else}
	<div class="mx-auto flex h-full min-h-0 w-full max-w-4xl flex-col">
		<header class="flex shrink-0 flex-col gap-2 border-b px-3 py-2.5 sm:px-5">
			<div class="flex min-w-0 items-center gap-2">
				<a
					href="/rooms"
					class={buttonVariants({ variant: 'ghost', size: 'icon-sm' })}
					aria-label={t('Rooms')}
				>
					<ArrowLeft />
				</a>
				<h1 class="min-w-0 flex-1 truncate text-base font-semibold">{rs.room.name}</h1>
				{#if rs.busy}<Badge variant="secondary"><Spinner />{t('Answering')}</Badge>{/if}
				<Button variant="outline" size="sm" onclick={() => (agentsOpen = true)}>
					<Users data-icon="inline-start" /><span class="hidden sm:inline">{t('Agents')}</span>
				</Button>
				{#if rs.canManage}
					<DropdownMenu.Root>
						<DropdownMenu.Trigger>
							{#snippet child({ props })}
								<Button {...props} variant="ghost" size="icon-sm" aria-label={t('More actions')}>
									<Ellipsis />
								</Button>
							{/snippet}
						</DropdownMenu.Trigger>
						<DropdownMenu.Content align="end" class="w-48">
							<DropdownMenu.Group>
								<DropdownMenu.Item variant="destructive" onSelect={remove}>
									<Trash2 />{t('Delete room')}
								</DropdownMenu.Item>
							</DropdownMenu.Group>
						</DropdownMenu.Content>
					</DropdownMenu.Root>
				{/if}
			</div>
			<div class="flex min-w-0 gap-1.5 overflow-x-auto pb-0.5">
				{#each rs.participants as p (p.id)}
					<Badge variant="outline" class="shrink-0">
						<Bot class="text-agent" />@{p.name}{#if p.model}<span class="text-muted-foreground">
								· {p.model}
							</span>{/if}
					</Badge>
				{:else}
					<span class="text-[12.5px] text-muted-foreground">{t('No agents yet')}</span>
				{/each}
			</div>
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

		{#if rs.tasks.length || rs.pending.length}
			<Collapsible.Root bind:open={tasksOpen} class="shrink-0 border-b px-3 sm:px-5">
				<Collapsible.Trigger
					class="group flex w-full items-center gap-2 py-2 text-[12.5px] font-medium"
				>
					<ClipboardList class="size-3.5" />{t('Tasks')} ({rs.tasks.length})
					{#if rs.pending.length}<Badge variant="destructive">
							{t('Waiting for approval')}
						</Badge>{/if}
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
					{#each rs.pending as it (it.id)}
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
					{/each}
				</Collapsible.Content>
			</Collapsible.Root>
		{/if}

		<div bind:this={scroller} {onscroll} class="min-h-0 flex-1 overflow-y-auto px-3 py-3 sm:px-5">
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
				{#each rs.messages as m (m.id)}
					{@const q = m.replyTo ? byId.get(m.replyTo) : undefined}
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
						ontask={assign}
						onretry={retry}
					/>
				{/each}
			</div>
		</div>

		{#if rs.canPost}
			<div
				class="shrink-0 border-t px-3 pt-2.5 pb-[max(0.75rem,env(safe-area-inset-bottom))] sm:px-5"
			>
				{#if rs.unconfirmed.length && !agreed && rs.participants.length}
					<Alert.Root class="mb-2">
						<ShieldAlert />
						<Alert.Title>{t('room.providers.title')}</Alert.Title>
						<Alert.Description class="flex flex-col gap-2">
							<span>{t('room.providers.d')}</span>
							<ul class="flex flex-col gap-1">
								{#each rs.unconfirmed as p (p.id)}
									<li class="flex items-center gap-1.5">
										{#if p.remote}<Globe class="size-3.5" />{:else}<Server class="size-3.5" />{/if}
										<span class="font-medium">
											{p.found ? p.name || p.kind : t('Unknown provider')}
										</span>
										<span class="text-muted-foreground">
											{p.remote ? t('room.provider.remote') : t('room.provider.local')}
										</span>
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
			<p class={cn('shrink-0 border-t px-5 py-3 text-center text-[12.5px] text-muted-foreground')}>
				{t('room.readonly')}
			</p>
		{/if}
	</div>

	<ParticipantsSheet bind:open={agentsOpen} {rs} />
	<TaskDialog bind:open={taskOpen} {rs} from={taskFrom} />
{/if}
