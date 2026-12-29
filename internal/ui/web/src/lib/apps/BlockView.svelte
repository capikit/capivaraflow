<script lang="ts">
	import { untrack } from 'svelte';
	import { ownHref } from './mount.js';
	import { safeHref } from './style.js';
	import { toast } from 'svelte-sonner';
	import { scaleBand } from 'd3-scale';
	import { LineChart, AreaChart, BarChart, PieChart } from 'layerchart';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as Chart from '#lib/components/ui/chart/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { Alert, AlertDescription } from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { Separator } from '#lib/components/ui/separator/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import { ApiError } from '#lib/api.js';
	import { t, i18n } from '#lib/i18n/index.svelte.js';
	import { dateLabel, dayOf, localDay, periodLabel, showDate } from '#lib/data/days.js';
	import { markdown, mdActions } from '#lib/editor/markdown.js';
	import { columnTitle, show } from '#lib/data/format.js';
	import { plainName } from '#lib/data/names.js';
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import type { AppBlock, ColumnType } from '#lib/types.js';
	import { appData, submitForm, pressButton } from './client.js';
	import { DATA_BLOCKS, needs } from './needs.js';
	import { useChanged, useSource } from './source.js';
	import TableBlock from './TableBlock.svelte';
	import { Download } from '@lucide/svelte';
	import { cn } from '#lib/utils.js';
	import { anchorOf, useLinks } from './links.js';
	import { enrich } from './enrich.js';
	import SiteIndex from './SiteIndex.svelte';
	import { choicesOf } from './choices.js';

	// Draws one block of an app page. Blocks bound to a table ask the server
	// for their data; it reads only what the block was set up to show.
	let { slug, block, version = 0, query = '' }: { slug: string; block: AppBlock; version?: number; query?: string } = $props();
	const p = $derived(block.props ?? {});
	// For visitors, links to the app's own pages and headings are resolved.
	const inner = useLinks();
	const within = inner && { anchor: anchorOf, link: inner };
	const linkTo = (href: unknown) => (typeof href === 'string' && inner?.(href)) || safeHref(href as string);

	/** A number without a title is called after its table. */
	const label = $derived(p.label || plainName(p.table));
	/** What is still to be chosen before there is anything to ask for ('': nothing). */
	const lacks = $derived(needs(block));
	const asks = $derived((DATA_BLOCKS.includes(block.type) || block.type === 'video') && !lacks);
	let data = $state<any>(null);
	let error = $state('');
	// While the page is edited it reads for the block as it is on the screen,
	// which the server may not have yet.
	const source = useSource();
	// Somebody changed data here: the whole page is read again, or this block.
	const changed = useChanged() ?? load;
	let turn = 0;
	function load() {
		const mine = ++turn;
		(source ? source.data(block, query) : appData(slug, block.id, query))
			.then((d) => {
				if (mine !== turn) return; // a newer question is on its way
				data = d;
				error = '';
			})
			.catch((e) => mine === turn && (error = e instanceof ApiError ? (e.code === 'unavailable' ? t('block.unavailable') : e.message) : String(e)));
	}
	// Read again when the question changes: what the visitor chose in the
	// filters and each refresh or, while editing, the settings too. A video
	// plays from the saved app, so it waits for each save.
	const question = $derived(
		JSON.stringify([query, source && block.type !== 'video' ? [p, source.filters()] : version])
	);
	$effect(() => {
		void question;
		if (asks) untrack(load);
	});

	function num(v: unknown) {
		if (typeof v !== 'number') return v === null || v === undefined ? '—' : String(v);
		const d = typeof p.decimals === 'number' ? p.decimals : Number.isInteger(v) ? 0 : 2;
		return new Intl.NumberFormat(i18n.locale, {
			minimumFractionDigits: d,
			maximumFractionDigits: d
		}).format(v);
	}

	// Charts: points come as {x, y}; dates become Date objects so the axis reads them.
	// A point with no x (an empty cell) is labelled "—" where x is a category
	// (pies, bars, text), and left out where x is a date or a number, so one
	// empty cell never breaks the whole page.
	const yesNo = (v: unknown) => t(String(v) === 'true' ? 'Yes' : 'No');
	const isoDate = /^\d{4}-\d\d-\d\dT/;
	const noX = (x: unknown) => x === null || x === undefined || x === '';
	const xIsCategory = $derived.by(() => {
		if (p.kind === 'pie' || p.kind === 'bar') return true;
		const first = ((data?.points ?? []) as { x: any }[]).find((pt) => !noX(pt.x))?.x;
		return first === undefined || typeof first === 'boolean' || (typeof first === 'string' && !isoDate.test(first));
	});
	// Over time each point is a day, a week, a month or a year (data.by), named
	// by its first day; a day says its year when the same one comes round again.
	const by = $derived<string>(data?.by ?? '');
	const everyX = $derived(((data?.points ?? []) as { x: any }[]).map((pt) => pt.x).filter((x) => !noX(x)));
	const long = $derived(!!by && Date.parse(everyX.at(-1)) - Date.parse(everyX[0]) > 330 * 864e5);
	function xOf(x: any) {
		if (noX(x)) return xIsCategory ? '—' : undefined;
		if (typeof x === 'boolean') return yesNo(x);
		if (typeof x !== 'string' || !isoDate.test(x)) return x;
		// Bars and slices name each date (the day alone when it has no time);
		// lines and areas place it on a time axis, a whole day at its own day.
		const day = dayOf(x);
		if (p.kind === 'pie' || p.kind === 'bar') return by && day ? periodLabel(localDay(day), by, i18n.locale, long) : dateLabel(x, i18n.locale);
		return day ? localDay(day) : new Date(x);
	}
	/** A period without a value (no average of nothing) stays without one. */
	const yOf = (y: unknown) => (typeof y === 'number' ? y : by && y === null && p.kind !== 'pie' ? null : Number(y));
	const points = $derived(
		((data?.points ?? []) as { x: any; y: any }[])
			.map((pt) => ({ x: xOf(pt.x), y: yOf(pt.y) }))
			.filter((pt) => pt.x !== undefined && (pt.y !== null || p.kind === 'bar'))
	);
	const palette = Array.from({ length: 8 }, (_, i) => `var(--chart-${i + 1})`);
	// With a series column, each of its values is a line or a bar colour: the
	// points {x, y, s} become one row per x with a field per series.
	const seriesNames = $derived((data?.series ?? []) as string[]);
	const byYesNo = $derived(seriesNames.every((name) => name === 'true' || name === 'false'));
	const rows = $derived.by(() => {
		if (!seriesNames.length) return points as Record<string, any>[];
		const byX = new Map<string, Record<string, any>>();
		((data?.points ?? []) as { x: any; y: any; s: string }[]).forEach((pt) => {
			const x = xOf(pt.x);
			if (x === undefined) return;
			const key = noX(pt.x) ? '' : String(pt.x);
			const none = by && data.none === null ? null : 0;
			const row = byX.get(key) ?? { x, ...Object.fromEntries(seriesNames.map((_, i) => ['s' + i, none])) };
			row['s' + seriesNames.indexOf(pt.s)] = yOf(pt.y);
			byX.set(key, row);
		});
		return [...byX.values()];
	});
	// The labels under a chart over time are its own periods, as many as fit.
	const axis = $derived.by(() => {
		if (!by) return {};
		if (p.kind === 'bar') return { xAxis: { tickOcclusion: true } };
		return { xAxis: { ticks: rows.map((r) => r.x), format: (d: Date) => periodLabel(d, by, i18n.locale, long), tickOcclusion: true } };
	});
	/** Room for half a label before the first point of a line and after the last. */
	const ends = $derived<[number, number] | undefined>(by && rows.length > 1 ? [14, 14] : undefined);
	/** What the box over a point says it is. */
	function pointName(x: unknown): string {
		if (!(x instanceof Date)) return by === 'week' && x !== '—' ? t('chart.weekOf', { day: String(x) }) : String(x);
		if (by) return pointName(periodLabel(x, by, i18n.locale, true));
		const whole = !x.getHours() && !x.getMinutes() && !x.getSeconds();
		return whole ? x.toLocaleDateString(i18n.locale, { dateStyle: 'short' }) : showDate(x.toISOString(), i18n.locale);
	}
	const series = $derived(
		seriesNames.length
			? seriesNames.map((name, i) => ({ key: 's' + i, label: byYesNo ? yesNo(name) : name, color: palette[i % palette.length] }))
			: [{ key: 'y', label: p.title || (p.y ? columnTitle(p.y) : t('Value')), color: 'var(--chart-1)' }]
	);
	const chartConfig = $derived(Object.fromEntries(series.map((s) => [s.key, { label: s.label, color: s.color }])) satisfies Chart.ChartConfig);
	const pieColors = palette;

	// Numbers and gauges: the colour of the highest limit the value reached.
	const TONE: Record<string, string> = { good: 'var(--success)', warn: 'var(--warning)', bad: 'var(--destructive)', accent: 'var(--primary)' };
	const tone = $derived.by(() => {
		const v = Number(data?.value);
		if (!Array.isArray(p.thresholds) || !Number.isFinite(v)) return '';
		let hit: { from: number; color: string } | undefined;
		for (const th of p.thresholds as { from: any; color: string }[]) {
			const from = Number(th.from);
			if (Number.isFinite(from) && v >= from && (!hit || from >= hit.from)) hit = { from, color: th.color };
		}
		return hit ? (TONE[hit.color] ?? '') : '';
	});
	// The small line under a number: its latest values, left to right.
	const spark = $derived.by(() => {
		const vals = ((data?.spark ?? []) as any[]).map(Number).filter(Number.isFinite);
		if (vals.length < 2) return '';
		const min = Math.min(...vals);
		const span = Math.max(...vals) - min || 1;
		return vals.map((v, i) => `${((i / (vals.length - 1)) * 100).toFixed(2)},${(26 - ((v - min) / span) * 24).toFixed(2)}`).join(' ');
	});
	// Gauges: how far the value is between min and max, 0–100.
	const filled = $derived.by(() => {
		const min = Number(p.min ?? 0);
		const max = Number(p.max ?? 100);
		const v = Number(data?.value);
		if (!Number.isFinite(v) || max <= min) return 0;
		return Math.min(100, Math.max(0, ((v - min) / (max - min)) * 100));
	});

	// Forms.
	let values = $state<Record<string, any>>({});
	let sending = $state(false);
	let sent = $state('');
	let missing = $state(''); // the required choice nobody made
	async function send(e: Event) {
		e.preventDefault();
		// The browser itself asks for the other required fields.
		const f = (p.fields ?? []).find((f: any) => f.type === 'select' && f.required && !values[f.column]);
		missing = f?.column ?? '';
		if (f) {
			document.getElementById(`${block.id}-${f.column}`)?.focus();
			return;
		}
		sending = true;
		try {
			const r = await submitForm(slug, block.id, $state.snapshot(values));
			sent = r.output || r.message || t(r.running ? 'app.goesOn' : 'Sent.');
			values = {};
			changed();
		} catch (err) {
			toast.error(err instanceof ApiError ? err.message : t('error.generic'));
		} finally {
			sending = false;
		}
	}

	// Video: the row a visitor picked from the block's list (newest when none).
	type VideoChoice = { id: string; title: string; name: string; src: string };
	let pickedVideo = $state('');
	const videoChoices = $derived((data?.choices ?? []) as VideoChoice[]);
	const videoNow = $derived(videoChoices.find((c) => c.id === pickedVideo));
	const videoSrc = $derived(ownHref(videoNow?.src ?? data?.src ?? ''));
	const videoCaption = $derived(videoNow ? videoNow.title || videoNow.name : data?.caption);

	let pressing = $state(false);
	async function press() {
		if (p.confirm && !(await confirmAction({ title: p.confirm, action: p.label || t('Run') })))
			return;
		pressing = true;
		try {
			const r = await pressButton(slug, block.id);
			toast.success(r.running ? t('app.goesOn') : r.output || r.message || t('Done.'));
			changed();
		} catch (err) {
			toast.error(err instanceof ApiError ? err.message : t('error.generic'));
			changed(); // part of it may have been done
		} finally {
			pressing = false;
		}
	}
