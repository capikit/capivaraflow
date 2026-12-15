<script lang="ts">
	let { class: className = '' }: { class?: string } = $props();
</script>

<!-- "Lf": the name's two letters, leaning forward as things in motion do,
     with the f's bar in the colour of what the AI is doing. The PNG icons
     in static/ are the same drawing (scripts/render-icons.py). -->
<svg viewBox="0 0 32 32" class={className} aria-hidden="true">
	<rect width="32" height="32" rx="7.5" fill="var(--primary)" />
	<g
		transform="translate(3 0) skewX(-11)"
		fill="none"
		stroke-width="3.6"
		stroke-linecap="round"
		stroke-linejoin="round"
	>
		<path d="M8.5 8v15.5h6" stroke="var(--primary-foreground)" />
		<path d="M25 8.5h-1.5a4 4 0 0 0-4 4V24" stroke="var(--primary-foreground)" />
		<path d="M16.5 15.5H24" stroke="var(--brand-accent)" />
	</g>
</svg>
