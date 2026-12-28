<script lang="ts">
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { refusalLabel } from './said.js';
	import type { FirewallStats } from './traffic.js';

	// What a firewall did since the server started: how many it let in and
	// refused, how many it would refuse while it only watches, and the latest
	// of those, with the address to allow when somebody was refused by mistake.
	let { stats }: { stats: FirewallStats } = $props();

	const cards = $derived([
		{ label: t('infra.firewall.passed'), value: stats.passed },
		{ label: t('infra.firewall.refused'), value: stats.refused },
		{ label: t('infra.firewall.wouldRefuse'), value: stats.wouldRefuse }
	]);
</script>

<section aria-labelledby="firewall-counts" class="mb-6">
	<h3 id="firewall-counts" class="text-sm font-medium">{t('infra.firewall.since')}</h3>
	<dl class="mt-2 grid grid-cols-3 gap-2">
		{#each cards as c (c.label)}
			<div class="flex flex-col justify-between rounded-xl border bg-card px-3 py-2.5">
				<dt class="text-xs text-muted-foreground">{c.label}</dt>
				<dd class="mt-0.5 text-lg font-semibold tabular-nums">{c.value}</dd>
			</div>
		{/each}
	</dl>
	{#if stats.last?.length}
		<h3 class="mt-4 mb-2 text-sm font-medium">{t('infra.firewall.last')}</h3>
		<ul class="divide-y rounded-xl border bg-card text-sm">
			{#each stats.last as h, i (i)}
				<li class="flex flex-col gap-0.5 px-4 py-2.5 sm:flex-row sm:items-baseline sm:gap-3">
					<span class="w-28 shrink-0 text-xs text-muted-foreground">{relTime(h.at)}</span>
					<span class="shrink-0 font-mono text-xs">{h.address}</span>
					<span class="min-w-0 flex-1 [overflow-wrap:anywhere] text-muted-foreground">
						{h.route}: {refusalLabel(h.why)}{#if h.observed}{' '}({t('infra.firewall.letIn')}){/if}
					</span>
				</li>
			{/each}
		</ul>
	{/if}
</section>
