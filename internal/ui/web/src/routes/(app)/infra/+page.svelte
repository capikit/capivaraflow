<script lang="ts">
	import { onMount } from 'svelte';
	import { onAssistantChange } from '#lib/assistant/dock.svelte.js';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import {
		Box,
		CircleAlert,
		HardDrive,
		Layers,
		Route as RouteIcon,
		Server,
		Timer
	} from '@lucide/svelte';
	import { api } from '#lib/api.js';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import { wsPath, ws } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type {
		App,
		ContainerInfo,
		ImageBuild,
		ImageInfo,
		JobView,
		ParamOption,
		ProjectSummary,
		Route,
		ServiceView,
		UsageReport,
		VolumeView
	} from '#lib/types.js';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import ServicesPanel from '#lib/infra/ServicesPanel.svelte';
	import RoutesPanel from '#lib/infra/RoutesPanel.svelte';
	import JobsPanel from '#lib/infra/JobsPanel.svelte';
	import VolumesPanel from '#lib/infra/VolumesPanel.svelte';
	import ContainersPanel from '#lib/infra/ContainersPanel.svelte';
	import ImagesPanel from '#lib/infra/ImagesPanel.svelte';
	import LogsSheet from '#lib/infra/LogsSheet.svelte';
	import TerminalSheet from '#lib/infra/TerminalSheet.svelte';
	import QuotaBar from '#lib/infra/QuotaBar.svelte';
	import { fail } from '#lib/infra/actions.js';

	// The infrastructure of this workspace, apart from workflows: applications
	// capivaraflow keeps running, routes that reach them, jobs, volumes, and the
	// containers and images underneath.
	const tabs = [
		{ id: 'services', label: 'Applications', icon: Server },
		{ id: 'routes', label: 'Routes', icon: RouteIcon },
		{ id: 'jobs', label: 'Jobs', icon: Timer },
		{ id: 'volumes', label: 'Volumes', icon: HardDrive },
		{ id: 'containers', label: 'Containers', icon: Box },
		{ id: 'images', label: 'Images', icon: Layers }
	];
	// An unknown ?tab= (an old link, a typo) falls back to the first tab.
	const tab = $derived.by(() => {
		const want = page.url.searchParams.get('tab');
		return tabs.some((x) => x.id === want) ? (want as string) : 'services';
	});

	let status = $state<{ engine: string; limitsNote: string } | null>(null);
	let services = $state<ServiceView[] | null>(null);
	let routes = $state<Route[] | null>(null);
	let jobs = $state<JobView[] | null>(null);
	let volumes = $state<VolumeView[] | null>(null);
	let containers = $state<ContainerInfo[] | null>(null);
	let images = $state<ImageInfo[] | null>(null);
	let builds = $state<ImageBuild[] | null>(null);
	// What running containers use now; null when the engine cannot tell.
	let usage = $state<UsageReport | null>(null);
	let projects = $state<ParamOption[]>([]);
	let apps = $state<ParamOption[]>([]);
	let logs = $state({ open: false, title: '', path: '' });
	let shell = $state({ open: false, title: '', container: '' });
	let loads = $state(0);

	const serviceOptions = $derived((services ?? []).map((s) => ({ value: s.name, label: s.name })));
	const volumeOptions = $derived((volumes ?? []).map((v) => ({ value: v.name, label: v.name })));

	async function load() {
		try {
			[status, services, routes, jobs, volumes, containers, images, builds] = await Promise.all([
				api.get<{ engine: string; limitsNote: string }>(wsPath('/infra')),
				api.get<ServiceView[]>(wsPath('/services')),
				api.get<Route[]>(wsPath('/routes')),
				api.get<JobView[]>(wsPath('/jobs')),
				api.get<VolumeView[]>(wsPath('/volumes')),
				api.get<ContainerInfo[]>(wsPath('/containers')),
				api.get<ImageInfo[]>(wsPath('/images')),
				api.get<ImageBuild[]>(wsPath('/image-builds'))
			]);
			// Usage is extra: without it the page still works.
			usage = await api.get<UsageReport>(wsPath('/infra/usage')).catch(() => null);
			loads++;
		} catch (e) {
			fail(e);
		}
	}
	onAssistantChange(load);
	onMount(() => {
		load();
		Promise.all([api.get<ProjectSummary[]>(wsPath('/projects')), api.get<App[]>(wsPath('/apps'))])
			.then(([p, a]) => {
				projects = p.map((x) => ({ value: x.id, label: x.name }));
				apps = a.map((x) => ({ value: x.slug, label: x.name }));
			})
			.catch(fail);
		const timer = setInterval(load, 4000);
		return () => clearInterval(timer);
	});
	const showLogs = (title: string, path: string) => (logs = { open: true, title, path });
	const showShell = (title: string, container: string) =>
		(shell = { open: true, title, container });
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
		<Tabs.Root
			value={tab}
			onValueChange={(v) => goto(v === 'services' ? '/infra' : `?tab=${v}`, { replaceState: true })}
			class="mt-6"
		>
			<div class="-mx-4 overflow-x-auto overflow-y-hidden px-4 pb-1.5 sm:mx-0 sm:px-0">
				<Tabs.List variant="line">
					{#each tabs as tb (tb.id)}
						<Tabs.Trigger value={tb.id}><tb.icon />{t(tb.label)}</Tabs.Trigger>
					{/each}
				</Tabs.List>
			</div>
			<Tabs.Content value="services" class="mt-5">
				<ServicesPanel {services} {projects} {usage} reload={load} onlogs={showLogs} onshell={showShell} />
			</Tabs.Content>
			<Tabs.Content value="routes" class="mt-5">
				<RoutesPanel {routes} {projects} services={serviceOptions} {apps} reload={load} />
			</Tabs.Content>
			<Tabs.Content value="jobs" class="mt-5">
				<JobsPanel {jobs} {projects} reload={load} />
			</Tabs.Content>
			<Tabs.Content value="volumes" class="mt-5">
				<VolumesPanel {volumes} reload={load} />
			</Tabs.Content>
			<Tabs.Content value="containers" class="mt-5">
				<ContainersPanel {containers} {usage} reload={load} onlogs={showLogs} onshell={showShell} />
			</Tabs.Content>
			<Tabs.Content value="images" class="mt-5">
				<ImagesPanel {images} {builds} volumes={volumeOptions} reload={load} />
			</Tabs.Content>
		</Tabs.Root>
	</div>
</div>

<LogsSheet bind:open={logs.open} title={logs.title} path={logs.path} />
<TerminalSheet bind:open={shell.open} title={shell.title} container={shell.container} />
