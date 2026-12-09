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

try {
    const invitationURL = new URL(process.env.TEST_INVITATION!);
    await page.goto(`${origin}/enroll#${invitationURL.hash.slice(1)}`);
    await page.getByLabel('Password', { exact: true }).fill('correct horse registry staple');
    await page.getByLabel('Confirm password').fill('correct horse registry staple');
    await page.getByRole('button', { name: 'Create account' }).click();
    await page.getByRole('status').filter({ hasText: 'account is ready' }).waitFor();
    await page.waitForURL('**/login');

    await page.getByLabel('Email').fill('admin@example.test');
    await page.getByLabel('Password').fill('correct horse registry staple');
    await page.getByRole('button', { name: 'Sign in' }).click();
    await page.waitForURL('**/dashboard');

    await page.goto(`${origin}/admin/maintenance`);
    await page.getByRole('button', { name: 'Block changes' }).click();
    await page.getByText('Changes are blocked', { exact: true }).waitFor();
    const blockedWrite = await page.evaluate(
        async () => (await fetch('/v2/process-restart/blobs/uploads/', { method: 'POST' })).status,
    );
    assert.equal(blockedWrite, 503, 'public registry mutation is blocked before process restart');
    console.log('MAINTENANCE_BLOCKED');

    const commands = createInterface({ input: process.stdin });
    await new Promise<void>((resolve) => commands.once('line', () => resolve()));

    const blockedAfterRestart = await page.evaluate(
        async () => (await fetch('/v2/process-restart/blobs/uploads/', { method: 'POST' })).status,
    );
    assert.equal(blockedAfterRestart, 503, 'persisted maintenance survives process restart');

    await page.goto(`${origin}/admin/maintenance`);
    await page.getByRole('button', { name: 'Allow changes' }).click();
    await page.getByText('Changes are allowed', { exact: true }).waitFor();
    const writeAfterRecovery = await page.evaluate(
        async () => (await fetch('/v2/process-restart/blobs/uploads/', { method: 'POST' })).status,
    );
    assert.equal(writeAfterRecovery, 401, 'public recovery reopens writes without granting registry authority');
    console.log('MAINTENANCE_RECOVERED');
} finally {
    await browser.close();
}
