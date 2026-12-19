<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import { onMount, untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ArrowRight, Globe, Pencil, RotateCcw, ScrollText, Server, SquareTerminal } from '@lucide/svelte';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t, tn, relTime } from '#lib/i18n/index.svelte.js';
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import CodeField from '#lib/editor/CodeField.svelte';
	import StateDot from '#lib/infra/StateDot.svelte';
	import ResourceMenu from '#lib/infra/ResourceMenu.svelte';
	import { actionIcon, fits } from '#lib/infra/menu.js';
	const RequestIcon = actionIcon('request');
	import ResourceDialog from '#lib/infra/ResourceDialog.svelte';
	import ActionDialog from '#lib/infra/ActionDialog.svelte';
	import LogsDialog from '#lib/infra/LogsDialog.svelte';
	import TerminalDialog from '#lib/infra/TerminalDialog.svelte';
	import VolumeFilesDialog from '#lib/infra/VolumeFilesDialog.svelte';
	import AccessLog from '#lib/infra/AccessLog.svelte';
	import { fail } from '#lib/infra/actions.js';
	import { buildChain, chained, type Chain, type Lists } from '#lib/infra/chain.js';
	import { writable } from '#lib/infra/access.js';
	import {
		kindPath,
		resourceHref,
		sectionsOf,
		show,
		stateLabel,
		toYAML,
		tone,
		type Kind,
		type KindAction,
		type Resource
	} from '#lib/infra/kinds.js';

	// One resource: its state and why, the way in from outside (route →
	// service → deployment → pods), its fields, what happened to it, its
	// versions and its file; with the same actions as its row in the list.
	interface InfraEvent {
		id: string;
		type: string;
		reason: string;
		message: string;
		count: number;
		lastSeen: string;
	}
	interface Version {
		number: number;
		current?: boolean;
		createdAt: string;
		source: string;
		by?: string;
		changes: string[];
		restoredFrom?: number;
		state: string;
		reason?: string;
		spec: Record<string, unknown>;
	}

	const kindName = $derived(page.params.kind ?? '');
	const name = $derived(decodeURIComponent(page.params.name ?? ''));

	let kind = $state<Kind | null>(null);
	let res = $state<Resource | null>(null);
	let missing = $state(false);
	let chain = $state<Chain | null>(null);
	let events = $state<InfraEvent[] | null>(null);
	let versions = $state<Version[] | null>(null);
	let open = $state<number | null>(null);
	let tab = $state('overview');

	let dialog = $state(false);
	let action = $state<{ open: boolean; action: KindAction | null }>({ open: false, action: null });
	let logs = $state({ open: false, title: '', path: '' });
	let shell = $state({ open: false, title: '', path: '' });
	let files = $state({ open: false, volume: '' });

	// A status reason in words; a code the interface does not know shows as it is.
	const reasonLabel = (r: string) => {
		const key = `infra.reason.${r}`;
		const said = t(key);
		return said === key ? r : said;
	};
	const has = (a: string) => !!kind?.actions?.some((x) => x.name === a);
	const request = $derived(kind?.actions?.find((a) => a.name === 'request' || a.name === 'check') ?? null);
	// Jobs and builds show their output through the logs action (a route's
	// logs are its Access tab).
	const logsAction = $derived(
		kindName === 'job' || kindName === 'build' ? (kind?.actions?.find((a) => a.name === 'logs') ?? null) : null
	);

	// Each load is numbered: an answer for a resource the page has left (a
	// link of the chain was clicked) is dropped, one load runs at a time,
	// the chain (four lists) is refreshed every third time, and an error is
	// said once rather than at every refresh.
	let loading = 0;
	let busy = false;
	let ticks = 0;
	let failing = false;
	async function load(force = false) {
		if (busy && !force) return;
		const seq = ++loading;
		const at = `${kindName}/${name}`;
		const stale = () => seq !== loading || at !== `${kindName}/${name}`;
		busy = true;
		try {
			if (!kind) {
				const kinds = await api.get<Kind[]>(wsPath('/infra/kinds'));
				if (stale()) return;
				kind = kinds.find((k) => k.name === kindName) ?? null;
				if (!kind) {
					missing = true;
					return;
				}
			}
			const got = await api.get<Resource>(wsPath(kindPath(kindName, name)));
			if (stale()) return;
			res = got;
			missing = false;
			if (force || chain === null || ticks++ % 3 === 0) {
				const c = await chainOf(kindName, got);
				if (stale()) return;
				chain = c;
			}
			if (tab === 'events' && has('events')) {
				const ev = await call<InfraEvent[]>('events');
				if (!stale()) events = ev;
			}
			if (tab === 'versions' && has('revisions')) {
				const v = await call<Version[]>('revisions');
				if (!stale()) versions = v;
			}
			failing = false;
		} catch (e) {
			if (stale()) return;
			if (e instanceof ApiError && e.status === 404) missing = true;
			else if (!failing) fail(e);
			failing = true;
		} finally {
			if (seq === loading) busy = false;
		}
	}

	/** The way in, from the lists of routes, services, deployments and pods. */
	async function chainOf(k: string, r: Resource): Promise<Chain | null> {
		if (!chained.has(k)) return null;
		const [route, service, deployment, pod] = await Promise.all(
			['route', 'service', 'deployment', 'pod'].map((x) => api.get<Resource[]>(wsPath(kindPath(x))).catch(() => [] as Resource[]))
		);
		return buildChain(k, r, { route, service, deployment, pod } satisfies Lists);
	}

	async function call<T>(a: string, args?: Record<string, unknown>): Promise<T> {
		const out = await api.post<{ result?: T } | T>(wsPath(kindPath(kindName, name) + `/actions/${a}`), { args: args ?? {} });
		return ((out as { result?: T })?.result ?? out) as T;
	}

	onMount(() => {
		const timer = setInterval(() => load(), 4000);
		return () => clearInterval(timer);
	});
	// Another resource: start over. Another tab: load what it shows.
	$effect(() => {
		void kindName;
		void name;
		untrack(() => {
			kind = null;
			res = null;
			chain = null;
			events = null;
			versions = null;
			tab = 'overview';
			failing = false;
			load(true);
		});
	});
	$effect(() => {
		void tab;
		untrack(() => {
			if (res) load(true);
		});
	});

	async function rollback(v: Version) {
		const ok = await confirmAction({
			title: t('infra.rollback.title', { n: v.number }),
			body: t('infra.rollback.body'),
			action: t('infra.action.rollback')
		});
		if (!ok) return;
		try {
			await call('rollback', { revision: v.number });
			await load();
		} catch (e) {
			fail(e);
		}
	}

	const fields = $derived(
		kind && res
			? kind.fields.filter((f) => res![f.name] !== undefined).map((f) => ({ f, v: res![f.name] }))
			: []
	);
	const sections = $derived(kind ? sectionsOf(kind) : []);
	const title = $derived(`${kindName}/${name}`);
