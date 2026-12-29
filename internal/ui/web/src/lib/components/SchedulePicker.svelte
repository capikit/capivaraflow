<script lang="ts">
	import { untrack } from 'svelte';
	import { api, ApiError } from '#lib/api.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import TimePicker from '#lib/components/TimePicker.svelte';
	import { cn } from '#lib/utils.js';
	import { HOURS, WEEK, parseSchedule, planReady, serverClock, toCron, weekdayName, type Every } from '#lib/schedule.js';

	// How often something runs, chosen in plain words; `value` is the cron
	// line the server keeps ('' for off). Each page passes the choices it
	// allows. The next runs come from the server (GET /schedule/next), so
	// what is shown is what the server will do, in its own clock or in the
	// time zone given.
	let {
		value = $bindable(''),
		ready = $bindable(true),
		choices,
		id = 'sched',
		offLabel,
		timezone = ''
	}: { value?: string; ready?: boolean; choices: Every[]; id?: string; offLabel?: string; timezone?: string } = $props();

	// The picker starts from the value it gets; the page remounts it (a {#key})
	// when the server sends a new one.
	let plan = $state(untrack(() => parseSchedule(value, choices)));

	const labels: Record<Every, string> = $derived({
		off: offLabel ?? t('schedule.every.off'),
		hours: t('schedule.every.hours'),
		day: t('schedule.every.day'),
		weekdays: t('schedule.every.weekdays'),
		days: t('schedule.every.days'),
		week: t('schedule.every.week'),
		month: t('schedule.every.month'),
		cron: t('schedule.every.cron')
	});
	// 29 to 31 are not in every month; the last day is.
	const monthDays = $derived([
		...Array.from({ length: 28 }, (_, i) => ({ value: String(i + 1), label: String(i + 1) })),
		{ value: 'L', label: t('schedule.monthday.last') },
		{ value: 'LW', label: t('schedule.monthday.lastWeekday') }
	]);
	const cron = $derived(toCron(plan));
	const timeLabel = $derived(t(timezone.trim() ? 'schedule.time.zone' : 'schedule.time'));
	const timed = $derived(['day', 'weekdays', 'days', 'week', 'month'].includes(plan.every));

	$effect(() => {
		value = cron;
		ready = planReady(plan);
	});

	function choose(v: string) {
		// Custom starts from the schedule picked so far, to edit it.
		if (v === 'cron' && plan.every !== 'cron') plan.cron = toCron(plan);
		plan.every = v as Every;
	}

	// The next runs, or why the line is not valid, asked a moment after typing.
	let next = $state<string[]>([]);
	let problem = $state('');
	let asked = 0;
	$effect(() => {
		const line = cron;
		const ok = planReady(plan);
		const zone = timezone.trim();
		const n = ++asked;
		next = [];
		problem = '';
		if (!line || !ok) return;
		const timer = setTimeout(async () => {
			try {
				const out = await api.get<{ next: string[] }>(`/schedule/next?cron=${encodeURIComponent(line)}${zone ? '&timezone=' + encodeURIComponent(zone) : ''}`);
				if (n === asked) next = out.next;
			} catch (e) {
				if (n === asked) problem = e instanceof ApiError ? e.message.replace(/^cron: /, '') : t('error.generic');
			}
		}, 300);
		return () => clearTimeout(timer);
	});
</script>

