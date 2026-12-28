<script lang="ts">
	import { untrack } from 'svelte';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { AppBlock } from '#lib/types.js';

	// Stands where a block that could not be drawn would be, so the rest of
	// the page stays. It tries again by itself when the block's settings change.
	let { block, retry }: { block: AppBlock; retry: () => void } = $props();
	const settings = $derived(JSON.stringify(block.props));
	const failed = untrack(() => settings);
	$effect(() => {
		if (settings !== failed) retry();
	});
</script>

<Empty.Root class="h-full border border-dashed p-4">
	<Empty.Header><Empty.Description>{t('block.failed')}</Empty.Description></Empty.Header>
	<Empty.Content><Button variant="outline" size="sm" onclick={retry}>{t('Try again')}</Button></Empty.Content>
</Empty.Root>
