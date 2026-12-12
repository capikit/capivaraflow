<script lang="ts">
	import { onMount } from 'svelte';
	import { Plus, Trash2, Copy } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { session, wsPath, can, loadProviders } from '#lib/session.svelte.js';
	import { t, locales, setLocale, i18n, relTime } from '#lib/i18n/index.svelte.js';
	import { setMode, userPrefersMode } from 'mode-watcher';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import type { Role, User } from '#lib/types.js';

	type Member = { userId: string; name: string; email: string; role: Role };
	type Key = { id: string; name: string; prefix: string; createdAt: string; lastUsedAt?: string };

	let members = $state<Member[]>([]);
	let keys = $state<Key[]>([]);
	let users = $state<User[]>([]);
	let newToken = $state('');

	let prov = $state({ kind: 'anthropic', name: '', apiKey: '', baseUrl: '', defaultModel: '' });
	let showProv = $state(false);
	let mem = $state({ email: '', role: 'editor' as Role });
	let keyName = $state('');
	let profile = $state({ name: session.user?.name ?? '', currentPassword: '', newPassword: '' });
	let nu = $state({ name: '', email: '', password: '' });

	async function loadMembers(): Promise<Member[]> {
		const raw = await api.get<{ userId: string; role: Role; user?: User }[]>(wsPath('/members'));
		return raw.map((m) => ({ userId: m.userId, role: m.role, name: m.user?.name ?? '', email: m.user?.email ?? '' }));
	}
	const err = (e: unknown) => toast.error(e instanceof ApiError ? e.message : t('error.generic'));

	onMount(async () => {
		members = await loadMembers().catch(() => []);
		keys = await api.get<Key[]>('/api-keys').catch(() => []);
		if (session.user?.isAdmin) users = await api.get<User[]>('/users').catch(() => []);
	});

	async function addProvider(e: SubmitEvent) {
		e.preventDefault();
		try {
			await api.post(wsPath('/providers'), { ...prov, apiKey: prov.apiKey || undefined });
			prov = { kind: 'anthropic', name: '', apiKey: '', baseUrl: '', defaultModel: '' };
			showProv = false;
			await loadProviders();
			toast.success(t('Saved'));
		} catch (e) { err(e); }
	}
	async function delProvider(id: string, name: string) {
		if (!confirm(t('confirm.delete', { name }))) return;
		await api.del(wsPath(`/providers/${id}`)).catch(err);
		await loadProviders();
	}
	async function addMember(e: SubmitEvent) {
		e.preventDefault();
		try {
			await api.post(wsPath('/members'), mem);
			mem.email = '';
			members = await loadMembers();
		} catch (e) { err(e); }
	}
	async function setRole(m: Member, role: Role) {
		await api.patch(wsPath(`/members/${m.userId}`), { role }).catch(err);
	}
	async function removeMember(m: Member) {
		if (!confirm(t('confirm.delete', { name: m.name }))) return;
		await api.del(wsPath(`/members/${m.userId}`)).catch(err);
		members = await loadMembers();
	}
	async function createKey(e: SubmitEvent) {
		e.preventDefault();
		try {
			const r = await api.post<{ token: string }>('/api-keys', { name: keyName });
			newToken = r.token;
			keyName = '';
			keys = await api.get<Key[]>('/api-keys');
		} catch (e) { err(e); }
	}
	async function delKey(k: Key) {
		await api.del(`/api-keys/${k.id}`).catch(err);
		keys = keys.filter((x) => x.id !== k.id);
	}
	async function saveProfile(e: SubmitEvent) {
		e.preventDefault();
		try {
			const r = await api.patch<{ user: User }>('/auth/me', { name: profile.name, locale: i18n.locale, currentPassword: profile.currentPassword, newPassword: profile.newPassword });
			session.user = r.user;
			profile.currentPassword = profile.newPassword = '';
			toast.success(t('Saved'));
		} catch (e) { err(e); }
	}
	async function createUser(e: SubmitEvent) {
		e.preventDefault();
		try {
			await api.post('/users', { ...nu, locale: i18n.locale });
			nu = { name: '', email: '', password: '' };
			users = await api.get<User[]>('/users');
			toast.success(t('Saved'));
		} catch (e) { err(e); }
	}
	const sel = 'rounded-md border border-input bg-background px-2.5 py-1.5 text-sm';
	const kindLabel: Record<string, string> = { anthropic: 'Claude (Anthropic)', openai: 'OpenAI', nvidia: 'NVIDIA', codex: 'ChatGPT (Codex CLI)', ollama: 'Ollama', openai_compat: 'OpenAI-compatible' };
</script>

<svelte:head><title>{t('Settings')} · llmflow</title></svelte:head>

