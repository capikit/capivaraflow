<script lang="ts">
	import { ArrowDown } from '@lucide/svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Tooltip from '#lib/components/ui/tooltip/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { StickToBottom } from './stick-to-bottom.svelte.js';

	// The round button over a conversation that takes it back to the newest
	// line; shown only while the person has scrolled up. Place it inside a
	// `relative` box that holds the scrolling list.
	let { chat }: { chat: StickToBottom } = $props();
</script>

{#if !chat.atBottom}
	<div class="pointer-events-none absolute inset-x-0 bottom-3 z-10 flex justify-center">
		<Tooltip.Root>
			<Tooltip.Trigger>
				{#snippet child({ props })}
					<Button
						{...props}
						variant="outline"
						size="icon"
						class="pointer-events-auto size-10 rounded-full bg-background/95 shadow-md backdrop-blur"
						aria-label={t('chat.toBottom')}
						onclick={() => chat.toBottom()}
					>
						<ArrowDown />
					</Button>
				{/snippet}
			</Tooltip.Trigger>
			<Tooltip.Content>{t('chat.toBottom')}</Tooltip.Content>
		</Tooltip.Root>
	</div>
{/if}
