<script lang="ts">
	import { Layers } from '@lucide/svelte';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import type { ImageBuild, ImageInfo, ParamOption } from '#lib/types.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import ImageBuildsPanel from './ImageBuildsPanel.svelte';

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
</script>

{#if builds}<ImageBuildsPanel {builds} {volumes} {reload} />{/if}
<h2 class="mb-3 text-sm font-semibold">{t('On this server')}</h2>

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
						<Table.Cell class="pr-4 text-muted-foreground">{relTime(im.created)}</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
	</div>
{/if}
