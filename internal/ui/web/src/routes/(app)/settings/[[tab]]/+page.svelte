<script lang="ts">
	import { reveal } from '#lib/motion.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { confirmAction, askText } from '#lib/ask/ask.svelte.js';
	import { onMount } from 'svelte';
	import UpdatePanel from '#lib/update/UpdatePanel.svelte';
	import HttpsPanel from '#lib/https/HttpsPanel.svelte';
	import BackupsPanel from '#lib/backup/BackupsPanel.svelte';
	import ManifestsPanel from '#lib/manifests/ManifestsPanel.svelte';
	import ModulesPanel from '#lib/modules/ModulesPanel.svelte';
	import InvitesPanel from '#lib/invites/InvitesPanel.svelte';
	import UsersPanel from '#lib/users/UsersPanel.svelte';
	import ProvidersPanel from '#lib/workspace/ProvidersPanel.svelte';
	import MembersPanel from '#lib/workspace/MembersPanel.svelte';
	import ActivityLog from '#lib/audit/ActivityLog.svelte';
	import WorkspaceName from '#lib/workspace/WorkspaceName.svelte';
	import DeleteWorkspace from '#lib/workspace/DeleteWorkspace.svelte';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { Plus, Trash2, Copy, KeyRound, Terminal, UserRound, Building2, Server, Settings, Plug } from '@lucide/svelte';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { session, ws, can, chooseLocale } from '#lib/session.svelte.js';
	import { t, locales, i18n, relTime, type Locale } from '#lib/i18n/index.svelte.js';
	import { setMode, userPrefersMode } from 'mode-watcher';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { cn } from '#lib/utils.js';
	import type { User } from '#lib/types.js';

	type Key = {
		id: string;
		name: string;
		prefix: string;
		scopes: string[];
		readOnly: boolean;
		createdAt: string;
		lastUsedAt?: string;
		workspaceId?: string;
		signIn?: boolean;
	};

	// The page in tabs, one per reach, the same split as the command line
	// (capi workspace, capi admin): what is mine, what is this workspace's, and
	// (for the server's administrators) what is the whole server's, accounts
	// included. The tab is the path (/settings/workspace); /settings is my
	// account. Older links (?tab=, /settings/users, or a # naming a section)
	// still land on the right tab.
	const anchors: Record<string, string> = { profile: 'account', name: 'workspace', providers: 'workspace', connections: 'workspace', members: 'workspace', delete: 'workspace', users: 'server', invites: 'server', https: 'server', backups: 'server', manifests: 'server', modules: 'server', updates: 'server' };
	const tabs = $derived([
		{ id: 'account', label: 'settings.tab.account', icon: UserRound },
		...(session.wsId ? [{ id: 'workspace', label: 'Workspace', icon: Building2 }] : []),
		...(session.user?.isAdmin
			? [
					{ id: 'server', label: 'settings.tab.server', icon: Server }
				]
			: [])
	]);
	const workspaceName = $derived(ws()?.system ? t('ws.system') : (ws()?.name ?? ''));
	/** Its owner's to rename and delete; the system one is the server's. */
	const owned = $derived(can('workspace') && !ws()?.system);
	const settingsPath = (id: string) => (id === 'account' ? '/settings' : `/settings/${id}`);
	// An old ?tab= address becomes the path, so the address bar stays clean.
	$effect(() => {
		const old = page.url.searchParams.get('tab') ?? (page.params.tab === 'users' ? 'users' : '');
		if (old) goto(old === 'users' ? '/settings/server#users' : settingsPath(old) + page.url.hash, { replaceState: true });
	});
	const tab = $derived.by(() => {
		const want = page.params.tab ?? page.url.searchParams.get('tab') ?? anchors[page.url.hash.slice(1)] ?? 'account';
		return tabs.some((x) => x.id === want) ? want : 'account';
	});
	// A link with a # (the update notice, "Profile and password") scrolls to its section once the tab shows it.
	$effect(() => {
		const id = page.url.hash.slice(1);
		if (id && anchors[id] === tab) requestAnimationFrame(() => document.getElementById(id)?.scrollIntoView({ block: 'start' }));
	});

	// Who the open tab concerns, said on top of it; the server's sections, to
	// jump to, since that tab is long.
	const reach = $derived(
		tab === 'workspace'
			? t('settings.reach.workspace', { name: workspaceName })
			: t(tab === 'server' ? 'settings.reach.server' : 'settings.reach.account')
	);
	const serverSections = [
		['updates', 'Updates'],
		['users', 'Users'],
		['invites', 'Invites'],
		['https', 'Domain and HTTPS'],
		['backups', 'Backups'],
		['modules', 'Modules'],
		['manifests', 'Manifests folder'],
		['activity', 'Activity']
	];

	let keys = $state<Key[]>([]);
	let newToken = $state('');

	let keyName = $state('');
	let keyAccess = $state<'api' | 'mcp' | 'both'>('api');
	let keyReadOnly = $state(false);
	let newTokenMCP = $state(false);
	const mcpURL = typeof location === 'undefined' ? '/mcp' : `${location.origin}/mcp`;
	let profile = $state({ name: session.user?.name ?? '', currentPassword: '', newPassword: '' });

	const err = (e: unknown) => toast.error(e instanceof ApiError ? e.message : t('error.generic'));

	onMount(async () => {
		keys = await api.get<Key[]>('/api-keys').catch(() => []);
	});

	async function createKey(e: SubmitEvent) {
		e.preventDefault();
		try {
			const scopes = keyAccess === 'both' ? ['api', 'mcp'] : [keyAccess];
			const r = await api.post<{ token: string }>('/api-keys', {
				name: keyName,
				scopes,
				readOnly: keyReadOnly
			});
			newToken = r.token;
			newTokenMCP = scopes.includes('mcp');
			keyName = '';
			keyReadOnly = false;
			keys = await api.get<Key[]>('/api-keys');
		} catch (e) {
			err(e);
		}
	}
	async function delKey(k: Key) {
		if (!(await confirmAction({ title: t('confirm.delete', { name: k.name }), body: t('apikey.delete.body'), action: t('Delete'), destructive: true }))) return;
		try {
			await api.del(`/api-keys/${k.id}`);
			keys = keys.filter((x) => x.id !== k.id);
		} catch (e) {
			err(e); // it still works, so it stays in the list
		}
	}
	async function saveProfile(e: SubmitEvent) {
		e.preventDefault();
		try {
			const r = await api.patch<{ user: User }>('/auth/me', {
				name: profile.name,
				locale: i18n.locale,
				currentPassword: profile.currentPassword,
				newPassword: profile.newPassword
			});
			session.user = r.user;
			profile.currentPassword = profile.newPassword = '';
			toast.success(t('Saved'));
		} catch (e) {
			err(e);
		}
	}