</script>

{#snippet notice(text: string)}
	<Empty.Root class="h-full border border-dashed p-4">
		<Empty.Header><Empty.Description>{text}</Empty.Description></Empty.Header>
	</Empty.Root>
{/snippet}

{#snippet problem()}
	<Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert>
{/snippet}

{#if block.type === 'heading'}
	<div class="flex h-full flex-col justify-end gap-1">
		<h2 id={within && anchorOf(p.text ?? '')} class="scroll-mt-4 font-display text-2xl font-semibold tracking-tight text-balance sm:text-3xl">
			{p.text}
		</h2>
		{#if p.subtitle}<p class="text-muted-foreground">{p.subtitle}</p>{/if}
	</div>
{:else if block.type === 'text'}
	<div class="prose-app prose-agent text-pretty" use:mdActions use:enrich={p.text}>{@html markdown(p.text ?? '', within, true)}</div>
{:else if block.type === 'pages'}
	<SiteIndex groups={p.groups} />
{:else if block.type === 'divider'}
	<div class="app-row flex h-full items-center"><Separator /></div>
{:else if block.type === 'spacer'}
	<div class="h-full" aria-hidden="true"></div>
{:else if block.type === 'card'}
	<Card.Root class="relative gap-3 {p.image ? 'h-full overflow-hidden pt-0' : 'h-full'}">
		{#if p.image}
			<img src={safeHref(p.image)} alt="" class="max-h-[55%] min-h-0 w-full flex-1 object-cover" loading="lazy" />
		{/if}
		<Card.Header>
			{#if p.eyebrow}<Card.Description>{p.eyebrow}</Card.Description>{/if}
			<Card.Title class="font-display text-lg">{p.title}</Card.Title>
		</Card.Header>
		{#if p.text || p.link}
			<Card.Content class="flex flex-col gap-3">
				{#if p.text}<div class="prose-app prose-agent text-pretty text-muted-foreground" use:mdActions use:enrich={p.text}>{@html markdown(p.text, within, true)}</div>{/if}
				{#if p.link}
					<div class="app-row flex">
						<a href={linkTo(p.link)} class="card-link text-sm font-medium text-primary underline-offset-4 hover:underline" aria-label={p.linkLabel ? undefined : t('Open') + ': ' + (p.title ?? '')}>{p.linkLabel || t('Open')}</a>
					</div>
				{/if}
			</Card.Content>
		{/if}
	</Card.Root>
{:else if block.type === 'image'}
	{#if p.url}
		<img
			src={safeHref(p.url)}
			alt={p.alt ?? ''}
			class="size-full rounded-[var(--radius-panel)] {p.fit === 'contain'
				? 'object-contain'
				: 'object-cover'}"
			loading="lazy"
		/>
	{:else}
		{@render notice(t(lacks))}
	{/if}
{:else if block.type === 'video'}
	{#if lacks}
		{@render notice(t(lacks))}
	{:else if error}
		{@render problem()}
	{:else if !data}
		<Skeleton class="size-full" />
	{:else if data.empty}
		{@render notice(t('No video yet'))}
	{:else}
		<figure class="flex h-full min-h-0 flex-col gap-2">
			{#if p.title || videoCaption || data.download}
				<figcaption class="flex items-center gap-2">
					<span class="min-w-0 flex-1 truncate text-sm font-medium">{videoCaption || p.title}</span>
					{#if data.download}
						<Button href={videoSrc + '&download=1'} download variant="outline" size="sm">
							<Download data-icon="inline-start" />{t('Download')}
						</Button>
					{/if}
				</figcaption>
			{/if}
			<!-- svelte-ignore a11y_media_has_caption -->
			<video
				src={videoSrc}
				controls
				playsinline
				preload="metadata"
				class="min-h-0 w-full flex-1 rounded-[var(--radius-panel)] bg-black object-contain"
			></video>
			{#if videoChoices.length > 1}
				<div class="max-h-40 shrink-0 overflow-y-auto" aria-label={t('Videos')}>
					<Item.Group class="gap-1">
						{#each videoChoices as c, i (c.id)}
							{@const on = videoNow ? videoNow.id === c.id : i === 0}
							<Item.Root size="xs" variant={on ? 'muted' : 'default'}>
								{#snippet child({ props })}
									<button {...props} type="button" aria-pressed={on} class={cn(props.class as string, 'text-left hover:bg-muted')} onclick={() => (pickedVideo = c.id)}>
										<Item.Content class="min-w-0">
											<Item.Title class={cn('truncate', on && 'font-semibold')}>{c.title || c.name}</Item.Title>
											{#if c.title}<Item.Description class="truncate">{c.name}</Item.Description>{/if}
										</Item.Content>
									</button>
								{/snippet}
							</Item.Root>
						{/each}
					</Item.Group>
				</div>
			{/if}
		</figure>
	{/if}
{:else if block.type === 'button'}
	<div class="app-row flex h-full items-center">
		{#if p.link}
			<Button href={linkTo(p.link)} variant={p.variant || 'default'} size={p.big ? 'lg' : 'default'} class="w-full sm:w-auto">
				{p.label || t('Open')}
			</Button>
		{:else}
			<Button
				variant={p.variant || 'default'}
				size={p.big ? 'lg' : 'default'}
				class="w-full sm:w-auto"
				onclick={press}
				disabled={pressing || !(p.workflow || block.ready)}
			>
				{#if pressing}<Spinner data-icon="inline-start" />{/if}{p.label || t('Run')}
			</Button>
		{/if}
	</div>
{:else if block.type === 'form'}
	<Card.Root class="h-full overflow-auto">
		{#if p.title}<Card.Header><Card.Title>{p.title}</Card.Title></Card.Header>{/if}
		<Card.Content>
			{#if sent}
				<Alert><AlertDescription>{sent}</AlertDescription></Alert>
				<Button variant="link" class="mt-2 px-0" onclick={() => (sent = '')}>
					{t('Send another')}
				</Button>
			{:else}
				<form onsubmit={send}>
					<Field.FieldGroup>
						{#each p.fields ?? [] as f, i (i)}
							{@const id = `${block.id}-${f.column}`}
							<Field.Field orientation={f.type === 'boolean' ? 'horizontal' : 'vertical'} data-invalid={missing === f.column || undefined}>
								<Field.FieldLabel for={id}>
									{f.label || columnTitle(f.column)}{#if f.required}<span class="text-destructive">*</span>{/if}
								</Field.FieldLabel>
								{#if f.type === 'long'}
									<Textarea {id} required={f.required} bind:value={values[f.column]} />
								{:else if f.type === 'boolean'}
									<Switch
										{id}
										checked={!!values[f.column]}
										onCheckedChange={(v) => (values[f.column] = v)}
									/>
								{:else if f.type === 'select'}
									<OptionSelect
										{id}
										value={values[f.column] ?? ''}
										onValueChange={(v) => {
											values[f.column] = v;
											missing = '';
										}}
										placeholder={t('form.choose')}
										aria-invalid={missing === f.column || undefined}
										options={choicesOf(f.options).map((o) => ({ value: o, label: o }))}
									/>
									{#if missing === f.column}<Field.FieldError>{t('form.missing')}</Field.FieldError>{/if}
								{:else}
									<Input
										{id}
										required={f.required}
										type={f.type === 'email'
											? 'email'
											: f.type === 'number'
												? 'number'
												: f.type === 'date'
													? 'date'
													: 'text'}
										step="any"
										bind:value={values[f.column]}
									/>
								{/if}
							</Field.Field>
						{/each}
						<Button type="submit" class="self-start" disabled={sending}>
							{#if sending}<Spinner data-icon="inline-start" />{/if}{p.submit || t('Send')}
						</Button>
					</Field.FieldGroup>
				</form>
			{/if}
		</Card.Content>
	</Card.Root>
{:else if lacks}
	{@render notice(t(lacks))}
{:else if block.type === 'stat'}
	<Card.Root class="h-full justify-center gap-1 py-5">
		<Card.Header>
			<Card.Description>{label}</Card.Description>
			{#if error}{@render problem()}{:else if !data}<Skeleton class="h-9 w-24" />{:else}
				<Card.Title class="app-figure font-display text-3xl tabular-nums" style={tone ? `color: ${tone}` : undefined}>
					{p.prefix ?? ''}{num(data.value)}{p.suffix ?? ''}
				</Card.Title>
			{/if}
		</Card.Header>
		{#if spark}
			<svg viewBox="0 0 100 28" preserveAspectRatio="none" class="mt-1 h-9 w-full px-6" aria-hidden="true">
				<polyline
					points={spark}
					fill="none"
					stroke={tone || 'var(--chart-1)'}
					stroke-width="2"
					stroke-linejoin="round"
					stroke-linecap="round"
					vector-effect="non-scaling-stroke"
				/>
			</svg>
		{/if}
	</Card.Root>
{:else if block.type === 'gauge'}
	<Card.Root class="h-full justify-center gap-1 py-4">
		<Card.Content class="flex min-h-0 flex-1 flex-col items-center justify-center gap-1 px-4">
			{#if error}{@render problem()}{:else if !data}<Skeleton class="h-24 w-40" />{:else}
				<div class="relative w-full max-w-64">
					<svg viewBox="0 0 200 108" class="w-full" role="img" aria-label={`${label}: ${num(data.value)}`}>
						<path d="M 14 100 A 86 86 0 0 1 186 100" fill="none" stroke="var(--muted)" stroke-width="14" stroke-linecap="round" />
						<path
							d="M 14 100 A 86 86 0 0 1 186 100"
							fill="none"
							stroke={tone || 'var(--chart-1)'}
							stroke-width="14"
							stroke-linecap="round"
							pathLength="100"
							stroke-dasharray="{filled} 100"
							class="transition-[stroke-dasharray] duration-500 motion-reduce:transition-none"
						/>
					</svg>
					<div class="absolute inset-x-0 bottom-0 text-center">
						<div class="app-figure font-display text-2xl font-semibold tabular-nums">
							{p.prefix ?? ''}{num(data.value)}{p.suffix ?? ''}
						</div>
					</div>
				</div>
				<div class="flex w-full max-w-64 justify-between text-xs text-muted-foreground tabular-nums">
					<span>{num(Number(p.min ?? 0))}</span>
					<span class="truncate px-2 text-sm text-foreground">{label}</span>
					<span>{num(Number(p.max ?? 100))}</span>
				</div>
			{/if}
		</Card.Content>
	</Card.Root>
{:else if block.type === 'chart'}
	<Card.Root class="h-full gap-2 py-4">
		{#if p.title}<Card.Header class="px-4"><Card.Title>{p.title}</Card.Title></Card.Header>{/if}
		<Card.Content class="min-h-0 flex-1 px-4">
			{#if error}{@render problem()}{:else if !data}<Skeleton
					class="size-full"
				/>{:else if !points.length}
				{@render notice(t('No rows yet'))}
			{:else}
				<Chart.Container config={chartConfig} class="aspect-auto size-full">
					{#if p.kind === 'pie'}
						<PieChart data={points} key="x" value="y" cRange={pieColors} innerRadius={0.55} legend>
							{#snippet tooltip()}<Chart.Tooltip hideLabel />{/snippet}
						</PieChart>
					{:else if p.kind === 'bar'}
						<BarChart
							data={rows}
							x="x"
							xScale={scaleBand().padding(0.25)}
							axis="x"
							{series}
							seriesLayout={p.stacked ? 'stack' : 'group'}
							legend={seriesNames.length > 0}
							props={axis}
						>
							{#snippet tooltip()}<Chart.Tooltip labelFormatter={pointName} />{/snippet}
						</BarChart>
					{:else if p.kind === 'area'}
						<AreaChart data={rows} x="x" axis="x" {series} seriesLayout={p.stacked ? 'stack' : 'overlap'} legend={seriesNames.length > 0} points={rows.length === 1} xPadding={ends} props={axis}>
							{#snippet tooltip()}<Chart.Tooltip labelFormatter={pointName} />{/snippet}
						</AreaChart>
					{:else}
						<LineChart data={rows} x="x" axis="x" {series} legend={seriesNames.length > 0} points={rows.length === 1} xPadding={ends} props={axis}>
							{#snippet tooltip()}<Chart.Tooltip labelFormatter={pointName} />{/snippet}
						</LineChart>
					{/if}
				</Chart.Container>
			{/if}
		</Card.Content>
	</Card.Root>
{:else if block.type === 'table'}
	<Card.Root class="h-full gap-2 overflow-hidden py-4">
		{#if p.title}<Card.Header class="px-4"><Card.Title>{p.title}</Card.Title></Card.Header>{/if}
		<Card.Content class="min-h-0 flex-1 overflow-auto px-2">
			{#if error}{@render problem()}{:else if !data}<Skeleton
					class="h-24 w-full"
				/>{:else if !data.rows.length && !data.can?.includes('add')}
				{@render notice(t('No rows yet'))}
			{:else}
				<TableBlock {slug} block={block.id} {data} onchanged={changed} />
			{/if}
		</Card.Content>
	</Card.Root>
{:else if block.type === 'list'}
	<Card.Root class="h-full gap-2 overflow-hidden py-4">
		{#if p.title}<Card.Header class="px-4"><Card.Title>{p.title}</Card.Title></Card.Header>{/if}
		<Card.Content class="min-h-0 flex-1 overflow-auto px-2">
			{#if error}{@render problem()}{:else if !data}<Skeleton
					class="h-24 w-full"
				/>{:else if !data.rows.length}
				{@render notice(t('No rows yet'))}
			{:else}
				{@const type = (n: string) =>
					(data.columns.find((c: any) => c.name === n)?.type ?? 'text') as ColumnType}
				<Item.Group>
					{#each data.rows as r (r.id)}
						<Item.Root size="sm">
							<Item.Content class="min-w-0">
								<Item.Title class="truncate">
									{show(type(p.titleColumn), r[p.titleColumn])}
								</Item.Title>
								{#if p.subtitle}<Item.Description class="truncate">
										{show(type(p.subtitle), r[p.subtitle])}
									</Item.Description>{/if}
							</Item.Content>
							{#if p.meta}<Item.Actions class="text-muted-foreground tabular-nums">
									{show(type(p.meta), r[p.meta])}
								</Item.Actions>{/if}
						</Item.Root>
					{/each}
				</Item.Group>
			{/if}
		</Card.Content>
	</Card.Root>
{/if}
