<script lang="ts">
	import favicon from '$images/favicon.svg';
	import { Toaster } from '$lib/components/ui/sonner';
	import { ModeWatcher } from '$lib/mode-watcher';
	import { usePage } from '@inertiajs/svelte';
	import { toast } from 'svelte-sonner';
	import * as AlertDialog from '$lib/components/ui/alert-dialog';
	import type { PageFlashData } from '@inertiajs/core';

	let { children } = $props();

	const page = usePage();

	let promptDialog: Partial<Exclude<PageFlashData['alert'], undefined>> & {
		open: boolean;
	} = $state({ open: false });

	$effect(() => {
		const toastData = page.flash.toast;
		const alertData = page.flash.alert;
		if (!toastData && !alertData) return;
		if (toastData) {
			toast[toastData.type ?? 'success'](toastData.title, {
				description: toastData.description
			});
		}
		if (alertData) {
			promptDialog = { ...alertData, open: true };
		}
	});

	$inspect(page);
</script>

<svelte:head>
	<link rel="icon" type="image/svg+xml" href={favicon} />
</svelte:head>

{@render children?.()}

<AlertDialog.Root bind:open={promptDialog.open}>
	<AlertDialog.Content>
		<AlertDialog.Content>
			<AlertDialog.Title>{promptDialog.title}</AlertDialog.Title>
			<AlertDialog.Description>{promptDialog.description}</AlertDialog.Description>
		</AlertDialog.Content>
		<AlertDialog.Footer>
			<AlertDialog.Cancel>{promptDialog.close ?? 'OK'}</AlertDialog.Cancel>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>

<ModeWatcher />
<Toaster />
