<script lang="ts">
	// When a workflow starts by itself, chosen in plain words as backups are;
	// who wants the cron line finds it among the choices.
	import { untrack } from 'svelte';
	import SchedulePicker from '#lib/components/SchedulePicker.svelte';
	import { describeSchedule, parseSchedule, toCron, type Every } from '#lib/schedule.js';

	let {
		value,
		timezone,
		readonly = false,
		onchange
	}: { value: string; timezone: string; readonly?: boolean; onchange: (cron: string) => void } = $props();

	const choices: Every[] = ['day', 'weekdays', 'days', 'week', 'month', 'hours', 'cron'];
	const initial = untrack(() => value);
	// The same times may be written in more than one way: opening the step does
	// not rewrite the line that is there.
	const asPicked = toCron(parseSchedule(initial, choices));
	let line = $state(initial || '0 8 * * *');
	let ready = $state(true);

	$effect(() => {
		if (!ready || line === untrack(() => value)) return;
		if (line === asPicked && untrack(() => value) === initial && initial.trim()) return;
		onchange(line);
	});
</script>

{#if readonly}
	<p class="text-sm">{describeSchedule(value)}</p>
{:else}
	<SchedulePicker id="step-when" bind:value={line} bind:ready {choices} {timezone} />
{/if}
