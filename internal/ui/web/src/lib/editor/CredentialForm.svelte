<script lang="ts">
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import SearchSelect from '#lib/components/SearchSelect.svelte';
	import * as Field from '#lib/components/ui/field/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { ShieldCheck } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { session, wsPath, can } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import type { Credential, OAuthStatus } from '#lib/types.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Copy, Link2, Unlink } from '@lucide/svelte';
	import ParamField from './ParamField.svelte';
	import { Trial } from '#lib/connections/trial.svelte.js';
	import TrialResult from '#lib/connections/TrialResult.svelte';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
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
			const res = await api.get<{ fields: Record<string, unknown>; oauth?: OAuthStatus }>(wsPath(`/credentials/${edit.id}`));
			data = res.fields ?? {};
			account = res.oauth ?? null;
		} catch (err) {
			error = err instanceof ApiError ? err.message : t('error.generic');
		} finally {
			loading = false;
		}
	});
	let error = $state('');
	// What is typed is tried as it is, before it is saved.
	const trial = new Trial();
	function test() {
		error = '';
		void trial.run(edit?.id ?? '', edit ? { data } : { type: selType, data });
	}

	const ct = $derived(session.credentialTypes.find((c) => c.name === selType));
	function restart() {
		data = {};
		error = '';
		trial.clear();
	}
	const choices = $derived(
		types?.length
			? session.credentialTypes.filter((c) => types.includes(c.name))
			: session.credentialTypes
	);

	/** What also finds a type: what it asks for, and the steps that use it. */
	const wordsFor = (c: (typeof choices)[number]) => [
		...c.fields.map((f) => f.label),
		...session.nodeTypes.filter((n) => n.credentials?.includes(c.name)).map((n) => n.displayName)
	];

	// Connections that sign in to an account: after saving, the person is
	// sent to the service to give access and comes back to Connections. An
	// editor may save one, and somebody who manages connections signs in.
	const mayConnect = $derived(can('credentials'));
	let account = $state<OAuthStatus | null>(null);
	const callback = `${location.origin}/api/v1/oauth/callback`;
	async function authorize(id: string) {
		const res = await api.post<{ url: string }>(wsPath(`/credentials/${id}/oauth/start`), { origin: location.origin });
		location.href = res.url;
	}
	async function disconnect() {
		if (!edit) return;
		await api.del(wsPath(`/credentials/${edit.id}/oauth`));
		account = { connected: false, renews: false };
		toast.success(t('Account disconnected'));
	}
	async function copyCallback() {
		await navigator.clipboard.writeText(callback);
		toast.success(t('Copied'));
	}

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
			if (ct?.oauth && mayConnect && (!edit || (e.submitter as HTMLElement | null)?.dataset.connect)) {
				await authorize(edit?.id ?? c.id);
				return; // the browser is leaving for the service
			}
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
<form class="flex min-h-0 flex-col gap-4" onsubmit={save} oninput={() => trial.clear()}>
	<div class="-mx-1 grid min-h-0 grid-cols-[minmax(0,1fr)] gap-4 overflow-y-auto px-1 pb-1">
		{#if !edit && !type && choices.length > 1}
			<Field.Field>
				<Field.FieldLabel for="ct">{t('Type')}</Field.FieldLabel>
				{#if choices.length > 8}
					<SearchSelect
						id="ct"
						bind:value={selType}
						options={choices.map((c) => ({ value: c.name, label: c.displayName, keywords: wordsFor(c) })).sort((a, b) => a.label.localeCompare(b.label))}
						onValueChange={restart}
					/>
				{:else}
					<OptionSelect
						id="ct"
						bind:value={selType}
						options={choices.map((c) => ({ value: c.name, label: c.displayName }))}
						onValueChange={restart}
					/>
				{/if}
				{#if !types?.length && session.modules.some((m) => m.included && !m.installed)}
					<Field.FieldDescription>{t('cred.modules')}</Field.FieldDescription>
				{/if}
			</Field.Field>
		{/if}
		<Field.Field>
			<Field.FieldLabel for="cn">{t('Name')}</Field.FieldLabel>
			<Input id="cn" placeholder={ct?.displayName} bind:value={credName} />
		</Field.Field>
		{#if !loading}
			{#each ct?.fields ?? [] as f (selType + f.name)}
				<ParamField spec={f} value={data[f.name] ?? (edit ? undefined : f.default)} onchange={(v) => { data[f.name] = v; trial.clear(); }} />
			{/each}
		{/if}
		{#if ct?.oauth}
			<div class="grid grid-cols-[minmax(0,1fr)] gap-2 rounded-lg border bg-muted/40 p-3 text-sm">
				<div class="flex items-center justify-between gap-2">
					<span class="font-medium">{t('Account')}</span>
					{#if edit}
						<Badge variant={account?.connected ? 'secondary' : 'outline'}>
							{account?.connected ? t('Connected') : t('Not connected')}
						</Badge>
					{/if}
				</div>
				{#if account?.connected && account.connectedAt}
					<p class="text-xs text-muted-foreground">
						{t('oauth.since', { when: relTime(account.connectedAt) })}
						{account.renews ? t('oauth.renews') : t('oauth.noRenew')}
					</p>
				{/if}
				{#if account?.ended}<p class="text-xs text-destructive">{t('oauth.ended')}</p>{/if}
				<p class="text-xs text-pretty text-muted-foreground">{t('oauth.callback')}</p>
				<div class="flex items-center gap-2">
					<code class="min-w-0 flex-1 truncate rounded-md border bg-background px-2 py-1.5 font-mono text-xs">{callback}</code>
					<Button variant="outline" size="icon-sm" class="max-sm:size-10" type="button" onclick={copyCallback} aria-label={t('Copy')}><Copy /></Button>
				</div>
				{#if ct.oauth.help}<p class="text-xs text-pretty text-muted-foreground">{ct.oauth.help}</p>{/if}
				{#if !mayConnect}<p class="text-xs text-pretty">{t('oauth.askAdmin')}</p>{/if}
				{#if edit && account?.connected}
					<div><Button variant="ghost" size="sm" class="max-sm:h-10" type="button" onclick={disconnect}><Unlink data-icon="inline-start" />{t('Disconnect account')}</Button></div>
				{/if}
			</div>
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
	<TrialResult {trial} />
	<div class="flex justify-end gap-2">
		{#if ct?.tests}
			<Button variant="outline" type="button" class="mr-auto max-sm:h-10" disabled={trial.busy || busy || loading} onclick={test}>
				{#if trial.busy}<Spinner data-icon="inline-start" />{/if}{t('Test')}
			</Button>
		{/if}
		{#if oncancel}<Button variant="ghost" type="button" class="max-sm:h-10" onclick={oncancel}>
				{t('Cancel')}
			</Button>{/if}
		{#if ct?.oauth && mayConnect && edit}
			<Button type="submit" variant="outline" class="max-sm:h-10" disabled={busy || loading}>{t('Save')}</Button>
			<Button type="submit" data-connect="1" class="max-sm:h-10" disabled={busy || loading}>
				<Link2 data-icon="inline-start" />{account?.connected || account?.ended ? t('Connect again') : t('Connect account')}
			</Button>
		{:else if ct?.oauth && mayConnect}
			<Button type="submit" class="max-sm:h-10" disabled={busy || loading}><Link2 data-icon="inline-start" />{t('Save and connect account')}</Button>
		{:else}
			<Button type="submit" class="max-sm:h-10" disabled={busy || loading}>{t('Save')}</Button>
		{/if}
	</div>
</form>
