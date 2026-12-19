<script lang="ts">
	import { api, ApiError } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t, i18n } from '#lib/i18n/index.svelte.js';
	import type { ContainerLog } from '#lib/types.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { fail } from './actions.js';

	// The recent output of a container or an application, refreshed while open.
	let {
		open = $bindable(false),
		title,
		path,
		plain = false
	}: { open?: boolean; title: string; path: string; plain?: boolean } = $props();
	let lines = $state<ContainerLog[] | null>(null);

	async function load() {
		try {
			if (!plain) {
				lines = await api.get<ContainerLog[]>(wsPath(path + '?tail=500'));
				return;
			}
			// A resource's logs are text, one line each, marked with its pod.
			const res = await fetch('/api/v1' + wsPath(path + '?tail=500'), { credentials: 'same-origin' });
			if (!res.ok) throw new ApiError(res.status, 'error', (await res.json().catch(() => ({})))?.error?.message ?? res.statusText);
			const text = await res.text();
			lines = text
				.split('\n')
				.filter((l) => l !== '')
				.map((l) => ({ text: l }) as ContainerLog);
		} catch (e) {
			fail(e);
		}
	}
	$effect(() => {
		if (!open || !path) return;
		lines = null;
		load();
		const timer = setInterval(load, 4000);
		return () => clearInterval(timer);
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
		<div class="min-h-0 flex-1 overflow-auto bg-muted/30 p-3">
			{#if lines === null}
				<Skeleton class="h-24" />
			{:else if !lines.length}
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
