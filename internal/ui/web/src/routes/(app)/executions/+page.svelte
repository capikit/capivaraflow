<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t, relTime, duration } from '#lib/i18n/index.svelte.js';
	import type { ExecutionSummary } from '#lib/types.js';
	import StatusDot from '#lib/editor/StatusDot.svelte';

	let list = $state<ExecutionSummary[] | null>(null);
	let status = $state('');
	let more = $state(true);

	async function load(reset = true) {
		const before = !reset && list?.length ? `&before=${encodeURIComponent(list[list.length - 1].createdAt)}` : '';
		const page = await api.get<ExecutionSummary[]>(wsPath(`/executions?limit=50&status=${status}${before}`));
		list = reset ? page : [...(list ?? []), ...page];
		more = page.length === 50;
	}
	onMount(() => load());
	const took = (e: ExecutionSummary) =>
		e.startedAt && e.finishedAt ? duration(new Date(e.finishedAt).getTime() - new Date(e.startedAt).getTime()) : '';
</script>

<svelte:head><title>{t('Executions')} · llmflow</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-5xl px-6 pt-10 pb-16 sm:px-10">
		<header class="flex flex-wrap items-end justify-between gap-4">
			<h1 class="text-2xl font-semibold tracking-tight">{t('Executions')}</h1>
			<div class="flex rounded-lg border p-0.5 text-[13px]">
				{#each ['', 'success', 'error', 'running'] as s}
					<button class="rounded-md px-2.5 py-1 {status === s ? 'bg-accent font-medium' : 'text-muted-foreground hover:text-foreground'}" onclick={() => { status = s; load(); }}>
						{s ? t('status.' + s) : t('All')}
					</button>
				{/each}
			</div>
		</header>

		{#if list === null}
			<div class="mt-6 h-40 animate-pulse rounded-xl bg-muted"></div>
		{:else if !list.length}
			<p class="mt-12 text-sm text-muted-foreground">{t('empty.executions')}</p>
		{:else}
			<div class="mt-6 overflow-x-auto rounded-xl border bg-card">
				<table class="w-full text-left text-[13px]">
					<thead class="border-b text-xs text-muted-foreground">
						<tr>
							<th class="px-4 py-2.5 font-medium">{t('Workflow')}</th>
							<th class="px-4 py-2.5 font-medium">{t('Status')}</th>
							<th class="px-4 py-2.5 font-medium">{t('Trigger')}</th>
							<th class="px-4 py-2.5 font-medium">{t('Started')}</th>
							<th class="px-4 py-2.5 text-right font-medium">{t('Duration')}</th>
						</tr>
					</thead>
					<tbody>
						{#each list as e (e.id)}
							<tr class="relative border-b last:border-0 hover:bg-accent/40">
								<td class="px-4 py-2.5 font-medium">
									<a href="/workflow/{e.workflowId}?execution={e.id}" class="after:absolute after:inset-0">{e.workflowName || '—'}</a>
									{#if e.error}<div class="max-w-md truncate text-xs font-normal text-destructive" title={e.error}>{e.error}</div>{/if}
								</td>
								<td class="px-4 py-2.5"><StatusDot status={e.status} label /></td>
								<td class="px-4 py-2.5 text-muted-foreground">{t('mode.' + e.mode)}</td>
								<td class="px-4 py-2.5 text-muted-foreground" title={new Date(e.createdAt).toLocaleString()}>{relTime(e.createdAt)}</td>
								<td class="px-4 py-2.5 text-right text-muted-foreground tabular-nums">{took(e)}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
			{#if more}
				<div class="mt-4 text-center"><button class="text-[13px] text-muted-foreground hover:text-foreground" onclick={() => load(false)}>…</button></div>
			{/if}
		{/if}
	</div>
</div>
