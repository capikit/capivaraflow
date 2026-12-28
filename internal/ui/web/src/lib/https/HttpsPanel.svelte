<script lang="ts">
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { ShieldCheck, ShieldAlert, ExternalLink, RefreshCw, TriangleAlert } from '@lucide/svelte';
	import { api, ApiError } from '#lib/api.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import CommandLine from '#lib/components/CommandLine.svelte';

	// HTTPS on a private network (administrators): a name at a DNS service
	// pointed at this server, with a certificate proved through DNS.
	type Status = {
		enabled: boolean; provider?: string; domain?: string; ip?: string; autoIp?: boolean;
		state: 'off' | 'pending' | 'issued' | 'error'; error?: string; nextTry?: string; notAfter?: string; issuer?: string;
		resolves?: boolean; urls?: string[]; closed?: 'ports' | 'address'; detected?: string;
	};

	let s = $state<Status | null>(null);
	let failed = $state(false);
	let editing = $state(false);
	let saving = $state(false);
	let form = $state({ provider: 'duckdns', domain: '', token: '', ip: '' });
	let timer: ReturnType<typeof setTimeout> | undefined;

	// The certificate is requested in the background; while it is, the
	// status is read again every few seconds.
	async function load() {
		clearTimeout(timer);
		try {
			const was = s?.state;
			s = await api.get<Status>('/https');
			if (s.state === 'pending') timer = setTimeout(load, 4000);
			else if (was === 'pending' && s.state === 'issued') toast.success(t('https.ready'));
		} catch {
			failed = true;
		}
	}
	onMount(() => {
		load();
		return () => clearTimeout(timer);
	});

	function edit() {
		form = { provider: s?.provider || 'duckdns', domain: s?.domain ?? '', token: '', ip: s?.autoIp ? '' : (s?.ip ?? '') };
		editing = true;
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		saving = true;
		try {
			s = await api.put<Status>('/https', form);
			editing = false;
			form.token = '';
			timer = setTimeout(load, 3000);
		} catch (err) {
			toast.error(err instanceof ApiError ? err.message : t('error.generic'));
		} finally {
			saving = false;
		}
	}

	async function renew() {
		try {
			s = await api.post<Status>('/https/renew');
			timer = setTimeout(load, 3000);
			toast.success(t('https.renewing'));
		} catch (err) {
			toast.error(err instanceof ApiError ? err.message : t('error.generic'));
		}
	}

	async function turnOff() {
		if (!(await confirmAction({ title: t('https.off.title'), body: t('https.off.body', { name: s?.domain ?? '' }), action: t('Turn off'), destructive: true }))) return;
		try {
			s = await api.del<Status>('/https');
			editing = false;
		} catch (err) {
			toast.error(err instanceof ApiError ? err.message : t('error.generic'));
		}
	}

	const suffix = $derived(form.provider === 'duckdns' ? '.duckdns.org' : '');
	const keepsToken = $derived(!!s?.enabled && s.provider === form.provider);
</script>

