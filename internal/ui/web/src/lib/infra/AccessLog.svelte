<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { Lock } from '@lucide/svelte';
	import { api } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import Tip from '#lib/components/Tip.svelte';
	import { fail } from '#lib/infra/actions.js';
	import { kindPath } from '#lib/infra/kinds.js';
	import { bytes, duration, logArgs, statusTone, type Access, type Usage } from '#lib/infra/traffic.js';

	// Who came in through a domain, or through the published ports of a
	// container, newest first, filtered by time, answer and path; of a domain
	// also how it was used in the last day.
	let { kind, name, active }: { kind: 'domain' | 'container'; name: string; active: boolean } = $props();

	let list = $state<Access[] | null>(null);
	let usage = $state<Usage | null>(null);
	let filter = $state({ since: '', status: '', path: '' });

	const sinceOptions = $derived([
		{ value: '', label: t('infra.access.all') },
		{ value: '15m', label: t('infra.access.15m') },
		{ value: '1h', label: t('infra.access.1h') },
		{ value: '24h', label: t('infra.access.24h') },
		{ value: '7d', label: t('infra.access.7d') }
	]);
	const statusOptions = $derived([
		{ value: '', label: t('infra.access.anyAnswer') },
		{ value: '2xx', label: '2xx' },
		{ value: '3xx', label: '3xx' },
		{ value: '4xx', label: '4xx' },
		{ value: '5xx', label: '5xx' }
	]);

	async function load() {
		if (!active) return;
		try {
			const [logs, use] = await Promise.all([
				post<Access[]>(kindPath(kind, name) + `/actions/${kind === 'domain' ? 'logs' : 'visits'}`, logArgs(filter)),
				kind === 'domain' ? post<Usage[]>(kindPath('domain') + '/actions/usage', {}) : null
			]);
			list = logs ?? [];
			usage = (use ?? []).find((u) => u.route === name) ?? null;
		} catch (e) {
			fail(e);
		}
	}

	async function post<T>(path: string, args: Record<string, unknown>): Promise<T> {
		const out = await api.post<{ result?: T } | T>(wsPath(path), { args });
		return ((out as { result?: T })?.result ?? out) as T;
	}

	onMount(() => {
		const timer = setInterval(load, 5000);
		return () => clearInterval(timer);
	});
	// Opening the tab or changing a filter loads at once.
	$effect(() => {
		void active;
		void filter.since;
		void filter.status;
		void filter.path;
		untrack(load);
	});

	const cards = $derived([
		{ label: t('infra.access.requests'), value: String(usage?.requests ?? 0) },
		{ label: t('infra.access.errors'), value: String(usage?.errors ?? 0), warn: (usage?.errors ?? 0) > 0 },
		{ label: t('infra.access.clientErrors'), value: String(usage?.clientErrors ?? 0) },
		{ label: t('infra.access.avg'), value: duration(usage?.avgMs ?? 0) },
		{ label: t('infra.access.sent'), value: bytes(usage?.bytes ?? 0) }
	]);
</script>

