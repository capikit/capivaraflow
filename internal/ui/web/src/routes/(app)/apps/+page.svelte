<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import { onMount } from 'svelte';
	import { onAssistantChange } from '#lib/assistant/dock.svelte.js';
	import { goto } from '$app/navigation';
	import { toast } from 'svelte-sonner';
	import { Plus, LayoutDashboard, Pencil, ExternalLink, Trash2, Globe, Lock, Link2, Ellipsis, Users, FolderInput } from '@lucide/svelte';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath, can } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import * as ContextMenu from '#lib/components/ui/context-menu/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { Button, buttonVariants } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import type { App, AppAccess } from '#lib/types.js';
	import MoveDialog from '#lib/workspace/MoveDialog.svelte';
	import ProjectHeading from '#lib/workspace/ProjectHeading.svelte';
	import { scope, byProject, newProjectId, scopeLabel } from '#lib/workspace/scope.svelte.js';

	let list = $state<App[] | null>(null);
	const load = async () => (list = await api.get<App[]>(wsPath('/apps')));
	onMount(load);
	onAssistantChange(load);
	// The apps of the project chosen for the panel; every project shows them grouped.
	const groups = $derived(byProject(list ?? [], (a) => a.projectId));
	const shownCount = $derived(groups.reduce((n, g) => n + g.items.length, 0));

	let moving = $state<App | null>(null);
	let moveOpen = $state(false);

	let open = $state(false);
	let name = $state('');
	let access = $state<AppAccess>('internal');
	let error = $state('');
	async function create(e: Event) {
		e.preventDefault();
		error = '';
		try {
			const a = await api.post<App>(wsPath('/apps'), { name, access, projectId: newProjectId() });
			open = false;
			goto(`/apps/${a.id}/edit`);
		} catch (err) {
			error = err instanceof ApiError ? err.message : t('error.generic');
		}
	}
	async function remove(a: App) {
		if (
			!(await confirmAction({
				title: t('confirm.delete', { name: a.name }),
				body: t('app.delete.body'),
				action: t('Delete'),
				destructive: true
			}))
		)
			return;
		try {
			await api.del(wsPath(`/apps/${a.id}`));
			toast.success(t('Deleted'));
			load();
		} catch (err) {
			toast.error(err instanceof ApiError ? err.message : t('error.generic'));
		}
	}
	async function setAccess(a: App, to: string) {
		if (to === a.access) return;
		try {
			await api.put(wsPath(`/apps/${a.id}`), { ...a, access: to });
			toast.success(t(to === 'restricted' ? 'app.access.changed.restricted' : 'Saved'));
			load();
		} catch (err) {
			toast.error(err instanceof ApiError ? err.message : t('error.generic'));
		}
	}
	const blocks = (a: App) => a.pages.reduce((n, p) => n + (p.sections ?? []).reduce((m, s) => m + s.blocks.length, 0), 0);
</script>