<div class="rounded-xl border bg-card p-4">
	{#if failed}
		<p class="text-sm text-muted-foreground">{t('https.unavailable')}</p>
	{:else if !s}
		<Spinner />
	{:else}
		{#if s.enabled && !editing}
			<div class="flex flex-wrap items-start gap-3">
				<div class="flex min-w-60 flex-1 items-start gap-3">
					{#if s.state === 'issued'}
						<ShieldCheck class="mt-0.5 size-5 shrink-0 text-primary" />
					{:else if s.state === 'error'}
						<ShieldAlert class="mt-0.5 size-5 shrink-0 text-destructive" />
					{:else}
						<Spinner class="mt-0.5 size-5 shrink-0" />
					{/if}
					<div class="min-w-0">
						<p class="truncate font-mono text-sm font-medium">{s.domain}</p>
						<p class="text-[13px] text-muted-foreground" role="status">
							{#if s.state === 'issued'}
								{t('https.state.issued', { issuer: s.issuer || 'CA', when: s.notAfter ? new Date(s.notAfter).toLocaleDateString() : '' })}
							{:else if s.state === 'error'}
								<span class="text-destructive">{t('https.state.error', { error: s.error ?? '' })}</span>
								{#if s.nextTry}{t('https.nextTry', { when: relTime(s.nextTry) })}{/if}
							{:else}
								{t('https.state.pending')}
							{/if}
						</p>
						<p class="text-[13px] text-muted-foreground">
							{s.autoIp ? t('https.points.auto', { ip: s.ip ?? '' }) : t('https.points', { ip: s.ip ?? '' })}
						</p>
					</div>
				</div>
				<div class="flex flex-wrap gap-2">
					<Button size="sm" variant="outline" onclick={renew} disabled={s.state === 'pending'}>
						<RefreshCw data-icon="inline-start" />{t('https.renew')}
					</Button>
					<Button size="sm" variant="outline" onclick={edit}>{t('Change')}</Button>
					<Button size="sm" variant="ghost" class="text-destructive" onclick={turnOff}>{t('Turn off')}</Button>
				</div>
			</div>
			{#if s.state === 'issued' && s.error}
				<p class="mt-3 text-[13px] text-warning">{t('https.renew.failed', { error: s.error })}</p>
			{/if}
			{#if s.closed}
				<Alert.Root class="mt-4">
					<TriangleAlert />
					<Alert.Title>{t('https.closed.title')}</Alert.Title>
					<Alert.Description class="w-full min-w-0">
						<p>{t(`https.closed.${s.closed}`)}</p>
						<CommandLine command={s.closed === 'ports' ? 'sudo capi local install --public-ports' : 'address: 0.0.0.0'} />
					</Alert.Description>
				</Alert.Root>
			{/if}
			{#if s.state === 'issued'}
				{#if s.urls?.length}
					<ul class="mt-4 flex flex-col gap-1.5">
						{#each s.urls as u (u)}
							<li>
								<a href={u} target="_blank" rel="noreferrer" class="inline-flex max-w-full items-center gap-1.5 font-mono text-[13px] text-primary underline-offset-4 hover:underline">
									<span class="truncate">{u}</span><ExternalLink class="size-3.5 shrink-0" />
								</a>
							</li>
						{/each}
					</ul>
				{/if}
				<p class={['text-[13px] text-muted-foreground', s.closed ? 'mt-4' : 'mt-2']}>{t('https.sub', { name: s.domain ?? '' })}</p>
			{/if}
			{#if s.resolves === false}
				<Alert.Root class="mt-4">
					<TriangleAlert />
					<Alert.Title>{t('https.rebind.title')}</Alert.Title>
					<Alert.Description>{t('https.rebind.body', { name: s.domain ?? '', ip: s.ip ?? '' })}</Alert.Description>
				</Alert.Root>
			{/if}
		{:else}
			{#if !s.enabled}
				<ol class="mb-4 list-decimal space-y-1 pl-5 text-[13px] text-muted-foreground">
					<li>{t('https.step.account')} <a href="https://www.duckdns.org" target="_blank" rel="noreferrer" class="text-primary underline-offset-4 hover:underline">duckdns.org</a></li>
					<li>{t('https.step.name')}</li>
					<li>{t('https.step.paste')}</li>
				</ol>
			{/if}
			<form class="grid gap-4 sm:grid-cols-2" onsubmit={save}>
				<Field.Field>
					<Field.FieldLabel for="https-provider">{t('DNS service')}</Field.FieldLabel>
					<OptionSelect
						id="https-provider"
						value={form.provider}
						onValueChange={(v) => (form.provider = v)}
						options={[
							{ value: 'duckdns', label: t('https.provider.duckdns') },
							{ value: 'desec', label: t('https.provider.desec') }
						]}
					/>
				</Field.Field>
				<Field.Field>
					<Field.FieldLabel for="https-name">{t('Name')}</Field.FieldLabel>
					<div class="flex items-center gap-2">
						<Input id="https-name" bind:value={form.domain} required autocomplete="off" spellcheck="false"
							placeholder={form.provider === 'duckdns' ? 'my-home' : 'home.example.com'} />
						{#if suffix && !form.domain.includes('.')}<span class="shrink-0 font-mono text-[13px] text-muted-foreground">{suffix}</span>{/if}
					</div>
				</Field.Field>
				<Field.Field>
					<Field.FieldLabel for="https-token">{t('Token')}</Field.FieldLabel>
					<Input id="https-token" type="password" bind:value={form.token} required={!keepsToken} autocomplete="off"
						placeholder={keepsToken ? t('https.token.keep') : ''} />
					<Field.FieldDescription>{t('https.token.help')}</Field.FieldDescription>
				</Field.Field>
				<Field.Field>
					<Field.FieldLabel for="https-ip">{t('https.ip')}</Field.FieldLabel>
					<Input id="https-ip" bind:value={form.ip} autocomplete="off" inputmode="decimal" placeholder={s.detected || '192.168.0.10'} />
					<Field.FieldDescription>{t('https.ip.help', { ip: s.detected || '?' })}</Field.FieldDescription>
				</Field.Field>
				<div class="flex flex-wrap items-center gap-2 sm:col-span-2">
					<Button type="submit" size="sm" disabled={saving}>
						{#if saving}<Spinner />{/if}{s.enabled ? t('Save') : t('https.turnOn')}
					</Button>
					{#if s.enabled}<Button type="button" size="sm" variant="ghost" onclick={() => (editing = false)}>{t('Cancel')}</Button>{/if}
					<p class="min-w-60 flex-1 text-[13px] text-muted-foreground">{t('https.note')}</p>
				</div>
			</form>
		{/if}
	{/if}
</div>
