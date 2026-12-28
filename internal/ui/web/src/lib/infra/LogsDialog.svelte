<script lang="ts">
	import { api, ApiError } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t, i18n, relTime } from '#lib/i18n/index.svelte.js';
	import type { ContainerLog } from '#lib/types.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { kindPath } from './kinds.js';
	import { readLines, severalCopies, type JobRun } from './logs.js';

	// The recent output of a container's copies, of one container or of a job's
	// run, refreshed while open.
	let {
		open = $bindable(false),
		title,
		path,
		plain = false,
		job = ''
	}: {
		open?: boolean;
		title: string;
		path: string;
		/** A resource's logs, a line at a time, rather than one container's. */
		plain?: boolean;
		/** The job whose runs there are to choose from. */
		job?: string;
	} = $props();
	let lines = $state<ContainerLog[] | null>(null);
	// An error shows in the window, once, and stops the refreshing: a copy
	// that is gone does not toast every 4 seconds.
	let error = $state('');
	let box = $state<HTMLElement | null>(null);
	let runs = $state<JobRun[]>([]);
	let run = $state(''); // empty: the last one
	const several = $derived(severalCopies(lines));
	const choices = $derived([
		{ value: '', label: t('infra.logs.last') },
		...runs.map((r) => ({ value: r.id, label: `${relTime(r.startedAt)} · ${t(`status.${r.status}`)}` }))
	]);

	async function read(at: string): Promise<ContainerLog[]> {
		if (!plain) return api.get<ContainerLog[]>(wsPath(at + '?tail=500'));
		const res = await fetch('/api/v1' + wsPath(`${at}?tail=500&format=json${run ? `&run=${encodeURIComponent(run)}` : ''}`), { credentials: 'same-origin' });
		if (!res.ok) throw new ApiError(res.status, 'error', (await res.json().catch(() => ({})))?.error?.message ?? res.statusText);
		return readLines(await res.text());
	}

	async function load(at: string, of: string, again = false) {
		// An answer for another path or run (the window moved on) is dropped.
		const stale = () => at !== path || of !== run || !open;
		try {
			// The runs come with all they wrote: they are asked for once, and
			// again only while there is none.
			if (job && !(again && runs.length)) {
				const out = await api.post<{ result?: JobRun[] } | JobRun[]>(wsPath(kindPath('job', job) + '/actions/runs'), { args: {} });
				if (stale()) return;
				runs = ((out as { result?: JobRun[] })?.result ?? out ?? []) as JobRun[];
				if (!runs.length) {
					lines = [];
					return;
				}
			}
			const next = await read(at);
			if (stale()) return;
			// Follow the end, unless the reader scrolled up.
			const atEnd = !box || box.scrollHeight - box.scrollTop - box.clientHeight < 40;
			lines = next;
			if (atEnd) requestAnimationFrame(() => box?.scrollTo({ top: box.scrollHeight }));
		} catch (e) {
			if (stale()) return;
			error = e instanceof ApiError ? e.message : t('error.generic');
			if (!lines) lines = [];
			stop();
		}
	}
	let timer: ReturnType<typeof setInterval> | undefined;
	const stop = () => clearInterval(timer);
	// Another resource starts from its last run.
	$effect(() => {
		void path;
		if (!open) return;
		run = '';
		runs = [];
	});
	$effect(() => {
		if (!open || !path) return;
		const [at, of] = [path, run];
		lines = null;
		error = '';
		load(at, of);
		timer = setInterval(() => load(at, of, true), 4000);
		return stop;
	});
	const time = (iso: string) =>
		new Date(iso).toLocaleTimeString(i18n.locale, {
			hour: '2-digit',
			minute: '2-digit',
			second: '2-digit'
		});
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="flex h-[85dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-5xl max-sm:h-dvh max-sm:max-h-dvh max-sm:max-w-none max-sm:rounded-none">
		<Dialog.Header class="border-b p-4 pr-12">
			<Dialog.Title>{t('Logs')}: {title}</Dialog.Title>
			<Dialog.Description>{t(job ? 'infra.logs.body.job' : 'infra.logs.body')}</Dialog.Description>
		</Dialog.Header>
		{#if job && runs.length > 0}
			<div class="border-b px-4 py-2">
				<OptionSelect bind:value={run} options={choices} class="max-sm:data-[size=default]:h-10 max-sm:w-full sm:w-72" aria-label={t('infra.logs.run')} />
			</div>
		{/if}
		<div class="min-h-0 flex-1 overflow-auto bg-muted/30 p-3" bind:this={box}>
			{#if error}
				<p class="mb-2 rounded-md border border-destructive/40 bg-destructive/5 px-3 py-2 text-sm" role="alert">{error}</p>
			{/if}
			{#if lines === null}
				<Skeleton class="h-24" />
			{:else if !lines.length && !error}
				<p class="text-sm text-muted-foreground">{t(job && !runs.length ? 'infra.logs.never' : 'infra.logs.empty')}</p>
			{:else}
				<ol class="font-mono text-xs leading-relaxed">
					{#each lines as l, i (i)}
						<li class={['flex gap-x-3', several && 'max-sm:flex-col max-sm:pt-1.5']}>
							{#if l.time || (several && l.copy)}
								<span class="flex shrink-0 gap-x-3 text-muted-foreground tabular-nums">
									{#if l.time}<time>{time(l.time)}</time>{/if}
									{#if several && l.copy}<span>{l.copy}</span>{/if}
								</span>
							{/if}
							<span
								class="min-w-0 break-words whitespace-pre-wrap data-[s=stderr]:text-amber-700 dark:data-[s=stderr]:text-amber-300"
								data-s={l.stream}
							>
								{l.text}
							</span>
						</li>
					{/each}
				</ol>
			{/if}
		</div>
	</Dialog.Content>
</Dialog.Root>
