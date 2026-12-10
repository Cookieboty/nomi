// @vitest-environment happy-dom
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { ReactFlowProvider } from '@xyflow/react';
import React from 'react';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { BotFlowNode } from '../src/components/Bots/DagEditor/BotFlowNode';
import { DagEditor } from '../src/components/Bots/DagEditor/DagEditor';
import type { BotRunDetail, PlaybookDAG } from '../src/components/Bots/DagEditor/types';
import {
  autoLayoutDag,
  playbookToYaml,
  yamlToPlaybook,
} from '../src/components/Bots/DagEditor/yamlCodec';

afterEach(() => {
  cleanup();
});

beforeAll(() => {
  if (typeof globalThis.ResizeObserver === 'undefined') {
    globalThis.ResizeObserver = class {
      observe() {}
      unobserve() {}
      disconnect() {}
    };
  }
});

const SAMPLE_DAG: PlaybookDAG = {
  schemaVersion: 1,
  nodes: [
    { id: 'n_trigger', type: 'trigger', label: 'GitHub Event', position: { x: 40, y: 120 } },
    {
      id: 'n_llm',
      type: 'llm',
      label: 'Summarize',
      position: { x: 280, y: 120 },
      config: { prompt: 'Summarize {{ trigger.payload.title }}' },
    },
  ],
  edges: [{ id: 'e1', source: 'n_trigger', target: 'n_llm' }],
};

describe('DagEditor & yamlCodec', () => {
  it('roundtrips PlaybookDAG losslessly via YAML and applies dagre auto-layout', () => {
    const yaml = playbookToYaml(SAMPLE_DAG);
    expect(yaml).toContain('n_trigger');
    expect(yaml).toContain('Summarize {{ trigger.payload.title }}');

    const decoded = yamlToPlaybook(yaml);
    expect(decoded.nodes).toHaveLength(2);
    expect(decoded.edges).toHaveLength(1);
    expect(decoded.nodes[1].config?.prompt).toBe('Summarize {{ trigger.payload.title }}');

    const laidOut = autoLayoutDag({
      ...SAMPLE_DAG,
      nodes: SAMPLE_DAG.nodes.map((n) => ({ ...n, position: { x: 0, y: 0 } })),
    });
    expect(laidOut.nodes[1].position.x).toBeGreaterThan(laidOut.nodes[0].position.x);
  });

  it('inserts nodes from palette, switches YAML view, shows issues, and triggers X-Ray replay', () => {
    const onChange = vi.fn();
    const onReplay = vi.fn();
    const onGenerate = vi.fn();

    const runDetail: BotRunDetail = {
      run: {
        id: 'run-1',
        botId: 'bot-1',
        status: 'completed',
        triggerKind: 'manual',
        hopCount: 0,
        taintedFromExternal: false,
        usage: { inputTokens: 10, outputTokens: 20, totalTokens: 30, costUsd: 0.001 },
        startedAt: 1000,
      },
      checkpoints: [
        {
          runId: 'run-1',
          nodeId: 'n_trigger',
          attempt: 1,
          status: 'completed',
          startedAt: 1000,
          durationMs: 12,
          tokensUsed: 0,
        },
        {
          runId: 'run-1',
          nodeId: 'n_llm',
          attempt: 1,
          status: 'completed',
          startedAt: 1012,
          durationMs: 140,
          tokensUsed: 30,
        },
      ],
    };

    render(
      <DagEditor
        dag={SAMPLE_DAG}
        onChange={onChange}
        runDetail={runDetail}
        onGenerateFromPrompt={onGenerate}
        onReplayFromStep={onReplay}
        validationIssues={[
          { severity: 'error', nodeId: 'n_llm', code: 'bad_cfg', message: 'Prompt check failed' },
        ]}
      />,
    );

    // Insert node via palette click
    fireEvent.click(screen.getByRole('button', { name: /大模型步骤|LLM Step/i }));
    expect(onChange).toHaveBeenCalled();
    const inserted = onChange.mock.calls[0][0] as PlaybookDAG;
    expect(inserted.nodes.length).toBe(3);

    // NL-to-DAG toolbar trigger
    const nlInput = screen.getByPlaceholderText(/Bot 流程|workflow/i);
    fireEvent.change(nlInput, { target: { value: 'Daily summarize issues' } });
    fireEvent.click(screen.getByRole('button', { name: /智能生成|Generate DAG/i }));
    expect(onGenerate).toHaveBeenCalledWith('Daily summarize issues');

    // Toggle validation banner
    fireEvent.click(screen.getByRole('button', { name: /1 issues|1 个校验问题/ }));
    expect(screen.getByText(/Prompt check failed/)).toBeTruthy();

    // Switch to YAML mode
    fireEvent.click(screen.getByRole('button', { name: /YAML/ }));
    expect(screen.getByLabelText(/YAML/)).toBeTruthy();

    // Render BotFlowNode directly in ReactFlowProvider to verify X-Ray status and replay callback
    render(
      <ReactFlowProvider>
        <BotFlowNode
          id="n_llm"
          type="botNode"
          selected={false}
          dragging={false}
          draggable
          selectable
          deletable
          zIndex={1}
          isConnectable
          positionAbsoluteX={0}
          positionAbsoluteY={0}
          data={{
            label: 'Summarize',
            nodeType: 'llm',
            checkpoint: runDetail.checkpoints[1],
            onReplayFromStep: onReplay,
          }}
        />
      </ReactFlowProvider>,
    );
    expect(screen.getByText('140ms')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: /Replay|重放/i }));
    expect(onReplay).toHaveBeenCalledWith('n_llm');
  });
});
