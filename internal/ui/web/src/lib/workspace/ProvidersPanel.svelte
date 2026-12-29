<script lang="ts">
	// The AI providers of the workspace on the screen. Its owner adds, changes
	// and removes them in one form, and saving one tries it: the provider is
	// asked for its models, and what it answers is said beside the form.
	import { onMount, tick } from 'svelte';
	import { page } from '$app/state';
	import { KeyRound, Pencil, Plus, Terminal, Trash2 } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import { api, ApiError } from '#lib/api.js';
	import CommandLine from '#lib/components/CommandLine.svelte';
	import ProviderIcon from '#lib/components/ProviderIcon.svelte';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { reveal } from '#lib/motion.js';
	import { ACCESS_GROUPS, groupProviders, whyNot, type Refusal } from '#lib/providers.js';
	import { session, wsPath, can, loadProviders } from '#lib/session.svelte.js';
	import type { Provider, ProviderKind } from '#lib/types.js';

	const err = (e: unknown) => toast.error(e instanceof ApiError ? e.message : t('error.generic'));

	let kinds = $state<ProviderKind[]>([]);
	const kindName = (k: string) => kinds.find((x) => x.kind === k)?.name ?? k;
	onMount(async () => {
		kinds = await api.get<ProviderKind[]>('/provider-kinds').catch(() => []);
	});

	/** What the form holds: a provider of the list, or (no id) a new one. */
	let prov = $state({ id: '', kind: 'anthropic', name: '', apiKey: '', baseUrl: '', defaultModel: '' });
	let showProv = $state(false);
	let form = $state<HTMLFormElement>();
	const kind = $derived(kinds.find((k) => k.kind === prov.kind));
	const saved = $derived(session.providers.find((p) => p.id === prov.id));
	let saving = $state(false);
	/** Why the provider that was just saved did not pass the test. */
	let refused = $state<Refusal | null>(null);

	async function open(p?: Provider) {
		prov = { id: p?.id ?? '', kind: p?.kind ?? 'anthropic', name: p?.name ?? '', apiKey: '', baseUrl: p?.baseUrl ?? '', defaultModel: p?.defaultModel ?? '' };
		refused = null;
		showProv = true;
		if (!p) return;
		// The form is under the list, which may be long.
		await tick();
		form?.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
		form?.querySelector<HTMLElement>('#prov-name')?.focus({ preventScroll: true });
	}
	// Sent here to add one (#providers) with none yet: the form is open already.
	$effect(() => {
		if (page.url.hash === '#providers' && !session.providers.length && can('workspace')) showProv = true;
	});

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (saving) return;
		saving = true;
		refused = null;
		try {
			const { id, apiKey, ...rest } = prov;
			const body = { ...rest, apiKey: apiKey.trim() || undefined };
			if (id) await api.patch(wsPath(`/providers/${id}`), body);
			else prov.id = (await api.post<Provider>(wsPath('/providers'), body)).id;
			prov.apiKey = ''; // it has it now
			await loadProviders();
			await test(prov.id);
		} catch (e) {
			err(e);
		}
		saving = false;
	}
	/** Asks the provider that was saved for its models. The form stays open when
	 *  it answers something else, to be corrected there. */
	async function test(id: string) {
		try {
			const r = await api.get<{ models: string[] | null; tested: 'all' | 'address' | 'nothing' }>(wsPath(`/providers/${id}/models?test=1`));
			showProv = false;
			toast.success(r.tested === 'nothing' ? t('Saved') : t(`provider.test.${r.tested}`, { n: r.models?.length ?? 0 }));
		} catch (e) {
			refused = whyNot(e);
			await tick();
			form?.querySelector('[role="alert"]')?.scrollIntoView({ block: 'center' });
		}
	}

	async function delProvider(id: string, name: string) {
		if (
			!(await confirmAction({
				title: t('confirm.delete', { name }),
				action: t('Delete'),
				destructive: true
			}))
		)
			return;
		await api.del(wsPath(`/providers/${id}`)).catch(err);
		await loadProviders();
		if (id === prov.id && !saved) showProv = false;
	}
</script>

