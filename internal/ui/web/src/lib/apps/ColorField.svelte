<script lang="ts">
	import { X } from '@lucide/svelte';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';

	// A colour: a swatch that opens the picker, the hex beside it, and a way
	// back to "none" (the theme's own colour).
	let { id, value, fallback = '#ffffff', onchange }: { id: string; value?: string; fallback?: string; onchange: (v: string) => void } = $props();

	const HEX = /^#(?:[0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$/i;
	const six = (v: string) => (v.length === 4 ? '#' + [...v.slice(1)].map((c) => c + c).join('') : v.slice(0, 7));
</script>

<div class="flex items-center gap-1.5">
	<span
		class="relative size-8 shrink-0 overflow-hidden rounded-md border {value ? '' : 'bg-[repeating-conic-gradient(var(--muted)_0_25%,transparent_0_50%)] bg-[length:10px_10px]'}"
		style={value ? `background: ${value}` : undefined}
	>
		<input
			type="color"
			class="absolute inset-0 size-full cursor-pointer opacity-0"
			value={value && HEX.test(value) ? six(value) : fallback}
			oninput={(e) => onchange(e.currentTarget.value)}
			aria-label={t('Pick a colour')}
		/>
	</span>
	<Input
		{id}
		class="h-8 min-w-0 flex-1 font-mono text-xs"
		value={value ?? ''}
		placeholder={t('theme colour')}
		onchange={(e) => {
			const v = e.currentTarget.value.trim();
			if (!v || HEX.test(v)) onchange(v);
			else e.currentTarget.value = value ?? '';
		}}
	/>
	{#if value}
		<button class="touch-area relative grid size-7 shrink-0 place-items-center rounded-md text-muted-foreground hover:bg-accent" onclick={() => onchange('')} aria-label={t('Use the default')}>
			<X class="size-3.5" />
		</button>
	{/if}
</div>
