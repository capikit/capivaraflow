<script lang="ts">
	import { cn } from '#lib/utils.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { AppBlock } from '#lib/types.js';
	import BlockView from './BlockView.svelte';
	import { IsMobile } from '#lib/hooks/is-mobile.svelte.js';
	import { ROW, GAP, settle, reading } from './layout.js';

	// A page of blocks on a 12-column grid; on phones the blocks stack in
	// reading order. In the editor, blocks are dragged to move them and by
	// their corner to resize them.
	let {
		slug,
		blocks,
		editable = false,
		selected = $bindable(''),
		version = 0,
		onchange
	}: { slug: string; blocks: AppBlock[]; editable?: boolean; selected?: string; version?: number; onchange?: (b: AppBlock[]) => void } = $props();

	const phone = new IsMobile();
	// Stacked on phones, blocks that fill their box keep a height; the rest
	// (text, numbers, forms) take the height of their content.
	const sized = ['chart', 'table', 'list', 'image'];
	let grid = $state<HTMLElement>();
	let drag = $state<{ id: string; mode: 'move' | 'resize'; sx: number; sy: number; orig: AppBlock; now: AppBlock } | null>(null);

	const shown = $derived(drag ? blocks.map((b) => (b.id === drag!.id ? drag!.now : b)) : blocks);
	const rows = $derived(Math.max(8, ...shown.map((b) => b.y + b.h)) + (editable ? 4 : 0));

	function start(e: PointerEvent, b: AppBlock, mode: 'move' | 'resize') {
		if (!editable || e.button !== 0) return;
		e.preventDefault();
		e.stopPropagation();
		selected = b.id;
		(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
		drag = { id: b.id, mode, sx: e.clientX, sy: e.clientY, orig: b, now: b };
	}
	function move(e: PointerEvent) {
		if (!drag || !grid) return;
		const col = (grid.clientWidth - GAP * 11) / 12 + GAP;
		const dx = Math.round((e.clientX - drag.sx) / col);
		const dy = Math.round((e.clientY - drag.sy) / (ROW + GAP));
		const o = drag.orig;
		drag.now =
			drag.mode === 'move'
				? { ...o, x: Math.min(12 - o.w, Math.max(0, o.x + dx)), y: Math.max(0, o.y + dy) }
				: { ...o, w: Math.min(12 - o.x, Math.max(1, o.w + dx)), h: Math.max(1, o.h + dy) };
	}
	function end() {
		if (!drag) return;
		const d = drag;
		drag = null;
		if (d.now.x !== d.orig.x || d.now.y !== d.orig.y || d.now.w !== d.orig.w || d.now.h !== d.orig.h) {
			onchange?.(settle(blocks.map((b) => (b.id === d.id ? d.now : b)), d.id));
		}
	}
	function nudge(e: KeyboardEvent, b: AppBlock) {
		const k: Record<string, [number, number]> = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] };
		const d = k[e.key];
		if (!d) return;
		e.preventDefault();
		const n = e.shiftKey
			? { ...b, w: Math.min(12 - b.x, Math.max(1, b.w + d[0])), h: Math.max(1, b.h + d[1]) }
			: { ...b, x: Math.min(12 - b.w, Math.max(0, b.x + d[0])), y: Math.max(0, b.y + d[1]) };
		onchange?.(settle(blocks.map((x) => (x.id === b.id ? n : x)), b.id));
	}
</script>

{#if phone.current}
<!-- Phones: one column in reading order. -->
<div class="flex flex-col gap-3">
	{#each reading(blocks) as b (b.id)}
		<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
		<div
			class={cn('relative', editable && 'rounded-[var(--radius-panel)] outline-offset-4', editable && selected === b.id && 'outline-2 outline-primary')}
			style={sized.includes(b.type) ? `height: ${Math.min(b.h, 9) * ROW + (Math.min(b.h, 9) - 1) * 12}px` : undefined}
		>
			<BlockView {slug} block={b} {version} />
			{#if editable}
				<button class="absolute inset-0 cursor-pointer" aria-label={t('Select block')} onclick={() => (selected = b.id)}></button>
			{/if}
		</div>
	{/each}
</div>

{:else}
<!-- Larger screens: the grid. -->
<div
	bind:this={grid}
	class={cn('relative grid', editable && 'app-grid-lines')}
	style="grid-template-columns: repeat(12, minmax(0, 1fr)); grid-template-rows: repeat({rows}, {ROW}px); gap: {GAP}px; --row: {ROW}px; --gap: {GAP}px"
	onpointermove={move}
	onpointerup={end}
	onpointercancel={end}
	role="presentation"
>
	{#each shown as b (b.id)}
		<div
			class={cn(
				'group/block relative min-w-0',
				editable && 'rounded-[var(--radius-panel)] outline-offset-4',
				editable && selected === b.id && 'outline-2 outline-primary',
				drag?.id === b.id && 'z-10 opacity-90'
			)}
			style="grid-column: {b.x + 1} / span {b.w}; grid-row: {b.y + 1} / span {b.h}"
		>
			<div class="size-full overflow-hidden">
				<BlockView {slug} block={b} {version} />
			</div>
			{#if editable}
				<div
					class="absolute inset-0 cursor-move rounded-[var(--radius-panel)] hover:bg-primary/5"
					role="button"
					tabindex="0"
					aria-label={t('Block {type}: drag to move, arrows to nudge, Shift+arrows to resize', { type: b.type })}
					onpointerdown={(e) => start(e, b, 'move')}
					onkeydown={(e) => nudge(e, b)}
					onfocus={() => (selected = b.id)}
				></div>
				<div
					class={cn('absolute -right-1.5 -bottom-1.5 size-3.5 cursor-se-resize rounded-sm border-2 border-primary bg-background opacity-0 group-hover/block:opacity-100', selected === b.id && 'opacity-100')}
					role="presentation"
					onpointerdown={(e) => start(e, b, 'resize')}
				></div>
			{/if}
		</div>
	{/each}
</div>
{/if}

<style>
	/* Faint guides between rows and columns while editing. */
	.app-grid-lines {
		--guide: color-mix(in oklch, var(--border) 70%, transparent);
		background-image:
			repeating-linear-gradient(to bottom, transparent 0 calc(var(--row) + var(--gap) / 2 - 0.5px), var(--guide) 0 calc(var(--row) + var(--gap) / 2 + 0.5px), transparent 0 calc(var(--row) + var(--gap)));
	}
</style>
