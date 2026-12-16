<script lang="ts">
	import { api, ApiError } from '#lib/api.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';

	// The sign-in of an app for members, shown in the app's own page: at an
	// address of its own the panel's sign-in page does not exist.
	let { onsignedin }: { onsignedin: () => void } = $props();

	let email = $state('');
	let password = $state('');
	let error = $state('');
	let busy = $state(false);

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			await api.post('/auth/login', { email, password });
			onsignedin();
		} catch (err) {
			error = err instanceof ApiError ? err.message : t('error.generic');
		} finally {
			busy = false;
		}
	}
</script>

<main class="mx-auto flex min-h-dvh w-full max-w-sm flex-col justify-center px-6 py-12">
	<h1 class="font-display text-2xl leading-tight font-semibold tracking-tight text-balance">{t('app.signin.title')}</h1>
	<p class="mt-2 text-muted-foreground text-pretty">{t('app.signin.body')}</p>
	<form class="mt-8 grid gap-5" onsubmit={submit}>
		<div class="grid gap-2">
			<Label for="app-email">{t('E-mail')}</Label>
			<Input id="app-email" type="email" autocomplete="email" required bind:value={email} />
		</div>
		<div class="grid gap-2">
			<Label for="app-password">{t('Password')}</Label>
			<Input id="app-password" type="password" autocomplete="current-password" required bind:value={password} />
		</div>
		{#if error}<p class="text-sm text-destructive" role="alert">{error}</p>{/if}
		<Button type="submit" size="lg" disabled={busy}>{t('Sign in')}</Button>
	</form>
</main>
