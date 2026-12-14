<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import {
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
		LayoutDashboard
	} from '@lucide/svelte';
	import { toggleMode, mode } from 'mode-watcher';
	import { api } from '#lib/api.js';
	import { session, loadSession, switchWorkspace } from '#lib/session.svelte.js';
	import { t, locales, setLocale, i18n } from '#lib/i18n/index.svelte.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as Avatar from '#lib/components/ui/avatar/index.js';
	import Logo from '../Logo.svelte';
	import AskDialogs from '#lib/ask/AskDialogs.svelte';
	import { updates } from '#lib/update/updates.svelte.js';

	let { children } = $props();

	onMount(async () => {
		// Ask whether the instance still needs its first account while loading
		// the session, instead of one after the other.
		const setup = api.get<{ needed: boolean }>('/setup').catch(() => ({ needed: false }));
		const sess = loadSession().catch(() => {
			/* api() redirects to /login on 401 */
		});
		if ((await setup).needed) return goto('/setup', { replaceState: true });
		await sess;
		if (session.user?.isAdmin) updates.load();
	});

	// Sections. Layers (each with its wire colour) come first; the tools that
	// serve all of them follow. Phones show the first four in a bottom bar
	// and the rest under "More".
	type NavItem = {
		href: string;
		label: string;
		short?: string;
		icon: any;
		layer?: string;
		match: (p: string) => boolean;
	};
	const nav: NavItem[] = [
		{
			href: '/',
			label: 'Automations',
			icon: Workflow,
			layer: 'flow',
			match: (p) => p === '/' || p.startsWith('/project/')
		},
		{
			href: '/data',
			label: 'Data',
			icon: Database,
			layer: 'data',
			match: (p) => p.startsWith('/data')
		},
		{
			href: '/apps',
			label: 'Apps',
			icon: LayoutDashboard,
			layer: 'apps',
			match: (p) => p.startsWith('/apps')
		},
		{
			href: '/infra',
			label: 'Infrastructure',
			short: 'Infra',
			icon: Server,
			layer: 'infra',
			match: (p) => p.startsWith('/infra')
		},
		{
			href: '/executions',
			label: 'Executions',
			icon: History,
			match: (p) => p.startsWith('/executions')
		},
		{
			href: '/credentials',
			label: 'Connections',
			icon: Plug,
			match: (p) => p.startsWith('/credentials')
		},
		{
			href: '/settings',
			label: 'Settings',
			icon: Settings,
			match: (p) => p.startsWith('/settings')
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
	const workspace = $derived(session.workspaces.find((w) => w.id === session.wsId));

	async function logout() {
		await api.post('/auth/logout').catch(() => {});
		goto('/login', { replaceState: true });
	}
	const initials = $derived(
		(session.user?.name ?? '')
			.split(/\s+/)
			.map((s) => s[0])
			.slice(0, 2)
			.join('')
			.toUpperCase()
	);
</script>

{#snippet userMenu()}
	<DropdownMenu.Root>
		<DropdownMenu.Trigger
			class="rounded-md focus-visible:outline-2"
			aria-label={session.user?.name}
		>
			<Avatar.Root class="size-8 rounded-md">
				<Avatar.Fallback
					class="rounded-md bg-primary text-[11px] font-semibold text-primary-foreground"
				>
					{initials}
				</Avatar.Fallback>
			</Avatar.Root>
		</DropdownMenu.Trigger>
		<DropdownMenu.Content align="end" class="w-60">
			<DropdownMenu.Group>
				<DropdownMenu.Label class="font-normal">
					<div class="font-medium">{session.user?.name}</div>
					<div class="truncate text-xs text-muted-foreground">{session.user?.email}</div>
				</DropdownMenu.Label>
			</DropdownMenu.Group>
			<DropdownMenu.Separator />
			<DropdownMenu.Group>
				<DropdownMenu.Item onclick={toggleMode}>
					{#if mode.current === 'dark'}<Sun />{:else}<Moon />{/if}
					{mode.current === 'dark' ? t('Light') : t('Dark')}
				</DropdownMenu.Item>
				<DropdownMenu.Sub>
					<DropdownMenu.SubTrigger><Languages />{t('Language')}</DropdownMenu.SubTrigger>
					<DropdownMenu.SubContent>
						<DropdownMenu.Group>
							{#each locales as l}
								<DropdownMenu.Item onclick={() => setLocale(l.id)}>
									<span class="flex-1">{l.label}</span>
									{#if i18n.locale === l.id}<Check />{/if}
								</DropdownMenu.Item>
							{/each}
						</DropdownMenu.Group>
					</DropdownMenu.SubContent>
				</DropdownMenu.Sub>
			</DropdownMenu.Group>
			<DropdownMenu.Separator />
			<DropdownMenu.Group>
				<DropdownMenu.Item onclick={logout}><LogOut />{t('Sign out')}</DropdownMenu.Item>
			</DropdownMenu.Group>
		</DropdownMenu.Content>
	</DropdownMenu.Root>
{/snippet}

{#if inEditor}
	<!-- The editor has its own frame; it starts once the session is known. -->
	{#if session.loaded}
		{#key session.wsId}
			{@render children()}
		{/key}
	{/if}
{:else}
	{#snippet workspaceSwitch(compact: boolean)}
		{#if session.workspaces.length > 1}
			<DropdownMenu.Root>
				<DropdownMenu.Trigger
					class="flex min-w-0 items-center gap-1.5 rounded-md px-2 py-1 text-sm text-muted-foreground hover:bg-accent hover:text-foreground"
				>
					<span class={compact ? 'max-w-28 truncate' : 'flex-1 truncate text-left'}>
						{workspace?.name}
					</span><ChevronsUpDown class="size-3.5 shrink-0" />
				</DropdownMenu.Trigger>
				<DropdownMenu.Content align="start">
					<DropdownMenu.Group>
						{#each session.workspaces as w}
							<DropdownMenu.Item onclick={() => switchWorkspace(w.id)}>
								<span class="flex-1 truncate">{w.name}</span>
								{#if w.id === session.wsId}<Check />{/if}
							</DropdownMenu.Item>
						{/each}
					</DropdownMenu.Group>
				</DropdownMenu.Content>
			</DropdownMenu.Root>
		{:else if workspace}
			<span class="min-w-0 truncate px-2 text-sm text-muted-foreground">{workspace.name}</span>
		{/if}
	{/snippet}

	{#snippet railLink(item: NavItem)}
		{@const active = item.match(page.url.pathname)}
		<Tip text={t(item.label)} side="right">
			{#snippet trigger(tip)}<a
					href={item.href}
					aria-label={t(item.label)}
					aria-current={active ? 'page' : undefined}
					{...tip}
					class="group/link relative flex h-10 items-center gap-3 rounded-md px-3 text-[15px] text-muted-foreground transition-colors hover:bg-accent hover:text-foreground aria-[current=page]:bg-card aria-[current=page]:font-medium aria-[current=page]:text-foreground aria-[current=page]:shadow-[var(--node-shadow)] md:justify-center md:px-0 lg:justify-start lg:px-3"
				>
					{#if item.layer}
						<!-- the layer's wire: a short coloured lead on the left edge -->
						<span
							class="absolute inset-y-2.5 left-0 w-[3px] rounded-r-sm opacity-60 group-aria-[current=page]/link:opacity-100"
							style:background="var(--layer-{item.layer})"
						></span>
					{/if}
					<item.icon
						class="size-[18px] shrink-0"
						style={item.layer && active ? `color: var(--layer-${item.layer})` : ''}
					/>
					<span class="truncate md:hidden lg:inline">{t(item.label)}</span>
				</a>{/snippet}
		</Tip>
	{/snippet}

	<div class="flex h-dvh overflow-hidden">
		<!-- Tablets and up: a rail on the left (icons only until there is room for labels). -->
		<aside
			class="hidden w-[68px] shrink-0 flex-col border-r bg-background px-2.5 py-3 md:flex lg:w-60"
		>
			<a
				href="/"
				class="mb-5 flex h-9 items-center gap-2.5 px-1.5 md:justify-center lg:justify-start"
				aria-label="llmflow"
			>
				<Logo class="size-8 shrink-0" />
				<span class="font-display text-[19px] font-semibold tracking-tight md:hidden lg:inline">
					llmflow
				</span>
			</a>
			<nav class="grid gap-1" aria-label={t('Layers')}>
				{#each layers as item}{@render railLink(item)}{/each}
			</nav>
			<div class="my-3 border-t"></div>
			<nav class="grid gap-1" aria-label={t('Tools')}>
				{#each tools as item}{@render railLink(item)}{/each}
			</nav>
			<div class="flex-1"></div>
			<div class="flex items-center gap-2 border-t pt-3 md:flex-col lg:flex-row">
				{@render userMenu()}
				<div class="hidden min-w-0 flex-1 lg:block">{@render workspaceSwitch(false)}</div>
			</div>
		</aside>

		<div class="flex min-w-0 flex-1 flex-col">
			<!-- Phones: a slim top bar with the workspace and the account. -->
			<header class="flex h-13 shrink-0 items-center gap-2 border-b bg-background px-3 md:hidden">
				<a href="/" class="flex items-center gap-2" aria-label="llmflow">
					<Logo class="size-7" />
					<span class="font-display text-[17px] font-semibold tracking-tight">llmflow</span>
				</a>
				<div class="min-w-0 flex-1"></div>
				{@render workspaceSwitch(true)}
				{@render userMenu()}
			</header>
			{#if updates.notice && !page.url.pathname.startsWith('/settings')}
				<div
					class="flex shrink-0 items-center gap-3 border-b bg-agent-soft px-4 py-2 text-sm sm:px-6"
					role="status"
				>
					<span class="min-w-0 flex-1 truncate">
						{t('update.banner', { version: updates.status?.latest?.version ?? '' })}
					</span>
					<a
						href="/settings#updates"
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
			<main class="min-h-0 flex-1 overflow-hidden">
				<!-- The frame draws at once; the page follows as soon as the session is in. -->
				{#if session.loaded}
					{#key session.wsId}
						{@render children()}
					{/key}
				{/if}
			</main>
			<!-- Phones: the main sections in a bottom bar, within thumb reach. -->
			<nav
				class="grid shrink-0 grid-cols-5 border-t bg-background pb-[env(safe-area-inset-bottom)] md:hidden"
				aria-label="Main"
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
{/if}

<AskDialogs />
