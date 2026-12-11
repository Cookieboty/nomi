import fs from 'node:fs';
import http from 'node:http';
import path from 'node:path';

import { expect } from 'playwright/test';
import { afterAll, beforeAll, describe, it } from 'vitest';

import { connectContract } from '../lib/contract';
import { E2E } from '../lib/ui';

const PNG =
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=';
const CSV = '\ufeffname,value\r\n原件,42\r\n';

describe('conversation attachment lifecycle (real app, contract, UI, disk and HTTP)', () => {
  let e: E2E;
  let connection: ReturnType<typeof connectContract>;
  let server: http.Server;
  const requests: Record<string, unknown>[] = [];
  let imageId = '';
  let fileId = '';
  let importedId = '';
  let nextTool: { name: string; arguments: string } | undefined;
  async function readWithExistingTool(id: string, name: string, args: Record<string, unknown>) {
    nextTool = { name, arguments: JSON.stringify(args) };
    for await (const _ of connection.client.ai.chat.agentStream({
      provider: 'openai',
      model: 'attachment-test',
      context: false,
      extra: { conversationId: id },
      messages: [
        {
          role: 'user',
          content: 'Re-read the original files and screenshot from this conversation',
        },
      ],
    })) {
      /* consume the actual provider tool loop */
    }
    const request = requests.at(-1)!;
    const wire = JSON.stringify(request);
    expect(wire).toContain('attachment-call');
    expect(wire).not.toContain('"read_attachment"');
    expect(wire).not.toContain('"conversation_attachments"');
    return wire;
  }
  beforeAll(async () => {
    server = http.createServer(async (req, res) => {
      let body = '';
      for await (const chunk of req) body += chunk;
      const input = JSON.parse(body);
      requests.push(input);
      const tool = nextTool;
      nextTool = undefined;
      res.writeHead(200, { 'Content-Type': 'text/event-stream' });
      const delta = tool
        ? { tool_calls: [{ index: 0, id: 'attachment-call', type: 'function', function: tool }] }
        : { content: 'ATTACHMENT_E2E_OK' };
      res.write(
        `data: ${JSON.stringify({ id: 'e2e', model: 'attachment-test', choices: [{ index: 0, delta, finish_reason: null }] })}\n\n`,
      );
      res.write(
        `data: ${JSON.stringify({ id: 'e2e', model: 'attachment-test', choices: [{ index: 0, delta: {}, finish_reason: tool ? 'tool_calls' : 'stop' }], usage: { prompt_tokens: 100, completion_tokens: 5, total_tokens: 105 } })}\n\n`,
      );
      res.end('data: [DONE]\n\n');
    });
    await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
    const port = (server.address() as { port: number }).port;
    e = await E2E.launch((work) => ({
      OPENAI_API_KEY: 'e2e-fake-not-a-credential',
      OPENAI_BASE_URL: `http://127.0.0.1:${port}/v1`,
      OPENAI_MODEL: 'attachment-test',
      NOMI_PROVIDER: 'openai',
      NOMI_TEST_SAVE_FILE: path.join(work, 'conversation.zip'),
      NOMI_TEST_PICK_FILES: path.join(work, 'conversation.zip'),
    }));
    connection = connectContract(e.app.chatPageUrl);
  });
  afterAll(async () => {
    connection?.close();
    await e?.close();
    server?.close();
  });

  it('captures immutable originals and denies cross-conversation reads', async () => {
    const c = connection.client;
    await c.conversations.put({
      meta: {
        id: 'attachment-e2e',
        name: 'Attachment E2E',
        backend: 'nomi',
        projectId: 'archive-project-not-local',
        createdAt: 1,
        updatedAt: 1,
      },
      messages: [{ id: 'u1', role: 'user', content: 'attachment history', timestamp: 1 }],
    });
    fileId = (
      await c.conversations.attachmentImport({
        id: 'attachment-e2e',
        name: '原件.csv',
        data: Buffer.from(CSV).toString('base64'),
        source: 'upload',
      })
    ).id;
    imageId = (
      await c.conversations.attachmentImport({
        id: 'attachment-e2e',
        name: 'original.png',
        data: PNG,
        source: 'file',
      })
    ).id;
    const read = await c.conversations.attachmentRead({
      id: 'attachment-e2e',
      attachmentId: fileId,
    });
    expect(Buffer.from(read.data, 'base64').toString()).toBe(CSV);
    await expect(
      c.conversations.attachmentRead({ id: 'other', attachmentId: fileId }),
    ).rejects.toThrow();
    const image = await e.page.request.get(
      new URL(`/__scheme/chat-asset/attachments/attachment-e2e/${imageId}`, e.app.chatPageUrl).href,
    );
    expect(image.status()).toBe(200);
    expect((await image.body()).toString('base64')).toBe(PNG);
  });

  it('sends actual image bytes and tool-call-linked view_image output to the HTTP provider', async () => {
    const c = connection.client;
    requests.length = 0;
    const options = {
      provider: 'openai',
      model: 'attachment-test',
      context: false as const,
      extra: { conversationId: 'attachment-e2e' },
      messages: [
        {
          role: 'user' as const,
          content: 'Inspect original image',
          images: [{ mime: 'image/png', data: `conversation-attachment:${imageId}` }],
        },
      ],
    };
    for await (const _ of c.ai.chat.stream(options)) {
      /* consume real provider stream */
    }
    expect(JSON.stringify(requests.at(-1))).toContain(`data:image/png;base64,${PNG}`);
    nextTool = { name: 'view_image', arguments: JSON.stringify({ attachment_id: imageId }) };
    for await (const _ of c.ai.chat.agentStream({
      ...options,
      messages: [{ role: 'user', content: 'Use view_image to inspect the attachment' }],
    })) {
      /* full tool loop */
    }
    const wire = JSON.stringify(requests.at(-1));
    expect(wire).toContain('attachment-call');
    expect(wire).toContain(`data:image/png;base64,${PNG}`);
    expect(wire).not.toContain('conversation-attachment:');
    nextTool = {
      name: 'fs_read_text',
      arguments: JSON.stringify({ path: `attachment:${fileId}` }),
    };
    for await (const _ of c.ai.chat.agentStream({
      ...options,
      messages: [{ role: 'user', content: 'Read the original CSV attachment' }],
    })) {
      /* consume */
    }
    expect(JSON.stringify(requests.at(-1))).toContain('原件,42');
  });

  it('managed API retains real active image context across turns and restart without base64 checkpoints', async () => {
    const c = connection.client;
    const ref = await c.conversations.attachmentImport({
      id: 'managed-image-e2e',
      name: 'managed.png',
      data: PNG,
      source: 'file',
    });
    await c.conversations.put({
      meta: { id: 'managed-image-e2e', name: 'Managed images', backend: 'nomi' },
      messages: [],
    });
    await c.conversations.runtimeAdopt({ id: 'managed-image-e2e', backend: 'api', confirm: true });
    const send = async (mid: string, images?: string[]) => {
      const c = connection.client;
      const state = await c.conversations.runtimeState({ id: 'managed-image-e2e' });
      await c.conversations.runtimeSend({
        id: 'managed-image-e2e',
        messageId: mid,
        turnId: mid,
        text: 'Inspect the same original image',
        expectedGeneration: state.generation,
        ...(images ? { images } : {}),
      });
      await expect
        .poll(async () => (await c.conversations.runtimeState({ id: 'managed-image-e2e' })).phase, {
          timeout: 20000,
        })
        .toBe('completed');
    };
    requests.length = 0;
    await send('managed-u1', [`conversation-attachment:${ref.id}`]);
    expect(JSON.stringify(requests.at(-1))).toContain(`data:image/png;base64,${PNG}`);
    const first = await c.conversations.messages({ id: 'managed-image-e2e' });
    expect(JSON.stringify(first)).toContain(`chat-asset://attachments/managed-image-e2e/${ref.id}`);
    connection.close();
    await e.stop();
    await e.start();
    connection = connectContract(e.app.chatPageUrl);
    await send('managed-u2');
    expect(JSON.stringify(requests.at(-1))).toContain(`data:image/png;base64,${PNG}`);
    const checkpoint = fs.readFileSync(
      path.join(e.sandbox.userData, 'conversations', 'managed-v2', 'managed-image-e2e.json'),
      'utf8',
    );
    expect(checkpoint).not.toContain(PNG);
    expect(checkpoint).toContain(`conversation-attachment:${ref.id}`);
    expect(
      (
        await connection.client.conversations.exportArchive({
          id: 'managed-image-e2e',
          defaultName: 'managed.zip',
        })
      ).ok,
    ).toBe(true);
    await connection.client.conversations.delete({ id: 'managed-image-e2e' });
    expect(
      fs.existsSync(
        path.join(e.sandbox.userData, 'conversations', 'managed-v2', 'managed-image-e2e.json'),
      ),
    ).toBe(false);
  });

  it('exports an actual ZIP with full history and originals, then imports as a new conversation', async () => {
    const c = connection.client;
    const result = await c.conversations.exportArchive({
      id: 'attachment-e2e',
      defaultName: 'full.zip',
    });
    expect(result.ok).toBe(true);
    const zip = fs.readFileSync(path.join(e.sandbox.work, 'conversation.zip'));
    expect(zip.subarray(0, 2).toString()).toBe('PK');
    expect(zip.length).toBeGreaterThan(1000);
    const imported = await c.conversations.importArchive({});
    expect(imported.ok).toBe(true);
    importedId = imported.id!;
    expect(importedId).not.toBe('attachment-e2e');
    const refs = await c.conversations.attachments({ id: importedId });
    expect(refs).toHaveLength(2);
    expect((await c.conversations.messages({ id: importedId })).messages).toHaveLength(1);
    expect(
      (await c.conversations.attachmentRead({ id: importedId, attachmentId: fileId })).data,
    ).toBe(Buffer.from(CSV).toString('base64'));
  });

  it('re-reads imported originals through fs_list, fs_search, fs_read_text and view_image', async () => {
    const list = await readWithExistingTool(importedId, 'fs_list', { path: 'attachment:' });
    expect(list).toContain(`attachment:${fileId}`);
    expect(list).toContain(`attachment:${imageId}`);
    expect(
      await readWithExistingTool(importedId, 'fs_search', {
        root: 'attachment:',
        name: '*.csv',
        contains: '42',
      }),
    ).toContain(`attachment:${fileId}`);
    expect(
      await readWithExistingTool(importedId, 'fs_read_text', { path: `attachment:${fileId}` }),
    ).toContain('原件,42');
    expect(
      await readWithExistingTool(importedId, 'view_image', { path: `attachment:${imageId}` }),
    ).toContain(`data:image/png;base64,${PNG}`);
  });

  it('imports from the project row into that project, preserving the destination after restart', async () => {
    const c = connection.client;
    const primary = path.join(e.sandbox.work, 'import-target');
    fs.mkdirSync(primary, { recursive: true });
    const target = await c.project.create({ name: 'Import destination', primary });
    // Keep the destination visible even in agent-filtered project lists.
    await c.conversations.put({
      meta: {
        id: 'import-project-anchor',
        name: 'Project anchor',
        backend: 'nomi',
        projectId: target.id,
        createdAt: Date.now(),
        updatedAt: Date.now(),
      },
      messages: [{ id: 'anchor-u', role: 'user', content: 'anchor', timestamp: Date.now() }],
    });
    await e.selectAgentFilter('nomi');
    const group = e.page.locator(`[data-testid="workspace-group"][data-project="${target.id}"]`);
    await expect(group).toBeVisible();
    // 导入在项目行上单独一个按钮，不用先开新建菜单（顶行那个已经撤了）
    await expect(e.page.getByTestId('import-conversation')).toHaveCount(0);
    await group.getByTestId(`project-import-${target.id}`).click();
    const importedRow = group
      .locator('[data-testid="history-item"]')
      .filter({ hasText: 'Attachment E2E' });
    await expect(importedRow).toBeVisible();
    const id = await importedRow.getAttribute('data-conversation-id');
    expect(id).toBeTruthy();
    await expect(e.page.getByTestId('workspace-new-chat-menu')).toHaveCount(0);
    await expect(
      e.page.getByTestId('workspace-recent').locator(`[data-conversation-id="${id}"]`),
    ).toHaveCount(0);
    expect(await c.conversations.attachments({ id: id! })).toHaveLength(2);
    connection.close();
    await e.stop();
    await e.start();
    connection = connectContract(e.app.chatPageUrl);
    await e.selectAgentFilter('nomi');
    await expect(
      e.page.locator(
        `[data-testid="workspace-group"][data-project="${target.id}"] [data-conversation-id="${id}"]`,
      ),
    ).toBeVisible();
    expect(
      await readWithExistingTool(id!, 'fs_read_text', { path: `attachment:${fileId}` }),
    ).toContain('原件,42');
    expect(
      await readWithExistingTool(id!, 'view_image', { path: `attachment:${imageId}` }),
    ).toContain(`data:image/png;base64,${PNG}`);
    // The extra import must not interfere with last-owner deletion checks below.
    await connection.client.conversations.delete({ id: id! });
  });

  it('permanent deletion immediately removes exclusive resources, protects shared imports and survives restart', async () => {
    const c = connection.client;
    const exclusive = await c.conversations.attachmentImport({
      id: 'attachment-e2e',
      name: 'exclusive.txt',
      data: Buffer.from('exclusive secret').toString('base64'),
      source: 'paste',
    });
    const object = path.join(
      e.sandbox.userData,
      'conversation-assets',
      'objects',
      exclusive.assetId,
    );
    expect(fs.existsSync(object)).toBe(true);
    await c.conversations.delete({ id: 'attachment-e2e' });
    expect(fs.existsSync(object)).toBe(false);
    expect(await c.conversations.deletionStatus({ id: 'attachment-e2e' })).toBe('completed');
    await expect(
      c.conversations.attachmentRead({ id: 'attachment-e2e', attachmentId: imageId }),
    ).rejects.toThrow();
    await expect(
      c.conversations.attachmentImport({
        id: 'attachment-e2e',
        name: 'late.txt',
        data: 'bGF0ZQ==',
        source: 'upload',
      }),
    ).rejects.toThrow();
    expect(
      (await c.conversations.attachmentRead({ id: importedId, attachmentId: imageId })).data,
    ).toBe(PNG);
    connection.close();
    await e.stop();
    await e.start();
    connection = connectContract(e.app.chatPageUrl);
    expect(await connection.client.conversations.deletionStatus({ id: 'attachment-e2e' })).toBe(
      'completed',
    );
    expect(
      (
        await connection.client.conversations.attachmentRead({
          id: importedId,
          attachmentId: fileId,
        })
      ).data,
    ).toBe(Buffer.from(CSV).toString('base64'));
    await connection.client.conversations.delete({ id: importedId });
    expect(
      fs.readdirSync(path.join(e.sandbox.userData, 'conversation-assets', 'objects')),
    ).toHaveLength(0);
    expect(fs.existsSync(path.join(e.sandbox.work, 'conversation.zip'))).toBe(true);
  });

  it('uploads a large file in idempotent bounded contract frames', async () => {
    const c = connection.client;
    const data = Buffer.alloc(2 * 1024 * 1024 + 17, 120);
    const chunks = [
      data.subarray(0, 1024 * 1024),
      data.subarray(1024 * 1024, 2 * 1024 * 1024),
      data.subarray(2 * 1024 * 1024),
    ];
    let ref: Awaited<ReturnType<typeof c.conversations.attachmentUpload>> = null;
    for (let i = 0; i < chunks.length; i++) {
      const input = {
        id: 'chunked-e2e',
        uploadId: 'large-upload',
        name: 'large.txt',
        source: 'upload',
        offset: i * 1024 * 1024,
        final: i === chunks.length - 1,
        data: chunks[i]!.toString('base64'),
      };
      ref = await c.conversations.attachmentUpload(input);
      const retried = await c.conversations.attachmentUpload(input);
      expect(retried?.id).toBe(ref?.id);
    }
    expect(ref).not.toBeNull();
    expect(
      (await c.conversations.attachmentRead({ id: 'chunked-e2e', attachmentId: ref!.id })).data,
    ).toBe(data.toString('base64'));
    await c.conversations.delete({ id: 'chunked-e2e' });
    expect(
      fs.existsSync(path.join(e.sandbox.userData, 'conversation-assets', 'uploads', 'chunked-e2e')),
    ).toBe(false);
  });

  it('composer uploads real CSV bytes and exposes the full ZIP export choice', async () => {
    await e.openGrok();
    await e.page
      .getByTestId('composer-file-input')
      .first()
      .setInputFiles({ name: 'report.csv', mimeType: 'text/csv', buffer: Buffer.from(CSV) });
    await e.send('inspect the attached report');
    await expect
      .poll(() => e.acpRequests('session/prompt').length, { timeout: 20000 })
      .toBeGreaterThan(0);
    await e.waitIdle();
    const state = await connection.client.conversations.state();
    const objects = fs.readdirSync(path.join(e.sandbox.userData, 'conversation-assets', 'objects'));
    expect(
      objects.some((name) =>
        fs
          .readFileSync(path.join(e.sandbox.userData, 'conversation-assets', 'objects', name))
          .equals(Buffer.from(CSV)),
      ),
    ).toBe(true);
    expect(state.conversations.length).toBeGreaterThan(0);
    const meta = state.conversations.find((item) => typeof item.tabId === 'string');
    expect(meta).toBeDefined();
    expect(
      (
        await connection.client.conversations.exportArchive({
          id: meta!.id as string,
          defaultName: 'cli.zip',
        })
      ).ok,
    ).toBe(true);
    await e.page
      .getByRole('button', { name: / · 更多操作$/ })
      .first()
      .click();
    await e.page.getByRole('menuitem', { name: '导出对话' }).click();
    await expect(e.page.getByTestId('export-format-md')).toBeVisible();
    await expect(e.page.getByTestId('export-format-json')).toBeVisible();
    await e.page.getByTestId('export-format-zip').click();
    await expect(e.page.getByTestId('export-include-meta')).toBeDisabled();
    await e.page.getByTestId('export-confirm').click();
    await expect(e.page.getByTestId('export-conversation-dialog')).not.toBeVisible();
    expect(
      fs.readFileSync(path.join(e.sandbox.work, 'conversation.zip')).subarray(0, 2).toString(),
    ).toBe('PK');
    const request = JSON.stringify(e.acpRequests('session/prompt').at(-1));
    expect(request).toContain('/delivery/');
    expect(request).not.toContain('path=\\"attachment:');
    await connection.client.conversations.delete({ id: meta!.id as string });
    await expect
      .poll(async () => JSON.stringify(await connection.client.harness.tabs()))
      .not.toContain(meta!.tabId as string);
    expect(
      fs.existsSync(path.join(e.sandbox.userData, 'harness', 'tabs', `${meta!.tabId}.json`)),
    ).toBe(false);
    expect(await connection.client.conversations.deletionStatus({ id: meta!.id as string })).toBe(
      'completed',
    );
  });

  it('imports a CLI archive back onto the same endpoint and keeps talking there', async () => {
    const c = connection.client;
    const primary = path.join(e.sandbox.work, 'cli-import');
    fs.mkdirSync(primary, { recursive: true });
    const target = await c.project.create({ name: 'CLI import', primary });
    // 归档源：项目里一个真实 CLI 端点（假 Grok）的会话，先发一句话让它有历史
    const tab = await c.harness.tabCreate({ backend: 'grok', projectId: target.id });
    const conversationOfTab = async () => {
      const state = await c.conversations.state();
      return state.conversations.find((row) => (row as { tabId?: string }).tabId === tab.id)?.id;
    };
    await expect.poll(conversationOfTab).toBeTruthy();
    const sourceId = (await conversationOfTab())!;
    await e.selectAgentFilter('grok');
    const group = e.page.locator(`[data-testid="workspace-group"][data-project="${target.id}"]`);
    await expect(group).toBeVisible();
    await e.sessionRowById(sourceId, 'grok').click();
    await e.send('[e2e:stream] 归档前的这句话');
    await e.waitIdle();
    // 导出要求在轮结束（标签不在 running / queued）
    const tabStatus = async () =>
      (await c.harness.tabs()).tabs.find((row) => row.id === tab.id)?.status;
    await expect.poll(tabStatus).not.toMatch(/running|queued/);
    const exported = await c.conversations.exportArchive({
      id: sourceId,
      defaultName: 'grok.zip',
    });
    expect(exported.ok).toBe(true);

    const rowsBefore = await group.getByTestId('history-item').count();
    await group.getByTestId(`project-import-${target.id}`).click();
    // 侧栏稳定后只多一条：临时导入会话在附件拷到标签后就删了
    const rowIds = async () =>
      (
        await group
          .getByTestId('history-item')
          .evaluateAll((els) => els.map((el) => el.getAttribute('data-conversation-id')))
      ).filter((rowId): rowId is string => Boolean(rowId));
    await expect
      .poll(
        async () => {
          const list = await rowIds();
          return (
            list.length === rowsBefore + 1 && !list.some((rowId) => rowId.startsWith('import_'))
          );
        },
        { timeout: 20_000 },
      )
      .toBe(true);
    const ids = await rowIds();
    expect(ids.some((rowId) => rowId.startsWith('import_'))).toBe(false);
    const importedId = ids.find((rowId) => rowId !== sourceId)!;
    expect(importedId).toBeTruthy();

    // 落在同一个端点：会话挂在新建的 Grok 标签上，归档历史进了标签日志
    const state = await c.conversations.state();
    const imported = state.conversations.find((row) => row.id === importedId) as {
      backend?: string;
      tabId?: string;
    };
    expect(imported.backend).toBe('grok');
    expect(imported.tabId).toBeTruthy();
    expect(imported.tabId).not.toBe(tab.id);
    expect((await c.harness.tabs()).tabs.some((row) => row.id === imported.tabId)).toBe(true);
    // CLI 会话的消息在标签日志里（不在 conversations 的消息流），历史得从那边读
    const seeded = await c.harness.tabMessages({ id: imported.tabId! });
    expect(seeded.map((m) => m.role)).toEqual(['user', 'assistant']);
    expect(seeded[0]!.content).toContain('归档前的这句话');
    expect(seeded[1]!.content).toContain('Mock Grok');

    // 导完直接打开的是这条（行落在选中的 conversation-row 里），也切到了 Grok 视图
    await expect(
      e.page
        .locator('[data-testid="conversation-row"][data-active="true"]')
        .locator(`[data-conversation-id="${importedId}"]`),
    ).toBeVisible();
    await expect(e.panel().locator('[data-testid="endpoint-icon-grok"]').first()).toBeVisible();
    // 历史以一整段前文带入这个端点（与分叉到 CLI 一致）
    await expect(e.page.getByTestId('cli-carry-chip')).toContainText('2');

    // 能接着聊，而且历史真的作为上下文送到了同一个端点
    const before = e.acpRequests('session/prompt').length;
    const panel = e.panel();
    await e.sessionRowById(importedId, 'grok').click();
    await e.send('[e2e:stream] 导入后接着说', panel);
    await expect
      .poll(() => e.acpRequests('session/prompt').length, { timeout: 30_000 })
      .toBeGreaterThan(before);
    const prompts = e.acpRequests('session/prompt');
    const lastPrompt = JSON.stringify(prompts[prompts.length - 1]!.params);
    expect(lastPrompt).toContain('导入后接着说');
    expect(lastPrompt).toContain('归档前的这句话');
    await e.waitIdle(panel);
    await expect(panel.getByText('导入后接着说').first()).toBeVisible();
  });
});
