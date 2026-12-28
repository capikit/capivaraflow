<script lang="ts">
	import ProviderIcon from '#lib/components/ProviderIcon.svelte';
	import { reveal } from '#lib/motion.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import CommandLine from '#lib/components/CommandLine.svelte';
	import { confirmAction, askText } from '#lib/ask/ask.svelte.js';
	import { onMount } from 'svelte';
	import UpdatePanel from '#lib/update/UpdatePanel.svelte';
	import HttpsPanel from '#lib/https/HttpsPanel.svelte';
	import BackupsPanel from '#lib/backup/BackupsPanel.svelte';
	import ManifestsPanel from '#lib/manifests/ManifestsPanel.svelte';
	import ModulesPanel from '#lib/modules/ModulesPanel.svelte';
	import InvitesPanel from '#lib/invites/InvitesPanel.svelte';
	import UsersPanel from '#lib/users/UsersPanel.svelte';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { Plus, Trash2, Copy, KeyRound, Terminal, UserRound, Building2, Server, Settings, Plug } from '@lucide/svelte';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import { ACCESS_GROUPS, groupProviders } from '#lib/providers.js';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { session, wsPath, can, loadProviders } from '#lib/session.svelte.js';
	import { t, locales, setLocale, i18n, relTime } from '#lib/i18n/index.svelte.js';
	import { setMode, userPrefersMode } from 'mode-watcher';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { cn } from '#lib/utils.js';
	import type { ProviderKind, Role, User } from '#lib/types.js';

	type Member = { userId: string; name: string; email: string; role: Role };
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
	const anchors: Record<string, string> = { profile: 'account', providers: 'workspace', connections: 'workspace', members: 'workspace', users: 'server', invites: 'server', https: 'server', backups: 'server', manifests: 'server', modules: 'server', updates: 'server' };
	const tabs = $derived([
		{ id: 'account', label: 'settings.tab.account', icon: UserRound },
		{ id: 'workspace', label: 'Workspace', icon: Building2 },
		...(session.user?.isAdmin
			? [
					{ id: 'server', label: 'settings.tab.server', icon: Server }
				]
			: [])
	]);
	const workspaceName = $derived.by(() => {
		const w = session.workspaces.find((w) => w.id === session.wsId);
		return w?.system ? t('ws.system') : (w?.name ?? '');
	});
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
		['manifests', 'Manifests folder']
	];

	let members = $state<Member[]>([]);
	let keys = $state<Key[]>([]);
	let newToken = $state('');

	let prov = $state({ kind: 'anthropic', name: '', apiKey: '', baseUrl: '', defaultModel: '' });
	let showProv = $state(false);
	// Sent here to add one (#providers) with none yet: the form is open already.
	$effect(() => {
		if (page.url.hash === '#providers' && !session.providers.length && can('workspace')) showProv = true;
	});
	let mem = $state({ email: '', role: 'editor' as Role });
	let keyName = $state('');
	let keyAccess = $state<'api' | 'mcp' | 'both'>('api');
	let keyReadOnly = $state(false);
	let newTokenMCP = $state(false);
	const mcpURL = typeof location === 'undefined' ? '/mcp' : `${location.origin}/mcp`;
	let profile = $state({ name: session.user?.name ?? '', currentPassword: '', newPassword: '' });

	async function loadMembers(): Promise<Member[]> {
		const raw = await api.get<{ userId: string; role: Role; user?: User }[]>(wsPath('/members'));
		return raw.map((m) => ({
			userId: m.userId,
			role: m.role,
			name: m.user?.name ?? '',
			email: m.user?.email ?? ''
		}));
	}
	const err = (e: unknown) => toast.error(e instanceof ApiError ? e.message : t('error.generic'));

	onMount(async () => {
		kinds = await api.get<ProviderKind[]>('/provider-kinds').catch(() => []);
		members = await loadMembers().catch(() => []);
		keys = await api.get<Key[]>('/api-keys').catch(() => []);
	});

	async function addProvider(e: SubmitEvent) {
		e.preventDefault();
		try {
			await api.post(wsPath('/providers'), { ...prov, apiKey: prov.apiKey || undefined });
			prov = { kind: 'anthropic', name: '', apiKey: '', baseUrl: '', defaultModel: '' };
			showProv = false;
			await loadProviders();
			toast.success(t('Saved'));
		} catch (e) {
			err(e);
		}
	}
	async function delProvider(id: string, name: string) {
		if (
			!(await confirmAction({
				title: t('confirm.delete', { name }),
				action: t('Delete'),
				destructive: true
			}))
		)
			return;
		await api.del(wsPath(`/providers/${id}`)).catch(err);
		await loadProviders();
	}
	async function addMember(e: SubmitEvent) {
		e.preventDefault();
		try {
			await api.post(wsPath('/members'), mem);
			mem.email = '';
			members = await loadMembers();
		} catch (e) {
			err(e);
		}
	}
	async function setRole(m: Member, role: Role) {
		await api.patch(wsPath(`/members/${m.userId}`), { role }).catch(err);
	}
	async function removeMember(m: Member) {
		if (
			!(await confirmAction({
				title: t('confirm.delete', { name: m.name }),
				action: t('Remove'),
				destructive: true
			}))
		)
			return;
		await api.del(wsPath(`/members/${m.userId}`)).catch(err);
		members = await loadMembers();
	}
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
	let kinds = $state<ProviderKind[]>([]);
	const kind = $derived(kinds.find((k) => k.kind === prov.kind));
	const kindName = (k: string) => kinds.find((x) => x.kind === k)?.name ?? k;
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

		{#snippet providers()}
			<div class="flex flex-col gap-5">
				{#each groupProviders(session.providers) as g (g.access)}
					<div>
						<div class="mb-2 flex flex-col gap-0.5 sm:flex-row sm:items-baseline sm:gap-2">
							<h3 class="flex shrink-0 items-center gap-1.5 text-sm font-medium">
								{#if g.access === 'cli'}<Terminal
										class="size-3.5 text-muted-foreground"
									/>{:else}<KeyRound class="size-3.5 text-muted-foreground" />{/if}
								{t(g.title)}
							</h3>
							<span class="text-xs text-muted-foreground">{t(g.hint)}</span>
						</div>
						<ul class="divide-y rounded-xl border bg-card">
							{#each g.items as p (p.id)}
								<li class="flex items-center gap-3 px-4 py-3">
									<ProviderIcon kind={p.kind} class="size-5" />
									<div class="min-w-0 flex-1">
										<div class="flex items-center gap-2 text-sm font-medium">
											<span class="truncate">{p.name}</span>
											{#if p.access === 'cli' && p.installed === false}
												<span
													class="shrink-0 rounded-full bg-destructive/10 px-1.5 text-[11px] font-normal text-destructive"
												>
													{t('provider.notInstalled')}
												</span>
											{/if}
										</div>
										<div class="flex flex-wrap gap-x-3 text-xs text-muted-foreground">
											<span>{kindName(p.kind)}</span>
											{#if p.defaultModel}<span class="font-mono">{p.defaultModel}</span>{/if}
											{#if p.fromEnv}<span>{t('from environment')}</span>{/if}
										</div>
									</div>
									{#if !p.fromEnv && can('workspace')}
										<Button
											variant="ghost"
											size="icon-sm"
											onclick={() => delProvider(p.id, p.name)}
											aria-label={t('Delete')}
										>
											<Trash2 />
										</Button>
									{/if}
								</li>
							{/each}
						</ul>
					</div>
				{:else}
					<p class="rounded-xl border bg-card px-4 py-6 text-sm text-muted-foreground">
						{t('No AI provider configured')}
					</p>
				{/each}
			</div>
			{#if can('workspace')}
				{#if showProv}
					<form transition:reveal class="mt-4 rounded-xl border p-4" onsubmit={addProvider}>
						<Field.Group class="gap-4">
							<div class="grid gap-4 sm:grid-cols-2">
								<Field.Field>
									<Field.Label for="prov-kind">{t('Type')}</Field.Label>
									<OptionSelect
										id="prov-kind"
										bind:value={prov.kind}
										options={ACCESS_GROUPS.flatMap((g) =>
											kinds
												.filter((k) => k.access === g.access)
												.map((k) => ({ value: k.kind, label: k.name, group: t(g.title) }))
										)}
									/>
								</Field.Field>
								<Field.Field>
									<Field.Label for="prov-name">{t('Name')}</Field.Label>
									<Input id="prov-name" bind:value={prov.name} placeholder={kind?.name} />
								</Field.Field>
							</div>
							{#if kind?.access === 'cli'}
								<div class="flex min-w-0 flex-col gap-2">
									<Field.Description>
										{t(`provider.${kind.kind}.d`)}
										{#if kind.installed === false}<span class="text-destructive">
												{t('provider.cliMissing', { bin: kind.binary ?? '' })}
											</span>{/if}
									</Field.Description>
									{#if kind.signIn}
										<CommandLine command={kind.signIn} />
										<Field.Description>{t('provider.signIn.who')}</Field.Description>
									{/if}
								</div>
							{/if}
							{#if kind && kind.key !== 'none'}
								<Field.Field>
									<Field.Label for="prov-key">{t('API key')}</Field.Label>
									<Input
										id="prov-key"
										type="password"
										autocomplete="off"
										bind:value={prov.apiKey}
										required={kind.key === 'required'}
									/>
								</Field.Field>
							{/if}
							{#if kind && kind.baseUrl !== 'none'}
								<Field.Field>
									<Field.Label for="prov-url">{t('Base URL')}</Field.Label>
									<Input
										id="prov-url"
										bind:value={prov.baseUrl}
										placeholder={kind.kind === 'ollama' ? 'http://localhost:11434' : 'https://…/v1'}
										required={kind.baseUrl === 'required'}
									/>
								</Field.Field>
							{/if}
							<Field.Field>
								<Field.Label for="prov-model">{t('Default model')}</Field.Label>
								<Input
									id="prov-model"
									bind:value={prov.defaultModel}
									placeholder={kind?.modelHint ?? ''}
								/>
							</Field.Field>
							<div class="flex justify-end gap-2">
								<Button variant="ghost" type="button" onclick={() => (showProv = false)}>
									{t('Cancel')}
								</Button>
								<Button type="submit">{t('Save')}</Button>
							</div>
						</Field.Group>
					</form>
				{:else}
					<Button variant="outline" class="mt-4" onclick={() => (showProv = true)}>
						<Plus data-icon="inline-start" />{t('Add provider')}
					</Button>
				{/if}
			{/if}
		{/snippet}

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
								onValueChange={(v) => setLocale(v as any)}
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

		{#snippet membersList()}
			<ul class="divide-y rounded-xl border bg-card">
				{#each members as m (m.userId)}
					<li class="flex items-center gap-3 px-4 py-3">
						<div class="min-w-0 flex-1">
							<div class="truncate text-sm font-medium">{m.name}</div>
							<div class="truncate text-xs text-muted-foreground">{m.email}</div>
						</div>
						{#if m.role === 'owner' || !can('members')}
							<span class="text-xs text-muted-foreground">{t('role.' + m.role)}</span>
						{:else}
							<OptionSelect
								size="sm"
								class="w-auto"
								aria-label={t('Role')}
								value={m.role}
								options={['admin', 'editor', 'viewer'].map((r) => ({
									value: r,
									label: t('role.' + r)
								}))}
								onValueChange={(v) => setRole(m, v as Role)}
							/>
							<Button
								variant="ghost"
								size="icon-sm"
								onclick={() => removeMember(m)}
								aria-label={t('Delete')}
							>
								<Trash2 />
							</Button>
						{/if}
					</li>
				{/each}
			</ul>
			{#if can('members')}
				<form class="mt-4 flex flex-wrap gap-2" onsubmit={addMember}>
					<Input
						class="basis-full sm:max-w-xs sm:flex-1 sm:basis-auto"
						type="email"
						placeholder={t('E-mail')}
						bind:value={mem.email}
						required
					/>
					<OptionSelect
						class="w-auto"
						aria-label={t('Role')}
						bind:value={mem.role}
						options={['admin', 'editor', 'viewer'].map((r) => ({
							value: r,
							label: t('role.' + r)
						}))}
					/>
					<Button type="submit" variant="outline">
						<Plus data-icon="inline-start" />{t('Add member')}
					</Button>
				</form>
			{/if}
		{/snippet}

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
				{@render section(t('Connections'), t('nav.connections.d'), connectionsLink, 'connections')}
				{@render section(t('AI providers'), t('providers.body'), providers, 'providers')}
				{@render section(t('Members'), t('members.body'), membersList, 'members')}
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
				</Tabs.Content>
			{/if}
		</Tabs.Root>
	</div>
</div>
