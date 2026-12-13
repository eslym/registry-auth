<script lang="ts">
	import favicon from '$images/favicon.svg';
	import { Toaster } from '$lib/components/ui/sonner';
	import { ModeWatcher } from '$lib/mode-watcher';
	import { usePage } from '@inertiajs/svelte';

	let { children } = $props();

	const page = usePage();

	$inspect(page);
</script>

<svelte:head>
	<link rel="icon" type="image/svg+xml" href={favicon} />
</svelte:head>

{@render children?.()}

<ModeWatcher />
<Toaster />
