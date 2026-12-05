import assert from 'node:assert/strict';
import { chromium } from '@playwright/test';
import { createInterface } from 'node:readline';

const executablePath = process.env.PLAYWRIGHT_EXECUTABLE_PATH;
const browser = await chromium.launch({
    headless: true,
    ...(executablePath ? { executablePath } : {}),
});
const page = await browser.newPage({ ignoreHTTPSErrors: true });
const origin = process.env.TEST_ORIGIN!;
const authResponses: string[] = [];
page.on('response', (response) => {
    if (/\/enrollment-requests$|\/enroll$/.test(response.url())) {
        authResponses.push(`${new URL(response.url()).pathname}:${response.status()}`);
    }
});

try {
    async function signIn() {
        await page.getByLabel('Email').fill('admin@example.test');
        await page.getByLabel('Password').fill('correct horse registry staple');
        await page.getByRole('button', { name: 'Sign in' }).click();
        await page.waitForURL('**/dashboard');
        await page.getByRole('heading', { name: 'Welcome back, Administrator' }).waitFor();
    }

    const inviteUrl = new URL(process.env.TEST_INVITATION!);
    const enrollmentURL = `${origin}/enroll#${inviteUrl.hash.slice(1)}`;
    await page.goto(`${origin}/enroll#%ZZ`);
    await page.getByLabel('Password', { exact: true }).fill('correct horse registry staple');
    await page.getByLabel('Confirm password').fill('correct horse registry staple');
    await page.getByRole('button', { name: 'Create account' }).click();
    await page.getByRole('alert').waitFor();
    assert.match(await page.getByRole('alert').innerText(), /invitation link is malformed/);
    await page.goto(`${origin}/login`);

    const response = await page.goto(enrollmentURL);
    assert.equal(response?.status(), 200, 'initial enrollment HTML');
    assert.ok(await page.locator('#app').count(), 'Inertia root element');

    await page.getByLabel('Password', { exact: true }).fill('correct horse registry staple');
    await page.getByLabel('Confirm password').fill('different password');
    await page.getByRole('button', { name: 'Create account' }).click();
    await page.getByRole('alert').waitFor();
    assert.match(await page.getByRole('alert').innerText(), /passwords do not match/);
    await page.getByLabel('Confirm password').fill('correct horse registry staple');
    await page.getByRole('button', { name: 'Create account' }).click();
    await Promise.race([page.getByRole('status').waitFor(), page.getByRole('alert').waitFor()]);
    const enrollmentErrorCount = await page.getByRole('alert').count();
    if (enrollmentErrorCount > 0) {
        assert.fail(`${await page.getByRole('alert').innerText()} (${authResponses.join(', ')})`);
    }
    assert.match(await page.getByRole('status').innerText(), /account is ready/);
    await page.waitForURL('**/login');

    await page.getByLabel('Email').fill('admin@example.test');
    await page.getByLabel('Password').fill('incorrect password');
    await page.getByRole('button', { name: 'Sign in' }).click();
    await page.getByRole('alert').waitFor();
    assert.match(await page.getByRole('alert').innerText(), /Unable to sign in/);

    await signIn();
    assert.equal(await page.getByRole('link', { name: 'Home' }).count(), 1);
    await page.getByRole('button', { name: 'Use dark theme' }).click();
    await page.getByRole('button', { name: 'Use light theme' }).waitFor();
    await page.getByRole('button', { name: 'Use light theme' }).click();
    assert.equal(await page.getByRole('status').innerText(), 'Signed in successfully.');
    await page.locator('header').getByText('Administrator').waitFor();

    const commands = createInterface({ input: process.stdin });
    async function waitForContinue(marker: string) {
        const resume = new Promise<void>((resolve) => commands.once('line', () => resolve()));
        console.log(marker);
        await resume;
    }

    await waitForContinue('SESSION_READY');
    await page.reload();
    await page.getByRole('heading', { name: 'Welcome back, Administrator' }).waitFor();

    const mismatch = await page.evaluate(async () => {
        const result = await fetch('/dashboard', {
            headers: { 'X-Inertia': 'true', 'X-Inertia-Version': 'stale', Accept: 'text/html, application/xhtml+xml' },
        });
        return result.status;
    });
    assert.equal(mismatch, 409, 'stale Inertia version requests trigger a full-page reload');

    await waitForContinue('IDLE_READY');
    await page.reload();
    await page.waitForURL('**/login');
    await signIn();

    await page.getByRole('button', { name: 'Sign out' }).click();
    await page.waitForURL('**/login');
    await page.goBack();
    await page.waitForURL('**/login');
    assert.equal(await page.getByRole('heading', { name: 'Welcome back, Administrator' }).count(), 0);
    await signIn();
    await waitForContinue('ABSOLUTE_READY');
    await page.reload();
    await page.waitForURL('**/login');
    await signIn();
    await waitForContinue('DISABLED_READY');
    await page.reload();
    await page.waitForURL('**/login');
    commands.close();
    console.log(
        'PASS Chromium enrollment/login/errors, shared props, notifications, version mismatch, restart, idle/absolute expiry, disabled accounts, logout and history',
    );
} finally {
    await browser.close();
}
