<script lang="ts">
	import { api, ApiError } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t, i18n } from '#lib/i18n/index.svelte.js';
	import type { ContainerLog } from '#lib/types.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';

	// The recent output of a container or an application, refreshed while open.
	let {
		open = $bindable(false),
		title,
		path,
		plain = false
	}: { open?: boolean; title: string; path: string; plain?: boolean } = $props();
	let lines = $state<ContainerLog[] | null>(null);
	// An error shows in the window, once, and stops the refreshing: a job
	// that never ran or a pod that is gone does not toast every 4 seconds.
	let error = $state('');
	let box = $state<HTMLElement | null>(null);

	async function load(at: string) {
		try {
			let next: ContainerLog[];
			if (!plain) {
				next = await api.get<ContainerLog[]>(wsPath(at + '?tail=500'));
			} else {
				// A resource's logs are text, one line each, marked with its pod.
				const res = await fetch('/api/v1' + wsPath(at + '?tail=500'), { credentials: 'same-origin' });
				if (!res.ok) throw new ApiError(res.status, 'error', (await res.json().catch(() => ({})))?.error?.message ?? res.statusText);
				next = (await res.text())
					.split('\n')
					.filter((l) => l !== '')
					.map((l) => ({ text: l }) as ContainerLog);
			}
			// An answer for another path (the window moved on) is dropped.
			if (at !== path || !open) return;
			// Follow the end, unless the reader scrolled up.
			const atEnd = !box || box.scrollHeight - box.scrollTop - box.clientHeight < 40;
			lines = next;
			if (atEnd) requestAnimationFrame(() => box?.scrollTo({ top: box.scrollHeight }));
		} catch (e) {
			if (at !== path) return;
			error = e instanceof ApiError ? e.message : t('error.generic');
			if (!lines) lines = [];
			stop();
		}
	}
	let timer: ReturnType<typeof setInterval> | undefined;
	const stop = () => clearInterval(timer);
	$effect(() => {
		if (!open || !path) return;
		const at = path;
		lines = null;
		error = '';
		load(at);
		timer = setInterval(() => load(at), 4000);
		return stop;
	});
	const time = (iso: string) =>
		new Date(iso).toLocaleTimeString(i18n.locale, {
			hour: '2-digit',
			minute: '2-digit',
			second: '2-digit'
		});
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="flex h-[85dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-5xl max-sm:h-dvh max-sm:max-h-dvh max-sm:max-w-none max-sm:rounded-none">
		<Dialog.Header class="border-b p-4 pr-12">
			<Dialog.Title>{t('Logs')}: {title}</Dialog.Title>
			<Dialog.Description>{t('infra.logs.body')}</Dialog.Description>
		</Dialog.Header>
		<div class="min-h-0 flex-1 overflow-auto bg-muted/30 p-3" bind:this={box}>
			{#if error}
				<p class="mb-2 rounded-md border border-destructive/40 bg-destructive/5 px-3 py-2 text-sm" role="alert">{error}</p>
			{/if}
			{#if lines === null}
				<Skeleton class="h-24" />
			{:else if !lines.length && !error}
				<p class="text-sm text-muted-foreground">{t('infra.logs.empty')}</p>
			{:else}
				<ol class="font-mono text-xs leading-relaxed">
					{#each lines as l, i (i)}
						<li class="flex gap-3">
							{#if l.time}<time class="shrink-0 text-muted-foreground tabular-nums">
									{time(l.time)}
								</time>{/if}
							<span
								class="min-w-0 break-words whitespace-pre-wrap data-[s=stderr]:text-amber-700 dark:data-[s=stderr]:text-amber-300"
								data-s={l.stream}
							>
								{l.text}
							</span>
						</li>
					{/each}
				</ol>
			{/if}
		</div>
	</Dialog.Content>
</Dialog.Root>
