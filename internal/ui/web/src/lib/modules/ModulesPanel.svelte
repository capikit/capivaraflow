<script lang="ts">
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { Trash2, Globe, KeyRound, RefreshCw, Search, ShieldAlert, Undo2 } from '@lucide/svelte';
	import { api, ApiError } from '#lib/api.js';
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import { fit } from './find.js';
	import { i18n, t, tn } from '#lib/i18n/index.svelte.js';
	import { said } from '#lib/i18n/said.js';
	import { installOfficial, loadCatalog, session } from '#lib/session.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import type { ModuleInfo } from '#lib/types.js';
	import StepIcon from '#lib/components/StepIcon.svelte';
	import Tip from '#lib/components/Tip.svelte';

	const mods = $derived(session.modules);
	let allowed = $state(false);
	let problem = $state('');
	const known = $derived(mods.some((m) => m.included));
	let query = $state('');
	let source = $state('');
	let busy = $state(false);
	// The module being looked at before it is installed.
	let seen = $state<ModuleInfo | null>(null);
	let understood = $state(false);

	const official = $derived(
		mods
			.filter((m) => m.included)
			.map((m) => ({ m, fit: fit(m, tn(m.description ?? ''), query) }))
			.filter((x) => x.fit > 0)
			.sort((a, b) => b.fit - a.fit)
			.map((x) => x.m)
	);
	const community = $derived(mods.filter((m) => !m.included));

	onMount(async () => {
		await options();
	});

	async function options() {
		const o = await api.get<{ community: boolean; problem?: string }>('/modules/options');
		allowed = o.community;
		problem = o.problem ?? '';
	}

	// Looking up the list, now and not when the server next would.
	let looking = $state(false);
	async function refresh() {
		looking = true;
		try {
			await api.post('/modules/refresh', {});
			toast.success(t('module.refreshed'));
		} catch (err) {
			failed(err);
		} finally {
			await Promise.all([options(), loadCatalog()]).catch(failed);
			looking = false;
		}
	}

	async function back(m: ModuleInfo) {
		const to = { name: m.name, version: m.previous ?? '' };
		if (
			!(await confirmAction({
				title: t('module.back.confirm', to),
				body: t('module.back.body'),
				action: t('module.back', to)
			}))
		)
			return;
		adding = m.module;
		try {
			const now = await api.post<ModuleInfo>(`/modules/${m.module}/rollback`, {});
			await loadCatalog();
			toast.success(t('module.installed', { name: now.name, version: now.version }));
		} catch (err) {
			failed(err);
		} finally {
			adding = '';
		}
	}

	const failed = (err: unknown) =>
		toast.error(err instanceof ApiError ? err.message : t('error.generic'));

	async function allow(on: boolean) {
		if (
			on &&
			!(await confirmAction({
				title: t('module.allow.confirm'),
				body: t('module.allow.body'),
				action: t('module.allow.action')
			}))
		) {
			allowed = false;
			return;
		}
		try {
			allowed = (await api.put<{ community: boolean }>('/modules/options', { community: on }))
				.community;
		} catch (err) {
			allowed = !on;
			failed(err);
		}
	}

	async function look(e: SubmitEvent) {
		e.preventDefault();
		if (!source.trim()) return;
		busy = true;
		try {
			understood = false;
			seen = await api.post<ModuleInfo>('/modules/preview', { source: source.trim() });
		} catch (err) {
			failed(err);
		} finally {
			busy = false;
		}
	}

	async function install() {
		if (!seen) return;
		busy = true;
		try {
			const m = await api.post<ModuleInfo>('/modules', { source: seen.source, digest: seen.digest });
			toast.success(t('module.installed', { name: m.name, version: m.version }));
			seen = null;
			source = '';
			await loadCatalog();
		} catch (err) {
			failed(err);
		} finally {
			busy = false;
		}
	}

	// The official module being installed.
	let adding = $state('');
	async function add(m: ModuleInfo) {
		adding = m.module;
		try {
			await installOfficial(m);
			toast.success(t('module.ready', { name: m.name }));
		} catch (err) {
			failed(err);
		} finally {
			adding = '';
		}
	}

	async function remove(m: ModuleInfo) {
		if (
			!(await confirmAction({
				title: t('module.remove.confirm', { name: m.name }),
				body: t(m.included ? 'module.remove.official' : 'module.remove.body'),
				action: t('Remove'),
				destructive: true
			}))
		)
			return;
		try {
			await api.del(`/modules/${m.module}`);
			await loadCatalog();
		} catch (err) {
			failed(err);
		}
	}

	const asType = (m: ModuleInfo) => ({
		type: m.module,
		icon: m.icon || 'puzzle',
		logo: m.logo,
		logoDark: m.logoDark,
		brand: m.brand,
		params: []
	});
