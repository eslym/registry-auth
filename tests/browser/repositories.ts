import assert from 'node:assert/strict';
import { chromium } from '@playwright/test';
import { createInterface } from 'node:readline';

const browser = await chromium.launch({
    headless: true,
    ...(process.env.PLAYWRIGHT_EXECUTABLE_PATH ? { executablePath: process.env.PLAYWRIGHT_EXECUTABLE_PATH } : {}),
});
const page = await browser.newPage({ ignoreHTTPSErrors: true });
const commands = createInterface({ input: process.stdin });
const pageErrors: string[] = [];
page.on('pageerror', (error) => pageErrors.push(error.message));

try {
    await page.goto(process.env.TEST_INVITATION!);
    await page.getByLabel('Password', { exact: true }).fill('repository browser password');
    await page.getByLabel('Confirm password').fill('repository browser password');
    await page.getByRole('button', { name: 'Create account' }).click();
    await page
        .getByRole('status')
        .filter({ hasText: /account is ready/ })
        .waitFor();
    console.log('ACCOUNT_READY');
    await new Promise<void>((resolve) => commands.once('line', resolve));

    await page.getByLabel('Email').fill('repository-browser@example.test');
    await page.getByLabel('Password').fill('repository browser password');
    await page.getByRole('button', { name: 'Sign in' }).click();
    await page.waitForURL('**/dashboard');
    const response = await page.goto(`${process.env.TEST_ORIGIN}/repositories`);
    if (response?.status() !== 200) {
        throw new Error(
            `repository list returned ${response?.status()} at ${page.url()}: ${await page.locator('body').innerText()}`,
        );
    }
    try {
        await page.getByRole('heading', { name: 'Repositories', exact: true }).waitFor({ timeout: 5000 });
    } catch {
        throw new Error(
            `repository list did not render at ${page.url()}: ${await page.content()}; page errors=${pageErrors.join(', ')}`,
        );
    }
    await page.getByRole('link', { name: /browse-fixture/ }).click();
    await page.getByRole('heading', { name: 'browse-fixture', exact: true }).waitFor();

    const tags = page.getByRole('table', { name: 'Tags in browse-fixture' });
    await tags.getByRole('row', { name: /stable/ }).waitFor();
    const tagDigest = await tags.getByRole('row', { name: /stable/ }).innerText();
    assert.ok(
        tagDigest.includes(process.env.TEST_REPLACEMENT_DIGEST!),
        'replacement digest is shown for the pushed tag',
    );
    assert.ok(!tagDigest.includes(process.env.TEST_OLD_DIGEST!), 'superseded digest is not shown for the tag');

    const manifests = page.locator('article');
    await manifests.filter({ hasText: process.env.TEST_DIGEST_ONLY! }).waitFor();
    await manifests.filter({ hasText: process.env.TEST_REPLACEMENT_DIGEST! }).waitFor();
    assert.ok(await page.getByText('application/vnd.oci.image.index.v1+json').count());
    assert.ok(await page.getByText('linux/amd64', { exact: true }).count());
    assert.ok(await page.getByText('linux/arm64', { exact: true }).count());
    console.log(
        'PASS real browser repository navigation shows pushed tags, digest-only manifests, replacement and platforms',
    );
} finally {
    commands.close();
    await browser.close();
}
