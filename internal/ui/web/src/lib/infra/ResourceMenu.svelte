<script lang="ts">
	import { ArrowUpRight, Copy, MoreHorizontal, Pencil, Trash2, Wrench } from '@lucide/svelte';
	import { copyText } from '#lib/copy.js';
	import Tip from '#lib/components/Tip.svelte';
	import { actionIcon, actionKey, fits, grouped, onThePage, quickActions } from './menu.js';
	import { goto } from '$app/navigation';
	import { can } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { deleteNote, remove } from './actions.js';
	import { writable } from './access.js';
	import { kindPath, type Kind, type KindAction, type Resource } from './kinds.js';

	// The verbs and actions of one resource, the same in a list's row and
	// on the resource's own page.
	let {
		kind,
		resource: r,
		label = false,
		quick = false,
		shown = [],
		deleted,
		onedit,
		onaction,
		onlogs,
		onshell,
		onfiles
	}: {
		kind: Kind;
		resource: Resource;
		/** A button with text ("Actions") rather than the row's icon. */
		label?: boolean;
		/** The kind's most used actions as buttons before the menu (a list's row). */
		quick?: boolean;
		/** Actions the page already shows as buttons ('edit' too): left out of the menu. */
		shown?: string[];
		deleted: () => unknown;
		onedit: (r: Resource) => void;
		onaction: (r: Resource, a: KindAction) => void;
		onlogs: (r: Resource) => void;
		onshell: (r: Resource) => void;
		onfiles: (r: Resource) => void;
	} = $props();

	// Connections the web cannot hold (port-forward) stay in capi; a volume's
	// files (read, write, remove) are one item that opens their own sheet.
	const filesItem: KindAction = { name: 'files', help: '', mode: 'call' };
	const actions = $derived([
		...(kind.name === 'volume' ? [filesItem] : []),
		...(kind.actions ?? []).filter(
			(a) =>
				a.scope !== 'kind' &&
				a.mode !== 'tunnel' &&
				!['files', 'read', 'write', 'remove'].includes(a.name) &&
				(!a.write || can('edit')) &&
				fits(kind.name, a, r)
		)
	]);
	const quickOnes = $derived(
		quick ? quickActions(kind.name).flatMap((n) => actions.filter((a) => a.name === n)) : []
	);
	// The menu leaves out what is a button already and what the resource's
	// page has as a tab.
	const groups = $derived(
		grouped(
			actions.filter(
				(a) =>
					!onThePage.has(a.name) &&
					!shown.includes(a.name) &&
					!quickOnes.some((q) => q.name === a.name)
			)
		)
	);
	const canEdit = $derived(kind.edit && writable(r) && !shown.includes('edit'));

	function run(a: KindAction) {
		if (a.name === 'files') onfiles(r);
		else if (a.mode === 'stream') onlogs(r);
		else if (a.mode === 'terminal') onshell(r);
		else onaction(r, a);
	}
</script>

<div class="inline-flex items-center justify-end gap-0.5">
	{#each quickOnes as a (a.name)}
		{@const Icon = actionIcon(a.name)}
		<Tip text={t(actionKey(kind.name, a.name))}>
			{#snippet trigger(tip)}<Button
					{...tip}
					variant="ghost"
					size="icon-sm"
					aria-label={t('infra.action.on', { action: t(actionKey(kind.name, a.name)), name: r.name })}
					onclick={() => run(a)}
				>
					<Icon />
				</Button>{/snippet}
		</Tip>
	{/each}
	<DropdownMenu.Root>
		<DropdownMenu.Trigger>
			{#snippet child({ props })}
				{#if label}
					<Button
						{...props}
						variant="outline"
						size="sm"
						aria-label={t('Actions for {name}', { name: r.name })}
					>
						<MoreHorizontal />{t('Actions')}
					</Button>
				{:else}
					<Tip text={t('infra.menu.more')}>
						{#snippet trigger(tip)}<Button
								{...tip}
								{...props}
								variant="ghost"
								size="icon-sm"
								aria-label={t('Actions for {name}', { name: r.name })}
							>
								<MoreHorizontal />
							</Button>{/snippet}
					</Tip>
				{/if}
			{/snippet}
		</DropdownMenu.Trigger>
		<DropdownMenu.Content align="end" class="w-56">
			{#if quick}
				<DropdownMenu.Item onclick={() => goto(kindPath(kind.name, r.name))}>
					<ArrowUpRight />{t('infra.menu.open')}
				</DropdownMenu.Item>
				<DropdownMenu.Separator />
			{/if}
			{#each groups as g, i (g.group)}
				{#if i > 0}<DropdownMenu.Separator />{/if}
				{#if g.group === 'advanced'}
					<DropdownMenu.Sub>
						<DropdownMenu.SubTrigger><Wrench />{t('infra.menu.advanced')}</DropdownMenu.SubTrigger>
						<DropdownMenu.SubContent class="w-52">
							{#each g.items as a (a.name)}
								{@const Icon = actionIcon(a.name)}
								<DropdownMenu.Item onclick={() => run(a)}>
									<Icon />{t(actionKey(kind.name, a.name))}
								</DropdownMenu.Item>
							{/each}
						</DropdownMenu.SubContent>
					</DropdownMenu.Sub>
				{:else}
					<DropdownMenu.Group>
						<DropdownMenu.GroupHeading>
							{t(`infra.menu.${g.group}`)}
						</DropdownMenu.GroupHeading>
						{#if g.group === 'change' && canEdit}
							<DropdownMenu.Item onclick={() => onedit(r)}><Pencil />{t('Edit')}</DropdownMenu.Item>
						{/if}
						{#each g.items as a (a.name)}
							{@const Icon = actionIcon(a.name)}
							<DropdownMenu.Item onclick={() => run(a)}>
								<Icon />{t(actionKey(kind.name, a.name))}
							</DropdownMenu.Item>
						{/each}
					</DropdownMenu.Group>
				{/if}
			{/each}
			{#if canEdit && !groups.some((g) => g.group === 'change')}
				{#if groups.length}<DropdownMenu.Separator />{/if}
				<DropdownMenu.Group>
					<DropdownMenu.GroupHeading>
						{t('infra.menu.change')}
					</DropdownMenu.GroupHeading>
					<DropdownMenu.Item onclick={() => onedit(r)}><Pencil />{t('Edit')}</DropdownMenu.Item>
				</DropdownMenu.Group>
			{/if}
			<DropdownMenu.Separator />
			<DropdownMenu.Item onclick={() => copyText(r.name)}>
				<Copy />{t('Copy name')}
			</DropdownMenu.Item>
			{#if kind.delete && writable(r)}
				<DropdownMenu.Item
					variant="destructive"
					onclick={() => remove(kindPath(kind.name, r.name), r.name, deleted, () => deleteNote(kind.name, r.name))}
				>
					<Trash2 />{t('Delete')}
				</DropdownMenu.Item>
			{/if}
		</DropdownMenu.Content>
	</DropdownMenu.Root>
</div>
