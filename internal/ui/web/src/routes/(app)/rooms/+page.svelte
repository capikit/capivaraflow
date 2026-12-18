<script lang="ts">
	import Mascot from '#lib/components/Mascot.svelte';
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { Plus, MessagesSquare, Bot, Workflow } from '@lucide/svelte';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath, can } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import type { Room, RoomListItem } from '#lib/types.js';
	import ProjectHeading from '#lib/workspace/ProjectHeading.svelte';
	import { byProject, newProjectId, scopeLabel } from '#lib/workspace/scope.svelte.js';

	let list = $state<RoomListItem[] | null>(null);
	const load = async () => (list = await api.get<RoomListItem[]>(wsPath('/rooms')));
	onMount(load);
	const groups = $derived(byProject(list ?? [], (r) => r.projectId));
	const shownCount = $derived(groups.reduce((n, g) => n + g.items.length, 0));

	let open = $state(false);
	let name = $state('');
	let error = $state('');
	let saving = $state(false);
	async function create(e: Event) {
		e.preventDefault();
		error = '';
		saving = true;
		try {
			const res = await api.post<{ room: Room }>(wsPath('/rooms'), {
				name,
				projectId: newProjectId()
			});
			open = false;
			goto(`/rooms/${res.room.id}?agents=1`);
		} catch (err) {
			error = err instanceof ApiError ? err.message : t('error.generic');
		} finally {
			saving = false;
		}
	}
	function newRoom() {
		name = '';
		error = '';
		open = true;
	}
</script>

<svelte:head><title>{t('Rooms')} · capivaraflow</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="page-frame">
		<PageHeader icon={MessagesSquare} title={t('Rooms')} count={list ? shownCount : null} lead={t('rooms.lead')}>
			{#snippet tools()}
				<div class="flex-1"></div>
				{#if can('edit') && shownCount}<Button class="h-10" onclick={newRoom}>
						<Plus data-icon="inline-start" />{t('New room')}
					</Button>{/if}
			{/snippet}
		</PageHeader>

		{#if !list}
			<div class="mt-6 flex flex-col gap-2"><Skeleton class="h-16" /><Skeleton class="h-16" /></div>
		{:else if !shownCount}
			<Empty.Root class="mt-8 border border-dashed">
				<Empty.Header>
					<Empty.Media><Mascot pose="sleeping" class="w-32" /></Empty.Media>
					<Empty.Title>
						{list.length ? t('scope.empty.title', { project: scopeLabel() }) : t('No rooms yet')}
					</Empty.Title>
					<Empty.Description>
						{list.length ? t('scope.empty.body') : t('rooms.empty')}
					</Empty.Description>
				</Empty.Header>
				{#if can('edit')}<Empty.Content>
						<Button onclick={newRoom}><Plus data-icon="inline-start" />{t('New room')}</Button>
					</Empty.Content>{/if}
			</Empty.Root>
		{:else}
			<div class="mt-6">
				{#each groups as g, gi (g.key)}
					<ProjectHeading group={g} first={gi === 0} />
					<Item.Group class="gap-2">
						{#each g.items as r (r.id)}
							<Item.Root variant="outline" class="bg-card">
								{#snippet child({ props })}
									<a href="/rooms/{r.id}" {...props}>
										<Item.Media variant="icon" class="text-agent"><MessagesSquare /></Item.Media>
										<Item.Content class="min-w-32 flex-1">
											<Item.Title class="block w-full truncate">{r.name}</Item.Title>
											<Item.Description class="truncate">
												{r.agents.length
													? r.agents.map((a) => '@' + a).join(' ')
													: t('No agents yet')} · {relTime(r.updatedAt)}
											</Item.Description>
										</Item.Content>
										<Item.Actions>
											{#if r.workflowName}<Badge variant="outline" class="max-w-40">
													<Workflow /><span class="truncate">{r.workflowName}</span>
												</Badge>{/if}
											{#if r.busy}<Badge variant="secondary">
													<Spinner />{t('Answering')}
												</Badge>{/if}
											<Badge variant="outline"><Bot />{r.agents.length}</Badge>
										</Item.Actions>
									</a>
								{/snippet}
							</Item.Root>
						{/each}
					</Item.Group>
				{/each}
			</div>
		{/if}
	</div>
</div>

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-md">
		<form onsubmit={create} class="flex flex-col gap-4">
			<Dialog.Header>
				<Dialog.Title>{t('New room')}</Dialog.Title>
				<Dialog.Description>{t('rooms.new.d')}</Dialog.Description>
			</Dialog.Header>
			<Field.Group>
				<Field.Field data-invalid={error ? true : undefined}>
					<Field.Label for="room-name">{t('Name')}</Field.Label>
					<!-- svelte-ignore a11y_autofocus -->
					<Input
						id="room-name"
						bind:value={name}
						maxlength={120}
						autofocus
						aria-invalid={error ? true : undefined}
					/>
					{#if error}<Field.Error>{error}</Field.Error>{/if}
				</Field.Field>
			</Field.Group>
			<Dialog.Footer>
				<Button variant="ghost" type="button" onclick={() => (open = false)}>{t('Cancel')}</Button>
				<Button type="submit" disabled={!name.trim() || saving}>
					{#if saving}<Spinner data-icon="inline-start" />{/if}{t('Create')}
				</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
