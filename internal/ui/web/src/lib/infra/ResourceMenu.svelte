<script lang="ts">
	import { Copy, FolderOpen, MoreHorizontal, Pencil, ScrollText, SquareTerminal, Trash2, Zap } from '@lucide/svelte';
	import { can } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { remove } from './actions.js';
	import { writable } from './access.js';
	import { kindPath, type Kind, type KindAction, type Resource } from './kinds.js';

	// The verbs and actions of one resource, the same in a list's row and
	// on the resource's own page.
	let {
		kind,
		resource: r,
		label = false,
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
		deleted: () => unknown;
		onedit: (r: Resource) => void;
		onaction: (r: Resource, a: KindAction) => void;
		onlogs: (r: Resource) => void;
		onshell: (r: Resource) => void;
		onfiles: (r: Resource) => void;
	} = $props();

	// Connections the web cannot hold (port-forward) stay in capi; files of a
	// volume open their own sheet.
	const actions = $derived(
		(kind.actions ?? []).filter(
			(a) =>
				a.scope !== 'kind' &&
				a.mode !== 'tunnel' &&
				!['files', 'read', 'write', 'remove'].includes(a.name) &&
				(!a.write || can('edit')) &&
				// attach what nobody owns; detach what a workflow owns
				(a.name !== 'attach' || (!r.meta?.managedBy && !r.meta?.owner)) &&
				(a.name !== 'detach' || !!r.meta?.managedBy)
		)
	);

	function run(a: KindAction) {
		if (a.mode === 'stream' && (kind.name === 'pod' || kind.name === 'deployment')) onlogs(r);
		else if (a.mode === 'terminal') onshell(r);
		else onaction(r, a);
	}
</script>

<DropdownMenu.Root>
	<DropdownMenu.Trigger>
		{#snippet child({ props })}
			{#if label}
				<Button {...props} variant="outline" size="sm" aria-label={t('Actions for {name}', { name: r.name })}>
					<MoreHorizontal />{t('Actions')}
				</Button>
			{:else}
				<Button {...props} variant="ghost" size="icon-sm" aria-label={t('Actions for {name}', { name: r.name })}><MoreHorizontal /></Button>
			{/if}
		{/snippet}
	</DropdownMenu.Trigger>
	<DropdownMenu.Content align="end" class="w-52">
		{#if kind.edit && writable(r)}
			<DropdownMenu.Item onclick={() => onedit(r)}><Pencil />{t('Edit')}</DropdownMenu.Item>
		{/if}
		{#if kind.name === 'volume'}
			<DropdownMenu.Item onclick={() => onfiles(r)}><FolderOpen />{t('infra.files.open')}</DropdownMenu.Item>
		{/if}
		{#each actions as a (a.name)}
			<DropdownMenu.Item onclick={() => run(a)}>
				{#if a.mode === 'stream'}<ScrollText />{:else if a.mode === 'terminal'}<SquareTerminal />{:else}<Zap />{/if}
				{t(`infra.action.${a.name}`)}
			</DropdownMenu.Item>
		{/each}
		<DropdownMenu.Item onclick={() => navigator.clipboard.writeText(r.name)}><Copy />{t('Copy name')}</DropdownMenu.Item>
		{#if kind.delete && writable(r)}
			<DropdownMenu.Separator />
			<DropdownMenu.Item variant="destructive" onclick={() => remove(kindPath(kind.name, r.name), r.name, deleted)}>
				<Trash2 />{t('Delete')}
			</DropdownMenu.Item>
		{/if}
	</DropdownMenu.Content>
</DropdownMenu.Root>
