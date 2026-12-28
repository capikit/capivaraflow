<script lang="ts">
	import { cn } from '#lib/utils.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { AppBlock } from '#lib/types.js';
	import BlockFailed from './BlockFailed.svelte';
	import BlockView from './BlockView.svelte';
	import { blockStyle, boxed, hiddenOn } from './style.js';
	import type { AppDevice } from '#lib/types.js';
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
		query = '',
		device = 'desktop',
		onchange
	}: {
		slug: string;
		blocks: AppBlock[];
		editable?: boolean;
		selected?: string;
		version?: number;
		/** The page's filter values, sent with each data request. */
		query?: string;
		/** The kind of screen the page is drawn for: phones stack the blocks. */
		device?: AppDevice;
		onchange?: (b: AppBlock[]) => void;
	} = $props();

	// Visitors do not get the blocks hidden on their screen; the editor shows
	// them faded, so they can still be selected.
	const visible = (b: AppBlock) => editable || !hiddenOn(b.style, device);
	// Blocks that normally have no card around them.
	const bare = ['heading', 'text', 'pages', 'button', 'image', 'video', 'divider', 'spacer'];
	const attrs = (b: AppBlock) => ({
		'data-plain': b.style?.frame === 'plain' || (boxed(b.style) && b.style?.frame !== 'card') ? '' : undefined,
		'data-card': b.style?.frame === 'card' && bare.includes(b.type) && !boxed(b.style) ? '' : undefined,
		'data-size': b.style?.size || undefined,
		'data-align': b.style?.align || undefined,
		'data-valign': b.style?.valign || undefined,
		'data-weight': b.style?.weight || undefined
	});
	// Stacked on phones, blocks that fill their box keep a height; the rest
	// (text, numbers, forms) take the height of their content.
	const sized = ['chart', 'table', 'list', 'image'];
	// Blocks of words take the room their content needs: the rows under them
	// stretch, so a long text is never cut or scrolled inside its box. The
	// others keep the box that was drawn (a chart or a table fills it).
	const grows = (b: AppBlock) => ['text', 'heading', 'pages'].includes(b.type) || (b.type === 'card' && !b.props?.image);
	let grid = $state<HTMLElement>();
	let drag = $state<{ id: string; mode: 'move' | 'resize'; sx: number; sy: number; orig: AppBlock; now: AppBlock } | null>(null);

	const shown = $derived((drag ? blocks.map((b) => (b.id === drag!.id ? drag!.now : b)) : blocks).filter(visible));
	const rows = $derived(Math.max(editable ? 3 : 1, ...shown.map((b) => b.y + b.h)) + (editable && drag ? 3 : 0));

	function start(e: PointerEvent, b: AppBlock, mode: 'move' | 'resize') {
		if (!editable || e.button !== 0) return;
		// A finger on a block scrolls the page; it drags the one it chose before.
		if (e.pointerType !== 'mouse' && selected !== b.id) return;
		e.preventDefault();
		e.stopPropagation();
		selected = b.id;
		// The arrows move what was just taken hold of.
		(e.currentTarget as HTMLElement).closest('.app-block')?.querySelector<HTMLElement>('[role="button"][tabindex]')?.focus({ preventScroll: true });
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

{#snippet view(b: AppBlock)}
	<!-- One block that cannot be drawn does not take the page with it. -->
	<svelte:boundary onerror={(e) => console.error(e)}>
		<BlockView {slug} block={b} {version} {query} />
		{#snippet failed(_, retry)}<BlockFailed block={b} {retry} />{/snippet}
	</svelte:boundary>
{/snippet}

{#if device === 'phone'}
<!-- Phones: one column in reading order. -->
<div class="flex flex-col gap-3">
	{#each reading(blocks.filter(visible)) as b (b.id)}
		<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
		<div
			class={cn('app-block relative', editable && 'outline-offset-2', editable && selected === b.id && 'outline-2 outline-ring', editable && hiddenOn(b.style, device) && 'opacity-35')}
			style="{sized.includes(b.type) || b.type === 'gauge' ? `height: ${Math.min(b.h, 9) * ROW + (Math.min(b.h, 9) - 1) * 12}px;` : b.type === 'spacer' ? `height: ${b.h * 20}px;` : ''} {blockStyle(b.style)}"
			{...attrs(b)}
			data-block={b.id}
		>
			{@render view(b)}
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
	style="grid-template-columns: repeat(12, minmax(0, 1fr)); grid-template-rows: repeat({rows}, minmax({ROW}px, auto)); gap: {GAP}px; --row: {ROW}px; --gap: {GAP}px"
	onpointermove={move}
	onpointerup={end}
	onpointercancel={() => (drag = null)}
	role="presentation"
>
	{#each shown as b (b.id)}
		<div
			class={cn(
				'app-block group/block relative min-w-0',
				editable && 'outline-offset-2',
				editable && selected === b.id && 'outline-2 outline-ring',
				editable && hiddenOn(b.style, device) && 'opacity-35',
				drag?.id === b.id && 'z-10 opacity-90'
			)}
			style="grid-column: {b.x + 1} / span {b.w}; grid-row: {b.y + 1} / span {b.h}; {blockStyle(b.style)}"
			{...attrs(b)}
			data-block={b.id}
		>
			<!-- What fills its box is cut at its edge, a pixel outside of its frame. -->
			<div class={cn('app-inner', grows(b) ? 'h-full' : 'size-full overflow-hidden p-px [contain:size]')}>
				{@render view(b)}
			</div>
			{#if editable}
				<div
					class={cn('absolute inset-0 cursor-move hover:bg-ring/8', selected === b.id && 'touch-none')}
					role="button"
					tabindex="0"
					aria-label={t('Block {type}: drag to move, arrows to nudge, Shift+arrows to resize', { type: b.type })}
					onpointerdown={(e) => start(e, b, 'move')}
					onclick={() => (selected = b.id)}
					onkeydown={(e) => nudge(e, b)}
					onfocus={() => (selected = b.id)}
				></div>
				<div
					class={cn(
						'absolute -right-1.5 -bottom-1.5 z-10 size-3.5 cursor-se-resize touch-none rounded-sm border-2 border-ring bg-background opacity-0 group-hover/block:opacity-100 pointer-coarse:-right-3 pointer-coarse:-bottom-3 pointer-coarse:size-7',
						selected === b.id ? 'opacity-100' : 'pointer-coarse:pointer-events-none'
					)}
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
