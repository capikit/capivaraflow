<script lang="ts">
	import { onMount } from 'svelte';
	import { X, Play, Pin, PinOff, BookOpen, ArrowRightLeft, Plus } from '@lucide/svelte';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { api } from '#lib/api.js';
	import { nodeType, wsPath, can } from '#lib/session.svelte.js';
	import { iconFor, catColor } from '#lib/node-meta.js';
	import { t, duration } from '#lib/i18n/index.svelte.js';
	import type { Credential, Item } from '#lib/types.js';
	import { editorUI } from './context';
	import ParamField from './ParamField.svelte';
	import DataView from './DataView.svelte';
	import CredentialForm from './CredentialForm.svelte';

	const { ed } = editorUI();
	const editable = can('edit');

	const id = $derived(ed.openNode);
	const n = $derived(id ? ed.node(id) : undefined);
	const nt = $derived(n ? nodeType(n.type) : undefined);
	const Icon = $derived(iconFor(nt?.icon));
	const color = $derived(catColor(nt?.category));
	const run = $derived(id ? ed.runs[id] : undefined);

	let tab = $state<'params' | 'settings'>('params');
	let params = $state<Record<string, unknown>>({});
	let name = $state('');
	let creds = $state<Credential[]>([]);
	let newCred = $state(false);
	let timer: ReturnType<typeof setTimeout> | null = null;
	let loadedFor = '';

	$effect(() => {
		if (n && n.id !== loadedFor) {
			loadedFor = n.id;
			params = structuredClone($state.snapshot(n.params) ?? {});
			name = n.name;
			tab = 'params';
			newCred = false;
		}
		if (!n) loadedFor = '';
	});

	onMount(async () => {
		creds = await api.get<Credential[]>(wsPath('/credentials')).catch(() => []);
	});

	const visible = $derived(
		(nt?.params ?? []).filter((p) => !p.showIf || Object.entries(p.showIf).every(([k, vals]) => vals.includes(String(params[k] ?? nt?.params.find((x) => x.name === k)?.default ?? ''))))
	);
	const usable = $derived(creds.filter((c) => nt?.credentials?.includes(c.type)));

	// Input shown on the left: what the node received in the last run, or the
	// output of the node(s) feeding it.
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
	const output = $derived<Item[]>(n?.pinnedData?.length ? (n.pinnedData as Item[]) : (run?.output?.[outPort || outputPorts[0]] ?? []));

	function setParam(k: string, v: unknown) {
		params = { ...params, [k]: v };
		schedule();
	}
	function schedule() {
		if (timer) clearTimeout(timer);
		timer = setTimeout(flush, 500);
	}
	function flush() {
		if (timer) clearTimeout(timer);
		timer = null;
		if (!n || !editable) return;
		const clean = Object.fromEntries(Object.entries($state.snapshot(params)).filter(([, v]) => v !== undefined));
		if (JSON.stringify(clean) !== JSON.stringify(n.params ?? {})) ed.updateNode(n.id, { params: clean, replaceParams: true });
	}
	function close() {
		flush();
		if (n && name.trim() && name !== n.name) ed.updateNode(n.id, { name: name.trim() });
		ed.openNode = null;
	}
	function pin() {
		if (!n) return;
		const items = n.pinnedData?.length ? [] : $state.snapshot(run?.output?.[outPort || outputPorts[0]] ?? []);
		if (!n.pinnedData?.length && !items.length) return;
		ed.updateNode(n.id, { pinnedData: items as Item[] });
	}
	async function test() {
		flush();
		await ed.run();
	}
</script>

