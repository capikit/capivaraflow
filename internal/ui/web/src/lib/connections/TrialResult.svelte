<script lang="ts">
	// What came of trying a connection: it works, or what to look at, with the
	// words of the service under it.
	import { CircleCheck, TriangleAlert } from '@lucide/svelte';
	import type { Trial } from './trial.svelte.js';

	let { trial }: { trial: Trial } = $props();
</script>

<div role="status" class="empty:hidden">
	{#if trial.ok !== null}
		<div class="flex items-start gap-2 text-[13px]">
			{#if trial.ok}<CircleCheck class="mt-0.5 size-4 shrink-0 text-success" />{:else}<TriangleAlert class="mt-0.5 size-4 shrink-0 text-destructive" />{/if}
			<div class="min-w-0 flex-1">
				<p class="text-pretty">{trial.text}</p>
				{#if trial.detail}<p class="mt-0.5 font-mono text-xs break-words text-muted-foreground">{trial.detail}</p>{/if}
			</div>
		</div>
	{/if}
</div>
