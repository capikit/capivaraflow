<script lang="ts">
	import { untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import ResourceForm from './ResourceForm.svelte';
	import { newProjectId, scopeLabel } from '#lib/workspace/scope.svelte.js';
	import {
		kindPath,
		parseOne,
		patchOf,
		show,
		template,
		type Change,
		type Filled,
		type Kind,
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

	let form = $state<ResourceForm>();
	let start = $state.raw<Resource>({ kind: '', name: '' });
	let opened = $state(0);
	let changes = $state<Change[] | null>(null);
	let note = $state('');
	let filled = $state<Filled[]>([]);
	let error = $state('');
	let busy = $state(false);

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
			// What is made goes into the project the panel shows.
			if (!resource && !o.project && newProjectId()) o.project = scopeLabel();
			start = o;
			opened++;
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

	function body(): { path: string; method: 'POST' | 'PATCH'; data: unknown } {
		const o = form!.current();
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
		filled = out.filled ?? [];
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

</script>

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
					: t(`kind.${kind.name}.new`)}
			</Dialog.Title>
			<Dialog.Description>{t(`kind.${kind.name}.help`)}</Dialog.Description>
		</Dialog.Header>

		<!-- The form stays while the changes are reviewed, so Back finds it as it was. -->
		<div class={['flex min-h-0 flex-1 flex-col', changes !== null && 'hidden']}>
			{#key opened}<ResourceForm bind:this={form} {kind} {start} mode={resource ? 'edit' : 'create'} />{/key}
		</div>
		{#if changes === null}
			<!-- the form above -->
		{:else if !changes.length}
			<div class="rounded-md border px-4 py-6 text-center text-sm text-muted-foreground">
				<p>{note || t('infra.changes.none')}</p>
				{#if filled.length}
					<p class="mt-5 mb-2 text-xs">{t('infra.filled')}</p>
					<dl class="mx-auto grid w-fit grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1 text-left text-xs">
						{#each filled as f (f.what + f.value)}
							<dt>{t(`infra.filled.${f.what}`)}</dt>
							<dd class="font-mono text-foreground [overflow-wrap:anywhere]">{f.value}</dd>
						{/each}
					</dl>
				{/if}
			</div>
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
