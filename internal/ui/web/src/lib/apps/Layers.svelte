<script lang="ts">
	import { ChevronUp, ChevronDown, Copy, Trash2, EyeOff, Rows3 } from '@lucide/svelte';
	import { cn } from '#lib/utils.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { AppPage } from '#lib/types.js';
	import { blockKind } from './blocks.js';
	import { reading } from './layout.js';

	// The page as an outline: its sections in order, each with its blocks in
	// reading order. The quick way to find and select something on a long page.
	let {
		page,
		selected = $bindable(''),
		section = $bindable(''),
		onmove,
		onduplicate,
		onremove
	}: {
		page: AppPage;
		selected?: string;
		section?: string;
		onmove: (id: string, by: number) => void;
		onduplicate: (id: string) => void;
		onremove: (id: string) => void;
	} = $props();

	const title = (b: { type: string; props: Record<string, any> }) => {
		const text = b.props.text || b.props.title || b.props.label || b.props.table || '';
		return typeof text === 'string' && text ? text.replace(/[#*_`>]/g, '').slice(0, 40) : '';
	};
	const act = 'grid size-6 place-items-center rounded text-muted-foreground hover:bg-accent hover:text-foreground disabled:opacity-30';
</script>

<ul class="flex flex-col gap-1 text-sm">
	{#each page.sections as sec, i (sec.id)}
		<li>
			<div class={cn('group flex items-center gap-1 rounded-md pr-1', section === sec.id && !selected ? 'bg-ring/15' : 'hover:bg-accent/60')}>
				<button
					class="flex min-w-0 flex-1 items-center gap-2 px-2 py-1.5 text-left font-medium"
					onclick={() => {
						section = sec.id;
						selected = '';
					}}
				>
					<Rows3 class="size-3.5 shrink-0 text-layer-apps" />
					<span class="truncate">{sec.name || `${t('Section')} ${i + 1}`}</span>
					{#if sec.style?.hide?.length}<EyeOff class="size-3 shrink-0 text-muted-foreground" />{/if}
				</button>
				<span class="flex shrink-0 opacity-0 group-focus-within:opacity-100 group-hover:opacity-100 pointer-coarse:opacity-100">
					<button class={act} disabled={i === 0} onclick={() => onmove(sec.id, -1)} aria-label={t('Move up')}><ChevronUp class="size-3.5" /></button>
					<button class={act} disabled={i === page.sections.length - 1} onclick={() => onmove(sec.id, 1)} aria-label={t('Move down')}><ChevronDown class="size-3.5" /></button>
					<button class={act} onclick={() => onduplicate(sec.id)} aria-label={t('Duplicate')}><Copy class="size-3.5" /></button>
					<button class={act} onclick={() => onremove(sec.id)} aria-label={t('Delete')}><Trash2 class="size-3.5" /></button>
				</span>
			</div>
			<ul class="ml-3.5 flex flex-col border-l pl-1.5">
				{#each reading(sec.blocks) as b (b.id)}
					{@const kind = blockKind(b.type)}
					{@const Icon = kind?.icon}
					<li>
						<button
							class={cn('flex w-full items-center gap-2 rounded-md px-2 py-1 text-left text-[13px]', selected === b.id ? 'bg-ring/15' : 'hover:bg-accent/60')}
							onclick={() => {
								selected = b.id;
								section = sec.id;
							}}
						>
							{#if Icon}<Icon class="size-3.5 shrink-0 text-muted-foreground" />{/if}
							<span class="shrink-0">{t(kind?.label ?? b.type)}</span>
							<span class="truncate text-muted-foreground">{title(b)}</span>
							{#if b.style?.hide?.length}<EyeOff class="ml-auto size-3 shrink-0 text-muted-foreground" />{/if}
						</button>
					</li>
				{/each}
			</ul>
		</li>
	{/each}
</ul>
