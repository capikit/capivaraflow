<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { show } from '#lib/motion.js';
	import { mounted } from '#lib/apps/mount.js';
	import { LEGAL_VERSION } from './texts.js';

	// Shown once per browser, and again when the notice changes. It informs:
	// the only cookie is the one that keeps the session, so nothing is asked.
	const KEY = 'capivaraflow.cookies';
	let open = $state(false);
	onMount(() => (open = localStorage.getItem(KEY) !== LEGAL_VERSION));
	const ok = () => (localStorage.setItem(KEY, LEGAL_VERSION), (open = false));
	// Public pages built by users (apps, forms) are theirs, not the panel's,
	// also when an app has an address of its own.
	const panel = $derived(!mounted && !/^\/(apps|form|approval)(\/|$)/.test(page.url.pathname));
</script>

{#if open && panel}
	<div class="pointer-events-none fixed inset-x-0 bottom-0 z-50 flex justify-center p-3" transition:show>
		<div
			class="pointer-events-auto flex max-w-xl flex-col gap-3 rounded-lg border bg-card p-4 text-[13px] shadow-lg sm:flex-row sm:items-center"
			role="region"
			aria-label={t('Privacy and cookies')}
		>
			<p class="text-pretty text-muted-foreground">
				{t('cookies.notice')}
				<a href="/legal/privacy" class="font-medium text-foreground underline underline-offset-2">{t('cookies.more')}</a>
			</p>
			<Button size="sm" class="shrink-0" onclick={ok}>{t('cookies.ok')}</Button>
		</div>
	</div>
{/if}
