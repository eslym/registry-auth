<script lang="ts">
	import { useForm } from '@inertiajs/svelte';
	import { Link } from '@inertiajs/svelte';
	import { untrack } from 'svelte';
	import AppLayout from '../../layouts/AppLayout.svelte';
	import OrderedRuleEditor from '../../components/OrderedRuleEditor.svelte';
	import type { PageProps } from '@inertiajs/core';

	type Rule = { expression: string; actions: string[] };
	type User = { id: number; name: string; email: string };
	type Props = PageProps & { user: User; rules: Rule[]; context: { groups: string[] } };
	let { appName, user, rules: initialRules, context }: Props = $props();
	let rules = $state(
		untrack(() =>
			initialRules.map((rule) => ({ expression: rule.expression, actions: [...rule.actions] }))
		)
	);
	let resourceType = $state('repository');
	let resourceName = $state('library/example');
	let credentialKind = $state('pat');
	let preview = $state<{ matched: boolean; actions: string[]; index: number } | null>(null);
	let previewError = $state('');
	const form = useForm({ rules: [] as Rule[] });
	let previewing = $state(false);

	function save() {
		form.rules = rules.map((rule) => ({ expression: rule.expression, actions: [...rule.actions] }));
		form.put(`/admin/users/${user.id}/rules`);
	}

	async function runPreview() {
		previewing = true;
		preview = null;
		previewError = '';
		try {
			const response = await fetch(`/admin/users/${user.id}/rules/preview`, {
				method: 'POST',
				headers: {
					'Content-Type': 'application/json',
					Accept: 'application/json',
					'X-Requested-With': 'XMLHttpRequest'
				},
				body: JSON.stringify({
					rules,
					resource_type: resourceType,
					resource_name: resourceName,
					credential_kind: credentialKind
				})
			});
			const result: unknown = await response.json();
			if (!response.ok) throw new Error('Check the rule expressions and try again.');
			preview = result as typeof preview;
		} catch (error) {
			previewError = error instanceof Error ? error.message : 'Preview is unavailable.';
		} finally {
			previewing = false;
		}
	}
</script>

<svelte:head><title>Authorization rules | {appName}</title></svelte:head>
<AppLayout>
	<div class="space-y-8">
		<header>
			<p class="text-sm font-medium text-blue-700">
				Administration / <Link href="/admin/users" class="underline">Users</Link>
			</p>
			<h1 class="mt-1 text-3xl font-semibold tracking-tight">Authorization rules</h1>
			<p class="mt-2 text-sm text-slate-600">
				For {user.name} · {user.email}. Rules are evaluated from top to bottom; the first match
				grants exactly its actions. No match or an empty action list denies access.
			</p>
		</header>
		<section aria-labelledby="ordered-heading" class="space-y-4">
			<h2 id="ordered-heading" class="sr-only">Ordered rules</h2>
			<OrderedRuleEditor bind:rules />
			{#if form.errors.rules}<p role="alert" class="text-sm text-red-700">
					{form.errors.rules}
				</p>{/if}
			<button
				type="button"
				onclick={save}
				disabled={form.processing}
				class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white disabled:opacity-60"
			>
				{form.processing ? 'Saving…' : 'Save rules'}
			</button>
		</section>
		<section
			class="rounded-lg border border-slate-200 bg-white p-5 shadow-sm"
			aria-labelledby="preview-heading"
		>
			<h2 id="preview-heading" class="text-lg font-semibold">Account-rule preview</h2>
			<p class="mt-1 text-sm text-slate-600">
				Evaluates the draft account rules for {user.name}'s identity. Credential kind is limited to
				personal access tokens. This does not include requested-scope intersection or PAT
				restrictions, so it does not predict the actions in an issued registry access token.
			</p>
			<p class="mt-2 text-sm text-slate-600">
				Principal groups: {context.groups.length ? context.groups.join(', ') : 'None'}
			</p>
			<div class="mt-4 grid gap-4 md:grid-cols-3">
				<label class="text-sm font-medium">
					Resource type<input
						bind:value={resourceType}
						class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2"
					/>
				</label><label class="text-sm font-medium">
					Resource name<input
						bind:value={resourceName}
						class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2"
					/>
				</label><label class="text-sm font-medium">
					Credential kind<input
						value="pat"
						readonly
						aria-readonly="true"
						class="mt-1 block w-full rounded-md border border-slate-300 bg-slate-100 px-3 py-2"
					/>
				</label>
			</div>
			<button
				type="button"
				onclick={runPreview}
				disabled={previewing}
				class="mt-4 rounded-md border border-slate-300 px-4 py-2 text-sm font-medium disabled:opacity-60"
			>
				{previewing ? 'Checking…' : 'Run preview'}
			</button>
			{#if previewError}<p role="alert" class="mt-3 text-sm text-red-700">{previewError}</p>{/if}
			{#if preview}<div
					role="status"
					class={`mt-4 rounded-md border p-4 text-sm ${preview.matched && preview.actions.length ? 'border-emerald-200 bg-emerald-50 text-emerald-950' : 'border-amber-200 bg-amber-50 text-amber-950'}`}
				>
					<strong>
						{preview.matched ? `First match: rule ${preview.index + 1}` : 'No match — denied'}
					</strong>
					<p class="mt-1">
						Account-rule actions: {preview.actions.length
							? preview.actions.join(', ')
							: 'none (deny)'}
					</p>
				</div>{/if}
		</section>
	</div>
</AppLayout>