{#if kind === 'domain'}
	<section aria-label={t('infra.access.usage')}>
		<h3 class="text-sm font-medium">{t('infra.access.usage')}</h3>
		<dl class="mt-2 grid grid-cols-2 gap-2 sm:grid-cols-5 [&>*:last-child]:col-span-2 sm:[&>*:last-child]:col-span-1">
			{#each cards as c (c.label)}
				<div class="rounded-xl border bg-card px-3 py-2.5">
					<dt class="text-xs text-muted-foreground">{c.label}</dt>
					<dd class="mt-0.5 text-lg font-semibold tabular-nums data-[warn=true]:text-destructive" data-warn={c.warn ?? false}>{c.value}</dd>
				</div>
			{/each}
		</dl>
	</section>
{/if}

<div class="flex flex-col gap-2 not-first:mt-6 sm:flex-row sm:items-center">
	<OptionSelect bind:value={filter.since} options={sinceOptions} size="sm" class="max-sm:data-[size=sm]:h-10 sm:w-auto sm:min-w-44" aria-label={t('infra.access.when')} />
	<OptionSelect bind:value={filter.status} options={statusOptions} size="sm" class="max-sm:data-[size=sm]:h-10 sm:w-auto sm:min-w-40" aria-label={t('infra.access.answer')} />
	{#if kind === 'domain'}
		<Input bind:value={filter.path} placeholder={t('infra.access.path')} aria-label={t('infra.access.path')} class="h-10 sm:h-8 sm:max-w-xs" />
	{/if}
</div>

<div class="mt-3">
	{#if list === null}
		<Skeleton class="h-24 rounded-xl" />
	{:else if !list.length}
		<p class="text-sm text-muted-foreground">{t(kind === 'domain' ? 'infra.access.none' : 'infra.access.none.port')}</p>
	{:else}
		<!-- Phones: one card per request. -->
		<ul class="divide-y rounded-xl border bg-card text-sm sm:hidden">
			{#each list as a (a.id)}
				<li class="flex flex-col gap-1 px-3 py-2.5">
					<div class="flex items-center gap-2">
						<Badge variant={statusTone(a.status) === 'ok' ? 'outline' : 'destructive'} class="font-mono font-normal data-[tone=warn]:opacity-80" data-tone={statusTone(a.status)}>{a.status}</Badge>
						<span class="text-xs text-muted-foreground">{a.method}</span>
						<span class="min-w-0 flex-1 truncate font-mono text-xs">{a.path}</span>
					</div>
					<div class="flex flex-wrap gap-x-3 text-xs text-muted-foreground">
						<span>{relTime(a.at)}</span>
						<span>{duration(a.durationMs)}</span>
						<span>{bytes(a.bytes)}</span>
						<span>{a.ip}</span>
						{#if a.service}<span>→ {a.service}</span>{/if}
					</div>
				</li>
			{/each}
		</ul>
		<div class="hidden rounded-xl border bg-card sm:block">
			<Table.Root>
				<Table.Header>
					<Table.Row>
						<Table.Head>{t('infra.access.when')}</Table.Head>
						<Table.Head>{t('infra.access.answer')}</Table.Head>
						<Table.Head>{t('infra.access.request')}</Table.Head>
						<Table.Head class="text-right">{t('infra.access.time')}</Table.Head>
						<Table.Head class="text-right">{t('infra.access.size')}</Table.Head>
						<Table.Head>{t('infra.access.from')}</Table.Head>
						<Table.Head>{t('infra.access.service')}</Table.Head>
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each list as a (a.id)}
						<Table.Row>
							<Table.Cell class="whitespace-nowrap text-xs text-muted-foreground">{relTime(a.at)}</Table.Cell>
							<Table.Cell>
								<Badge variant={statusTone(a.status) === 'ok' ? 'outline' : 'destructive'} class="font-mono font-normal data-[tone=warn]:opacity-80" data-tone={statusTone(a.status)}>{a.status}</Badge>
							</Table.Cell>
							<Table.Cell class="max-w-[22rem]">
								<span class="mr-2 text-xs text-muted-foreground">{a.method}</span>
								<span class="font-mono text-xs break-all">{a.path}</span>
								{#if a.tls}
									<Tip text={t('infra.access.tls')}>
										{#snippet trigger(tip)}<span {...tip} class="ml-1 inline-flex"><Lock class="size-3 text-muted-foreground" aria-label={t('infra.access.tls')} /></span>{/snippet}
									</Tip>
								{/if}
							</Table.Cell>
							<Table.Cell class="text-right tabular-nums">{duration(a.durationMs)}</Table.Cell>
							<Table.Cell class="text-right tabular-nums">{bytes(a.bytes)}</Table.Cell>
							<Table.Cell class="font-mono text-xs">
								<Tip text={a.agent}>
									{#snippet trigger(tip)}<span {...tip}>{a.ip}</span>{/snippet}
								</Tip>
							</Table.Cell>
							<Table.Cell class="text-xs">{a.service ?? ''}</Table.Cell>
						</Table.Row>
					{/each}
				</Table.Body>
			</Table.Root>
		</div>
	{/if}
</div>
