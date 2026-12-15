<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import { NodeResizer, NodeToolbar, Position, type NodeProps } from '@xyflow/svelte';
	import { Trash2 } from '@lucide/svelte';
	import { tick } from 'svelte';
	import { cn } from '#lib/utils.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { can } from '#lib/session.svelte.js';
	import { markdown, mdActions } from './markdown.js';
	import { editorUI } from './context';
	import { NOTE_COLORS, type GraphNote } from '#lib/types.js';

	// A note is an annotation drawn behind the steps: Markdown text on a tinted
	// panel. It never runs. Dragging it carries the steps that sit on it, so it
	// also works as a frame for one part of a workflow.
	let { id, data, selected }: NodeProps = $props();
	const ui = editorUI();
	const ed = ui.ed;
	const editable = can('edit');
	const note = $derived((data as { note: GraphNote }).note);
	const noteId = $derived(id.slice('note:'.length));

	let editing = $state(false);
	let draft = $state('');
	let area = $state<HTMLTextAreaElement>();

	$effect(() => {
		if (ed.editingNote === noteId && editable) {
			ed.editingNote = null;
			start();
		}
	});

	async function start() {
		if (!editable) return;
		draft = note.text;
		editing = true;
		await tick();
		area?.focus();
		area?.setSelectionRange(draft.length, draft.length);
	}

	function finish() {
		if (!editing) return;
		editing = false;
		if (draft !== note.text) ed.updateNote(noteId, { text: draft });
	}
</script>

{#if editable}
	<NodeResizer
		minWidth={160}
		minHeight={80}
		isVisible={selected}
		lineClass="note-resize-line"
		handleClass="note-resize-handle"
		onResizeEnd={(_, p) =>
			ed.updateNote(noteId, {
				position: { x: Math.round(p.x), y: Math.round(p.y) },
				width: Math.round(p.width),
				height: Math.round(p.height)
			})}
	/>
	<NodeToolbar
		isVisible={selected && !editing}
		position={Position.Top}
		align="start"
		offset={8}
		class="!z-[1000]"
	>
		<div class="flex items-center gap-1 rounded-full bg-card p-1 shadow-sm ring-1 ring-border">
			{#each NOTE_COLORS as c}
				<Tip text={t(`note.color.${c}`)}>
					{#snippet trigger(tip)}<button
							class={cn(
								'note-swatch size-5 rounded-full ring-1 ring-black/10 transition-transform hover:scale-110',
								(note.color || 'yellow') === c && 'ring-2 ring-foreground'
							)}
							data-color={c}
							{...tip}
							aria-label={t(`note.color.${c}`)}
							onclick={() => ed.updateNote(noteId, { color: c })}
						></button>{/snippet}
				</Tip>
			{/each}
			<span class="mx-0.5 h-4 w-px bg-border"></span>
			<Tip text={t('Delete note')}>
				{#snippet trigger(tip)}<button
						class="grid size-6 place-items-center rounded-full text-muted-foreground hover:text-destructive"
						{...tip}
						aria-label={t('Delete note')}
						onclick={() => ed.removeNotes([noteId])}
					>
						<Trash2 class="size-3.5" />
					</button>{/snippet}
			</Tip>
		</div>
	</NodeToolbar>
{/if}

<div
	class={cn('note size-full overflow-hidden rounded-xl border', selected && 'note-selected')}
	data-color={note.color || 'yellow'}
	role="note"
	ondblclick={(e) => {
		e.stopPropagation();
		start();
	}}
>
	{#if editing}
		<textarea
			bind:this={area}
			bind:value={draft}
			class="nodrag nowheel nopan size-full resize-none bg-transparent p-4 font-mono text-[13px] leading-relaxed outline-none"
			placeholder={t('note.placeholder')}
			onblur={finish}
			onkeydown={(e) => {
				e.stopPropagation();
				if (e.key === 'Escape' || (e.key === 'Enter' && (e.metaKey || e.ctrlKey))) finish();
			}}></textarea>
	{:else if note.text.trim()}
		<div class="prose-agent note-text p-4" use:mdActions>{@html markdown(note.text)}</div>
	{:else}
		<p class="p-4 text-sm text-muted-foreground italic">{editable ? t('note.empty') : ''}</p>
	{/if}
</div>

<style>
	.note-swatch {
		--tint: oklch(0.86 0.15 92);
		background: var(--tint);
	}
	.note {
		--tint: oklch(0.86 0.15 92);
		background: color-mix(in oklab, var(--tint) 22%, var(--card));
		border-color: color-mix(in oklab, var(--tint) 55%, transparent);
	}
	:global(.dark) .note {
		background: color-mix(in oklab, var(--tint) 12%, var(--card));
		border-color: color-mix(in oklab, var(--tint) 35%, transparent);
	}
	.note-selected {
		border-color: var(--tint);
	}
	[data-color='blue'] {
		--tint: oklch(0.7 0.14 245);
	}
	[data-color='green'] {
		--tint: oklch(0.74 0.15 150);
	}
	[data-color='pink'] {
		--tint: oklch(0.74 0.15 355);
	}
	[data-color='purple'] {
		--tint: oklch(0.66 0.17 300);
	}
	[data-color='gray'] {
		--tint: oklch(0.7 0.01 260);
	}
	.note-text :global(h1),
	.note-text :global(h2) {
		font-size: 1.25rem;
		line-height: 1.3;
		font-weight: 650;
		margin: 0 0 0.35rem;
	}
	.note-text :global(h3) {
		font-size: 1.05rem;
		font-weight: 600;
		margin: 0 0 0.3rem;
	}
	.note-text {
		font-size: 0.875rem;
	}
	:global(.note-resize-line) {
		border-color: transparent !important;
	}
	:global(.note-resize-handle) {
		width: 9px !important;
		height: 9px !important;
		border-radius: 3px !important;
		background: var(--card) !important;
		border: 1.5px solid var(--muted-foreground) !important;
	}
</style>
