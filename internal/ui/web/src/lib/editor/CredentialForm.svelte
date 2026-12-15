<script lang="ts">
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import * as Field from '#lib/components/ui/field/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { ShieldCheck } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { session, wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import type { Credential } from '#lib/types.js';
	import ParamField from './ParamField.svelte';
	import { onMount } from 'svelte';

	let {
		type = '',
		types,
		name = '',
		note = true,
		edit,
		oncreated,
		oncancel
	}: {
		type?: string;
		types?: string[];
		name?: string;
		/** note shows the line saying values are encrypted (off when a dialog says it). */
		note?: boolean;
		/** edit changes this connection instead of creating one; its type stays. */
		edit?: Credential;
		oncreated: (c: Credential) => void;
		oncancel?: () => void;
	} = $props();

	// svelte-ignore state_referenced_locally
	let selType = $state(edit?.type || type || types?.[0] || session.credentialTypes[0]?.name || '');
	// svelte-ignore state_referenced_locally
	let credName = $state(edit?.name ?? name);
	let data = $state<Record<string, unknown>>({});
	let busy = $state(false);
	// What is saved comes filled in; secrets come as a mask, and a mask sent
	// back means "keep what is there".
	// svelte-ignore state_referenced_locally
	let loading = $state(!!edit);
	onMount(async () => {
		if (!edit) return;
		try {
			const res = await api.get<{ fields: Record<string, unknown> }>(wsPath(`/credentials/${edit.id}`));
			data = res.fields ?? {};
		} catch (err) {
			error = err instanceof ApiError ? err.message : t('error.generic');
		} finally {
			loading = false;
		}
	});
	let error = $state('');

	const ct = $derived(session.credentialTypes.find((c) => c.name === selType));
	const choices = $derived(
		types?.length
			? session.credentialTypes.filter((c) => types.includes(c.name))
			: session.credentialTypes
	);

	async function save(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			const c = edit
				? await api.patch<Credential>(wsPath(`/credentials/${edit.id}`), { name: credName || edit.name, data })
				: await api.post<Credential>(wsPath('/credentials'), {
						type: selType,
						name: credName || ct?.displayName,
						data
					});
			toast.success(t('Saved'));
			oncreated(c);
		} catch (err) {
			error = err instanceof ApiError ? err.message : t('error.generic');
		} finally {
			busy = false;
		}
	}
</script>

<!-- Inside a height-limited container (a dialog) only the fields scroll;
     the buttons stay in view. -->
<form class="flex min-h-0 flex-col gap-4" onsubmit={save}>
	<div class="-mx-1 grid min-h-0 gap-4 overflow-y-auto px-1 pb-1">
		{#if !edit && !type && choices.length > 1}
			<Field.Field>
				<Field.FieldLabel for="ct">{t('Type')}</Field.FieldLabel>
				<OptionSelect
					id="ct"
					bind:value={selType}
					options={choices.map((c) => ({ value: c.name, label: c.displayName }))}
					onValueChange={() => (data = {})}
				/>
			</Field.Field>
		{/if}
		<Field.Field>
			<Field.FieldLabel for="cn">{t('Name')}</Field.FieldLabel>
			<Input id="cn" placeholder={ct?.displayName} bind:value={credName} />
		</Field.Field>
		{#if !loading}
			{#each ct?.fields ?? [] as f (selType + f.name)}
				<ParamField spec={f} value={data[f.name] ?? (edit ? undefined : f.default)} onchange={(v) => (data[f.name] = v)} />
			{/each}
		{/if}
		{#if edit && ct?.fields?.some((f) => f.secret)}
			<p class="text-xs text-muted-foreground">{t('cred.edit.secrets')}</p>
		{/if}
		{#if note}
			<p class="flex items-center gap-1.5 text-xs text-muted-foreground">
				<ShieldCheck class="size-3.5" />{t('cred.secure')}
			</p>
		{/if}
	</div>
	{#if error}<p class="text-sm text-destructive" role="alert">{error}</p>{/if}
	<div class="flex justify-end gap-2">
		{#if oncancel}<Button variant="ghost" type="button" onclick={oncancel}>
				{t('Cancel')}
			</Button>{/if}
		<Button type="submit" disabled={busy || loading}>{t('Save')}</Button>
	</div>
</form>
