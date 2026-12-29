<script lang="ts">
	import { Plus } from '@lucide/svelte';
	import { cn } from '#lib/utils.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { AppBlock, AppDevice, AppPage, AppSection } from '#lib/types.js';
	import { timezone } from '#lib/data/days.js';
	import AppGrid from './AppGrid.svelte';
	import FilterBar from './FilterBar.svelte';
	import { boxed, deviceOf, hiddenOn, sectionStyle, widthClass } from './style.js';
	import './apps.css';

	// One page of an app: its filters, then its sections one under the other,
	// each with its own background and width and a grid of blocks. Visitors and
	// the editor draw the page with this same component.
	let {
		slug,
		page,
		editable = false,
		selected = $bindable(''),
		section = $bindable(''),
		version = 0,
		device = 'auto',
		flush = false,
		onchange,
		onadd
	}: {
		slug: string;
		page: AppPage;
		editable?: boolean;
		/** The selected block. */
		selected?: string;
		/** The selected section. */
		section?: string;
		version?: number;
		/** The screen to draw for; auto follows the width the page has. */
		device?: AppDevice | 'auto';
		/** Something around the page already gives it its width and margins:
		 *  only a section with a background or a border keeps its own. */
		flush?: boolean;
		onchange?: (sections: AppSection[]) => void;
		/** Asked to add a block to a section (the editor's empty sections). */
		onadd?: (sectionId: string) => void;
	} = $props();

	let width = $state(1200);
	const screen = $derived<AppDevice>(device === 'auto' ? deviceOf(width) : device);

	let values = $state<Record<string, string>>({});
	const query = $derived(
		[
			// An empty one says that the visitor chose "All".
			...Object.entries(values).map(([k, v]) => `f.${encodeURIComponent(k)}=${encodeURIComponent(v)}`),
			// "Today" begins at the visitor's midnight, not the server's; so do
			// the days of a chart.
			...(page.filters?.some((f) => f.kind === 'period') || page.sections.some((sec) => sec.blocks.some((b) => b.type === 'chart'))
				? [`tz=${encodeURIComponent(timezone())}`]
				: [])
		].join('&')
	);

	function setBlocks(sec: AppSection, blocks: AppBlock[]) {
		onchange?.(page.sections.map((s) => (s.id === sec.id ? { ...s, blocks } : s)));
	}
	const shown = $derived(page.sections.filter((s) => editable || (!hiddenOn(s.style, screen) && s.blocks.length)));
	const pad = $derived(flush ? '' : screen === 'phone' ? 'px-4' : 'px-6');
	/** The room a section keeps around its blocks. */
	function room(sec: AppSection) {
		const own = sec.style?.padding !== undefined && sec.style?.padding !== null;
		if (flush && boxed(sec.style)) return cn('px-4 sm:px-6', !own && 'py-5');
		return cn(pad, !own && (flush ? 'pb-5' : 'py-5'));
	}
</script>

<div bind:clientWidth={width}>
	{#if page.filters?.length}
		<div class={cn('mx-auto max-w-6xl pt-5', pad)}>
			<FilterBar {slug} filters={page.filters} bind:values />
		</div>
	{/if}
	{#each shown as sec (sec.id)}
		<!-- svelte-ignore a11y_no_static_element_interactions, a11y_click_events_have_key_events -->
		<section
			class={cn(
				'group/section relative',
				editable && 'outline-1 -outline-offset-1 outline-transparent hover:outline-border',
				editable && section === sec.id && !selected && 'outline-2 -outline-offset-2 outline-ring hover:outline-ring',
				editable && hiddenOn(sec.style, screen) && 'opacity-40'
			)}
			style={sectionStyle(sec.style)}
			data-section={sec.id}
			onclick={editable
				? (e) => {
						// A click on the band itself (not on a block) selects the section.
						if (!(e.target as HTMLElement).closest('.app-block')) {
							section = sec.id;
							selected = '';
						}
					}
				: undefined}
		>
			<div class={cn('mx-auto w-full', flush ? 'max-w-none' : widthClass(sec.style), room(sec))}>
				{#if editable && !sec.blocks.length}
					<button
						class="flex h-24 w-full items-center justify-center gap-2 rounded-[var(--radius-panel)] border border-dashed text-sm text-muted-foreground hover:bg-ring/8 hover:text-foreground"
						onclick={(e) => {
							e.stopPropagation();
							section = sec.id;
							selected = '';
							onadd?.(sec.id);
						}}
					>
						<Plus class="size-4" />{t('Add a block to this section')}
					</button>
				{:else}
					<AppGrid
						{slug}
						blocks={sec.blocks}
						{editable}
						bind:selected={
							() => selected,
							(v) => {
								selected = v;
								if (v) section = sec.id;
							}
						}
						{version}
						{query}
						device={screen}
						onchange={(b) => setBlocks(sec, b)}
					/>
				{/if}
			</div>
			{#if editable}
				<span
					class={cn(
						'pointer-events-none absolute top-0 left-0 rounded-br-md bg-ring px-1.5 py-0.5 text-[11px] font-medium text-white opacity-0 group-hover/section:opacity-80',
						section === sec.id && 'opacity-100'
					)}
				>
					{sec.name || t('Section')}
				</span>
			{/if}
		</section>
	{/each}
</div>
