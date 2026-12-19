<script lang="ts">
	import { goto } from '$app/navigation';
	import { onMount } from 'svelte';
	import { api, ApiError } from '#lib/api.js';
	import { t, i18n } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import AuthShell from '../AuthShell.svelte';

	let f = $state({ name: '', email: '', password: '', workspace: '' });
	let repeat = $state('');
	let error = $state('');
	let field = $state('');
	let busy = $state(false);
	// The form shows only once the server says no account exists yet.
	let needed = $state(false);

	onMount(async () => {
		const s = await api.get<{ needed: boolean }>('/setup');
		if (!s.needed) goto('/login', { replaceState: true });
		else needed = true;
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
			await api.post('/setup', { ...f, locale: i18n.locale });
			goto('/', { replaceState: true });
		} catch (err) {
			error = err instanceof ApiError ? err.message : t('error.generic');
			field = err instanceof ApiError ? (err.field ?? '') : '';
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>{t('setup.title')} · capivaraflow</title></svelte:head>

<AuthShell title={t('setup.title')} body={t('setup.body')}>
	{#if needed}
		<form class="grid gap-5" onsubmit={submit}>
			<div class="grid gap-2">
				<Label for="name">{t('Name')}</Label>
				<Input
					id="name"
					autocomplete="name"
					required
					bind:value={f.name}
					aria-invalid={field === 'name'}
				/>
			</div>
			<div class="grid gap-2">
				<Label for="email">{t('E-mail')}</Label>
				<Input
					id="email"
					type="email"
					autocomplete="email"
					required
					bind:value={f.email}
					aria-invalid={field === 'email'}
				/>
			</div>
			<div class="grid gap-2">
				<Label for="password">{t('Password')}</Label>
				<Input
					id="password"
					type="password"
					autocomplete="new-password"
					minlength={8}
					maxlength={256}
					required
					bind:value={f.password}
					aria-invalid={field === 'password'}
				/>
			</div>
			<div class="grid gap-2">
				<Label for="repeat">{t('Repeat the password')}</Label>
				<Input
					id="repeat"
					type="password"
					autocomplete="new-password"
					required
					bind:value={repeat}
					aria-invalid={field === 'repeat'}
				/>
			</div>
			<div class="grid gap-2">
				<Label for="ws">{t('Workspace name')}</Label>
				<Input id="ws" placeholder={t('setup.ws.example')} bind:value={f.workspace} />
			</div>
			{#if error}<p class="text-sm text-destructive" role="alert">{error}</p>{/if}
			<Button type="submit" size="lg" disabled={busy}>{t('Create account')}</Button>
			<p class="text-xs text-pretty text-muted-foreground">
				{t('legal.agree.before')}
				<a
					href="/legal/terms"
					target="_blank"
					class="font-medium text-foreground underline underline-offset-2"
				>
					{t('Terms of use')}
				</a>
				{t('legal.agree.and')}
				<a
					href="/legal/privacy"
					target="_blank"
					class="font-medium text-foreground underline underline-offset-2"
				>
					{t('Privacy and cookies')}
				</a>.
			</p>
		</form>
	{/if}
</AuthShell>