</script>

<svelte:head><title>{name} · {t('Infrastructure')} · capivaraflow</title></svelte:head>

{#snippet link(k: string, r: Resource | undefined, label: string, current: boolean)}
	{#if r}
		<a
			href={resourceHref(k, r.name)}
			class="flex min-w-0 flex-col gap-1 rounded-lg border bg-card px-3 py-2 hover:bg-muted/50 data-[current=true]:border-primary data-[current=true]:ring-1 data-[current=true]:ring-primary"
			data-current={current}
		>
			<span class="text-xs text-muted-foreground first-letter:uppercase">{label}</span>
			<span class="truncate text-sm font-medium">{r.name}</span>
			<StateDot tone={tone(r.status)} label={r.status?.summary || t(stateLabel[r.status?.state ?? 'unknown'])} />
		</a>
	{:else}
		<div class="flex flex-col gap-1 rounded-lg border border-dashed px-3 py-2 text-muted-foreground">
			<span class="text-xs first-letter:uppercase">{label}</span>
			<span class="text-sm">{t('infra.chain.none')}</span>
		</div>
	{/if}
{/snippet}

<div class="h-full overflow-y-auto">
	<div class="page-frame">
		<PageHeader icon={Server} section={t('Infrastructure')} title={name}>
			{#snippet extra()}
				{#if res}
					<StateDot tone={tone(res.status)} label={t(stateLabel[res.status?.state ?? 'unknown'])} />
					<Badge variant="outline" class="font-normal">{t(`kind.${kindName}`)}</Badge>
					{#if res.meta?.owner}<Badge variant="outline" class="font-normal">{res.meta.owner}</Badge>{/if}
					{#if res.meta?.managedBy}
						<Badge variant="outline" class="font-normal">
							{t('infra.managedBy', { name: res.meta.managedBy.workflowName ?? res.meta.managedBy.workflow })}
						</Badge>
					{/if}
					{#if res.meta?.releasedFrom}
						<Tip text={t('infra.orphan.help', { name: res.meta.releasedFrom })}>
							{#snippet trigger(tip)}<Badge {...tip} variant="secondary" class="font-normal">{t('infra.orphan.badge')}</Badge>{/snippet}
						</Tip>
					{/if}
				{/if}
			{/snippet}
			{#snippet tools()}
				<Button variant="ghost" size="sm" href={`/infra/${kindName}`}>← {t(`kind.${kindName}.plural`)}</Button>
				{#if kind && res}
					{#if kind.edit && writable(res)}
						<Button size="sm" onclick={() => (dialog = true)}><Pencil />{t('Edit')}</Button>
					{/if}
					{#if has('logs') && (kindName === 'pod' || kindName === 'deployment')}
						<Button variant="outline" size="sm" onclick={() => (logs = { open: true, title, path: kindPath(kindName, name) + '/logs' })}>
							<ScrollText />{t('infra.action.logs')}
						</Button>
					{:else if logsAction}
						<!-- A job's or build's output: the logs action's answer. -->
						<Button variant="outline" size="sm" onclick={() => (action = { open: true, action: logsAction })}>
							<ScrollText />{t('infra.action.logs')}
						</Button>
					{/if}
					{#if has('shell') && fits(kindName, { name: 'shell' }, res)}
						<Button variant="outline" size="sm" onclick={() => (shell = { open: true, title, path: kindPath(kindName, name) + '/shell' })}>
							<SquareTerminal />{t('infra.action.shell')}
						</Button>
					{/if}
					{#if request && fits(kindName, request, res)}
						<Button variant="outline" size="sm" onclick={() => (action = { open: true, action: request })}>
							<RequestIcon />{t(`infra.action.${request.name}`)}
						</Button>
					{/if}
					<ResourceMenu
						{kind}
						resource={res}
						label
						shown={['edit', 'shell', ...(has('logs') && (kindName === 'pod' || kindName === 'deployment' || logsAction) ? ['logs'] : []), ...(request ? [request.name] : [])]}
						deleted={() => goto(`/infra/${kindName}`)}
						onedit={() => (dialog = true)}
						onaction={(_, a) => (action = { open: true, action: a })}
						onlogs={() => (logs = { open: true, title, path: kindPath(kindName, name) + '/logs' })}
						onshell={() => (shell = { open: true, title, path: kindPath(kindName, name) + '/shell' })}
						onfiles={() => (files = { open: true, volume: name })}
					/>
				{/if}
			{/snippet}
		</PageHeader>

		{#if missing}
			<Empty.Root class="mt-8 border border-dashed">
				<Empty.Header>
					<Empty.Title>{t('infra.missing', { name })}</Empty.Title>
					<Empty.Description>{t('infra.missing.body')}</Empty.Description>
				</Empty.Header>
			</Empty.Root>
		{:else if !res || !kind}
			<Skeleton class="mt-8 h-48 rounded-xl" />
		{:else}
			{#if res.status?.state === 'failed' || res.status?.message}
				<Alert.Root class="mt-6" variant={res.status?.state === 'failed' ? 'destructive' : 'default'}>
					<Alert.Title>{res.status?.reason ? reasonLabel(res.status.reason) : t(stateLabel[res.status?.state ?? 'unknown'])}</Alert.Title>
					<Alert.Description>{res.status?.message}</Alert.Description>
				</Alert.Root>
			{/if}

			{#if chain}
				<section class="mt-6" aria-labelledby="chain-title">
					<h2 id="chain-title" class="mb-2 flex items-center gap-2 text-sm font-medium"><Globe class="size-4" />{t('infra.chain.title')}</h2>
					<div class="flex flex-col gap-2 md:flex-row md:items-stretch">
						<div class="flex min-w-0 flex-1 flex-col gap-2">
							{#if chain.routes.length}
								{#each chain.routes as r (r.name)}{@render link('route', r, t('kind.route'), kindName === 'route' && r.name === name)}{/each}
							{:else}
								{@render link('route', undefined, t('kind.route'), false)}
							{/if}
						</div>
						<ArrowRight class="hidden size-4 shrink-0 self-center text-muted-foreground md:block" />
						<div class="flex min-w-0 flex-1 flex-col">
							{#if chain.app}
								<div class="flex flex-col gap-1 rounded-lg border bg-card px-3 py-2">
									<span class="text-xs text-muted-foreground">{t('App')}</span>
									<span class="truncate text-sm font-medium">{chain.app}</span>
								</div>
							{:else}
								<div class="flex flex-col gap-2">
									{#each chain.services as sv (sv.name)}{@render link('service', sv, t('kind.service'), kindName === 'service' && sv.name === name)}{:else}
										{@render link('service', undefined, t('kind.service'), false)}
									{/each}
								</div>
							{/if}
						</div>
						{#if !chain.app}
							<ArrowRight class="hidden size-4 shrink-0 self-center text-muted-foreground md:block" />
							<div class="flex min-w-0 flex-1 flex-col gap-2">
								{#each chain.workloads as w (w.kind + w.resource.name)}
									{@render link(w.kind, w.resource, t(`kind.${w.kind}`), kindName === w.kind && w.resource.name === name)}
								{:else}
									{@render link('deployment', undefined, t('kind.deployment'), false)}
								{/each}
							</div>
							<ArrowRight class="hidden size-4 shrink-0 self-center text-muted-foreground md:block" />
							<div class="flex min-w-0 flex-1 flex-col gap-2">
								{#each chain.pods as p (p.name)}{@render link('pod', p, t('kind.pod'), kindName === 'pod' && p.name === name)}{:else}
									{@render link('pod', undefined, t('kind.pod'), false)}
								{/each}
							</div>
						{/if}
					</div>
				</section>
			{/if}

			<Tabs.Root bind:value={tab} class="mt-8">
				<div class="-mx-4 overflow-x-auto px-4 pb-1.5 sm:mx-0 sm:px-0">
					<Tabs.List variant="line">
						<Tabs.Trigger value="overview">{t('Details')}</Tabs.Trigger>
						{#if has('logs') && kindName === 'route'}<Tabs.Trigger value="access">{t('infra.access')}</Tabs.Trigger>{/if}
						{#if has('events')}<Tabs.Trigger value="events">{t('infra.action.events')}</Tabs.Trigger>{/if}
						{#if has('revisions')}<Tabs.Trigger value="versions">{t('infra.action.revisions')}</Tabs.Trigger>{/if}
						<Tabs.Trigger value="yaml">YAML</Tabs.Trigger>
					</Tabs.List>
				</div>

				<Tabs.Content value="overview" class="mt-5">
					{#if res.status?.summary}
						<p class="mb-4 text-sm text-muted-foreground">{res.status.summary}</p>
					{/if}
					{#if !fields.length}
						<p class="text-sm text-muted-foreground">{t('infra.fields.none')}</p>
					{/if}
					{#each sections as s (s)}
						{@const list = fields.filter((x) => (x.f.section || 'general') === s)}
						{#if list.length}
							<h3 class="mt-5 mb-2 text-xs font-medium text-muted-foreground first:mt-0">{t(`infra.section.${s}`)}</h3>
							<dl class="grid gap-x-6 gap-y-3 rounded-xl border bg-card p-4 text-sm sm:grid-cols-[minmax(10rem,auto)_1fr]">
								{#each list as { f, v } (f.name)}
									<dt class="text-muted-foreground">{tn(f.label ?? f.name)}</dt>
									<dd class="min-w-0"><pre class="font-mono text-xs break-words whitespace-pre-wrap">{show(v)}</pre></dd>
								{/each}
							</dl>
						{/if}
					{/each}
					{#if res.meta}
						<p class="mt-4 text-xs text-muted-foreground">
							{t('infra.meta.line', { created: relTime(res.meta.createdAt), changed: relTime(res.meta.updatedAt) })}
						</p>
					{/if}
				</Tabs.Content>

				{#if has('logs') && kindName === 'route'}
					<Tabs.Content value="access" class="mt-5">
						<AccessLog route={name} active={tab === 'access'} />
					</Tabs.Content>
				{/if}

				<Tabs.Content value="events" class="mt-5">
					{#if events === null}
						<Skeleton class="h-24 rounded-xl" />
					{:else if !events.length}
						<p class="text-sm text-muted-foreground">{t('infra.events.none')}</p>
					{:else}
						<ul class="divide-y rounded-xl border bg-card text-sm">
							{#each events as e (e.id)}
								<li class="flex flex-col gap-0.5 px-4 py-2.5 sm:flex-row sm:items-baseline sm:gap-3">
									<span class="w-28 shrink-0 text-xs text-muted-foreground">{relTime(e.lastSeen)}</span>
									<span class="font-medium data-[w=warning]:text-destructive" data-w={e.type}>{e.reason}</span>
									<span class="min-w-0 flex-1 text-muted-foreground">{e.message}</span>
									{#if e.count > 1}<Badge variant="outline" class="font-normal">×{e.count}</Badge>{/if}
								</li>
							{/each}
						</ul>
					{/if}
				</Tabs.Content>

				<Tabs.Content value="versions" class="mt-5">
					{#if versions === null}
						<Skeleton class="h-24 rounded-xl" />
					{:else if !versions.length}
						<p class="rounded-xl border border-dashed px-4 py-6 text-center text-sm text-muted-foreground">{t('infra.versions.empty')}</p>
					{:else}
						<ul class="divide-y rounded-xl border bg-card text-sm">
							{#each versions as v (v.number)}
								<li class="px-4 py-3">
									<div class="flex flex-wrap items-center gap-2">
										<span class="font-medium">{t('infra.version', { n: v.number })}</span>
										{#if v.current}<Badge>{t('infra.version.current')}</Badge>{/if}
										<span class="text-xs text-muted-foreground">
											{relTime(v.createdAt)}{#if v.by}{' · '}{v.by}{/if}{' · '}{t(`revision.source.${v.source}`)}
										</span>
										<span class="text-xs text-muted-foreground">{t(`infra.version.state.${v.state}`)}{#if v.reason}: {v.reason}{/if}</span>
										<span class="flex w-full justify-end gap-1 sm:ml-auto sm:w-auto">
											<Button variant="ghost" size="sm" onclick={() => (open = open === v.number ? null : v.number)}>
												{open === v.number ? t('Hide') : t('Show')}
											</Button>
											{#if !v.current && writable(res)}
												<Button variant="outline" size="sm" onclick={() => rollback(v)}><RotateCcw />{t('infra.version.restore')}</Button>
											{/if}
										</span>
									</div>
									{#if v.restoredFrom}
										<p class="mt-1 text-xs text-muted-foreground">{t('infra.version.restoredFrom', { n: v.restoredFrom })}</p>
									{/if}
									{#if v.changes.length}
										<p class="mt-1 text-xs text-muted-foreground">{t('infra.version.changes', { fields: v.changes.join(', ') })}</p>
									{/if}
									{#if open === v.number}
										<pre class="mt-2 overflow-x-auto rounded-md border bg-muted/30 p-3 font-mono text-xs">{show(v.spec)}</pre>
									{/if}
								</li>
							{/each}
						</ul>
					{/if}
				</Tabs.Content>

				<Tabs.Content value="yaml" class="mt-5">
					<CodeField class="min-h-72" value={toYAML(res, kind)} language="yaml" title={kindName + '.yaml'} readonly onchange={() => {}} />
				</Tabs.Content>
			</Tabs.Root>
		{/if}
	</div>
</div>

{#if kind}
	<ResourceDialog bind:open={dialog} {kind} resource={res} saved={load} />
	{#if action.action}
		<ActionDialog bind:open={action.open} {kind} resource={res} action={action.action} done={load} />
	{/if}
{/if}
<LogsDialog bind:open={logs.open} title={logs.title} path={logs.path} plain />
<TerminalDialog bind:open={shell.open} title={shell.title} path={shell.path} />
<VolumeFilesDialog bind:open={files.open} volume={files.volume} />
