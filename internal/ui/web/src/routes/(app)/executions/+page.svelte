<script lang="ts">
	import { copyText } from '#lib/copy.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import SearchSelect from '#lib/components/SearchSelect.svelte';
	import Tip from '#lib/components/Tip.svelte';
	import { onMount } from 'svelte';
	import { api, subscribe } from '#lib/api.js';
	import { after, goesOn, soon } from '#lib/runs.js';
	import { onAssistantChange } from '#lib/assistant/dock.svelte.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t, relTime, duration } from '#lib/i18n/index.svelte.js';
	import type { ExecutionSummary } from '#lib/types.js';
	import StatusDot from '#lib/editor/StatusDot.svelte';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { History, Eye, Workflow, Copy } from '@lucide/svelte';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import * as ContextMenu from '#lib/components/ui/context-menu/index.js';
	import { page as route } from '$app/state';
	import { goto } from '$app/navigation';
	import { can } from '#lib/session.svelte.js';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import ActivityLog from '#lib/audit/ActivityLog.svelte';

	// The workspace's history: what ran (executions) and what people, the
	// assistant and workflows did (activity). The view is in the address, so a
	// link can point at either.
	const view = $derived(route.url.searchParams.get('view') === 'activity' && can('members') ? 'activity' : 'runs');

	let list = $state<ExecutionSummary[] | null>(null);
	let status = $state('');
	let more = $state(true);
	const states = ['all', 'success', 'error', 'waiting', 'running'].map((s) => ({ value: s, label: s === 'all' ? t('All') : t('status.' + s) }));

	// The runs of one workflow; it is in the address too, for a link to them.
	const flow = $derived(route.url.searchParams.get('workflow') ?? '');
	let flows = $state<{ id: string; name: string }[]>([]);

	function show(s: string) {
		status = s === 'all' ? '' : s;
		load();
	}
	async function showFlow(id: string) {
		await goto(id ? `?workflow=${id}` : '?', { replaceState: true, reset: false });
		load();
	}

	const olderThan = (e?: ExecutionSummary) =>
		api.get<ExecutionSummary[]>(
			wsPath(`/executions?limit=50&status=${status}&workflowId=${flow}${e ? `&before=${encodeURIComponent(e.createdAt)}` : ''}`)
		);
	// Grows when something else is chosen above: an answer to what was chosen
	// before comes too late.
	let chosen = 0;
	async function load(reset = true) {
		const mine = reset ? ++chosen : chosen;
		const page = await olderThan(reset ? undefined : list?.at(-1));
		if (mine !== chosen) return;
		list = reset ? page : [...(list ?? []), ...page];
		more = page.length === 50;
	}
	/** Reads the rows on the screen again, down to the last run that has not
	 *  ended. Older pages somebody asked for stay. */
	async function refresh() {
		const mine = chosen;
		let read: ExecutionSummary[] = [];
		for (;;) {
			const page = await olderThan(read.at(-1));
			if (mine !== chosen || !list) return;
			read = [...read, ...page];
			const rest = page.length < 50 ? [] : after(read, list);
			if (rest.some(goesOn)) continue;
			list = [...read, ...rest];
			if (!rest.length) more = page.length === 50;
			return;
		}
	}
	const again = soon(refresh);
	// The server tells when a run is queued, begins, waits or ends: nothing is
	// asked while nothing runs. A page nobody looks at does not listen, and
	// catches up when it is back on the screen (a phone that was off).
	$effect(() => {
		if (view !== 'runs') return;
		let leave = () => {};
		const follow = () => {
			leave();
			leave = document.hidden
				? () => {}
				: subscribe(
						wsPath('/executions/events'),
						(ev) => ev.type === 'execution.changed' && (!flow || ev.data?.workflowId === flow) && again.ask(),
						again.ask,
						again.ask
					);
		};
		follow();
		document.addEventListener('visibilitychange', follow);
		return () => {
			document.removeEventListener('visibilitychange', follow);
			leave();
			again.stop();
		};
	});
	onMount(async () => {
		load();
		flows = await api.get(wsPath('/workflows'));
	});
	onAssistantChange(again.ask);
	const took = (e: ExecutionSummary) =>
		e.startedAt && e.finishedAt
			? duration(new Date(e.finishedAt).getTime() - new Date(e.startedAt).getTime())
			: '';
	const began = (e: ExecutionSummary) => t(e.check ? 'mode.check' : 'mode.' + e.mode);
</script>

