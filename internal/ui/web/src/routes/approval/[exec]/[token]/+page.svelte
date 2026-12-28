<script lang="ts">
	import { page } from '$app/state';
	import { Check, CircleCheck, Clock, X } from '@lucide/svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { api, ApiError } from '#lib/api.js';
	import { t, i18n } from '#lib/i18n/index.svelte.js';

	// The page a person opens from the link a workflow sent them
	// ({{ $execution.approvalUrl }}) to answer its "Ask for approval" steps.
	interface Approval {
		id: string;
		nodeName: string;
		createdAt: string;
		deadline?: string;
		info: {
			title?: string;
			message?: string;
			approveLabel?: string;
			rejectLabel?: string;
			comment?: 'none' | 'optional' | 'required';
			data?: Record<string, unknown>;
		};
	}

	const base = $derived(
		`/approvals/${encodeURIComponent(page.params.exec ?? '')}/${encodeURIComponent(page.params.token ?? '')}`
	);
	let list = $state<Approval[] | null>(null);
	let missing = $state('');
	let comments = $state<Record<string, string>>({});
	let answered = $state<Record<string, string>>({});
	let errors = $state<Record<string, string>>({});
	let busy = $state('');

	$effect(() => {
		api
			.get<{ approvals: Approval[] }>(base)
			.then((r) => (list = r.approvals))
			.catch((e) => (missing = e instanceof ApiError ? e.message : t('error.generic')));
	});

	const when = (s: string) =>
		new Intl.DateTimeFormat(i18n.locale, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(s));
	/** A value as people read it: yes and no, dates in their own way, lists with commas. */
	function show(v: unknown): string {
		if (v === null || v === undefined || v === '') return '—';
		if (typeof v === 'boolean') return t(v ? 'yes' : 'no');
		if (typeof v === 'number') return v.toLocaleString(i18n.locale, { useGrouping: false, maximumFractionDigits: 20 }); // it may be a year or an order's number
		if (Array.isArray(v)) return v.map(show).join(', ');
		if (typeof v !== 'string') return JSON.stringify(v);
		if (/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(:\d{2}(\.\d+)?)?(Z|[+-]\d{2}:\d{2})$/.test(v)) return when(v);
		if (/^\d{4}-\d{2}-\d{2}$/.test(v)) return new Intl.DateTimeFormat(i18n.locale, { dateStyle: 'medium' }).format(new Date(v + 'T12:00:00'));
		return v;
	}
	/** full_name and fullName → Full name. */
	function readable(name: string): string {
		if (name === 'submittedAt') return t('approval.submittedAt');
		const words = name.replace(/[_-]+/g, ' ').replace(/([a-z\d])([A-Z])/g, (_, a: string, b: string) => `${a} ${b.toLowerCase()}`).trim();
		return words ? words[0].toUpperCase() + words.slice(1) : name;
	}

	async function answer(a: Approval, decision: 'approved' | 'rejected') {
		const comment = (comments[a.id] ?? '').trim();
		if (a.info.comment === 'required' && !comment) {
			errors[a.id] = t('approval.commentRequired');
			return;
		}
		busy = a.id + decision;
		errors[a.id] = '';
		try {
			await api.post(base, { waitId: a.id, decision, comment });
			answered[a.id] = decision;
		} catch (e) {
			errors[a.id] = e instanceof ApiError ? e.message : t('error.generic');
		} finally {
			busy = '';
		}
	}
</script>

<svelte:head><title>{t('approval.title')}</title></svelte:head>

<div class="min-h-dvh bg-muted/40 px-4 py-8 sm:py-14">
	<div class="mx-auto flex w-full max-w-xl flex-col gap-4">
		{#if missing}
			<Empty.Root class="rounded-xl border bg-background">
				<Empty.Header>
					<Empty.Title>{t('approval.notFound')}</Empty.Title>
					<Empty.Description>{missing}</Empty.Description>
				</Empty.Header>
			</Empty.Root>
		{:else if !list}
			<Card.Root>
				<Card.Header><Skeleton class="h-7 w-48" /><Skeleton class="h-4 w-72" /></Card.Header>
			</Card.Root>
		{:else if !list.length}
			<Empty.Root class="rounded-xl border bg-background">
				<Empty.Header>
					<Empty.Media variant="icon"><CircleCheck /></Empty.Media>
					<Empty.Title>{t('approval.none')}</Empty.Title>
					<Empty.Description>{t('approval.none.body')}</Empty.Description>
				</Empty.Header>
			</Empty.Root>
		{:else}
			{#each list as a (a.id)}
				<Card.Root>
					<Card.Header>
						<Card.Title class="font-display text-xl tracking-tight">{a.info.title || t('approval.title')}</Card.Title>
						<Card.Description class="flex flex-wrap items-center gap-x-3 gap-y-1">
							<span>{a.nodeName}</span>
							{#if a.deadline}
								<span class="inline-flex items-center gap-1"><Clock class="size-3.5" />{t('approval.until', { at: when(a.deadline) })}</span>
							{/if}
						</Card.Description>
					</Card.Header>
					<Card.Content class="grid gap-5">
						{#if a.info.message}<p class="text-[15px] whitespace-pre-line">{a.info.message}</p>{/if}
						{#if a.info.data && Object.keys(a.info.data).length}
							<dl class="grid grid-cols-[minmax(0,1fr)_minmax(0,2fr)] gap-x-4 gap-y-1.5 rounded-lg border bg-muted/40 p-3 text-[13px]">
								{#each Object.entries(a.info.data) as [k, v] (k)}
									<dt class="break-words text-muted-foreground">{readable(k)}</dt>
									<dd class="break-words">{show(v)}</dd>
								{/each}
							</dl>
						{/if}
						{#if answered[a.id]}
							<p class="flex items-center gap-2 text-[15px] font-medium" role="status">
								{#if answered[a.id] === 'approved'}<Check class="size-5 text-success" />{t('approval.approved')}
								{:else}<X class="size-5 text-destructive" />{t('approval.rejected')}{/if}
							</p>
						{:else}
							{#if a.info.comment !== 'none'}
								<Field.Field data-invalid={errors[a.id] ? 'true' : undefined}>
									<Field.Label for="c-{a.id}">
										{t('approval.comment')}{#if a.info.comment === 'required'}<span class="text-destructive" aria-hidden="true"> *</span>{/if}
									</Field.Label>
									<Textarea id="c-{a.id}" rows={3} bind:value={comments[a.id]} />
								</Field.Field>
							{/if}
							{#if errors[a.id]}<p class="text-sm text-destructive" role="alert">{errors[a.id]}</p>{/if}
							<div class="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
								<Button variant="outline" disabled={!!busy} onclick={() => answer(a, 'rejected')}>
									<X data-icon="inline-start" />{a.info.rejectLabel || t('approval.reject')}
								</Button>
								<Button disabled={!!busy} onclick={() => answer(a, 'approved')}>
									<Check data-icon="inline-start" />{a.info.approveLabel || t('approval.approve')}
								</Button>
							</div>
						{/if}
					</Card.Content>
				</Card.Root>
			{/each}
		{/if}
		<p class="text-center text-xs text-muted-foreground">{t('form.poweredBy')}</p>
	</div>
</div>
