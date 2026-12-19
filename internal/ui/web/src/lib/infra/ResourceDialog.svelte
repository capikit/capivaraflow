<script lang="ts">
	import { untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import CodeField from '#lib/editor/CodeField.svelte';
	import { scope } from '#lib/workspace/scope.svelte.js';
	import FieldInput from './FieldInput.svelte';
	import {
		kindPath,
		parseOne,
		patchOf,
		sectionsOf,
		show,
		template,
		toYAML,
		type Change,
		type Kind,
		type KindField,
		type Outcome,
		type Resource
	} from './kinds.js';

	// Create or edit a resource in a large centered window (the whole screen
	// on a phone): its fields in tabs by section, or the same resource as
	// YAML. Saving first shows what would change.
	let {
		open = $bindable(false),
		kind,
		resource = null,
		saved
	}: { open?: boolean; kind: Kind; resource?: Resource | null; saved: () => unknown } = $props();

	let obj = $state<Resource>({ kind: '', name: '' });
	let text = $state('');
	let tab = $state('general');
	let changes = $state<Change[] | null>(null);
	let note = $state('');
	let error = $state('');
	let busy = $state(false);

	const sections = $derived(sectionsOf(kind));
	const labelsField: KindField = { name: 'labels', type: 'map', help: '' };

	let base: Resource | null = null;
	// Opening starts from the resource as it is then; a list or page that
	// reloads it meanwhile does not touch what is being typed.
	$effect(() => {
		if (!open) return;
		untrack(() => {
			const o = resource ? strip(resource) : parseOne(template(kind));
			// The changes are counted from this copy: a stop or an edit made
			// elsewhere while the window is open is not undone by Save.
			base = resource ? $state.snapshot(resource) : null;
			if (!o.name) o.name = '';
			obj = o;
			text = '';
			tab = 'general';
			changes = null;
			error = '';
		});
	});

	// A change's field by its label: "env" shows as "Environment variables",
	// and "data.LOG_LEVEL" as "Keys and values › LOG_LEVEL".
	const fieldLabel = (path: string) => {
		const [top, ...rest] = path.split('.');
		const f = kind.fields.find((x) => x.name === top);
		const name = f?.label ? tn(f.label) : top === 'labels' ? t('Labels') : top === 'project' ? t('Project') : top;
		return [name, ...rest].join(' › ');
	};

	function strip(r: Resource): Resource {
		const copy = structuredClone($state.snapshot(r)) as Resource;
		delete copy.status;
		delete copy.meta;
		return copy;
	}

	function set(name: string, v: unknown) {
		const next = { ...obj };
		if (v === undefined) delete next[name];
		else next[name] = v;
		obj = next;
	}

	/** Moving between the form and YAML carries the resource over; YAML that
	 * does not parse keeps the YAML tab open. */
	function switchTab(next: string) {
		if (tab === 'yaml' && next !== 'yaml') {
			try {
				obj = parseOne(text);
				error = '';
			} catch {
				error = t('infra.yaml.invalid');
				return;
			}
		}
		if (next === 'yaml') text = toYAML(obj, kind);
		tab = next;
	}

	function current(): Resource {
		return tab === 'yaml' ? parseOne(text) : obj;
	}

	function body(): { path: string; method: 'POST' | 'PATCH'; data: unknown } {
		const o = current();
		if (resource) return { path: kindPath(kind.name, resource.name), method: 'PATCH', data: patchOf(base ?? resource, o) };
		return { path: kindPath(kind.name), method: 'POST', data: { ...o, kind: kind.name } };
	}

	async function send(dry: boolean): Promise<Outcome | null> {
		error = '';
		let req;
		try {
			req = body();
		} catch {
			error = t('infra.yaml.invalid');
			return null;
		}
		const path = wsPath(req.path + (dry ? '?dryRun=1' : ''));
		try {
			return req.method === 'POST' ? await api.post<Outcome>(path, req.data) : await api.patch<Outcome>(path, req.data);
		} catch (e) {
			error = e instanceof ApiError ? e.message : t('error.generic');
			return null;
		}
	}

	async function review() {
		busy = true;
		const out = await send(true);
		busy = false;
		if (!out) return;
		changes = out.changes ?? [];
		note = out.action === 'created' ? t('infra.changes.create', { name: out.name }) : '';
	}

	async function save() {
		busy = true;
		const out = await send(false);
		busy = false;
		if (!out) return;
		toast.success(t(`infra.outcome.${out.action}`, { name: out.name }));
		open = false;
		await saved();
	}

	const wide = (f: KindField) => ['map', 'strings', 'object'].includes(f.type) || f.name === 'dockerfile' || f.name === 'recipe';

	const projectOptions = $derived([
		{ value: '', label: t('infra.project.none') },
		...scope.projects.map((p) => ({ value: p.name, label: p.name }))
	]);
</script>

{#snippet fieldRow(f: KindField)}
	{@const id = `rf-${f.name}`}
	<Field.Field orientation={f.type === 'bool' ? 'horizontal' : 'vertical'}>
		<Field.FieldContent>
			<Field.FieldLabel for={id}>{tn(f.label ?? f.name)}</Field.FieldLabel>
			<Field.FieldDescription class="text-xs">
				{tn(f.help)}{#if f.writeOnly && resource}{' '}{t('infra.writeOnly.note')}{/if}
			</Field.FieldDescription>
		</Field.FieldContent>
		<FieldInput field={f} value={obj[f.name]} {id} onchange={(v) => set(f.name, v)} />
	</Field.Field>
{/snippet}

<Dialog.Root bind:open>
	<Dialog.Content
		class={[
			'flex max-h-[92dvh] flex-col gap-4 sm:max-w-4xl max-sm:h-dvh max-sm:max-h-dvh max-sm:max-w-none max-sm:rounded-none',
			// The form keeps one height across its tabs; the review fits its table.
			!changes && 'sm:h-[min(44rem,92dvh)]'
		]}
	>
		<Dialog.Header>
			<Dialog.Title>
				{resource
					? t('infra.edit.title', { kind: t(`kind.${kind.name}`), name: resource.name })
					: t('infra.new', { kind: t(`kind.${kind.name}`) })}
			</Dialog.Title>
			<Dialog.Description>{tn(kind.help)}</Dialog.Description>
		</Dialog.Header>

		{#if changes === null}
			<Tabs.Root value={tab} onValueChange={switchTab} class="flex min-h-0 flex-1 flex-col gap-3">
				<div class="-mx-1 shrink-0 overflow-x-auto overflow-y-hidden px-1 pb-1">
				<Tabs.List class="w-max justify-start">
					{#each sections as s (s)}
						<Tabs.Trigger value={s}>{t(`infra.section.${s}`)}</Tabs.Trigger>
					{/each}
					<Tabs.Trigger value="yaml">YAML</Tabs.Trigger>
				</Tabs.List>
				</div>
				<div class="min-h-0 flex-1 overflow-x-hidden overflow-y-auto pr-1">
					{#if tab === 'yaml'}
						<CodeField class="min-h-80" value={text} language="yaml" title={kind.name + '.yaml'} onchange={(v) => (text = v)} />
						<p class="mt-2 text-xs text-muted-foreground">{t('infra.yaml.body')}</p>
					{:else}
						<Field.FieldGroup class="grid gap-5 md:grid-cols-2">
							{#if tab === 'general'}
								<Field.Field>
									<Field.FieldLabel for="rf-name">{t('Name')}</Field.FieldLabel>
									<Input
										id="rf-name"
										value={obj.name}
										disabled={!!resource}
										autocomplete="off"
										oninput={(e) => set('name', (e.currentTarget as HTMLInputElement).value)}
									/>
								</Field.Field>
								<Field.Field>
									<Field.FieldLabel for="rf-project">{t('Project')}</Field.FieldLabel>
									<OptionSelect
										id="rf-project"
										value={obj.project ?? ''}
										options={projectOptions}
										onValueChange={(v) => set('project', v || undefined)}
									/>
								</Field.Field>
							{/if}
							{#each kind.fields.filter((f) => (f.section || 'general') === tab) as f (f.name)}
								<div class={wide(f) ? 'md:col-span-2' : ''}>
									{@render fieldRow(f)}
								</div>
							{/each}
							{#if tab === 'general'}
								<div class="md:col-span-2">
									<Field.Field>
										<Field.FieldContent>
											<Field.FieldLabel for="rf-labels">{t('Labels')}</Field.FieldLabel>
											<Field.FieldDescription class="text-xs">{t('infra.labels.help')}</Field.FieldDescription>
										</Field.FieldContent>
										<FieldInput field={labelsField} value={obj.labels} id="rf-labels" onchange={(v) => set('labels', v)} />
									</Field.Field>
								</div>
							{/if}
						</Field.FieldGroup>
					{/if}
				</div>
			</Tabs.Root>
		{:else if !changes.length}
			<p class="rounded-md border px-3 py-6 text-center text-sm text-muted-foreground">{note || t('infra.changes.none')}</p>
		{:else}
			<div class="min-h-0 flex-1 overflow-auto rounded-md border">
				<table class="w-full text-left text-[13px]">
					<thead class="list-head">
						<tr><th class="px-3 py-2">{t('Field')}</th><th class="px-3 py-2">{t('Now')}</th><th class="px-3 py-2">{t('After')}</th></tr>
					</thead>
					<tbody>
						{#each changes as c (c.field)}
							<tr class="border-t align-top">
								<td class="px-3 py-2 text-xs">{fieldLabel(c.field)}</td>
								<td class="px-3 py-2"><pre class="text-xs whitespace-pre-wrap text-muted-foreground">{show(c.before)}</pre></td>
								<td class="px-3 py-2"><pre class="text-xs whitespace-pre-wrap">{show(c.after)}</pre></td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}

		{#if error}
			<Alert.Root variant="destructive"><Alert.Description>{error}</Alert.Description></Alert.Root>
		{/if}

		<Dialog.Footer class="gap-2">
			{#if changes === null}
				<Button variant="outline" onclick={() => (open = false)}>{t('Cancel')}</Button>
				<Button disabled={busy} onclick={review}>{t('infra.review')}</Button>
			{:else}
				<Button variant="outline" onclick={() => (changes = null)}>{t('Back')}</Button>
				<Button disabled={busy || (!!resource && !changes.length)} onclick={save}>
					{resource ? t('Save') : t('Create')}
				</Button>
			{/if}
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
