<script lang="ts">
	// The time a message was sent (14:40); the full date and time in a hint.
	import Tip from '#lib/components/Tip.svelte';
	import { i18n } from '#lib/i18n/index.svelte.js';
	import { clock, fullTime } from '#lib/i18n/chatTime.js';

	let { at, class: cls = '' }: { at?: string; class?: string } = $props();
</script>

{#if at}
	<Tip text={fullTime(at, i18n.locale)}>
		{#snippet trigger(tip)}<time
				{...tip}
				datetime={at}
				class="text-[10.5px] whitespace-nowrap tabular-nums {cls}"
			>
				{clock(at, i18n.locale)}
			</time>{/snippet}
	</Tip>
{/if}
