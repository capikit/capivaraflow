<script lang="ts">
	import { Box } from '@lucide/svelte';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as RadioGroup from '#lib/components/ui/radio-group/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import StepIcon from '#lib/components/StepIcon.svelte';
	import type { Resource } from './kinds.js';
	import { answers, imageAt, type Ask, type Choices, type Template } from './templates.js';

	// What a new container starts from: an image of one's own, or a ready
	// structure, which writes the fields that are left empty and asks only
	// for what it cannot know (which container is its database).
	let { obj, choices, onchange }: { obj: Resource; choices: Choices; onchange: (next: Resource) => void } = $props();

	const picked = $derived(choices.templates.find((x) => x.template === obj.template));
	const withOf = $derived((obj.with ?? {}) as Record<string, string>);

	function pick(name: string) {
		// Only what the last choice filled in goes: the name and what was
		// typed stay.
		const { template: _t, with: _w, image: _i, port, ...rest } = obj;
		if (name) onchange({ ...rest, template: name } as Resource);
		else onchange({ ...rest, ...(port === undefined ? {} : { port }), image: '' } as Resource);
	}
	function ask(key: string, v: string) {
		const next = { ...withOf, [key]: v };
		if (!v) delete next[key];
		onchange({ ...obj, with: Object.keys(next).length ? next : undefined });
	}
	const version = $derived(picked?.versions?.find((v) => imageAt(picked, v) === obj.image) ?? picked?.versions?.[0] ?? '');
	/** The templates that make what one asks for, by title. */
	const makers = (a: Ask) => {
		const list = choices.templates.filter((x) => a.login.includes((x.container.login as { type?: string } | undefined)?.type ?? '')).map((x) => x.title);
		return list.length ? list : a.login;
	};
	const icon = (x: Template) => ({ type: '', icon: 'box', brand: x.brand, params: [] });
</script>

<div class="flex flex-col gap-4 md:col-span-2">
	<div class="flex flex-col gap-2">
		<p id="start-from" class="text-sm font-medium">{t('infra.from')}</p>
		<RadioGroup.Root value={String(obj.template ?? '')} onValueChange={pick} aria-labelledby="start-from" class="grid grid-cols-2 gap-2 lg:grid-cols-3">
			{#each [null, ...choices.templates] as x (x?.template ?? '')}
				{@const id = `from-${x?.template ?? 'image'}`}
				<Label
					for={id}
					class="grid cursor-pointer grid-cols-[1.5rem_minmax(0,1fr)_auto] items-center gap-2.5 rounded-lg border p-3 font-normal sm:items-start sm:gap-3 hover:bg-muted/40 has-data-[state=checked]:border-primary has-data-[state=checked]:bg-muted/40"
				>
					{#if x}<StepIcon type={icon(x)} class="size-6" />{:else}<Box class="size-6 text-muted-foreground" />{/if}
					<span class="flex min-w-0 flex-col gap-0.5">
						<span class="text-sm font-medium">{x?.title ?? t('infra.from.image')}</span>
						<span class="text-xs leading-snug text-muted-foreground first-letter:uppercase max-sm:hidden">{x ? tn(x.help) : t('infra.from.image.help')}</span>
					</span>
					<RadioGroup.Item {id} value={x?.template ?? ''} />
				</Label>
			{/each}
		</RadioGroup.Root>
		{#if picked}<p class="text-xs text-muted-foreground first-letter:uppercase sm:hidden">{tn(picked.help)}</p>{/if}
	</div>
	{#if picked}
		<div class="grid gap-5 md:grid-cols-2">
			{#if (picked.versions?.length ?? 0) > 1}
				<Field.Field>
					<Field.FieldLabel for="from-version">{t('Version')}</Field.FieldLabel>
					<OptionSelect
						id="from-version"
						value={version}
						options={(picked.versions ?? []).map((v) => ({ value: v, label: v }))}
						onValueChange={(v) => onchange({ ...obj, image: v === picked.versions?.[0] ? undefined : imageAt(picked, v) } as Resource)}
					/>
				</Field.Field>
			{/if}
			{#each Object.entries(picked.with ?? {}) as [key, a] (key)}
				{@const list = answers(a, choices.containers)}
				<Field.Field>
					<Field.FieldLabel for={`with-${key}`} class="first-letter:uppercase">{t(`infra.with.${key}`) === `infra.with.${key}` ? key : t(`infra.with.${key}`)}</Field.FieldLabel>
					<OptionSelect
						id={`with-${key}`}
						value={withOf[key] ?? ''}
						placeholder={t('infra.with.pick')}
						options={list.map((n) => ({ value: n, label: n }))}
						disabled={!list.length}
						onValueChange={(v) => ask(key, v)}
					/>
					<Field.FieldDescription class="text-xs first-letter:uppercase">{list.length ? tn(a.help) : t('infra.with.none', { what: makers(a).join(' / ') })}</Field.FieldDescription>
				</Field.Field>
			{/each}
		</div>
	{/if}
</div>
