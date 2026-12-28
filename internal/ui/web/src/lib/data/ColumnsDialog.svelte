<script lang="ts">
	import { Pencil, Trash2 } from '@lucide/svelte';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { DataTable } from '#lib/types.js';

	// The columns of a table, to rename and delete them on any screen.
	let {
		open = $bindable(false),
		table,
		onrename,
		ondrop
	}: { open?: boolean; table: DataTable; onrename: (name: string) => void; ondrop: (name: string) => void } = $props();
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="max-h-[90dvh] overflow-y-auto sm:max-w-md">
		<Dialog.Header>
			<Dialog.Title>{t('Columns')}</Dialog.Title>
			<Dialog.Description class="font-mono">{table.name}</Dialog.Description>
		</Dialog.Header>
		{#if table.columns.length}
			<Item.Group class="gap-1">
				{#each table.columns as c (c.name)}
					<Item.Root size="xs" class="flex-nowrap">
						<Item.Content class="min-w-0 flex-row items-center group-data-[size=xs]/item:gap-2">
							<span class="truncate font-mono text-sm">{c.name}</span>
							<Badge variant="outline">{t('coltype.' + c.type)}</Badge>
						</Item.Content>
						<Item.Actions class="gap-1">
							<Button variant="ghost" size="icon-sm" class="max-sm:size-10" aria-label={t('data.renameColumn', { name: c.name })} onclick={() => onrename(c.name)}><Pencil /></Button>
							<Button variant="ghost" size="icon-sm" class="max-sm:size-10" aria-label={t('Delete {name}', { name: c.name })} onclick={() => ondrop(c.name)}><Trash2 /></Button>
						</Item.Actions>
					</Item.Root>
				{/each}
			</Item.Group>
		{:else}
			<p class="text-sm text-muted-foreground">{t('data.noColumns')}</p>
		{/if}
	</Dialog.Content>
</Dialog.Root>