</script>

<svelte:head><title>{t('Settings')} · capivaraflow</title></svelte:head>

{#snippet section(title: string, body: string, content: import('svelte').Snippet, id?: string)}
	<section
		{id}
		class:scroll-mt-6={!!id}
		class="grid gap-6 border-t py-10 first:border-t-0 first:pt-0 md:grid-cols-[220px_minmax(0,1fr)]"
	>
		<div>
			<h2 class="font-semibold">{title}</h2>
			{#if body}<p class="mt-1 text-[13px] text-muted-foreground">{body}</p>{/if}
		</div>
		<div class="min-w-0">{@render content()}</div>
	</section>
{/snippet}

<div class="h-full overflow-y-auto">
	<div class="page-frame">
		<div class="mb-8"><PageHeader icon={Settings} title={t('Settings')} /></div>

		{#snippet profileForm()}
			<form class="max-w-md" onsubmit={saveProfile}>
				<Field.Group class="gap-4">
					<Field.Field>
						<Field.Label for="me-name">{t('Name')}</Field.Label>
						<Input id="me-name" bind:value={profile.name} />
					</Field.Field>
					<div class="grid grid-cols-2 gap-4">
						<Field.Field>
							<Field.Label for="me-lang">{t('Language')}</Field.Label>
							<OptionSelect
								id="me-lang"
								value={i18n.locale}
								options={locales.map((l) => ({ value: l.id, label: l.label }))}
								onValueChange={(v) => chooseLocale(v as Locale)}
							/>
						</Field.Field>
						<Field.Field>
							<Field.Label for="me-theme">{t('Color mode')}</Field.Label>
							<OptionSelect
								id="me-theme"
								value={userPrefersMode.current}
								options={[
									{ value: 'system', label: t('System') },
									{ value: 'light', label: t('Light') },
									{ value: 'dark', label: t('Dark') }
								]}
								onValueChange={(v) => setMode(v as any)}
							/>
						</Field.Field>
					</div>
					<div class="grid grid-cols-2 gap-4">
						<Field.Field>
							<Field.Label for="me-cur">{t('Current password')}</Field.Label>
							<Input
								id="me-cur"
								type="password"
								autocomplete="current-password"
								bind:value={profile.currentPassword}
							/>
						</Field.Field>
						<Field.Field>
							<Field.Label for="me-new">{t('New password')}</Field.Label>
							<Input
								id="me-new"
								type="password"
								autocomplete="new-password"
								maxlength={256}
								bind:value={profile.newPassword}
							/>
						</Field.Field>
					</div>
					<Field.Description>{t('profile.password.keys')}</Field.Description>
					<div><Button type="submit">{t('Save')}</Button></div>
				</Field.Group>
			</form>
		{/snippet}

		{#snippet providers()}<ProvidersPanel />{/snippet}
		{#snippet membersList()}<MembersPanel />{/snippet}
		{#snippet nameForm()}<WorkspaceName />{/snippet}
		{#snippet deletion()}<DeleteWorkspace />{/snippet}

		{#snippet connectionsLink()}
			<Button variant="outline" href="/credentials"><Plug data-icon="inline-start" />{t('settings.connections.open')}</Button>
		{/snippet}

			{#snippet usersList()}<UsersPanel />{/snippet}
			{#snippet invitesPanel()}<InvitesPanel />{/snippet}
			{#snippet updatePanel()}<UpdatePanel />{/snippet}
			{#snippet httpsPanel()}<HttpsPanel />{/snippet}
			{#snippet backupsPanel()}<BackupsPanel />{/snippet}
			{#snippet manifestsPanel()}<ManifestsPanel />{/snippet}
			{#snippet modulesPanel()}<ModulesPanel />{/snippet}
			{#snippet serverActivity()}<ActivityLog server />{/snippet}

		{#snippet keysList()}
			{#if newToken}
				<Alert.Root class="mb-4">
					<Alert.Description>
						{t('apikey.created')}
						<div class="mt-2 flex w-full items-center gap-2">
							<code
								class="min-w-0 flex-1 truncate rounded bg-muted px-2 py-1 font-mono text-xs text-foreground"
							>
								{newToken}
							</code>
							<Button
								size="sm"
								variant="outline"
								onclick={() => {
									navigator.clipboard.writeText(newToken);
									toast.success(t('Copied'));
								}}
							>
								<Copy data-icon="inline-start" />{t('Copy')}
							</Button>
						</div>
						{#if newTokenMCP}
							<p class="mt-3">{t('apikey.mcpHow')}</p>
							<div class="mt-1 flex w-full items-center gap-2">
								<code
									class="min-w-0 flex-1 truncate rounded bg-muted px-2 py-1 font-mono text-xs text-foreground"
								>
									{mcpURL}
								</code>
								<Button
									size="sm"
									variant="outline"
									onclick={() => {
										navigator.clipboard.writeText(mcpURL);
										toast.success(t('Copied'));
									}}
								>
									<Copy data-icon="inline-start" />{t('Copy')}
								</Button>
							</div>
						{/if}
					</Alert.Description>
				</Alert.Root>
			{/if}
			{#if keys.length}
				<ul class="mb-4 divide-y rounded-xl border bg-card">
					{#each keys as k (k.id)}
						<li class="flex items-center gap-3 px-4 py-3">
							<div class="min-w-0 flex-1">
								<div class="text-sm font-medium">{k.name}</div>
								<div
									class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground"
								>
									<span class="font-mono">{k.prefix}…</span>
									{#each k.scopes ?? ['api'] as sc (sc)}<Badge variant="secondary">
											{sc === 'mcp' ? t('apikey.scope.mcp') : t('apikey.scope.api')}
										</Badge>{/each}
									{#if k.readOnly}<Badge variant="outline">{t('Read-only')}</Badge>{/if}
									{#if k.signIn}<Badge variant="outline">{t('apikey.signIn')}</Badge>{/if}
									{#if k.workspaceId}<span>
											{t('apikey.onlyWorkspace', {
												name: session.workspaces.find((w) => w.id === k.workspaceId)?.name ?? k.workspaceId
											})}
										</span>{/if}
									<span>{relTime(k.createdAt)}</span>
									{#if k.lastUsedAt}<span>
											{t('apikey.used', { when: relTime(k.lastUsedAt) })}
										</span>{/if}
								</div>
							</div>
							<Button
								variant="ghost"
								size="icon-sm"
								class="max-sm:size-10"
								onclick={() => delKey(k)}
								aria-label={t('Delete')}
							>
								<Trash2 />
							</Button>
						</li>
					{/each}
				</ul>
			{/if}
			<form class="flex flex-col gap-3" onsubmit={createKey}>
				<div class="flex flex-col gap-2 sm:flex-row">
					<Input
						class="sm:max-w-xs"
						placeholder={t('Name')}
						aria-label={t('Name')}
						bind:value={keyName}
						required
					/>
					<OptionSelect
						class="sm:w-60"
						aria-label={t('apikey.access')}
						bind:value={keyAccess}
						options={['api', 'mcp', 'both'].map((v) => ({
							value: v,
							label: t('apikey.scope.' + v)
						}))}
					/>
				</div>
				<div class="flex flex-wrap items-center justify-between gap-3">
					<Label class="flex items-center gap-2 text-sm font-normal">
						<Checkbox bind:checked={keyReadOnly} />{t('apikey.readOnly')}
					</Label>
					<Button type="submit" variant="outline">
						<Plus data-icon="inline-start" />{t('New key')}
					</Button>
				</div>
			</form>
		{/snippet}

		<Tabs.Root value={tab} onValueChange={(v) => goto(settingsPath(v), { replaceState: true })}>
			<div class="-mx-1 overflow-x-auto overflow-y-hidden px-1 pb-1.5">
				<Tabs.List variant="line">
					{#each tabs as tb (tb.id)}
						<Tabs.Trigger value={tb.id}><tb.icon />{t(tb.label)}</Tabs.Trigger>
					{/each}
				</Tabs.List>
			</div>
			<p class="mt-5 text-sm text-muted-foreground">{reach}</p>
			<Tabs.Content value="account" class="mt-8">
				{@render section(t('Profile'), session.user?.email ?? '', profileForm, 'profile')}
				{@render section(t('API keys'), t('apikeys.body'), keysList)}
			</Tabs.Content>
			<Tabs.Content value="workspace" class="mt-8">
				{#if owned}{@render section(t('Name'), t('ws.name.body'), nameForm, 'name')}{/if}
				{@render section(t('Connections'), t('nav.connections.d'), connectionsLink, 'connections')}
				{@render section(t('AI providers'), t('providers.body'), providers, 'providers')}
				{@render section(t('Members'), t('members.body'), membersList, 'members')}
				{#if owned}{@render section(t('ws.delete'), t('ws.delete.section'), deletion, 'delete')}{/if}
			</Tabs.Content>
			{#if session.user?.isAdmin}
				<Tabs.Content value="server" class="mt-4">
					<nav class="mb-10 flex flex-wrap gap-2" aria-label={t('settings.sections')}>
						{#each serverSections as [id, label] (id)}
							<Button variant="outline" size="sm" href={`/settings/server#${id}`}>{t(label)}</Button>
						{/each}
					</nav>
					{@render section(t('Updates'), t('update.body'), updatePanel, 'updates')}
					{@render section(t('Users'), t('users.body'), usersList, 'users')}
					{@render section(t('Invites'), t('invite.section.body'), invitesPanel, 'invites')}
					{@render section(t('Domain and HTTPS'), t('https.body'), httpsPanel, 'https')}
					{@render section(t('Backups'), t('backup.body'), backupsPanel, 'backups')}
					{@render section(t('Modules'), t('module.body'), modulesPanel, 'modules')}
					{@render section(t('Manifests folder'), t('manifests.body'), manifestsPanel, 'manifests')}
					{@render section(t('Activity'), t('activity.server.body'), serverActivity, 'activity')}
				</Tabs.Content>
			{/if}
		</Tabs.Root>
	</div>
</div>
