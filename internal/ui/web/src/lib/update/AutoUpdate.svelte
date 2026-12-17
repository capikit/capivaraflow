<script lang="ts">
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';

	// Only notify, or install new releases on their own at a time of day. The
	// server decides once a minute; this shows the choice, the next planned
	// check and how the last automatic attempt ended.
	interface Attempt {
		version: string; from: string; at: string; outcome: 'pending' | 'ok' | 'failed';
		error?: string; rolledBack?: boolean; endedAt?: string;
	}
	interface AutoStatus {
		mode: 'notify' | 'auto'; at: string; source: 'panel' | 'config';
		available: boolean; unavailable?: 'no-service' | 'checks-off'; next?: string; last?: Attempt;
	}

	let s = $state<AutoStatus | null>(null);
	let mode = $state('notify');
	let at = $state('04:00');
	let saving = $state(false);
	let error = $state('');

	function take(out: AutoStatus) {
		s = out;
		mode = out.mode;
		at = out.at;
	}

	onMount(async () => {
		try {
			take(await api.get<AutoStatus>('/update/auto'));
		} catch {
			s = null;
		}
	});

	const changed = $derived(!!s && (mode !== s.mode || at !== s.at));

	async function save(e: Event) {
		e.preventDefault();
		saving = true;
		error = '';
		try {
			take(await api.put<AutoStatus>('/update/auto', { mode, at }));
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
			<div class="mt-3 grid gap-3 sm:grid-cols-2">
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
				{#if mode === 'auto'}
					<Field.Field>
						<Field.FieldLabel for="au-at">{t('update.auto.at')}</Field.FieldLabel>
						<Input id="au-at" type="time" bind:value={at} required />
					</Field.Field>
				{/if}
			</div>
			{#if mode === 'auto'}<p class="mt-2 text-xs text-muted-foreground">{t('update.auto.help')}</p>{/if}
			<p class="mt-2 text-xs text-muted-foreground">
				{#if s.mode === 'auto' && s.next}{t('update.auto.next', { when: relTime(s.next) })}{/if}
				{#if s.source === 'config'}<span class="block">{t('update.auto.fromConfig')}</span>{/if}
			</p>
			{#if error}<p class="mt-2 text-[13px] text-destructive" role="alert">{error}</p>{/if}
			<div class="mt-3 flex justify-end">
				<Button type="submit" size="sm" variant="outline" disabled={!changed || saving}>{t('Save')}</Button>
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
