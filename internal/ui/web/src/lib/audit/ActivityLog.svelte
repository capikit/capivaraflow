<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import {
		Bot,
		Box,
		Download,
		FilePen,
		FolderTree,
		KeyRound,
		LogIn,
		Play,
		Rocket,
		Server,
		Square,
		Trash2,
		Users,
		Workflow as WorkflowIcon
	} from '@lucide/svelte';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t, i18n } from '#lib/i18n/index.svelte.js';
	import type { AuditEvent } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';

	// The audit trail of a project (or of the whole workspace when projectId is
	// empty): who changed, ran or published what, and every infrastructure
	// action a workflow performed. With server, what happened to the server
	// itself: sign-ins, accounts, invites, modules, backups, updates.
	let { projectId = '', server = false }: { projectId?: string; server?: boolean } = $props();

	type Filter = { label: string; action?: string; actor?: string };
	const ofWorkspace: Record<string, Filter> = {
		all: { label: 'All' },
		changes: {
			label: 'Changes',
			action: 'workflow.,project.,folder.,table.,app.,media.,room.,credential.,provider.,member.,workspace.'
		},
		runs: { label: 'Runs', action: 'execution.,wait.' },
		infra: { label: 'Infrastructure', action: 'infra.,image.,route.' },
		agent: { label: 'Assistant', actor: 'agent' }
	};
	const ofServer: Record<string, Filter> = {
		all: { label: 'All' },
		signins: { label: 'Sign-ins', action: 'auth.' },
		accounts: { label: 'Accounts', action: 'user.,invite.,apikey.,oauth.,workspace.' },
		changes: { label: 'Changes', action: 'instance.,module.' }
	};
	const filters = $derived(server ? ofServer : ofWorkspace);
	let filter = $state('all');
	let events = $state<AuditEvent[] | null>(null);
	let more = $state(false);
	let failed = $state('');
	const PAGE = 50;

	function base(): string {
		if (server) return '/audit';
		return wsPath(projectId ? `/projects/${projectId}/activity` : '/audit');
	}
	function query(extra: Record<string, string> = {}): string {
		const f = filters[filter];
		const p = new URLSearchParams({
			...(f.action ? { action: f.action } : {}),
			...(f.actor ? { actor: f.actor } : {}),
			...extra
		});
		return p.toString();
	}
	async function load(append = false) {
		failed = '';
		const extra: Record<string, string> = { limit: String(PAGE) };
		if (append && events?.length) extra.before = events[events.length - 1].createdAt;
		try {
			const list = await api.get<AuditEvent[]>(`${base()}?${query(extra)}`);
			events = append ? [...(events ?? []), ...list] : list;
			more = list.length === PAGE;
		} catch (e) {
			failed = e instanceof ApiError ? e.message : t('error.generic');
		}
	}
	$effect(() => {
		projectId;
		filter;
		events = null;
		load();
	});

	const csvHref = $derived(`/api/v1${base()}?${query({ format: 'csv' })}`);

	function icon(e: AuditEvent) {
		const a = e.action;
		if (a.endsWith('.delete') || a.endsWith('.removed') || a.endsWith('.deleted')) return Trash2;
		if (a.startsWith('infra.') || a.startsWith('route.') || a.startsWith('image.')) return a.includes('container') ? Box : Server;
		if (a === 'execution.start') return Play;
		if (a === 'execution.stop') return Square;
		if (a.endsWith('.delete') || a.endsWith('.removed')) return Trash2;
		if (a === 'workflow.publish' || a === 'workflow.activate') return Rocket;
		if (a.startsWith('workflow.')) return e.actor === 'agent' ? Bot : FilePen;
		if (a.startsWith('folder.') || a.startsWith('project.')) return FolderTree;
		if (a.startsWith('credential.') || a.startsWith('provider.')) return KeyRound;
		if (['member.', 'workspace.', 'user.', 'invite.'].some((p) => a.startsWith(p))) return Users;
		if (a.startsWith('auth.')) return LogIn;
		return WorkflowIcon;
	}
	function who(e: AuditEvent): string {
		if (e.actor === 'agent')
			return e.userName ? t('audit.agentFor', { name: e.userName }) : t('Assistant');
		if (e.actor === 'workflow') return t('audit.byWorkflow');
		if (e.actor === 'system') return 'capivaraflow';
		return e.userName || t('audit.someone');
	}
	function what(e: AuditEvent): string {
		const key = 'audit.' + e.action;
		const s = t(key);
		// An action with no wording yet still reads as a sentence.
		return s === key ? t('audit.other', { action: e.action.replace(/^infra\./, '').replace(/[._]/g, ' ') }) : s;
	}
	// Extra facts worth reading without opening the details.
	function facts(e: AuditEvent): string[] {
		const d = e.details ?? {};
		const out: string[] = [];
		if (d.version) out.push(t('version {n}', { n: d.version }));
		if (e.action === 'workspace.rename' && d.from) out.push(t('audit.was', { name: String(d.from) }));
		if (d.role) out.push(t('role.' + d.role));
		if (d.active !== undefined) out.push(d.active ? t('Active') : t('Inactive'));
		if (d.image) out.push(String(d.image));
		if (d.command) out.push('$ ' + String(d.command));
		if (d.exitCode !== undefined) out.push(t('exit code {n}', { n: d.exitCode }));
		if (Array.isArray(d.ops))
			out.push(t(d.ops.length === 1 ? '1 change' : '{n} changes', { n: d.ops.length }));
		else if (typeof d.ops === 'number')
			out.push(t(d.ops === 1 ? '1 change' : '{n} changes', { n: d.ops }));
		if (d.summary) out.push(String(d.summary));
		if (d.message) out.push(String(d.message));
		if (d.node && e.actor === 'workflow') out.push(t('step {name}', { name: d.node }));
		// A step that did what a person may do by hand says whose place it took.
		if (e.via === 'workflow' && e.userName) out.push(t('audit.as', { name: e.userName }));
		if (Array.isArray(d.answers))
			out.push(
				`${t('ask.answers')}: ${d.answers.map((a) => `${a.step} (${t('ask.answers.' + a.answer)})`).join(', ')}`
			);
		return out;
	}
	function day(iso: string): string {
		return new Date(iso).toLocaleDateString(i18n.locale, {
			weekday: 'long',
			day: 'numeric',
			month: 'long'
		});
	}
	function time(iso: string): string {
		return new Date(iso).toLocaleTimeString(i18n.locale, { hour: '2-digit', minute: '2-digit' });
	}
	const groups = $derived.by(() => {
		const out: { day: string; items: AuditEvent[] }[] = [];
		for (const e of events ?? []) {
			const d = day(e.createdAt);
			if (out.at(-1)?.day !== d) out.push({ day: d, items: [] });
			out.at(-1)!.items.push(e);
		}
		return out;
	});
