<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import {
		CirclePause,
		LogOut,
		X,
		Moon,
		Sun,
		Languages,
		Check,
		ChevronsUpDown,
		Workflow,
		History,
		Server,
		Plug,
		Settings,
		Ellipsis,
		Database,
		LayoutDashboard,
		PanelLeftClose,
		PanelLeftOpen,
		UserRound,
		Building2,
		Compass,
		MessagesSquare,
		Plus
	} from '@lucide/svelte';
	import { toggleMode, mode } from 'mode-watcher';
	import { api } from '#lib/api.js';
	import { session, loadSession, clearSession, switchWorkspace, chooseLocale } from '#lib/session.svelte.js';
	import { t, locales, i18n } from '#lib/i18n/index.svelte.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as Avatar from '#lib/components/ui/avatar/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import Logo from '../Logo.svelte';
	import AskDialogs from '#lib/ask/AskDialogs.svelte';
	import { updates } from '#lib/update/updates.svelte.js';
	import Welcome from '#lib/welcome/Welcome.svelte';
	import AssistantDock from '#lib/assistant/AssistantDock.svelte';
	import { welcome, welcomeIfNew } from '#lib/welcome/welcome.svelte.js';
	import LoadFailed from '#lib/components/LoadFailed.svelte';
	import { failures } from '#lib/failures.svelte.js';
	import ProjectScope from '#lib/workspace/ProjectScope.svelte';
	import { scope, loadScope, setScope } from '#lib/workspace/scope.svelte.js';
	import { newWorkspace } from '#lib/workspace/workspaces.js';

	let { children } = $props();

	onMount(async () => {
		// Ask whether the instance still needs its first account while loading
		// the session, instead of one after the other.
		// Start from nothing: whoever was signed in before in this tab is not
		// shown while the server is asked again.
		clearSession();
		const setup = api.get<{ needed: boolean }>('/setup').catch(() => ({ needed: false }));
		const sess = loadSession().catch(() => {
			/* api() redirects to /login on 401 */
		});
		if ((await setup).needed) return goto('/setup', { replaceState: true });
		await sess;
		if (session.user?.isAdmin) updates.load();
		// A first visit starts with the tour (not over a page opened directly in an editor).
		if (!inEditor) welcomeIfNew();
	});

	// Sections. Layers (each with its wire colour) come first; the tools that
	// serve all of them follow. Phones show the first four in a bottom bar
	// and the rest under "More".
	type NavItem = {
		href: string;
		label: string;
		short?: string;
		/** dict key of a one-line description, shown in the tooltip */
		desc: string;
		icon: any;
		layer?: string;
		match: (p: string) => boolean;
	};
	const nav: NavItem[] = [
		{
			href: '/',
			label: 'Automations',
			desc: 'nav.flow.d',
			icon: Workflow,
			layer: 'flow',
			match: (p) => p === '/' || p.startsWith('/project/')
		},
		{
			href: '/data',
			label: 'Data',
			desc: 'nav.data.d',
			icon: Database,
			layer: 'data',
			match: (p) => p.startsWith('/data')
		},
		{
			href: '/apps',
			label: 'Apps',
			desc: 'nav.apps.d',
			icon: LayoutDashboard,
			layer: 'apps',
			match: (p) => p.startsWith('/apps')
		},
		{
			href: '/infra',
			label: 'Infrastructure',
			desc: 'nav.infra.d',
			short: 'Infra',
			icon: Server,
			layer: 'infra',
			match: (p) => p.startsWith('/infra')
		},
		{
			href: '/rooms',
			label: 'Rooms',
			desc: 'nav.rooms.d',
			icon: MessagesSquare,
			match: (p) => p.startsWith('/rooms')
		},
		{
			href: '/executions',
			label: 'History',
			desc: 'nav.history.d',
			icon: History,
			match: (p) => p.startsWith('/executions')
		},
		{
			href: '/credentials',
			label: 'Connections',
			desc: 'nav.connections.d',
			icon: Plug,
			match: (p) => p.startsWith('/credentials')
		}
	];
	const layers = nav.filter((i) => i.layer);
	const tools = nav.filter((i) => !i.layer);
	const phoneBar = nav.slice(0, 4);
	const phoneMore = nav.slice(4);
	const moreActive = $derived(phoneMore.some((i) => i.match(page.url.pathname)));
	// The editor is a full-screen workspace with its own header.
	const inEditor = $derived(
		page.url.pathname.startsWith('/workflow/') || /^\/apps\/[^/]+\/edit$/.test(page.url.pathname)
	);
	// The rail is either narrow (icons) or wide (icons and names); the choice
	// is kept per browser. Without one, wide screens start wide.
	let wide = $state(
		localStorage.getItem('capivaraflow.rail') ? localStorage.getItem('capivaraflow.rail') === 'wide' : window.innerWidth >= 1024
	);
	function toggleRail() {
		wide = !wide;
		localStorage.setItem('capivaraflow.rail', wide ? 'wide' : 'narrow');
	}
	const workspace = $derived(session.workspaces.find((w) => w.id === session.wsId));
	const workspaceName = (w: { name: string; system?: boolean }) => (w.system ? t('ws.system') : w.name);

	// The project the panel shows (ProjectScope): loaded per workspace. The
	// list pages carry it in their address as ?project=: a link with it
	// chooses it, and changing the choice rewrites the address.
	const scopedPages = ['/data', '/apps', '/infra', '/rooms'];
	$effect(() => {
		if (session.loaded && session.wsId) loadScope();
	});
	let lastScope = '';
	let lastWs = '';
	$effect(() => {
		const url = page.url;
		const chosen = scope.project;
		const fresh = scope.ws !== lastWs; // the workspace's choice was just read
		lastWs = scope.ws;
		if (!scope.ws || !scopedPages.includes(url.pathname)) {
			lastScope = chosen;
			return;
		}
		const inUrl = url.searchParams.get('project') ?? '';
		if (fresh && inUrl && inUrl !== chosen) {
			// Opened from a link with a project: it wins over the saved choice.
			lastScope = inUrl;
			setScope(inUrl);
			return;
		}
		if (inUrl === chosen) {
			lastScope = chosen;
			return;
		}
		if (chosen === lastScope && inUrl) {
			// A link (or the back button) brought another project: follow it.
			lastScope = inUrl;
			setScope(inUrl);
			return;
		}
		lastScope = chosen;
		const q = new URLSearchParams(url.search);
		if (chosen) q.set('project', chosen);
		else q.delete('project');
		goto(url.pathname + (q.size ? `?${q}` : '') + url.hash, { replace: true, reset: false });
	});

	async function logout() {
		await api.post('/auth/logout').catch(() => {});
		clearSession();
		goto('/login', { replaceState: true });
	}
	// Settings lives in the account menu, one entry per tab of the page.
	const settingsTabs = $derived([
		{ id: 'account', href: '/settings', label: 'settings.tab.account', icon: UserRound },
		...(session.wsId ? [{ id: 'workspace', href: '/settings/workspace', label: 'Workspace', icon: Building2 }] : []),
		...(session.user?.isAdmin
			? [
					{ id: 'server', href: '/settings/server', label: 'settings.tab.server', icon: Server }
				]
			: [])
	]);
	// Which settings tab is open, if any: the avatar is marked while Settings shows.
	const onSettings = $derived(
		page.url.pathname.startsWith('/settings') ? (page.url.pathname.split('/')[2] || 'account') : ''
	);
	const initials = $derived(
		(session.user?.name ?? '')
			.split(/\s+/)
			.map((s) => s[0])
			.slice(0, 2)
			.join('')
			.toUpperCase()
	);
