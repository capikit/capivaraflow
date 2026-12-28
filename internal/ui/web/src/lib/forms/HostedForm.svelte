<script lang="ts">
	import { CircleCheck, FlaskConical } from '@lucide/svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { api, ApiError } from '#lib/api.js';
	import { t } from '#lib/i18n/index.svelte.js';

	// A form a workflow publishes (its trigger "On form sent"), as anyone with
	// the address sees it. test: the draft form at /form-test/<path>.
	interface FormField {
		name: string;
		label: string;
		type: 'text' | 'email' | 'number' | 'textarea' | 'select' | 'checkbox' | 'date';
		required: boolean;
		options?: string[];
		placeholder?: string;
	}
	interface HostedForm {
		title: string;
		description: string;
		fields: FormField[];
		submitLabel: string;
		afterSubmit: 'message' | 'redirect';
		message: string;
		redirectUrl?: string;
	}

	let { path, test = false }: { path: string; test?: boolean } = $props();

	let form = $state<HostedForm | null>(null);
	let missing = $state('');
	let values = $state<Record<string, any>>({});
	let problems = $state<Record<string, string>>({});
	let sending = $state(false);
	let sent = $state('');
	let failure = $state('');

	const endpoint = $derived(
		`/forms/${path.split('/').map(encodeURIComponent).join('/')}${test ? '?test=1' : ''}`
	);

	function reset(f: HostedForm) {
		const v: Record<string, any> = {};
		for (const ff of f.fields) v[ff.name] = ff.type === 'checkbox' ? false : '';
		values = v;
		problems = {};
	}

	$effect(() => {
		api
			.get<{ form: HostedForm }>(endpoint)
			.then((r) => {
				form = r.form;
				reset(r.form);
			})
			.catch((e) => (missing = e instanceof ApiError ? e.message : t('error.generic')));
	});

	// The words a form starts with are read in the language of who opens it;
	// the ones its author wrote, as they are.
	const words = (written: string, standard: string, key: string) => (!written || written === standard ? t(key) : written);

	const problemText = (p: string) => t('form.problem.' + p.replaceAll(' ', '_'));

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		if (!form) return;
		sending = true;
		failure = '';
		problems = {};
		try {
			const r = await api.post<{ message: string; redirectUrl?: string }>(endpoint, { values });
			if (r.redirectUrl && /^https?:\/\//.test(r.redirectUrl)) {
				location.href = r.redirectUrl;
				return;
			}
			sent = words(r.message, 'Thank you! Your answer was sent.', 'form.sent');
		} catch (err) {
			if (err instanceof ApiError && err.body?.fields) problems = err.body.fields;
			else failure = err instanceof ApiError ? err.message : t('error.generic');
		} finally {
			sending = false;
		}
	}
</script>

<svelte:head><title>{form?.title || t('form.untitled')}</title></svelte:head>

<div class="min-h-dvh bg-muted/40 px-4 py-8 sm:py-14">
	<div class="mx-auto flex w-full max-w-xl flex-col gap-4">
		{#if test}
			<div
				class="flex items-center gap-2 rounded-lg border border-dashed bg-background px-3 py-2 text-[13px] text-muted-foreground"
				role="note"
			>
				<FlaskConical class="size-4 shrink-0" />{t('form.testBanner')}
			</div>
		{/if}
		{#if missing}
			<Empty.Root class="rounded-xl border bg-background">
				<Empty.Header>
					<Empty.Title>{t('form.notFound')}</Empty.Title>
					<Empty.Description>{missing}</Empty.Description>
				</Empty.Header>
			</Empty.Root>
		{:else if !form}
			<Card.Root>
				<Card.Header><Skeleton class="h-7 w-48" /><Skeleton class="h-4 w-72" /></Card.Header>
				<Card.Content class="grid gap-4"><Skeleton class="h-9 w-full" /><Skeleton class="h-24 w-full" /></Card.Content>
			</Card.Root>
		{:else if sent}
			<Card.Root>
				<Card.Content class="flex flex-col items-center gap-3 py-10 text-center">
					<CircleCheck class="size-10 text-success" />
					<p class="max-w-sm text-[15px] whitespace-pre-line text-balance">{sent}</p>
					<Button
						variant="outline"
						size="sm"
						class="mt-2"
						onclick={() => {
							sent = '';
							if (form) reset(form);
						}}
					>
						{t('form.again')}
					</Button>
				</Card.Content>
			</Card.Root>
		{:else}
			<Card.Root>
				<Card.Header>
					<Card.Title class="font-display text-2xl tracking-tight">{form.title || t('form.untitled')}</Card.Title>
					{#if form.description}
						<Card.Description class="text-[14px] whitespace-pre-line">{form.description}</Card.Description>
					{/if}
				</Card.Header>
				<Card.Content>
					<form onsubmit={submit} novalidate class="grid gap-6">
						<Field.Group>
							{#each form.fields as f (f.name)}
								{@const id = 'f-' + f.name}
								{@const problem = problems[f.name]}
								{#if f.type === 'checkbox'}
									<Field.Field orientation="horizontal" data-invalid={problem ? 'true' : undefined}>
										<Checkbox
											{id}
											bind:checked={values[f.name]}
											aria-invalid={problem ? 'true' : undefined}
										/>
										<Field.Label for={id} class="font-normal">
											{f.label}{#if f.required}<span class="text-destructive" aria-hidden="true">*</span>{/if}
										</Field.Label>
									</Field.Field>
									{#if problem}<Field.Error>{problemText(problem)}</Field.Error>{/if}
								{:else}
									<Field.Field data-invalid={problem ? 'true' : undefined}>
										<Field.Label for={id}>
											{f.label}{#if f.required}<span class="text-destructive" aria-hidden="true"> *</span>{/if}
										</Field.Label>
										{#if f.type === 'textarea'}
											<Textarea
												{id}
												rows={4}
												bind:value={values[f.name]}
												placeholder={f.placeholder}
												required={f.required}
												aria-invalid={problem ? 'true' : undefined}
											/>
										{:else if f.type === 'select'}
											<OptionSelect
												{id}
												bind:value={values[f.name]}
												options={(f.options ?? []).map((o) => ({ value: o, label: o }))}
												placeholder={f.placeholder || t('form.choose')}
												aria-label={f.label}
											/>
										{:else}
											<Input
												{id}
												type={f.type}
												inputmode={f.type === 'number' ? 'decimal' : undefined}
												autocomplete={f.type === 'email' ? 'email' : undefined}
												bind:value={values[f.name]}
												placeholder={f.placeholder}
												required={f.required}
												aria-invalid={problem ? 'true' : undefined}
											/>
										{/if}
										{#if problem}<Field.Error>{problemText(problem)}</Field.Error>{/if}
									</Field.Field>
								{/if}
							{/each}
						</Field.Group>
						{#if failure}<p class="text-sm text-destructive" role="alert">{failure}</p>{/if}
						<Button type="submit" class="w-full sm:w-auto sm:justify-self-start" disabled={sending}>
							{#if sending}<Spinner />{/if}{words(form.submitLabel, 'Send', 'form.send')}
						</Button>
					</form>
				</Card.Content>
			</Card.Root>
		{/if}
		<p class="text-center text-xs text-muted-foreground">{t('form.poweredBy')}</p>
	</div>
</div>
