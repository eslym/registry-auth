<script lang="ts">
    import { useForm } from '@inertiajs/svelte';
    import * as opaque from '@serenity-kit/opaque';
    import { onMount } from 'svelte';
    import OrderedRuleEditor from '../../components/OrderedRuleEditor.svelte';
    import AppLayout from '../../layouts/AppLayout.svelte';

    type Rule = { expression: string; actions: string[] };
    type Token = { id: string; name: string; expires_at: number; revoked_at: number | null; paused_at?: number | null; mode: 'inherit' | 'restricted'; rules: Rule[] };
    type Props = { tokens: Token[]; defaultExpiry: string; maxExpiry: string; freshAuthentication: boolean };
    let { tokens, defaultExpiry, maxExpiry, freshAuthentication }: Props = $props();
    let added = $state<Token[]>([]);
    let pauseOverrides = $state<Record<string, { from: number | null; to: number | null }>>({});
    let allTokens = $derived([...tokens, ...added.filter((token) => !tokens.some((saved) => saved.id === token.id))].map((token) =>
        Object.hasOwn(pauseOverrides, token.id) && pauseOverrides[token.id].from === (token.paused_at ?? null)
            ? { ...token, paused_at: pauseOverrides[token.id].to }
            : token
    ));
    let name = $state('');
    let expiry = $state('');
    let mode = $state('');
    let rules = $state<Rule[]>([]);
    let password = $state('');
    let needsConfirmation = $derived(!freshAuthentication);
    let confirming = $state(false);
    let creating = $state(false);
    let confirmationError = $state('');
    let error = $state('');
    let errors = $state<Record<string, string>>({});
    let issued = $state<{ token: Token; secret: string } | null>(null);
    let inspected = $state<Token | null>(null);
    let inspecting = $state<string | null>(null);
    let lifecycleAction = $state<string | null>(null);
    const revokeForm = useForm({});
    const keyStretching = { 'argon2id-custom': { iterations: 1, memory: 65536, parallelism: 4 } } as const;

    onMount(() => {
        expiry = localDateTime(defaultExpiry);
    });

    function localDateTime(value: string) {
        const date = new Date(value);
        return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
    }

    function displayDate(value: number | string) {
        return new Date(typeof value === 'number' ? value * 1000 : value).toLocaleString();
    }

    function headers() {
        return {
            'Content-Type': 'application/json',
            Accept: 'application/json',
            'X-XSRF-TOKEN': decodeURIComponent(document.cookie.split('; ').find((cookie) => cookie.startsWith('XSRF-TOKEN='))?.split('=')[1] ?? ''),
        };
    }

    async function confirmPassword(event: SubmitEvent) {
        event.preventDefault();
        if (confirming) return;
        confirming = true;
        confirmationError = '';
        error = '';
        try {
            await opaque.ready;
            const start = opaque.client.startLogin({ password });
            const challenge = await fetch('/credential-confirmation-requests', {
                method: 'POST', headers: headers(), body: JSON.stringify({ value: start.startLoginRequest }),
            });
            if (!challenge.ok) throw new Error();
            const response = await challenge.json();
            const finish = opaque.client.finishLogin({
                password, clientLoginState: start.clientLoginState, loginResponse: response.value, keyStretching,
            });
            if (!finish) throw new Error();
            const confirmation = await fetch('/credential-confirmation', {
                method: 'POST', headers: headers(), body: JSON.stringify({ tx: response.tx, value: finish.finishLoginRequest }),
            });
            if (!confirmation.ok) throw new Error();
            needsConfirmation = false;
            error = '';
        } catch {
            confirmationError = 'Unable to confirm your password. Check it and try again.';
        } finally {
            confirming = false;
            password = '';
        }
    }

    async function create(event: SubmitEvent) {
        event.preventDefault();
        if (creating || needsConfirmation || issued) return;
        creating = true;
        error = '';
        errors = {};
        try {
            const response = await fetch('/personal-access-tokens', {
                method: 'POST', headers: headers(),
                body: JSON.stringify({ name, expires_at: new Date(expiry).toISOString(), mode, rules: mode === 'restricted' ? rules : [] }),
            });
            if (response.status === 403) {
                needsConfirmation = true;
                error = 'Fresh OPAQUE confirmation is required before creating or resuming a token.';
                return;
            }
            if (!response.ok) {
                if (response.status === 422) {
                    const result = await response.json();
                    for (const [field, message] of Object.entries(result.errors ?? {})) {
                        errors[field] = Array.isArray(message) ? message.join(' ') : String(message);
                    }
                }
                throw new Error('Unable to create the token. Check the fields and try again.');
            }
            // Keep the issuance response out of Inertia props and browser history.
            const result: { token: Token; secret: string } = await response.json();
            issued = result;
            added = [...added, result.token];
            name = '';
            mode = '';
            rules = [];
            expiry = localDateTime(defaultExpiry);
        } catch (cause) {
            error = cause instanceof Error ? cause.message : 'Unable to create the token. Try again.';
        } finally {
            creating = false;
        }
    }

    async function inspect(token: Token) {
        if (inspecting) return;
        inspecting = token.id;
        inspected = null;
        error = '';
        try {
            const response = await fetch(`/personal-access-tokens/${encodeURIComponent(token.id)}`, { headers: headers() });
            if (!response.ok) throw new Error();
            inspected = await response.json();
        } catch {
            error = 'Unable to load this token. Refresh the page and try again.';
        } finally {
            inspecting = null;
        }
    }

    function revoke(token: Token) {
        if (!confirm(`Revoke “${token.name}” permanently? If its secret may have been stolen, revoke it and create a replacement. Revocation cannot be undone.`)) return;
        revokeForm.delete(`/personal-access-tokens/${encodeURIComponent(token.id)}`, {
            onSuccess: () => {
                added = added.filter((item) => item.id !== token.id);
                if (inspected?.id === token.id) inspected = null;
                if (issued?.token.id === token.id) issued = null;
            },
            onError: () => { error = 'Unable to revoke this token. Try again.'; },
        });
    }

    async function changeState(token: Token, action: 'pause' | 'resume') {
        if (lifecycleAction || token.revoked_at !== null) return;
        if (action === 'resume' && needsConfirmation) {
            error = 'Confirm your password with OPAQUE before resuming a token.';
            return;
        }
        if (action === 'pause' && !confirm(`Pause “${token.name}”? It will stop working immediately. Resuming keeps the same secret, but previously issued registry access tokens will never work again.`)) return;
        lifecycleAction = token.id;
        error = '';
        try {
            const response = await fetch(`/personal-access-tokens/${encodeURIComponent(token.id)}/${action}`, {
                method: 'POST', headers: headers(), body: JSON.stringify({}),
            });
            if (response.status === 403 && action === 'resume') {
                needsConfirmation = true;
                error = 'Confirm your password with OPAQUE before resuming a token.';
                return;
            }
            if (!response.ok) throw new Error();
            const result = await response.json();
            const updated: Token = result.token ?? result;
            pauseOverrides = {
                ...pauseOverrides,
                [token.id]: {
                    from: token.paused_at ?? null,
                    to: updated.paused_at ?? (action === 'pause' ? Math.floor(Date.now() / 1000) : null),
                },
            };
            added = [...added.filter((item) => item.id !== token.id), { ...token, ...updated }];
            if (inspected?.id === token.id) inspected = { ...inspected, ...updated };
        } catch {
            error = `Unable to ${action} this token. Refresh the page and try again.`;
        } finally {
            lifecycleAction = null;
        }
    }

    function clearSecret() {
        issued = null;
        password = '';
    }
