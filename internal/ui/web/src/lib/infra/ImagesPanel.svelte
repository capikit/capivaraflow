<script lang="ts">
	import { Copy, Eraser, Layers } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api.js';
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import { session, wsPath } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import type { ImageBuild, ImageInfo, ParamOption, PruneResult } from '#lib/types.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as ContextMenu from '#lib/components/ui/context-menu/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import ImageBuildsPanel from './ImageBuildsPanel.svelte';
	import { fail } from './actions.js';

	// Images on this server, downloaded or built for containers, applications
	// and jobs; the ones this workspace builds come first.
	let {
		images,
		builds,
		volumes,
		reload
	}: {
		images: ImageInfo[] | null;
		builds: ImageBuild[] | null;
		volumes: ParamOption[];
		reload: () => unknown;
	} = $props();

	// Removing images is for instance administrators: every workspace
	// shares them. The server also removes unused ones when the disk fills.
	let pruning = $state(false);
	async function prune() {
		if (
			!(await confirmAction({
				title: t('Remove unused images?'),
				body: t('infra.images.prune.body'),
				action: t('Remove unused images'),
				destructive: true
			}))
		)
			return;
		pruning = true;
		try {
			const res = await api.post<PruneResult>(wsPath('/images/prune'));
			toast.success(
				res.removed.length
					? t('Removed {n} images, {mb} MB freed', {
							n: res.removed.length,
							mb: Math.round(res.freedMb)
						})
					: t('No unused images to remove')
			);
			await reload();
		} catch (e) {
			fail(e);
		} finally {
			pruning = false;
		}
	}
</script>

{#if builds}<ImageBuildsPanel {builds} {volumes} {reload} />{/if}
<div class="mb-3 flex items-center justify-between gap-3">
	<h2 class="text-sm font-semibold">{t('On this server')}</h2>
	{#if session.user?.isAdmin && images?.length}
		<Button size="sm" variant="outline" disabled={pruning} onclick={prune}>
			<Eraser data-icon="inline-start" />{t('Remove unused images')}
		</Button>
	{/if}
</div>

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
			<Table.Header class="list-head">
				<Table.Row>
					<Table.Head class="px-4">{t('Image')}</Table.Head>
					<Table.Head>{t('Size')}</Table.Head>
					<Table.Head class="hidden sm:table-cell">{t('Last used')}</Table.Head>
					<Table.Head class="pr-4">{t('Downloaded')}</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each images as im (im.id)}
					<ContextMenu.Root><ContextMenu.Trigger>{#snippet child({ props })}
					<Table.Row {...props}>
						<Table.Cell class="px-4 font-mono text-xs">
							{im.tags.join(', ') || im.id.slice(7, 19)}
							{#if im.inUse}
								<Badge variant="secondary" class="ml-2 font-sans text-[10px]">{t('In use')}</Badge>
							{/if}
						</Table.Cell>
						<Table.Cell class="text-muted-foreground tabular-nums">
							{im.sizeMb.toFixed(1)} MB
						</Table.Cell>
						<Table.Cell class="hidden text-muted-foreground sm:table-cell">
							{im.lastUsed ? relTime(im.lastUsed) : '—'}
						</Table.Cell>
						<Table.Cell class="pr-4 text-muted-foreground">{relTime(im.created)}</Table.Cell>
					</Table.Row>
					{/snippet}</ContextMenu.Trigger>
					<ContextMenu.Content class="w-52">
						<ContextMenu.Item onSelect={() => navigator.clipboard.writeText(im.tags[0] ?? im.id)}><Copy />{t('Copy name')}</ContextMenu.Item>
					</ContextMenu.Content>
					</ContextMenu.Root>
				{/each}
			</Table.Body>
		</Table.Root>
	</div>
{/if}
