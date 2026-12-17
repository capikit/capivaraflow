<script lang="ts" module>
	import neutral from '#lib/assets/mascot.webp';
	import thinking from '#lib/assets/mascot-thinking.webp';
	import oops from '#lib/assets/mascot-oops.webp';
	import sleeping from '#lib/assets/mascot-sleeping.webp';
	import waving from '#lib/assets/mascot-waving.webp';

	/** The capybara's poses: holding a flow, thinking (the assistant), oops
	 *  (errors), sleeping (nothing here yet) and waving (welcomes). */
	export type MascotPose = 'neutral' | 'thinking' | 'oops' | 'sleeping' | 'waving';
	const poses: Record<MascotPose, string> = { neutral, thinking, oops, sleeping, waving };
</script>

<script lang="ts">
	// The capybara mascot on a transparent background, for welcomes, empty
	// states and errors. Decorative, so screen readers skip it.
	import { cn } from '#lib/utils.js';

	let { pose = 'neutral', class: className = '' }: { pose?: MascotPose; class?: string } = $props();
</script>

<img
	src={poses[pose]}
	alt=""
	aria-hidden="true"
	draggable="false"
	class={cn('pointer-events-none h-auto select-none', className)}
/>
