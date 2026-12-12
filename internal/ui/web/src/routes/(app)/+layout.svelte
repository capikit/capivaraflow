<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { Workflow, History, KeyRound, Settings, LogOut, Moon, Sun, Languages, Check } from '@lucide/svelte';
	import { toggleMode, mode } from 'mode-watcher';
	import { api } from '#lib/api.js';
	import { session, loadSession, switchWorkspace } from '#lib/session.svelte.js';
	import { t, locales, setLocale, i18n } from '#lib/i18n/index.svelte.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '#lib/components/ui/tooltip/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';

	let { children } = $props();

	onMount(async () => {
		try {
			const s = await api.get<{ needed: boolean }>('/setup');
			if (s.needed) return goto('/setup', { replaceState: true });
			await loadSession();
		} catch {
			/* api() redirects to /login on 401 */
		}
	});

	const nav = [
		{ href: '/', label: 'Workflows', Icon: Workflow, match: (p: string) => p === '/' || p.startsWith('/workflow') },
		{ href: '/executions', label: 'Executions', Icon: History, match: (p: string) => p.startsWith('/executions') },
		{ href: '/credentials', label: 'Credentials', Icon: KeyRound, match: (p: string) => p.startsWith('/credentials') },
		{ href: '/settings', label: 'Settings', Icon: Settings, match: (p: string) => p.startsWith('/settings') }
	];

	async function logout() {
		await api.post('/auth/logout').catch(() => {});
		goto('/login', { replaceState: true });
	}
	const initials = $derived(
		(session.user?.name ?? '?').split(/\s+/).map((s) => s[0]).slice(0, 2).join('').toUpperCase()
	);
</script>

{#if !session.loaded}
	<div class="grid h-dvh place-items-center"><Spinner class="size-5 text-muted-foreground" /></div>
{:else}
	<Tooltip.Provider delayDuration={300}>
		<div class="flex h-dvh overflow-hidden">
			<nav class="flex w-14 shrink-0 flex-col items-center gap-1 border-r bg-sidebar py-3" aria-label="Main">
				<a href="/" class="mb-3 grid size-9 place-items-center" aria-label="llmflow">
					<img src="/favicon.svg" alt="" class="size-8" />
				</a>
				{#each nav as item}
					{@const active = item.match(page.url.pathname)}
					<Tooltip.Root>
						<Tooltip.Trigger>
							{#snippet child({ props })}
								<a
									{...props}
									href={item.href}
									aria-label={t(item.label)}
									aria-current={active ? 'page' : undefined}
									class="grid size-9 place-items-center rounded-lg text-muted-foreground transition-colors hover:bg-sidebar-accent hover:text-foreground aria-[current=page]:bg-sidebar-accent aria-[current=page]:text-foreground"
								>
									<item.Icon class="size-[18px]" strokeWidth={1.8} />
								</a>
							{/snippet}
						</Tooltip.Trigger>
						<Tooltip.Content side="right">{t(item.label)}</Tooltip.Content>
					</Tooltip.Root>
				{/each}
				<div class="flex-1"></div>
				<DropdownMenu.Root>
					<DropdownMenu.Trigger
						class="grid size-8 place-items-center rounded-full bg-primary text-[11px] font-semibold text-primary-foreground"
						aria-label={session.user?.name}
					>
						{initials}
					</DropdownMenu.Trigger>
					<DropdownMenu.Content side="right" align="end" class="w-60">
						<DropdownMenu.Label class="font-normal">
							<div class="font-medium">{session.user?.name}</div>
							<div class="truncate text-xs text-muted-foreground">{session.user?.email}</div>
						</DropdownMenu.Label>
						{#if session.workspaces.length > 1}
							<DropdownMenu.Separator />
							{#each session.workspaces as w}
								<DropdownMenu.Item onclick={() => switchWorkspace(w.id)}>
									<span class="flex-1 truncate">{w.name}</span>
									{#if w.id === session.wsId}<Check class="size-4" />{/if}
								</DropdownMenu.Item>
							{/each}
						{/if}
						<DropdownMenu.Separator />
						<DropdownMenu.Item onclick={toggleMode}>
							{#if mode.current === 'dark'}<Sun class="size-4" />{:else}<Moon class="size-4" />{/if}
							{mode.current === 'dark' ? t('Light') : t('Dark')}
						</DropdownMenu.Item>
						<DropdownMenu.Sub>
							<DropdownMenu.SubTrigger><Languages class="size-4" />{t('Language')}</DropdownMenu.SubTrigger>
							<DropdownMenu.SubContent>
								{#each locales as l}
									<DropdownMenu.Item onclick={() => setLocale(l.id)}>
										<span class="flex-1">{l.label}</span>
										{#if i18n.locale === l.id}<Check class="size-4" />{/if}
									</DropdownMenu.Item>
								{/each}
							</DropdownMenu.SubContent>
						</DropdownMenu.Sub>
						<DropdownMenu.Separator />
						<DropdownMenu.Item onclick={logout}><LogOut class="size-4" />{t('Sign out')}</DropdownMenu.Item>
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			</nav>
			<div class="min-w-0 flex-1 overflow-hidden">
				{#key session.wsId}
					{@render children()}
				{/key}
			</div>
		</div>
	</Tooltip.Provider>
{/if}
