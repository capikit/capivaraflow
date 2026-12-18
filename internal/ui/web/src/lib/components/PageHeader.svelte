<script lang="ts">
	import type { Component, Snippet } from 'svelte';

	// The top of a main page, the same everywhere: a small breadcrumb with the
	// section's icon, the title with how many things the page lists, a line on
	// what the page is for, then the page's tools (search, filters, create).
	let {
		icon: Icon,
		section,
		title,
		count,
		lead,
		extra,
		tools
	}: {
		icon?: Component<{ class?: string }>;
		/** the breadcrumb; the title when left out */
		section?: string;
		title: string;
		count?: number | null;
		lead?: string;
		/** beside the title (tabs, a badge) */
		extra?: Snippet;
		/** the row under the lead */
		tools?: Snippet;
	} = $props();
</script>

<header>
	<div class="flex items-center gap-2 text-[14px] text-muted-foreground">
		{#if Icon}<Icon class="size-4" />{/if}{section ?? title}
	</div>
	<div class="mt-4 flex flex-wrap items-center gap-x-5 gap-y-3">
		<h1 class="page-title flex items-baseline gap-2.5">
			{title}{#if count != null}<span class="text-[18px] font-normal text-muted-foreground tabular-nums">{count}</span>{/if}
		</h1>
		{@render extra?.()}
	</div>
	{#if lead}<p class="page-lead">{lead}</p>{/if}
	{#if tools}<div class="mt-6 flex flex-wrap items-center gap-2.5">{@render tools()}</div>{/if}
</header>
