import http from 'node:http';

import { expect } from 'playwright/test';
import { it } from 'vitest';

import { connectContract } from '../lib/contract';
import { E2E } from '../lib/ui';

async function openNomiChat(page: E2E['page'], e: E2E): Promise<void> {
  const newChat = page.getByTestId('new-chat').first();
  await expect(newChat).toBeVisible();
  const menu = await newChat.getAttribute('aria-haspopup');
  await newChat.click();
  if (menu === 'menu') {
    await page.getByTestId('new-chat-nomi').click();
  } else {
    const nomiItem = page.getByTestId('new-chat-nomi');
    if (await nomiItem.isVisible().catch(() => false)) await nomiItem.click();
  }
  await expect(e.input()).toBeVisible();
}

it('saves a Markdown answer directly, references a pinned version, then edits the same document', async () => {
  const requests: string[] = [];
  let write: 'revise-weekend' | undefined;
  const server = http.createServer(async (req, res) => {
    let body = '';
    for await (const chunk of req) body += chunk;
    requests.push(body);
    const tool =
      write && body.includes(write) && body.includes('studio_write_document') ? write : undefined;
    if (tool) write = undefined;
    const delta = tool
      ? {
          tool_calls: [
            {
              index: 0,
              id: tool + '-call',
              type: 'function',
              function: {
                name: 'studio_write_document',
                arguments: JSON.stringify({ title: 'Weekend', markdown: '# Weekend\nBudget 4000' }),
              },
            },
          ],
        }
      : {
          content: body.includes('revise-weekend')
            ? 'Revised.'
            : body.includes('read-weekend')
              ? 'Read the plan.'
              : '# Weekend\nBudget 5000',
        };
    res.writeHead(200, { 'Content-Type': 'text/event-stream' });
    const send = (data: unknown) => res.write('data: ' + JSON.stringify(data) + '\n\n');
    send({
      id: 'artifact-test',
      model: 'artifact-test',
      choices: [{ index: 0, delta, finish_reason: null }],
    });
    send({
      id: 'artifact-test',
      model: 'artifact-test',
      choices: [{ index: 0, delta: {}, finish_reason: tool ? 'tool_calls' : 'stop' }],
      usage: { prompt_tokens: 100, completion_tokens: 10, total_tokens: 110 },
    });
    res.end('data: [DONE]\n\n');
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  const port = (server.address() as { port: number }).port;
  let e: E2E | undefined;
  let connection: ReturnType<typeof connectContract> | undefined;
  try {
    e = await E2E.launch(() => ({
      OPENAI_API_KEY: 'e2e-fake-not-a-credential',
      OPENAI_BASE_URL: `http://127.0.0.1:${port}/v1`,
      OPENAI_MODEL: 'artifact-test',
      NOMI_PROVIDER: 'openai',
    }));
    await e.waitSplash();
    const page = e.page;
    connection = connectContract(e.app.chatPageUrl);
    const c = connection.client;
    await openNomiChat(page, e);
    await e.send('draft-weekend');
    await expect(page.getByText('Budget 5000').first()).toBeVisible({ timeout: 15000 });
    await e.waitIdle();
    await page.getByTestId('conv-turn').last().hover();
    await page.getByTestId('message-save-artifact').first().click();
    await expect(page.getByTestId('document-delivery')).toContainText('Weekend');
    const docs = await c.studio.listDocs({ studioType: 'markdown' });
    expect(docs).toHaveLength(1);
    const original = docs[0]!;
    expect(original.contentVersion).toBe(1);
    await openNomiChat(page, e);
    await expect(page.getByTestId('document-delivery')).toHaveCount(0);
    await page.getByTestId('composer-more').first().click();
    await page.getByTestId('composer-artifacts').click();
    const picker = page.getByRole('dialog', { name: '引用产物' });
    await picker.getByRole('checkbox').first().check();
    await picker.getByRole('button', { name: /添加到对话/ }).click();
    await e.send('read-weekend');
    await expect(page.getByText('Read the plan.').first()).toBeVisible({ timeout: 15000 });
    await e.waitIdle();
    expect(requests.some((r) => r.includes('read-weekend') && r.includes('Budget 5000'))).toBe(
      true,
    );
    expect((await c.studio.getDoc({ docId: original.id })).document.contentVersion).toBe(1);
    await page.getByTestId('document-delivery').getByText('继续修改').click();
    write = 'revise-weekend';
    await e.send('revise-weekend');
    await expect(page.getByTestId('document-delivery').last()).toContainText('v1 → v2', {
      timeout: 15000,
    });
    await e.waitIdle();
    await page.getByTestId('document-delivery').last().getByText('查看改动').click();
    await expect(page.getByTestId('document-preview')).toContainText('4000');
    expect(await c.studio.listDocs({ studioType: 'markdown' })).toHaveLength(1);
    expect(
      (await c.studio.getDoc({ docId: original.id, version: 1, includePayloads: true })).payloads
        ?.body,
    ).toContain('5000');
  } catch (error) {
    await e?.dump('artifact-library');
    throw error;
  } finally {
    connection?.close();
    await e?.close();
    server.close();
  }
});
