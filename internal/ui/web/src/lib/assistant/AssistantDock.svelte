<script lang="ts">
	// Wraps a screen with the assistant dock: the round button in the corner
	// (a speed dial: the assistant or the rooms) and the panel it opens. On a
	// computer the panel sits at the right and the screen makes room for it
	// (drag its edge to resize); on a phone it covers the screen.
	import type { Snippet } from 'svelte';
	import { fly } from 'svelte/transition';
	import { Sparkles, MessagesSquare } from '@lucide/svelte';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import Tip from '#lib/components/Tip.svelte';
	import AgentPanel from '#lib/editor/AgentPanel.svelte';
	import { IsMobile } from '#lib/hooks/is-mobile.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { dock } from './dock.svelte.js';

	// lift: room to leave under the button on a phone, for a bar at the bottom.
	let { children, lift = '1rem' }: { children: Snippet; lift?: string } = $props();
	const mobile = new IsMobile();
	let menuOpen = $state(false);

	$effect(() => {
		if (session.loaded && session.wsId) dock.connect(session.wsId);
	});

	function drag(e: PointerEvent) {
		const handle = e.currentTarget as HTMLElement;
		handle.setPointerCapture(e.pointerId);
		const move = (ev: PointerEvent) => dock.resize(window.innerWidth - ev.clientX);
		const up = () => {
			handle.removeEventListener('pointermove', move);
			handle.removeEventListener('pointerup', up);
		};
		handle.addEventListener('pointermove', move);
		handle.addEventListener('pointerup', up);
	}
	function nudge(e: KeyboardEvent) {
		if (e.key === 'ArrowLeft') dock.resize(dock.width + 24);
		else if (e.key === 'ArrowRight') dock.resize(dock.width - 24);
	}
</script>

<div class="flex min-h-0 min-w-0 flex-1">
	<div class="relative flex min-h-0 min-w-0 flex-1 flex-col">
		{@render children()}
	</div>
	{#if dock.open && dock.chat && !mobile.current}
		<div
			class="relative h-full shrink-0 border-l"
			style:width="{dock.width}px"
			in:fly={{ x: 24, duration: 220 }}
		>
			<!-- a focusable separator resizes the panel (arrows or drag) -->
			<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
			<div
				role="separator"
				aria-orientation="vertical"
				aria-label={t('dock.resize')}
				aria-valuenow={dock.width}
				tabindex="0"
				class="absolute inset-y-0 -left-1 z-10 w-2 cursor-col-resize outline-none hover:bg-agent/20 focus-visible:bg-agent/30"
				onpointerdown={drag}
				onkeydown={nudge}
			></div>
			{#key dock.chat}
				<AgentPanel
					conv={dock.chat}
					workflowId={dock.workflowId}
					bind:view={dock.view}
					onhide={() => dock.hide()}
				/>
			{/key}
		</div>
	{/if}
</div>

{#if dock.open && dock.chat && mobile.current}
	<div
		class="fixed inset-0 z-40 bg-card pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)]"
		transition:fly={{ y: 32, duration: 220 }}
	>
		{#key dock.chat}
			<AgentPanel
				conv={dock.chat}
				workflowId={dock.workflowId}
				bind:view={dock.view}
				onhide={() => dock.hide()}
			/>
		{/key}
	</div>
{/if}

{#if !dock.open && session.loaded}
	<div
		class="fixed right-4 md:right-6 md:bottom-6 {dock.spotlight
			? 'dock-spotlight pointer-events-none z-[60]'
			: 'z-30'}"
		style:bottom={mobile.current ? `calc(${lift} + env(safe-area-inset-bottom))` : undefined}
		data-tour="dock"
	>
		<DropdownMenu.Root bind:open={menuOpen}>
			<Tip text={t('dock.open')} side="left">
				{#snippet trigger(tip)}
					<DropdownMenu.Trigger
						{...tip}
						class="relative grid size-14 place-items-center rounded-full bg-agent text-background shadow-lg ring-4 ring-background transition-transform hover:scale-105 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-agent motion-reduce:transition-none"
						aria-label={t('dock.open')}
					>
						<Sparkles class="size-6" />
						{#if dock.busy}
							<span
								class="agent-breathe absolute top-0.5 right-0.5 size-3.5 rounded-full border-2 border-agent bg-background"
								aria-label={t('Working')}
							></span>
						{/if}
					</DropdownMenu.Trigger>
				{/snippet}
			</Tip>
			<DropdownMenu.Content side="top" align="end" sideOffset={10} class="w-64">
				<DropdownMenu.Item onclick={() => dock.show('assistant')} class="items-start gap-3 py-2">
					<Sparkles class="mt-0.5 size-4 text-agent" />
					<span class="grid gap-0.5">
						<span class="font-medium">{t('Assistant')}</span>
						<span class="text-xs text-pretty text-muted-foreground"
							>{t(dock.workflowId ? 'dock.assistant.workflow' : 'dock.assistant.d')}</span
						>
					</span>
				</DropdownMenu.Item>
				<DropdownMenu.Item onclick={() => dock.show('room')} class="items-start gap-3 py-2">
					<MessagesSquare class="mt-0.5 size-4 text-agent" />
					<span class="grid gap-0.5">
						<span class="font-medium">{t(dock.workflowId ? 'Room' : 'Rooms')}</span>
						<span class="text-xs text-pretty text-muted-foreground"
							>{t(dock.workflowId ? 'dock.room.workflow' : 'dock.rooms.d')}</span
						>
					</span>
				</DropdownMenu.Item>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/if}

<style>
	/* the tour points at the button: a ring that breathes around it */
	.dock-spotlight::after {
		content: '';
		position: absolute;
		inset: -10px;
		border-radius: 9999px;
		border: 2px solid var(--agent);
		animation: dock-ring 1.6s ease-out infinite;
	}
	@keyframes dock-ring {
		from {
			opacity: 0.9;
			transform: scale(0.9);
		}
		to {
			opacity: 0;
			transform: scale(1.25);
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.dock-spotlight::after {
			animation: none;
		}
	}
</style>