<svelte:head><title>{t('History')} · capivaraflow</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="page-frame">
		<PageHeader icon={History} title={t('History')}>
			{#snippet extra()}
				{#if can('members')}
					<Tabs.Root value={view} onValueChange={(v) => goto(v === 'activity' ? '?view=activity' : '?', { replaceState: true })}>
						<Tabs.List>
							<Tabs.Trigger value="runs">{t('Executions')}</Tabs.Trigger>
							<Tabs.Trigger value="activity">{t('Activity')}</Tabs.Trigger>
						</Tabs.List>
					</Tabs.Root>
				{/if}
			{/snippet}
			{#snippet tools()}
				{#if view === 'runs'}
					<ToggleGroup.Root
						type="single"
						variant="outline"
						value={status || 'all'}
						onValueChange={(v) => v && show(v)}
						aria-label={t('Status')}
						class="max-sm:hidden"
					>
						{#each states as s (s.value)}
							<ToggleGroup.Item value={s.value} class="h-10 px-4">{s.label}</ToggleGroup.Item>
						{/each}
					</ToggleGroup.Root>
					<div class="w-full sm:hidden">
						<OptionSelect value={status || 'all'} options={states} onValueChange={show} aria-label={t('Status')} class="data-[size=default]:h-10" />
					</div>
					{#if flows.length > 1 || flow}
						<div class="w-full sm:w-64">
							<SearchSelect value={flow} options={[{ value: '', label: t('All workflows') }, ...flows.map((f) => ({ value: f.id, label: f.name }))]} onValueChange={showFlow} aria-label={t('Workflow')} class="h-10" />
						</div>
					{/if}
				{/if}
			{/snippet}
		</PageHeader>

		{#if view === 'activity'}
			<p class="appear mt-2 text-sm text-muted-foreground">{t('history.activity.body')}</p>
			<div class="appear mt-5"><ActivityLog /></div>
		{:else if list === null}
			<Skeleton class="mt-6 h-40 rounded-xl" />
		{:else if !list.length}
			<Empty.Root class="mt-8 border border-dashed">
				<Empty.Header>
					<Empty.Media variant="icon"><History /></Empty.Media>
					<Empty.Description>{t(status || flow ? 'history.none' : 'empty.executions')}</Empty.Description>
				</Empty.Header>
			</Empty.Root>
		{:else}
			<!-- Phones: one card per run instead of a wide table. -->
			<ul class="mt-6 divide-y rounded-xl border bg-card sm:hidden">
				{#each list as e (e.id)}
					<li class="relative px-4 py-3">
						<div class="flex items-center gap-3">
							<a
								href="/workflow/{e.workflowId}?execution={e.id}"
								class="min-w-0 flex-1 truncate text-sm font-medium after:absolute after:inset-0"
							>
								{e.workflowName || '—'}
							</a>
							<span class="text-xs text-muted-foreground"><StatusDot status={e.status} label /></span>
						</div>
						<div class="mt-0.5 flex gap-2 text-xs text-muted-foreground">
							<span>{relTime(e.createdAt)}</span>
							{#if took(e)}<span class="tabular-nums">{took(e)}</span>{/if}
							<span class="truncate">{began(e)}</span>
						</div>
						{#if e.error}<div class="mt-1 line-clamp-2 text-xs break-words text-destructive">
								{e.error}
							</div>{/if}
					</li>
				{/each}
			</ul>
			<div class="mt-6 hidden overflow-x-auto rounded-lg border bg-card sm:block">
				<Table.Root class="text-[14px]">
					<Table.Header class="list-head">
						<Table.Row>
							<Table.Head class="min-w-48 px-4">{t('Workflow')}</Table.Head>
							<Table.Head>{t('Status')}</Table.Head>
							<Table.Head class="hidden sm:table-cell">{t('Trigger')}</Table.Head>
							<Table.Head>{t('Started')}</Table.Head>
							<Table.Head class="hidden pr-4 text-right sm:table-cell">{t('Duration')}</Table.Head>
						</Table.Row>
					</Table.Header>
					<Table.Body>
						{#each list as e (e.id)}
							<ContextMenu.Root><ContextMenu.Trigger>{#snippet child({ props })}
							<Table.Row {...props} class="relative">
								<!-- It takes the room the others leave, and no more: a long
								     error does not push them out of the window. -->
								<Table.Cell class="w-full max-w-0 px-4 py-3.5 font-medium">
									<a
										href="/workflow/{e.workflowId}?execution={e.id}"
										class="block truncate after:absolute after:inset-0"
									>
										{e.workflowName || '—'}
									</a>
									{#if e.error}<Tip text={e.error}>
											{#snippet trigger(tip)}<div
													class="truncate text-xs font-normal text-destructive"
													{...tip}
												>
													{e.error}
												</div>{/snippet}
										</Tip>{/if}
								</Table.Cell>
								<Table.Cell><StatusDot status={e.status} label /></Table.Cell>
								<Table.Cell class="hidden text-muted-foreground sm:table-cell">
									{began(e)}
								</Table.Cell>
								<Tip text={new Date(e.createdAt).toLocaleString()}>
									{#snippet trigger(tip)}<Table.Cell class="text-muted-foreground" {...tip}>
											{relTime(e.createdAt)}
										</Table.Cell>{/snippet}
								</Tip>
								<Table.Cell
									class="hidden pr-4 text-right text-muted-foreground tabular-nums sm:table-cell"
								>
									{took(e)}
								</Table.Cell>
							</Table.Row>
							{/snippet}</ContextMenu.Trigger>
							<ContextMenu.Content class="w-56">
								<ContextMenu.Item onSelect={() => goto(`/workflow/${e.workflowId}?execution=${e.id}`)}><Eye />{t('Open this run')}</ContextMenu.Item>
								<ContextMenu.Item onSelect={() => goto(`/workflow/${e.workflowId}`)}><Workflow />{t('Open the workflow')}</ContextMenu.Item>
								{#if e.error}
									<ContextMenu.Separator />
									<ContextMenu.Item onSelect={() => copyText(e.error ?? '')}><Copy />{t('Copy the error')}</ContextMenu.Item>
								{/if}
							</ContextMenu.Content>
							</ContextMenu.Root>
						{/each}
					</Table.Body>
				</Table.Root>
			</div>
			{#if more}
				<div class="mt-4 text-center">
					<Button variant="ghost" size="sm" onclick={() => load(false)}>{t('Load more')}</Button>
				</div>
			{/if}
		{/if}
	</div>
</div>
