<script lang="ts">
	import { Plus, Zap } from '@lucide/svelte';
	import { can } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { Toggle } from '#lib/components/ui/toggle/index.js';
	import Tip from '#lib/components/Tip.svelte';
	import StateDot from './StateDot.svelte';
	import { statusLine } from './said.js';
	import ResourceMenu from './ResourceMenu.svelte';
	import { scope, scopeLabel } from '#lib/workspace/scope.svelte.js';
	import { resourceHref, stateLabel, tone, type Kind, type KindAction, type Resource } from './kinds.js';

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

	// Templates are offered in the form of a new container.
	const kindActions = $derived((kind.actions ?? []).filter((a) => a.scope === 'kind' && a.name !== 'templates'));
	const allowed = (a: KindAction) => !a.write || can('edit');
	const label = (name: string) => t(`infra.action.${name}`);
	const reason = (r: Resource) => statusLine(r.status);
	// What workflows let go: a badge, and a filter when there is any.
	let orphansOnly = $state(false);
	const orphans = $derived((items ?? []).filter((r) => r.meta?.releasedFrom).length);
	const shown = $derived(items && orphansOnly && orphans ? items.filter((r) => r.meta?.releasedFrom) : items);
</script>

{#snippet menu(r: Resource)}
	<ResourceMenu {kind} resource={r} quick deleted={reload} {onedit} onaction={(x, a) => onaction(x, a)} {onlogs} {onshell} {onfiles} />
{/snippet}

{#snippet badges(r: Resource)}
	{#if r.meta?.owner}<Badge variant="outline" class="font-normal">{r.meta.owner}</Badge>{/if}
	{#if r.meta?.managedBy}
		<Badge variant="outline" class="font-normal">
			{t('infra.managedBy', { name: r.meta.managedBy.workflowName ?? r.meta.managedBy.workflow })}
		</Badge>
	{/if}
	{#if r.meta?.releasedFrom}
		<Tip text={t('infra.orphan.help', { name: r.meta.releasedFrom })}>
			{#snippet trigger(tip)}<Badge {...tip} variant="secondary" class="font-normal" data-testid="orphan-badge">{t('infra.orphan.badge')}</Badge>{/snippet}
		</Tip>
	{/if}
{/snippet}

<div class="mb-4 flex flex-wrap items-center justify-between gap-3">
	<p class="max-w-prose text-sm text-muted-foreground">{t(`kind.${kind.name}.help`)}</p>
	<div class="flex flex-wrap gap-2">
		{#if orphans}
			<Toggle size="sm" variant="outline" bind:pressed={orphansOnly}>{t('infra.orphan.filter')} ({orphans})</Toggle>
		{/if}
		{#each kindActions.filter(allowed) as a (a.name)}
			<Button variant="outline" size="sm" onclick={() => onaction(null, a)}><Zap />{label(a.name)}</Button>
		{/each}
		{#if kind.create && can('edit')}
			<Button size="sm" onclick={oncreate}><Plus />{t(`kind.${kind.name}.new`)}</Button>
		{/if}
	</div>
</div>

{#if items === null}
	<Skeleton class="h-40 rounded-xl" />
{:else if !items.length}
	<Empty.Root class="border border-dashed">
		<Empty.Header>
			<Empty.Title>{scope.project ? t('scope.empty.title', { project: scopeLabel() }) : t(`kind.${kind.name}.none`)}</Empty.Title>
			<Empty.Description>{t(scope.project ? 'scope.empty.body' : 'infra.kind.empty.body')}</Empty.Description>
		</Empty.Header>
	</Empty.Root>
{:else}
	<Item.Group class="rounded-xl border bg-card sm:hidden">
		{#each shown ?? [] as r, i (r.name)}
			{#if i > 0}<Item.Separator />{/if}
			<Item.Root size="sm">
				<Item.Content class="min-w-0">
					<Item.Title class="flex-wrap">
						<a class="touch-area relative wrap-anywhere hover:underline" href={resourceHref(kind.name, r.name)}>{r.name}</a>
						<StateDot tone={tone(r.status)} label={t(stateLabel(r))} />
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
				{#each shown ?? [] as r (r.name)}
					<Table.Row>
						<Table.Cell class="px-4 font-medium">
							<a class="touch-area relative block w-fit max-w-72 wrap-anywhere hover:underline" href={resourceHref(kind.name, r.name)}>{r.name}</a>
							<span class="flex flex-wrap gap-1">{@render badges(r)}</span>
						</Table.Cell>
						<Table.Cell>
							<StateDot tone={tone(r.status)} label={t(stateLabel(r))} />
						</Table.Cell>
						<!-- The reason wraps (two lines at most) and takes the room left, so a long
						message never makes the table wider than the page. -->
						<Table.Cell class="w-full min-w-40 whitespace-normal text-muted-foreground">
							<span class="line-clamp-2 [overflow-wrap:anywhere]">{reason(r)}</span>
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
