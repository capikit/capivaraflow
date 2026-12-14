<script lang="ts">
	import { page } from '$app/state';
	import HostedForm from '#lib/forms/HostedForm.svelte';
</script>

{#key page.params.path}
	<HostedForm path={page.params.path ?? ''} test />
{/key}
