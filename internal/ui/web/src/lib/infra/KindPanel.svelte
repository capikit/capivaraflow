<script lang="ts">
	import {
		Copy,
		FolderOpen,
		MoreHorizontal,
		Pencil,
		Plus,
		ScrollText,
		SquareTerminal,
		Trash2,
		Zap
	} from '@lucide/svelte';
	import { can } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import StateDot from './StateDot.svelte';
	import { remove } from './actions.js';
	import { kindPath, tone, type Kind, type KindAction, type Resource } from './kinds.js';

	// One kind's resources as a list: state and why, and every verb and
	// action the kind has (the server's catalog says which).
	let {
		kind,
		items,
		reload,
		oncreate,
		onedit,
		onaction,
		onlogs,
		onshell,
		onfiles
	}: {
		kind: Kind;
		items: Resource[] | null;
		reload: () => unknown;
		oncreate: () => void;
		onedit: (r: Resource) => void;
		onaction: (r: Resource | null, a: KindAction) => void;
		onlogs: (r: Resource) => void;
		onshell: (r: Resource) => void;
		onfiles: (r: Resource) => void;
	} = $props();

	const stateLabel: Record<string, string> = {
		ready: 'Ready',
		progressing: 'Starting',
		failed: 'Failed',
		stopped: 'Stopped',
		idle: 'Idle',
		unknown: 'Unknown'
	};
	// A deployment's pods and services are made by it: changed through it.
	const owned = (r: Resource) => !!r.meta?.owner;
	const managed = (r: Resource) => !!r.meta?.managedBy;
	const writable = (r: Resource) => can('edit') && !owned(r) && !managed(r);
	// Actions in the menu: connections the web cannot hold (port-forward)
	// stay in capi; files of a volume open their own sheet.
	const rowActions = $derived(
		(kind.actions ?? []).filter((a) => a.scope !== 'kind' && a.mode !== 'tunnel' && !['files', 'read', 'write', 'remove'].includes(a.name))
	);
	const kindActions = $derived((kind.actions ?? []).filter((a) => a.scope === 'kind'));
	const allowed = (a: KindAction) => !a.write || can('edit');

	function run(r: Resource, a: KindAction) {
		if (a.mode === 'stream' && (kind.name === 'pod' || kind.name === 'deployment')) onlogs(r);
		else if (a.mode === 'terminal') onshell(r);
		else onaction(r, a);
	}
	const label = (name: string) => t(`infra.action.${name}`);
	const reason = (r: Resource) => r.status?.message || r.status?.summary || '';
</script>

