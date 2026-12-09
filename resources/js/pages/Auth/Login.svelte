<script lang="ts">
    import { useForm } from '@inertiajs/svelte';
    import * as opaque from '@serenity-kit/opaque';

    let email = $state('');
    let password = $state('');
    let busy = $state(false);
    let error = $state('');
    const form = useForm({ tx: '', value: '' });
    const keyStretching = { 'argon2id-custom': { iterations: 1, memory: 65536, parallelism: 4 } } as const;

    async function submit(event: SubmitEvent) {
        event.preventDefault();
        if (busy) return;
        busy = true;
        error = '';
        try {
            await opaque.ready;
            const ke1 = opaque.client.startLogin({ password });
            const challenge = await fetch('/login/begin', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', Accept: 'application/json', 'X-XSRF-TOKEN': csrfToken() },
                body: JSON.stringify({ email, value: ke1.startLoginRequest }),
            });
            if (!challenge.ok) throw new Error('Unable to sign in. Check your credentials and try again.');
            const response = await challenge.json();
            const ke3 = opaque.client.finishLogin({
                password,
                clientLoginState: ke1.clientLoginState,
                loginResponse: response.value,
                keyStretching,
            });
            if (!ke3) throw new Error('Unable to sign in. Check your credentials and try again.');
            form.tx = response.tx;
            form.value = ke3.finishLoginRequest;
            form.post('/login/finish', { onError: () => { error = 'Unable to sign in. Check your credentials and try again.'; } });
        } catch {
            error = 'Unable to sign in. Check your credentials and try again.';
        } finally {
            busy = false;
            password = '';
        }
    }

    function csrfToken() {
        return decodeURIComponent(document.cookie.split('; ').find((cookie) => cookie.startsWith('XSRF-TOKEN='))?.split('=')[1] ?? '');
    }
</script>

<svelte:head>
    <title>Sign in | Registry</title>
    <meta name="description" content="Sign in to manage your registry" />
</svelte:head>

<main class="flex min-h-[75vh] items-center justify-center">
    <section class="w-full max-w-md rounded-xl border border-slate-200 bg-white p-8 shadow-sm">
        <p class="text-sm font-medium text-blue-700">Registry administration</p>
        <h1 class="mt-2 text-2xl font-semibold">Sign in</h1>
        <p class="mt-2 text-sm text-slate-600">Use your account credentials to continue.</p>
        <form class="mt-7 space-y-5" onsubmit={submit}>
            <label class="block text-sm font-medium" for="email">Email
                <input id="email" name="email" type="email" autocomplete="username" bind:value={email} required class="mt-2 block w-full rounded-md border border-slate-300 px-3 py-2 font-normal" />
            </label>
            <label class="block text-sm font-medium" for="password">Password
                <input id="password" name="password" type="password" autocomplete="current-password" bind:value={password} required class="mt-2 block w-full rounded-md border border-slate-300 px-3 py-2 font-normal" />
            </label>
            {#if error}<p role="alert" class="text-sm text-red-700">{error}</p>{/if}
            <button disabled={busy || form.processing} class="w-full rounded-md bg-slate-900 px-4 py-2.5 font-medium text-white disabled:opacity-60">
                {busy || form.processing ? 'Signing in…' : 'Sign in'}
            </button>
        </form>
    </section>
</main>
