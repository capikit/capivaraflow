<script lang="ts">
	// The server's accounts, for its administrators: who is one, who is
	// switched off, when each last signed in, and what to do about a lost
	// password or a device left signed in.
	import { onMount } from 'svelte';
	import { Ellipsis, KeyRound, LogOut, Pencil, Plus, ShieldCheck, ShieldOff, UserCheck, UserX } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { session } from '#lib/session.svelte.js';
	import { t, i18n, relTime } from '#lib/i18n/index.svelte.js';
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as ContextMenu from '#lib/components/ui/context-menu/index.js';
	import type { User } from '#lib/types.js';

	let users = $state<User[]>([]);
	let nu = $state({ name: '', email: '', password: '' });
	let adding = $state(false);
	/** The account being edited (name, e-mail) or given a password. */
	let editing = $state<User | null>(null);
	let form = $state({ name: '', email: '' });
	let pwFor = $state<User | null>(null);
	let pw = $state('');
	let busy = $state(false);

	const err = (e: unknown) => toast.error(e instanceof ApiError ? e.message : t('error.generic'));
	const me = (u: User) => u.id === session.user?.id;

	async function load() {
		users = await api.get<User[]>('/users').catch(() => []);
	}
	onMount(load);

	async function create(e: SubmitEvent) {
		e.preventDefault();
		try {
			await api.post('/users', { ...nu, locale: i18n.locale });
			nu = { name: '', email: '', password: '' };
			adding = false;
			await load();
			toast.success(t('Saved'));
		} catch (e) {
			err(e);
		}
	}
	async function patch(u: User, body: Record<string, unknown>, done: string) {
		try {
			await api.patch(`/users/${u.id}`, body);
			await load();
			toast.success(done);
		} catch (e) {
			err(e);
		}
	}
	function edit(u: User) {
		form = { name: u.name, email: u.email };
		editing = u;
	}
	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!editing) return;
		busy = true;
		await patch(editing, form, t('Saved'));
		busy = false;
		editing = null;
	}
	async function setAdmin(u: User, on: boolean) {
		const ok = await confirmAction({
			title: t(on ? 'users.admin.grant.title' : 'users.admin.revoke.title', { name: u.name }),
			body: t(on ? 'users.admin.grant.body' : 'users.admin.revoke.body'),
			action: t(on ? 'users.admin.grant' : 'users.admin.revoke'),
			destructive: !on
		});
		if (ok) await patch(u, { isAdmin: on }, t('Saved'));
	}
	async function setDisabled(u: User, on: boolean) {
		if (on) {
			const ok = await confirmAction({
				title: t('users.disable.title', { name: u.name }),
				body: t('users.disable.body'),
				action: t('users.disable'),
				destructive: true
			});
			if (!ok) return;
		}
		await patch(u, { disabled: on }, t(on ? 'users.disabled.done' : 'users.enabled.done'));
	}
	async function signOut(u: User) {
		const ok = await confirmAction({
			title: t('users.signout.title', { name: u.name }),
			body: t('users.signout.body'),
			action: t('users.signout'),
			destructive: true
		});
		if (!ok) return;
		try {
			await api.post(`/users/${u.id}/signout`);
			toast.success(t('users.signout.done'));
		} catch (e) {
			err(e);
		}
	}
	async function savePassword(e: SubmitEvent) {
		e.preventDefault();
		if (!pwFor) return;
		busy = true;
		try {
			await api.post(`/users/${pwFor.id}/password`, { password: pw });
			toast.success(t('users.password.done'));
			pwFor = null;
			pw = '';
		} catch (e) {
			err(e);
		} finally {
			busy = false;
		}
	}
</script>

