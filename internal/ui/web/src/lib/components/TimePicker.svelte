<script lang="ts">
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { t } from '#lib/i18n/index.svelte.js';

	// A time of day (HH:MM, 24 hours) as two lists, hours and minutes in steps
	// of 5, instead of the browser's own time field. A minute that is not a
	// step (saved elsewhere) stays in the list so it is not lost.
	let { value = $bindable('03:00'), id, label }: { value?: string; id?: string; label?: string } = $props();

	const pad = (n: number) => String(n).padStart(2, '0');
	const parts = $derived.by(() => {
		const m = value.match(/^(\d{1,2}):(\d{1,2})$/);
		return m ? { h: Math.min(23, +m[1]), m: Math.min(59, +m[2]) } : { h: 3, m: 0 };
	});
	const hours = Array.from({ length: 24 }, (_, h) => ({ value: String(h), label: pad(h) }));
	const minutes = $derived.by(() => {
		const steps = Array.from({ length: 12 }, (_, i) => i * 5);
		if (!steps.includes(parts.m)) steps.push(parts.m);
		return steps.sort((a, b) => a - b).map((m) => ({ value: String(m), label: pad(m) }));
	});
</script>

<div class="flex items-center gap-1.5" role="group" aria-label={label ?? t('schedule.time')}>
	<OptionSelect
		{id}
		class="w-20"
		aria-label={t('schedule.hour')}
		value={String(parts.h)}
		onValueChange={(v) => (value = `${pad(+v)}:${pad(parts.m)}`)}
		options={hours}
	/>
	<span class="text-muted-foreground" aria-hidden="true">:</span>
	<OptionSelect
		class="w-20"
		aria-label={t('schedule.minute')}
		value={String(parts.m)}
		onValueChange={(v) => (value = `${pad(parts.h)}:${pad(+v)}`)}
		options={minutes}
	/>
</div>
