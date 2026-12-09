<script lang="ts">
    import { useForm, Link } from '@inertiajs/svelte';
    import { untrack } from 'svelte';
    import AppLayout from '../../layouts/AppLayout.svelte';

    type Rule = { expression: string; actions: string[] };
    type Props = { rules: Rule[]; catalogEnabled: boolean };
    let { rules: initialRules, catalogEnabled: initialCatalogEnabled }: Props = $props();
    let rules = $state(untrack(() => initialRules.map((rule) => ({
        expression: rule.expression,
        actions: rule.actions.includes('pull') ? ['pull'] : []
    }))));
    let catalogEnabled = $state(untrack(() => initialCatalogEnabled));
    let resourceType = $state('repository');
    let resourceName = $state('library/example');
    let preview = $state<{ matched: boolean; actions: string[]; index: number } | null>(null);
    let previewError = $state('');
    let previewing = $state(false);
    let catalogPreview: { allowed: boolean } | null = $state(null);
    let catalogPreviewError = $state('');
    let catalogPreviewing = $state(false);
    const form = useForm({ rules: [] as Rule[], catalog_enabled: false });

    function save() {
        form.rules = rules.map((rule) => ({
            expression: rule.expression,
            actions: rule.actions.includes('pull') ? ['pull'] : []
        }));
        form.catalog_enabled = catalogEnabled;
        form.put('/admin/anonymous-access');
    }

    function move(index: number, offset: number) {
        const next = index + offset;
        if (next >= 0 && next < rules.length) [rules[index], rules[next]] = [rules[next], rules[index]];
    }

    async function runPreview() {
        previewing = true;
        preview = null;
        previewError = '';
        try {
            const response = await fetch('/admin/anonymous-access/preview', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', Accept: 'application/json', 'X-Requested-With': 'XMLHttpRequest' },
                body: JSON.stringify({
                    rules: rules.map((rule) => ({ expression: rule.expression, actions: rule.actions })),
                    resource_type: resourceType,
                    resource_name: resourceName,
                    action: 'pull'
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

    async function runCatalogPreview() {
        catalogPreviewing = true;
        catalogPreview = null;
        catalogPreviewError = '';
        try {
            const response = await fetch('/admin/anonymous-access/preview-catalog', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', Accept: 'application/json', 'X-Requested-With': 'XMLHttpRequest' },
                body: JSON.stringify({ catalog_enabled: catalogEnabled })
            });
            const result: unknown = await response.json();
            if (!response.ok) throw new Error('Catalog permission preview is unavailable.');
            catalogPreview = result as typeof catalogPreview;
        } catch (error) {
            catalogPreviewError = error instanceof Error ? error.message : 'Catalog permission preview is unavailable.';
        } finally {
            catalogPreviewing = false;
        }
    }
</script>

<svelte:head><title>Anonymous access policy | Registry</title></svelte:head>
<AppLayout>
    <div class="space-y-8">
        <header>
            <p class="text-sm font-medium text-blue-700">Administration / <Link href="/admin/users" class="underline">Users</Link></p>
            <h1 class="mt-1 text-3xl font-semibold tracking-tight">Anonymous access policy</h1>
            <p class="mt-2 text-sm text-slate-600">Rules apply to the built-in anonymous principal only—not to enrolled users or personal access tokens. Rules are evaluated in order; the first match grants only its listed actions. No match or an empty action list denies access.</p>
        </header>

        <section aria-labelledby="catalog-heading" class="rounded-lg border border-slate-200 bg-white p-5 shadow-sm">
            <h2 id="catalog-heading" class="text-lg font-semibold">Repository discovery</h2>
            <p class="mt-1 text-sm text-slate-600">Controls whether anonymous clients can list repository names in the catalog. This does not grant permission to pull repository content; pull access is controlled by the rules below.</p>
            <label class="mt-4 flex items-center gap-3 text-sm font-medium">
                <input type="checkbox" bind:checked={catalogEnabled} class="h-4 w-4 rounded border-slate-300" />
                Allow anonymous catalog access
            </label>
            <div class="mt-4 border-t border-slate-100 pt-4">
                <h3 class="text-sm font-semibold">Catalog permission preview</h3>
                <p class="mt-1 text-sm text-slate-600">Checks only the catalog setting above. It does not evaluate repository pull rules.</p>
                <button type="button" onclick={runCatalogPreview} disabled={catalogPreviewing} class="mt-3 rounded-md border border-slate-300 px-4 py-2 text-sm font-medium disabled:opacity-60">{catalogPreviewing ? 'Checking…' : 'Preview catalog permission'}</button>
                {#if catalogPreviewError}<p role="alert" class="mt-3 text-sm text-red-700">{catalogPreviewError}</p>{/if}
                {#if catalogPreview}<p role="status" class={`mt-3 rounded-md border p-3 text-sm ${catalogPreview.allowed ? 'border-emerald-200 bg-emerald-50 text-emerald-950' : 'border-amber-200 bg-amber-50 text-amber-950'}`}>Anonymous catalog access: {catalogPreview.allowed ? 'allowed' : 'denied'}</p>{/if}
            </div>
        </section>

        <section aria-labelledby="rules-heading" class="space-y-4">
            <h2 id="rules-heading" class="text-lg font-semibold">Anonymous pull rules</h2>
            <p class="text-sm text-slate-600">Anonymous policy can grant pulls only. Push, mount, upload, modification, and deletion are always denied.</p>
            {#each rules as rule, index (rule)}
                <article class="rounded-lg border border-slate-200 bg-white p-5 shadow-sm">
                    <div class="mb-3 flex items-center justify-between gap-3">
                        <h3 class="font-semibold">Priority {index + 1}</h3>
                        <div class="flex gap-2">
                            <button type="button" aria-label={`Move rule ${index + 1} up`} disabled={index === 0} onclick={() => move(index, -1)} class="rounded border px-3 py-1 disabled:opacity-40">↑</button>
                            <button type="button" aria-label={`Move rule ${index + 1} down`} disabled={index === rules.length - 1} onclick={() => move(index, 1)} class="rounded border px-3 py-1 disabled:opacity-40">↓</button>
                            <button type="button" aria-label={`Remove rule ${index + 1}`} onclick={() => rules.splice(index, 1)} class="rounded border border-red-200 px-3 py-1 text-sm text-red-700">Remove</button>
                        </div>
                    </div>
                    <label class="block text-sm font-medium">CEL expression
                        <textarea bind:value={rule.expression} maxlength="4096" rows="3" required class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 font-mono text-sm font-normal" placeholder='resource_type == "repository" &amp;&amp; glob("library/**", resource_name)'></textarea>
                    </label>
                    <p class="mt-3 text-sm font-medium">Permitted action</p>
                    <label class="mt-1 flex items-center gap-2 text-sm">
                        <input type="checkbox" checked={rule.actions.includes('pull')} onchange={(event) => rule.actions = event.currentTarget.checked ? ['pull'] : []} class="h-4 w-4 rounded border-slate-300" />
                        Pull repository content
                    </label>
                </article>
            {:else}
                <p class="rounded-lg border border-dashed border-slate-300 bg-white p-6 text-sm text-slate-600">No rules. Anonymous pull access is denied.</p>
            {/each}
            <button type="button" onclick={() => rules.push({ expression: '', actions: [] })} class="rounded-md border border-slate-300 bg-white px-4 py-2 text-sm font-medium">Add rule</button>
            {#if form.errors.rules}<p role="alert" class="text-sm text-red-700">{form.errors.rules}</p>{/if}
            {#if form.errors.catalog_enabled}<p role="alert" class="text-sm text-red-700">{form.errors.catalog_enabled}</p>{/if}
            <button type="button" onclick={save} disabled={form.processing} class="ml-2 rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white disabled:opacity-60">{form.processing ? 'Saving…' : 'Save policy'}</button>
        </section>

        <section class="rounded-lg border border-slate-200 bg-white p-5 shadow-sm" aria-labelledby="preview-heading">
            <h2 id="preview-heading" class="text-lg font-semibold">Anonymous pull preview</h2>
            <p class="mt-1 text-sm text-slate-600">Evaluates the draft pull rules for one repository resource. It does not check catalog permission, and it does not grant access.</p>
            <div class="mt-4 grid gap-4 md:grid-cols-2">
                <label class="text-sm font-medium">Resource type<input bind:value={resourceType} class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2" /></label>
                <label class="text-sm font-medium">Resource name<input bind:value={resourceName} class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2" /></label>
            </div>
            <button type="button" onclick={runPreview} disabled={previewing} class="mt-4 rounded-md border border-slate-300 px-4 py-2 text-sm font-medium disabled:opacity-60">{previewing ? 'Checking…' : 'Run preview'}</button>
            {#if previewError}<p role="alert" class="mt-3 text-sm text-red-700">{previewError}</p>{/if}
            {#if preview}<div role="status" class={`mt-4 rounded-md border p-4 text-sm ${preview.matched && preview.actions.includes('pull') ? 'border-emerald-200 bg-emerald-50 text-emerald-950' : 'border-amber-200 bg-amber-50 text-amber-950'}`}><strong>{preview.matched ? `First match: rule ${preview.index + 1}` : 'No match — denied'}</strong><p class="mt-1">Anonymous actions: {preview.actions.includes('pull') ? 'pull' : 'none (deny)'}</p></div>{/if}
        </section>
    </div>
</AppLayout>
