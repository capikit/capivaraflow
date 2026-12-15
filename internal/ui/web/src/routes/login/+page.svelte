<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { api, ApiError } from '#lib/api.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import AuthShell from '../AuthShell.svelte';

	let email = $state('');
	let password = $state('');
	let error = $state('');
	let busy = $state(false);

	onMount(async () => {
		const s = await api.get<{ needed: boolean }>('/setup').catch(() => ({ needed: false }));
		if (s.needed) goto('/setup', { replaceState: true });
	});

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			await api.post('/auth/login', { email, password });
			const next = page.url.searchParams.get('next');
			goto(next && next.startsWith('/') ? next : '/', { replaceState: true });
		} catch (err) {
			error = err instanceof ApiError ? err.message : t('error.generic');
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>{t('Sign in')} · capivaraflow</title></svelte:head>

<AuthShell title={t('login.title')} body={t('login.body')}>
	<form class="grid gap-5" onsubmit={submit}>
		<div class="grid gap-2">
			<Label for="email">{t('E-mail')}</Label>
			<Input id="email" type="email" autocomplete="email" required bind:value={email} />
		</div>
		<div class="grid gap-2">
			<Label for="password">{t('Password')}</Label>
			<Input id="password" type="password" autocomplete="current-password" required bind:value={password} />
		</div>
		{#if error}<p class="text-sm text-destructive" role="alert">{error}</p>{/if}
		<Button type="submit" size="lg" disabled={busy}>{t('Sign in')}</Button>
	</form>
</AuthShell>
