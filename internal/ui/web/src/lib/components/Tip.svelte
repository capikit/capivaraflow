<script lang="ts">
	import type { Snippet } from 'svelte';
	import * as Tooltip from '#lib/components/ui/tooltip/index.js';

	// A shadcn tooltip around one element: spread `tip` on the element that
	// should show it. Without text the element renders alone.
	let {
		text,
		side = 'top',
		trigger
	}: {
		text: string | null | undefined;
		side?: 'top' | 'right' | 'bottom' | 'left';
		trigger: Snippet<[Record<string, unknown>]>;
	} = $props();
</script>

{#if text}
	<Tooltip.Root>
		<Tooltip.Trigger>
			{#snippet child({ props })}{@render trigger(props)}{/snippet}
		</Tooltip.Trigger>
		<Tooltip.Content {side} class="whitespace-pre-line">{text}</Tooltip.Content>
	</Tooltip.Root>
{:else}
	{@render trigger({})}
{/if}
