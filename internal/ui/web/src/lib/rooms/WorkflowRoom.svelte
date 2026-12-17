<script lang="ts">
	// A workflow's own room, in the editor's side panel next to the
	// assistant. Someone who can edit opens it the first time (it is named
	// after the workflow); its tasks work on this workflow, and their
	// approvals use the assistant's own approval cards.
	import { onDestroy } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { MessagesSquare, ExternalLink } from '@lucide/svelte';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { Button, buttonVariants } from '#lib/components/ui/button/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import Tip from '#lib/components/Tip.svelte';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath, can } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { Interaction, Room, RoomListItem } from '#lib/types.js';
	import InteractionCard from '#lib/editor/InteractionCard.svelte';
	import { RoomState } from './room.svelte.js';
	import RoomView from './RoomView.svelte';

	let { workflowId }: { workflowId: string } = $props();

	let rs = $state<RoomState | null>(null);
	let phase = $state<'loading' | 'none' | 'ready'>('loading');
	let opening = $state(false);
	let agentsOpen = $state(false);

	async function show(id: string, fresh = false) {
		const r = new RoomState(id);
		await r.load();
		r.connect();
		rs?.close();
		rs = r;
		phase = 'ready';
		if (fresh && r.canManage && !r.participants.length) agentsOpen = true;
	}
	async function find() {
		try {
			const list = await api.get<RoomListItem[]>(
				wsPath(`/rooms?workflow=${encodeURIComponent(workflowId)}`)
			);
			if (list[0]) await show(list[0].id);
			else phase = 'none';
		} catch (err) {
			toast.error(err instanceof ApiError ? err.message : t('error.generic'));
			phase = 'none';
		}
	}
	async function open() {
		opening = true;
		try {
			const res = await api.post<{ room: Room }>(wsPath('/rooms'), { workflowId });
			await show(res.room.id, true);
		} catch (err) {
			toast.error(err instanceof ApiError ? err.message : t('error.generic'));
		} finally {
			opening = false;
		}
	}
	$effect(() => {
		workflowId;
		phase = 'loading';
		find();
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

{#if phase === 'loading'}
	<div class="flex flex-col gap-2 p-3"><Skeleton class="h-8" /><Skeleton class="h-24" /></div>
{:else if phase === 'none' || !rs}
	<Empty.Root class="m-3">
		<Empty.Header>
			<Empty.Media variant="icon"><MessagesSquare /></Empty.Media>
			<Empty.Title>{t('room.workflow.title')}</Empty.Title>
			<Empty.Description>{t('room.workflow.d')}</Empty.Description>
		</Empty.Header>
		{#if can('edit')}
			<Empty.Content>
				<Button onclick={open} disabled={opening}>{t('room.workflow.open')}</Button>
			</Empty.Content>
		{/if}
	</Empty.Root>
{:else}
	<RoomView {rs} embedded bind:agentsOpen>
		{#snippet actions()}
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
		{/snippet}
		{#snippet approval(it: Interaction)}
			{#if rs?.canManage}
				<InteractionCard {it} onresolve={answer} />
			{:else}
				<p class="text-[12.5px] text-muted-foreground">{t('room.pending.who')}</p>
			{/if}
		{/snippet}
	</RoomView>
{/if}