<!-- The same actions from the "…" button and from a right click on the row. -->
{#snippet actions(u: User, Menu: typeof DropdownMenu | typeof ContextMenu)}
	<Menu.Item onclick={() => edit(u)}><Pencil />{t('users.edit')}</Menu.Item>
	<Menu.Item onclick={() => ((pw = ''), (pwFor = u))}><KeyRound />{t('users.password')}</Menu.Item>
	<Menu.Item onclick={() => signOut(u)}><LogOut />{t('users.signout')}</Menu.Item>
	{#if !me(u)}
		<Menu.Separator />
		{#if u.isAdmin}
			<Menu.Item onclick={() => setAdmin(u, false)}><ShieldOff />{t('users.admin.revoke')}</Menu.Item>
		{:else}
			<Menu.Item onclick={() => setAdmin(u, true)}><ShieldCheck />{t('users.admin.grant')}</Menu.Item>
		{/if}
		{#if u.disabledAt}
			<Menu.Item onclick={() => setDisabled(u, false)}><UserCheck />{t('users.enable')}</Menu.Item>
		{:else}
			<Menu.Item variant="destructive" onclick={() => setDisabled(u, true)}><UserX />{t('users.disable')}</Menu.Item>
		{/if}
	{/if}
{/snippet}

<ul class="divide-y rounded-xl border bg-card">
	{#each users as u (u.id)}
		<ContextMenu.Root>
			<ContextMenu.Trigger>
				{#snippet child({ props })}
					<li {...props} class="flex items-center gap-3 px-4 py-3 text-sm" class:opacity-60={!!u.disabledAt}>
						<div class="min-w-0 flex-1">
							<p class="flex flex-wrap items-center gap-2 font-medium">
								<span class="truncate">{u.name}</span>
								{#if me(u)}<Badge variant="outline">{t('You')}</Badge>{/if}
								{#if u.isAdmin}<Badge variant="secondary">{t('Administrator')}</Badge>{/if}
								{#if u.disabledAt}<Badge variant="outline">{t('Disabled')}</Badge>{/if}
							</p>
							<p class="mt-0.5 flex flex-wrap gap-x-3 text-xs text-muted-foreground">
								<span class="truncate">{u.email}</span>
								<span>{u.lastLoginAt ? t('users.lastLogin', { when: relTime(u.lastLoginAt) }) : t('users.neverLoggedIn')}</span>
							</p>
						</div>
						<DropdownMenu.Root>
							<DropdownMenu.Trigger>
								{#snippet child({ props })}
									<Button {...props} variant="ghost" size="icon-sm" aria-label={t('users.actions', { name: u.name })}><Ellipsis /></Button>
								{/snippet}
							</DropdownMenu.Trigger>
							<DropdownMenu.Content align="end">{@render actions(u, DropdownMenu)}</DropdownMenu.Content>
						</DropdownMenu.Root>
					</li>
				{/snippet}
			</ContextMenu.Trigger>
			<ContextMenu.Content>{@render actions(u, ContextMenu)}</ContextMenu.Content>
		</ContextMenu.Root>
	{/each}
</ul>

{#if adding}
	<form class="mt-4 grid gap-2 sm:grid-cols-[1fr_1fr_1fr_auto]" onsubmit={create}>
		<Input placeholder={t('Name')} aria-label={t('Name')} bind:value={nu.name} required />
		<Input type="email" placeholder={t('E-mail')} aria-label={t('E-mail')} bind:value={nu.email} required />
		<Input
			type="password"
			autocomplete="new-password"
			placeholder={t('Password')}
			aria-label={t('Password')}
			bind:value={nu.password}
			required
			minlength={8}
			maxlength={256}
		/>
		<div class="flex gap-2">
			<Button type="submit">{t('users.create')}</Button>
			<Button type="button" variant="ghost" onclick={() => (adding = false)}>{t('Cancel')}</Button>
		</div>
	</form>
	<p class="mt-2 text-xs text-muted-foreground">{t('users.create.hint')}</p>
{:else}
	<Button class="mt-4" variant="outline" onclick={() => (adding = true)}><Plus data-icon="inline-start" />{t('New user')}</Button>
{/if}

<Dialog.Root open={!!editing} onOpenChange={(o) => !o && (editing = null)}>
	<Dialog.Content class="sm:max-w-md">
		<form class="grid gap-4" onsubmit={save}>
			<Dialog.Header>
				<Dialog.Title>{t('users.edit')}</Dialog.Title>
				<Dialog.Description>{editing?.email}</Dialog.Description>
			</Dialog.Header>
			<div class="grid gap-2">
				<Label for="u-name">{t('Name')}</Label>
				<Input id="u-name" bind:value={form.name} required />
			</div>
			<div class="grid gap-2">
				<Label for="u-email">{t('E-mail')}</Label>
				<Input id="u-email" type="email" bind:value={form.email} required />
			</div>
			<Dialog.Footer>
				<Button type="button" variant="ghost" onclick={() => (editing = null)}>{t('Cancel')}</Button>
				<Button type="submit" disabled={busy}>{t('Save')}</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>

<Dialog.Root open={!!pwFor} onOpenChange={(o) => !o && (pwFor = null)}>
	<Dialog.Content class="sm:max-w-md">
		<form class="grid gap-4" onsubmit={savePassword}>
			<Dialog.Header>
				<Dialog.Title>{t('users.password.title', { name: pwFor?.name ?? '' })}</Dialog.Title>
				<Dialog.Description>{t('users.password.body')}</Dialog.Description>
			</Dialog.Header>
			<div class="grid gap-2">
				<Label for="u-pw">{t('New password')}</Label>
				<Input id="u-pw" type="password" autocomplete="new-password" bind:value={pw} required minlength={8} maxlength={256} />
			</div>
			<Dialog.Footer>
				<Button type="button" variant="ghost" onclick={() => (pwFor = null)}>{t('Cancel')}</Button>
				<Button type="submit" disabled={busy}>{t('users.password.save')}</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
