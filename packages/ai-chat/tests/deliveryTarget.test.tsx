// @vitest-environment happy-dom
import { applyLocale } from '@nomi-ai/ui';
import { render, screen } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it } from 'vitest';

import { UserMessage } from '../src/components/Conversation/Messages';
import { extractStudioArtifact } from '../src/components/Conversation/StudioArtifactCard';
import {
  appendDeliveryTargetInstruction,
  consumePendingDeliveryTarget,
  requestDeliveryTargetCompose,
  stripDeliveryTargetInstruction,
} from '../src/services/deliveryTarget';
import { localizeApprovalOptionLabel } from '../src/utils/approvalLabels';

describe('deliveryTarget helpers', () => {
  afterEach(() => {
    consumePendingDeliveryTarget();
  });

  it('appends and strips canvas/images delivery markers cleanly', () => {
    const raw = 'desktop 所有页面';
    const canvasText = appendDeliveryTargetInstruction(raw, 'canvas');
    expect(canvasText).toContain('Nomi delivery target: canvas');
    expect(stripDeliveryTargetInstruction(canvasText)).toEqual({
      text: raw,
      target: 'canvas',
    });

    const imagesText = appendDeliveryTargetInstruction(canvasText, 'images');
    expect(imagesText).toContain('Nomi delivery target: images');
    expect(imagesText).not.toContain('Nomi delivery target: canvas');
    expect(stripDeliveryTargetInstruction(imagesText)).toEqual({
      text: raw,
      target: 'images',
    });
  });

  it('persists pending target across view remount and consumes it once', () => {
    requestDeliveryTargetCompose('images', 'generate pages');
    expect(consumePendingDeliveryTarget()).toBe('images');
    expect(consumePendingDeliveryTarget()).toBeNull();
  });
});

describe('Codex approval option labels', () => {
  it('localizes session/turn/amendment labels in zh and en', () => {
    applyLocale('zh-CN');
    expect(
      localizeApprovalOptionLabel({
        id: 'accept_session',
        kind: 'allow_always',
        name: 'Allow for this session',
      }),
    ).toBe('本会话允许');
    expect(
      localizeApprovalOptionLabel({
        id: 'scope_turn',
        kind: 'allow_once',
        name: 'Allow for this turn',
      }),
    ).toBe('本轮允许');
    expect(
      localizeApprovalOptionLabel({
        id: 'acceptWithExecpolicyAmendment',
        kind: 'allow_always',
        name: 'Always allow similar commands',
      }),
    ).toBe('始终允许同类命令');
    expect(
      localizeApprovalOptionLabel({
        id: 'applyNetworkPolicyAmendment',
        kind: 'allow_always',
        name: 'Always allow network host',
      }),
    ).toBe('始终允许此网络主机');

    applyLocale('en');
    expect(
      localizeApprovalOptionLabel({
        id: 'accept_session',
        kind: 'allow_always',
        name: 'Allow for this session',
      }),
    ).toBe('Allow for this session');
    applyLocale('zh-CN');
  });
});

describe('StudioArtifactCard recognizes artifact_import_images', () => {
  it('extracts canvas info from artifact_import_images output', () => {
    const info = extractStudioArtifact({
      id: 't1',
      name: 'artifact_import_images',
      status: 'done',
      output: JSON.stringify({
        ok: true,
        importedCount: 3,
        docId: 'doc_abc',
        studioType: 'ui-canvas',
        title: 'Desktop Pages',
        itemCount: 3,
        updatedItemIds: ['i1', 'i2', 'i3'],
        changedCount: 3,
        openComments: 0,
      }),
    });
    expect(info).toEqual({
      tool: 'artifact_import_images',
      docId: 'doc_abc',
      studioType: 'ui-canvas',
      title: 'Desktop Pages',
      itemCount: 3,
      updatedCount: 3,
      changedCount: 3,
      openComments: 0,
      edgeCount: 0,
    });
  });
});

describe('UserMessage hides delivery instruction marker and shows badge', () => {
  it('renders clean user text plus delivery badge', () => {
    applyLocale('zh-CN');
    const text = appendDeliveryTargetInstruction('生成首页设计稿', 'canvas');
    render(
      <UserMessage
        message={{
          id: 'u1',
          role: 'user',
          text,
          at: Date.now(),
        }}
        canEdit={false}
      />,
    );
    expect(screen.getByTestId('msg-delivery-canvas').textContent).toBe('空间画板');
    expect(screen.getByTestId('msg-user').textContent).toContain('生成首页设计稿');
    expect(screen.getByTestId('msg-user').textContent).not.toContain('Nomi delivery target');
  });
});