<div class="flex flex-col gap-3">
	<div class="flex flex-wrap items-start gap-3">
		<Field.Field class="min-w-48 flex-1">
			<Field.FieldLabel for="{id}-every">{t('schedule.every')}</Field.FieldLabel>
			<OptionSelect id="{id}-every" value={plan.every} onValueChange={choose} options={choices.map((c) => ({ value: c, label: labels[c] }))} />
		</Field.Field>
		{#if plan.every === 'hours'}
			<Field.Field class="min-w-40 flex-1">
				<Field.FieldLabel for="{id}-hours">{t('schedule.interval')}</Field.FieldLabel>
				<OptionSelect
					id="{id}-hours"
					value={String(plan.hours)}
					onValueChange={(v) => (plan.hours = +v)}
					options={HOURS.map((h) => ({ value: String(h), label: t(h === 1 ? 'schedule.hours.one' : 'schedule.hours', { n: h }) }))}
				/>
			</Field.Field>
		{/if}
		{#if plan.every === 'week'}
			<Field.Field class="min-w-40 flex-1">
				<Field.FieldLabel for="{id}-weekday">{t('schedule.weekday')}</Field.FieldLabel>
				<OptionSelect
					id="{id}-weekday"
					value={String(plan.weekday)}
					onValueChange={(v) => (plan.weekday = +v)}
					options={WEEK.map((d) => ({ value: String(d), label: weekdayName(d) }))}
				/>
			</Field.Field>
		{/if}
		{#if plan.every === 'month'}
			<!-- the longest choice is read whole: it takes a line of its own where there is no room -->
			<Field.Field class={cn('min-w-40 flex-1', plan.day === 'LW' && 'basis-80')}>
				<Field.FieldLabel for="{id}-day">{t('schedule.monthday')}</Field.FieldLabel>
				<OptionSelect
					id="{id}-day"
					value={String(plan.day)}
					onValueChange={(v) => (plan.day = v === 'L' || v === 'LW' ? v : +v)}
					options={monthDays}
				/>
				{#if plan.day === 'LW'}<Field.FieldDescription>{t('schedule.monthday.lastWeekday.help')}</Field.FieldDescription>{/if}
			</Field.Field>
		{/if}
		{#if timed}
			<Field.Field class="w-auto flex-none">
				<Field.FieldLabel for="{id}-time">{timeLabel}</Field.FieldLabel>
				<TimePicker id="{id}-time" label={timeLabel} bind:value={plan.time} />
			</Field.Field>
		{/if}
	</div>

	{#if plan.every === 'days'}
		<!-- several days can be on at once, so "on" is drawn strongly, not the faint default -->
		<Field.Field data-invalid={plan.days.length === 0 || undefined}>
			<Field.FieldLabel id="{id}-days-label">{t('schedule.days')}</Field.FieldLabel>
			<ToggleGroup.Root
				type="multiple"
				variant="outline"
				spacing={1}
				class="flex-wrap"
				aria-labelledby="{id}-days-label"
				value={plan.days.map(String)}
				onValueChange={(v: string[]) => (plan.days = v.map(Number))}
			>
				{#each WEEK as d (d)}
					<ToggleGroup.Item value={String(d)} aria-label={weekdayName(d)}
						class="min-w-11 data-[state=on]:border-primary data-[state=on]:bg-primary data-[state=on]:text-primary-foreground">{weekdayName(d, 'short')}</ToggleGroup.Item>
				{/each}
			</ToggleGroup.Root>
			{#if plan.days.length === 0}<Field.FieldDescription>{t('schedule.days.none')}</Field.FieldDescription>{/if}
		</Field.Field>
	{/if}

	{#if plan.every === 'cron'}
		<Field.Field data-invalid={!!problem || undefined}>
			<Field.FieldLabel for="{id}-cron">{t('schedule.cron')}</Field.FieldLabel>
			<Input
				id="{id}-cron"
				class="font-mono sm:max-w-80"
				bind:value={plan.cron}
				placeholder="0 4 * * 1"
				autocomplete="off"
				spellcheck={false}
				aria-invalid={!!problem || undefined}
				aria-describedby="{id}-cron-help"
				required
			/>
			<Field.FieldDescription id="{id}-cron-help">{t('schedule.cron.help')}</Field.FieldDescription>
		</Field.Field>
	{/if}

	{#if plan.every !== 'off'}
		<p class="text-xs text-muted-foreground" role="status" aria-live="polite">
			{#if problem}
				<span class="text-destructive">{t('schedule.invalid', { error: problem })}</span>
			{:else if next.length}
				{t(timezone.trim() ? 'schedule.next.zone' : 'schedule.next', { list: next.map(serverClock).join(' · '), zone: timezone.trim() })}
			{/if}
		</p>
	{/if}
</div>
