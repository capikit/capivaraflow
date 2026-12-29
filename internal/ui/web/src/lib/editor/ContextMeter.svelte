<script lang="ts">
	// How full the model's context window is: a ring below the message box,
	// with the numbers and a "summarize now" action in its popover.
	import * as Popover from '#lib/components/ui/popover/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t, n } from '#lib/i18n/index.svelte.js';
	import { getChat } from '#lib/assistant/context.js';

	let { onCompact }: { onCompact: () => void } = $props();
	const conv = getChat()!;
	const c = $derived(conv.context);
	const share = $derived(c && c.window ? Math.min(1, c.used / c.window) : 0);
	const trigger = $derived(c && c.window ? c.compactAt / c.window : 0.8);
	const pct = (v: number) => Math.round(v * 100) + '%';
	// Ring geometry: radius 6 in a 16 box.
	const len = 2 * Math.PI * 6;
	const tone = $derived(share >= trigger ? 'text-warning' : 'text-agent');
</script>

{#if c && !c.external && c.window}
	<Popover.Root>
		<Popover.Trigger
			class="touch-area relative flex h-7 shrink-0 items-center gap-1.5 rounded-md px-1.5 hover:bg-accent hover:text-foreground"
			aria-label={t('ctx.label', { pct: pct(share) })}
		>
			<span class="hidden tabular-nums @[15rem]:inline">{pct(share)}</span>
			<svg viewBox="0 0 16 16" class="size-4 -rotate-90" aria-hidden="true">
				<circle cx="8" cy="8" r="6" fill="none" stroke="currentColor" stroke-width="2" class="opacity-20" />
				<circle
					cx="8"
					cy="8"
					r="6"
					fill="none"
					stroke="currentColor"
					stroke-width="2"
					stroke-linecap="round"
					stroke-dasharray={len}
					stroke-dashoffset={len * (1 - Math.max(share, 0.02))}
					class={tone}
				/>
			</svg>
		</Popover.Trigger>
		<Popover.Content side="top" align="end" class="w-72 text-[13px]">
			<div class="font-medium">{t('ctx.title')}</div>
			<p class="mt-0.5 text-xs text-muted-foreground">{c.model}</p>
			<div class="relative mt-3 h-2 rounded-full bg-muted">
				<div class="h-2 rounded-full bg-agent" style="width: {pct(share)}"></div>
				<div
					class="absolute -top-1 h-4 w-0.5 rounded bg-foreground/70"
					style="left: {pct(trigger)}"
					aria-hidden="true"
				></div>
			</div>
			<p class="mt-2 tabular-nums">
				{t('ctx.used', { used: n(c.used), window: n(c.window), pct: pct(share) })}
			</p>
			<p class="mt-1 text-xs text-pretty text-muted-foreground">
				{t(c.small ? 'ctx.auto.small' : 'ctx.auto', { pct: pct(trigger) })}
			</p>
			<Button
				size="sm"
				variant="outline"
				class="mt-3 w-full"
				disabled={conv.busy || !conv.messages.length}
				onclick={onCompact}
			>
				{t('chat.compact')}
			</Button>
		</Popover.Content>
	</Popover.Root>
{/if}
