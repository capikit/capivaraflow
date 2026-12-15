<script lang="ts">
	let { class: className = '' }: { class?: string } = $props();
</script>

<!-- A terminal block: four wires, one per layer (automations, data, apps,
     infrastructure), land on one bus bar, with the amber lamp of the AI. -->
<svg viewBox="0 0 32 32" class={className} aria-hidden="true">
	<rect width="32" height="32" rx="6" fill="var(--primary)" />
	<!-- The wires make the left side heavier: the drawing sits a little right
	     (and its bar a little up) so it reads as centred in the square. -->
	<g transform="translate(0.6 -0.25)">
	<g stroke-width="2.4" stroke-linecap="round">
		<path d="M6 9.5h9" stroke="var(--layer-flow)" />
		<path d="M6 14h9" stroke="var(--layer-data)" />
		<path d="M6 18.5h9" stroke="var(--layer-apps)" />
		<path d="M6 23h9" stroke="var(--layer-infra)" />
	</g>
	<rect x="15" y="7" width="4" height="18.5" rx="1.2" fill="var(--primary-foreground)" />
	<circle cx="24" cy="16.2" r="2.6" fill="var(--agent)" />
	</g>
</svg>