<Dialog.Root open={!!n} onOpenChange={(o) => !o && close()}>
	<Dialog.Content showCloseButton={false} class="flex h-[86vh] w-[96vw] max-w-[1400px]! flex-col gap-0 overflow-hidden p-0 sm:max-w-[1400px]">
		{#if n}
			<header class="flex items-center gap-3 border-b px-4 py-2.5">
				<span class="grid size-8 place-items-center rounded-lg" style="background: color-mix(in oklch, {color} 15%, var(--card)); color:{color}">
					<Icon class="size-4" />
				</span>
				<div class="min-w-0 flex-1">
					<Dialog.Title class="sr-only">{n.name}</Dialog.Title>
					<input
						class="w-full max-w-md rounded-md border-0 bg-transparent px-1 py-0.5 text-[15px] font-semibold hover:bg-accent focus:bg-accent focus:ring-0"
						bind:value={name}
						disabled={!editable}
						aria-label={t('Rename')}
					/>
					<Dialog.Description class="truncate px-1 text-xs text-muted-foreground">{nt?.description ?? n.type}</Dialog.Description>
				</div>
				{#if editable}
					<Button size="sm" onclick={test} disabled={ed.running}><Play class="size-3.5" />{t('Test workflow')}</Button>
				{/if}
				<Button size="icon-sm" variant="ghost" onclick={close} aria-label={t('Close')}><X /></Button>
			</header>

			<div class="grid min-h-0 flex-1 grid-cols-1 md:grid-cols-[minmax(0,1fr)_minmax(380px,1.15fr)_minmax(0,1fr)]">
				<!-- input -->
				<section class="hidden min-h-0 flex-col border-r bg-muted/25 md:flex">
					<h3 class="flex items-center gap-2 px-4 pt-3 pb-2 text-[13px] font-semibold"><ArrowRightLeft class="size-3.5 text-muted-foreground" />{t('Input')}</h3>
					<div class="min-h-0 flex-1 overflow-auto pb-4">
						<DataView items={input} draggable={editable} empty={t('no.input')} />
					</div>
				</section>

				<!-- params -->
				<section class="flex min-h-0 flex-col">
					<div class="flex gap-4 border-b px-5 text-[13px]">
						{#each [['params', 'Parameters'], ['settings', 'Node settings']] as [k, l]}
							<button class="-mb-px border-b-2 py-2.5 {tab === k ? 'border-foreground font-medium' : 'border-transparent text-muted-foreground hover:text-foreground'}" onclick={() => (tab = k as any)}>{t(l)}</button>
						{/each}
					</div>
					<div class="min-h-0 flex-1 overflow-y-auto px-5 py-4">
						{#if tab === 'params'}
							<div class="grid gap-5">
								{#if nt?.credentials?.length}
									<div class="grid gap-1.5">
										<label class="text-[13px] font-medium" for="cred">{t('Credential')}</label>
										{#if newCred}
											<div class="rounded-lg border p-3">
												<CredentialForm
													types={nt.credentials}
													oncreated={(c) => { creds = [...creds, c]; newCred = false; ed.updateNode(n.id, { credential: c.id }); }}
													oncancel={() => (newCred = false)}
												/>
											</div>
										{:else}
											<div class="flex gap-2">
												<select id="cred" class="w-full rounded-md border border-input bg-background px-2.5 py-1.5 text-sm" disabled={!editable} value={n.credential ?? ''} onchange={(e) => ed.updateNode(n.id, { credential: e.currentTarget.value })}>
													<option value="">{t('Select a credential')}</option>
													{#each usable as c}<option value={c.id}>{c.name}</option>{/each}
												</select>
												{#if editable}<Button variant="outline" size="icon" onclick={() => (newCred = true)} aria-label={t('New credential')}><Plus /></Button>{/if}
											</div>
										{/if}
									</div>
								{/if}
								{#each visible as p (p.name)}
									<ParamField spec={p} value={params[p.name] ?? p.default} readonly={!editable} onchange={(v) => setParam(p.name, v)} />
								{/each}
								{#if !visible.length && !nt?.credentials?.length}
									<p class="text-sm text-muted-foreground">{nt?.description}</p>
								{/if}
								<p class="text-xs text-muted-foreground">{t('expr.hint')}</p>
							</div>
						{:else}
							<div class="grid gap-5">
								<label class="flex items-center justify-between gap-4 text-[13px]">
									<span class="font-medium">{t('Disabled')}</span>
									<Switch checked={!!n.disabled} disabled={!editable} onCheckedChange={(v) => ed.updateNode(n.id, { disabled: v })} />
								</label>
								<div class="grid gap-1.5">
									<label class="text-[13px] font-medium" for="notes">{t('Notes')}</label>
									<textarea id="notes" rows="3" class="rounded-md border border-input bg-background px-2.5 py-1.5 text-sm" disabled={!editable} value={n.notes ?? ''} onchange={(e) => ed.updateNode(n.id, { notes: e.currentTarget.value })}></textarea>
								</div>
								{#if nt?.agentHints}
									<div class="rounded-lg border bg-muted/30 p-3 text-xs leading-relaxed text-muted-foreground">
										<div class="mb-1 flex items-center gap-1.5 font-medium text-foreground"><BookOpen class="size-3.5" />{nt.displayName}</div>
										{nt.agentHints}
									</div>
								{/if}
								<p class="font-mono text-[11px] text-muted-foreground">{n.type} · v{nt?.version} · {n.id}</p>
							</div>
						{/if}
					</div>
				</section>

				<!-- output -->
				<section class="hidden min-h-0 flex-col border-l bg-muted/25 md:flex">
					<div class="flex items-center gap-2 px-4 pt-3 pb-2">
						<h3 class="text-[13px] font-semibold">{t('Output')}</h3>
						{#if run && !n.pinnedData?.length}
							<span class="text-xs {run.status === 'error' ? 'text-destructive' : 'text-success'}">{t('status.' + run.status)}</span>
							<span class="text-xs text-muted-foreground tabular-nums">{duration(run.durationMs)}</span>
						{/if}
						{#if n.pinnedData?.length}<span class="rounded bg-agent-soft px-1.5 text-[11px] text-agent-foreground">{t('Pinned')}</span>{/if}
						<div class="flex-1"></div>
						{#if outputPorts.length > 1 && !n.pinnedData?.length}
							<select class="rounded-md border border-input bg-background py-0.5 pr-7 pl-2 text-xs" bind:value={outPort}>
								{#each outputPorts as p}<option value={p}>{p}</option>{/each}
							</select>
						{/if}
						{#if editable && (output.length || n.pinnedData?.length)}
							<Button size="icon-xs" variant="ghost" onclick={pin} title={n.pinnedData?.length ? t('Unpin') : t('Pin output')}>
								{#if n.pinnedData?.length}<PinOff />{:else}<Pin />{/if}
							</Button>
						{/if}
					</div>
					<div class="min-h-0 flex-1 overflow-auto pb-4">
						{#if run?.error}
							<div class="mx-3 mb-3 rounded-lg border border-destructive/30 bg-destructive/5 p-3 font-mono text-xs whitespace-pre-wrap text-destructive">{run.error}</div>
						{/if}
						<DataView items={output} empty={t('no.output')} />
					</div>
				</section>
			</div>
		{/if}
	</Dialog.Content>
</Dialog.Root>
