<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { LogOut, X, Moon, Sun, Languages, Check, Palette, ChevronsUpDown, FolderKanban, History, Server, Plug, Settings } from '@lucide/svelte';
	import { toggleMode, mode } from 'mode-watcher';
	import { api } from '#lib/api.js';
	import { session, loadSession, switchWorkspace } from '#lib/session.svelte.js';
	import { t, locales, setLocale, i18n } from '#lib/i18n/index.svelte.js';
	import { themes, theme, setTheme } from '#lib/theme.svelte.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as Avatar from '#lib/components/ui/avatar/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import Logo from '../Logo.svelte';
	import { updates } from '#lib/update/updates.svelte.js';

	let { children } = $props();

	onMount(async () => {
		try {
			const s = await api.get<{ needed: boolean }>('/setup');
			if (s.needed) return goto('/setup', { replaceState: true });
			await loadSession();
			if (session.user?.isAdmin) updates.load();
		} catch {
			/* api() redirects to /login on 401 */
		}
	});

	const nav = [
		{ href: '/', label: 'Projects', icon: FolderKanban, match: (p: string) => p === '/' || p.startsWith('/project/') },
		{ href: '/executions', label: 'Executions', icon: History, match: (p: string) => p.startsWith('/executions') },
		{ href: '/infra', label: 'Infrastructure', icon: Server, match: (p: string) => p.startsWith('/infra') },
		{ href: '/credentials', label: 'Connections', icon: Plug, match: (p: string) => p.startsWith('/credentials') },
		{ href: '/settings', label: 'Settings', icon: Settings, match: (p: string) => p.startsWith('/settings') }
	];
	// The editor is a full-screen workspace with its own header.
	const inEditor = $derived(page.url.pathname.startsWith('/workflow/'));
	const workspace = $derived(session.workspaces.find((w) => w.id === session.wsId));

	async function logout() {
		await api.post('/auth/logout').catch(() => {});
		goto('/login', { replaceState: true });
	}
	const initials = $derived(
		(session.user?.name ?? '?').split(/\s+/).map((s) => s[0]).slice(0, 2).join('').toUpperCase()
	);
</script>

{#snippet userMenu()}
	<DropdownMenu.Root>
		<DropdownMenu.Trigger class="rounded-full focus-visible:outline-2" aria-label={session.user?.name}>
			<Avatar.Root class="size-8">
				<Avatar.Fallback class="bg-primary text-[11px] font-semibold text-primary-foreground">{initials}</Avatar.Fallback>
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
					<DropdownMenu.SubTrigger><Palette />{t('Theme')}</DropdownMenu.SubTrigger>
					<DropdownMenu.SubContent>
						<DropdownMenu.Group>
							{#each themes as th}
								<DropdownMenu.Item onclick={() => setTheme(th.id)}>
									<span class="flex -space-x-0.5" aria-hidden="true">
										{#each th.swatch as c}<span class="size-3 rounded-full ring-1 ring-border" style:background={c}></span>{/each}
									</span>
									<span class="flex-1">{t('theme.' + th.id)}</span>
									{#if theme.current === th.id}<Check />{/if}
								</DropdownMenu.Item>
							{/each}
						</DropdownMenu.Group>
					</DropdownMenu.SubContent>
				</DropdownMenu.Sub>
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

{#if !session.loaded}
	<div class="grid h-dvh place-items-center"><Spinner class="text-muted-foreground" /></div>
{:else if inEditor}
	{#key session.wsId}
		{@render children()}
	{/key}
{:else}
	<div class="flex h-dvh flex-col overflow-hidden">
		<header class="flex h-14 shrink-0 items-center gap-3 border-b bg-card/80 px-4 backdrop-blur md:gap-6 md:px-5">
			<a href="/" class="flex items-center gap-2" aria-label="llmflow">
				<Logo class="size-7" />
				<span class="text-[15px] font-semibold tracking-tight">llmflow</span>
			</a>
			<nav class="hidden h-full items-stretch gap-1 md:flex" aria-label="Main">
				{#each nav as item}
					{@const active = item.match(page.url.pathname)}
					<a
						href={item.href}
						aria-current={active ? 'page' : undefined}
						class="relative flex items-center px-3 text-sm text-muted-foreground transition-colors hover:text-foreground aria-[current=page]:font-medium aria-[current=page]:text-foreground aria-[current=page]:after:absolute aria-[current=page]:after:inset-x-3 aria-[current=page]:after:-bottom-px aria-[current=page]:after:h-0.5 aria-[current=page]:after:rounded-full aria-[current=page]:after:bg-primary"
					>
						{t(item.label)}
					</a>
				{/each}
			</nav>
			<div class="flex-1"></div>
			{#if session.workspaces.length > 1}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger class="flex min-w-0 items-center gap-1.5 rounded-md px-2 py-1 text-sm text-muted-foreground hover:bg-accent hover:text-foreground">
						<span class="max-w-36 truncate">{workspace?.name}</span><ChevronsUpDown class="size-3.5 shrink-0" />
					</DropdownMenu.Trigger>
					<DropdownMenu.Content align="end">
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
				<span class="max-w-36 truncate text-sm text-muted-foreground">{workspace.name}</span>
			{/if}
			{@render userMenu()}
		</header>
		{#if updates.notice && !page.url.pathname.startsWith('/settings')}
			<div class="flex shrink-0 items-center gap-3 border-b bg-agent-soft px-4 py-2 text-sm sm:px-6" role="status">
				<span class="min-w-0 flex-1 truncate">{t('update.banner', { version: updates.status?.latest?.version ?? '' })}</span>
				<a href="/settings#updates" class="shrink-0 font-medium text-agent hover:underline">{t('update.review')}</a>
				<button class="shrink-0 text-muted-foreground hover:text-foreground" onclick={() => updates.dismiss()} aria-label={t('update.later')} title={t('update.later')}><X class="size-4" /></button>
			</div>
		{/if}
		<main class="min-h-0 flex-1 overflow-hidden">
			{#key session.wsId}
				{@render children()}
			{/key}
		</main>
		<!-- Phones: the sections move to a bottom bar, within thumb reach. -->
		<nav class="grid shrink-0 grid-cols-5 border-t bg-card pb-[env(safe-area-inset-bottom)] md:hidden" aria-label="Main">
			{#each nav as item}
				{@const active = item.match(page.url.pathname)}
				<a
					href={item.href}
					aria-current={active ? 'page' : undefined}
					class="flex min-w-0 flex-col items-center gap-1 px-1 pt-2 pb-1.5 text-[10px] leading-none text-muted-foreground aria-[current=page]:font-medium aria-[current=page]:text-primary"
				>
					<item.icon class="size-5" />
					<span class="w-full truncate text-center">{t(item.label)}</span>
				</a>
			{/each}
		</nav>
	</div>
{/if}
