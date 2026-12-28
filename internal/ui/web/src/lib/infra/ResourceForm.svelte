<script lang="ts">
	import { untrack } from 'svelte';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import CodeField from '#lib/editor/CodeField.svelte';
	import { scope } from '#lib/workspace/scope.svelte.js';
	import FieldInput from './FieldInput.svelte';
	import TargetField from './TargetField.svelte';
	import TemplatePicker from './TemplatePicker.svelte';
	import { choicesFor } from './choices.js';
	import type { Choices } from './templates.js';
	import { parseOne, sectionsOf, toYAML, type Kind, type KindField, type Resource } from './kinds.js';

	// A resource as fields in tabs by section, or as YAML: the same form in
	// the Infrastructure page and in the step of a workflow that declares it.
	let {
		kind,
		start,
		text: startText = '',
		mode
	}: {
		kind: Kind;
		start: Resource;
		/** A file that does not parse: the form opens in its YAML. */
		text?: string;
		/** create a new one, edit one that exists, or declare it in a step. */
		mode: 'create' | 'edit' | 'step';
	} = $props();

	// Taken once: a list or page that reloads the resource meanwhile does
	// not touch what is being typed.
	let obj = $state<Resource>(untrack(() => start));
	let text = $state(untrack(() => startText));
	let tab = $state(untrack(() => (startText ? 'yaml' : 'general')));
	let error = $state('');
	let choices = $state<Choices>({ templates: [], containers: [], apps: [], panel: false });
	$effect(() => {
		const k = kind.name;
		untrack(async () => (choices = await choicesFor(k)));
	});

	const sections = $derived(sectionsOf(kind));
	const labelsField: KindField = { name: 'labels', type: 'map', help: '' };
	const template = $derived(choices.templates.find((x) => x.template === obj.template));
	// Templates are offered where a container is made; afterwards what they
	// wrote is the container's own.
	const picks = $derived(kind.name === 'container' && mode !== 'edit' && choices.templates.length > 0);
	const fields = $derived(
		kind.fields.filter((f) => !(kind.name === 'container' && (f.name === 'template' || f.name === 'with')) && !(mode === 'step' && f.writeOnly))
	);

	function set(name: string, v: unknown) {
		const next = { ...obj };
		if (v === undefined) delete next[name];
		else {
			next[name] = v;
			// A domain leads somewhere or sends its visitors to another one.
			const other = kind.fields.find((f) => f.name === name)?.instead;
			if (other) delete next[other];
		}
		obj = next;
	}

	/** Moving between the form and YAML carries the resource over; YAML that
	 * does not parse keeps the YAML tab open. */
	function switchTab(next: string) {
		if (tab === 'yaml' && next !== 'yaml') {
			try {
				obj = { ...parseOne(text), kind: kind.name };
				error = '';
			} catch {
				error = t('infra.yaml.invalid');
				return;
			}
		}
		if (next === 'yaml') text = toYAML(obj, kind);
		tab = next;
	}

	/** The resource as it is now; throws when its YAML does not parse. */
	export function current(): Resource {
		return $state.snapshot(tab === 'yaml' ? { ...parseOne(text), kind: kind.name } : obj) as Resource;
	}

	const wide = (f: KindField) => ['map', 'strings', 'object', 'target'].includes(f.type) || f.name === 'dockerfile' || f.name === 'recipe';
	/** What the template writes in a field that is left empty. */
	const hint = (f: KindField) => {
		const v = template?.container[f.name];
		return typeof v === 'string' || typeof v === 'number' ? String(v).replaceAll('${name_}', obj.name.replaceAll('-', '_')).replaceAll('${name}', obj.name) : '';
	};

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
				{tn(f.help)}{#if f.writeOnly && mode === 'edit'}{' '}{t('infra.writeOnly.note')}{/if}
			</Field.FieldDescription>
		</Field.FieldContent>
		{#if f.type === 'target'}
			<TargetField value={obj[f.name]} {id} {choices} onchange={(v) => set(f.name, v)} />
		{:else}
			<FieldInput field={f} value={obj[f.name]} {id} placeholder={hint(f)} onchange={(v) => set(f.name, v)} />
		{/if}
	</Field.Field>
{/snippet}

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
			<Field.FieldGroup class="grid gap-5 p-px md:grid-cols-2">
				{#if tab === 'general'}
					<Field.Field>
						<Field.FieldLabel for="rf-name">{t(kind.domainNames ? 'Domain' : 'Name')}</Field.FieldLabel>
						<Input
							id="rf-name"
							value={obj.name}
							disabled={mode === 'edit'}
							autocomplete="off"
							placeholder={kind.domainNames ? 'shop.example.com' : ''}
							oninput={(e) => set('name', (e.currentTarget as HTMLInputElement).value)}
						/>
					</Field.Field>
					<Field.Field>
						<Field.FieldLabel for="rf-project">{t('Project')}</Field.FieldLabel>
						<OptionSelect id="rf-project" value={obj.project ?? ''} options={projectOptions} onValueChange={(v) => set('project', v || undefined)} />
					</Field.Field>
					{#if picks}<TemplatePicker {obj} {choices} onchange={(o) => (obj = o)} />{/if}
				{/if}
				{#each fields.filter((f) => (f.section || 'general') === tab) as f (f.name)}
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
		{#if error}<p class="mt-2 text-sm text-destructive" role="alert">{error}</p>{/if}
	</div>
</Tabs.Root>
