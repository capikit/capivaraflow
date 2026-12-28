<script lang="ts">
	// What a check run found: the steps that would change something, the ones
	// already as asked, and the ones that could not be checked. Nothing was
	// changed; "Run for real" does it.
	import { ListChecks, Play, X, Equal, CircleHelp, CircleAlert, ArrowRight } from '@lucide/svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { editorUI } from './context';
	import { reveal } from '#lib/motion.js';

	const ui = editorUI();
	const ed = ui.ed;
	let dismissed = $state('');
	const ex = $derived(ed.execution?.check && !ed.running && ed.execution.id !== dismissed ? ed.execution : null);
	const plan = $derived(ex?.plan ?? []);
	const changes = $derived(plan.reduce((n, s) => n + (s.changes?.length ?? 0), 0));
	const skipped = $derived(plan.filter((s) => s.status === 'skipped').length);
	const failed = $derived(plan.filter((s) => s.status === 'error').length);

	const count = (key: string, n: number) => t(n === 1 ? key + '.one' : key, { n });

	// Says only what there is to say: changes when some step can foresee
	// them, and the steps that act only in a real run.
	const summary = $derived(
		[
			changes ? count('plan.summary', changes) : skipped ? '' : t('plan.summary.none'),
			skipped ? count('plan.summary.skipped', skipped) : '',
			failed ? count('plan.failed', failed) : ''
		]
			.filter(Boolean)
			.join(' ')
	);

	// The same run, now with its effects: it starts with what the check had.
	function forReal() {
		const data = ex?.triggerData;
		if (data && Object.keys(data).length) ed.run(undefined, false, { data });
		else ui.test();
	}

	// Known actions are translated; others (a module's) show as they come.
	function action(a: string) {
		const k = 'plan.action.' + a;
		const s = t(k);
		return s === k ? a : s;
	}
</script>

{#if ex}
	<section transition:reveal class="shrink-0 border-b bg-card text-[14px]" aria-label={t('plan.title')}>
		<div class="flex flex-wrap items-center gap-x-3 gap-y-2 px-3 py-2">
			<ListChecks class="size-4 shrink-0 text-muted-foreground" />
			<div class="min-w-0 flex-1">
				<span class="font-medium">{t(ex.mode === 'agent' ? 'plan.byAssistant' : 'plan.title')}</span>
				<span class="text-muted-foreground">{summary}</span>
			</div>
			<Button size="sm" onclick={forReal} disabled={failed > 0}>
				<Play data-icon="inline-start" />{t('plan.apply')}
			</Button>
			<Button size="icon-sm" variant="ghost" onclick={() => (dismissed = ex.id)} aria-label={t('Close')}><X /></Button>
		</div>
		{#if plan.length}
			<ul class="max-h-56 overflow-y-auto border-t px-3 py-1.5">
				{#each plan as step (step.nodeId)}
					<li class="flex flex-col gap-0.5 py-1.5 sm:flex-row sm:gap-3">
						<button
							class="w-full shrink-0 truncate text-left font-medium hover:underline sm:w-48"
							onclick={() => (ed.selected = step.nodeId)}
						>
							{step.nodeName}
						</button>
						<div class="min-w-0 flex-1">
							{#if step.status === 'error'}
								<p class="flex items-start gap-1.5 text-destructive">
									<CircleAlert class="mt-0.5 size-3.5 shrink-0" /><span class="break-words">{step.error}</span>
								</p>
							{:else if step.status === 'skipped'}
								<p class="flex items-start gap-1.5 text-muted-foreground">
									<CircleHelp class="mt-0.5 size-3.5 shrink-0" />{t('plan.skipped')}
								</p>
							{:else}
								{#each step.changes ?? [] as c}
									<p class="flex items-start gap-1.5">
										<ArrowRight class="mt-0.5 size-3.5 shrink-0 text-warning" />
										<span class="min-w-0 break-words">
											{action(c.action)}{#if c.target}: <span class="font-mono text-[13px]">{c.target}</span>{/if}
											{#if c.detail}<span class="text-muted-foreground"> ({t(c.detail)})</span>{/if}
										</span>
									</p>
								{/each}
								{#if step.unchanged || !step.changes?.length}
									<p class="flex items-start gap-1.5 text-muted-foreground">
										<Equal class="mt-0.5 size-3.5 shrink-0" />
										{step.changes?.length ? t('plan.unchanged', { n: step.unchanged ?? 0 }) : t('plan.none')}
									</p>
								{/if}
							{/if}
						</div>
					</li>
				{/each}
			</ul>
		{:else}
			<p class="border-t px-3 py-2 text-muted-foreground">{t('plan.empty')}</p>
		{/if}
	</section>
{/if}
