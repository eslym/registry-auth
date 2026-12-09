<script lang="ts">
    import * as opaque from '@serenity-kit/opaque';

    let password = $state('');
    let confirmation = $state('');
    let busy = $state(false);
    let error = $state('');
    let success = $state('');
    const keyStretching = { 'argon2id-custom': { iterations: 1, memory: 65536, parallelism: 4 } } as const;

    async function submit(event: SubmitEvent) {
        event.preventDefault();
        if (password.length < 12 || password !== confirmation) {
            error = password.length < 12 ? 'Use at least 12 characters.' : 'The passwords do not match.';
            return;
        }
        let invitation: string;
        try {
            invitation = decodeURIComponent(location.hash.slice(1));
        } catch {
            error = 'This enrollment invitation link is malformed.';
            return;
        }
        if (!invitation || invitation.length !== 43) {
            error = 'This enrollment invitation link is incomplete.';
            return;
        }
        busy = true;
        error = '';
        try {
            await opaque.ready;
            const start = opaque.client.startRegistration({ password });
            const response = await send('/enroll/begin', { invitation, value: start.registrationRequest });
            const finish = opaque.client.finishRegistration({
                password,
                clientRegistrationState: start.clientRegistrationState,
                registrationResponse: response.value,
                keyStretching,
            });
            await send('/enroll/finish', { invitation, value: finish.registrationRecord }, false);
            history.replaceState(null, '', location.pathname);
            success = 'Your account is ready. Sign in to continue.';
            setTimeout(() => location.assign('/login'), 900);
        } catch {
            error = 'This enrollment invitation is invalid, expired, or already used.';
        } finally {
            busy = false;
            password = '';
            confirmation = '';
        }
    }

    async function send(path: string, body: object, parseJson = true) {
        const csrf = decodeURIComponent(document.cookie.split('; ').find((cookie) => cookie.startsWith('XSRF-TOKEN='))?.split('=')[1] ?? '');
        const response = await fetch(path, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', Accept: 'application/json', 'X-XSRF-TOKEN': csrf },
            body: JSON.stringify(body),
        });
        if (!response.ok) throw new Error('Enrollment failed');
        return parseJson ? response.json() : null;
    }
</script>

<svelte:head>
    <title>Set up account | Registry</title>
    <meta name="description" content="Choose a password for your registry account" />
</svelte:head>

<main class="flex min-h-[75vh] items-center justify-center">
    <section class="w-full max-w-md rounded-xl border border-slate-200 bg-white p-8 shadow-sm">
        <p class="text-sm font-medium text-blue-700">One-time invitation</p>
        <h1 class="mt-2 text-2xl font-semibold">Set up your account</h1>
        <p class="mt-2 text-sm text-slate-600">Choose a password. It is protected by OPAQUE and is never sent to the server.</p>
        <form class="mt-7 space-y-5" onsubmit={submit}>
            <label class="block text-sm font-medium" for="password">Password
                <input id="password" name="password" type="password" autocomplete="new-password" bind:value={password} required class="mt-2 block w-full rounded-md border border-slate-300 px-3 py-2 font-normal" />
            </label>
            <label class="block text-sm font-medium" for="confirmation">Confirm password
                <input id="confirmation" name="confirmation" type="password" autocomplete="new-password" bind:value={confirmation} required class="mt-2 block w-full rounded-md border border-slate-300 px-3 py-2 font-normal" />
            </label>
            {#if error}<p role="alert" class="text-sm text-red-700">{error}</p>{/if}
            {#if success}<p role="status" class="text-sm text-emerald-700">{success}</p>{/if}
            <button disabled={busy} class="w-full rounded-md bg-slate-900 px-4 py-2.5 font-medium text-white disabled:opacity-60">{busy ? 'Setting up…' : 'Create account'}</button>
        </form>
    </section>
</main>
