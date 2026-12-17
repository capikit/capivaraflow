<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { Bot, CircleCheck, CircleX, TriangleAlert } from '@lucide/svelte';
	import { api, ApiError } from '#lib/api.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import AuthShell from '../AuthShell.svelte';
	import type { User, Workspace } from '#lib/types.js';

	// An AI agent (an MCP client) asked to use capivaraflow with the person's
	// account. The server already checked the agent and where it wants the
	// answer sent; the person picks a workspace and allows or refuses. The
	// browser then goes back to the agent with a single-use code: the agent
	// gets its own key, which never reaches this page.
	type Request = { clientName: string; redirectUri: string; redirectHost: string; loopback: boolean; expiresAt: string };

	// Errors found before the agent's address was checked are shown here and
	// never sent anywhere (the server sends ?error= with one of these).
	const knownErrors = ['invalid_client', 'invalid_redirect_uri', 'rate_limited', 'disabled'];
	const pageError = $derived(page.url.searchParams.get('error') ?? '');
	const id = $derived(page.url.searchParams.get('request') ?? '');

	let req = $state<Request | null>(null);
	let me = $state<{ user: User; workspaces: Workspace[] } | null>(null);
	let ws = $state('');
	let readOnly = $state(false);
	let error = $state('');
	let busy = $state(false);
	let done = $state<'' | 'approved' | 'denied'>('');

	onMount(async () => {
		if (pageError) return;
		try {
			me = await api.get<{ user: User; workspaces: Workspace[] }>('/auth/me');
			const saved = localStorage.getItem('capivaraflow.ws');
			ws = me.workspaces.find((w) => w.id === saved)?.id ?? me.workspaces[0]?.id ?? '';
			req = await api.get<Request>(`/oauth/requests/${encodeURIComponent(id)}`);
		} catch (e) {
			error =
				e instanceof ApiError && e.status === 404
					? t('oauth.expired')
					: e instanceof ApiError
						? e.message
						: t('error.generic');
		}
	});

	async function answer(approve: boolean) {
		busy = true;
		error = '';
		try {
			const r = await api.post<{ status: string; redirect: string }>(`/oauth/requests/${encodeURIComponent(id)}`, {
				approve,
				workspace: ws,
				readOnly
			});
			done = approve ? 'approved' : 'denied';
			// Back to the agent, which is waiting for the answer.
			if (r.redirect) location.assign(r.redirect);
		} catch (e) {
			error = e instanceof ApiError && e.status === 404 ? t('oauth.expired') : e instanceof ApiError ? e.message : t('error.generic');
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>{t('oauth.title')} · capivaraflow</title></svelte:head>

<AuthShell title={t('oauth.title')} body={t('oauth.body')}>
	{#if pageError}
		<Alert.Root variant="destructive">
			<TriangleAlert />
			<Alert.Title>{t('oauth.error.title')}</Alert.Title>
			<Alert.Description>
				{knownErrors.includes(pageError) ? t('oauth.error.' + pageError) : t('error.generic')}
			</Alert.Description>
		</Alert.Root>
	{:else if done === 'approved'}
		<Alert.Root>
			<CircleCheck />
			<Alert.Title>{t('oauth.approved')}</Alert.Title>
			<Alert.Description>{t('oauth.approved.body')}</Alert.Description>
		</Alert.Root>
	{:else if done === 'denied'}
		<Alert.Root>
			<CircleX />
			<Alert.Title>{t('oauth.denied')}</Alert.Title>
		</Alert.Root>
	{:else if error && !req}
		<Alert.Root variant="destructive">
			<TriangleAlert />
			<Alert.Description>{error}</Alert.Description>
		</Alert.Root>
	{:else if !req || !me}
		<Spinner />
	{:else}
		<div class="flex flex-col gap-5">
			<div class="rounded-lg border bg-muted/40 p-4">
				<div class="flex items-center gap-2 text-sm text-muted-foreground">
					<Bot class="size-4" />{t('oauth.agent')}
				</div>
				<p class="mt-2 text-lg font-semibold break-words">{req.clientName}</p>
				<Badge variant="outline" class="mt-1">{t('oauth.unverified')}</Badge>
				<p class="mt-3 text-sm">{t('oauth.sendsTo')}</p>
				<p class="mt-1 font-mono text-sm font-medium break-all">{req.redirectHost}</p>
				<p class="mt-1 text-xs text-muted-foreground">
					{req.loopback ? t('oauth.loopback') : t('oauth.website')}
				</p>
				<p class="mt-3 text-xs text-muted-foreground">
					{t('oauth.as', { name: me.user.name })} · {t('cli.expires', { when: relTime(req.expiresAt) })}
				</p>
			</div>
			<Field.Group>
				<Field.Field>
					<Field.Label for="oauth-ws">{t('Workspace')}</Field.Label>
					<OptionSelect
						id="oauth-ws"
						bind:value={ws}
						options={me.workspaces.map((w) => ({ value: w.id, label: w.name }))}
					/>
					<Field.Description>{t('oauth.workspace.hint')}</Field.Description>
				</Field.Field>
				<Field.Field orientation="horizontal">
					<Switch id="oauth-ro" bind:checked={readOnly} />
					<Field.Content>
						<Field.Label for="oauth-ro">{t('Read-only')}</Field.Label>
						<Field.Description>{t('oauth.readOnly.hint')}</Field.Description>
					</Field.Content>
				</Field.Field>
			</Field.Group>
			<p class="text-[13px] text-pretty text-muted-foreground">{t('oauth.warning')}</p>
			{#if error}<p class="text-sm text-destructive" role="alert">{error}</p>{/if}
			<div class="grid grid-cols-2 gap-2">
				<Button variant="outline" size="lg" disabled={busy} onclick={() => answer(false)}>{t('oauth.deny')}</Button>
				<Button size="lg" disabled={busy || !ws} onclick={() => answer(true)}>
					{#if busy}<Spinner data-icon="inline-start" />{/if}
					{t('oauth.approve')}
				</Button>
			</div>
		</div>
	{/if}
</AuthShell>
