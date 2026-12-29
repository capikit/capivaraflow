<script lang="ts">
	import { untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { actionKey } from './menu.js';
	import { argValues, kindPath, show, type Kind, type KindAction, type Resource } from './kinds.js';

	// One action of a resource (or of its whole kind): its arguments, then
	// what the server answered.
	let {
		open = $bindable(false),
		kind,
		action,
		resource = null,
		done
	}: { open?: boolean; kind: Kind; action: KindAction; resource?: Resource | null; done: () => unknown } = $props();

	let form = $state<Record<string, unknown>>({});
	let answer = $state<unknown>(undefined);
	let error = $state('');
	let busy = $state(false);
	const args = $derived(action.args ?? []);
	const label = $derived(t(actionKey(kind.name, action.name)));
	// attach chooses among the workspace's workflows.
	let workflows = $state<{ value: string; label: string }[]>([]);
	$effect(() => {
		if (!open || !args.some((a) => a.name === 'workflow')) return;
		untrack(async () => {
			try {
				const list = await api.get<{ id: string; name: string }[]>(wsPath('/workflows'));
				workflows = list.map((w) => ({ value: w.id, label: w.name }));
			} catch {
				workflows = [];
			}
		});
	});

	// Opening starts afresh; the resource reloading meanwhile changes nothing.
	$effect(() => {
		if (!open) return;
		untrack(() => {
			form = {};
			answer = undefined;
			error = '';
			// An action without arguments that only reads runs at once.
			if (!args.length && !action.write) run();
		});
	});

	async function run() {
		if (busy) return;
		busy = true;
		error = '';
		const base = resource ? kindPath(kind.name, resource.name) : kindPath(kind.name);
		try {
			answer = await api.post(wsPath(`${base}/actions/${action.name}`), { args: argValues(args, form) });
			if (action.write) {
				toast.success(t('infra.action.done', { action: label }));
				await done();
				// Turned on, turned off: the page shows it, there is nothing to read.
				if (answer && typeof answer === 'object' && 'action' in answer && 'kind' in answer) open = false;
			}
		} catch (e) {
			error = e instanceof ApiError ? e.message : t('error.generic');
		}
		busy = false;
	}
	// A plain message answer reads as a sentence; anything else as a file.
	const message = $derived(
		answer && typeof answer === 'object' && 'message' in answer && Object.keys(answer).length === 1
			? String((answer as { message: unknown }).message)
			: ''
	);
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="flex max-h-[92dvh] flex-col gap-4 sm:max-w-2xl">
		<Dialog.Header>
			<Dialog.Title>{label}{resource ? `: ${resource.name}` : ''}</Dialog.Title>
			<Dialog.Description>{tn(action.help)}</Dialog.Description>
		</Dialog.Header>
		{#if args.length}
			<Field.FieldGroup>
				{#each args as a (a.name)}
					{@const id = `arg-${a.name}`}
					<Field.Field orientation={a.type === 'bool' ? 'horizontal' : 'vertical'}>
						<Field.FieldContent>
							<Field.FieldLabel for={id}>{tn(a.label ?? a.name)}</Field.FieldLabel>
							<Field.FieldDescription class="text-xs">{tn(a.help)}</Field.FieldDescription>
						</Field.FieldContent>
						{#if a.type === 'bool'}
							<Switch {id} checked={!!form[a.name]} onCheckedChange={(v) => (form[a.name] = v)} />
						{:else if a.name === 'workflow' && workflows.length}
							<OptionSelect
								{id}
								value={String(form[a.name] ?? '')}
								options={workflows}
								onValueChange={(v) => (form[a.name] = v)}
							/>
						{:else if a.enum?.length}
							<OptionSelect
								{id}
								value={String(form[a.name] ?? '')}
								options={a.enum.map((v) => ({ value: v, label: v }))}
								onValueChange={(v) => (form[a.name] = v)}
							/>
						{:else}
							<Input {id} type={a.type === 'int' || a.type === 'number' ? 'number' : 'text'} bind:value={form[a.name]} />
						{/if}
					</Field.Field>
				{/each}
			</Field.FieldGroup>
		{/if}
		{#if error}
			<Alert.Root variant="destructive"><Alert.Description>{error}</Alert.Description></Alert.Root>
		{/if}
		{#if answer !== undefined}
			{#if message}
				<p class="text-sm">{message}</p>
			{:else}
				<pre class="min-h-0 flex-1 overflow-auto rounded-md border bg-muted/30 p-3 font-mono text-xs whitespace-pre-wrap">{show(answer)}</pre>
			{/if}
		{/if}
		<Dialog.Footer class="gap-2">
			<Button variant="outline" onclick={() => (open = false)}>{t('Close')}</Button>
			<!-- A change runs once: after it is done the button goes, so a second
			     click does not run it again (two job runs). -->
			{#if (args.length || action.write) && !(action.write && answer !== undefined)}
				<Button disabled={busy} onclick={run}>{label}</Button>
			{/if}
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
