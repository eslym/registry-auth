<script lang="ts" module>
	export { default as layout } from '$lib/layouts/AuthLayout.svelte';

	const schema = z.object({
		email: z.string().check(z.email('Invalid email address.')),
		password: z.string().check(z.minLength(1, 'Password is required.'))
	});
</script>

<script lang="ts">
	import type { PageProps } from '@inertiajs/core';
	import { useForm } from '@inertiajs/svelte';
	import * as opaque from '@serenity-kit/opaque';
	import * as Card from '$lib/components/ui/card';
	import * as Field from '$lib/components/ui/field';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import ThemeSelect from '$lib/components/app/ThemeSelect.svelte';
	import { z } from 'zod/mini';
	import FormErrors from '$lib/components/app/FormErrors.svelte';
	import { Spinner } from '$lib/components/ui/spinner';

	let { appName, errors: laravelErrors }: PageProps & { errors: Record<string, string[]> } =
		$props();

	let validationErrors: Record<string, string[]> | null = $state(null);

	let email = $state('');
	let password = $state('');
	let busy = $state(false);
	const form = useForm({ tx: '', value: '' });
	const keyStretching = {
		'argon2id-custom': { iterations: 1, memory: 65536, parallelism: 4 }
	} as const;

	let errors = $derived(validationErrors ?? laravelErrors);

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		validationErrors = null;
		if (busy) return;
		const result = schema.safeParse({ email, password });
		if (!result.success) {
			validationErrors = z.flattenError(result.error).fieldErrors;
			return;
		}
		busy = true;
		try {
			await opaque.ready;
			const ke1 = opaque.client.startLogin({ password });
			const challenge = await fetch('/login/begin', {
				method: 'POST',
				headers: {
					'Content-Type': 'application/json',
					Accept: 'application/json',
					'X-XSRF-TOKEN': csrfToken()
				},
				body: JSON.stringify({ email, value: ke1.startLoginRequest })
			});
			if (!challenge.ok)
				throw new Error('Unable to sign in. Check your credentials and try again.');
			const response = await challenge.json();
			const ke3 = opaque.client.finishLogin({
				password,
				clientLoginState: ke1.clientLoginState,
				loginResponse: response.value,
				keyStretching
			});
			if (!ke3) throw new Error('Unable to sign in. Check your credentials and try again.');
			form.tx = response.tx;
			form.value = ke3.finishLoginRequest;
			form.post('/login/finish');
		} catch {
			errors.email = ['Unable to sign in. Check your credentials and try again.'];
		} finally {
			busy = false;
			password = '';
		}
	}

	function csrfToken() {
		return decodeURIComponent(
			document.cookie
				.split('; ')
				.find((cookie) => cookie.startsWith('XSRF-TOKEN='))
				?.split('=')[1] ?? ''
		);
	}
</script>

<svelte:head>
	<title>Sign in | {appName}</title>
	<meta name="description" content="Sign in to manage your registry" />
</svelte:head>

<Card.Root class="w-full max-w-sm">
	<form class="contents" onsubmit={submit}>
		<Card.Header>
			<Card.Title>Sign in</Card.Title>
			<Card.Description>Use your account credentials to continue.</Card.Description>
			<Card.Action>
				<ThemeSelect />
			</Card.Action>
		</Card.Header>
		<Card.Content>
			<Field.Set>
				<Field.Group>
					<Field.Field>
						<Field.Label for="email">Email</Field.Label>
						<Input
							id="email"
							name="email"
							type="email"
							autocomplete="username"
							bind:value={email}
							aria-invalid={errors.email?.length > 0}
						/>
						<FormErrors errors={errors.email} />
					</Field.Field>
				</Field.Group>
				<Field.Group>
					<Field.Field>
						<Field.Label for="password">Password</Field.Label>
						<Input
							id="password"
							name="password"
							type="password"
							autocomplete="current-password"
							bind:value={password}
							aria-invalid={errors.password?.length > 0}
						/>
						<FormErrors errors={errors.password} />
					</Field.Field>
				</Field.Group>
			</Field.Set>
		</Card.Content>
		<Card.Footer>
			<Button type="submit" disabled={busy} class="w-full">
				{#if busy}
					<Spinner />
				{:else}
					Create account
				{/if}
			</Button>
		</Card.Footer>
	</form>
</Card.Root>
