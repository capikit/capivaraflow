<script lang="ts">
	import { Box, Copy, Play, ScrollText, Square, SquareTerminal, Trash2 } from '@lucide/svelte';
	import { copyText } from '#lib/copy.js';
	import { can } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import type { ContainerInfo, ContainerUsage, UsageReport } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as ContextMenu from '#lib/components/ui/context-menu/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import Tip from '#lib/components/Tip.svelte';
	import StateDot from './StateDot.svelte';
	import { act, remove } from './actions.js';
	import { cpu, fill, memory } from './usage.js';

	// Every container of this workspace that runs now: copies, job runs,
	// containers made by workflows and short code runs.
	let {
		containers,
		usage = null,
		reload,
		onlogs,
		onshell
	}: {
		containers: ContainerInfo[] | null;
		usage?: UsageReport | null;
		reload: () => unknown;
		onlogs: (title: string, path: string) => void;
		onshell: (title: string, container: string) => void;
	} = $props();

	const roles: Record<string, string> = { service: 'kind.container', job: 'Job', code: 'Code run' };
	const role = (c: ContainerInfo) => t(roles[c.labels?.['io.capivaraflow.role'] ?? ''] ?? 'Workflow');
	const state = (c: ContainerInfo) =>
		c.state === 'running'
			? { tone: 'ok' as const, label: t('Running') }
			: {
					tone: c.exitCode ? ('bad' as const) : ('off' as const),
					label: t('Exited ({code})', { code: c.exitCode })
				};
	const used = (c: ContainerInfo): ContainerUsage | undefined =>
		usage?.containers.find((u) => u.id === c.id);
	const managed = (c: ContainerInfo) =>
		['service', 'job'].includes(c.labels?.['io.capivaraflow.role'] ?? '');
</script>

