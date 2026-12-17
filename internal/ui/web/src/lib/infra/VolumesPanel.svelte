<script lang="ts">
	import { HardDrive, Trash2, Copy, FolderOpen } from '@lucide/svelte';
	import { can } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { VolumeView } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as ContextMenu from '#lib/components/ui/context-menu/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import Tip from '#lib/components/Tip.svelte';
	import { remove } from './actions.js';
	import VolumeFilesSheet from './VolumeFilesSheet.svelte';

	// Volumes: named folders that keep files across containers and updates.
	let { volumes, reload }: { volumes: VolumeView[] | null; reload: () => unknown } = $props();

	let filesOf = $state('');
	let filesOpen = $state(false);
	function browse(name: string) {
		filesOf = name;
		filesOpen = true;
	}

	function size(mb: number) {
		if (mb < 0) return '—';
		if (mb < 1) return `${Math.round(mb * 1024)} KB`;
		if (mb < 1024) return `${mb.toFixed(1)} MB`;
		return `${(mb / 1024).toFixed(2)} GB`;
	}
	function user(u: string) {
		const [kind, name] = u.split(':');
		return `${t(kind === 'job' ? 'Job' : 'Application')} ${name}`;
	}
</script>

{#if volumes === null}
	<Skeleton class="h-40 rounded-xl" />
{:else if !volumes.length}
	<Empty.Root class="border border-dashed">
		<Empty.Header>
			<Empty.Media variant="icon"><HardDrive /></Empty.Media>
			<Empty.Title>{t('infra.volumes.empty.title')}</Empty.Title>
			<Empty.Description>{t('infra.volumes.empty.body')}</Empty.Description>
		</Empty.Header>
	</Empty.Root>
{:else}
	<Item.Group class="rounded-xl border bg-card">
		{#each volumes as v, i (v.name)}
			{#if i > 0}<Item.Separator />{/if}
			<ContextMenu.Root><ContextMenu.Trigger>{#snippet child({ props })}
			<Item.Root {...props}>
				<Item.Media variant="icon"><HardDrive /></Item.Media>
				<Item.Content class="min-w-0">
					<Item.Title>
						{v.name}
						<span class="text-xs font-normal text-muted-foreground tabular-nums">
							{size(v.sizeMb)}
						</span>
					</Item.Title>
					<Item.Description class="flex flex-wrap gap-1">
						{#each v.usedBy as u}<Badge variant="secondary" class="text-[11px]">
								{user(u)}
							</Badge>{:else}<span class="text-xs">{t('Not used')}</span>{/each}
					</Item.Description>
				</Item.Content>
				<Item.Actions>
					<Tip text={t('infra.files.open')}>
						{#snippet trigger(tip)}
							<Button {...tip} variant="ghost" size="icon-sm" aria-label={t('infra.files.open')} onclick={() => browse(v.name)}>
								<FolderOpen />
							</Button>
						{/snippet}
					</Tip>
					{#if can('edit')}
						<Tip text={v.usedBy.length ? t('infra.volume.inUse') : t('Delete')}>
							{#snippet trigger(tip)}
								<span {...tip}>
									<Button
										variant="ghost"
										size="icon-sm"
										aria-label={t('Delete')}
										disabled={v.usedBy.length > 0}
										onclick={() =>
											remove(
												`/volumes/${encodeURIComponent(v.name)}`,
												v.name,
												reload,
												t('infra.volume.delete.body')
											)}
									>
										<Trash2 />
									</Button>
								</span>
							{/snippet}
						</Tip>
					{/if}
				</Item.Actions>
			</Item.Root>
			{/snippet}</ContextMenu.Trigger>
			<ContextMenu.Content class="w-52">
				<ContextMenu.Item onSelect={() => browse(v.name)}><FolderOpen />{t('infra.files.open')}</ContextMenu.Item>
				<ContextMenu.Item onSelect={() => navigator.clipboard.writeText(v.name)}><Copy />{t('Copy name')}</ContextMenu.Item>
				{#if can('edit')}
					<ContextMenu.Separator />
					<ContextMenu.Item
						variant="destructive"
						disabled={v.usedBy.length > 0}
						onSelect={() => remove(`/volumes/${encodeURIComponent(v.name)}`, v.name, reload, t('infra.volume.delete.body'))}
					>
						<Trash2 />{t('Delete')}
					</ContextMenu.Item>
				{/if}
			</ContextMenu.Content>
			</ContextMenu.Root>
		{/each}
	</Item.Group>
{/if}

<VolumeFilesSheet bind:open={filesOpen} volume={filesOf} changed={reload} />
