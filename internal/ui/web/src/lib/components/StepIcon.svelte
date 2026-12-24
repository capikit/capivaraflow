<script lang="ts">
	// A step's mark: the logo its module brings, else the product's logo when
	// we carry one, else its line icon. Logos keep their own colours; a line
	// icon takes the caller's (the step's layer or category).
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
		type: Pick<NodeType, 'icon' | 'logo' | 'logoDark' | 'brand' | 'brandBy' | 'params' | 'type'> | undefined;
		/** The configured step, when a setting picks the logo (the git host). */
		node?: { params?: Record<string, unknown> };
		class?: string;
		style?: string;
		strokeWidth?: number;
	} = $props();

	const brand = $derived(type?.logo ? undefined : brandFor(type as NodeType | undefined, node));
	const box = $derived(brand?.box ?? 24);
	const Icon = $derived(iconFor(type?.icon));
</script>

{#if type?.logo}
	<!-- Always a picture, never markup: what a module brings runs nothing here. -->
	<img src={type.logo} alt="" class="{cls} object-contain {type.logoDark ? 'dark:hidden' : ''}" data-logo />
	{#if type.logoDark}
		<img src={type.logoDark} alt="" class="{cls} hidden object-contain dark:block" data-logo />
	{/if}
{:else if brand}
	<!-- The logos fill their box edge to edge; the wider view box gives them
	     the same margin as the line icons beside them. -->
	<svg
		viewBox="{-box / 12} {-box / 12} {(box * 7) / 6} {(box * 7) / 6}"
		class="logo {cls}"
		style:--logo="#{brand.hex}"
		aria-hidden="true"
		data-brand={brand.title}
	>
		<path d={brand.path} fill-rule={brand.rule} clip-rule={brand.rule} />
	</svg>
{:else}
	<Icon class={cls} {style} {strokeWidth} />
{/if}

<style>
	/* The product's own colour, with its lightness kept where it reads on the
	   theme's background: some logos are black, others almost white. */
	.logo {
		fill: currentColor;
		fill: oklch(from var(--logo) clamp(0.35, l, 0.6) c h);
	}
	:global(.dark) .logo {
		fill: oklch(from var(--logo) clamp(0.68, l, 0.88) c h);
	}
</style>