</script>

<div class="flex flex-wrap items-center gap-3">
	<OptionSelect
		class="sm:hidden data-[size=default]:h-10"
		bind:value={filter}
		options={Object.entries(filters).map(([value, f]) => ({ value, label: t(f.label) }))}
		aria-label={t('Filter activity')}
	/>
	<ToggleGroup.Root
		class="max-sm:hidden"
		type="single"
		variant="outline"
		size="sm"
		bind:value={() => filter, (v) => v && (filter = v)}
		aria-label={t('Filter activity')}
	>
		{#each Object.entries(filters) as [value, f] (value)}
			<ToggleGroup.Item {value}>{t(f.label)}</ToggleGroup.Item>
		{/each}
	</ToggleGroup.Root>
	<div class="flex-1"></div>
	<Button variant="outline" size="sm" href={csvHref} download>
		<Download data-icon="inline-start" />{t('Export CSV')}
	</Button>
</div>

{#if failed}
	<p class="mt-6 text-sm text-destructive">{failed}</p>
{:else if !events}
	<div class="mt-6 flex flex-col gap-3">
		{#each [1, 2, 3, 4] as _}<Skeleton class="h-12 rounded-lg" />{/each}
	</div>
{:else if !events.length}
	<Empty.Root class="mt-6 border border-dashed">
		<Empty.Header>
			<Empty.Title>{t('audit.empty.title')}</Empty.Title>
			<Empty.Description>{t('audit.empty.body')}</Empty.Description>
		</Empty.Header>
	</Empty.Root>
{:else}
	{#each groups as g (g.day)}
		<h3 class="mt-6 mb-2 text-xs font-medium text-muted-foreground first-letter:uppercase">
			{g.day}
		</h3>
		<ol class="divide-y rounded-lg border bg-card">
			{#each g.items as e (e.id)}
				{@const Icon = icon(e)}
				{@const extra = server && e.ip ? [...facts(e), t('activity.from', { ip: e.ip })] : facts(e)}
				<li class="flex gap-3 px-3 py-2.5">
					<span
						class="mt-0.5 grid size-7 shrink-0 place-items-center rounded-md bg-muted text-muted-foreground data-[kind=agent]:bg-primary/10 data-[kind=agent]:text-primary data-[kind=infra]:bg-amber-500/10 data-[kind=infra]:text-amber-600 dark:data-[kind=infra]:text-amber-400"
						data-kind={e.action.startsWith('infra.') ? 'infra' : e.actor}
					>
						<Icon class="size-4" />
					</span>
					<div class="min-w-0 flex-1">
						<p class="text-sm">
							{#if e.actor === 'workflow' && e.workflowId && e.details?.workflow}
								<a class="font-medium hover:underline" href="/workflow/{e.workflowId}">
									{e.details.workflow}
								</a>
							{:else}
								<span class="font-medium">{who(e)}</span>
							{/if}
							<span class="text-muted-foreground">{what(e)}</span>
							{#if e.workflowId && e.action !== 'workflow.delete' && e.actor !== 'workflow'}
								<a class="font-medium hover:underline" href="/workflow/{e.workflowId}">
									{e.targetName || e.target}
								</a>
							{:else if e.targetName || e.target}
								<span class="font-medium wrap-anywhere">{e.targetName || e.target}</span>
							{/if}
						</p>
						{#if extra.length}
							<Tip text={extra.join('\n')}>
								{#snippet trigger(tip)}<p
										class="mt-0.5 font-mono text-xs [overflow-wrap:anywhere] text-muted-foreground sm:truncate"
										{...tip}
									>
										{extra.join('  ·  ')}
									</p>{/snippet}
							</Tip>
						{/if}
					</div>
					<div class="shrink-0 text-right text-xs text-muted-foreground tabular-nums">
						<Tip text={new Date(e.createdAt).toLocaleString(i18n.locale)}>
							{#snippet trigger(tip)}<time datetime={e.createdAt} {...tip}>
									{time(e.createdAt)}
								</time>{/snippet}
						</Tip>
						{#if e.executionId && e.workflowId}
							<a
								class="block hover:text-foreground hover:underline"
								href="/workflow/{e.workflowId}?execution={e.executionId}"
							>
								{t('View run')}
							</a>
						{:else if e.via && e.via !== 'ui'}
							<span class="block">{t('via.' + e.via)}</span>
						{/if}
					</div>
				</li>
			{/each}
		</ol>
	{/each}
	{#if more}
		<div class="mt-4 flex justify-center">
			<Button variant="ghost" size="sm" onclick={() => load(true)}>{t('Load more')}</Button>
		</div>
	{/if}
{/if}
