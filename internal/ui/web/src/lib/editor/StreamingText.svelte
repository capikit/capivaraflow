<script lang="ts">
	import { untrack } from 'svelte';
	import { markdown, mdActions } from './markdown.js';

	// Reveals the assistant's text gradually, like a chat, whatever the
	// provider sends: a few characters at a time or a whole answer at once.
	// The pace follows the backlog, so long answers never lag far behind.
	let {
		text,
		start = 0,
		animate = true,
		onprogress
	}: { text: string; start?: number; animate?: boolean; onprogress?: (shown: number) => void } = $props();

	const reduced = typeof matchMedia !== 'undefined' && matchMedia('(prefers-reduced-motion: reduce)').matches;
	let shown = $state(untrack(() => (animate && !reduced ? Math.min(start, text.length) : text.length)));

	$effect(() => {
		const len = text.length;
		if (!animate || reduced) {
			shown = len;
			return;
		}
		let frame = 0;
		const step = () => {
			const left = len - shown;
			if (left <= 0) return;
			shown = Math.min(len, shown + Math.max(1, Math.ceil(left / 18)));
			onprogress?.(shown);
			frame = requestAnimationFrame(step);
		};
		frame = requestAnimationFrame(step);
		return () => cancelAnimationFrame(frame);
	});

	const html = $derived(markdown(text.slice(0, shown)));
</script>

<div class="prose-agent text-[13.5px] leading-relaxed" use:mdActions>{@html html}</div>
