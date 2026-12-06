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
page.on('pageerror', (error) => console.error(`PAGE_ERROR: ${error.stack}`));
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

    const usersPage = await page.goto(`${origin}/users`);
    if (usersPage?.status() !== 200) {
        throw new Error(`users page returned ${usersPage?.status()}: ${await page.locator('body').innerText()}`);
    }
    if ((await page.getByRole('heading', { name: 'Users', exact: true }).count()) === 0) {
        throw new Error(`users page did not render at ${page.url()}: ${await page.content()}`);
    }
    const adminRow = page.locator('tbody tr').first();
    await adminRow.getByLabel('Disable Administrator').check();
    const safeguardResponse = page.waitForResponse(
        (response) => response.request().method() === 'PUT' && new URL(response.url()).pathname.startsWith('/users/'),
    );
    await adminRow.getByRole('button', { name: 'Save changes' }).click();
    await safeguardResponse;
    const safeguardAlert = adminRow.getByRole('alert');
    await safeguardAlert.waitFor();
    assert.match(await safeguardAlert.innerText(), /last enabled administrator/i);
    assert.equal(await page.getByRole('button', { name: 'Delete user' }).first().isDisabled(), true);

    const createForm = page.locator('form').first();
    await createForm.getByLabel('Name').fill('Ordinary User');
    await createForm.getByLabel('Email').fill('admin@example.test');
    await createForm.getByRole('button', { name: 'Create user' }).click();
    await createForm.getByText(/already been taken|already has been taken/i).waitFor();

    await createForm.getByLabel('Name').fill('Ordinary User');
    await createForm.getByLabel('Email').fill('ordinary@example.test');
    await createForm.getByRole('button', { name: 'Create user' }).click();
    const invitationField = page.getByRole('textbox', { name: 'One-time invitation URL' });
    await invitationField.waitFor();
    const ordinaryInvitation = await invitationField.inputValue();
    try {
        await page.waitForFunction(
            () =>
                Array.from(document.querySelectorAll<HTMLInputElement>('tbody tr input[name="email"]')).some(
                    (input) => input.value === 'ordinary@example.test',
                ),
            { timeout: 5000 },
        );
    } catch {
        const emails = await page
            .locator('tbody tr input[name="email"]')
            .evaluateAll((inputs) => inputs.map((input) => (input as HTMLInputElement).value));
        throw new Error(`provisioned user row missing, inputs=${JSON.stringify(emails)}: ${await page.content()}`);
    }
    const ordinaryRowIndex = await page
        .locator('tbody tr input[name="email"]')
        .evaluateAll((inputs) =>
            inputs.findIndex((input) => (input as HTMLInputElement).value === 'ordinary@example.test'),
        );
    assert.notEqual(ordinaryRowIndex, -1, 'newly provisioned user appears in the administration list');
    const ordinaryRulesHref = await page
        .locator('tbody tr')
        .nth(ordinaryRowIndex)
        .getByRole('link', { name: 'Authorization rules' })
        .getAttribute('href');
    assert.ok(ordinaryRulesHref, "ordinary user's rule editor route");
    const adminRulesLink = page.locator('tbody tr').first().getByRole('link', { name: 'Authorization rules' });
    const adminRulesHref = await adminRulesLink.getAttribute('href');
    assert.ok(adminRulesHref, 'administrator rule editor link');
    await adminRulesLink.click();
    await page.getByRole('heading', { name: 'Authorization rules' }).waitFor();
    await page.getByRole('button', { name: 'Add rule' }).click();
    await page.getByRole('button', { name: 'Add rule' }).click();
    const ruleCards = page.locator('article');
    const globRule = 'glob("private/**/{repo,{image,source}}", resource_name)';
    await ruleCards.nth(0).locator('textarea').nth(0).fill(globRule);
    await ruleCards.nth(1).locator('textarea').nth(0).fill('resource_type == "repository"');
    await ruleCards.nth(1).locator('textarea').nth(1).fill('pull');
    const previewResponse = page.waitForResponse((response) =>
        new URL(response.url()).pathname.endsWith('/authorization-rules/preview'),
    );
    await page.getByRole('button', { name: 'Run preview' }).click();
    const previewResult = await previewResponse;
    if (!previewResult.ok())
        throw new Error(`authorization preview returned ${previewResult.status()}: ${await previewResult.text()}`);
    await page.getByRole('status').filter({ hasText: 'First match: rule 2' }).waitFor();
    await page.getByLabel('Resource name').fill('private/repo');
    await page.getByRole('button', { name: 'Run preview' }).click();
    await page.getByRole('status').filter({ hasText: 'First match: rule 1' }).waitFor();
    assert.match(await page.getByRole('status').innerText(), /none \(deny\)/);
    await ruleCards.nth(0).locator('textarea').nth(0).fill('glob("private/{broken", resource_name)');
    const invalidGlobPreview = page.waitForResponse((response) =>
        new URL(response.url()).pathname.endsWith('/authorization-rules/preview'),
    );
    await page.getByRole('button', { name: 'Run preview' }).click();
    assert.equal((await invalidGlobPreview).status(), 422, 'malformed literal glob is rejected by preview');
    await page.getByRole('alert').filter({ hasText: 'Check the rule expressions' }).waitFor();

    await ruleCards.nth(0).locator('textarea').nth(0).fill('glob(resource_name, "private/repo")');
    await page.getByLabel('Resource name').fill('private/{broken');
    const invalidDynamicGlob = page.waitForResponse((response) =>
        new URL(response.url()).pathname.endsWith('/authorization-rules/preview'),
    );
    await page.getByRole('button', { name: 'Run preview' }).click();
    assert.equal((await invalidDynamicGlob).status(), 422, 'malformed dynamic glob fails closed during preview');

    await ruleCards.nth(0).locator('textarea').nth(0).fill(globRule);
    await page.getByLabel('Resource name').fill('private/repo');
    const rulesSaved = page.waitForResponse(
        (response) =>
            response.request().method() === 'PUT' && new URL(response.url()).pathname.endsWith('/authorization-rules'),
    );
    await page.getByRole('button', { name: 'Save rules' }).click();
    assert.ok((await rulesSaved).status() < 400, 'ordered authorization rules save');
    await page.reload();
    assert.equal(await page.locator('article').count(), 2, 'ordered rules persist after reload');
    assert.equal(await page.locator('article textarea').nth(0).inputValue(), globRule);
    await page.goto(`${origin}/users`);
    const ordinaryPage = await browser.newPage({ ignoreHTTPSErrors: true });
    await ordinaryPage.goto(ordinaryInvitation);
    await ordinaryPage.getByLabel('Password', { exact: true }).fill('ordinary user password');
    await ordinaryPage.getByLabel('Confirm password').fill('ordinary user password');
    await ordinaryPage.getByRole('button', { name: 'Create account' }).click();
    await ordinaryPage
        .getByRole('status')
        .filter({ hasText: /account is ready/ })
        .waitFor();
    await ordinaryPage.waitForURL('**/login');
    await ordinaryPage.getByLabel('Email').fill('ordinary@example.test');
    await ordinaryPage.getByLabel('Password').fill('ordinary user password');
    await ordinaryPage.getByRole('button', { name: 'Sign in' }).click();
    await ordinaryPage.waitForURL('**/dashboard');
    const deniedAdminPage = await ordinaryPage.goto(`${origin}/users`);
    assert.equal(deniedAdminPage?.status(), 403, 'ordinary users cannot view account administration');
    const deniedRuleEditor = await ordinaryPage.goto(ordinaryRulesHref);
    assert.equal(deniedRuleEditor?.status(), 403, 'ordinary users cannot open another account rule editor');
    const deniedRulePreview = await ordinaryPage.evaluate(async (path) => {
        const response = await fetch(`${path}/preview`, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
                Accept: 'application/json',
                'X-Requested-With': 'XMLHttpRequest',
            },
            body: JSON.stringify({
                rules: [],
                resource_type: 'repository',
                resource_name: 'library/example',
                credential_kind: 'pat',
            }),
        });
        return response.status;
    }, ordinaryRulesHref);
    assert.equal(deniedRulePreview, 403, 'ordinary users cannot preview account authorization rules');

    await waitForContinue('DELETE_USER_READY');
    page.once('dialog', (dialog) => dialog.accept());
    const deleteResponse = page.waitForResponse(
        (response) =>
            response.request().method() === 'DELETE' && new URL(response.url()).pathname.startsWith('/users/'),
    );
    await page.locator('tbody tr').nth(ordinaryRowIndex).getByRole('button', { name: 'Delete user' }).click();
    const deleted = await deleteResponse;
    if (deleted.status() >= 400) {
        throw new Error(`delete user returned ${deleted.status()}: ${await page.content()}`);
    }
    await page.getByRole('status').filter({ hasText: 'User deleted.' }).waitFor();
    await ordinaryPage.reload();
    await ordinaryPage.waitForURL('**/login');
    await ordinaryPage.close();

    await page.goto(`${origin}/dashboard`);
    await waitForContinue('SESSION_READY');
    await page.reload();
    if ((await page.getByRole('heading', { name: 'Welcome back, Administrator' }).count()) === 0) {
        throw new Error(
            `administrator session did not survive reload at ${page.url()}: ${await page.locator('body').innerText()}`,
        );
    }
    await page.goto(adminRulesHref);
    assert.equal(await page.locator('article').count(), 2, 'ordered rules persist across an application restart');
    await page.goto(`${origin}/dashboard`);

    const mismatch = await page.evaluate(async () => {
        const result = await fetch('/dashboard', {
            headers: { 'X-Inertia': 'true', 'X-Inertia-Version': 'stale', Accept: 'text/html, application/xhtml+xml' },
        });
        return result.status;
    });
    assert.equal(mismatch, 409, 'stale Inertia version requests trigger a full-page reload');

    await page.getByRole('button', { name: 'Sign out' }).click();
    await page.waitForURL('**/login');
    await page.goBack();
    await page.waitForURL('**/login');
    assert.equal(await page.getByRole('heading', { name: 'Welcome back, Administrator' }).count(), 0);
    await signIn();
    await waitForContinue('DISABLED_READY');
    await page.reload();
    await page.waitForURL('**/login');
    commands.close();
    console.log(
        'PASS Chromium enrollment/login/errors, shared props, notifications, version mismatch, restart, disabled accounts, logout and history',
    );
} finally {
    await browser.close();
}
