<script lang="ts">
	import RuleActionsInput from './RuleActionsInput.svelte';

	type Rule = { expression: string; actions: string[] };
	let { rules = $bindable() }: { rules: Rule[] } = $props();

	function move(index: number, offset: number) {
		const next = index + offset;
		if (next >= 0 && next < rules.length) [rules[index], rules[next]] = [rules[next], rules[index]];
	}
</script>

<div class="space-y-4">
	<div class="flex items-end justify-between gap-4">
		<div>
			<h3 class="font-semibold">Ordered rules</h3>
			<p class="text-sm text-slate-600 dark:text-slate-300">
				The first matching rule determines the actions. No match or an empty action list denies
				access.
			</p>
		</div>
		<button
			type="button"
			onclick={() => rules.push({ expression: '', actions: [] })}
			class="rounded-md border border-slate-300 bg-white px-4 py-2 text-sm font-medium dark:border-slate-600 dark:bg-slate-800 dark:text-slate-100"
		>
			Add rule
		</button>
	</div>
	<details
		class="rounded-md bg-slate-100 p-3 text-sm text-slate-700 dark:bg-slate-800 dark:text-slate-300"
	>
		<summary class="cursor-pointer font-medium">CEL expression help</summary>
		<p class="mt-2">
			Available fields: <code>principal_id</code>, <code>principal_name</code>,
			<code>principal_email</code>, <code>principal_groups</code>, <code>resource_type</code>,
			<code>resource_name</code>, and <code>credential_kind</code>. Example:
			<code>resource_type == "repository" &amp;&amp; glob("library/**", resource_name)</code>.
			<code>glob(pattern, candidate)</code>
			matches the whole name, case-sensitively. <code>*</code> and <code>?</code> match within one
			path component; <code>**</code> matches whole path components at zero or more depths. Leading
			dots must be matched explicitly. Bracket classes, backslash escapes, and nested brace
			alternatives are supported; for example,
			<code>glob("library/&lbrace;team,shared&rbrace;/**", resource_name)</code>.
		</p>
	</details>
	{#each rules as rule, index (rule)}
		<article
			class="rounded-lg border border-slate-200 bg-white p-5 shadow-sm dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
		>
			<div class="mb-3 flex items-center justify-between gap-3">
				<h4 class="font-semibold">Priority {index + 1}</h4>
				<div class="flex gap-2">
					<button
						type="button"
						aria-label={`Move rule ${index + 1} up`}
						disabled={index === 0}
						onclick={() => move(index, -1)}
						class="rounded border px-3 py-1 disabled:opacity-40 dark:border-slate-600"
					>
						↑
					</button>
					<button
						type="button"
						aria-label={`Move rule ${index + 1} down`}
						disabled={index === rules.length - 1}
						onclick={() => move(index, 1)}
						class="rounded border px-3 py-1 disabled:opacity-40 dark:border-slate-600"
					>
						↓
					</button>
					<button
						type="button"
						aria-label={`Remove rule ${index + 1}`}
						onclick={() => rules.splice(index, 1)}
						class="rounded border border-red-200 px-3 py-1 text-sm text-red-700 dark:border-red-800 dark:text-red-300"
					>
						Remove
					</button>
				</div>
			</div>
			<label class="block text-sm font-medium">
				CEL expression<textarea
					bind:value={rule.expression}
					maxlength="4096"
					rows="3"
					required
					class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 font-mono text-sm font-normal dark:border-slate-600 dark:bg-slate-800 dark:text-slate-100"
					placeholder={'resource_type == "repository" &amp;&amp; glob("library/**", resource_name)'}
				></textarea>
			</label>
			<RuleActionsInput bind:actions={rule.actions} />
		</article>
	{:else}
		<div
			class="rounded-lg border border-dashed border-slate-300 bg-white p-6 text-sm text-slate-600 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-300"
		>
			No rules. Access is denied.
		</div>
	{/each}
</div>
