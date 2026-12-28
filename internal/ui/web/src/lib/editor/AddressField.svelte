<script lang="ts">
	// An address to give to somebody or to paste at a service: whole, with a
	// button that copies it and, for a page, one that opens it.
	import { Copy, ExternalLink } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as InputGroup from '#lib/components/ui/input-group/index.js';
	import { t } from '#lib/i18n/index.svelte.js';

	let { id, label, url, help, page = false }: { id: string; label: string; url: string; help: string; page?: boolean } = $props();

	async function copy() {
		await navigator.clipboard.writeText(url);
		toast.success(t('Copied'));
	}
</script>

<Field.Field>
	<Field.Label for={id}>{label}</Field.Label>
	<InputGroup.Root class="max-sm:h-11">
		<InputGroup.Input {id} readonly value={url} class="font-mono text-xs" onfocus={(e: FocusEvent) => (e.currentTarget as HTMLInputElement).select()} />
		<InputGroup.Addon align="inline-end">
			{#if page}
				<InputGroup.Button size="icon-xs" class="max-sm:size-10" onclick={() => window.open(url, '_blank', 'noopener')} aria-label={t('Open')}>
					<ExternalLink />
				</InputGroup.Button>
			{/if}
			<InputGroup.Button size="icon-xs" class="max-sm:size-10" onclick={copy} aria-label={t('Copy')}><Copy /></InputGroup.Button>
		</InputGroup.Addon>
	</InputGroup.Root>
	<Field.Description class="text-xs">{help}</Field.Description>
</Field.Field>
