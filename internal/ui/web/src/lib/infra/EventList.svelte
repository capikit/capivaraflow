<script lang="ts">
	import { Info, TriangleAlert } from '@lucide/svelte';
	import { api } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t, relTime, i18n } from '#lib/i18n/index.svelte.js';
	import type { InfraEvent } from '#lib/types.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import Tip from '#lib/components/Tip.svelte';

	// The event history of one application, job or route (path is its
	// /events endpoint), most recent first, refreshed while shown.
	let { path, limit = 30 }: { path: string; limit?: number } = $props();
	let events = $state<InfraEvent[] | null>(null);
	let failed = $state(false);

	async function load() {
		try {
			events = await api.get<InfraEvent[]>(wsPath(`${path}?limit=${limit}`));
			failed = false;
		} catch {
			failed = true;
			events ??= [];
		}
	}
	$effect(() => {
		if (!path) return;
		events = null;
		load();
		const timer = setInterval(load, 4000);
		return () => clearInterval(timer);
	});

	const stamp = (iso: string) =>
		new Date(iso).toLocaleString(i18n.locale, { dateStyle: 'medium', timeStyle: 'medium' });
	function when(e: InfraEvent): string {
		const last = t('Last seen {when}', { when: stamp(e.lastSeen) });
		return e.count > 1 ? `${last}\n${t('First seen {when}', { when: stamp(e.firstSeen) })}` : last;
	}
</script>

{#if events === null}
	<Skeleton class="h-16" />
{:else if !events.length}
	<p class="text-xs text-muted-foreground">
		{failed ? t('infra.events.failed') : t('infra.events.empty')}
	</p>
{:else}
	<ol class="flex flex-col gap-1">
		{#each events as e (e.id)}
			{@const warn = e.type === 'warning'}
			<li
				class="flex gap-2 rounded-md px-2 py-1.5 text-xs data-[warn=true]:bg-amber-500/10"
				data-warn={warn}
			>
				<span class="mt-0.5 shrink-0">
					{#if warn}
						<TriangleAlert class="size-3.5 text-amber-600 dark:text-amber-400" aria-label={t('Warning')} />
					{:else}
						<Info class="size-3.5 text-muted-foreground" aria-label={t('Info')} />
					{/if}
				</span>
				<div class="min-w-0 flex-1">
					<div class="flex flex-wrap items-baseline gap-x-2">
						<span
							class="font-medium data-[warn=true]:text-amber-800 dark:data-[warn=true]:text-amber-300"
							data-warn={warn}>{e.reason}</span
						>
						{#if e.count > 1}
							<span class="text-muted-foreground tabular-nums">×{e.count}</span>
						{/if}
						<Tip text={when(e)}>
							{#snippet trigger(tip)}
								<time {...tip} datetime={e.lastSeen} class="ml-auto text-muted-foreground tabular-nums">
									{relTime(e.lastSeen)}
								</time>
							{/snippet}
						</Tip>
					</div>
					<p class="break-words text-muted-foreground">{e.message}</p>
				</div>
			</li>
		{/each}
	</ol>
{/if}
