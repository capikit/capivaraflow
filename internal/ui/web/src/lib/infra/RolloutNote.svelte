<script lang="ts">
	import { Undo2, TriangleAlert } from '@lucide/svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { RolloutStatus } from '#lib/types.js';
	import { rolloutNote } from './revisions.js';

	// A failed update, or one capivaraflow undid, on an application's card.
	let { rollout }: { rollout?: RolloutStatus } = $props();
	const note = $derived(rolloutNote(rollout));
</script>

{#if note}
	<div
		class="mt-3 flex gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-900 dark:text-amber-200"
	>
		{#if rollout?.state === 'rolled-back'}
			<Undo2 class="mt-0.5 size-3.5 shrink-0" />
		{:else}
			<TriangleAlert class="mt-0.5 size-3.5 shrink-0" />
		{/if}
		<div class="min-w-0">
			<p class="font-medium">{t(note.key, { n: note.n ?? '' })}</p>
			{#if note.reason}<p class="mt-0.5 font-mono break-words opacity-80">{note.reason}</p>{/if}
		</div>
	</div>
{/if}
