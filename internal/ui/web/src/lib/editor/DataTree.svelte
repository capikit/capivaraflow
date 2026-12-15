<script lang="ts">
	import { untrack } from 'svelte';
	import { ChevronRight } from '@lucide/svelte';
	import { cn } from '#lib/utils.js';
	import Self from './DataTree.svelte';

	// One value of the input data as a tree, like the variables view of a
	// debugger: objects and lists fold, leaves show their value coloured by
	// type. Picking a row hands its path to the caller.
	let {
		name,
		value,
		path = [],
		depth = 0,
		disabled = false,
		onpick
	}: {
		name: string;
		value: unknown;
		path?: (string | number)[];
		depth?: number;
		disabled?: boolean;
		onpick: (path: (string | number)[]) => void;
	} = $props();

	const branch = $derived(value !== null && typeof value === 'object');
	const entries = $derived<[string | number, unknown][]>(
		!branch ? [] : Array.isArray(value) ? value.slice(0, 50).map((v, i) => [i, v]) : Object.entries(value as object).slice(0, 100)
	);
	let open = $state(untrack(() => depth < 1));
	const kind = $derived(value === null ? 'null' : Array.isArray(value) ? 'list' : typeof value);
	const text = $derived(
		kind === 'string' ? JSON.stringify(value) : kind === 'list' ? `[${(value as unknown[]).length}]` : kind === 'object' ? `{${Object.keys(value as object).length}}` : String(value)
	);
	const tone: Record<string, string> = { string: 'text-[var(--cat-data)]', number: 'text-agent-foreground', boolean: 'text-agent-foreground', null: 'text-muted-foreground italic' };
</script>

<li role="treeitem" aria-expanded={branch ? open : undefined} aria-selected="false">
	<div class="group flex items-center hover:bg-accent/70" style="padding-left: {depth * 14 + 6}px">
		{#if branch}
			<button class="grid size-5 shrink-0 place-items-center text-muted-foreground" onclick={() => (open = !open)} aria-label={name}>
				<ChevronRight class={cn('size-3.5 transition-transform', open && 'rotate-90')} />
			</button>
		{:else}
			<span class="size-5 shrink-0"></span>
		{/if}
		<button class="flex min-w-0 flex-1 items-baseline gap-1.5 py-[3px] pr-2 text-left" {disabled} onclick={() => onpick(path)}>
			<span class="shrink-0 text-foreground">{name}</span>
			<span class={cn('truncate', tone[kind] ?? 'text-muted-foreground')}>{text}</span>
		</button>
	</div>
	{#if branch && open}
		<ul role="group">
			{#each entries as [k, v] (k)}
				<Self name={String(k)} value={v} path={[...path, k]} depth={depth + 1} {disabled} {onpick} />
			{/each}
		</ul>
	{/if}
</li>