<div class="flex flex-col gap-5">
	{#each groupProviders(session.providers) as g (g.access)}
		<div>
			<div class="mb-2 flex flex-col gap-0.5 sm:flex-row sm:items-baseline sm:gap-2">
				<h3 class="flex shrink-0 items-center gap-1.5 text-sm font-medium">
					{#if g.access === 'cli'}<Terminal class="size-3.5 text-muted-foreground" />{:else}<KeyRound class="size-3.5 text-muted-foreground" />{/if}
					{t(g.title)}
				</h3>
				<span class="text-xs text-muted-foreground">{t(g.hint)}</span>
			</div>
			<ul class="divide-y rounded-xl border bg-card">
				{#each g.items as p (p.id)}
					<li class="flex items-center gap-3 px-4 py-3">
						<ProviderIcon kind={p.kind} class="size-5" />
						<div class="min-w-0 flex-1">
							<div class="flex items-center gap-2 text-sm font-medium">
								<span class="truncate">{p.name}</span>
								{#if p.access === 'cli' && p.installed === false}
									<span class="shrink-0 rounded-full bg-destructive/10 px-1.5 text-[11px] font-normal text-destructive">
										{t('provider.notInstalled')}
									</span>
								{/if}
							</div>
							<div class="flex flex-wrap gap-x-3 text-xs text-muted-foreground">
								<span>{kindName(p.kind)}</span>
								{#if p.defaultModel}<span class="min-w-0 truncate font-mono">{p.defaultModel}</span>{/if}
								{#if p.fromEnv}<span>{t('from environment')}</span>{/if}
							</div>
						</div>
						{#if !p.fromEnv && can('workspace')}
							<div class="flex shrink-0">
								<Button variant="ghost" size="icon-sm" class="max-sm:size-10" onclick={() => open(p)} aria-label={t('Edit {name}', { name: p.name })}>
									<Pencil />
								</Button>
								<Button variant="ghost" size="icon-sm" class="max-sm:size-10" onclick={() => delProvider(p.id, p.name)} aria-label={t('Delete {name}', { name: p.name })}>
									<Trash2 />
								</Button>
							</div>
						{/if}
					</li>
				{/each}
			</ul>
		</div>
	{:else}
		<p class="rounded-xl border bg-card px-4 py-6 text-sm text-muted-foreground">
			{t('No AI provider configured')}
		</p>
	{/each}
</div>
{#if can('workspace')}
	{#if showProv}
		<form bind:this={form} transition:reveal class="mt-4 scroll-mt-6 scroll-mb-28 rounded-xl border p-4" aria-label={saved ? t('Edit {name}', { name: saved.name }) : t('Add provider')} onsubmit={save}>
			<Field.Group class="gap-4">
				{#if saved}<h3 class="text-sm font-medium">{t('Edit {name}', { name: saved.name })}</h3>{/if}
				<div class="grid gap-4 sm:grid-cols-2">
					<Field.Field>
						<Field.Label for="prov-kind">{t('Type')}</Field.Label>
						<OptionSelect
							id="prov-kind"
							bind:value={prov.kind}
							disabled={!!prov.id}
							options={ACCESS_GROUPS.flatMap((g) =>
								kinds
									.filter((k) => k.access === g.access)
									.map((k) => ({ value: k.kind, label: k.name, group: t(g.title) }))
							)}
						/>
					</Field.Field>
					<Field.Field>
						<Field.Label for="prov-name">{t('Name')}</Field.Label>
						<Input id="prov-name" bind:value={prov.name} placeholder={kind?.name} />
					</Field.Field>
				</div>
				{#if kind?.access === 'cli'}
					<div class="flex min-w-0 flex-col gap-2">
						<Field.Description>
							{t(`provider.${kind.kind}.d`)}
							{#if kind.installed === false}<span class="text-destructive">
									{t('provider.cliMissing', { bin: kind.binary ?? '' })}
								</span>{/if}
						</Field.Description>
						{#if kind.signIn}
							<CommandLine command={kind.signIn} />
							<Field.Description>{t('provider.signIn.who')}</Field.Description>
						{/if}
					</div>
				{/if}
				{#if kind && kind.key !== 'none'}
					<Field.Field>
						<Field.Label for="prov-key">{t('API key')}</Field.Label>
						<Input
							id="prov-key"
							type="password"
							autocomplete="off"
							bind:value={prov.apiKey}
							required={kind.key === 'required' && !prov.id}
						/>
						{#if prov.id}<Field.Description>{t('provider.key.keep')}</Field.Description>{/if}
					</Field.Field>
				{/if}
				{#if kind && kind.baseUrl !== 'none'}
					<Field.Field>
						<Field.Label for="prov-url">{t('Base URL')}</Field.Label>
						<Input
							id="prov-url"
							bind:value={prov.baseUrl}
							placeholder={kind.kind === 'ollama' ? 'http://localhost:11434' : 'https://…/v1'}
							required={kind.baseUrl === 'required'}
						/>
					</Field.Field>
				{/if}
				<Field.Field>
					<Field.Label for="prov-model">{t('Default model')}</Field.Label>
					<Input id="prov-model" bind:value={prov.defaultModel} placeholder={kind?.modelHint ?? ''} />
				</Field.Field>
				<!-- beside the button that was pressed -->
				{#if refused}
					<Alert.Root variant={refused.untested ? 'default' : 'destructive'}>
						<Alert.Title>{t(refused.title)}</Alert.Title>
						<Alert.Description>
							{#if refused.hint}<p>{t(refused.hint)}</p>{/if}
							<p class="break-words">{t('provider.test.said', { words: refused.said })}</p>
						</Alert.Description>
					</Alert.Root>
				{/if}
				<div class="flex justify-end gap-2">
					<Button variant="ghost" type="button" class="max-sm:h-10" onclick={() => (showProv = false)}>
						{refused ? t('Close') : t('Cancel')}
					</Button>
					<Button type="submit" class="max-sm:h-10" disabled={saving}>
						{#if saving}<Spinner data-icon="inline-start" />{t('provider.testing')}{:else}{t('Save')}{/if}
					</Button>
				</div>
			</Field.Group>
		</form>
	{:else}
		<Button variant="outline" class="mt-4 max-sm:h-10" onclick={() => open()}>
			<Plus data-icon="inline-start" />{t('Add provider')}
		</Button>
	{/if}
{:else}
	<p class="mt-3 text-xs text-muted-foreground">{t('providers.owner')}</p>
{/if}
