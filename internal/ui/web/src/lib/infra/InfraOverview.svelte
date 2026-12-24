<script lang="ts">
	import { ChevronRight, CircleAlert } from '@lucide/svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import StateDot from './StateDot.svelte';
	import { statusLine } from './said.js';
	import { grouped, iconOf } from './sections.js';
	import { kindPath, type Kind, type Summary, type Tally } from './kinds.js';

	// The first view of the Infrastructure page: every kind, grouped as in
	// the menu, with how many there are and how they are doing; each opens
	// its list. What failed is listed first, each item opening its page.
	// The counts come from the server's summary (GET /infra/summary), the
	// same answer capi infra status, MCP and the assistant read.
	let { kinds, summary }: { kinds: Kind[]; summary: Summary | null } = $props();

	const groups = $derived(grouped(kinds.map((k) => k.name)));
	const label = (k: string) => (k === 'containers' ? t('infra.running') : t(`kind.${k}.plural`));
	const help = (k: string) => (k === 'containers' ? t('infra.containers.help') : t(`kind.${k}.help`));

	function tally(k: string): Tally | null {
		if (!summary) return null;
		if (k === 'containers') return summary.containers;
		return summary.kinds[k] ?? { total: 0, ok: 0, busy: 0, bad: 0, off: 0 };
	}

	const failed = $derived(summary?.failed ?? []);
	const tones = ['ok', 'busy', 'bad', 'off'] as const;
	// What runs shows every state; what only exists (a volume, a secret)
	// shows only what is wrong with it.
	const running = new Set(['container', 'domain', 'job', 'service', 'containers']);
	const shown = (k: string) => (running.has(k) ? tones : (['busy', 'bad'] as const));
</script>

{#if failed.length}
	<section class="mb-6 rounded-lg border border-destructive/40 bg-destructive/5 p-4" aria-labelledby="infra-attention">
		<h2 id="infra-attention" class="flex items-center gap-2 text-sm font-semibold">
			<CircleAlert class="size-4 text-destructive" />
			{t('infra.attention', { n: failed.length })}
		</h2>
		<ul class="mt-2 flex flex-col gap-1 ps-4">
			{#each failed.slice(0, 8) as r (r.kind + '/' + r.name)}
				<li>
					<a
						href={kindPath(r.kind, r.name)}
						class="flex flex-wrap items-baseline gap-x-2 rounded-md px-2 py-1 text-sm hover:bg-muted/60"
					>
						<span class="font-medium">{r.name}</span>
						<span class="text-xs text-muted-foreground">{t(`kind.${r.kind}`)}</span>
						<span class="min-w-0 truncate text-xs text-muted-foreground">{statusLine({ state: 'failed', reason: r.reason, message: r.message })}</span>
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
						class="group grid grid-cols-[2rem_minmax(0,1fr)] content-start gap-x-3 gap-y-1.5 rounded-lg border bg-card p-4 transition-colors hover:border-primary/50 hover:bg-muted/30 focus-visible:outline-2 focus-visible:outline-ring"
					>
						<!-- The icon has a column of its own; the name, the count and the
						     words share the other one's edge. -->
						<span class="grid size-8 place-items-center rounded-md bg-muted text-foreground">
							<Icon class="size-4" />
						</span>
						<div class="flex min-w-0 items-center gap-2">
							<span class="truncate font-medium">{label(k)}</span>
							<ChevronRight
								class="ms-auto size-4 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5"
							/>
						</div>
						{#if n === null}
							<Skeleton class="col-start-2 h-8 w-16" />
						{:else}
							<div class="col-start-2 flex items-center gap-3">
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
						<p class="col-start-2 line-clamp-2 text-xs text-muted-foreground">{help(k)}</p>
					</a>
				{/each}
			</div>
		</section>
	{/each}
</div>
