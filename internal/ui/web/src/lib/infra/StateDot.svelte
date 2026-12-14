<script lang="ts">
	// A colored dot and a label for a state: ok, busy (pulsing), bad or off.
	let { tone, label }: { tone: 'ok' | 'busy' | 'bad' | 'off'; label: string } = $props();
</script>

<span class="inline-flex items-center gap-1.5 text-xs font-medium">
	<span
		class="size-2 rounded-full bg-muted-foreground data-[t=bad]:bg-destructive data-[t=busy]:animate-pulse data-[t=busy]:bg-amber-500 data-[t=ok]:bg-emerald-500"
		data-t={tone}
	></span>{label}
</span>
