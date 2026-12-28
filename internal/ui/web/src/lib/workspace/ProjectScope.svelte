<script lang="ts">
	import { ChevronsUpDown, FolderKanban, Layers, FolderX } from '@lucide/svelte';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import Tip from '#lib/components/Tip.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';
	import { scope, setScope, scopeLabel, NONE } from './scope.svelte.js';

	// The project the whole panel shows, beside the workspace switcher:
	// every project, one of them, or what is in no project.
	// variant: 'rail' (the sidebar; wide shows the name, narrow only the
	// icon) or 'bar' (the phone's top bar).
	let { variant = 'rail', wide = true }: { variant?: 'rail' | 'bar'; wide?: boolean } = $props();

	const label = $derived(scopeLabel());
	// With a tooltip (narrow rail) the trigger is another element: the menu is
	// made again with it, or it would still point at the one removed.
	const tipped = $derived(variant === 'rail' && !wide);
	const Icon = $derived(!scope.project ? Layers : scope.project === NONE ? FolderX : FolderKanban);
</script>

{#key tipped}
<DropdownMenu.Root>
	<Tip text={tipped ? `${t('Project')}: ${label}` : null} side="right">
		{#snippet trigger(tip)}
			<DropdownMenu.Trigger
				{...tip}
				aria-label={`${t('Project')}: ${label}`}
				class={cn(
					'touch-area relative flex min-w-0 items-center rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-foreground focus-visible:outline-2 data-[state=open]:bg-accent',
					variant === 'rail'
						? 'h-9 w-full gap-3 px-[15px] text-[13px] whitespace-nowrap'
						: 'max-w-32 gap-1.5 px-2 py-1 text-sm md:h-9 md:max-w-56 md:gap-2 md:rounded-lg md:border md:px-3 md:text-foreground'
				)}
			>
				<Icon class={cn('shrink-0', variant === 'rail' ? 'size-[18px]' : 'size-3.5', scope.project && 'text-layer-flow')} />
				<span
					class={cn(
						'min-w-0 flex-1 truncate text-left',
						// On a narrow phone the icon says it; the workspace keeps room for its name.
						variant === 'bar' && 'max-[420px]:sr-only',
						variant === 'rail' && 'transition-opacity duration-[380ms] motion-reduce:transition-none',
						variant === 'rail' && (wide ? 'opacity-100' : 'opacity-0'),
						scope.project && 'text-foreground'
					)}>{label}</span
				>
				<ChevronsUpDown
					class={cn(
						'size-3.5 shrink-0',
						variant === 'rail' && 'transition-opacity duration-[380ms] motion-reduce:transition-none',
						variant === 'rail' && (wide ? 'opacity-100' : 'opacity-0')
					)}
				/>
			</DropdownMenu.Trigger>
		{/snippet}
	</Tip>
	<DropdownMenu.Content
		side={tipped ? 'right' : 'bottom'}
		align="start"
		sideOffset={tipped ? 18 : 4}
		class="max-h-96 w-60"
	>
		<DropdownMenu.Group>
			<DropdownMenu.Label class="text-xs font-normal text-muted-foreground">{t('scope.help')}</DropdownMenu.Label>
		</DropdownMenu.Group>
		<DropdownMenu.Separator />
		<DropdownMenu.RadioGroup value={scope.project || 'all'} onValueChange={(v) => setScope(v === 'all' ? '' : v)}>
			<DropdownMenu.RadioItem closeOnSelect value="all">{t('All projects')}</DropdownMenu.RadioItem>
			{#each scope.projects as p (p.id)}
				<DropdownMenu.RadioItem closeOnSelect value={p.id}><span class="truncate">{p.name}</span></DropdownMenu.RadioItem>
			{/each}
			<DropdownMenu.RadioItem closeOnSelect value={NONE}>{t('No project')}</DropdownMenu.RadioItem>
		</DropdownMenu.RadioGroup>
	</DropdownMenu.Content>
</DropdownMenu.Root>
{/key}
