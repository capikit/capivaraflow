<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import { onMount, onDestroy } from 'svelte';
	import { MediaQuery } from 'svelte/reactivity';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { toast } from 'svelte-sonner';
	import {
		ArrowLeft,
		Plus,
		Settings2,
		ExternalLink,
		Globe,
		Lock,
		Check,
		FilePlus2,
		Pencil,
		Trash2
	} from '@lucide/svelte';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath, can } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { confirmAction, askText } from '#lib/ask/ask.svelte.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as ContextMenu from '#lib/components/ui/context-menu/index.js';
	import * as Sheet from '#lib/components/ui/sheet/index.js';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { Button, buttonVariants } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import SaveControl from '#lib/components/SaveControl.svelte';
	import { autosave, guardUnsaved } from '#lib/autosave.svelte.js';
	import AppGrid from '#lib/apps/AppGrid.svelte';
	import BlockSettings from '#lib/apps/BlockSettings.svelte';
	import { BLOCKS, blockKind } from '#lib/apps/blocks.js';
	import { bottom, settle } from '#lib/apps/layout.js';
	import type { App, AppBlock } from '#lib/types.js';

	// Edits an app: its pages, the blocks on them and their settings. Every
	// change is saved a moment later, so the preview always shows saved data.
	let app = $state<App | null>(null);
	let pageId = $state('');
	let selected = $state('');
	let version = $state(0);
	let status = $state<'saved' | 'saving' | 'unsaved' | 'error'>('saved');
	let settingsOpen = $state(false);
	const wide = new MediaQuery('min-width: 1024px');

	const unsavedNow = () => status === 'unsaved' || status === 'error';
	const unguard = guardUnsaved(unsavedNow, save);
	const warn = (e: BeforeUnloadEvent) => unsavedNow() && e.preventDefault();
	window.addEventListener('beforeunload', warn);
	onDestroy(() => {
		unguard();
		window.removeEventListener('beforeunload', warn);
	});

	onMount(async () => {
		try {
			app = await api.get<App>(wsPath(`/apps/${page.params.slug}`));
			pageId = app.pages[0]?.id ?? '';
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
			goto('/apps', { replaceState: true });
		}
	});

	const current = $derived(app?.pages.find((p) => p.id === pageId) ?? app?.pages[0]);
	const block = $derived(current?.blocks.find((b) => b.id === selected));
	const editable = $derived(can('edit'));

	let timer: ReturnType<typeof setTimeout> | undefined;
	function changed() {
		clearTimeout(timer);
		if (!autosave.on) {
			status = 'unsaved';
			return;
		}
		status = 'saving';
		timer = setTimeout(save, 500);
	}
	async function save() {
		if (!app) return;
		clearTimeout(timer);
		status = 'saving';
		try {
			const out = await api.put<App>(wsPath(`/apps/${app.id}`), $state.snapshot(app));
			app.slug = out.slug;
			status = 'saved';
			version++;
		} catch (e) {
			status = 'error';
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		}
	}

	function setBlocks(blocks: AppBlock[]) {
		if (!current) return;
		current.blocks = blocks;
		changed();
	}
	function addBlock(type: string) {
		const k = blockKind(type);
		if (!k || !current) return;
		const b: AppBlock = {
			id: Math.random().toString(36).slice(2, 10),
			type,
			x: 0,
			y: bottom(current.blocks),
			w: k.size.w,
			h: k.size.h,
			props: structuredClone(k.props)
		};
		setBlocks([...current.blocks, b]);
		selected = b.id;
	}
	function setProps(props: Record<string, any>) {
		const b = current?.blocks.find((x) => x.id === selected);
		if (!b) return;
		b.props = props;
		changed();
	}
	function duplicate() {
		if (!current || !block) return;
		const b = {
			...structuredClone($state.snapshot(block)),
			id: Math.random().toString(36).slice(2, 10),
			y: block.y + block.h
		};
		setBlocks(settle([...current.blocks, b], b.id));
		selected = b.id;
	}
	function removeBlock() {
		if (!current) return;
		setBlocks(current.blocks.filter((b) => b.id !== selected));
		selected = '';
	}

	async function addPage() {
		if (!app) return;
		const title = await askText({ title: t('New page'), label: t('Title'), action: t('Add page') });
		if (!title) return;
		let path =
			title
				.toLowerCase()
				.normalize('NFD')
				.replace(/[̀-ͯ]/g, '')
				.replace(/[^a-z0-9]+/g, '-')
				.replace(/^-|-$/g, '') || 'page';
		while (path === 'edit' || app.pages.some((p) => p.path === path)) path += '-2';
		const p = { id: Math.random().toString(36).slice(2, 10), title, path, blocks: [] };
		app.pages.push(p);
		pageId = p.id;
		changed();
	}
	async function renamePage(id: string) {
		const p = app?.pages.find((x) => x.id === id);
		if (!p) return;
		const title = await askText({
			title: t('Rename page'),
			label: t('Title'),
			value: p.title,
			action: t('Rename')
		});
		if (title) {
			p.title = title;
			changed();
		}
	}
	async function removePage(id: string) {
		if (!app || app.pages.length < 2) return;
		const p = app.pages.find((x) => x.id === id)!;
		if (
			!(await confirmAction({
				title: t('confirm.delete', { name: p.title }),
				action: t('Delete'),
				destructive: true
			}))
		)
			return;
		app.pages = app.pages.filter((x) => x.id !== id);
		pageId = app.pages[0].id;
		changed();
	}
