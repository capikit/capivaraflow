<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { toast } from 'svelte-sonner';
	import { ArrowLeft, Ellipsis, Trash2, MessagesSquare, Workflow } from '@lucide/svelte';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { Button, buttonVariants } from '#lib/components/ui/button/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { api, ApiError } from '#lib/api.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import { RoomState } from '#lib/rooms/room.svelte.js';
	import RoomView from '#lib/rooms/RoomView.svelte';

	const rs = new RoomState(page.params.id ?? '');
	let loaded = $state(false);
	let agentsOpen = $state(false);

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
			toast.error(err instanceof ApiError ? err.message : t('error.generic'));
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
	<RoomView {rs} bind:agentsOpen>
		{#snippet title()}
			<a
				href="/rooms"
				class={buttonVariants({ variant: 'ghost', size: 'icon-sm' })}
				aria-label={t('Rooms')}
			>
				<ArrowLeft />
			</a>
			<h1 class="min-w-0 flex-1 truncate text-base font-semibold">{rs.room?.name}</h1>
			{#if rs.room?.workflowId}
				<a
					href="/workflow/{rs.room.workflowId}"
					class={buttonVariants({ variant: 'ghost', size: 'sm' })}
					aria-label={t('Open the workflow')}
				>
					<Workflow data-icon="inline-start" /><span class="hidden sm:inline">
						{t('Open the workflow')}
					</span>
				</a>
			{/if}
		{/snippet}
		{#snippet actions()}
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
		{/snippet}
	</RoomView>
{/if}
