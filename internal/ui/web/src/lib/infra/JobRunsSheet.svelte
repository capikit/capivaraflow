<script lang="ts">
	import { Square } from '@lucide/svelte';
	import { api } from '#lib/api.js';
	import { wsPath, can } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import type { JobRun, JobView } from '#lib/types.js';
	import * as Sheet from '#lib/components/ui/sheet/index.js';
	import * as Accordion from '#lib/components/ui/accordion/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import StateDot from './StateDot.svelte';
	import EventList from './EventList.svelte';
	import { act, fail } from './actions.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { runState, duration, attempt, waitingRetries } from './jobs.js';

	// The latest runs of a job, each with the end of its output.
	let { open = $bindable(false), job }: { open?: boolean; job: JobView | null } = $props();
	let runs = $state<JobRun[] | null>(null);
	// Failed attempts that wait for their next one: shown as retrying, and stoppable.
	const waitingIds = $derived(waitingRetries(runs ?? []));

	async function load() {
		if (!job) return;
		try {
			runs = await api.get<JobRun[]>(wsPath(`/jobs/${job.id}/runs`));
		} catch (e) {
			fail(e);
		}
	}
	$effect(() => {
		if (!open || !job) return;
		runs = null;
		load();
		const timer = setInterval(load, 3000);
		return () => clearInterval(timer);
	});
</script>

<Sheet.Root bind:open>
	<Sheet.Content side="right" class="flex data-[side=right]:w-full flex-col gap-0 sm:max-w-2xl">
		<Sheet.Header class="border-b">
			<Sheet.Title>{t('Runs')}: {job?.name}</Sheet.Title>
			<Sheet.Description>{t('infra.runs.body')}</Sheet.Description>
		</Sheet.Header>
		<div class="min-h-0 flex-1 overflow-y-auto p-4">
			{#if job}
				<h3 class="mb-2 text-sm font-medium">{t('Events')}</h3>
				<div class="mb-4"><EventList path={`/jobs/${job.id}/events`} limit={20} /></div>
				<h3 class="mb-2 text-sm font-medium">{t('Runs')}</h3>
			{/if}
			{#if runs === null}
				<Skeleton class="h-24" />
			{:else if !runs.length}
				<Empty.Root>
					<Empty.Header><Empty.Title>{t('infra.runs.empty')}</Empty.Title></Empty.Header>
				</Empty.Root>
			{:else}
				<Accordion.Root type="single" class="rounded-lg border px-3">
					{#each runs as r (r.id)}
						{@const waiting = waitingIds.has(r.id)}
						{@const st = runState(r, waiting)}
						{@const a = attempt(r)}
						<Accordion.Item value={r.id}>
							<Accordion.Trigger class="gap-3 hover:no-underline">
								<span class="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1">
									<StateDot tone={st.tone} label={t(st.label)} />
									{#if a}<Badge variant="secondary" class="font-normal tabular-nums">
											{t('attempt {n}/{total}', a)}
										</Badge>{/if}
									<span class="text-xs font-normal text-muted-foreground">
										{t('trigger.' + r.trigger)}
									</span>
									<span class="text-xs font-normal text-muted-foreground">
										{relTime(r.startedAt)}
									</span>
									{#if r.finishedAt}<span
											class="text-xs font-normal text-muted-foreground tabular-nums"
										>
											{duration(r)}
										</span>{/if}
								</span>
							</Accordion.Trigger>
							<Accordion.Content class="flex flex-col gap-2">
								{#if r.error}<p class="text-xs text-destructive">{r.error}</p>{/if}
								{#if waiting && r.retryAt}
									<p class="text-xs text-muted-foreground">
										{t('infra.runs.retryAt', { when: relTime(r.retryAt) })}
									</p>
								{/if}
								{#if (r.status === 'running' || waiting) && can('edit') && job}
									<div>
										<Button
											variant="outline"
											size="sm"
											onclick={() =>
												act(
													`/jobs/${job.id}/runs/${r.id}/stop`,
													t('Stopping {name}', { name: job.name }),
													load
												)}
										>
											<Square data-icon="inline-start" />{waiting ? t('Cancel retry') : t('Stop')}
										</Button>
									</div>
								{/if}
								{#if r.output}
									<pre
										class="max-h-80 overflow-auto rounded-md bg-muted/40 p-3 font-mono text-xs whitespace-pre-wrap">{r.output}</pre>
								{:else if r.status !== 'running'}
									<p class="text-xs text-muted-foreground">{t('infra.logs.empty')}</p>
								{/if}
							</Accordion.Content>
						</Accordion.Item>
					{/each}
				</Accordion.Root>
			{/if}
		</div>
	</Sheet.Content>
</Sheet.Root>
