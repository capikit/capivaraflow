<script lang="ts">
	import { page as address } from '$app/state';
	import { mode, toggleMode } from 'mode-watcher';
	import { ArrowLeft, ArrowRight, ChevronDown, LogOut, Menu, Moon, Pencil, Search, Sun } from '@lucide/svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';
	import Tip from '#lib/components/Tip.svelte';
	import * as Collapsible from '#lib/components/ui/collapsible/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { Button, buttonVariants } from '#lib/components/ui/button/index.js';
	import { Kbd } from '#lib/components/ui/kbd/index.js';
	import type { AppPage, PublicApp } from '#lib/types.js';
	import AppPageView from './AppPageView.svelte';
	import SiteSearch from './SiteSearch.svelte';
	import { PICTURE, type Picture } from './enrich.js';
	import { alone, appHref, ownHref } from './mount.js';
	import { around, contents, groupsOf, opened } from './reading.js';
	import './reading.css';

	// A site to read (theme.layout: docs): its pages in groups at the side, a
	// search over everything they say, the headings of the page that is open,
	// and the page before and after it.
	let { app, current, version = 0, onsignout }: { app: PublicApp; current: AppPage | null; version?: number; onsignout: () => void } = $props();

	const href = (path: string) => appHref(app.id, path);
	const home = $derived(current?.path === '');
	const groups = $derived(groupsOf(app.pages));
	const shown = $derived(current ? opened(current) : null);
	const parts = $derived(current && !home ? contents(current) : []);
	const beside = $derived(current ? around(app.pages, current.id) : {});
	// A theme with colours of its own was drawn for one of the two.
	const themed = $derived(!!app.theme.mode || !!app.theme.background);

	let searching = $state(false);
	let typing = $state(true);
	/** Opens the window of the pages, to search or as the menu. */
	function look(toType: boolean) {
		typing = toType;
		searching = true;
	}
	let picture = $state<Picture | null>(null);
	let partsOpen = $state(false);

	function onkeydown(e: KeyboardEvent) {
		const typing = (e.target as HTMLElement | null)?.closest?.('input, textarea, select, [contenteditable="true"]');
		if ((e.key.toLowerCase() === 'k' && (e.ctrlKey || e.metaKey)) || (e.key === '/' && !typing)) {
			e.preventDefault();
			look(true);
		}
	}
	const mac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform);

	// The heading being read: the last one that passed the top of the window.
	let reading = $state('');
	function follow() {
		let at = '';
		for (const p of parts) {
			const top = document.getElementById(p.id)?.getBoundingClientRect().top;
			if (top !== undefined && top < 140) at = p.id;
		}
		// The end of a page may be too short for its last headings to get there:
		// the one a link led to counts, or else the last.
		if (parts.length && window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 4) {
			const rest = parts.slice(parts.findIndex((p) => p.id === at) + 1);
			at = (rest.find((p) => '#' + p.id === address.url.hash) ?? parts[parts.length - 1]).id;
		}
		reading = at;
	}
	$effect(() => {
		void parts;
		void address.url.hash;
		partsOpen = false;
		follow();
	});

	// A long menu shows where the open page is.
	let menu = $state<HTMLElement>();
	$effect(() => {
		void current?.id;
		menu?.querySelector('[aria-current="page"]')?.scrollIntoView({ block: 'nearest' });
	});
</script>

<svelte:window {onkeydown} onscroll={follow} onresize={follow} />

