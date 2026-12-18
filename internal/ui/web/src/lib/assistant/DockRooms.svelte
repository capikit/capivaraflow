<script lang="ts">
	// The Rooms view of the assistant dock, on screens that are not a
	// workflow's editor: the workspace's rooms, and the one picked, without
	// leaving the screen. The last room opened comes back next time.
	import { onDestroy, onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { ChevronLeft, ExternalLink, MessagesSquare, Plus } from '@lucide/svelte';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button, buttonVariants } from '#lib/components/ui/button/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import Tip from '#lib/components/Tip.svelte';
	import InteractionCard from '#lib/editor/InteractionCard.svelte';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath, can, session } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import type { Interaction, RoomListItem } from '#lib/types.js';
	import { RoomState } from '#lib/rooms/room.svelte.js';
	import RoomView from '#lib/rooms/RoomView.svelte';

	const LAST = 'capivaraflow.dock.room';
	let list = $state<RoomListItem[] | null>(null);
	let rs = $state<RoomState | null>(null);
	let opening = $state(false);
	let agentsOpen = $state(false);

	async function load() {
		try {
			list = await api.get<RoomListItem[]>(wsPath('/rooms'));
		} catch (err) {
			list = [];
			toast.error(err instanceof ApiError ? err.message : t('error.generic'));
		}
	}
	async function show(id: string) {
		opening = true;
		try {
			const r = new RoomState(id);
			await r.load();
			r.connect();
			rs?.close();
			rs = r;
			localStorage.setItem(LAST, `${session.wsId}/${id}`);
		} catch {
			localStorage.removeItem(LAST);
			await load();
		} finally {
			opening = false;
		}
	}
	function back() {
		rs?.close();
		rs = null;
		localStorage.removeItem(LAST);
		load();
	}
	onMount(() => {
		const last = localStorage.getItem(LAST) ?? '';
		const [ws, id] = last.split('/');
		if (ws === session.wsId && id) show(id);
		else load();
	});
	onDestroy(() => rs?.close());

	async function answer(it: Interaction, body: Record<string, unknown>) {
		if (!rs) return;
		rs.pending = rs.pending.filter((p: Interaction) => p.id !== it.id);
		await api.post(wsPath(`/interactions/${it.id}`), body).catch((e) => {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		});
	}
</script>

{#if rs}
	<div class="flex h-full min-h-0 flex-col">
		<div class="flex h-10 shrink-0 items-center gap-1 border-b px-2">
			<Button variant="ghost" size="sm" onclick={back} class="min-w-0 gap-1 px-2">
				<ChevronLeft data-icon="inline-start" /><span class="sr-only">{t('dock.rooms.all')}</span>
			</Button>
			<span class="min-w-0 flex-1 truncate text-[13px] font-medium">{rs.room?.name}</span>
			<Tip text={t('Open in Rooms')}>
				{#snippet trigger(tip)}<a
						{...tip}
						href="/rooms/{rs?.id}"
						class={buttonVariants({ variant: 'ghost', size: 'icon-sm' })}
						aria-label={t('Open in Rooms')}
					>
						<ExternalLink />
					</a>{/snippet}
			</Tip>
		</div>
		<div class="min-h-0 flex-1">
			<RoomView {rs} embedded bind:agentsOpen>
				{#snippet approval(it: Interaction)}
					{#if rs?.canManage}
						<InteractionCard {it} onresolve={answer} />
					{:else}
						<p class="text-[12.5px] text-muted-foreground">{t('room.pending.who')}</p>
					{/if}
				{/snippet}
			</RoomView>
		</div>
	</div>
{:else if !list || opening}
	<div class="flex flex-col gap-2 p-3"><Skeleton class="h-14" /><Skeleton class="h-14" /></div>
{:else if !list.length}
	<Empty.Root class="m-3">
		<Empty.Header>
			<Empty.Media variant="icon"><MessagesSquare /></Empty.Media>
			<Empty.Title>{t('No rooms yet')}</Empty.Title>
			<Empty.Description>{t('rooms.empty')}</Empty.Description>
		</Empty.Header>
		{#if can('edit')}
			<Empty.Content>
				<Button href="/rooms"><Plus data-icon="inline-start" />{t('New room')}</Button>
			</Empty.Content>
		{/if}
	</Empty.Root>
{:else}
	<div class="h-full overflow-y-auto p-3">
		<p class="mb-2 text-[12.5px] text-pretty text-muted-foreground">{t('dock.rooms.pick')}</p>
		<Item.Group class="gap-2">
			{#each list as r (r.id)}
				<Item.Root variant="outline" size="sm" class="bg-background">
					{#snippet child({ props })}
						<button type="button" {...props} onclick={() => show(r.id)}>
							<Item.Media variant="icon" class="text-agent"><MessagesSquare /></Item.Media>
							<Item.Content class="min-w-0 flex-1 text-left">
								<Item.Title class="block w-full truncate">{r.name}</Item.Title>
								<Item.Description class="truncate">
									{r.agents.length ? r.agents.map((a) => '@' + a).join(' ') : t('No agents yet')} · {relTime(
										r.updatedAt
									)}
								</Item.Description>
							</Item.Content>
							{#if r.busy}<Badge variant="secondary"><Spinner /><span class="sr-only">{t('Answering')}</span></Badge
								>{/if}
						</button>
					{/snippet}
				</Item.Root>
			{/each}
		</Item.Group>
	</div>
{/if}