{#snippet section(title: string, body: string, content: import('svelte').Snippet)}
	<section class="grid gap-6 border-t py-10 first:border-t-0 first:pt-0 md:grid-cols-[220px_minmax(0,1fr)]">
		<div>
			<h2 class="font-semibold">{title}</h2>
			{#if body}<p class="mt-1 text-[13px] text-muted-foreground">{body}</p>{/if}
		</div>
		<div class="min-w-0">{@render content()}</div>
	</section>
{/snippet}

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-4xl px-6 pt-10 pb-16 sm:px-10">
		<h1 class="mb-10 text-2xl font-semibold tracking-tight">{t('Settings')}</h1>

		{#snippet providers()}
			<ul class="divide-y rounded-xl border bg-card">
				{#each session.providers as p (p.id)}
					<li class="flex items-center gap-3 px-4 py-3">
						<div class="min-w-0 flex-1">
							<div class="text-sm font-medium">{p.name}</div>
							<div class="flex gap-3 text-xs text-muted-foreground">
								<span>{kindLabel[p.kind] ?? p.kind}</span>
								{#if p.defaultModel}<span class="font-mono">{p.defaultModel}</span>{/if}
								{#if p.fromEnv}<span>{t('from environment')}</span>{/if}
							</div>
						</div>
						{#if !p.fromEnv && can('workspace')}
							<Button variant="ghost" size="icon-sm" onclick={() => delProvider(p.id, p.name)} aria-label={t('Delete')}><Trash2 /></Button>
						{/if}
					</li>
				{:else}
					<li class="px-4 py-6 text-sm text-muted-foreground">{t('No AI provider configured')}</li>
				{/each}
			</ul>
			{#if can('workspace')}
				{#if showProv}
					<form class="mt-4 grid gap-3 rounded-xl border p-4" onsubmit={addProvider}>
						<div class="grid gap-3 sm:grid-cols-2">
							<label class="grid gap-1.5 text-[13px] font-medium">{t('Type')}
								<select class={sel} bind:value={prov.kind}>
									{#each Object.entries(kindLabel) as [k, l]}<option value={k}>{l}</option>{/each}
								</select>
							</label>
							<label class="grid gap-1.5 text-[13px] font-medium">{t('Name')}<Input bind:value={prov.name} placeholder={kindLabel[prov.kind]} /></label>
						</div>
						{#if prov.kind === 'codex'}
							<p class="text-[13px] text-muted-foreground">{t('Uses your ChatGPT plan through the Codex CLI on this server. Install it and run codex login first.')}</p>
						{:else if prov.kind !== 'ollama'}
							<label class="grid gap-1.5 text-[13px] font-medium">{t('API key')}<Input type="password" autocomplete="off" bind:value={prov.apiKey} required={prov.kind !== 'openai_compat'} /></label>
						{/if}
						{#if prov.kind === 'ollama' || prov.kind === 'openai_compat'}
							<label class="grid gap-1.5 text-[13px] font-medium">{t('Base URL')}<Input bind:value={prov.baseUrl} placeholder={prov.kind === 'ollama' ? 'http://localhost:11434' : 'https://…/v1'} required={prov.kind === 'openai_compat'} /></label>
						{/if}
						<label class="grid gap-1.5 text-[13px] font-medium">{t('Default model')}<Input bind:value={prov.defaultModel} placeholder={prov.kind === 'anthropic' ? 'claude-opus-5-5' : prov.kind === 'ollama' ? 'llama3.3' : prov.kind === 'nvidia' ? 'meta/llama-3.3-70b-instruct' : ''} /></label>
						<div class="flex justify-end gap-2">
							<Button variant="ghost" type="button" onclick={() => (showProv = false)}>{t('Cancel')}</Button>
							<Button type="submit">{t('Save')}</Button>
						</div>
					</form>
				{:else}
					<Button variant="outline" class="mt-4" onclick={() => (showProv = true)}><Plus />{t('Add provider')}</Button>
				{/if}
			{/if}
		{/snippet}
		{@render section(t('AI providers'), t('providers.body'), providers)}

		{#snippet profileForm()}
			<form class="grid max-w-md gap-4" onsubmit={saveProfile}>
				<label class="grid gap-1.5 text-[13px] font-medium">{t('Name')}<Input bind:value={profile.name} /></label>
				<div class="grid grid-cols-2 gap-3">
					<label class="grid gap-1.5 text-[13px] font-medium">{t('Language')}
						<select class={sel} value={i18n.locale} onchange={(e) => setLocale(e.currentTarget.value as any)}>
							{#each locales as l}<option value={l.id}>{l.label}</option>{/each}
						</select>
					</label>
					<label class="grid gap-1.5 text-[13px] font-medium">{t('Theme')}
						<select class={sel} value={userPrefersMode.current} onchange={(e) => setMode(e.currentTarget.value as any)}>
							<option value="system">{t('System')}</option><option value="light">{t('Light')}</option><option value="dark">{t('Dark')}</option>
						</select>
					</label>
				</div>
				<div class="grid grid-cols-2 gap-3">
					<label class="grid gap-1.5 text-[13px] font-medium">{t('Current password')}<Input type="password" autocomplete="current-password" bind:value={profile.currentPassword} /></label>
					<label class="grid gap-1.5 text-[13px] font-medium">{t('New password')}<Input type="password" autocomplete="new-password" bind:value={profile.newPassword} /></label>
				</div>
				<div><Button type="submit">{t('Save')}</Button></div>
			</form>
		{/snippet}
		{@render section(t('Profile'), session.user?.email ?? '', profileForm)}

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
							<select class="{sel} py-1 text-xs" value={m.role} onchange={(e) => setRole(m, e.currentTarget.value as Role)}>
								{#each ['admin', 'editor', 'viewer'] as r}<option value={r}>{t('role.' + r)}</option>{/each}
							</select>
							<Button variant="ghost" size="icon-sm" onclick={() => removeMember(m)} aria-label={t('Delete')}><Trash2 /></Button>
						{/if}
					</li>
				{/each}
			</ul>
			{#if can('members')}
				<form class="mt-4 flex flex-wrap gap-2" onsubmit={addMember}>
					<Input class="max-w-xs flex-1" type="email" placeholder={t('E-mail')} bind:value={mem.email} required />
					<select class={sel} bind:value={mem.role}>
						{#each ['admin', 'editor', 'viewer'] as r}<option value={r}>{t('role.' + r)}</option>{/each}
					</select>
					<Button type="submit" variant="outline"><Plus />{t('Add member')}</Button>
				</form>
			{/if}
		{/snippet}
		{@render section(t('Members'), '', membersList)}

		{#if session.user?.isAdmin}
			{#snippet usersList()}
				<ul class="divide-y rounded-xl border bg-card">
					{#each users as u (u.id)}
						<li class="flex items-center gap-3 px-4 py-3 text-sm">
							<span class="flex-1 truncate font-medium">{u.name}</span>
							<span class="truncate text-xs text-muted-foreground">{u.email}</span>
						</li>
					{/each}
				</ul>
				<form class="mt-4 grid gap-2 sm:grid-cols-[1fr_1fr_1fr_auto]" onsubmit={createUser}>
					<Input placeholder={t('Name')} bind:value={nu.name} required />
					<Input type="email" placeholder={t('E-mail')} bind:value={nu.email} required />
					<Input type="password" autocomplete="new-password" placeholder={t('Password')} bind:value={nu.password} required minlength={8} />
					<Button type="submit" variant="outline"><Plus />{t('New user')}</Button>
				</form>
			{/snippet}
			{@render section(t('Users'), '', usersList)}
		{/if}

		{#snippet keysList()}
			{#if newToken}
				<div class="mb-4 rounded-xl border border-agent/50 bg-agent-soft p-3 text-[13px]">
					<div>{t('apikey.created')}</div>
					<div class="mt-2 flex items-center gap-2">
						<code class="min-w-0 flex-1 truncate rounded bg-card px-2 py-1 font-mono text-xs">{newToken}</code>
						<Button size="sm" variant="outline" onclick={() => { navigator.clipboard.writeText(newToken); toast.success(t('Copied')); }}><Copy />{t('Copy')}</Button>
					</div>
				</div>
			{/if}
			{#if keys.length}
				<ul class="mb-4 divide-y rounded-xl border bg-card">
					{#each keys as k (k.id)}
						<li class="flex items-center gap-3 px-4 py-3">
							<div class="min-w-0 flex-1">
								<div class="text-sm font-medium">{k.name}</div>
								<div class="flex gap-3 text-xs text-muted-foreground"><span class="font-mono">{k.prefix}…</span><span>{relTime(k.createdAt)}</span></div>
							</div>
							<Button variant="ghost" size="icon-sm" onclick={() => delKey(k)} aria-label={t('Delete')}><Trash2 /></Button>
						</li>
					{/each}
				</ul>
			{/if}
			<form class="flex gap-2" onsubmit={createKey}>
				<Input class="max-w-xs" placeholder={t('Name')} bind:value={keyName} required />
				<Button type="submit" variant="outline"><Plus />{t('New key')}</Button>
			</form>
		{/snippet}
		{@render section(t('API keys'), t('apikeys.body'), keysList)}
	</div>
</div>
