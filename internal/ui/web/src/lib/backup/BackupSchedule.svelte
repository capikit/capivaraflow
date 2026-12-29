<script lang="ts">
	import { untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import SchedulePicker from '#lib/components/SchedulePicker.svelte';
	import type { Every } from '#lib/schedule.js';

	// When backups are made and how long they are kept, chosen in words; the
	// server keeps a cron line, which "Custom" still lets through.
	let {
		schedule,
		keep,
		keepDays,
		onsaved
	}: { schedule: string; keep: number; keepDays: number; onsaved: (s: any) => void } = $props();

	const choices: Every[] = ['off', 'hours', 'day', 'weekdays', 'days', 'week', 'month', 'cron'];

	// The form starts from what the server has; saving brings the new values back.
	let cron = $state(untrack(() => schedule));
	let ready = $state(true);
	let version = $state(0); // remounts the picker with what the server kept
	let count = $state(untrack(() => String(keep)));
	let days = $state(untrack(() => String(keepDays)));
	let saving = $state(false);
	let error = $state('');

	const changed = $derived(cron !== schedule.trim().split(/\s+/).join(' ') || (+count || 0) !== keep || (+days || 0) !== keepDays);

	async function save(e: Event) {
		e.preventDefault();
		saving = true;
		error = '';
		try {
			const out = await api.put<any>('/backups/settings', { schedule: cron, keep: Math.max(0, Math.floor(+count || 0)), keepDays: Math.max(0, Math.floor(+days || 0)) });
			cron = out.schedule;
			version++;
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
	{#key version}
		<SchedulePicker id="bk" bind:value={cron} bind:ready {choices} offLabel={t('backup.every.off')} />
	{/key}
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
		<Button type="submit" size="sm" variant="outline" class="max-sm:h-10" disabled={!changed || !ready || saving}>{t('Save')}</Button>
	</div>
</form>
