<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import StatusDot from './StatusDot.svelte';
	import StepWait from './StepWait.svelte';
	import { onMount } from 'svelte';
	import {
		X,
		Play,
		Pin,
		PinOff,
		Plus,
		ArrowDownToLine,
		ArrowUpFromLine,
		ScrollText,
		SlidersHorizontal,
		ChevronDown,
		CopyPlus,
		Ellipsis,
		Power,
		Trash2, TriangleAlert } from '@lucide/svelte';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import * as Collapsible from '#lib/components/ui/collapsible/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import * as Select from '#lib/components/ui/select/index.js';
	import * as Resizable from '#lib/components/ui/resizable/index.js';
	import { api } from '#lib/api.js';
	import { nodeType, wsPath, can } from '#lib/session.svelte.js';
	import StepIcon from '#lib/components/StepIcon.svelte';
	import { catColor } from '#lib/node-meta.js';
	import { t, duration, i18n } from '#lib/i18n/index.svelte.js';
	import type { Credential, Item, ParamSpec } from '#lib/types.js';
	import { editorUI } from './context';
	import { IsMobile } from '#lib/hooks/is-mobile.svelte.js';
	import ParamField from './ParamField.svelte';
	import { splitAdvanced } from './advanced.js';
	import DataView from './DataView.svelte';
	import CredentialForm from './CredentialForm.svelte';
	import AddressField from './AddressField.svelte';
	import { nobodyAsked } from './order';
	import { nameAnswers, type Question } from './form-names';
	import StepSchedule from './StepSchedule.svelte';
	import StepResourceDialog from '#lib/infra/StepResourceDialog.svelte';
	import { declaredKind } from '#lib/infra/declared.js';

	// A docked inspector: configuration on top, the data flowing through the
	// node underneath, so input fields can be dragged straight into parameters.
	// wide: shown in a window of its own, so configuration and data sit side by side.
	let { wide = false }: { wide?: boolean } = $props();
	const ui = editorUI();
	const { ed } = ui;
	const editable = can('edit');

	const id = $derived(ed.openNode);
	const n = $derived(id ? ed.node(id) : undefined);
	const nt = $derived(n ? nodeType(n.type) : undefined);
	const specOf = (name: string) => nt?.params.find((p) => p.name === name);
	const color = $derived(catColor(nt?.category));
	const run = $derived(id ? ed.runs[id] : undefined);
	const pausedIn = $derived(id ? ed.pausedIn(id) : '');

	let tab = $state('params');
	let dataTab = $state('input');
	// Phones: one row of tabs, each with the whole screen. A split leaves the
	// settings a third of the screen, less with the keyboard open.
	const phone = new IsMobile();
	let phoneTab = $state('params');
	let params = $state<Record<string, unknown>>({});
	let name = $state('');
	let creds = $state<Credential[]>([]);
	let opens = $state<{ name: string; type: string }[]>([]);
	let newCred = $state(false);
	// A step that declares infrastructure is filled in with its form.
	const declares = $derived(declaredKind(n?.type));
	let formOpen = $state(false);
	// Closed at each step, so the panel starts with what matters.
	let advancedOpen = $state(false);
	let timer: ReturnType<typeof setTimeout> | null = null;
	let loadedFor = '';

	$effect(() => {
		if (n && n.id !== loadedFor) {
			if (loadedFor) flush();
			loadedFor = n.id;
			params = structuredClone($state.snapshot(n.params) ?? {});
			name = n.name;
			tab = 'params';
			newCred = false;
			advancedOpen = false;
			// A step that failed opens on its error, which stands in the output.
			const last = ed.runs[n.id];
			dataTab = last?.output || last?.error ? 'output' : 'input';
			phoneTab = last?.error ? 'output' : 'params';
		}
		if (!n) loadedFor = '';
	});

	onMount(async () => {
		creds = await api.get<Credential[]>(wsPath('/credentials')).catch(() => []);
		// A database running here is opened by its name, with no connection made.
		const list = await api.get<{ name: string; login?: { type: string } }[]>(wsPath('/infra/container')).catch(() => []);
		opens = list.flatMap((c) => (c.login ? [{ name: c.name, type: c.login.type }] : []));
	});

	const visible = $derived(
		(nt?.params ?? []).filter(
			(p) =>
				!p.showIf ||
				Object.entries(p.showIf).every(([k, vals]) =>
					vals.includes(String(params[k] ?? nt?.params.find((x) => x.name === k)?.default ?? ''))
				)
		)
	);
	const fields = $derived(splitAdvanced(visible, params));
	// A module trigger's public address: the workflow's own, or one per step
	// when the workflow has several such triggers.
	const hookUrl = $derived.by(() => {
		if (nt?.webhook !== 'module' || !n || !ed.wf) return '';
		const own = ed.graph.nodes.filter((x) => !x.disabled && nodeType(x.type)?.webhook === 'module');
		const first = own[0]?.id === n.id;
		return `${location.origin}/hooks/m/${ed.wf.id}${first ? '' : '/' + n.id}`;
	});
	const hookLive = $derived(!!ed.wf?.active && !!ed.wf?.publishedVersionId);
	// Where a form opens and a webhook or a git host calls: the whole address,
	// as this browser reaches the server, and the one that tests the draft.
	const address = $derived.by(() => {
		const kind = { 'trigger.form': 'form', 'trigger.webhook': 'webhook', 'trigger.git': 'webhook' }[n?.type ?? ''];
		if (!kind) return null;
		const path = String(params.path ?? '').trim().replace(/^\/+|\/+$/g, '');
		const at = (k: string) => (path ? `${location.origin}/${k}/${path.split('/').map(encodeURIComponent).join('/')}` : '');
		return {
			page: kind === 'form',
			label: t(n?.type === 'trigger.git' ? 'address.git' : kind === 'form' ? 'address.form' : 'address.call'),
			url: at(kind),
			test: n?.type === 'trigger.git' ? '' : at(kind + '-test'),
			help: !hookLive ? t('address.off') : ed.dirty ? t('address.changed') : t('address.live')
		};
	});
	const usable = $derived([
		...creds.filter((c) => nt?.credentials?.includes(c.type)).map((c) => ({ value: c.id, label: c.name })),
		...opens.filter((c) => nt?.credentials?.includes(c.type)).map((c) => ({ value: 'container/' + c.name, label: t('connection.container', { name: c.name }) }))
	]);

	const input = $derived.by<Item[]>(() => {
		if (run?.input) return run.input;
		if (!id) return [];
		const out: Item[] = [];
		for (const e of ed.graph.edges.filter((e) => e.target === id)) {
			const r = ed.runs[e.source];
			out.push(...(r?.output?.[e.sourcePort || 'main'] ?? []));
		}
		return out;
	});
	const outputPorts = $derived(Object.keys(run?.output ?? {}));
	let outPort = $state('');
	const pinned = $derived(!!n?.pinnedData?.length);
	const output = $derived<Item[]>(
		pinned ? (n!.pinnedData as Item[]) : (run?.output?.[outPort || outputPorts[0]] ?? [])
	);

	function setParam(k: string, v: unknown) {
		if (n?.type === 'trigger.form' && k === 'fields') v = nameAnswers((params.fields ?? []) as Question[], (v ?? []) as Question[]);
		const next: Record<string, unknown> = { ...params, [k]: v };
		// Switching a code language swaps in that language's starter code,
		// unless the user already wrote their own.
		for (const p of nt?.params ?? []) {
			if (p.languageFrom !== k || !p.languageDefaults) continue;
			const oldLang = String(params[k] ?? specOf(k)?.default ?? '');
			const cur = String(params[p.name] ?? p.default ?? '');
			if (!cur.trim() || cur === p.languageDefaults[oldLang])
				next[p.name] = p.languageDefaults[String(v)] ?? cur;
		}
		params = next;
		if (timer) clearTimeout(timer);
		timer = setTimeout(flush, 500);
	}
	function flush() {
		if (timer) clearTimeout(timer);
		timer = null;
		const node = loadedFor ? ed.node(loadedFor) : undefined;
		if (!node || !editable) return;
		const clean = Object.fromEntries(
			Object.entries($state.snapshot(params)).filter(([, v]) => v !== undefined)
		);
		if (JSON.stringify(clean) !== JSON.stringify(node.params ?? {}))
			ed.updateNode(node.id, { params: clean, replaceParams: true });
	}
	function saveName() {
		if (n && name.trim() && name !== n.name) ed.updateNode(n.id, { name: name.trim() });
	}
	export function close() {
		flush();
		saveName();
		ed.openNode = null;
	}
	function remove() {
		if (!n) return;
		const gone = n.id;
		loadedFor = ''; // nothing of it is saved any more
		ed.openNode = null;
		ed.removeNodes([gone]);
	}
	function pin() {
		if (!n) return;
		const items = pinned ? [] : $state.snapshot(run?.output?.[outPort || outputPorts[0]] ?? []);
		if (!pinned && !items.length) return;
		ed.updateNode(n.id, { pinnedData: items as Item[] });
	}
	async function test() {
		flush();
		dataTab = 'output';
		phoneTab = 'output';
		await ui.test({ upTo: n?.id });
	}
