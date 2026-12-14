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

	// The trigger's own onclick only closes the tooltip; spread after an
	// element's onclick it would replace the element's handler, so buttons
	// with a tooltip would stop working. Pressing still hides it on pointer down.
	function withoutClick(props: Record<string, unknown>) {
		const { onclick: _, ...rest } = props;
		return rest;
	}
</script>

{#if text}
	<Tooltip.Root>
		<Tooltip.Trigger>
			{#snippet child({ props })}{@render trigger(withoutClick(props))}{/snippet}
		</Tooltip.Trigger>
		<Tooltip.Content {side} class="whitespace-pre-line">{text}</Tooltip.Content>
	</Tooltip.Root>
{:else}
	{@render trigger({})}
{/if}