{#snippet menu(r: Resource)}
	<DropdownMenu.Root>
		<DropdownMenu.Trigger>
			{#snippet child({ props })}
				<Button {...props} variant="ghost" size="icon-sm" aria-label={t('Actions for {name}', { name: r.name })}><MoreHorizontal /></Button>
			{/snippet}
		</DropdownMenu.Trigger>
		<DropdownMenu.Content align="end" class="w-52">
			{#if kind.edit && writable(r)}
				<DropdownMenu.Item onclick={() => onedit(r)}><Pencil />{t('Edit')}</DropdownMenu.Item>
			{/if}
			{#if kind.name === 'volume'}
				<DropdownMenu.Item onclick={() => onfiles(r)}><FolderOpen />{t('infra.files.open')}</DropdownMenu.Item>
			{/if}
			{#each rowActions.filter(allowed) as a (a.name)}
				<DropdownMenu.Item onclick={() => run(r, a)}>
					{#if a.mode === 'stream'}<ScrollText />{:else if a.mode === 'terminal'}<SquareTerminal />{:else}<Zap />{/if}
					{label(a.name)}
				</DropdownMenu.Item>
			{/each}
			<DropdownMenu.Item onclick={() => navigator.clipboard.writeText(r.name)}><Copy />{t('Copy name')}</DropdownMenu.Item>
			{#if kind.delete && writable(r)}
				<DropdownMenu.Separator />
				<DropdownMenu.Item
					variant="destructive"
					onclick={() => remove(kindPath(kind.name, r.name), r.name, reload)}
				>
					<Trash2 />{t('Delete')}
				</DropdownMenu.Item>
			{/if}
		</DropdownMenu.Content>
	</DropdownMenu.Root>
{/snippet}

{#snippet badges(r: Resource)}
	{#if r.meta?.owner}<Badge variant="outline" class="font-normal">{r.meta.owner}</Badge>{/if}
	{#if r.meta?.managedBy}
		<Badge variant="outline" class="font-normal">
			{t('infra.managedBy', { name: r.meta.managedBy.workflowName ?? r.meta.managedBy.workflow })}
		</Badge>
	{/if}
{/snippet}

<div class="mb-4 flex flex-wrap items-center justify-between gap-3">
	<p class="max-w-prose text-sm text-muted-foreground">{t(`kind.${kind.name}.help`)}</p>
	<div class="flex gap-2">
		{#each kindActions.filter(allowed) as a (a.name)}
			<Button variant="outline" size="sm" onclick={() => onaction(null, a)}><Zap />{label(a.name)}</Button>
		{/each}
		{#if kind.create && can('edit')}
			<Button size="sm" onclick={oncreate}><Plus />{t('infra.new', { kind: t(`kind.${kind.name}`) })}</Button>
		{/if}
	</div>
</div>

{#if items === null}
	<Skeleton class="h-40 rounded-xl" />
{:else if !items.length}
	<Empty.Root class="border border-dashed">
		<Empty.Header>
			<Empty.Title>{t('infra.kind.empty', { kind: t(`kind.${kind.name}`) })}</Empty.Title>
			<Empty.Description>{t('infra.kind.empty.body')}</Empty.Description>
		</Empty.Header>
	</Empty.Root>
{:else}
	<Item.Group class="rounded-xl border bg-card sm:hidden">
		{#each items as r, i (r.name)}
			{#if i > 0}<Item.Separator />{/if}
			<Item.Root size="sm">
				<Item.Content class="min-w-0">
					<Item.Title class="flex-wrap">
						<span class="truncate">{r.name}</span>
						<StateDot tone={tone(r.status)} label={t(stateLabel[r.status?.state ?? 'unknown'])} />
					</Item.Title>
					<Item.Description class="text-xs">{reason(r)}</Item.Description>
					<div class="flex flex-wrap gap-1">{@render badges(r)}</div>
				</Item.Content>
				<Item.Actions class="gap-0">{@render menu(r)}</Item.Actions>
			</Item.Root>
		{/each}
	</Item.Group>
	<div class="hidden overflow-x-auto rounded-xl border bg-card sm:block">
		<Table.Root class="text-[13px]">
			<Table.Header class="list-head">
				<Table.Row>
					<Table.Head class="px-4">{t('Name')}</Table.Head>
					<Table.Head>{t('State')}</Table.Head>
					<Table.Head>{t('Details')}</Table.Head>
					<Table.Head class="hidden md:table-cell">{t('Project')}</Table.Head>
					<Table.Head class="hidden lg:table-cell">{t('Changed')}</Table.Head>
					<Table.Head class="pr-4 text-right"><span class="sr-only">{t('Actions')}</span></Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each items as r (r.name)}
					<Table.Row>
						<Table.Cell class="px-4 font-medium">
							<span class="block max-w-72 truncate" title={r.name}>{r.name}</span>
							<span class="flex flex-wrap gap-1">{@render badges(r)}</span>
						</Table.Cell>
						<Table.Cell>
							<StateDot tone={tone(r.status)} label={t(stateLabel[r.status?.state ?? 'unknown'])} />
						</Table.Cell>
						<Table.Cell class="max-w-md text-muted-foreground">
							<span class="line-clamp-2">{reason(r)}</span>
						</Table.Cell>
						<Table.Cell class="hidden text-muted-foreground md:table-cell">{r.project || '—'}</Table.Cell>
						<Table.Cell class="hidden text-muted-foreground lg:table-cell">
							{r.meta?.updatedAt && !r.meta.updatedAt.startsWith('0001') ? relTime(r.meta.updatedAt) : '—'}
						</Table.Cell>
						<Table.Cell class="pr-4 text-right">{@render menu(r)}</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
	</div>
{/if}
