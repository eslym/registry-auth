<script lang="ts">
	import * as Field from '$lib/components/ui/field';
	import type { ComponentProps } from 'svelte';

	type Props = Omit<ComponentProps<typeof Field.Error>, 'errors'>;

	let { errors, ...props }: Props & { errors?: string | string[] | undefined | null | false } =
		$props();

	let messages = $derived(errors ? (Array.isArray(errors) ? errors : [errors]) : []);
</script>

<Field.Error {...props} errors={messages.map((message) => ({ message }))} />
