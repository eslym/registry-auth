<script lang="ts">
	import { HugeiconsIcon } from '@hugeicons/svelte';
	import * as Select from '$lib/components/ui/select';
	import { mode } from '$lib/mode-watcher';
	import { PaintBoardIcon, Moon02Icon, Sun03Icon } from '@hugeicons/core-free-icons';
	import { IsMounted } from 'runed';
	import type { ClassValue } from 'svelte/elements';

	let { class: className = undefined }: { class?: ClassValue } = $props();

	const icons = {
		light: Sun03Icon,
		dark: Moon02Icon,
		auto: PaintBoardIcon
	};

	const mounted = new IsMounted();

	let icon = $derived(icons[mounted.current ? mode.user : 'auto']);
</script>

<Select.Root type="single" bind:value={mode.user}>
	<Select.Trigger class={className}>
		<HugeiconsIcon {icon} />
		<span class="sr-only">Change theme (currently using {mode.user ?? 'auto'} theme)</span>
	</Select.Trigger>
	<Select.Content>
		<Select.Item value="auto"><HugeiconsIcon icon={icons.auto} /> Auto</Select.Item>
		<Select.Item value="light"><HugeiconsIcon icon={icons.light} /> Light</Select.Item>
		<Select.Item value="dark"><HugeiconsIcon icon={icons.dark} /> Dark</Select.Item>
	</Select.Content>
</Select.Root>
