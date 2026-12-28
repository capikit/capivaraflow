<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { Terminal, CircleCheck, CircleX } from '@lucide/svelte';
	import { api, ApiError } from '#lib/api.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import AuthShell from '../AuthShell.svelte';
	import type { User, Workspace } from '#lib/types.js';

	// A terminal asked to sign in (capi login URL) and opened this page.
	// The person compares the code with the one in the terminal and authorizes
	// it: the terminal then receives its own API key, never this page.
	type Request = { code: string; name: string; ip: string; createdAt: string; expiresAt: string };

	const code = $derived((page.url.searchParams.get('code') ?? '').toUpperCase());
	let req = $state<Request | null>(null);
	let me = $state<{ user: User; workspaces: Workspace[] } | null>(null);
	let ws = $state('');
	let error = $state('');
	let busy = $state(false);
	let done = $state<'' | 'approved' | 'denied'>('');

	onMount(async () => {
		try {
			me = await api.get<{ user: User; workspaces: Workspace[] }>('/auth/me');
			const saved = localStorage.getItem('capivaraflow.ws');
			ws = me.workspaces.find((w) => w.id === saved)?.id ?? me.workspaces[0]?.id ?? '';
			req = await api.get<Request>(`/cli-auth/${encodeURIComponent(code)}`);
		} catch (e) {
			error = e instanceof ApiError && e.status === 404 ? t('cli.expired') : e instanceof ApiError ? e.message : t('error.generic');
		}
	});

	async function answer(approve: boolean) {
		busy = true;
		error = '';
		try {
			await api.post(`/cli-auth/${encodeURIComponent(code)}`, { approve, workspace: ws });
			done = approve ? 'approved' : 'denied';
		} catch (e) {
			error = e instanceof ApiError ? e.message : t('error.generic');
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>{t('cli.title')} · capivaraflow</title></svelte:head>

<AuthShell title={t('cli.title')} body={t('cli.body')}>
	{#if done === 'approved'}
		<div class="flex items-start gap-3 rounded-lg border p-4" role="status">
			<CircleCheck class="mt-0.5 size-5 shrink-0 text-success" />
			<div>
				<p class="font-medium">{t('cli.approved')}</p>
				<p class="mt-1 text-sm text-muted-foreground">{t('cli.approved.body')}</p>
			</div>
		</div>
	{:else if done === 'denied'}
		<div class="flex items-start gap-3 rounded-lg border p-4" role="status">
			<CircleX class="mt-0.5 size-5 shrink-0 text-muted-foreground" />
			<p class="font-medium">{t('cli.denied')}</p>
		</div>
	{:else if error && !req}
		<p class="text-sm text-destructive" role="alert">{error}</p>
	{:else if !req || !me}
		<Spinner />
	{:else}
		<div class="grid gap-5">
			<div class="rounded-lg border bg-muted/40 p-4">
				<div class="flex items-center gap-2 text-sm text-muted-foreground">
					<Terminal class="size-4" />{t('cli.from', { name: req.name, ip: req.ip })}
				</div>
				<p class="mt-3 text-sm">{t('cli.code')}</p>
				<p class="mt-1 font-mono text-2xl font-semibold tracking-[0.2em]">{req.code}</p>
				<p class="mt-3 text-xs text-muted-foreground">
					{t('cli.as', { name: me.user.name })} · {t('cli.expires', { when: relTime(req.expiresAt) })}
				</p>
			</div>
			{#if me.workspaces.length > 1}
				<div class="grid gap-2">
					<Label for="cli-ws">{t('Workspace')}</Label>
					<OptionSelect id="cli-ws" bind:value={ws} options={me.workspaces.map((w) => ({ value: w.id, label: w.name }))} />
					<p class="text-xs text-pretty text-muted-foreground">{t('cli.workspace')}</p>
				</div>
			{/if}
			<p class="text-[13px] text-pretty text-muted-foreground">{t('cli.warning')}</p>
			{#if error}<p class="text-sm text-destructive" role="alert">{error}</p>{/if}
			<div class="grid grid-cols-2 gap-2">
				<Button variant="outline" size="lg" disabled={busy} onclick={() => answer(false)}>{t('cli.deny')}</Button>
				<Button size="lg" disabled={busy || !ws} onclick={() => answer(true)}>{t('cli.approve')}</Button>
			</div>
		</div>
	{/if}
</AuthShell>
