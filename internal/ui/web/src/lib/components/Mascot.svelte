<script lang="ts">
	// The capybara mascot holding a flow, on a transparent background: for
	// welcomes, empty states and errors. Decorative, so screen readers skip it.
	import mascot from '#lib/assets/mascot.webp';
	import { cn } from '#lib/utils.js';

	let { class: className = '' }: { class?: string } = $props();
</script>

<img
	src={mascot}
	alt=""
	aria-hidden="true"
	draggable="false"
	class={cn('pointer-events-none h-auto select-none', className)}
/>