</script>

<svelte:head><title>{app?.name ?? t('App')} · llmflow</title></svelte:head>

<div class="flex h-dvh flex-col bg-background">
	<header class="flex h-14 shrink-0 items-center gap-2 border-b px-2 sm:px-3">
		<Tip text={t('Back to apps')}>
			{#snippet trigger(tip)}<a
					href="/apps"
					class={buttonVariants({ variant: 'ghost', size: 'icon-sm' })}
					aria-label={t('Back to apps')}
					{...tip}
				>
					<ArrowLeft />
				</a>{/snippet}
		</Tip>
		{#if app}
			<h1 class="min-w-0 truncate font-medium">{app.name}</h1>
			<Badge variant="secondary" class="hidden sm:inline-flex">
				{#if app.access === 'public'}<Globe />{t('Public')}{:else}<Lock />{t('Members only')}{/if}
			</Badge>
			{#if editable}
				<SaveControl
					unsaved={status === 'unsaved' || status === 'error'}
					saving={status === 'saving'}
					failed={status === 'error'}
					onsave={save}
				/>
			{/if}
			<div class="ml-auto flex items-center gap-1.5">
				{#if editable}
					<DropdownMenu.Root>
						<DropdownMenu.Trigger class={buttonVariants({ size: 'sm' })}>
							<Plus data-icon="inline-start" />{t('Add block')}
						</DropdownMenu.Trigger>
						<DropdownMenu.Content align="end" class="w-72">
							<DropdownMenu.Group>
								{#each BLOCKS as k (k.type)}
									{@const Icon = k.icon}
									<DropdownMenu.Item onSelect={() => addBlock(k.type)} class="items-start">
										<Icon class="mt-0.5 text-layer-apps" />
										<span class="flex flex-col">
											<span>{t(k.label)}</span><span class="text-xs text-muted-foreground">
												{t(k.description)}
											</span>
										</span>
									</DropdownMenu.Item>
								{/each}
							</DropdownMenu.Group>
						</DropdownMenu.Content>
					</DropdownMenu.Root>
					<Tip text={t('App settings')}>
						{#snippet trigger(tip)}<Button
								variant="outline"
								size="icon-sm"
								onclick={() => (settingsOpen = true)}
								aria-label={t('App settings')}
								{...tip}
							>
								<Settings2 />
							</Button>{/snippet}
					</Tip>
				{/if}
				<a
					href="/apps/{app.id}"
					target="_blank"
					rel="noopener"
					class={buttonVariants({ variant: 'outline', size: 'sm' })}
				>
					<ExternalLink data-icon="inline-start" /><span class="hidden sm:inline">
						{t('Open app')}
					</span>
				</a>
			</div>
		{/if}
	</header>

	{#if !app}
		<div class="p-6"><Skeleton class="h-64 w-full" /></div>
	{:else}
		<div class="flex min-h-0 flex-1">
			<main class="min-w-0 flex-1 overflow-y-auto">
				<div class="mx-auto flex max-w-6xl flex-col gap-4 px-4 py-4 sm:px-6">
					<div class="flex items-center gap-2 overflow-x-auto overflow-y-hidden">
						<Tabs.Root
							value={current?.id}
							onValueChange={(v) => {
								pageId = v;
								selected = '';
							}}
						>
							<Tabs.List>
								{#each app.pages as p (p.id)}
									<ContextMenu.Root>
										<ContextMenu.Trigger>
											{#snippet child({ props })}<Tabs.Trigger {...props} value={p.id}>
													{p.title}
												</Tabs.Trigger>{/snippet}
										</ContextMenu.Trigger>
										<ContextMenu.Content class="w-48">
											<ContextMenu.Group>
												<ContextMenu.Item onSelect={() => renamePage(p.id)}>
													<Pencil />{t('Rename')}
												</ContextMenu.Item>
												<ContextMenu.Item
													variant="destructive"
													disabled={app.pages.length < 2}
													onSelect={() => removePage(p.id)}
												>
													<Trash2 />{t('Delete')}
												</ContextMenu.Item>
											</ContextMenu.Group>
										</ContextMenu.Content>
									</ContextMenu.Root>
								{/each}
							</Tabs.List>
						</Tabs.Root>
						{#if editable}<Button variant="ghost" size="sm" onclick={addPage}>
								<FilePlus2 data-icon="inline-start" />{t('Page')}
							</Button>{/if}
					</div>
					{#if current}
						{#if !current.blocks.length}
							<Empty.Root class="border border-dashed">
								<Empty.Header>
									<Empty.Title>{t('This page is empty')}</Empty.Title>
									<Empty.Description>{t('apps.page.empty')}</Empty.Description>
								</Empty.Header>
								{#if editable}
									<Empty.Content class="flex-row flex-wrap justify-center">
										{#each BLOCKS.slice(0, 5) as k (k.type)}
											{@const Icon = k.icon}
											<Button variant="outline" size="sm" onclick={() => addBlock(k.type)}>
												<Icon data-icon="inline-start" />{t(k.label)}
											</Button>
										{/each}
									</Empty.Content>
								{/if}
							</Empty.Root>
						{:else}
							<AppGrid
								slug={app.id}
								blocks={current.blocks}
								{editable}
								bind:selected
								{version}
								onchange={setBlocks}
							/>
						{/if}
					{/if}
				</div>
			</main>
			{#if wide.current && block && editable}
				<aside class="w-80 shrink-0 overflow-y-auto border-l p-4">
					{#key block.id}<BlockSettings
							{block}
							onchange={setProps}
							onduplicate={duplicate}
							onremove={removeBlock}
						/>{/key}
				</aside>
			{/if}
		</div>
	{/if}
</div>

{#if !wide.current && editable}
	<Sheet.Root open={!!block} onOpenChange={(o) => !o && (selected = '')}>
		<Sheet.Content side="bottom" class="max-h-[80dvh] overflow-y-auto p-4">
			<Sheet.Header class="sr-only"><Sheet.Title>{t('Block settings')}</Sheet.Title></Sheet.Header>
			{#if block}{#key block.id}<BlockSettings
						{block}
						onchange={setProps}
						onduplicate={duplicate}
						onremove={removeBlock}
					/>{/key}{/if}
		</Sheet.Content>
	</Sheet.Root>
{/if}

{#if app}
	<Sheet.Root bind:open={settingsOpen}>
		<Sheet.Content class="overflow-y-auto">
			<Sheet.Header>
				<Sheet.Title>{t('App settings')}</Sheet.Title>
				<Sheet.Description>{t(autosave.on ? 'apps.settings.help' : 'apps.settings.help.manual')}</Sheet.Description>
			</Sheet.Header>
			<Field.FieldGroup class="px-4 pb-6">
				<Field.Field>
					<Field.FieldLabel for="a-name">{t('Name')}</Field.FieldLabel>
					<Input id="a-name" bind:value={app.name} oninput={changed} />
				</Field.Field>
				<Field.Field>
					<Field.FieldLabel for="a-slug">{t('app.shortName')}</Field.FieldLabel>
					<Input id="a-slug" class="font-mono" bind:value={app.slug} onchange={changed} />
					<Field.FieldDescription>{t('app.shortName.help')}</Field.FieldDescription>
				</Field.Field>
				<Field.Field>
					<Field.FieldLabel>{t('Address')}</Field.FieldLabel>
					<p class="rounded-md border bg-muted/40 px-2.5 py-1.5 font-mono text-xs break-all">{location.origin}/apps/{app.id}</p>
					<Field.FieldDescription>{t('app.address.help')}</Field.FieldDescription>
				</Field.Field>
				<Field.Field>
					<Field.FieldLabel for="a-desc">{t('Description')}</Field.FieldLabel>
					<Textarea id="a-desc" bind:value={app.description} oninput={changed} />
				</Field.Field>
				<Field.Field>
					<Field.FieldLabel>{t('Who can open it')}</Field.FieldLabel>
					<ToggleGroup.Root
						type="single"
						variant="outline"
						value={app.access}
						onValueChange={(v) => {
							if (v && app) {
								app.access = v as App['access'];
								changed();
							}
						}}
						class="w-full"
					>
						<ToggleGroup.Item value="internal" class="h-auto min-h-9 min-w-0 flex-1 py-1.5 leading-tight whitespace-normal">
							<Lock />{t('Members only')}
						</ToggleGroup.Item>
						<ToggleGroup.Item value="public" class="h-auto min-h-9 min-w-0 flex-1 py-1.5 leading-tight whitespace-normal">
							<Globe />{t('Anyone with the link')}
						</ToggleGroup.Item>
					</ToggleGroup.Root>
					<Field.FieldDescription>
						{app.access === 'public' ? t('app.access.public') : t('app.access.internal')}
					</Field.FieldDescription>
				</Field.Field>
				<Field.Field>
					<Field.FieldLabel for="a-accent">{t('Accent colour')}</Field.FieldLabel>
					<div class="flex items-center gap-2">
						<Input
							id="a-accent"
							type="color"
							class="w-14 p-1"
							value={app.theme.accent || '#0a84c6'}
							onchange={(e) => {
								app!.theme.accent = e.currentTarget.value;
								changed();
							}}
						/>
						{#if app.theme.accent}<Button
								variant="ghost"
								size="sm"
								onclick={() => {
									app!.theme.accent = '';
									changed();
								}}
							>
								{t('Use the default')}
							</Button>{/if}
					</div>
				</Field.Field>
			</Field.FieldGroup>
		</Sheet.Content>
	</Sheet.Root>
{/if}
