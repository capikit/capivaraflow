<script lang="ts">
	import LegalPage from '#lib/legal/LegalPage.svelte';
	import { privacy } from '#lib/legal/texts.js';
	import { t } from '#lib/i18n/index.svelte.js';
</script>

<LegalPage docs={privacy} other={{ href: '/legal/terms', label: t('Terms of use') }} />
