<script lang="ts">
	import { ChevronDown } from '@lucide/svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import * as Collapsible from '#lib/components/ui/collapsible/index.js';
	import EventList from './EventList.svelte';

	// A folding "Events" section for an object's detail; the list loads
	// (and refreshes) only while it is open.
	let { path, open = $bindable(false) }: { path: string; open?: boolean } = $props();
</script>

<Collapsible.Root bind:open class="mt-3 rounded-lg border">
	<Collapsible.Trigger
		class="group flex w-full items-center justify-between gap-2 rounded-lg px-3 py-2 text-left text-xs font-medium outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
	>
		{t('Events')}
		<ChevronDown
			class="size-4 text-muted-foreground transition-transform group-data-[state=open]:rotate-180"
		/>
	</Collapsible.Trigger>
	<Collapsible.Content class="border-t p-2">
		{#if open}<EventList {path} />{/if}
	</Collapsible.Content>
</Collapsible.Root>