</script>

{#if n}
	{#snippet field(p: ParamSpec)}
		{@const langId = p.languageFrom
			? String(params[p.languageFrom] ?? specOf(p.languageFrom)?.default ?? '')
			: ''}
		<ParamField
			spec={p}
			value={params[p.name] ?? p.default}
			language={p.languageFrom
				? p.languageEditors
					? p.languageEditors[langId] || 'plain'
					: langId
				: undefined}
			languageLabel={p.languageFrom
				? specOf(p.languageFrom)?.options?.find((o) => o.value === langId)?.label
				: undefined}
			readonly={!editable}
			studio={p.type === 'code' ? { input, run, running: ed.running, onrun: test } : undefined}
			onchange={(v) => setParam(p.name, v)}
		/>
	{/snippet}
	{#snippet paramsBody()}
		<Field.Group class="gap-5">
			{#if nt?.credentials?.length}
				<Field.Field>
					<Field.Label for="cred">{t('Connection')}</Field.Label>
					{#if newCred}
						<div class="rounded-lg border p-3">
							<CredentialForm
								types={nt.credentials}
								oncreated={(c) => {
									creds = [...creds, c];
									newCred = false;
									ed.updateNode(n.id, { credential: c.id });
								}}
								oncancel={() => (newCred = false)}
							/>
						</div>
					{:else}
						<div class="flex gap-2">
							<OptionSelect
								id="cred"
								disabled={!editable}
								value={n.credential ?? ''}
								placeholder={t('Select a connection')}
								options={usable}
								onValueChange={(v) => ed.updateNode(n.id, { credential: v })}
							/>
							{#if editable}<Button
									variant="outline"
									size="icon"
									onclick={() => (newCred = true)}
									aria-label={t('New connection')}
								>
									<Plus />
								</Button>{/if}
						</div>
					{/if}
				</Field.Field>
			{/if}
			{#if hookUrl}
				<AddressField id="hook-url" label={t('hook.address')} url={hookUrl} help={hookLive ? t('hook.address.live') : t('hook.address.off')} />
			{/if}
			{#if address?.url}
				<AddressField id="address" label={address.label} url={address.url} help={address.help} page={address.page} />
				{#if address.test && editable}
					<AddressField id="address-test" label={t('address.test')} url={address.test} help={t(address.page ? 'address.test.form' : 'address.test.call')} page={address.page} />
				{/if}
			{:else if address}
				<Field.Field>
					<Field.Title>{address.label}</Field.Title>
					<Field.Description class="text-xs">{t('address.empty')}</Field.Description>
				</Field.Field>
			{/if}
			{#if declares && editable}
				<div class="flex flex-col gap-2">
					<Button variant="outline" class="self-start" onclick={() => (formOpen = true)}><SlidersHorizontal />{t('infra.step.form')}</Button>
					<Field.Description class="text-xs">{t('infra.step.form.help')}</Field.Description>
				</div>
			{/if}
			{#if nobodyAsked(ed.graph, n)}
				<Alert.Root>
					<TriangleAlert class="text-warning" />
					<Alert.Title>{t('wait.unasked')}</Alert.Title>
					<Alert.Description class="break-words">{t('wait.unasked.d', { link: nobodyAsked(ed.graph, n) })}</Alert.Description>
				</Alert.Root>
			{/if}
			{#each fields.main as p (p.name)}
				{#if n.type === 'trigger.schedule' && p.name === 'cron'}
					{#key n.id}<StepSchedule value={String(params.cron ?? '')} timezone={String(params.timezone ?? '')} readonly={!editable} onchange={(v) => setParam('cron', v)} />{/key}
				{:else}{@render field(p)}{/if}
			{/each}
			{#if fields.advanced.length}
				<Collapsible.Root bind:open={advancedOpen} class="rounded-lg border">
					<Collapsible.Trigger
						class="group flex w-full items-center gap-2 rounded-lg px-3 py-2.5 text-left text-sm font-medium outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
					>
						{t('params.advanced')}
						{#if fields.changed}
							<Badge variant="secondary">
								{fields.changed === 1
									? t('params.advanced.one')
									: t('params.advanced.many', { n: fields.changed })}
							</Badge>
						{/if}
						<ChevronDown
							class="ml-auto size-4 text-muted-foreground transition-transform group-data-[state=open]:rotate-180"
						/>
					</Collapsible.Trigger>
					<Collapsible.Content class="border-t p-3">
						<Field.Group class="gap-5">
							{#each fields.advanced as p (p.name)}{@render field(p)}{/each}
						</Field.Group>
					</Collapsible.Content>
				</Collapsible.Root>
			{/if}
			{#if !visible.length && !nt?.credentials?.length}
				<Field.Description>{nt?.description}</Field.Description>
			{/if}
			<Field.Description class="text-xs">{t('expr.hint')}</Field.Description>
		</Field.Group>
	{/snippet}
	{#snippet settingsBody()}
		<Field.Group class="gap-5">
			<Field.Field orientation="horizontal">
				<Field.Label for="disabled">{t('Disabled')}</Field.Label>
				<Switch
					id="disabled"
					checked={!!n.disabled}
					disabled={!editable}
					onCheckedChange={(v) => ed.updateNode(n.id, { disabled: v })}
				/>
			</Field.Field>
			{#if nt?.kind !== 'trigger'}
				<Field.Field>
					<Field.Label for="retry">{t('node.retry')}</Field.Label>
					<Select.Root
						type="single"
						disabled={!editable}
						value={String(n.retryOnFail ?? 0)}
						onValueChange={(v) => ed.updateNode(n.id, { retryOnFail: Number(v) })}
					>
						<Select.Trigger id="retry" class="w-full">
							{(n.retryOnFail ?? 0) === 0
								? t('node.retry.0')
								: n.retryOnFail === 1
									? t('node.retry.1')
									: t('node.retry.n', { n: n.retryOnFail ?? 0 })}
						</Select.Trigger>
						<Select.Content>
							<Select.Item value="0">{t('node.retry.0')}</Select.Item>
							<Select.Item value="1">{t('node.retry.1')}</Select.Item>
							{#each [2, 3, 4] as k}
								<Select.Item value={String(k)}>{t('node.retry.n', { n: k })}</Select.Item>
							{/each}
						</Select.Content>
					</Select.Root>
					<Field.Description class="text-xs">{t('node.retry.d')}</Field.Description>
				</Field.Field>
				<Field.Field orientation="horizontal">
					<Field.Content>
						<Field.Label for="continue">{t('node.continue')}</Field.Label>
						<Field.Description class="text-xs">{t('node.continue.d')}</Field.Description>
					</Field.Content>
					<Switch
						id="continue"
						checked={!!n.continueOnFail}
						disabled={!editable}
						onCheckedChange={(v) => ed.updateNode(n.id, { continueOnFail: v })}
					/>
				</Field.Field>
			{/if}
			<Field.Field>
				<Field.Label for="notes">{t('Notes')}</Field.Label>
				<Textarea
					id="notes"
					rows={3}
					disabled={!editable}
					value={n.notes ?? ''}
					onchange={(e) => ed.updateNode(n.id, { notes: e.currentTarget.value })}
				/>
			</Field.Field>
		</Field.Group>
	{/snippet}
	{#snippet dataTools()}
		{#if dataTab === 'output'}
			{#if pinned}
				<Badge variant="secondary">{t('Pinned')}</Badge>
			{:else if run}
				<Badge variant={run.status === 'error' ? 'destructive' : 'secondary'} class="max-sm:hidden">
					{t('status.' + run.status)}
				</Badge>
				<Tip text={t('status.' + run.status)}>
					{#snippet trigger(tip)}<span class="sm:hidden" {...tip}>
							<StatusDot status={run.status} />
						</span>{/snippet}
				</Tip>
				{#if run.status !== 'waiting' && run.status !== 'running'}
					<span class="text-xs text-muted-foreground tabular-nums">
						{duration(run.durationMs)}
					</span>
				{/if}
			{/if}
			{#if outputPorts.length > 1 && !pinned}
				<OptionSelect
					size="sm"
					class="w-auto"
					aria-label={t('Output')}
					bind:value={outPort}
					options={outputPorts.map((p) => ({ value: p, label: p }))}
				/>
			{/if}
			{#if editable && (output.length || pinned)}
				<Tip text={pinned ? t('Unpin') : t('Pin output')}>
					{#snippet trigger(tip)}<Button
							size="icon-xs"
							variant="ghost"
							onclick={pin}
							{...tip}
							aria-label={pinned ? t('Unpin') : t('Pin output')}
						>
							{#if pinned}<PinOff />{:else}<Pin />{/if}
						</Button>{/snippet}
				</Tip>
			{/if}
		{/if}
	{/snippet}
	{#snippet inputBody()}
		<DataView items={input} draggable={editable} empty={t('no.input')} />
	{/snippet}
	{#snippet outputBody()}
		{#if run?.error}
			<Alert.Root variant="destructive" class="mx-3 mb-3 w-auto">
				<Alert.Description class="font-mono text-xs whitespace-pre-wrap">
					{run.error}
				</Alert.Description>
			</Alert.Root>
		{/if}
		{#if output.length || !run?.error}<DataView items={output} empty={t('no.output')} />{/if}
	{/snippet}
	{#snippet logsBody()}
		{#if run?.logs?.length}
			<ol class="px-3 font-mono text-xs leading-relaxed">
				{#each run.logs as l, i (i)}
					<li class="border-b border-border/50 py-1.5 last:border-0">
						<time class="block text-[10px] text-muted-foreground tabular-nums" datetime={l.time}>
							{new Date(l.time).toLocaleTimeString(i18n.locale, {
								hour: '2-digit',
								minute: '2-digit',
								second: '2-digit'
							})}
						</time>
						<span class="block break-words whitespace-pre-wrap">{l.message}</span>
					</li>
				{/each}
			</ol>
		{:else}
			<p class="px-3 text-sm text-muted-foreground">{t('no.logs')}</p>
		{/if}
	{/snippet}
	<aside class="flex h-full min-h-0 flex-col bg-card {wide ? '' : 'border-l'}" aria-label={n.name}>
		<header class="flex items-start gap-3 border-b px-4 pt-3.5 pb-3">
			<span
				class="mt-0.5 grid size-9 shrink-0 place-items-center rounded-lg"
				style:background="color-mix(in oklch, {color} 13%, var(--card))"
				style:color
			>
				<StepIcon type={nt} node={n} class="size-[18px]" />
			</span>
			<div class="min-w-0 flex-1">
				<input
					class="-mx-1 w-full truncate rounded-md border-0 bg-transparent px-1 py-0 text-[15px] font-semibold hover:bg-accent focus:bg-accent focus:ring-0 pointer-coarse:h-10"
					bind:value={name}
					onblur={saveName}
					onkeydown={(e) => e.key === 'Enter' && e.currentTarget.blur()}
					disabled={!editable}
					aria-label={t('Rename')}
				/>
				<p class="mt-0.5 line-clamp-2 text-xs text-muted-foreground">{nt?.description ?? n.type}</p>
			</div>
			{#if editable}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger>
						{#snippet child({ props })}
							<Button {...props} size="icon-sm" variant="ghost" class="max-sm:size-10" aria-label={t('More')}><Ellipsis /></Button>
						{/snippet}
					</DropdownMenu.Trigger>
					<DropdownMenu.Content align="end" class="w-52">
						<DropdownMenu.Item onclick={() => (flush(), ed.duplicate(n.id), close())}><CopyPlus />{t('Duplicate')}</DropdownMenu.Item>
						<DropdownMenu.Item onclick={() => ed.updateNode(n.id, { disabled: !n.disabled })}><Power />{n.disabled ? t('Enable') : t('Disable')}</DropdownMenu.Item>
						<DropdownMenu.Separator />
						<DropdownMenu.Item variant="destructive" onclick={remove}><Trash2 />{t('Delete')}</DropdownMenu.Item>
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			{/if}
			<Button size="icon-sm" variant="ghost" class="max-sm:size-10" onclick={close} aria-label={t('Close')}><X /></Button>
		</header>
		{#if pausedIn}{#key pausedIn + n.id}<StepWait execution={pausedIn} nodeId={n.id} />{/key}{/if}

		{#if phone.current && !wide}
			<Tabs.Root bind:value={phoneTab} class="flex min-h-0 flex-1 flex-col gap-0">
				<div
					class="flex min-w-0 [scrollbar-width:none] items-center gap-2 overflow-x-auto border-b px-3"
				>
					<Tabs.List variant="line">
						<Tabs.Trigger value="params">{t('Parameters')}</Tabs.Trigger>
						<Tabs.Trigger value="settings">{t('Settings')}</Tabs.Trigger>
						<Tabs.Trigger value="input">{t('Input')}</Tabs.Trigger>
						<Tabs.Trigger value="output">{t('Output')}</Tabs.Trigger>
						{#if run?.logs?.length}<Tabs.Trigger value="logs">{t('Logs')}</Tabs.Trigger>{/if}
					</Tabs.List>
				</div>
				{#if phoneTab === 'output'}
					<div class="flex items-center justify-end gap-2 border-b px-3 py-1.5 empty:hidden">
						{@render dataTools()}
					</div>
				{/if}
				<div
					class="min-h-0 flex-1 overflow-y-auto {phoneTab === 'params' || phoneTab === 'settings'
						? 'px-4 py-4'
						: 'py-3'}"
				>
					<Tabs.Content value="params">{@render paramsBody()}</Tabs.Content>
					<Tabs.Content value="settings">{@render settingsBody()}</Tabs.Content>
					<Tabs.Content value="input">{@render inputBody()}</Tabs.Content>
					<Tabs.Content value="output">{@render outputBody()}</Tabs.Content>
					<Tabs.Content value="logs">{@render logsBody()}</Tabs.Content>
				</div>
				{#if editable}
					<!-- On the left: the assistant's round button floats over the right. -->
					<div
						class="flex shrink-0 border-t px-3 py-2 pb-[max(0.5rem,env(safe-area-inset-bottom))]"
					>
						<Button
							size="sm"
							variant="outline"
							onclick={test}
							disabled={ed.running}
						>
							<Play data-icon="inline-start" />{t('Test')}
						</Button>
					</div>
				{/if}
			</Tabs.Root>
		{:else}
			<Resizable.PaneGroup
				direction={wide ? 'horizontal' : 'vertical'}
				class="min-h-0 flex-1"
				autoSaveId={wide ? 'capivaraflow.inspector.wide' : 'capivaraflow.inspector'}
			>
				<Resizable.Pane defaultSize={wide ? 54 : 58} minSize={wide ? 32 : 25} class="flex flex-col">
					<Tabs.Root bind:value={tab} class="flex min-h-0 flex-1 flex-col gap-0">
						<div class="flex items-center gap-2 border-b px-3">
							<Tabs.List variant="line">
								<Tabs.Trigger value="params">{t('Parameters')}</Tabs.Trigger>
								<Tabs.Trigger value="settings">{t('Settings')}</Tabs.Trigger>
							</Tabs.List>
							<div class="flex-1"></div>
							{#if editable}
								<Tip text={t('step.test.hint')}>
									{#snippet trigger(tip)}<Button size="xs" variant="outline" onclick={test} disabled={ed.running} {...tip}>
											<Play data-icon="inline-start" />{t('Test')}
										</Button>{/snippet}
								</Tip>
							{/if}
						</div>
						<div class="min-h-0 flex-1 overflow-y-auto px-4 py-4">
							<Tabs.Content value="params">
								{@render paramsBody()}
							</Tabs.Content>
							<Tabs.Content value="settings">
								{@render settingsBody()}
							</Tabs.Content>
						</div>
					</Tabs.Root>
				</Resizable.Pane>
				<Resizable.Handle />
				<Resizable.Pane
					defaultSize={wide ? 46 : 42}
					minSize={wide ? 24 : 15}
					class="flex flex-col overflow-hidden bg-muted/30"
				>
					<Tabs.Root bind:value={dataTab} class="flex min-h-0 min-w-0 flex-1 flex-col gap-0">
						<div
							class="flex min-w-0 [scrollbar-width:none] items-center gap-2 overflow-x-auto border-b px-3"
						>
							<Tabs.List variant="line">
								<Tabs.Trigger value="input"><ArrowDownToLine />{t('Input')}</Tabs.Trigger>
								<Tabs.Trigger value="output"><ArrowUpFromLine />{t('Output')}</Tabs.Trigger>
								{#if run?.logs?.length}
									<Tabs.Trigger value="logs">
										<ScrollText />{t('Logs')}<Badge
											variant="secondary"
											class="h-4 px-1 tabular-nums"
										>
											{run.logs.length}
										</Badge>
									</Tabs.Trigger>
								{/if}
							</Tabs.List>
							<div class="flex-1"></div>
							{@render dataTools()}
						</div>
						<div class="min-h-0 flex-1 overflow-auto py-3">
							<Tabs.Content value="input">
								{@render inputBody()}
							</Tabs.Content>
							<Tabs.Content value="output">
								{@render outputBody()}
							</Tabs.Content>
							<Tabs.Content value="logs">
								{@render logsBody()}
							</Tabs.Content>
						</div>
					</Tabs.Root>
				</Resizable.Pane>
			</Resizable.PaneGroup>
		{/if}
	</aside>
{/if}

{#if declares && formOpen}
	<StepResourceDialog
		bind:open={formOpen}
		kind={declares}
		text={String(params.resource ?? specOf('resource')?.default ?? '')}
		onsave={(yaml) => {
			setParam('resource', yaml);
			flush();
		}}
	/>
{/if}