{#snippet usageCell(c: ContainerInfo)}
	{@const u = used(c)}
	{#if u}
		{@const f = fill(u.memoryBytes, u.memoryLimitBytes)}
		<Tip text={t('infra.usage.tip')}>
			{#snippet trigger(tip)}
				<span {...tip} class="inline-flex items-center gap-2 tabular-nums">
					<span>{cpu(u.cpuPercent)}</span>
					<span class="text-muted-foreground">·</span>
					<span class:text-destructive={f !== null && f > 0.9}>
						{memory(u.memoryBytes, u.memoryLimitBytes)}
					</span>
				</span>
			{/snippet}
		</Tip>
	{:else}
		<span class="text-muted-foreground">—</span>
	{/if}
{/snippet}

{#snippet actions(c: ContainerInfo)}
	<Tip text={t('Logs')}>
		{#snippet trigger(tip)}
			<Button
				{...tip}
				size="icon-sm"
				variant="ghost"
				aria-label={t('Logs')}
				onclick={() => onlogs(c.name, `/containers/${c.id}/logs`)}
			>
				<ScrollText />
			</Button>
		{/snippet}
	</Tip>
	{#if can('edit') && c.state === 'running'}
		<Tip text={t('Terminal')}>
			{#snippet trigger(tip)}
				<Button
					{...tip}
					size="icon-sm"
					variant="ghost"
					aria-label={t('Terminal')}
					onclick={() => onshell(c.name, c.id)}
				>
					<SquareTerminal />
				</Button>
			{/snippet}
		</Tip>
	{/if}
	{#if can('edit') && !managed(c)}
		{#if c.state === 'running'}
			<Tip text={t('Stop')}>
				{#snippet trigger(tip)}
					<Button
						{...tip}
						size="icon-sm"
						variant="ghost"
						aria-label={t('Stop')}
						onclick={() =>
							act(`/containers/${c.id}/stop`, t('Stopping {name}', { name: c.name }), reload)}
					>
						<Square />
					</Button>
				{/snippet}
			</Tip>
		{:else}
			<Tip text={t('Start')}>
				{#snippet trigger(tip)}
					<Button
						{...tip}
						size="icon-sm"
						variant="ghost"
						aria-label={t('Start')}
						onclick={() =>
							act(`/containers/${c.id}/start`, t('Starting {name}', { name: c.name }), reload)}
					>
						<Play />
					</Button>
				{/snippet}
			</Tip>
		{/if}
		<Tip text={t('Delete')}>
			{#snippet trigger(tip)}
				<Button
					{...tip}
					size="icon-sm"
					variant="ghost"
					aria-label={t('Delete')}
					onclick={() => remove(`/containers/${c.id}`, c.name, reload)}
				>
					<Trash2 />
				</Button>
			{/snippet}
		</Tip>
	{/if}
{/snippet}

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
	<Item.Group class="rounded-xl border bg-card sm:hidden">
		{#each containers as c, i (c.id)}
			{@const st = state(c)}
			{#if i > 0}<Item.Separator />{/if}
			<Item.Root size="sm">
				<Item.Content class="min-w-0">
					<Item.Title class="flex-wrap">
						<span class="truncate">{c.name}</span><StateDot tone={st.tone} label={st.label} />
					</Item.Title>
					<Item.Description class="flex gap-3 text-xs">
						<span>{role(c)}</span><span>{relTime(c.startedAt ?? c.createdAt)}</span>
						{#if usage?.available && c.state === 'running'}{@render usageCell(c)}{/if}
					</Item.Description>
				</Item.Content>
				<Item.Actions class="gap-0">{@render actions(c)}</Item.Actions>
			</Item.Root>
		{/each}
	</Item.Group>
	<div class="hidden overflow-x-auto rounded-xl border bg-card sm:block">
		<Table.Root class="text-[13px]">
			<Table.Header class="list-head">
				<Table.Row>
					<Table.Head class="px-4">{t('Name')}</Table.Head>
					<Table.Head>{t('State')}</Table.Head>
					<Table.Head class="hidden md:table-cell">{t('Image')}</Table.Head>
					<Table.Head>{t('Created by')}</Table.Head>
					{#if usage?.available}
						<Table.Head class="hidden lg:table-cell">{t('CPU · memory')}</Table.Head>
					{/if}
					<Table.Head>{t('Started')}</Table.Head>
					<Table.Head class="pr-4 text-right">
						<span class="sr-only">{t('Actions')}</span>
					</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each containers as c (c.id)}
					{@const st = state(c)}
					<ContextMenu.Root><ContextMenu.Trigger>{#snippet child({ props })}
					<Table.Row {...props}>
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
						<Table.Cell><StateDot tone={st.tone} label={st.label} /></Table.Cell>
						<Table.Cell
							class="hidden max-w-56 truncate font-mono text-xs text-muted-foreground md:table-cell"
						>
							{c.image}
						</Table.Cell>
						<Table.Cell class="text-muted-foreground">
							{#if c.labels?.['io.capivaraflow.workflow'] && !managed(c)}
								<a class="hover:underline" href="/workflow/{c.labels['io.capivaraflow.workflow']}">
									{role(c)}
								</a>
							{:else}
								{role(c)}
							{/if}
						</Table.Cell>
						{#if usage?.available}
							<Table.Cell class="hidden text-xs lg:table-cell">
								{#if c.state === 'running'}{@render usageCell(c)}{/if}
							</Table.Cell>
						{/if}
						<Table.Cell class="text-muted-foreground">
							{relTime(c.startedAt ?? c.createdAt)}
						</Table.Cell>
						<Table.Cell class="pr-4 text-right whitespace-nowrap">{@render actions(c)}</Table.Cell>
					</Table.Row>
					{/snippet}</ContextMenu.Trigger>
					<ContextMenu.Content class="w-52">
						<ContextMenu.Item onSelect={() => onlogs(c.name, `/containers/${c.id}/logs`)}><ScrollText />{t('Logs')}</ContextMenu.Item>
						{#if can('edit') && c.state === 'running'}
							<ContextMenu.Item onSelect={() => onshell(c.name, c.id)}><SquareTerminal />{t('Terminal')}</ContextMenu.Item>
						{/if}
						<ContextMenu.Item onSelect={() => copyText(c.name)}><Copy />{t('Copy name')}</ContextMenu.Item>
						{#if can('edit') && !managed(c)}
							<ContextMenu.Separator />
							{#if c.state === 'running'}
								<ContextMenu.Item onSelect={() => act(`/containers/${c.id}/stop`, t('Stopping {name}', { name: c.name }), reload)}>
									<Square />{t('Stop')}
								</ContextMenu.Item>
							{:else}
								<ContextMenu.Item onSelect={() => act(`/containers/${c.id}/start`, t('Starting {name}', { name: c.name }), reload)}>
									<Play />{t('Start')}
								</ContextMenu.Item>
							{/if}
							<ContextMenu.Item variant="destructive" onSelect={() => remove(`/containers/${c.id}`, c.name, reload)}>
								<Trash2 />{t('Delete')}
							</ContextMenu.Item>
						{/if}
					</ContextMenu.Content>
					</ContextMenu.Root>
				{/each}
			</Table.Body>
		</Table.Root>
	</div>
	{#if containers.some(managed)}
		<p class="mt-3 text-xs text-muted-foreground">{t('infra.containers.serviceNote')}</p>
	{/if}
	{#if usage && !usage.available && containers.some((c) => c.state === 'running')}
		<!-- The server's known notes have translations keyed by their text. -->
		<p class="mt-1 text-xs text-muted-foreground">
			{t('infra.usage.unavailable', { why: t(usage.note ?? '') })}
		</p>
	{/if}
{/if}
