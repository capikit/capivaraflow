<script lang="ts">
	// A step's mark: the product's logo when its type has one we carry,
	// otherwise its Lucide icon. Both are drawn in the current text colour,
	// so the caller's colour (the step's layer or category) applies to either
	// and reads in light and dark mode alike.
	import { brandFor } from '#lib/brands.js';
	import { iconFor } from '#lib/node-meta.js';
	import type { NodeType } from '#lib/types.js';

	let {
		type,
		node,
		class: cls = '',
		style = '',
		strokeWidth = 2
	}: {
		type: NodeType | undefined;
		/** The configured step, when a setting picks the logo (the git host). */
		node?: { params?: Record<string, unknown> };
		class?: string;
		style?: string;
		strokeWidth?: number;
	} = $props();

	const logo = $derived(brandFor(type, node));
	const Icon = $derived(iconFor(type?.icon));
</script>

{#if logo}
	<!-- The logos fill their 24px box edge to edge; the wider view box gives
	     them the same margin as the line icons beside them. -->
	<svg
		viewBox="-2 -2 28 28"
		class={cls}
		{style}
		fill="currentColor"
		aria-hidden="true"
		data-brand={logo.title}
	>
		<path d={logo.path} fill-rule={logo.rule} clip-rule={logo.rule} />
	</svg>
{:else}
	<Icon class={cls} {style} {strokeWidth} />
{/if}
