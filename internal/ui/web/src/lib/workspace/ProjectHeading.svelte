<script lang="ts">
	import { FolderKanban, FolderX } from '@lucide/svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { scope, NONE, type ProjectGroup } from './scope.svelte.js';

	// The heading of one project's items when the panel shows every project,
	// and the note when the chosen project has none of them.
	let { group, first = false }: { group: ProjectGroup<unknown>; first?: boolean } = $props();
</script>

{#if !scope.project}
	<h3 class="flex items-center gap-1.5 text-sm font-medium text-muted-foreground {first ? '' : 'mt-6'} mb-2">
		{#if group.key === NONE}<FolderX class="size-4 shrink-0" />{:else}<FolderKanban class="size-4 shrink-0 text-layer-flow" />{/if}
		<span class="min-w-0 truncate">{group.name}</span>
		<span class="tabular-nums">· {group.items.length}</span>
	</h3>
{:else if !group.items.length}
	<p class="rounded-xl border border-dashed px-4 py-3.5 text-sm text-muted-foreground">
		{t('scope.empty.title', { project: group.name })}
	</p>
{/if}