{#snippet partsList(where: 'side' | 'top')}
	<ul class={cn('flex flex-col text-sm', where === 'side' && 'border-l')}>
		{#each parts as p (p.id)}
			<li>
				<a
					href="{address.url.pathname}#{p.id}"
					aria-current={reading === p.id ? 'location' : undefined}
					onclick={() => (partsOpen = false)}
					class={cn(
						'block text-pretty text-muted-foreground hover:text-foreground',
						where === 'side'
							? '-ml-px border-l border-transparent py-1 aria-[current=location]:border-primary aria-[current=location]:text-foreground'
							: 'py-2.5',
						p.depth === 3 ? 'pl-7' : 'pl-4'
					)}
				>
					{p.text}
				</a>
			</li>
		{/each}
	</ul>
{/snippet}

<a href="#content" class="sr-only z-50 rounded-md bg-background px-4 py-2 focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:outline-2 focus:outline-ring">
	{t('site.skip')}
</a>

<header class="sticky top-0 z-30 border-b bg-background">
	<div class="mx-auto flex h-14 max-w-[90rem] items-center gap-2 px-2 sm:px-6">
		<Button variant="ghost" size="icon-lg" class="lg:hidden" onclick={() => look(false)} aria-label={t('Pages')}>
			<Menu />
		</Button>
		<a href={href('')} class="flex min-w-0 items-center gap-2 font-display text-lg font-semibold tracking-tight max-lg:py-2">
			{#if app.icon}<img src={ownHref(app.icon)} alt="" class="size-7 shrink-0 rounded-md object-cover" />{/if}
			<span class="truncate">{app.name}</span>
		</a>
		<div class="ml-auto flex items-center gap-1">
			<!-- A field to look at, a button to press: the search has a window of its own. -->
			<Button
				variant="outline"
				class="hidden w-64 justify-start gap-2 font-normal text-muted-foreground sm:flex xl:w-80"
				onclick={() => look(true)}
				aria-keyshortcuts="Control+K Meta+K"
			>
				<Search data-icon="inline-start" />{t('site.search')}
				<Kbd class="ml-auto">{mac ? '⌘' : 'Ctrl'} K</Kbd>
			</Button>
			<Button variant="ghost" size="icon-lg" class="sm:hidden" onclick={() => look(true)} aria-label={t('site.search')}>
				<Search />
			</Button>
			{#if !themed}
				{@const label = mode.current === 'dark' ? t('Light mode') : t('Dark mode')}
				<Tip text={label} side="bottom">
					{#snippet trigger(tip)}<Button variant="ghost" size="icon-lg" onclick={toggleMode} aria-label={label} {...tip}>
							{#if mode.current === 'dark'}<Sun />{:else}<Moon />{/if}
						</Button>{/snippet}
				</Tip>
			{/if}
			{#if app.canEdit && !alone}
				<a href="/apps/{app.id}/edit" class={cn(buttonVariants({ variant: 'outline' }), 'max-sm:size-10 max-sm:p-0')} aria-label={t('Edit')}>
					<Pencil data-icon="inline-start" /><span class="max-sm:hidden">{t('Edit')}</span>
				</a>
			{/if}
			{#if alone && app.signedIn}
				<Tip text={t('Sign out')} side="bottom">
					{#snippet trigger(tip)}<Button variant="ghost" size="icon-lg" onclick={onsignout} aria-label={t('Sign out')} {...tip}><LogOut /></Button>{/snippet}
				</Tip>
			{/if}
		</div>
	</div>
</header>

<div class={cn('mx-auto max-w-[90rem] lg:grid lg:grid-cols-[17rem_minmax(0,1fr)]', !home && 'xl:grid-cols-[17rem_minmax(0,1fr)_16rem]')}>
	<nav bind:this={menu} aria-label={t('Pages')} class="sticky top-14 hidden h-[calc(100dvh-3.5rem)] flex-col gap-5 overflow-y-auto border-r py-6 pr-3 pl-6 lg:flex">
		{#each groups as g (g.title)}
			<div>
				{#if g.title}<p class="px-3 pb-1 text-sm font-semibold">{g.title}</p>{/if}
				<ul>
					{#each g.pages as p (p.id)}
						<li>
							<a
								href={href(p.path)}
								aria-current={p.id === current?.id ? 'page' : undefined}
								class="block rounded-md px-3 py-1.5 text-sm text-pretty text-muted-foreground hover:bg-accent hover:text-foreground aria-[current=page]:bg-primary/10 aria-[current=page]:font-medium aria-[current=page]:text-foreground"
							>
								{p.title}
							</a>
						</li>
					{/each}
				</ul>
			</div>
		{/each}
	</nav>

	<main id="content" class="min-w-0 px-4 pt-8 pb-16 sm:px-8 lg:px-12 lg:pt-10">
		{#if current && shown}
			<article class={cn('app-reading mx-auto', home ? 'max-w-5xl' : 'max-w-[46rem]')} data-home={home ? '' : undefined}>
				{#if current.group && !home}<p class="mb-1 text-sm text-muted-foreground">{current.group}</p>{/if}
				<h1 class={cn('font-display font-semibold tracking-tight text-balance', home ? 'text-4xl sm:text-5xl' : 'text-3xl sm:text-4xl')}>{shown.title}</h1>
				{#if shown.lead}<p class="mt-3 max-w-[46rem] text-lg text-pretty text-muted-foreground">{shown.lead}</p>{/if}
				{#if parts.length > 2}
					<Collapsible.Root bind:open={partsOpen} class="mt-5 rounded-[var(--radius-panel)] border xl:hidden">
						<Collapsible.Trigger class="flex min-h-11 w-full items-center justify-between gap-2 px-4 text-sm font-medium">
							{t('site.parts')}<ChevronDown class={cn('size-4 transition-transform', partsOpen && 'rotate-180')} />
						</Collapsible.Trigger>
						<Collapsible.Content class="border-t py-1"><nav aria-label={t('site.parts')}>{@render partsList('top')}</nav></Collapsible.Content>
					</Collapsible.Root>
				{/if}
				<!-- svelte-ignore a11y_no_static_element_interactions -->
				<div class="mt-6" {...{ ['on' + PICTURE]: (e: CustomEvent<Picture>) => (picture = e.detail) }}>
					<AppPageView slug={app.id} page={shown.page} {version} flush />
				</div>
			</article>
			{#if !home && (beside.before || beside.after)}
				<nav aria-label={t('site.beside')} class="mx-auto mt-12 grid max-w-[46rem] gap-3 border-t pt-6 sm:grid-cols-2">
					{#if beside.before && beside.before.path !== ''}
						{@render besideLink(beside.before, 'before')}
					{/if}
					{#if beside.after}
						{@render besideLink(beside.after, 'after')}
					{/if}
				</nav>
			{/if}
		{:else}
			<Empty.Root>
				<Empty.Header>
					<Empty.Title>{t('Page not found')}</Empty.Title>
					<Empty.Description>{t('site.missing')}</Empty.Description>
				</Empty.Header>
				<Empty.Content>
					<Button onclick={() => look(true)}><Search data-icon="inline-start" />{t('site.search')}</Button>
				</Empty.Content>
			</Empty.Root>
		{/if}
	</main>

	{#if !home}
		<aside class="sticky top-14 hidden h-[calc(100dvh-3.5rem)] overflow-y-auto py-10 pr-6 xl:block">
			{#if parts.length > 1}
				<nav aria-label={t('site.parts')}>
					<p class="pb-3 text-sm font-semibold">{t('site.parts')}</p>
					{@render partsList('side')}
				</nav>
			{/if}
		</aside>
	{/if}
</div>

{#snippet besideLink(p: AppPage, side: 'before' | 'after')}
	<a
		href={href(p.path)}
		class={cn('group/beside flex flex-col gap-0.5 rounded-[var(--radius-panel)] border px-4 py-3 hover:border-ring', side === 'after' && 'sm:col-start-2 sm:items-end sm:text-right')}
	>
		<span class="flex items-center gap-1 text-sm text-muted-foreground">
			{#if side === 'before'}<ArrowLeft class="size-3.5" />{/if}{side === 'before' ? t('Previous') : t('Next')}{#if side === 'after'}<ArrowRight class="size-3.5" />{/if}
		</span>
		<span class="font-medium">{p.title}</span>
	</a>
{/snippet}

<SiteSearch bind:open={searching} {typing} pages={app.pages} current={current?.id} address={href} />

<Dialog.Root bind:open={() => !!picture, (v) => !v && (picture = null)}>
	<Dialog.Content class="max-h-dvh w-auto max-w-[96vw] p-2 sm:max-w-[96vw]">
		<Dialog.Header class="sr-only">
			<Dialog.Title>{picture?.alt || t('Picture')}</Dialog.Title>
			<Dialog.Description>{t('site.picture')}</Dialog.Description>
		</Dialog.Header>
		{#if picture}<img src={picture.src} alt={picture.alt} class="max-h-[92dvh] max-w-full rounded-md object-contain" />{/if}
	</Dialog.Content>
</Dialog.Root>
