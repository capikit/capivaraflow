<script lang="ts">
	import { onMount } from 'svelte';
	import { onAssistantChange } from '#lib/assistant/dock.svelte.js';
	import { goto } from '$app/navigation';
	import { CircleAlert, Server } from '@lucide/svelte';
	import { api } from '#lib/api.js';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import { wsPath, ws } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ContainerInfo, UsageReport } from '#lib/types.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import ContainersPanel from '#lib/infra/ContainersPanel.svelte';
	import KindPanel from '#lib/infra/KindPanel.svelte';
	import ResourceDialog from '#lib/infra/ResourceDialog.svelte';
	import ActionDialog from '#lib/infra/ActionDialog.svelte';
	import LogsDialog from '#lib/infra/LogsDialog.svelte';
	import TerminalDialog from '#lib/infra/TerminalDialog.svelte';
	import VolumeFilesDialog from '#lib/infra/VolumeFilesDialog.svelte';
	import QuotaBar from '#lib/infra/QuotaBar.svelte';
	import { fail } from '#lib/infra/actions.js';
	import InfraNav from '#lib/infra/InfraNav.svelte';
	import { OVERVIEW } from '#lib/infra/sections.js';
	import InfraOverview from '#lib/infra/InfraOverview.svelte';
	import { kindPath, type Kind, type KindAction, type Resource } from '#lib/infra/kinds.js';

	// The infrastructure of this workspace, apart from workflows: one list
	// per kind the server has (pods, deployments, services, routes, jobs,
	// volumes, secrets, configs, networks, images, builds), and the
	// containers underneath, at /infra/<kind>; /infra sums them all up.
	let { tab }: { tab: string } = $props();
	let kinds = $state<Kind[]>([]);
	const current = $derived(kinds.find((k) => k.name === tab));
	// An address of a kind this server does not have goes to the overview.
	$effect(() => {
		if (kinds.length && tab !== 'containers' && tab !== OVERVIEW && !current) goto('/infra', { replaceState: true });
	});

	let status = $state<{ engine: string; limitsNote: string } | null>(null);
	let items = $state<Record<string, Resource[] | null>>({});
	let containers = $state<ContainerInfo[] | null>(null);
	let usage = $state<UsageReport | null>(null);
	let loads = $state(0);

	let dialog = $state<{ open: boolean; resource: Resource | null }>({ open: false, resource: null });
	let action = $state<{ open: boolean; resource: Resource | null; action: KindAction | null }>({ open: false, resource: null, action: null });
	let logs = $state({ open: false, title: '', path: '', plain: false });
	let shell = $state({ open: false, title: '', path: '' });
	let files = $state({ open: false, volume: '' });

	async function load() {
		try {
			status = await api.get<{ engine: string; limitsNote: string }>(wsPath('/infra'));
			if (tab === OVERVIEW) {
				// Every kind's list (one failing leaves that card waiting).
				const lists = await Promise.all(
					kinds.map((k) => api.get<Resource[]>(wsPath(kindPath(k.name))).catch(() => items[k.name] ?? null))
				);
				const next: Record<string, Resource[] | null> = {};
				kinds.forEach((k, i) => (next[k.name] = lists[i]));
				items = next;
				containers = await api.get<ContainerInfo[]>(wsPath('/containers')).catch(() => containers);
			} else if (tab === 'containers') {
				containers = await api.get<ContainerInfo[]>(wsPath('/containers'));
			} else if (current) {
				const name = current.name;
				const list = await api.get<Resource[]>(wsPath(kindPath(name)));
				items = { ...items, [name]: list };
			}
			// Usage is extra: without it the page still works.
			usage = await api.get<UsageReport>(wsPath('/infra/usage')).catch(() => null);
			loads++;
		} catch (e) {
			fail(e);
		}
	}
	onAssistantChange(load);
	onMount(() => {
		api.get<Kind[]>(wsPath('/infra/kinds'))
			.then((k) => (kinds = k))
			.catch(fail);
		// The overview asks for every list, so it refreshes less often.
		let ticks = 0;
		const timer = setInterval(() => {
			ticks++;
			if (kinds.length && (tab !== OVERVIEW || ticks % 3 === 0)) load();
		}, 4000);
		return () => clearInterval(timer);
	});
	// A new tab loads at once.
	$effect(() => {
		void tab;
		if (kinds.length) load();
	});

	const open = (r: Resource) => `${current?.name}/${r.name}`;
</script>

<svelte:head><title>{t('Infrastructure')} · capivaraflow</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="page-frame">
		<PageHeader icon={Server} title={t('Infrastructure')} lead={t('infra.body')} />

		{#if status && !status.engine}
			<Alert.Root class="mt-6">
				<CircleAlert />
				<Alert.Title>{t('infra.unavailable.title')}</Alert.Title>
				<Alert.Description>{t('infra.unavailable.body')}</Alert.Description>
			</Alert.Root>
		{:else if status?.limitsNote}
			<Alert.Root class="mt-6">
				<CircleAlert />
				<Alert.Title>{t('infra.limits.title')}</Alert.Title>
				<!-- The server's known notes have translations keyed by their text. -->
				<Alert.Description>{t(status.limitsNote)}</Alert.Description>
			</Alert.Root>
		{/if}

		{#if status?.engine}<QuotaBar refresh={loads} />{/if}

		{#if ws()?.system}
			<p class="mt-4 rounded-md border border-agent/40 bg-agent-soft px-3 py-2 text-sm">{t('ws.system.note')}</p>
		{/if}
		<div class="mt-6 grid gap-5 md:grid-cols-[12rem_minmax(0,1fr)] md:gap-6 xl:gap-8">
			{#if kinds.length}
				<InfraNav kinds={kinds.map((k) => k.name)} current={tab} />
			{/if}
			<section class="min-w-0" aria-live="polite">
				{#if tab === OVERVIEW}
					<InfraOverview {kinds} {items} {containers} />
				{:else if tab === 'containers'}
					<ContainersPanel
						{containers}
						{usage}
						reload={load}
						onlogs={(title, path) => (logs = { open: true, title, path, plain: false })}
						onshell={(title, id) => (shell = { open: true, title, path: `/containers/${encodeURIComponent(id)}/shell` })}
					/>
				{:else if current}
					{#key current.name}
						<KindPanel
							kind={current}
							items={items[current.name] ?? null}
							reload={load}
							oncreate={() => (dialog = { open: true, resource: null })}
							onedit={(r) => (dialog = { open: true, resource: r })}
							onaction={(r, a) => (action = { open: true, resource: r, action: a })}
							onlogs={(r) => (logs = { open: true, title: open(r), path: kindPath(current.name, r.name) + '/logs', plain: true })}
							onshell={(r) => (shell = { open: true, title: open(r), path: kindPath(current.name, r.name) + '/shell' })}
							onfiles={(r) => (files = { open: true, volume: r.name })}
						/>
					{/key}
				{/if}
			</section>
		</div>
	</div>
</div>

{#if current}
	<ResourceDialog bind:open={dialog.open} kind={current} resource={dialog.resource} saved={load} />
	{#if action.action}
		<ActionDialog bind:open={action.open} kind={current} action={action.action} resource={action.resource} done={load} />
	{/if}
{/if}
<LogsDialog bind:open={logs.open} title={logs.title} path={logs.path} plain={logs.plain} />
<TerminalDialog bind:open={shell.open} title={shell.title} path={shell.path} />
<VolumeFilesDialog bind:open={files.open} volume={files.volume} changed={load} />
