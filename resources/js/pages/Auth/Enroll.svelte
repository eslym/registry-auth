<script lang="ts" module>
	export { default as layout } from '$lib/layouts/AuthLayout.svelte';

	const schema = z
		.object({
			password: z.string().check(z.minLength(12, 'Use at least 12 characters.')),
			confirmation: z.string().check(z.minLength(1, 'Confirmation is required.'))
		})
		.check(
			z.superRefine((data, ctx) => {
				if (data.password !== data.confirmation) {
					ctx.addIssue({
						code: 'custom',
						message: 'The passwords do not match.',
						path: ['confirmation']
					});
				}
			})
		);
</script>

<script lang="ts">
	import * as opaque from '@serenity-kit/opaque';
	import * as Card from '$lib/components/ui/card';
	import * as AlertDialog from '$lib/components/ui/alert-dialog';
	import * as Field from '$lib/components/ui/field';
	import { router, type PageProps } from '@inertiajs/core';
	import ThemeSelect from '$lib/components/app/ThemeSelect.svelte';
	import { Input } from '$lib/components/ui/input';
	import FormErrors from '$lib/components/app/FormErrors.svelte';
	import { Button } from '$lib/components/ui/button';
	import Spinner from '$lib/components/ui/spinner/spinner.svelte';
	import { z } from 'zod/mini';
	import { toast } from 'svelte-sonner';

	let { appName }: PageProps = $props();

	let fieldErrors: Record<string, string[]> = $state({});
	let password = $state('');
	let confirmation = $state('');
	let busy = $state(false);
	let error = $state('');

	let errorDialog = $state(false);

	const keyStretching = {
		'argon2id-custom': { iterations: 1, memory: 65536, parallelism: 4 }
	} as const;

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		fieldErrors = {};
		const result = schema.safeParse({ password, confirmation });
		if (!result.success) {
			fieldErrors = z.flattenError(result.error).fieldErrors;
			return;
		}
		let invitation: string;
		try {
			invitation = decodeURIComponent(location.hash.slice(1));
		} catch {
			error = 'This enrollment invitation link is malformed.';
			errorDialog = true;
			return;
		}
		if (!invitation || invitation.length !== 43) {
			error = 'This enrollment invitation link is incomplete.';
			errorDialog = true;
			return;
		}
		busy = true;
		error = '';
		try {
			await opaque.ready;
			const start = opaque.client.startRegistration({ password });
			const response = await send('/enroll/begin', {
				invitation,
				value: start.registrationRequest
			});
			const finish = opaque.client.finishRegistration({
				password,
				clientRegistrationState: start.clientRegistrationState,
				registrationResponse: response.value,
				keyStretching
			});
			await send('/enroll/finish', { invitation, value: finish.registrationRecord }, false);
			router.replace({
				url: '#',
				onSuccess: () => {
					router.visit('/login', {
						onSuccess: () => {
							toast.success('Account created.', {
								description: 'Your account is ready. Sign in to continue.'
							});
						}
					});
				}
			});
		} catch {
			error = 'This enrollment invitation is invalid, expired, or already used.';
			errorDialog = true;
		} finally {
			busy = false;
			password = '';
			confirmation = '';
		}
	}

	async function send(path: string, body: object, parseJson = true) {
		const csrf = decodeURIComponent(
			document.cookie
				.split('; ')
				.find((cookie) => cookie.startsWith('XSRF-TOKEN='))
				?.split('=')[1] ?? ''
		);
		const response = await fetch(path, {
			method: 'POST',
			headers: {
				'Content-Type': 'application/json',
				Accept: 'application/json',
				'X-XSRF-TOKEN': csrf
			},
			body: JSON.stringify(body)
		});
		if (!response.ok) throw new Error('Enrollment failed');
		return parseJson ? response.json() : null;
	}
</script>

<svelte:head>
	<title>Set up account | {appName}</title>
	<meta name="description" content="Choose a password for your registry account" />
</svelte:head>

<Card.Root class="w-full max-w-sm">
	<form class="contents" onsubmit={submit}>
		<Card.Header>
			<Card.Title>Set up your account</Card.Title>
			<Card.Description>
				Choose a password. It is protected by OPAQUE and is never sent to the server.
			</Card.Description>
			<Card.Action>
				<ThemeSelect />
			</Card.Action>
		</Card.Header>
		<Card.Content>
			<Field.Set>
				<Field.Group>
					<Field.Field>
						<Field.Label>Password</Field.Label>
						<Input
							id="password"
							name="password"
							type="password"
							autocomplete="new-password"
							bind:value={password}
							aria-invalid={fieldErrors.password?.length > 0}
						/>
						<FormErrors errors={fieldErrors.password} />
					</Field.Field>
					<Field.Field>
						<Field.Label>Confirm Password</Field.Label>
						<Input
							id="confirmation"
							name="confirmation"
							type="password"
							autocomplete="new-password"
							bind:value={confirmation}
							aria-invalid={fieldErrors.confirmation?.length > 0}
						/>
						<FormErrors errors={fieldErrors.confirmation} />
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

<AlertDialog.Root bind:open={errorDialog}>
	<AlertDialog.Content>
		<AlertDialog.Header>
			<AlertDialog.Title>Error</AlertDialog.Title>
			<AlertDialog.Description>{error}</AlertDialog.Description>
		</AlertDialog.Header>
		<AlertDialog.Footer>
			<AlertDialog.Cancel>OK</AlertDialog.Cancel>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
