// @vitest-environment happy-dom
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { ReactFlowProvider } from '@xyflow/react';
import React from 'react';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { BotFlowNode } from '../src/components/Bots/DagEditor/BotFlowNode';
import { DagEditor } from '../src/components/Bots/DagEditor/DagEditor';
import { NodeInspector } from '../src/components/Bots/DagEditor/NodeInspector';
import {
  NODE_CATALOG,
  type BotRunDetail,
  type PlaybookDAG,
} from '../src/components/Bots/DagEditor/types';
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

  it('handles complex YAML edge cases losslessly and rejects malformed/NaN YAML strictly', () => {
    const complexDag: PlaybookDAG = {
      schemaVersion: 1,
      nodes: [
        {
          id: 'n_router',
          type: 'router',
          label: 'Say "a: b" done',
          position: { x: 10, y: 20 },
          config: {
            routes: [],
            emptyMap: {},
            tildeLiteral: '~',
            note: 'Say "a: b" done',
          },
        },
      ],
      edges: [],
    };
    const yaml = playbookToYaml(complexDag);
    const decoded = yamlToPlaybook(yaml);
    expect(decoded.nodes[0].label).toBe('Say "a: b" done');
    expect(decoded.nodes[0].config?.routes).toEqual([]);
    expect(decoded.nodes[0].config?.emptyMap).toEqual({});
    expect(decoded.nodes[0].config?.tildeLiteral).toBe('~');

    // Multiline YAML block scalar
    const blockYaml = `
schemaVersion: 1
nodes:
  - id: n1
    type: llm
    label: Block
    position:
      x: 0
      y: 0
    config:
      prompt: |
        Line one
        Line two
edges: []
`;
    const blockDecoded = yamlToPlaybook(blockYaml);
    expect(String(blockDecoded.nodes[0].config?.prompt)).toContain('Line one');
    expect(String(blockDecoded.nodes[0].config?.prompt)).toContain('Line two');

    // Reject malformed YAML instead of silent truncation
    expect(() => yamlToPlaybook('nodes: [1, 2\n')).toThrow();
    // Reject non-numeric coordinates instead of producing NaN
    expect(() =>
      yamlToPlaybook(
        'schemaVersion: 1\nnodes:\n  - id: n1\n    position:\n      x: bad\n      y: 0\n',
      ),
    ).toThrow();
    // Reject null node elements
    expect(() => yamlToPlaybook('schemaVersion: 1\nnodes:\n  - null\n')).toThrow();
  });

  it('inserts nodes without mutating NODE_CATALOG, syncs YAML on bot switch, and allows failed Replay', () => {
    const catalogSnapshot = JSON.stringify(NODE_CATALOG);
    const onChange = vi.fn();
    const onReplay = vi.fn();
    const onGenerate = vi.fn();

    const runDetail: BotRunDetail = {
      run: {
        id: 'run-1',
        botId: 'bot-a',
        status: 'failed',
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
          status: 'failed',
          startedAt: 1012,
          durationMs: 140,
          tokensUsed: 30,
          error: 'rate limit',
          input: { text: 'hello' },
        },
      ],
    };

    const { rerender } = render(
      <DagEditor
        botId="bot-a"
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

    // Insert node via palette click without mutating NODE_CATALOG
    fireEvent.click(screen.getByRole('button', { name: /路由分流|Router/i }));
    expect(onChange).toHaveBeenCalled();
    const inserted = onChange.mock.calls[0][0] as PlaybookDAG;
    expect(inserted.nodes.length).toBe(3);
    expect(JSON.stringify(NODE_CATALOG)).toBe(catalogSnapshot);

    // NL-to-DAG toolbar trigger
    const nlInput = screen.getByPlaceholderText(/Bot 流程|workflow/i);
    fireEvent.change(nlInput, { target: { value: 'Daily summarize issues' } });
    fireEvent.click(screen.getByRole('button', { name: /智能生成|Generate DAG/i }));
    expect(onGenerate).toHaveBeenCalledWith('Daily summarize issues');

    // Toggle validation banner
    fireEvent.click(screen.getByRole('button', { name: /1 issues|1 个校验问题/ }));
    expect(screen.getByText(/Prompt check failed/)).toBeTruthy();

    // Switch to YAML mode on Bot A, then switch botId to Bot B -> yamlDraft must sync to Bot B
    fireEvent.click(screen.getByRole('button', { name: /YAML/ }));
    const yamlArea = screen.getByLabelText(/YAML/) as HTMLTextAreaElement;
    expect(yamlArea.value).toContain('n_llm');

    const botBDag: PlaybookDAG = {
      schemaVersion: 1,
      nodes: [{ id: 'bot_b_trigger', type: 'trigger', label: 'Bot B', position: { x: 0, y: 0 } }],
      edges: [],
    };
    rerender(<DagEditor botId="bot-b" dag={botBDag} onChange={onChange} />);
    expect((screen.getByLabelText(/YAML/) as HTMLTextAreaElement).value).toContain('bot_b_trigger');
    expect((screen.getByLabelText(/YAML/) as HTMLTextAreaElement).value).not.toContain('n_llm');

    // NodeInspector shows X-Ray checkpoint details and Router routes JSON editor
    const onChangeNode = vi.fn();
    render(
      <NodeInspector
        node={{
          id: 'n_router',
          type: 'router',
          label: 'Route',
          position: { x: 0, y: 0 },
          config: { mode: 'expr', defaultPort: 'other', routes: [] },
        }}
        allNodes={SAMPLE_DAG.nodes}
        checkpoint={runDetail.checkpoints[1]}
        onChangeNode={onChangeNode}
        onDeleteNode={vi.fn()}
      />,
    );
    expect(screen.getByTestId('xray-checkpoint-detail').textContent).toContain('rate limit');
    expect(screen.getByLabelText(/Routes|路由规则/i)).toBeTruthy();

    // NodeInspector: editing transform textarea then clicking upstream variable chip must update textarea
    const onTransformChange = vi.fn();
    const StatefulInspector: React.FC = () => {
      const [tfNode, setTfNode] = React.useState<{
        id: string;
        type: string;
        label: string;
        position: { x: number; y: number };
        config?: Record<string, unknown>;
      }>({
        id: 'n_tf',
        type: 'transform',
        label: 'Transform',
        position: { x: 0, y: 0 },
        config: { template: 'hello' },
      });
      return (
        <NodeInspector
          node={tfNode}
          allNodes={SAMPLE_DAG.nodes}
          onChangeNode={(u) => {
            setTfNode(u);
            onTransformChange(u);
          }}
          onDeleteNode={vi.fn()}
        />
      );
    };
    render(<StatefulInspector />);
    const tplArea = screen.getByLabelText(
      /Output Template|输出模板|Template Expression/i,
    ) as HTMLTextAreaElement;
    fireEvent.change(tplArea, { target: { value: 'draft' } });
    const chips = screen.getAllByRole('button', { name: '{{ trigger.payload }}' });
    fireEvent.click(chips[chips.length - 1]);
    expect(onTransformChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ config: { template: 'draft {{ trigger.payload }}' } }),
    );
    expect(tplArea.value).toBe('draft {{ trigger.payload }}');

    // Render BotFlowNode with failed checkpoint -> Replay button must work on failed steps too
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
    fireEvent.click(screen.getByRole('button', { name: /Replay|从此处重放/i }));
    expect(onReplay).toHaveBeenCalledWith('n_llm');
  });
});
