<script lang="ts">
	let { class: className = '' }: { class?: string } = $props();
</script>

<!-- A capybara's head above the water: calm while the work flows underneath,
     the water in the colour of what the AI is doing. static/favicon.svg and
     the PNG icons in static/ are the same drawing. -->
<svg viewBox="0 0 32 32" class={className} aria-hidden="true">
	<rect width="32" height="32" rx="7.5" fill="var(--primary)" />
	<circle cx="10.4" cy="9.9" r="2.4" fill="var(--primary-foreground)" />
	<path d="M6.5 20.5V15a6 6 0 0 1 6-6h10a3.5 3.5 0 0 1 3.5 3.5v8z" fill="var(--primary-foreground)" />
	<path d="M13.6 14.9q1.6-1.7 3.2 0" fill="none" stroke="var(--primary)" stroke-width="1.5" stroke-linecap="round" />
	<circle cx="23.3" cy="13.4" r=".95" fill="var(--primary)" />
	<path
		d="M4.5 24.6q2.9-2.4 5.75 0t5.75 0 5.75 0 5.75 0"
		fill="none"
		stroke="var(--brand-accent)"
		stroke-width="2.4"
		stroke-linecap="round"
	/>
</svg>
