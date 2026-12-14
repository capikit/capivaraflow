<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import { confirmAction, askText } from '#lib/ask/ask.svelte.js';
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import {
		Box,
		Layers,
		MoreHorizontal,
		RotateCw,
		Play,
		Square,
		ScrollText,
		Server,
		Trash2,
		CircleAlert
	} from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath, can } from '#lib/session.svelte.js';
	import { t, relTime, i18n } from '#lib/i18n/index.svelte.js';
	import type { ServiceView, ContainerInfo, ContainerLog, ImageInfo } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import * as Sheet from '#lib/components/ui/sheet/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';

	// What llmflow runs on this server: services it keeps alive, every
	// container of this workspace, and the images they come from.
	const tab = $derived(page.url.searchParams.get('tab') ?? 'services');
	let status = $state<{ engine: string; limitsNote: string } | null>(null);
	let services = $state<ServiceView[] | null>(null);
	let containers = $state<ContainerInfo[] | null>(null);
	let images = $state<ImageInfo[] | null>(null);
	let logs = $state<{ open: boolean; title: string; lines: ContainerLog[] | null; path: string }>({
		open: false,
		title: '',
		lines: null,
		path: ''
	});

	async function load() {
		const [st, sv, ct, im] = await Promise.all([
			api.get<{ engine: string; limitsNote: string }>(wsPath('/infra')),
			api.get<ServiceView[]>(wsPath('/services')),
			api.get<ContainerInfo[]>(wsPath('/containers')),
			api.get<ImageInfo[]>(wsPath('/images'))
		]);
		status = st;
		services = sv;
		containers = ct;
		images = im;
	}
	onMount(() => {
		load();
		const timer = setInterval(() => {
			load();
			if (logs.open) refreshLogs();
		}, 4000);
		return () => clearInterval(timer);
	});

	function fail(e: unknown) {
		toast.error(e instanceof ApiError ? e.message : t('error.generic'));
	}
	async function act(path: string, done: string) {
		try {
			await api.post(wsPath(path));
			toast.success(done);
			await load();
		} catch (e) {
			fail(e);
		}
	}
	async function remove(path: string, name: string) {
		if (
			!(await confirmAction({
				title: t('confirm.delete', { name }),
				action: t('Delete'),
				destructive: true
			}))
		)
			return;
		try {
			await api.del(wsPath(path));
			await load();
		} catch (e) {
			fail(e);
		}
	}
	async function refreshLogs() {
		try {
			logs.lines = await api.get<ContainerLog[]>(wsPath(logs.path + '?tail=500'));
		} catch (e) {
			fail(e);
		}
	}
	function showLogs(title: string, path: string) {
		logs = { open: true, title, lines: null, path };
		refreshLogs();
	}

	function health(s: ServiceView): { label: string; tone: 'ok' | 'busy' | 'bad' | 'off' } {
		if (s.stopped) return { label: t('Stopped'), tone: 'off' };
		if (s.status.lastError && s.status.ready < s.status.desired)
			return { label: t('Failing'), tone: 'bad' };
		if (s.status.updating) return { label: t('Updating'), tone: 'busy' };
		return { label: t('Running'), tone: 'ok' };
	}
	function role(c: ContainerInfo): string {
		const r = c.labels?.['io.llmflow.role'];
		if (r === 'service') return t('Service');
		if (r === 'code') return t('Code run');
		return t('Workflow');
	}
	function time(iso: string) {
		return new Date(iso).toLocaleTimeString(i18n.locale, {
			hour: '2-digit',
			minute: '2-digit',
			second: '2-digit'
		});
	}
</script>

<svelte:head><title>{t('Infrastructure')} · llmflow</title></svelte:head>

