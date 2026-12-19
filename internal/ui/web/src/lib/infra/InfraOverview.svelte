<script lang="ts">
	import { ChevronRight, CircleAlert } from '@lucide/svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import StateDot from './StateDot.svelte';
	import { grouped, iconOf } from './sections.js';
	import { kindPath, tone, type Kind, type Resource } from './kinds.js';
	import type { ContainerInfo } from '#lib/types.js';

	// The first view of the Infrastructure page: every kind, grouped as in
	// the menu, with how many there are and how they are doing; each opens
	// its list. What failed is listed first, each item opening its page.
	let {
		kinds,
		items,
		containers
	}: { kinds: Kind[]; items: Record<string, Resource[] | null>; containers: ContainerInfo[] | null } = $props();

	const groups = $derived(grouped(kinds.map((k) => k.name)));
	const label = (k: string) => (k === 'containers' ? t('Containers') : t(`kind.${k}.plural`));
	const help = (k: string) => (k === 'containers' ? t('infra.containers.help') : t(`kind.${k}.help`));

	type Tally = { total: number; ok: number; busy: number; bad: number; off: number } | null;
	function tally(k: string): Tally {
		if (k === 'containers') {
			if (!containers) return null;
			const running = containers.filter((c) => c.state === 'running').length;
			return { total: containers.length, ok: running, busy: 0, bad: 0, off: containers.length - running };
		}
		const list = items[k];
		if (!list) return null;
		const out = { total: list.length, ok: 0, busy: 0, bad: 0, off: 0 };
		for (const r of list) out[tone(r.status)]++;
		return out;
	}

	const failed = $derived(
		kinds.flatMap((k) => (items[k.name] ?? []).filter((r) => r.status?.state === 'failed'))
	);
	const tones = ['ok', 'busy', 'bad', 'off'] as const;
	// What runs shows every state; what only exists (a volume, a secret)
	// shows only what is wrong with it.
	const running = new Set(['deployment', 'pod', 'job', 'service', 'route', 'containers']);
	const shown = (k: string) => (running.has(k) ? tones : (['busy', 'bad'] as const));
</script>

{#if failed.length}
	<section class="mb-6 rounded-lg border border-destructive/40 bg-destructive/5 p-4" aria-labelledby="infra-attention">
		<h2 id="infra-attention" class="flex items-center gap-2 text-sm font-semibold">
			<CircleAlert class="size-4 text-destructive" />
			{t('infra.attention', { n: failed.length })}
		</h2>
		<ul class="mt-3 flex flex-col gap-1">
			{#each failed.slice(0, 8) as r (r.kind + '/' + r.name)}
				<li>
					<a
						href={kindPath(r.kind, r.name)}
						class="flex flex-wrap items-baseline gap-x-2 rounded-md px-2 py-1 text-sm hover:bg-muted/60"
					>
						<span class="font-medium">{r.name}</span>
						<span class="text-xs text-muted-foreground">{t(`kind.${r.kind}.plural`)}</span>
						{#if r.status?.message}<span class="min-w-0 truncate text-xs text-muted-foreground">{r.status.message}</span>{/if}
					</a>
				</li>
			{/each}
		</ul>
	</section>
{/if}

<div class="flex flex-col gap-7">
	{#each groups as g (g.key)}
		<section aria-labelledby={`infra-group-${g.key}`}>
			<h2 id={`infra-group-${g.key}`} class="mb-2.5 text-sm font-semibold">{t(g.label)}</h2>
			<div class="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
				{#each g.items as k (k)}
					{@const Icon = iconOf(k)}
					{@const n = tally(k)}
					<a
						href={kindPath(k)}
						data-kind={k}
						aria-label={t('infra.open', { what: label(k) })}
						class="group flex flex-col gap-2 rounded-lg border bg-card p-4 transition-colors hover:border-primary/50 hover:bg-muted/30 focus-visible:outline-2 focus-visible:outline-ring"
					>
						<div class="flex items-center gap-2.5">
							<span class="grid size-8 place-items-center rounded-md bg-muted text-foreground">
								<Icon class="size-4" />
							</span>
							<span class="font-medium">{label(k)}</span>
							<ChevronRight
								class="ms-auto size-4 text-muted-foreground transition-transform group-hover:translate-x-0.5"
							/>
						</div>
						{#if n === null}
							<Skeleton class="h-7 w-16" />
						{:else}
							<div class="flex items-baseline gap-3">
								<span class="text-2xl font-semibold tabular-nums" data-testid="infra-count">{n.total}</span>
								{#if n.total === 0}
									<span class="text-xs text-muted-foreground">{t('infra.none')}</span>
								{:else}
									<span class="flex flex-wrap gap-x-3 gap-y-1">
										{#each shown(k) as tn (tn)}
											{#if n[tn]}<StateDot
													tone={tn}
													label={t(k === 'containers' && tn === 'ok' ? 'infra.count.running' : `infra.count.${tn}`, { n: n[tn] })}
												/>{/if}
										{/each}
									</span>
								{/if}
							</div>
						{/if}
						<p class="line-clamp-2 text-xs text-muted-foreground">{help(k)}</p>
					</a>
				{/each}
			</div>
		</section>
	{/each}
</div>
