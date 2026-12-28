<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import { beforeNavigate } from '$app/navigation';
	import { page } from '$app/state';
	import { onMount, tick } from 'svelte';
	import { ChevronsUpDown, LogOut, Pencil, RefreshCw } from '@lucide/svelte';
	import { api, ApiError } from '#lib/api.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { Button, buttonVariants } from '#lib/components/ui/button/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { cn } from '#lib/utils.js';
	import AppPageView from '#lib/apps/AppPageView.svelte';
	import { themeClass, themeStyle } from '#lib/apps/style.js';
	import { alone, appHref } from '#lib/apps/mount.js';
	import { standFor } from '#lib/apps/homescreen.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { innerLink, provideLinks, provideSite } from '#lib/apps/links.js';
	import { provideChanged } from '#lib/apps/source.js';
	import ReadingView from '#lib/apps/ReadingView.svelte';
	import AppSignIn from '#lib/apps/AppSignIn.svelte';
	import AskDialogs from '#lib/ask/AskDialogs.svelte';
	import { allowZoom } from '#lib/zoom.js';
	import type { PublicApp } from '#lib/types.js';

	// An app as its visitors see it, outside the capivaraflow panel. Internal apps
	// need a signed-in member (the API sends others to the sign-in page).
	onMount(allowZoom);
	let app = $state<PublicApp | null>(null);
	let missing = $state('');
	let version = $state(0);

	/** needsLink: a restricted app opened without a personal link (or with one taken back). */
	let needsLink = $state(false);
	/** needsSignIn: an app for members opened at an address of its own, where nobody is signed in yet. */
	let needsSignIn = $state(false);

	// A personal link carries its key after the #, which the browser never
	// sends: it is traded here for a cookie and taken out of the address, so
	// it stays out of the history and of what the visitor may copy later.
	async function enter(slug: string) {
		const m = /(?:^#|&)key=([^&]+)/.exec(location.hash);
		if (!m) return;
		history.replaceState(history.state, '', location.pathname + location.search);
		await api.post(`/apps/${encodeURIComponent(slug)}/enter`, { key: decodeURIComponent(m[1]) }).catch(() => {});
	}

	// Pasting the link into a tab that already shows the app's address only
	// changes what comes after the #: the page stays, so it tries again.
	let arrived = $state(0);
	$effect(() => {
		const again = () => location.hash.includes('key=') && arrived++;
		window.addEventListener('hashchange', again);
		return () => window.removeEventListener('hashchange', again);
	});

	$effect(() => {
		const slug = page.params.slug!;
		void arrived;
		missing = '';
		needsLink = false;
		needsSignIn = false;
		enter(slug)
			.then(() => api.get<PublicApp>(`/apps/${encodeURIComponent(slug)}`))
			.then((a) => (app = a))
			.catch((e) => {
				if (e instanceof ApiError && e.status === 401) {
					needsSignIn = true;
					return;
				}
				needsLink = e instanceof ApiError && e.code === 'app_link';
				missing = needsLink ? t('app.links.needed') : e instanceof ApiError ? e.message : t('error.generic');
			});
	});
	// A phone that puts the page on its home screen gets this app.
	$effect(() => (app ? standFor(app) : undefined));
	// Where the app has the window to itself (alone), editing belongs to the
	// panel (/apps/<id> in a browser keeps the button), and the page itself
	// signs in and out.
	async function signOut() {
		await api.post('/auth/logout').catch(() => {});
		app = null;
		arrived++;
	}
	const current = $derived(
		app ? (app.pages.find((p) => p.path === (page.params.page ?? '')) ?? null) : null
	);

	/** More pages than a line at the top holds: the menu goes to the side. */
	const many = $derived((app?.pages.length ?? 0) > 6);

	provideLinks((href) =>
		app ? innerLink(href, app.pages.map((p) => p.path), (path) => appHref(app!.id, path)) : undefined
	);
	provideSite(() => (app ? { pages: app.pages, address: (path) => appHref(app!.id, path) } : undefined));
	provideChanged(() => version++);
	// The page's content arrives after the address was opened, so a link to a
	// heading is followed once the heading is there. Going back, the browser puts
	// the page where it was.
	let back = false;
	beforeNavigate((n) => {
		back = n.type === 'popstate';
	});
	$effect(() => {
		if (!current) return;
		const id = page.url.hash.slice(1);
		if (id.startsWith('h-') && !back) reach(id);
	});
	async function reach(id: string) {
		await tick();
		// A window that is closing (the search, a phone's menu) still holds the page.
		for (let i = 0; i < 30 && getComputedStyle(document.body).overflow === 'hidden'; i++) await new Promise(requestAnimationFrame);
		// What folds above the heading at the same time (a phone's list of the
		// headings) gives its room back a moment later: go there again.
		for (let i = 0; i < 4; i++) {
			document.getElementById(id)?.scrollIntoView();
			await new Promise(requestAnimationFrame);
		}
	}

	// Data blocks are read again while the page is open: every minute, or as
	// often as the page says (refresh, in seconds; -1 never).
	$effect(() => {
		const every = current?.refresh ?? 0;
		if (every < 0) return;
		const id = setInterval(() => document.visibilityState === 'visible' && version++, (every || 60) * 1000);
		return () => clearInterval(id);
	});
</script>

<svelte:head>
	<title
		>{current && app && current.title !== app.name
			? `${current.title} · ${app.name}`
			: (app?.name ?? 'capivaraflow')}</title
	>
	{#if current?.summary || app?.description}<meta name="description" content={current?.summary || app?.description} />{/if}
</svelte:head>

<div class="app-root min-h-dvh {themeClass(app?.theme)}" style={themeStyle(app?.theme)}>
	{#if needsSignIn}
		<AppSignIn onsignedin={() => arrived++} />
	{:else if missing}
		<Empty.Root class="min-h-dvh">
			<Empty.Header>
				<Empty.Title>{needsLink ? t('app.links.needed.title') : t('App not found')}</Empty.Title>
				<Empty.Description>{missing}</Empty.Description>
			</Empty.Header>
		</Empty.Root>
	{:else if !app}
		<div class="mx-auto flex max-w-6xl flex-col gap-4 p-6">
			<Skeleton class="h-10 w-64" /><Skeleton class="h-64 w-full" />
		</div>
	{:else if app.theme.layout === 'docs'}
		<ReadingView {app} {current} {version} onsignout={signOut} />
	{:else}
		<header class="border-b">
			<div class={cn('mx-auto flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3 sm:px-6', many ? 'max-w-7xl' : 'max-w-6xl')}>
				<a href={appHref(app.id)} class="touch-area relative font-display text-lg font-semibold tracking-tight">
					{app.name}
				</a>
				{#if app.pages.length > 1 && !many}
					<nav class="-mx-2 flex flex-1 gap-1 overflow-x-auto" aria-label={t('Pages')}>
						{#each app.pages as p (p.id)}
							{@const active = p.id === current?.id}
							<a
								href={appHref(app.id, p.path)}
								aria-current={active ? 'page' : undefined}
								class={cn(
									buttonVariants({ variant: active ? 'secondary' : 'ghost', size: 'sm' }),
									!active && 'text-muted-foreground'
								)}
							>
								{p.title}
							</a>
						{/each}
					</nav>
				{/if}
				<div class="ml-auto flex items-center gap-1">
					<Tip text={t('Refresh')}>
						{#snippet trigger(tip)}<Button
								variant="ghost"
								size="icon-sm"
								onclick={() => version++}
								aria-label={t('Refresh')}
								{...tip}
							>
								<RefreshCw />
							</Button>{/snippet}
					</Tip>
					{#if app.canEdit && !alone}<a href="/apps/{app.id}/edit" class={buttonVariants({ variant: 'outline', size: 'sm' })}>
							<Pencil data-icon="inline-start" />{t('Edit')}
						</a>{/if}
					{#if alone && app.signedIn}
						<Tip text={t('Sign out')}>
							{#snippet trigger(tip)}<Button variant="ghost" size="icon-sm" onclick={signOut} aria-label={t('Sign out')} {...tip}>
									<LogOut />
								</Button>{/snippet}
						</Tip>
					{/if}
				</div>
			</div>
		</header>
		{#if many}
			<!-- A phone or a tablet: one button with the page's name opens the list. -->
			<nav class="border-b px-4 py-2 sm:px-6 lg:hidden" aria-label={t('Pages')}>
				<DropdownMenu.Root>
					<DropdownMenu.Trigger class={cn(buttonVariants({ variant: 'outline' }), 'h-10 w-full justify-between')}>
						<span class="truncate">{current?.title ?? t('Pages')}</span><ChevronsUpDown data-icon="inline-end" />
					</DropdownMenu.Trigger>
					<DropdownMenu.Content align="start" class="max-h-[70dvh] w-(--bits-dropdown-menu-anchor-width) overflow-y-auto">
						{#each app.pages as p (p.id)}
							<DropdownMenu.Item class={cn('min-h-10', p.id === current?.id && 'bg-secondary font-medium')}>
								{#snippet child({ props })}
									<a href={appHref(app!.id, p.path)} aria-current={p.id === current?.id ? 'page' : undefined} {...props}>{p.title}</a>
								{/snippet}
							</DropdownMenu.Item>
						{/each}
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			</nav>
		{/if}
		<div class={cn(many && 'mx-auto max-w-7xl lg:grid lg:grid-cols-[15rem_minmax(0,1fr)]')}>
			{#if many}
				<nav class="sticky top-0 hidden max-h-dvh flex-col gap-0.5 self-start overflow-y-auto px-4 py-6 lg:flex" aria-label={t('Pages')}>
					{#each app.pages as p (p.id)}
						{@const active = p.id === current?.id}
						<a
							href={appHref(app.id, p.path)}
							aria-current={active ? 'page' : undefined}
							class={cn(
								buttonVariants({ variant: active ? 'secondary' : 'ghost' }),
								'h-auto min-h-9 justify-start py-1.5 text-left whitespace-normal',
								!active && 'text-muted-foreground'
							)}
						>
							{p.title}
						</a>
					{/each}
				</nav>
			{/if}
			<main class={cn('min-w-0 pb-8', many && 'lg:border-l')}>
				{#if current}
					<AppPageView slug={app.id} page={current} {version} />
				{:else}
					<Empty.Root>
						<Empty.Header><Empty.Title>{t('Page not found')}</Empty.Title></Empty.Header>
					</Empty.Root>
				{/if}
			</main>
		</div>
	{/if}
</div>

<AskDialogs />