</script>

<!-- The account menu: who is signed in, then everything about the account and
     this browser (settings, profile, theme, language, the tour), then sign out.
     It is the only place for the theme and for Settings. -->
{#snippet userMenu()}
	<DropdownMenu.Root>
		<DropdownMenu.Trigger
			class="rounded-md focus-visible:outline-2 data-[state=open]:ring-2 data-[state=open]:ring-ring/40 {onSettings ? 'ring-2 ring-ring/40' : ''}"
			aria-label={t('Account menu')}
		>
			{@render avatar()}
		</DropdownMenu.Trigger>
		<DropdownMenu.Content side="bottom" align="end" sideOffset={6} class="w-64">
			<DropdownMenu.Group>
				<DropdownMenu.Label class="font-normal">
					<div class="font-medium">{session.user?.name}</div>
					<div class="truncate text-xs text-muted-foreground">{session.user?.email}</div>
				</DropdownMenu.Label>
			</DropdownMenu.Group>
			<DropdownMenu.Separator />
			<DropdownMenu.Group>
				<DropdownMenu.Label class="flex items-center gap-2 text-xs font-normal text-muted-foreground"><Settings class="size-3.5" />{t('Settings')}</DropdownMenu.Label>
				{#each settingsTabs as tb}
					<DropdownMenu.Item onclick={() => goto(tb.href)}>
						<tb.icon /><span class="flex-1">{t(tb.label)}</span>
						{#if onSettings === tb.id}<Check />{/if}
					</DropdownMenu.Item>
				{/each}
			</DropdownMenu.Group>
			<DropdownMenu.Separator />
			<DropdownMenu.Group>
				<DropdownMenu.Item onclick={toggleMode} closeOnSelect={false}>
					{#if mode.current === 'dark'}<Sun />{:else}<Moon />{/if}
					{mode.current === 'dark' ? t('Light mode') : t('Dark mode')}
				</DropdownMenu.Item>
				<DropdownMenu.Sub>
					<DropdownMenu.SubTrigger><Languages />{t('Language')}</DropdownMenu.SubTrigger>
					<DropdownMenu.SubContent>
						<DropdownMenu.Group>
							{#each locales as l}
								<DropdownMenu.Item onclick={() => chooseLocale(l.id)}>
									<span class="flex-1">{l.label}</span>
									{#if i18n.locale === l.id}<Check />{/if}
								</DropdownMenu.Item>
							{/each}
						</DropdownMenu.Group>
					</DropdownMenu.SubContent>
				</DropdownMenu.Sub>
				<DropdownMenu.Item onclick={() => (welcome.open = true)}><Compass />{t('Tour of capivaraflow')}</DropdownMenu.Item>
			</DropdownMenu.Group>
			<DropdownMenu.Separator />
			<DropdownMenu.Group>
				<DropdownMenu.Item onclick={logout}><LogOut />{t('Sign out')}</DropdownMenu.Item>
			</DropdownMenu.Group>
		</DropdownMenu.Content>
	</DropdownMenu.Root>
{/snippet}

{#snippet avatar()}
	<Avatar.Root class="size-8 shrink-0 rounded-md">
		<Avatar.Fallback class="rounded-md bg-primary text-[11px] font-semibold text-primary-foreground">
			{initials}
		</Avatar.Fallback>
	</Avatar.Root>
{/snippet}

{#if inEditor}
	<!-- The editor has its own frame; it starts once the session is known. -->
	{#if session.loaded}
		<div class="flex h-dvh flex-col overflow-hidden">
			<LoadFailed editing />
			<AssistantDock lift="4rem">
				{#key session.wsId}
					{@render children()}
				{/key}
			</AssistantDock>
		</div>
	{/if}
{:else if session.user}
	<!-- Nothing of the panel is drawn for a visitor who is not signed in: the
	     frame waits for the server to say who this is. -->
	{#snippet workspaceSwitch()}
		{#if workspace}
			<DropdownMenu.Root>
				<DropdownMenu.Trigger
					aria-label={t('ws.menu', { name: workspaceName(workspace) })}
					class="flex min-w-0 items-center gap-1.5 rounded-md px-2 py-1 text-sm text-muted-foreground hover:bg-accent hover:text-foreground max-sm:h-10"
				>
					<span class="max-w-28 truncate md:max-w-56">{workspaceName(workspace)}</span><ChevronsUpDown class="size-3.5 shrink-0" />
				</DropdownMenu.Trigger>
				<DropdownMenu.Content align="end" class="max-w-72 min-w-52">
					<DropdownMenu.Group>
						{#each session.workspaces as w (w.id)}
							<DropdownMenu.Item onclick={() => switchWorkspace(w.id)}>
								<span class="flex-1 truncate">{workspaceName(w)}</span>
								{#if w.id === session.wsId}<Check />{/if}
							</DropdownMenu.Item>
						{/each}
					</DropdownMenu.Group>
					<DropdownMenu.Separator />
					<DropdownMenu.Group>
						<DropdownMenu.Item onclick={newWorkspace}><Plus />{t('ws.new')}</DropdownMenu.Item>
					</DropdownMenu.Group>
				</DropdownMenu.Content>
			</DropdownMenu.Root>
		{/if}
	{/snippet}

	<!-- Somebody who left, or lost, their last workspace: only the account and
	     the server are left to look at. -->
	{#snippet noWorkspace()}
		<div class="grid h-full place-items-center overflow-y-auto p-4">
			<Empty.Root>
				<Empty.Header>
					<Empty.Media variant="icon"><Building2 /></Empty.Media>
					<Empty.Title>{t('ws.none.title')}</Empty.Title>
					<Empty.Description>{t('ws.none.body')}</Empty.Description>
				</Empty.Header>
				<Empty.Content>
					<Button class="max-sm:h-10" onclick={newWorkspace}><Plus data-icon="inline-start" />{t('ws.new')}</Button>
				</Empty.Content>
			</Empty.Root>
		</div>
	{/snippet}

	{#snippet railLink(item: NavItem)}
		{@const active = item.match(page.url.pathname)}
		<!-- Narrow: the name and what the section is for; wide: the name is
		     already there, so only what it is for. -->
		<Tip text={wide ? t(item.desc) : `${t(item.label)}\n${t(item.desc)}`} side="right">
			{#snippet trigger(tip)}<a
					href={item.href}
					aria-label={t(item.label)}
					aria-current={active ? 'page' : undefined}
					{...tip}
					class="group/link relative flex h-10 items-center gap-3 rounded-lg px-[13px] text-[15px] whitespace-nowrap text-muted-foreground transition-colors hover:bg-accent/60 hover:text-foreground aria-[current=page]:bg-accent aria-[current=page]:font-medium aria-[current=page]:text-foreground"
				>
					<!-- the layer's wire colour shows on the icon of the open section only -->
					<item.icon
						class="size-[18px] shrink-0"
						style={item.layer && active ? `color: var(--layer-${item.layer})` : ''}
					/>
					<span class="truncate transition-opacity duration-[380ms] motion-reduce:transition-none {wide ? 'opacity-100' : 'opacity-0'}">{t(item.label)}</span>
				</a>{/snippet}
		</Tip>
	{/snippet}

	<div class="flex h-dvh flex-col overflow-hidden">
		<!-- One bar across the top: the mark on the left; the project, the
		     workspace and the account menu on the right. -->
		<header class="flex h-14 shrink-0 items-center gap-2 border-b bg-background px-3 md:h-16 md:gap-3 md:px-5">
			<a href="/" class="touch-area relative flex items-center gap-2.5" aria-label="capivaraflow">
				<Logo class="size-7 md:size-8" />
				<span class="font-display text-[16px] font-semibold tracking-tight">capivaraflow</span>
			</a>
			<div class="min-w-0 flex-1"></div>
			{#if workspace}<ProjectScope variant="bar" />{/if}
			{@render workspaceSwitch()}
			{@render userMenu()}
		</header>
		<div class="flex min-h-0 flex-1">
		<!-- Tablets and up: a rail on the left (icons only until there is room for labels). -->
		<!-- Collapsing only changes the width: icons keep a fixed inset (centred in
		     the narrow rail) and names fade, so nothing moves while it animates. -->
		<aside
			class="hidden shrink-0 flex-col overflow-hidden border-r bg-background px-3 py-4 transition-[width] duration-[380ms] motion-reduce:transition-none md:flex {wide ? 'w-60' : 'w-[72px]'}"
		>
			<nav class="grid grid-cols-[minmax(0,1fr)] gap-1" aria-label={t('Layers')}>
				{#each layers as item}{@render railLink(item)}{/each}
			</nav>
			<div class="-mx-3 my-3 border-t"></div>
			<nav class="grid grid-cols-[minmax(0,1fr)] gap-1" aria-label={t('Tools')}>
				{#each tools as item}{@render railLink(item)}{/each}
			</nav>
			<div class="flex-1"></div>
			<Tip text={wide ? t('Collapse sidebar') : t('Expand sidebar')} side="right">
				{#snippet trigger(tip)}<button
						{...tip}
						onclick={toggleRail}
						aria-label={wide ? t('Collapse sidebar') : t('Expand sidebar')}
						aria-expanded={wide}
						class="flex h-10 items-center gap-3 rounded-lg px-[13px] text-[14px] whitespace-nowrap text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
					>
						{#if wide}<PanelLeftClose class="size-[18px] shrink-0" />{:else}<PanelLeftOpen class="size-[18px] shrink-0" />{/if}<span
							class="truncate transition-opacity duration-[380ms] motion-reduce:transition-none {wide ? 'opacity-100' : 'opacity-0'}">{t('Collapse')}</span
						>
					</button>{/snippet}
			</Tip>
		</aside>

		<div class="flex min-w-0 flex-1 flex-col">
			{#if session.paused}
				<div class="flex shrink-0 items-start gap-2.5 border-b bg-muted px-4 py-2 text-sm sm:px-6" role="status">
					<CirclePause class="mt-0.5 size-4 shrink-0 text-muted-foreground" />
					<span class="min-w-0">{t('server.paused')}</span>
				</div>
			{/if}
			{#if updates.notice && !page.url.pathname.startsWith('/settings')}
				<div
					class="flex shrink-0 items-center gap-3 border-b bg-agent-soft px-4 py-2 text-sm sm:px-6"
					role="status"
				>
					<span class="min-w-0 flex-1 truncate">
						{t('update.banner', { version: updates.status?.latest?.version ?? '' })}
					</span>
					<a
						href="/settings/server#updates"
						class="shrink-0 font-medium text-agent-foreground hover:underline"
					>
						{t('update.review')}
					</a>
					<Tip text={t('update.later')}>
						{#snippet trigger(tip)}<button
								class="shrink-0 text-muted-foreground hover:text-foreground"
								onclick={() => updates.dismiss()}
								aria-label={t('update.later')}
								{...tip}
							>
								<X class="size-4" />
							</button>{/snippet}
					</Tip>
				</div>
			{/if}
			<LoadFailed editing={page.url.pathname.endsWith('/edit')} />
			<!-- The assistant's dock: its button in the corner, its panel at the right. -->
			<AssistantDock lift="5.25rem">
				<main class="min-h-0 flex-1 overflow-hidden">
					<!-- The frame draws once the user is known; the page follows with the catalogs. -->
					{#if session.loaded}
						{#key `${session.wsId} ${failures.round}`}
							{#if session.wsId || onSettings}{@render children()}{:else}{@render noWorkspace()}{/if}
						{/key}
					{/if}
				</main>
			</AssistantDock>
			<!-- Phones: the main sections in a bottom bar, within thumb reach. -->
			<nav
				class="grid shrink-0 grid-cols-5 border-t bg-background pb-[env(safe-area-inset-bottom)] md:hidden"
				aria-label={t('Main sections')}
			>
				{#each phoneBar as item}
					{@const active = item.match(page.url.pathname)}
					<a
						href={item.href}
						aria-current={active ? 'page' : undefined}
						class="relative flex min-w-0 flex-col items-center gap-1 px-1 pt-2.5 pb-2 text-[11px] leading-none text-muted-foreground aria-[current=page]:font-medium aria-[current=page]:text-foreground"
					>
						{#if active}<span
								class="absolute inset-x-4 top-0 h-[3px] rounded-b-sm"
								style:background={item.layer ? `var(--layer-${item.layer})` : 'var(--foreground)'}
							></span>{/if}
						<item.icon class="size-5" />
						<span class="w-full truncate text-center">{t(item.short ?? item.label)}</span>
					</a>
				{/each}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger
						class="relative flex min-w-0 flex-col items-center gap-1 px-1 pt-2.5 pb-2 text-[11px] leading-none {moreActive
							? 'font-medium text-foreground'
							: 'text-muted-foreground'}"
					>
						{#if moreActive}<span
								class="absolute inset-x-4 top-0 h-[3px] rounded-b-sm bg-foreground"
							></span>{/if}
						<Ellipsis class="size-5" />
						<span class="w-full truncate text-center">{t('More')}</span>
					</DropdownMenu.Trigger>
					<DropdownMenu.Content align="end" side="top" class="w-52">
						<DropdownMenu.Group>
							{#each phoneMore as item}
								<DropdownMenu.Item onclick={() => goto(item.href)}>
									<item.icon />{t(item.label)}
								</DropdownMenu.Item>
							{/each}
						</DropdownMenu.Group>
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			</nav>
		</div>
		</div>
	</div>
{/if}

<AskDialogs />
<Welcome />
