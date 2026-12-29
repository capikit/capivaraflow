<script lang="ts">
	// Who can open an app: the three answers, each with what it means.
	import { Globe, Link2, Lock } from '@lucide/svelte';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as RadioGroup from '#lib/components/ui/radio-group/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { AppAccess } from '#lib/types.js';

	let { value, onchange }: { value: AppAccess; onchange: (v: AppAccess) => void } = $props();

	const choices = [
		{ value: 'internal', label: 'Members only', icon: Lock },
		{ value: 'restricted', label: 'Personal links', icon: Link2 },
		{ value: 'public', label: 'Anyone with the link', icon: Globe }
	];
</script>

<Field.Set class="gap-3">
	<Field.Legend variant="label" class="mb-2.5">{t('Who can open it')}</Field.Legend>
	<RadioGroup.Root class="gap-2" {value} onValueChange={(v) => onchange(v as AppAccess)}>
		{#each choices as c (c.value)}
			<Field.Label for="access-{c.value}">
				<Field.Field orientation="horizontal">
					<RadioGroup.Item id="access-{c.value}" value={c.value} aria-label={t(c.label)} aria-describedby="access-{c.value}-is" />
					<Field.Content>
						<Field.Title><c.icon class="size-4 text-muted-foreground" />{t(c.label)}</Field.Title>
						<Field.Description id="access-{c.value}-is" class="text-[13px]">{t('app.access.' + c.value)}</Field.Description>
					</Field.Content>
				</Field.Field>
			</Field.Label>
		{/each}
	</RadioGroup.Root>
</Field.Set>
