<script lang="ts">
	// Wraps a screen with the assistant dock: the round button in the corner
	// opens the assistant (the rooms are a switch in its header). On a computer
	// the panel slides in over the right of the screen (drag its edge to
	// resize); on a phone it covers the screen. Its X, Esc or a click outside
	// closes it.
	import type { Snippet } from 'svelte';
	import { fly } from 'svelte/transition';
	import { cubicOut } from 'svelte/easing';
	import { prefersReducedMotion } from 'svelte/motion';
	import { Sparkles, MessageCircleQuestion } from '@lucide/svelte';
	import Tip from '#lib/components/Tip.svelte';
	import AgentPanel from '#lib/editor/AgentPanel.svelte';
	import { IsMobile } from '#lib/hooks/is-mobile.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { refreshProjects } from '#lib/workspace/scope.svelte.js';
	import { dock, onAssistantChange } from './dock.svelte.js';

	// lift: room to leave under the button on a phone, for a bar at the bottom.
	let { children, lift = '1rem' }: { children: Snippet; lift?: string } = $props();
	const mobile = new IsMobile();
	let panel = $state<HTMLElement>();

	// A click outside the panel closes it, and still does what it was for (a
	// link, a button). Menus and dialogs opened from the panel live outside the
	// app's root (portals): clicks there are the panel's own.
	$effect(() => {
		if (!dock.open || mobile.current) return;
		const outside = (e: PointerEvent) => {
			const target = e.target as Element | null;
			const root = document.body.firstElementChild;
			if (!target || !panel || panel.contains(target) || !root?.contains(target)) return;
			dock.hide();
		};
		document.addEventListener('pointerdown', outside, true);
		return () => document.removeEventListener('pointerdown', outside, true);
	});

	$effect(() => {
		if (session.loaded && session.wsId) dock.connect(session.wsId);
	});
	// The panel's project selector, on every screen.
	onAssistantChange(() => void refreshProjects());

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
	// No sliding for people who asked their system for less motion.
	const motion = (ms: number) => (prefersReducedMotion.current ? 0 : ms);
	function nudge(e: KeyboardEvent) {
		if (e.key === 'ArrowLeft') dock.resize(dock.width + 24);
		else if (e.key === 'ArrowRight') dock.resize(dock.width - 24);
	}
</script>

<div class="relative flex min-h-0 min-w-0 flex-1 flex-col">
	{@render children()}
</div>

<!-- The panel opens over the screen, like a sheet from the right, but leaves
     the screen usable: people watch what the assistant changes. -->
{#if dock.open && dock.chat}
	<div
		class="fixed inset-y-0 right-0 z-40 flex max-w-full flex-col border-l bg-card shadow-2xl outline-none max-md:inset-x-0 max-md:border-l-0 max-md:pt-[env(safe-area-inset-top)] max-md:pb-[env(safe-area-inset-bottom)]"
		style:width={mobile.current ? undefined : `${dock.width}px`}
		role="dialog"
		aria-modal="false"
		aria-label={t(dock.view === 'assistant' ? 'Assistant' : dock.workflowId ? 'Room' : 'Rooms')}
		tabindex="-1"
		bind:this={panel}
		{@attach (el) => el.focus({ preventScroll: true })}
		onkeydown={(e) => e.key === 'Escape' && !e.defaultPrevented && dock.hide()}
		transition:fly={mobile.current
			? { y: 48, duration: motion(260), opacity: 0, easing: cubicOut }
			: { x: dock.width, duration: motion(260), opacity: 1, easing: cubicOut }}
	>
		{#if !mobile.current}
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
		{/if}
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

{#if !dock.open && session.loaded && session.wsId}
	<div
		class="fixed right-4 md:right-6 md:bottom-6 {dock.spotlight
			? 'dock-spotlight pointer-events-none z-[60]'
			: 'z-30'}"
		style:--lift={lift}
		style:bottom={mobile.current ? `calc(${dock.above || 'var(--lift)'} + env(safe-area-inset-bottom))` : undefined}
		data-tour="dock"
	>
		<Tip text={t(dock.waiting ? 'dock.waiting' : 'dock.open')} side="left">
			{#snippet trigger(tip)}
				<button
					{...tip}
					class="relative grid size-14 place-items-center rounded-full bg-agent text-background shadow-lg ring-4 ring-background transition-transform hover:scale-105 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-agent motion-reduce:transition-none"
					aria-label={t(dock.waiting ? 'dock.waiting' : 'dock.open')}
					onclick={() => dock.show('assistant')}
				>
					<Sparkles class="size-6" />
					{#if dock.waiting}
						<!-- it asked something: a question mark, not the working dot -->
						<span
							class="absolute -top-1 -right-1 grid size-6 place-items-center rounded-full border-2 border-background bg-warning text-background"
							data-testid="dock-waiting"
						>
							<MessageCircleQuestion class="size-3.5" />
						</span>
					{:else if dock.busy}
						<span
							class="agent-breathe absolute top-0.5 right-0.5 size-3.5 rounded-full border-2 border-agent bg-background"
							aria-label={t('Working')}
						></span>
					{/if}
				</button>
			{/snippet}
		</Tip>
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