</script>

{#snippet hosts(m: ModuleInfo)}
	{#each m.hosts as h (h)}<code class="rounded bg-muted px-1 break-all">{h}</code>{/each}
	{#if m.ownServer}<span>{t('module.ownServer')}</span>{/if}
{/snippet}

{#snippet removeButton(m: ModuleInfo)}
	{#if m.previous}
		<Tip text={t('module.back', { version: m.previous })}>
			{#snippet trigger(props)}
				<Button {...props} variant="ghost" size="icon-sm" disabled={!!adding} aria-label={t('module.back.name', { name: m.name, version: m.previous ?? '' })} onclick={() => back(m)}><Undo2 /></Button>
			{/snippet}
		</Tip>
	{/if}
	<Tip text={t('Remove')}>
		{#snippet trigger(props)}
			<Button {...props} variant="ghost" size="icon-sm" aria-label={t('module.remove.name', { name: m.name })} onclick={() => remove(m)}><Trash2 /></Button>
		{/snippet}
	</Tip>
{/snippet}

<div class="flex flex-col gap-8">
	<div class="flex flex-col gap-3">
		<div class="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
			<div class="min-w-0 flex-1 basis-60">
				<h4 class="text-sm font-medium">{t('module.official')}</h4>
				<p class="text-[13px] text-muted-foreground">{t('module.official.body')}</p>
			</div>
			{#if session.user?.isAdmin}
				<Button variant="outline" size="sm" disabled={looking} onclick={refresh}>
					{#if looking}<Spinner />{:else}<RefreshCw data-icon="inline-start" />{/if}{t('module.refresh')}
				</Button>
			{/if}
		</div>
		{#if problem}
			<Alert.Root>
				<ShieldAlert />
				<Alert.Title>{t('module.problem')}</Alert.Title>
				<Alert.Description>
					<p>{t('module.problem.body')}</p>
					<p class="font-mono text-xs break-all">{problem}</p>
				</Alert.Description>
			</Alert.Root>
		{/if}
		<div class="relative">
			<Search class="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
			<Input class="pl-9" placeholder={t('module.search')} aria-label={t('module.search')} bind:value={query} />
		</div>
		<ul class="max-h-96 overflow-y-auto rounded-xl border bg-card p-2">
			{#each official as m (m.module)}
				<li class="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg px-2 py-2">
					<StepIcon type={asType(m)} class="size-5 shrink-0 text-muted-foreground" />
					<div class="min-w-0 flex-1 basis-40">
						<div class="flex flex-wrap items-baseline gap-x-2 text-sm font-medium">
							<span>{m.name}</span>
							{#if m.installed}<span class="font-mono text-xs font-normal text-muted-foreground">{m.version}</span>{/if}
						</div>
						<p class="text-[13px] {m.error ? 'text-destructive' : 'text-muted-foreground'}">
							{m.error ? said(m.error, '', i18n.locale) : tn(m.description ?? '')}
						</p>
					</div>
					{#if m.installed}
						<div class="ml-auto flex shrink-0 items-center gap-1">
							{#if m.update && session.user?.isAdmin}
								<Button variant="outline" size="sm" disabled={!!adding} aria-label={t('module.update.name', { name: m.name, version: m.update })} onclick={() => add(m)}>
									{#if adding === m.module}<Spinner />{/if}{t('module.update', { version: m.update })}
								</Button>
							{:else}
								<Badge variant="secondary">{t('module.on')}</Badge>
							{/if}
							{#if session.user?.isAdmin}{@render removeButton(m)}{/if}
						</div>
					{:else if m.needs}
						<span class="text-[13px] text-muted-foreground">{t('module.needs', { version: m.needs })}</span>
					{:else if session.user?.isAdmin && !m.error}
						<Button variant="outline" size="sm" disabled={!!adding} aria-label={t('steps.module.install', { name: m.name })} onclick={() => add(m)}>
							{#if adding === m.module}<Spinner />{/if}{t('module.install')}
						</Button>
					{/if}
				</li>
			{:else}
				<li class="px-2 py-3 text-sm text-muted-foreground">{t(known ? 'steps.none' : 'module.none')}</li>
			{/each}
		</ul>
	</div>

	<div class="flex flex-col gap-3">
		<div class="flex items-start justify-between gap-4">
			<div>
				<Label for="community-modules" class="text-sm font-medium">{t('module.community')}</Label>
				<p class="mt-1 text-[13px] text-muted-foreground">{t('module.community.body')}</p>
			</div>
			{#if session.user?.isAdmin}
				<Switch id="community-modules" bind:checked={() => allowed, (v) => allow(v)} />
			{/if}
		</div>
		{#if community.length}
			<ul class="divide-y rounded-xl border bg-card">
				{#each community as m (m.module)}
					<li class="flex items-start gap-3 px-4 py-3 text-sm">
						<StepIcon type={asType(m)} class="mt-0.5 size-5 shrink-0 text-muted-foreground" />
						<div class="min-w-0 flex-1">
							<div class="flex flex-wrap items-center gap-x-2">
								<span class="font-medium">{m.name}</span>
								{#if m.version}<span class="font-mono text-xs text-muted-foreground">{m.version}</span>{/if}
								<Badge variant="outline">{t('module.badge')}</Badge>
							</div>
							{#if m.error}
								<p class="text-[13px] break-words text-destructive">{said(m.error, '', i18n.locale)}</p>
							{:else}
								{#if m.description}<p class="text-[13px] text-muted-foreground">{tn(m.description)}</p>{/if}
								<p class="mt-1 flex flex-wrap items-center gap-1 text-xs text-muted-foreground">
									<Globe class="size-3" />{@render hosts(m)}
								</p>
								{#if m.source}<p class="mt-1 font-mono text-xs break-all text-muted-foreground">{m.source}</p>{/if}
							{/if}
						</div>
						{#if session.user?.isAdmin}
							{@render removeButton(m)}
						{/if}
					</li>
				{/each}
			</ul>
		{/if}
		{#if allowed && session.user?.isAdmin}
			<form class="flex flex-col gap-2 sm:flex-row" onsubmit={look}>
				<Input class="flex-1 font-mono text-sm" placeholder="github.com/owner/repo" bind:value={source} aria-label={t('module.source')} />
				<Button type="submit" variant="outline" disabled={busy || !source.trim()}>
					{#if busy && !seen}<Spinner />{:else}<Search data-icon="inline-start" />{/if}{t('module.look')}
				</Button>
			</form>
			<p class="text-xs text-muted-foreground">{t('module.hint')}</p>
		{/if}
	</div>
</div>

<Dialog.Root bind:open={() => !!seen, (v) => { if (!v) seen = null; }}>
	<Dialog.Content class="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
		{#if seen}
			<Dialog.Header>
				<Dialog.Title>{t('module.install.title', { name: seen.name })}</Dialog.Title>
				<Dialog.Description>{seen.descriptions?.[i18n.locale] ?? seen.description}</Dialog.Description>
			</Dialog.Header>
			<Alert.Root>
				<ShieldAlert />
				<Alert.Title>{t('module.warn.title')}</Alert.Title>
				<Alert.Description>{t('module.warn.body')}</Alert.Description>
			</Alert.Root>
			<dl class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 text-sm">
				<dt class="text-muted-foreground">{t('module.from')}</dt>
				<dd class="font-mono text-[13px] break-all">{seen.source}</dd>
				<dt class="text-muted-foreground">{t('Version')}</dt>
				<dd>{seen.version}</dd>
				<dt class="text-muted-foreground">{t('module.license')}</dt>
				<dd>{seen.license || t('module.license.none')}</dd>
				<dt class="text-muted-foreground">{t('module.reaches')}</dt>
				<dd class="flex flex-wrap gap-1 text-[13px]">{@render hosts(seen)}</dd>
				<dt class="text-muted-foreground">{t('module.adds')}</dt>
				<dd>{t('module.adds.steps', { n: seen.nodes.length + seen.triggers.length })}</dd>
				{#if seen.credentials.length}
					<dt class="text-muted-foreground">{t('module.secrets')}</dt>
					<dd class="flex items-start gap-1.5"><KeyRound class="mt-0.5 size-3.5 shrink-0" />{t('module.secrets.body')}</dd>
				{/if}
			</dl>
			<Label class="items-start gap-2.5 leading-snug font-normal">
				<Checkbox bind:checked={understood} class="mt-0.5" />
				{t('module.understood')}
			</Label>
			<Dialog.Footer>
				<Button variant="outline" onclick={() => (seen = null)}>{t('Cancel')}</Button>
				<Button disabled={!understood || busy} onclick={install}>
					{#if busy}<Spinner />{/if}{t('module.install')}
				</Button>
			</Dialog.Footer>
		{/if}
	</Dialog.Content>
</Dialog.Root>
