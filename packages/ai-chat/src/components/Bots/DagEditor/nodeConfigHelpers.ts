import type { Blackboard, BotSpec, ConnectorConfig, DAGNode } from './types';

export function strCfg(
  cfg: Record<string, unknown> | undefined,
  key: string,
  fallback = '',
): string {
  const v = cfg?.[key];
  return typeof v === 'string' ? v : fallback;
}

export function numCfg(
  cfg: Record<string, unknown> | undefined,
  key: string,
  fallback: number,
): number {
  const v = cfg?.[key];
  return typeof v === 'number' && !Number.isNaN(v) ? v : fallback;
}

export function isPlainObject(v: unknown): v is Record<string, unknown> {
  return v !== null && typeof v === 'object' && !Array.isArray(v);
}

export function prettyJson(v: unknown, fallback = '{}'): string {
  if (v === undefined) return fallback;
  try {
    return JSON.stringify(v, null, 2);
  } catch {
    return fallback;
  }
}

export function appendUpstreamVar(
  node: DAGNode,
  token: string,
  setCfg: (patch: Record<string, unknown>) => void,
  clearJsonDraft: (fieldKey: string) => void,
): void {
  const cfg = node.config ?? {};
  switch (node.type) {
    case 'llm': {
      const prev = strCfg(cfg, 'prompt');
      setCfg({ prompt: prev ? `${prev} ${token}` : token });
      break;
    }
    case 'agent': {
      const prev = strCfg(cfg, 'brief');
      setCfg({ brief: prev ? `${prev} ${token}` : token });
      break;
    }
    case 'hitl_gate': {
      const prev = strCfg(cfg, 'summary');
      setCfg({ summary: prev ? `${prev} ${token}` : token });
      break;
    }
    case 'connector_action': {
      const curParams = isPlainObject(cfg.params) ? cfg.params : {};
      const prevNote = typeof curParams.note === 'string' ? curParams.note : '';
      clearJsonDraft('conn_params');
      setCfg({ params: { ...curParams, note: prevNote ? `${prevNote} ${token}` : token } });
      break;
    }
    case 'transform': {
      if (typeof cfg.template === 'string' || cfg.template === undefined) {
        const prev = typeof cfg.template === 'string' ? cfg.template : '';
        clearJsonDraft('transform_template');
        setCfg({ template: prev ? `${prev} ${token}` : token });
      }
      break;
    }
    case 'evaluator_loop': {
      const gen = isPlainObject(cfg.generator) ? cfg.generator : {};
      const prev = typeof gen.prompt === 'string' ? gen.prompt : '';
      setCfg({ generator: { ...gen, prompt: prev ? `${prev} ${token}` : token } });
      break;
    }
    case 'ledger_op': {
      const prev = strCfg(cfg, 'title');
      setCfg({ title: prev ? `${prev} ${token}` : token });
      break;
    }
    case 'blackboard_op': {
      const prev = strCfg(cfg, 'key');
      setCfg({ key: prev ? `${prev}${token}` : token });
      break;
    }
    case 'emit_event': {
      const curPayload = isPlainObject(cfg.payload) ? cfg.payload : {};
      const prevData = typeof curPayload.data === 'string' ? curPayload.data : '';
      clearJsonDraft('emit_payload');
      setCfg({ payload: { ...curPayload, data: prevData ? `${prevData} ${token}` : token } });
      break;
    }
    case 'router': {
      if (strCfg(cfg, 'mode', 'expr') !== 'expr') {
        const prev = strCfg(cfg, 'prompt');
        setCfg({ prompt: prev ? `${prev} ${token}` : token });
      }
      break;
    }
    default:
      break;
  }
}

export interface NodeProjectOption {
  id: string;
  name: string;
  primary?: string;
}

export interface NodeFormSectionProps {
  node: DAGNode;
  cfg: Record<string, unknown>;
  setCfg: (patch: Record<string, unknown>) => void;
  jsonDrafts: Record<string, string>;
  setJsonDrafts: React.Dispatch<React.SetStateAction<Record<string, string>>>;
  numDrafts: Record<string, string>;
  setNumDrafts: React.Dispatch<React.SetStateAction<Record<string, string>>>;
  setJsonErr: (msg: string) => void;
  connectors?: ConnectorConfig[];
  boards?: Blackboard[];
  bots?: BotSpec[];
  projects?: NodeProjectOption[];
}
