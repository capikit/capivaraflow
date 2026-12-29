<script lang="ts">
	import * as CodeBlock from '#lib/components/ui/code-block/index.js';
	import { t } from '#lib/i18n/index.svelte.js';

	// A command to type in a terminal: whole on any screen, with a button that
	// copies it.
	let { command }: { command: string } = $props();
</script>

<CodeBlock.Root size="sm" class="flex-row items-center bg-background text-foreground">
	<CodeBlock.Content code={command} wrap class="flex-1" />
	<CodeBlock.CopyButton value={command} size="icon-sm" class="me-2 shrink-0 pointer-coarse:size-10" aria-label={t('Copy')} />
</CodeBlock.Root>
