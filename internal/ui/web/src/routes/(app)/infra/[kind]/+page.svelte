<script lang="ts">
	import { page } from '$app/state';
	import InfraPage from '#lib/infra/InfraPage.svelte';

	// One list of the Infrastructure page: /infra/deployment, /infra/route…
	const tab = $derived(page.params.kind ?? '');
</script>

<InfraPage {tab} />
