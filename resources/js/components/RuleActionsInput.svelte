<script lang="ts">
	let { actions = $bindable(), oninput }: { actions: string[]; oninput?: () => void } = $props();
	let draft = $state<string | null>(null);

	function update(event: Event & { currentTarget: HTMLTextAreaElement }) {
		draft = event.currentTarget.value;
		actions = draft
			.split('\n')
			.map((action) => action.trim())
			.filter(Boolean);
		oninput?.();
	}
</script>

<label class="mt-4 block text-sm font-medium">
	Actions <span class="font-normal text-slate-500 dark:text-slate-400">
		(one per line; empty means deny)
	</span><textarea
		aria-label="Actions"
		value={draft ?? actions.join('\n')}
		oninput={update}
		onblur={() => {
			draft = null;
		}}
		rows="2"
		class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 font-mono text-sm font-normal dark:border-slate-600 dark:bg-slate-800 dark:text-slate-100"
		placeholder="pull&#10;push"></textarea>
</label>