<svelte:head><title>{t('Apps')} · capivaraflow</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="page-frame">
		<PageHeader icon={LayoutDashboard} title={t('Apps')} count={list ? shownCount : null} lead={t('apps.lead')}>
			{#snippet tools()}
				<div class="flex-1"></div>
				{#if can('edit') && shownCount}<Button class="h-10" onclick={() => (open = true)}>
						<Plus data-icon="inline-start" />{t('New app')}
					</Button>{/if}
			{/snippet}
		</PageHeader>

		{#if !list}
			<div class="mt-6 flex flex-col gap-2"><Skeleton class="h-16" /><Skeleton class="h-16" /></div>
		{:else if !shownCount}
			<Empty.Root class="mt-8 border border-dashed">
				<Empty.Header>
					<Empty.Media variant="icon"><LayoutDashboard /></Empty.Media>
					<Empty.Title>{list.length ? t('scope.empty.title', { project: scopeLabel() }) : t('No apps yet')}</Empty.Title>
					<Empty.Description>{list.length ? t('scope.empty.body') : t('apps.empty')}</Empty.Description>
				</Empty.Header>
				{#if can('edit')}<Empty.Content>
						<Button onclick={() => (open = true)}>
							<Plus data-icon="inline-start" />{t('New app')}
						</Button>
					</Empty.Content>{/if}
			</Empty.Root>
		{:else}
			<!-- One menu, from the "…" button and from a right click on the row. -->
			{#snippet menu(a: App, Menu: typeof DropdownMenu | typeof ContextMenu)}
				<Menu.Group>
					<Menu.Item onSelect={() => window.open(`/apps/${a.id}`, '_blank', 'noopener')}>
						<ExternalLink />{t('Open app')}
					</Menu.Item>
					{#if can('edit')}<Menu.Item onSelect={() => goto(`/apps/${a.id}/edit`)}>
							<Pencil />{t('Edit')}
						</Menu.Item>{/if}
				</Menu.Group>
				{#if can('edit')}
					<Menu.Separator />
					<Menu.Group>
						<Menu.Item onSelect={() => ((moving = a), (moveOpen = true))}><FolderInput />{t('Move to…')}</Menu.Item>
					</Menu.Group>
					<Menu.Sub>
						<Menu.SubTrigger><Users />{t('Who can open it')}</Menu.SubTrigger>
						<Menu.SubContent class="w-56">
							<Menu.RadioGroup value={a.access} onValueChange={(v) => setAccess(a, v)}>
								<Menu.RadioItem value="internal">{t('Members only')}</Menu.RadioItem>
								<Menu.RadioItem value="restricted">{t('Personal links')}</Menu.RadioItem>
								<Menu.RadioItem value="public">{t('Anyone with the link')}</Menu.RadioItem>
							</Menu.RadioGroup>
						</Menu.SubContent>
					</Menu.Sub>
					<Menu.Separator />
					<Menu.Group>
						<Menu.Item variant="destructive" onSelect={() => remove(a)}>
							<Trash2 />{t('Delete')}
						</Menu.Item>
					</Menu.Group>
				{/if}
			{/snippet}
			<div class="mt-6">
			{#each groups as g, gi (g.key)}
			<ProjectHeading group={g} first={gi === 0} />
			<Item.Group class="gap-2">
				{#each g.items as a (a.id)}
					<ContextMenu.Root>
						<ContextMenu.Trigger>
							{#snippet child({ props })}
								<Item.Root {...props} variant="outline" class="bg-card">
									{#if a.icon}
										<Item.Media variant="image" class="size-8"><img src={a.icon} alt="" loading="lazy" /></Item.Media>
									{:else}
										<Item.Media variant="icon" class="text-layer-apps">
											<LayoutDashboard />
										</Item.Media>
									{/if}
									<Item.Content class="min-w-32 flex-1">
										<Item.Title class="block w-full truncate">{a.name}</Item.Title>
										<Item.Description class="truncate">
											{a.slug} · {t(blocks(a) === 1 ? '1 block' : '{n} blocks', { n: blocks(a) })} · {relTime(a.updatedAt)}
										</Item.Description>
									</Item.Content>
									<Item.Actions>
										<!-- Phones: the access is the icon alone, so the name keeps its room. -->
										<Badge
											variant={a.access === 'public' ? 'default' : 'secondary'}
											aria-label={t(a.access === 'public' ? 'Anyone with the link' : a.access === 'restricted' ? 'Personal links' : 'Members only')}
										>
											{#if a.access === 'public'}<Globe /><span class="hidden sm:inline">{t('Anyone with the link')}</span>{:else if a.access === 'restricted'}<Link2 /><span class="hidden sm:inline">{t('Personal links')}</span>{:else}<Lock
												/><span class="hidden sm:inline">{t('Members only')}</span>{/if}
										</Badge>
										<Tip text={t('Open app')}>
											{#snippet trigger(tip)}<a
													class={buttonVariants({ variant: 'ghost', size: 'icon-sm' })}
													href="/apps/{a.id}"
													target="_blank"
													rel="noopener"
													aria-label={t('Open app')}
													{...tip}
												>
													<ExternalLink />
												</a>{/snippet}
										</Tip>
										{#if can('edit')}<a
												class={buttonVariants({ variant: 'outline', size: 'sm' })}
												href="/apps/{a.id}/edit"
											>
												<Pencil data-icon="inline-start" />{t('Edit')}
											</a>{/if}
										<DropdownMenu.Root>
											<DropdownMenu.Trigger>
												{#snippet child({ props })}
													<Button {...props} variant="ghost" size="icon-sm" aria-label={t('More actions')}><Ellipsis /></Button>
												{/snippet}
											</DropdownMenu.Trigger>
											<DropdownMenu.Content align="end" class="w-52">{@render menu(a, DropdownMenu)}</DropdownMenu.Content>
										</DropdownMenu.Root>
									</Item.Actions>
								</Item.Root>
							{/snippet}
						</ContextMenu.Trigger>
						<ContextMenu.Content class="w-52">{@render menu(a, ContextMenu)}</ContextMenu.Content>
					</ContextMenu.Root>
				{/each}
			</Item.Group>
			{/each}
			</div>
		{/if}
	</div>
</div>

<MoveDialog bind:open={moveOpen} item={moving} path={moving ? `/apps/${moving.id}` : ''} projectOnly onmoved={load} />

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-md">
		<Dialog.Header>
			<Dialog.Title>{t('New app')}</Dialog.Title>
			<Dialog.Description>{t('apps.new.help')}</Dialog.Description>
		</Dialog.Header>
		<form onsubmit={create}>
			<Field.FieldGroup>
				<Field.Field>
					<Field.FieldLabel for="app-name">{t('Name')}</Field.FieldLabel>
					<Input
						id="app-name"
						bind:value={name}
						placeholder={t('Sales dashboard')}
						required
						autocomplete="off"
					/>
				</Field.Field>
				<Field.Field>
					<Field.FieldLabel>{t('Who can open it')}</Field.FieldLabel>
					<ToggleGroup.Root type="single" variant="outline" orientation="vertical" bind:value={access} class="w-full">
						<ToggleGroup.Item value="internal" class="w-full justify-start">
							<Lock />{t('Members only')}
						</ToggleGroup.Item>
						<ToggleGroup.Item value="restricted" class="w-full justify-start">
							<Link2 />{t('Personal links')}
						</ToggleGroup.Item>
						<ToggleGroup.Item value="public" class="w-full justify-start">
							<Globe />{t('Anyone with the link')}
						</ToggleGroup.Item>
					</ToggleGroup.Root>
					<Field.FieldDescription>
						{t('app.access.' + access)}
					</Field.FieldDescription>
				</Field.Field>
				{#if error}<Field.FieldError>{error}</Field.FieldError>{/if}
				<Dialog.Footer>
					<Button variant="outline" type="button" onclick={() => (open = false)}>
						{t('Cancel')}
					</Button>
					<Button type="submit" disabled={!name.trim()}>{t('Create app')}</Button>
				</Dialog.Footer>
			</Field.FieldGroup>
		</form>
	</Dialog.Content>
</Dialog.Root>
