<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	let { status, label = false }: { status: string; label?: boolean } = $props();
	const color = $derived(
		(
			{
				success: 'var(--success)',
				error: 'var(--destructive)',
				running: 'var(--agent)',
				queued: 'var(--muted-foreground)',
				canceled: 'var(--muted-foreground)',
				waiting: 'var(--warning)'
			} as Record<string, string>
		)[status] ?? 'var(--muted-foreground)'
	);
</script>

<Tip text={t('status.' + status)}>
	{#snippet trigger(tip)}<span class="inline-flex items-center gap-1.5" {...tip}>
			<span
				class="size-2 rounded-full {status === 'running' ? 'agent-breathe' : ''}"
				style="background:{color}"
			></span>
			{#if label}<span>{t('status.' + status)}</span>{/if}
		</span>{/snippet}
</Tip>
