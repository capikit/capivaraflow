<script lang="ts">
	// The logo of an AI provider or coding tool (Claude, Codex, Antigravity…)
	// by its kind; a kind without a logo (an OpenAI-compatible server, or an
	// agent whose provider is gone) shows a generic AI icon.
	import { Bot } from '@lucide/svelte';
	import { cn } from '#lib/utils.js';
	import { aiBrands } from '#lib/ai-brands.js';

	let { kind = '', class: className = '' }: { kind?: string; class?: string } = $props();
	const brand = $derived(aiBrands[kind]);
</script>

{#if brand}
	<svg
		viewBox="0 0 24 24"
		fill="currentColor"
		role="img"
		aria-label={brand.title}
		class={cn('size-4 shrink-0', className)}
	>
		{#each brand.paths as p, i (i)}
			<path d={p.d} fill={p.fill} fill-rule={p.rule} clip-rule={p.rule} />
		{/each}
	</svg>
{:else}
	<Bot class={cn('size-4 shrink-0', className)} aria-hidden="true" />
{/if}