</script>

<svelte:head><title>Personal access tokens | Registry</title></svelte:head>
<svelte:window onpagehide={clearSecret} />

<AppLayout>
    <div class="space-y-8">
        <header>
            <h1 class="text-3xl font-semibold tracking-tight">Personal access tokens</h1>
            <p class="mt-2 text-sm text-slate-600">Create credentials for registry clients and automation. Tokens can never grant more access than your account currently has.</p>
        </header>

        {#if issued}
            <section aria-labelledby="issued-heading" class="space-y-4 rounded-lg border border-amber-300 bg-amber-50 p-5 dark:border-amber-700 dark:bg-amber-950 dark:text-amber-100">
                <h2 id="issued-heading" class="text-lg font-semibold">Token created</h2>
                <p class="text-sm">Save this secret somewhere safe. It will not be shown again after you leave or dismiss this message.</p>
                <label class="block text-sm font-medium">Token secret<input readonly value={issued.secret} autocomplete="off" spellcheck="false" class="mt-1 block w-full rounded-md border border-amber-300 bg-white px-3 py-2 font-mono dark:border-amber-700 dark:bg-slate-900 dark:text-slate-100" /></label>
                <label class="block text-sm font-medium">Token ID<input readonly value={issued.token.id} class="mt-1 block w-full rounded-md border border-amber-300 bg-white px-3 py-2 font-mono dark:border-amber-700 dark:bg-slate-900 dark:text-slate-100" /></label>
                <p class="text-sm">Expires at: <time datetime={new Date(issued.token.expires_at * 1000).toISOString()}>{displayDate(issued.token.expires_at)}</time></p>
                <button type="button" onclick={clearSecret} class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white dark:bg-slate-100 dark:text-slate-900">Done</button>
            </section>
        {/if}

        {#if needsConfirmation}
            <section aria-labelledby="confirm-heading" class="rounded-lg border border-slate-200 bg-white p-5 shadow-sm dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100">
                <h2 id="confirm-heading" class="text-lg font-semibold">Confirm your password</h2>
                <p class="mt-1 text-sm text-slate-600 dark:text-slate-300">Fresh OPAQUE password confirmation is required to create or resume a personal access token.</p>
                <form onsubmit={confirmPassword} class="mt-4 flex flex-wrap items-end gap-3">
                    <label class="text-sm font-medium">Password<input type="password" autocomplete="current-password" required bind:value={password} class="mt-1 block rounded-md border border-slate-300 bg-white px-3 py-2 dark:border-slate-600 dark:bg-slate-800 dark:text-slate-100" /></label>
                    <button disabled={confirming} class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white disabled:opacity-60 dark:bg-slate-100 dark:text-slate-900">{confirming ? 'Confirming…' : 'Confirm password'}</button>
                </form>
                {#if confirmationError}<p role="alert" class="mt-3 text-sm text-red-700 dark:text-red-300">{confirmationError}</p>{/if}
            </section>
        {/if}

        <section aria-labelledby="create-heading" class="rounded-lg border border-slate-200 bg-white p-5 shadow-sm dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100">
            <h2 id="create-heading" class="text-lg font-semibold">Create a token</h2>
            <form onsubmit={create} class="mt-4 space-y-5">
                <label class="block text-sm font-medium">Token name<input required maxlength="120" bind:value={name} class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 font-normal dark:border-slate-600 dark:bg-slate-800 dark:text-slate-100" /></label>
                {#if errors.name}<p role="alert" class="text-sm text-red-700 dark:text-red-300">{errors.name}</p>{/if}
                <label class="block text-sm font-medium">Expires at<input required type="datetime-local" bind:value={expiry} max={localDateTime(maxExpiry)} class="mt-1 block rounded-md border border-slate-300 bg-white px-3 py-2 font-normal dark:border-slate-600 dark:bg-slate-800 dark:text-slate-100 dark:scheme-dark" /></label>
                <p class="text-sm text-slate-600 dark:text-slate-300">Default expiry: {displayDate(defaultExpiry)}. Maximum expiry: {displayDate(maxExpiry)} (1 year).</p>
                {#if errors.expires_at}<p role="alert" class="text-sm text-red-700 dark:text-red-300">{errors.expires_at}</p>{/if}
                <div>
                    <label for="token-permissions" class="block text-sm font-medium">Permissions</label>
                    <select id="token-permissions" required bind:value={mode} class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm dark:border-slate-600 dark:bg-slate-800 dark:text-slate-100 dark:scheme-dark"><option value="" disabled>Choose permissions</option><option value="inherit">Inherit current account permissions</option><option value="restricted">Restrict permissions</option></select>
                </div>
                {#if errors.mode}<p role="alert" class="text-sm text-red-700 dark:text-red-300">{errors.mode}</p>{/if}
                {#if mode === 'restricted'}
                    <OrderedRuleEditor bind:rules />
                    {#if errors.rules}<p role="alert" class="text-sm text-red-700 dark:text-red-300">{errors.rules}</p>{/if}
                {/if}
                <button disabled={creating || needsConfirmation || !!issued} class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white disabled:opacity-60 dark:bg-slate-100 dark:text-slate-900">{creating ? 'Creating…' : 'Create token'}</button>
            </form>
        </section>

        {#if error}<p role="alert" class="text-sm text-red-700">{error}</p>{/if}
        <section aria-labelledby="tokens-heading" class="space-y-4">
            <h2 id="tokens-heading" class="text-lg font-semibold">Your tokens</h2>
            {#each allTokens as token (token.id)}
                <article aria-label={token.name} class="rounded-lg border border-slate-200 bg-white p-5 shadow-sm dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100">
                    <div class="flex flex-wrap items-center justify-between gap-3">
                        <div><h3 class="font-semibold">{token.name}</h3><p class="mt-1 text-sm text-slate-600 dark:text-slate-300">Expires at: <time datetime={new Date(token.expires_at * 1000).toISOString()}>{displayDate(token.expires_at)}</time></p>{#if token.revoked_at !== null}<p class="mt-1 text-sm text-red-700 dark:text-red-300">Revoked</p>{:else if token.paused_at != null}<p class="mt-1 font-medium text-amber-700 dark:text-amber-300">Paused — registry access is stopped</p>{:else}<p class="mt-1 font-medium text-green-700 dark:text-green-300">Active</p>{/if}</div>
                        <div class="flex gap-2">
                            <button type="button" aria-label={`Inspect ${token.name}`} disabled={inspecting !== null} onclick={() => inspect(token)} class="rounded-md border border-slate-300 px-3 py-2 text-sm dark:border-slate-600">Inspect</button>
                            {#if token.revoked_at === null}
                                {#if token.paused_at != null}
                                    <button type="button" aria-label={`Resume ${token.name}`} disabled={lifecycleAction !== null || needsConfirmation} onclick={() => changeState(token, 'resume')} class="rounded-md border border-green-300 px-3 py-2 text-sm text-green-800 disabled:opacity-50 dark:border-green-800 dark:text-green-300">Resume</button>
                                {:else}
                                    <button type="button" aria-label={`Pause ${token.name}`} disabled={lifecycleAction !== null} onclick={() => changeState(token, 'pause')} class="rounded-md border border-amber-300 px-3 py-2 text-sm text-amber-800 disabled:opacity-50 dark:border-amber-800 dark:text-amber-300">Pause</button>
                                {/if}
                            {/if}
                            <button type="button" aria-label={`Revoke ${token.name}`} disabled={token.revoked_at !== null || revokeForm.processing} onclick={() => revoke(token)} class="rounded-md border border-red-200 px-3 py-2 text-sm text-red-700 disabled:opacity-50 dark:border-red-800 dark:text-red-300">Revoke</button>
                        </div>
                    </div>
                    {#if inspected?.id === token.id}
                        <div class="mt-4 space-y-3 border-t border-slate-100 pt-4 text-sm dark:border-slate-700">
                            <p>Token ID: <code>{inspected.id}</code></p>
                            <p>Permissions: <span>{inspected.mode === 'inherit' ? 'Inherit current account permissions' : 'Restricted permissions'}</span></p>
                            {#if inspected.mode === 'restricted'}
                                <p>The first matching rule determines the actions, limited by your current account permissions. No match denies access.</p>
                                <ol class="space-y-3" aria-label="Token restrictions">
                                    {#each inspected.rules as rule, index (rule)}
                                        <li class="rounded-md bg-slate-50 p-3 dark:bg-slate-800"><p class="font-medium">Priority {index + 1}</p><pre class="mt-1 whitespace-pre-wrap break-all">{rule.expression}</pre><p class="mt-1">Actions: {rule.actions.length ? rule.actions.join(', ') : 'none (deny)'}</p></li>
                                    {:else}
                                        <li>No rules. Access is denied.</li>
                                    {/each}
                                </ol>
                            {/if}
                            <button type="button" onclick={() => { inspected = null; }} class="rounded-md border border-slate-300 px-3 py-2 dark:border-slate-600">Close details</button>
                        </div>
                    {/if}
                </article>
            {:else}
                <p class="rounded-lg border border-dashed border-slate-300 bg-white p-8 text-center text-sm text-slate-600 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-300">No personal access tokens yet.</p>
            {/each}
        </section>
        <aside class="rounded-lg border border-red-200 bg-red-50 p-4 text-sm text-red-900 dark:border-red-900 dark:bg-red-950 dark:text-red-100">
            <h2 class="font-semibold">Pause or replace?</h2>
            <p class="mt-1">Pause a token for a temporary stop when its secret is still trusted. It keeps the same secret; resuming requires fresh OPAQUE confirmation, and all registry access tokens issued before the pause remain invalid.</p>
            <p class="mt-2">If you suspect the PAT secret was stolen, revoke it permanently and create a replacement. Do not resume a potentially compromised secret.</p>
        </aside>
    </div>
</AppLayout>
