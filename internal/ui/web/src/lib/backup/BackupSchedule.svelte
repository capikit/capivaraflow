<script lang="ts">
	import { untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { HOURS, parseSchedule, toCron, type Every } from './schedule.js';

	// When backups are made and how long they are kept, chosen in words; the
	// server keeps a cron line, which "Custom" still lets through.
	let {
		schedule,
		keep,
		keepDays,
		onsaved
	}: { schedule: string; keep: number; keepDays: number; onsaved: (s: any) => void } = $props();

	// The form starts from what the server has; saving brings the new values back.
	let plan = $state(untrack(() => parseSchedule(schedule)));
	let count = $state(untrack(() => String(keep)));
	let days = $state(untrack(() => String(keepDays)));
	let saving = $state(false);
	let error = $state('');

	const weekdays = Array.from({ length: 7 }, (_, d) => ({
		value: String(d),
		// 2023-01-01 was a Sunday (cron day 0).
		label: new Date(2023, 0, 1 + d).toLocaleDateString(undefined, { weekday: 'long' })
	}));
	const changed = $derived(toCron(plan) !== schedule.trim() || (+count || 0) !== keep || (+days || 0) !== keepDays);

	async function save(e: Event) {
		e.preventDefault();
		saving = true;
		error = '';
		try {
			const out = await api.put<any>('/backups/settings', { schedule: toCron(plan), keep: Math.max(0, Math.floor(+count || 0)), keepDays: Math.max(0, Math.floor(+days || 0)) });
			plan = parseSchedule(out.schedule);
			count = String(out.keep);
			days = String(out.keepDays);
			onsaved(out);
			toast.success(t('Saved'));
		} catch (err) {
			error = err instanceof ApiError ? err.message : t('error.generic');
		} finally {
			saving = false;
		}
	}
</script>

<form onsubmit={save} class="mt-4 border-t pt-4">
	<div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
		<Field.Field>
			<Field.FieldLabel for="bk-every">{t('backup.every')}</Field.FieldLabel>
			<OptionSelect
				id="bk-every"
				value={plan.every}
				onValueChange={(v) => (plan.every = v as Every)}
				options={[
					{ value: 'off', label: t('backup.every.off') },
					{ value: 'hours', label: t('backup.every.hours') },
					{ value: 'day', label: t('backup.every.day') },
					{ value: 'week', label: t('backup.every.week') },
					{ value: 'month', label: t('backup.every.month') },
					{ value: 'cron', label: t('backup.every.cron') }
				]}
			/>
		</Field.Field>
		{#if plan.every === 'hours'}
			<Field.Field>
				<Field.FieldLabel for="bk-hours">{t('backup.interval')}</Field.FieldLabel>
				<OptionSelect
					id="bk-hours"
					value={String(plan.hours)}
					onValueChange={(v) => (plan.hours = +v)}
					options={HOURS.map((h) => ({ value: String(h), label: t('backup.hours', { n: h }) }))}
				/>
			</Field.Field>
		{/if}
		{#if plan.every === 'week'}
			<Field.Field>
				<Field.FieldLabel for="bk-weekday">{t('backup.weekday')}</Field.FieldLabel>
				<OptionSelect id="bk-weekday" value={String(plan.weekday)} onValueChange={(v) => (plan.weekday = +v)} options={weekdays} />
			</Field.Field>
		{/if}
		{#if plan.every === 'month'}
			<Field.Field>
				<Field.FieldLabel for="bk-day">{t('backup.monthday')}</Field.FieldLabel>
				<OptionSelect
					id="bk-day"
					value={String(plan.day)}
					onValueChange={(v) => (plan.day = +v)}
					options={Array.from({ length: 28 }, (_, i) => ({ value: String(i + 1), label: String(i + 1) }))}
				/>
			</Field.Field>
		{/if}
		{#if plan.every === 'day' || plan.every === 'week' || plan.every === 'month'}
			<Field.Field>
				<Field.FieldLabel for="bk-time">{t('backup.time')}</Field.FieldLabel>
				<Input id="bk-time" type="time" bind:value={plan.time} required />
			</Field.Field>
		{/if}
		{#if plan.every === 'cron'}
			<Field.Field class="sm:col-span-2">
				<Field.FieldLabel for="bk-cron">{t('backup.cron')}</Field.FieldLabel>
				<Input id="bk-cron" class="font-mono" bind:value={plan.cron} placeholder="0 3 * * *" autocomplete="off" required />
			</Field.Field>
		{/if}
	</div>
	<div class="mt-3 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
		<Field.Field>
			<Field.FieldLabel for="bk-days">{t('backup.keepDays')}</Field.FieldLabel>
			<Input id="bk-days" type="number" min="0" max="3650" bind:value={days} />
		</Field.Field>
		<Field.Field>
			<Field.FieldLabel for="bk-keep">{t('backup.keepCount')}</Field.FieldLabel>
			<Input id="bk-keep" type="number" min="0" max="1000" bind:value={count} />
		</Field.Field>
	</div>
	<p class="mt-2 text-xs text-muted-foreground">{t('backup.keep.help')}</p>
	{#if error}<p class="mt-2 text-[13px] text-destructive" role="alert">{error}</p>{/if}
	<div class="mt-3 flex justify-end">
		<Button type="submit" size="sm" variant="outline" disabled={!changed || saving}>{t('Save')}</Button>
	</div>
</form>
