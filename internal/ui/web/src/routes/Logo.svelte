<script lang="ts">
	let { class: className = '' }: { class?: string } = $props();
</script>

<!-- A flow running downwards that splits in two, with a spark where the AI
     joins it. Colours follow the active theme. -->
<svg viewBox="0 0 32 32" class={className} aria-hidden="true">
	<rect width="32" height="32" rx="9" fill="var(--primary)" />
	<g fill="none" stroke="var(--primary-foreground)" stroke-width="2" stroke-linecap="round">
		<path d="M13 9.5v5.2c0 2.2-1.6 3.4-3.4 4.6M13 14.7c0 2.2 1.6 3.4 3.4 4.6" opacity=".9" />
	</g>
	<circle cx="13" cy="8" r="2.6" fill="var(--primary-foreground)" />
	<circle cx="8.6" cy="22.6" r="2.6" fill="var(--primary-foreground)" />
	<circle cx="17.4" cy="22.6" r="2.6" fill="var(--primary-foreground)" opacity=".75" />
	<path d="M23.5 6.5l.9 2.1 2.1.9-2.1.9-.9 2.1-.9-2.1-2.1-.9 2.1-.9z" fill="var(--primary-foreground)" />
</svg>
