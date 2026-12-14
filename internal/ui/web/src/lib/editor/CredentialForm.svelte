<script lang="ts">
	import * as Field from '#lib/components/ui/field/index.js';
	import * as NativeSelect from '#lib/components/ui/native-select/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { ShieldCheck } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { session, wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import type { Credential } from '#lib/types.js';
	import ParamField from './ParamField.svelte';

	let {
		type = '',
		types,
		name = '',
		oncreated,
		oncancel
	}: { type?: string; types?: string[]; name?: string; oncreated: (c: Credential) => void; oncancel?: () => void } = $props();

	// svelte-ignore state_referenced_locally
	let selType = $state(type || types?.[0] || session.credentialTypes[0]?.name || '');
	// svelte-ignore state_referenced_locally
	let credName = $state(name);
	let data = $state<Record<string, unknown>>({});
	let busy = $state(false);
	let error = $state('');

	const ct = $derived(session.credentialTypes.find((c) => c.name === selType));
	const choices = $derived(types?.length ? session.credentialTypes.filter((c) => types.includes(c.name)) : session.credentialTypes);

	async function save(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			const c = await api.post<Credential>(wsPath('/credentials'), { type: selType, name: credName || ct?.displayName, data });
			toast.success(t('Saved'));
			oncreated(c);
		} catch (err) {
			error = err instanceof ApiError ? err.message : t('error.generic');
		} finally {
			busy = false;
		}
	}
</script>

<form class="grid gap-4" onsubmit={save}>
	{#if !type && choices.length > 1}
		<Field.Field>
			<Field.FieldLabel for="ct">{t('Type')}</Field.FieldLabel>
			<NativeSelect.Root id="ct" class="w-full" bind:value={selType} onchange={() => (data = {})}>
				{#each choices as c}<NativeSelect.Option value={c.name}>{c.displayName}</NativeSelect.Option>{/each}
			</NativeSelect.Root>
		</Field.Field>
	{/if}
	<Field.Field>
		<Field.FieldLabel for="cn">{t('Name')}</Field.FieldLabel>
		<Input id="cn" placeholder={ct?.displayName} bind:value={credName} />
	</Field.Field>
	{#each ct?.fields ?? [] as f (selType + f.name)}
		<ParamField spec={f} value={data[f.name] ?? f.default} onchange={(v) => (data[f.name] = v)} />
	{/each}
	<p class="flex items-center gap-1.5 text-xs text-muted-foreground"><ShieldCheck class="size-3.5" />{t('cred.secure')}</p>
	{#if error}<p class="text-sm text-destructive" role="alert">{error}</p>{/if}
	<div class="flex justify-end gap-2">
		{#if oncancel}<Button variant="ghost" type="button" onclick={oncancel}>{t('Cancel')}</Button>{/if}
		<Button type="submit" disabled={busy}>{t('Save')}</Button>
	</div>
</form>