{#snippet containerActions(c: ContainerInfo)}
	<Tip text={t('Logs')}>
		{#snippet trigger(tip)}<Button
				size="icon-sm"
				variant="ghost"
				{...tip}
				aria-label={t('Logs')}
				onclick={() => showLogs(c.name, `/containers/${c.id}/logs`)}
			>
				<ScrollText />
			</Button>{/snippet}
	</Tip>
	{#if can('edit')}
		{#if c.state === 'running'}
			<Tip text={t('Stop')}>
				{#snippet trigger(tip)}<Button
						size="icon-sm"
						variant="ghost"
						{...tip}
						aria-label={t('Stop')}
						onclick={() => act(`/containers/${c.id}/stop`, t('Stopping {name}', { name: c.name }))}
					>
						<Square />
					</Button>{/snippet}
			</Tip>
		{:else}
			<Tip text={t('Start')}>
				{#snippet trigger(tip)}<Button
						size="icon-sm"
						variant="ghost"
						{...tip}
						aria-label={t('Start')}
						onclick={() => act(`/containers/${c.id}/start`, t('Starting {name}', { name: c.name }))}
					>
						<Play />
					</Button>{/snippet}
			</Tip>
		{/if}
		<Tip text={t('Delete')}>
			{#snippet trigger(tip)}<Button
					size="icon-sm"
					variant="ghost"
					{...tip}
					aria-label={t('Delete')}
					onclick={() => remove(`/containers/${c.id}`, c.name)}
				>
					<Trash2 />
				</Button>{/snippet}
		</Tip>
	{/if}
{/snippet}

{#snippet tone(kind: string, label: string)}
	<span class="inline-flex items-center gap-1.5 text-xs font-medium">
		<span
			class="size-2 rounded-full bg-muted-foreground data-[t=bad]:bg-destructive data-[t=busy]:animate-pulse data-[t=busy]:bg-amber-500 data-[t=ok]:bg-emerald-500"
			data-t={kind}
		></span>{label}
	</span>
{/snippet}

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-5xl px-4 pt-7 pb-16 sm:px-8 sm:pt-10">
		<header class="flex flex-wrap items-end justify-between gap-4">
			<div>
				<h1
					class="font-display text-[30px] leading-[1.05] font-semibold tracking-tight sm:text-[34px]"
				>
					{t('Infrastructure')}
				</h1>
				{#if status?.engine}
					<p class="mt-2 text-[16px] text-pretty text-muted-foreground">
						{t(status.engine === 'docker' ? 'infra.engine.docker' : 'infra.engine.builtin')}
					</p>
				{/if}
			</div>
		</header>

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
				<Alert.Description>{status.limitsNote}</Alert.Description>
			</Alert.Root>
		{/if}

		<Tabs.Root
			value={tab}
			onValueChange={(v) => goto(v === 'services' ? '/infra' : `?tab=${v}`, { replaceState: true })}
			class="mt-6"
		>
			<Tabs.List variant="line">
				<Tabs.Trigger value="services"><Server />{t('Services')}</Tabs.Trigger>
				<Tabs.Trigger value="containers"><Box />{t('Containers')}</Tabs.Trigger>
				<Tabs.Trigger value="images"><Layers />{t('Images')}</Tabs.Trigger>
			</Tabs.List>

			<Tabs.Content value="services" class="mt-5">
				{#if services === null}
					<Skeleton class="h-40 rounded-xl" />
				{:else if !services.length}
					<Empty.Root class="border border-dashed">
						<Empty.Header>
							<Empty.Media variant="icon"><Server /></Empty.Media>
							<Empty.Title>{t('infra.services.empty.title')}</Empty.Title>
							<Empty.Description>{t('infra.services.empty.body')}</Empty.Description>
						</Empty.Header>
					</Empty.Root>
				{:else}
					<ul class="grid gap-3">
						{#each services as s (s.id)}
							{@const h = health(s)}
							<li class="rounded-xl border bg-card p-4">
								<div class="flex flex-wrap items-start gap-3">
									<div class="min-w-0 flex-1">
										<div class="flex flex-wrap items-center gap-x-3 gap-y-1">
											<h2 class="font-semibold">{s.name}</h2>
											{@render tone(h.tone, h.label)}
											<span class="text-xs text-muted-foreground tabular-nums">
												{t('{ready} of {desired} ready', {
													ready: s.status.ready,
													desired: s.status.desired
												})}
											</span>
										</div>
										<p class="mt-0.5 truncate font-mono text-xs text-muted-foreground">{s.image}</p>
									</div>
									<Button
										variant="outline"
										size="sm"
										onclick={() => showLogs(s.name, `/services/${s.id}/logs`)}
									>
										<ScrollText data-icon="inline-start" />{t('Logs')}
									</Button>
									{#if can('edit')}
										<DropdownMenu.Root>
											<DropdownMenu.Trigger
												class="grid size-8 place-items-center rounded-md text-muted-foreground hover:bg-accent"
												aria-label={t('More')}
											>
												<MoreHorizontal class="size-4" />
											</DropdownMenu.Trigger>
											<DropdownMenu.Content align="end">
												<DropdownMenu.Group>
													<DropdownMenu.Item
														onclick={() =>
															act(
																`/services/${s.id}/restart`,
																t('Restarting {name}', { name: s.name })
															)}
													>
														<RotateCw />{t('Restart')}
													</DropdownMenu.Item>
													{#if s.stopped}
														<DropdownMenu.Item
															onclick={() =>
																act(
																	`/services/${s.id}/start`,
																	t('Starting {name}', { name: s.name })
																)}
														>
															<Play />{t('Start')}
														</DropdownMenu.Item>
													{:else}
														<DropdownMenu.Item
															onclick={() =>
																act(
																	`/services/${s.id}/stop`,
																	t('Stopping {name}', { name: s.name })
																)}
														>
															<Square />{t('Stop')}
														</DropdownMenu.Item>
													{/if}
													<DropdownMenu.Item
														variant="destructive"
														onclick={() => remove(`/services/${s.id}`, s.name)}
													>
														<Trash2 />{t('Delete')}
													</DropdownMenu.Item>
												</DropdownMenu.Group>
											</DropdownMenu.Content>
										</DropdownMenu.Root>
									{/if}
								</div>
								<dl class="mt-3 grid gap-x-6 gap-y-2 text-sm sm:grid-cols-3">
									<div>
										<dt class="text-xs text-muted-foreground">{t('Address')}</dt>
										<dd class="font-mono text-xs">
											{#each s.status.endpoints as e}
												<Tip text={e.error}>
													{#snippet trigger(tip)}<span
															class="block"
															class:text-destructive={e.error}
															{...tip}
														>
															{e.address || '—'} → {e.target}
														</span>{/snippet}
												</Tip>
											{:else}
												<span class="text-muted-foreground">{t('No ports')}</span>
											{/each}
										</dd>
									</div>
									<div>
										<dt class="text-xs text-muted-foreground">{t('Copies')}</dt>
										<dd class="flex flex-wrap gap-1">
											{#each s.status.replicas as r (r.id)}
												<Tip text={r.current ? '' : t('Previous version')}>
													{#snippet trigger(tip)}<Badge
															variant={r.state === 'running' ? 'secondary' : 'outline'}
															class="font-mono text-[10px]"
															{...tip}
														>
															{r.name}{r.current ? '' : ' ↺'}
														</Badge>{/snippet}
												</Tip>
											{:else}
												<span class="text-xs text-muted-foreground">—</span>
											{/each}
										</dd>
									</div>
									<div>
										<dt class="text-xs text-muted-foreground">{t('Restarts')}</dt>
										<dd class="text-xs tabular-nums">{s.status.restarts}</dd>
									</div>
								</dl>
								{#if s.status.lastError}
									<p
										class="mt-3 rounded-md bg-destructive/10 px-3 py-2 font-mono text-xs text-destructive"
									>
										{s.status.lastError}
									</p>
								{/if}
							</li>
						{/each}
					</ul>
				{/if}
			</Tabs.Content>

			<Tabs.Content value="containers" class="mt-5">
				{#if containers === null}
					<Skeleton class="h-40 rounded-xl" />
				{:else if !containers.length}
					<Empty.Root class="border border-dashed">
						<Empty.Header>
							<Empty.Media variant="icon"><Box /></Empty.Media>
							<Empty.Title>{t('infra.containers.empty')}</Empty.Title>
						</Empty.Header>
					</Empty.Root>
				{:else}
					<ul class="divide-y rounded-xl border bg-card sm:hidden">
						{#each containers as c (c.id)}
							<li class="flex items-center gap-2 py-2.5 pr-2 pl-4">
								<div class="min-w-0 flex-1">
									<div class="flex items-center gap-2">
										<span class="truncate text-sm font-medium">{c.name}</span>
										{@render tone(
											c.state === 'running' ? 'ok' : c.exitCode ? 'bad' : 'off',
											c.state === 'running'
												? t('Running')
												: t('Exited ({code})', { code: c.exitCode })
										)}
									</div>
									<div class="flex gap-2 truncate text-xs text-muted-foreground">
										<span>{role(c)}</span><span>{relTime(c.startedAt ?? c.createdAt)}</span>
									</div>
								</div>
								{@render containerActions(c)}
							</li>
						{/each}
					</ul>
					<div class="hidden overflow-x-auto rounded-xl border bg-card sm:block">
						<Table.Root class="text-[13px]">
							<Table.Header>
								<Table.Row>
									<Table.Head class="px-4">{t('Name')}</Table.Head>
									<Table.Head>{t('State')}</Table.Head>
									<Table.Head class="hidden md:table-cell">{t('Image')}</Table.Head>
									<Table.Head class="hidden sm:table-cell">{t('Created by')}</Table.Head>
									<Table.Head class="hidden sm:table-cell">{t('Started')}</Table.Head>
									<Table.Head class="pr-4 text-right">
										<span class="sr-only">{t('Actions')}</span>
									</Table.Head>
								</Table.Row>
							</Table.Header>
							<Table.Body>
								{#each containers as c (c.id)}
									<Table.Row>
										<Table.Cell class="px-4 font-medium">
											{c.name}
											{#if c.ports?.length}
												<span class="block font-mono text-[11px] font-normal text-muted-foreground">
													{c.ports
														.map((p) => `${p.hostIp || '127.0.0.1'}:${p.host} → ${p.container}`)
														.join(', ')}
												</span>
											{/if}
										</Table.Cell>
										<Table.Cell>
											{@render tone(
												c.state === 'running' ? 'ok' : c.exitCode ? 'bad' : 'off',
												c.state === 'running'
													? t('Running')
													: t('Exited ({code})', { code: c.exitCode })
											)}
										</Table.Cell>
										<Tip text={c.image}>
											{#snippet trigger(tip)}<Table.Cell
													class="hidden max-w-56 truncate font-mono text-xs text-muted-foreground md:table-cell"
													{...tip}
												>
													{c.image}
												</Table.Cell>{/snippet}
										</Tip>
										<Table.Cell class="hidden text-muted-foreground sm:table-cell">
											{#if c.labels?.['io.llmflow.workflow'] && c.labels?.['io.llmflow.role'] !== 'service'}
												<a
													class="hover:underline"
													href="/workflow/{c.labels['io.llmflow.workflow']}"
												>
													{role(c)}
												</a>
											{:else}
												{role(c)}
											{/if}
										</Table.Cell>
										<Tip text={c.startedAt ? new Date(c.startedAt).toLocaleString() : ''}>
											{#snippet trigger(tip)}<Table.Cell
													class="hidden text-muted-foreground sm:table-cell"
													{...tip}
												>
													{relTime(c.startedAt ?? c.createdAt)}
												</Table.Cell>{/snippet}
										</Tip>
										<Table.Cell class="pr-4 text-right whitespace-nowrap">
											{@render containerActions(c)}
										</Table.Cell>
									</Table.Row>
								{/each}
							</Table.Body>
						</Table.Root>
					</div>
					{#if containers.some((c) => c.labels?.['io.llmflow.role'] === 'service')}
						<p class="mt-3 text-xs text-muted-foreground">{t('infra.containers.serviceNote')}</p>
					{/if}
				{/if}
			</Tabs.Content>

			<Tabs.Content value="images" class="mt-5">
				{#if images === null}
					<Skeleton class="h-40 rounded-xl" />
				{:else if !images.length}
					<Empty.Root class="border border-dashed">
						<Empty.Header>
							<Empty.Media variant="icon"><Layers /></Empty.Media>
							<Empty.Title>{t('infra.images.empty')}</Empty.Title>
						</Empty.Header>
					</Empty.Root>
				{:else}
					<div class="overflow-x-auto rounded-xl border bg-card">
						<Table.Root class="text-[13px]">
							<Table.Header>
								<Table.Row>
									<Table.Head class="px-4">{t('Image')}</Table.Head>
									<Table.Head>{t('Size')}</Table.Head>
									<Table.Head class="pr-4">{t('Downloaded')}</Table.Head>
								</Table.Row>
							</Table.Header>
							<Table.Body>
								{#each images as im (im.id)}
									<Table.Row>
										<Table.Cell class="px-4 font-mono text-xs">
											{im.tags.join(', ') || im.id.slice(7, 19)}
										</Table.Cell>
										<Table.Cell class="text-muted-foreground tabular-nums">
											{im.sizeMb.toFixed(1)} MB
										</Table.Cell>
										<Table.Cell class="pr-4 text-muted-foreground">
											{relTime(im.created)}
										</Table.Cell>
									</Table.Row>
								{/each}
							</Table.Body>
						</Table.Root>
					</div>
				{/if}
			</Tabs.Content>
		</Tabs.Root>
	</div>
</div>

<Sheet.Root bind:open={logs.open}>
	<Sheet.Content side="right" class="flex w-full flex-col gap-0 sm:max-w-2xl">
		<Sheet.Header class="border-b">
			<Sheet.Title>{t('Logs')}: {logs.title}</Sheet.Title>
			<Sheet.Description>{t('infra.logs.body')}</Sheet.Description>
		</Sheet.Header>
		<div class="min-h-0 flex-1 overflow-auto bg-muted/30 p-3">
			{#if logs.lines === null}
				<Skeleton class="h-24" />
			{:else if !logs.lines.length}
				<p class="text-sm text-muted-foreground">{t('infra.logs.empty')}</p>
			{:else}
				<ol class="font-mono text-xs leading-relaxed">
					{#each logs.lines as l, i (i)}
						<li class="flex gap-3">
							{#if l.time}<time class="shrink-0 text-muted-foreground tabular-nums">
									{time(l.time)}
								</time>{/if}
							<span
								class="min-w-0 break-words whitespace-pre-wrap data-[s=stderr]:text-amber-700 dark:data-[s=stderr]:text-amber-300"
								data-s={l.stream}
							>
								{l.text}
							</span>
						</li>
					{/each}
				</ol>
			{/if}
		</div>
	</Sheet.Content>
</Sheet.Root>
