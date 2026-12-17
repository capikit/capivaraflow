<script lang="ts">
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import SchedulePicker from '#lib/components/SchedulePicker.svelte';
	import { describeSchedule, type Every } from '#lib/schedule.js';

	// Only notify, or install new releases on their own on a schedule. The
	// server decides once a minute; this shows the choice, the next planned
	// check and how the last automatic attempt ended.
	interface Attempt {
		version: string; from: string; at: string; outcome: 'pending' | 'ok' | 'failed';
		error?: string; rolledBack?: boolean; endedAt?: string;
	}
	interface AutoStatus {
		mode: 'notify' | 'auto'; schedule: string; at: string; source: 'panel' | 'config';
		available: boolean; unavailable?: 'no-service' | 'checks-off'; next?: string; last?: Attempt;
	}

	let s = $state<AutoStatus | null>(null);
	let mode = $state('notify');
	let schedule = $state('');
	let ready = $state(true);
	let version = $state(0); // remounts the picker with what the server kept
	let saving = $state(false);
	const choices: Every[] = ['day', 'weekdays', 'days', 'week', 'month', 'cron'];

	// A server from before schedules sends only the time of day: every day.
	function cronOf(out: AutoStatus) {
		if (out.schedule) return out.schedule;
		const [h, m] = (out.at || '04:00').split(':').map((x) => +x || 0);
		return `${m} ${h} * * *`;
	}
	let error = $state('');

	function take(out: AutoStatus) {
		s = out;
		mode = out.mode;
		schedule = cronOf(out);
		version++;
	}

	onMount(async () => {
		try {
			take(await api.get<AutoStatus>('/update/auto'));
		} catch {
			s = null;
		}
	});

	const changed = $derived(!!s && (mode !== s.mode || (mode === 'auto' && schedule !== cronOf(s))));

	async function save(e: Event) {
		e.preventDefault();
		saving = true;
		error = '';
		try {
			take(await api.put<AutoStatus>('/update/auto', { mode, schedule }));
			toast.success(t('Saved'));
		} catch (err) {
			error = err instanceof ApiError ? err.message : t('error.generic');
		} finally {
			saving = false;
		}
	}
</script>

{#if s}
	<form onsubmit={save} class="mt-4 border-t pt-4">
		<h3 class="text-sm font-medium">{t('update.auto.title')}</h3>
		{#if !s.available}
			<p class="mt-1 text-[13px] text-muted-foreground">{t(s.unavailable === 'checks-off' ? 'update.auto.checksOff' : 'update.auto.noService')}</p>
		{:else}
			<div class="mt-3 grid gap-3 sm:max-w-xs">
				<Field.Field>
					<Field.FieldLabel for="au-mode">{t('update.auto.mode')}</Field.FieldLabel>
					<OptionSelect
						id="au-mode"
						class="w-full"
						value={mode}
						onValueChange={(v) => (mode = v)}
						options={[
							{ value: 'notify', label: t('update.auto.notify') },
							{ value: 'auto', label: t('update.auto.install') }
						]}
					/>
				</Field.Field>
			</div>
			{#if mode === 'auto'}
				<div class="mt-3">
					{#key version}
						<SchedulePicker id="au" bind:value={schedule} bind:ready {choices} />
					{/key}
				</div>
			{/if}
			{#if mode === 'auto'}<p class="mt-2 text-xs text-muted-foreground">{t('update.auto.help')}</p>{/if}
			<p class="mt-2 text-xs text-muted-foreground">
				{#if s.mode === 'auto'}
					<span class="block">{t('update.auto.current', { schedule: describeSchedule(cronOf(s)) })}{#if s.next}{' · ' + t('update.auto.next', { when: relTime(s.next) })}{/if}</span>
				{/if}
				{#if s.source === 'config'}<span class="block">{t('update.auto.fromConfig')}</span>{/if}
			</p>
			{#if error}<p class="mt-2 text-[13px] text-destructive" role="alert">{error}</p>{/if}
			<div class="mt-3 flex justify-end">
				<Button type="submit" size="sm" variant="outline" disabled={!changed || (mode === 'auto' && !ready) || saving}>{t('Save')}</Button>
			</div>
		{/if}

		<div class="mt-3 text-[13px]">
			<div class="text-xs text-muted-foreground">{t('update.auto.last')}</div>
			{#if !s.last}
				<p class="text-muted-foreground">{t('update.auto.none')}</p>
			{:else if s.last.outcome === 'ok'}
				<p>{t('update.auto.ok', { version: s.last.version, when: relTime(s.last.endedAt || s.last.at) })}</p>
			{:else if s.last.outcome === 'pending'}
				<p>{t('update.auto.pending', { version: s.last.version, when: relTime(s.last.at) })}</p>
			{:else}
				<div class="mt-1 rounded-lg border border-destructive/40 bg-destructive/5 p-3" role="alert">
					<p class="font-medium">{t('update.auto.failed', { version: s.last.version, when: relTime(s.last.endedAt || s.last.at) })}</p>
					{#if s.last.rolledBack}<p class="mt-1 text-muted-foreground">{t('update.auto.rolledBack')}</p>{/if}
					{#if s.last.error}<p class="mt-1 font-mono text-xs break-words text-muted-foreground">{s.last.error}</p>{/if}
				</div>
			{/if}
		</div>
	</form>
{/if}
