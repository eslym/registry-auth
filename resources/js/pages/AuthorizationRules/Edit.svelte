<script lang="ts">
    import { useForm } from '@inertiajs/svelte';
    import { Link } from '@inertiajs/svelte';
    import { untrack } from 'svelte';
    import AppLayout from '../../layouts/AppLayout.svelte';

    type Rule = { expression: string; actions: string[] };
    type User = { id: number; name: string; email: string };
    type Props = { user: User; rules: Rule[]; context: { groups: string[] } };
    let { user, rules: initialRules, context }: Props = $props();
    let rules = $state(untrack(() => initialRules.map((rule) => ({ expression: rule.expression, actions: [...rule.actions] }))));
    let resourceType = $state('repository');
    let resourceName = $state('library/example');
    let credentialKind = $state('pat');
    let preview = $state<{ matched: boolean; actions: string[]; index: number } | null>(null);
    let previewError = $state('');
    const form = useForm({ rules: [] as Rule[] });
    let previewing = $state(false);

    function move(index: number, offset: number) {
        const next = index + offset;
        if (next >= 0 && next < rules.length) [rules[index], rules[next]] = [rules[next], rules[index]];
    }

    function save() {
        form.rules = rules.map((rule) => ({ expression: rule.expression, actions: [...rule.actions] }));
        form.put(`/users/${user.id}/authorization-rules`);
    }

    async function runPreview() {
        previewing = true;
        preview = null;
        previewError = '';
        try {
            const response = await fetch(`/users/${user.id}/authorization-rules/preview`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', Accept: 'application/json', 'X-Requested-With': 'XMLHttpRequest' },
                body: JSON.stringify({ rules, resource_type: resourceType, resource_name: resourceName, credential_kind: credentialKind })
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

<svelte:head><title>Authorization rules | Registry</title></svelte:head>
<AppLayout>
    <div class="space-y-8">
        <header>
            <p class="text-sm font-medium text-blue-700">Administration / <Link href="/users" class="underline">Users</Link></p>
            <h1 class="mt-1 text-3xl font-semibold tracking-tight">Authorization rules</h1>
            <p class="mt-2 text-sm text-slate-600">For {user.name} · {user.email}. Rules are evaluated from top to bottom; the first match grants exactly its actions. No match or an empty action list denies access.</p>
        </header>
        <section aria-labelledby="ordered-heading" class="space-y-4">
            <div class="flex items-end justify-between gap-4"><div><h2 id="ordered-heading" class="text-lg font-semibold">Ordered rules</h2><p class="text-sm text-slate-600">Use CEL expressions against the fields below.</p></div><button type="button" onclick={() => rules.push({ expression: '', actions: [] })} class="rounded-md border border-slate-300 bg-white px-4 py-2 text-sm font-medium">Add rule</button></div>
            <p class="rounded-md bg-slate-100 p-3 text-sm text-slate-700">Available fields: <code>principal_id</code>, <code>principal_name</code>, <code>principal_email</code>, <code>principal_groups</code>, <code>resource_type</code>, <code>resource_name</code>, and <code>credential_kind</code>. Group membership is currently empty. Example: <code>resource_type == "repository" &amp;&amp; glob("library/**", resource_name)</code>. <code>glob(pattern, candidate)</code> matches the whole name, case-sensitively. <code>*</code> and <code>?</code> match within one path component; <code>**</code> matches whole path components at zero or more depths. Leading dots must be matched explicitly. Bracket classes, backslash escapes, and nested brace alternatives are supported; for example, <code>glob("library/&lbrace;team,shared&rbrace;/**", resource_name)</code>.</p>
            {#each rules as rule, index (rule)}
                <article class="rounded-lg border border-slate-200 bg-white p-5 shadow-sm">
                    <div class="mb-3 flex items-center justify-between"><h3 class="font-semibold">Priority {index + 1}</h3><div class="flex gap-2"><button type="button" aria-label={`Move rule ${index + 1} up`} disabled={index === 0} onclick={() => move(index, -1)} class="rounded border px-3 py-1 disabled:opacity-40">↑</button><button type="button" aria-label={`Move rule ${index + 1} down`} disabled={index === rules.length - 1} onclick={() => move(index, 1)} class="rounded border px-3 py-1 disabled:opacity-40">↓</button><button type="button" onclick={() => rules.splice(index, 1)} class="rounded border border-red-200 px-3 py-1 text-sm text-red-700">Remove</button></div></div>
                    <label class="block text-sm font-medium">CEL expression<textarea bind:value={rule.expression} maxlength="4096" rows="3" class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 font-mono text-sm font-normal" placeholder='resource_type == "repository" &amp;&amp; resource_name.startsWith("library/")'></textarea></label>
                    <label class="mt-4 block text-sm font-medium">Actions <span class="font-normal text-slate-500">(one per line; empty means deny)</span><textarea value={rule.actions.join('\n')} oninput={(event) => { rule.actions = event.currentTarget.value.split('\n').map((action) => action.trim()).filter(Boolean); }} rows="2" class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 font-mono text-sm font-normal" placeholder="pull&#10;push"></textarea></label>
                </article>
            {:else}
                <div class="rounded-lg border border-dashed border-slate-300 bg-white p-8 text-center text-sm text-slate-600">No rules. Access is denied unless a rule matches.</div>
            {/each}
            {#if form.errors.rules}<p role="alert" class="text-sm text-red-700">{form.errors.rules}</p>{/if}
            <button type="button" onclick={save} disabled={form.processing} class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white disabled:opacity-60">{form.processing ? 'Saving…' : 'Save rules'}</button>
        </section>
        <section class="rounded-lg border border-slate-200 bg-white p-5 shadow-sm" aria-labelledby="preview-heading">
            <h2 id="preview-heading" class="text-lg font-semibold">Account-rule preview</h2><p class="mt-1 text-sm text-slate-600">Evaluates the draft account rules for {user.name}'s identity. Credential kind is limited to personal access tokens. This does not include requested-scope intersection or PAT restrictions, so it does not predict the actions in an issued registry access token.</p>
            <p class="mt-2 text-sm text-slate-600">Principal groups: {context.groups.length ? context.groups.join(', ') : 'None'}</p>
            <div class="mt-4 grid gap-4 md:grid-cols-3"><label class="text-sm font-medium">Resource type<input bind:value={resourceType} class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2" /></label><label class="text-sm font-medium">Resource name<input bind:value={resourceName} class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2" /></label><label class="text-sm font-medium">Credential kind<input value="pat" readonly aria-readonly="true" class="mt-1 block w-full rounded-md border border-slate-300 bg-slate-100 px-3 py-2" /></label></div>
            <button type="button" onclick={runPreview} disabled={previewing} class="mt-4 rounded-md border border-slate-300 px-4 py-2 text-sm font-medium disabled:opacity-60">{previewing ? 'Checking…' : 'Run preview'}</button>
            {#if previewError}<p role="alert" class="mt-3 text-sm text-red-700">{previewError}</p>{/if}
            {#if preview}<div role="status" class={`mt-4 rounded-md border p-4 text-sm ${preview.matched && preview.actions.length ? 'border-emerald-200 bg-emerald-50 text-emerald-950' : 'border-amber-200 bg-amber-50 text-amber-950'}`}><strong>{preview.matched ? `First match: rule ${preview.index + 1}` : 'No match — denied'}</strong><p class="mt-1">Account-rule actions: {preview.actions.length ? preview.actions.join(', ') : 'none (deny)'}</p></div>{/if}
        </section>
    </div>
</AppLayout>
