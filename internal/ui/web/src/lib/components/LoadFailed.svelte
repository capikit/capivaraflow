<script lang="ts">
	import { onMount } from 'svelte';
	import { afterNavigate } from '$app/navigation';
	import { toast } from 'svelte-sonner';
	import { CircleAlert } from '@lucide/svelte';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { ApiError } from '#lib/api.js';
	import { failures } from '#lib/failures.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';

	/** editing: the page holds work not saved yet, so it is only told, never drawn anew. */
	let { editing = false }: { editing?: boolean } = $props();

	// Leaving the page cuts the requests still going on; that is no failure.
	let leaving = false;

	function missed(e: PromiseRejectionEvent) {
		const err = e.reason;
		if (leaving || !(err instanceof ApiError)) return;
		e.preventDefault();
		// 401: the browser is already on its way to the sign-in page.
		if (err.status === 401) return;
		if (err.method === 'GET' && !editing) failures.add(err.path, err.message);
		else toast.error(err.message, { id: err.method + err.path.replace(/\?.*/, '') });
	}

	onMount(() => {
		const leave = () => (leaving = true);
		const back = () => (leaving = false);
		window.addEventListener('unhandledrejection', missed);
		window.addEventListener('pagehide', leave);
		window.addEventListener('pageshow', back);
		return () => {
			window.removeEventListener('unhandledrejection', missed);
			window.removeEventListener('pagehide', leave);
			window.removeEventListener('pageshow', back);
		};
	});
	afterNavigate(() => failures.clear());
</script>

{#if failures.message}
	<div class="shrink-0 px-4 pt-3 sm:px-6">
		<Alert.Root variant="destructive">
			<CircleAlert />
			<Alert.Title>{t('load.failed')}</Alert.Title>
			<Alert.Description>
				<p class="break-words">{failures.message}</p>
				<Button class="mt-2" size="sm" variant="outline" onclick={() => failures.retry()}>{t('chat.retry')}</Button>
			</Alert.Description>
		</Alert.Root>
	</div>
{/if}
