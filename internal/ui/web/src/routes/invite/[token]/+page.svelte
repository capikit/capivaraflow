<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { api, ApiError } from '#lib/api.js';
	import { t, i18n } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import AuthShell from '../../AuthShell.svelte';

	const token = $derived(encodeURIComponent(page.params.token ?? ''));
	let f = $state({ name: '', email: '', password: '', workspace: '' });
	let status = $state<'loading' | 'open' | 'closed'>('loading');
	let repeat = $state('');
	let error = $state('');
	let field = $state('');
	let busy = $state(false);

	onMount(async () => {
		try {
			await api.get(`/invite/${token}`);
			status = 'open';
		} catch {
			status = 'closed';
		}
	});

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		if (repeat !== f.password) {
			error = t('password.differs');
			field = 'repeat';
			return;
		}
		busy = true;
		error = '';
		try {
			await api.post(`/invite/${token}`, { ...f, locale: i18n.locale });
			goto('/', { replaceState: true });
		} catch (err) {
			if (err instanceof ApiError && err.status === 404) status = 'closed';
			error = err instanceof ApiError ? err.message : t('error.generic');
			field = err instanceof ApiError ? (err.field ?? '') : '';
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>{t('invite.title')} · capivaraflow</title></svelte:head>

{#if status === 'closed'}
	<AuthShell title={t('invite.closed.title')} body={t('invite.closed.body')}>
		<Button href="/login" variant="outline" size="lg">{t('Sign in')}</Button>
	</AuthShell>
{:else if status === 'open'}
	<AuthShell title={t('invite.title')} body={t('invite.body')}>
		<form class="grid gap-5" onsubmit={submit}>
			<div class="grid gap-2">
				<Label for="name">{t('Name')}</Label>
				<Input id="name" autocomplete="name" required bind:value={f.name} aria-invalid={field === 'name'} />
			</div>
			<div class="grid gap-2">
				<Label for="email">{t('E-mail')}</Label>
				<Input id="email" type="email" autocomplete="email" required bind:value={f.email} aria-invalid={field === 'email'} />
			</div>
			<div class="grid gap-2">
				<Label for="password">{t('Password')}</Label>
				<Input id="password" type="password" autocomplete="new-password" minlength={8} maxlength={256} required bind:value={f.password} aria-invalid={field === 'password'} />
			</div>
			<div class="grid gap-2">
				<Label for="repeat">{t('Repeat the password')}</Label>
				<Input id="repeat" type="password" autocomplete="new-password" required bind:value={repeat} aria-invalid={field === 'repeat'} />
			</div>
			<div class="grid gap-2">
				<Label for="ws">{t('Workspace name')}</Label>
				<Input id="ws" placeholder={t('setup.ws.example')} bind:value={f.workspace} />
			</div>
			{#if error}<p class="text-sm text-destructive" role="alert">{error}</p>{/if}
			<Button type="submit" size="lg" disabled={busy}>{t('Create account')}</Button>
			<p class="text-xs text-pretty text-muted-foreground">
				{t('legal.agree.before')}
				<a href="/legal/terms" target="_blank" class="font-medium text-foreground underline underline-offset-2">{t('Terms of use')}</a>
				{t('legal.agree.and')}
				<a href="/legal/privacy" target="_blank" class="font-medium text-foreground underline underline-offset-2">{t('Privacy and cookies')}</a>.
			</p>
		</form>
	</AuthShell>
{/if}
