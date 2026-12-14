<script lang="ts">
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
	import { Separator } from '#lib/components/ui/separator/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import { ApiError } from '#lib/api.js';
	import { t, i18n } from '#lib/i18n/index.svelte.js';
	import { markdown } from '#lib/editor/markdown.js';
	import { show } from '#lib/data/format.js';
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import type { AppBlock, ColumnType } from '#lib/types.js';
	import { appData, submitForm, pressButton } from './client.js';

	// Draws one block of an app page. Blocks bound to a table ask the server
	// for their data; it reads only what the block was set up to show.
	let { slug, block, version = 0 }: { slug: string; block: AppBlock; version?: number } = $props();
	const p = $derived(block.props ?? {});

	const needsData = $derived(
		(['stat', 'chart', 'table', 'list'].includes(block.type) && !!p.table) ||
			(block.type === 'video' && !!p.volume && (!!p.file || !!p.table))
	);
	let data = $state<any>(null);
	let error = $state('');
	$effect(() => {
		// Reload when the block's settings or the version (a save, a refresh) change.
		void JSON.stringify(p);
		void version;
		if (!needsData) return;
		appData(slug, block.id)
			.then((d) => {
				data = d;
				error = '';
			})
			.catch((e) => (error = e instanceof ApiError ? e.message : String(e)));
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
	const points = $derived(
		((data?.points ?? []) as { x: any; y: any }[]).map((pt) => ({
			x: typeof pt.x === 'string' && /^\d{4}-\d\d-\d\dT/.test(pt.x) ? new Date(pt.x) : pt.x,
			y: typeof pt.y === 'number' ? pt.y : Number(pt.y)
		}))
	);
	const chartConfig = $derived({
		y: { label: p.title || p.y || t('Value'), color: 'var(--chart-1)' }
	} satisfies Chart.ChartConfig);
	const series = $derived([{ key: 'y', label: chartConfig.y.label, color: chartConfig.y.color }]);
	const pieColors = [
		'var(--chart-1)',
		'var(--chart-2)',
		'var(--chart-3)',
		'var(--chart-4)',
		'var(--chart-5)'
	];

	// Forms.
	let values = $state<Record<string, any>>({});
	let sending = $state(false);
	let sent = $state('');
	async function send(e: Event) {
		e.preventDefault();
		sending = true;
		try {
			const r = await submitForm(slug, block.id, $state.snapshot(values));
			sent = r.output || r.message || t('Sent.');
			values = {};
		} catch (err) {
			toast.error(err instanceof ApiError ? err.message : t('error.generic'));
		} finally {
			sending = false;
		}
	}

	let pressing = $state(false);
	async function press() {
		if (p.confirm && !(await confirmAction({ title: p.confirm, action: p.label || t('Run') })))
			return;
		pressing = true;
		try {
			const r = await pressButton(slug, block.id);
			toast.success(r.output || r.message || t('Done.'));
		} catch (err) {
			toast.error(err instanceof ApiError ? err.message : t('error.generic'));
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
		<h2 class="font-display text-2xl font-semibold tracking-tight text-balance sm:text-3xl">
			{p.text}
		</h2>
		{#if p.subtitle}<p class="text-muted-foreground">{p.subtitle}</p>{/if}
	</div>
{:else if block.type === 'text'}
	<div class="prose-app h-full overflow-auto text-pretty">{@html markdown(p.text ?? '')}</div>
{:else if block.type === 'divider'}
	<div class="flex h-full items-center"><Separator /></div>
{:else if block.type === 'image'}
	{#if p.url}
		<img
			src={p.url}
			alt={p.alt ?? ''}
			class="size-full rounded-[var(--radius-panel)] {p.fit === 'contain'
				? 'object-contain'
				: 'object-cover'}"
			loading="lazy"
		/>
	{:else}
		{@render notice(t('Set the image address'))}
	{/if}
{:else if block.type === 'video'}
	{#if !p.volume || (!p.file && !p.table)}
		{@render notice(t('Choose the volume and the video file'))}
	{:else if error}
		{@render problem()}
	{:else if !data}
		<Skeleton class="size-full" />
	{:else if data.empty}
		{@render notice(t('No video yet'))}
	{:else}
		<figure class="flex h-full min-h-0 flex-col gap-2">
			{#if p.title || data.caption}
				<figcaption class="truncate text-sm font-medium">{data.caption || p.title}</figcaption>
			{/if}
			<!-- svelte-ignore a11y_media_has_caption -->
			<video
				src={data.src}
				controls
				playsinline
				preload="metadata"
				class="min-h-0 w-full flex-1 rounded-[var(--radius-panel)] bg-black object-contain"
			></video>
		</figure>
	{/if}
{:else if block.type === 'button'}
	<div class="flex h-full items-center">
		<Button class="w-full sm:w-auto" onclick={press} disabled={pressing || !p.workflow}>
			{#if pressing}<Spinner data-icon="inline-start" />{/if}{p.label || t('Run')}
		</Button>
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
							<Field.Field orientation={f.type === 'boolean' ? 'horizontal' : 'vertical'}>
								<Field.FieldLabel for={id}>
									{f.label || f.column}{#if f.required}<span class="text-destructive">*</span>{/if}
								</Field.FieldLabel>
								{#if f.type === 'long'}
									<Textarea {id} required={f.required} bind:value={values[f.column]} />
								{:else if f.type === 'boolean'}
									<Switch
										{id}
										checked={!!values[f.column]}
										onCheckedChange={(v) => (values[f.column] = v)}
									/>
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
{:else if !p.table}
	{@render notice(t('Choose a table in the block settings'))}
{:else if block.type === 'stat'}
	<Card.Root class="h-full justify-center gap-1 py-5">
		<Card.Header>
			<Card.Description>{p.label || p.table}</Card.Description>
			{#if error}{@render problem()}{:else if !data}<Skeleton class="h-9 w-24" />{:else}
				<Card.Title class="font-display text-3xl tabular-nums">
					{p.prefix ?? ''}{num(data.value)}{p.suffix ?? ''}
				</Card.Title>
			{/if}
		</Card.Header>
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
						<BarChart data={points} x="x" xScale={scaleBand().padding(0.25)} axis="x" {series}>
							{#snippet tooltip()}<Chart.Tooltip />{/snippet}
						</BarChart>
					{:else if p.kind === 'area'}
						<AreaChart data={points} x="x" axis="x" {series}>
							{#snippet tooltip()}<Chart.Tooltip />{/snippet}
						</AreaChart>
					{:else}
						<LineChart data={points} x="x" axis="x" {series}>
							{#snippet tooltip()}<Chart.Tooltip />{/snippet}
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
				/>{:else if !data.rows.length}
				{@render notice(t('No rows yet'))}
			{:else}
				<Table.Root>
					<Table.Header>
						<Table.Row>
							{#each data.columns as c (c.name)}<Table.Head
									class={c.type === 'number' ? 'text-right' : ''}
								>
									{c.name}
								</Table.Head>{/each}
						</Table.Row>
					</Table.Header>
					<Table.Body>
						{#each data.rows as r (r.id)}
							<Table.Row>
								{#each data.columns as c (c.name)}
									<Table.Cell
										class={c.type === 'number' ? 'text-right tabular-nums' : 'max-w-72 truncate'}
									>
										{show(c.type as ColumnType, r[c.name])}
									</Table.Cell>
								{/each}
							</Table.Row>
						{/each}
					</Table.Body>
				</Table.Root>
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
