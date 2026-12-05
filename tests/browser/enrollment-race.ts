import assert from 'node:assert/strict';
import { request } from '@playwright/test';
import * as opaque from '@serenity-kit/opaque';

await opaque.ready;
const browser = await request.newContext({ baseURL: process.env.TEST_ORIGIN!, ignoreHTTPSErrors: true });
try {
    await browser.get('/enroll');
    const csrf = (await browser.storageState()).cookies.find((cookie) => cookie.name === 'XSRF-TOKEN')!;
    const headers = { 'X-XSRF-TOKEN': decodeURIComponent(csrf.value), Accept: 'application/json' };
    const invitation = process.env.TEST_INVITATION!;
    const password = 'correct horse registry staple';
    const keyStretching = { 'argon2id-custom': { iterations: 1, memory: 65536, parallelism: 4 } } as const;

    const attempts = await Promise.all(
        [1, 2].map(async () => {
            const start = opaque.client.startRegistration({ password });
            const response = await browser.post('/enrollment-requests', {
                data: { invitation, value: start.registrationRequest },
                headers,
            });
            assert.equal(response.status(), 200, 'both clients begin while the invitation remains unused');
            const challenge = await response.json();
            const finish = opaque.client.finishRegistration({
                password,
                clientRegistrationState: start.clientRegistrationState,
                registrationResponse: challenge.value,
                keyStretching,
            });
            const enrollment = await browser.post('/enroll', {
                data: { invitation, value: finish.registrationRecord },
                headers,
            });
            return enrollment.status();
        }),
    );

    assert.deepEqual(
        attempts.sort((left, right) => left - right),
        [200, 422],
        'only one competing enrollment can consume the invitation',
    );
    console.log('PASS concurrent OPAQUE enrollment replay admits one client and rejects the other');
} finally {
    await browser.dispose();
}
