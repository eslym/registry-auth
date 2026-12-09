<script lang="ts">
    import * as opaque from '@serenity-kit/opaque';
    import AppLayout from '../../layouts/AppLayout.svelte';

    let currentPassword = $state('');
    let newPassword = $state('');
    let confirmation = $state('');
    let busy = $state(false);
    let error = $state('');
    let success = $state('');
    const keyStretching = { 'argon2id-custom': { iterations: 1, memory: 65536, parallelism: 4 } } as const;

    async function submit(event: SubmitEvent) {
        event.preventDefault();
        if (busy) return;
        error = '';
        success = '';
        if (newPassword.length < 12) {
            error = 'Use at least 12 characters for your new password.';
            return;
        }
        if (newPassword !== confirmation) {
            error = 'The new passwords do not match.';
            return;
        }

        busy = true;
        try {
            await opaque.ready;
            const ke1 = opaque.client.startLogin({ password: currentPassword });
            const passwordChange = await post('/profile/password/begin', { value: ke1.startLoginRequest });
            const ke3 = opaque.client.finishLogin({
                password: currentPassword,
                clientLoginState: ke1.clientLoginState,
                loginResponse: passwordChange.value,
                keyStretching,
            });
            if (!ke3) throw new Error('verification');

            const registrationStart = opaque.client.startRegistration({ password: newPassword });
            const registrationResponse = await post('/profile/password/registration/begin', {
                value: registrationStart.registrationRequest,
            });
            const registration = opaque.client.finishRegistration({
                password: newPassword,
                clientRegistrationState: registrationStart.clientRegistrationState,
                registrationResponse: registrationResponse.value,
                keyStretching,
            });
            await post('/profile/password/finish', {
                tx: passwordChange.tx,
                value: ke3.finishLoginRequest,
                registration_record: registration.registrationRecord,
            });
            success = 'Password changed. Other browser sessions have been signed out.';
        } catch {
            error = 'Unable to change your password. Check your current password and try again.';
        } finally {
            currentPassword = '';
            newPassword = '';
            confirmation = '';
            busy = false;
        }
    }

    async function post(path: string, body: object) {
        const csrf = decodeURIComponent(document.cookie.split('; ').find((cookie) => cookie.startsWith('XSRF-TOKEN='))?.split('=')[1] ?? '');
        const response = await fetch(path, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', Accept: 'application/json', 'X-XSRF-TOKEN': csrf },
            body: JSON.stringify(body),
        });
        if (!response.ok) throw new Error('request failed');
        return response.json();
    }
</script>

<svelte:head>
    <title>Change password | Registry</title>
    <meta name="description" content="Change your registry account password" />
</svelte:head>

<AppLayout>
    <section class="mb-8">
        <p class="text-sm font-medium uppercase tracking-wider text-blue-700">Profile</p>
        <h1 class="mt-2 text-3xl font-semibold tracking-tight">Change password</h1>
        <p class="mt-2 text-slate-600 dark:text-slate-300">Verify your current password to choose a new one. Active automation tokens will remain usable.</p>
    </section>
    <article class="max-w-2xl rounded-xl border border-slate-200 bg-white p-6 shadow-sm dark:border-slate-700 dark:bg-slate-900">
        <form class="space-y-5" onsubmit={submit}>
            <label class="block text-sm font-medium" for="current-password">Current password
                <input id="current-password" name="current-password" type="password" autocomplete="current-password" bind:value={currentPassword} required disabled={busy} class="mt-2 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 font-normal dark:border-slate-600 dark:bg-slate-800 dark:text-slate-100" />
            </label>
            <label class="block text-sm font-medium" for="new-password">New password
                <input id="new-password" name="new-password" type="password" autocomplete="new-password" minlength="12" bind:value={newPassword} required disabled={busy} class="mt-2 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 font-normal dark:border-slate-600 dark:bg-slate-800 dark:text-slate-100" />
                <span class="mt-1 block text-xs font-normal text-slate-500">Use at least 12 characters.</span>
            </label>
            <label class="block text-sm font-medium" for="confirmation">Confirm new password
                <input id="confirmation" name="confirmation" type="password" autocomplete="new-password" bind:value={confirmation} required disabled={busy} class="mt-2 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 font-normal dark:border-slate-600 dark:bg-slate-800 dark:text-slate-100" />
            </label>
            {#if error}<p role="alert" class="text-sm text-red-700 dark:text-red-400">{error}</p>{/if}
            {#if success}<p role="status" class="text-sm text-emerald-700 dark:text-emerald-400">{success}</p>{/if}
            <button disabled={busy} class="rounded-md bg-slate-900 px-4 py-2.5 font-medium text-white disabled:opacity-60 dark:bg-slate-100 dark:text-slate-900">
                {busy ? 'Changing password…' : 'Change password'}
            </button>
        </form>
    </article>
</AppLayout>
