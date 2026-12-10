import dagre from '@dagrejs/dagre';

import type { DAGNode, DAGEdge, PlaybookDAG } from './types';

/**
 * Computes an automatic left-to-right directed layout via dagre (MIT).
 */
export function autoLayoutDag(dag: PlaybookDAG): PlaybookDAG {
  const g = new dagre.graphlib.Graph();
  g.setGraph({ rankdir: 'LR', nodesep: 48, ranksep: 90, marginx: 40, marginy: 40 });
  g.setDefaultEdgeLabel(() => ({}));

  for (const n of dag.nodes) {
    g.setNode(n.id, { width: 210, height: 84 });
  }
  for (const e of dag.edges) {
    if (g.hasNode(e.source) && g.hasNode(e.target)) {
      g.setEdge(e.source, e.target);
    }
  }
  dagre.layout(g);

  const nodes: DAGNode[] = dag.nodes.map((n) => {
    const pos = g.node(n.id) as { x: number; y: number } | undefined;
    if (!pos) return n;
    return {
      ...n,
      position: {
        x: Math.round(pos.x - 105),
        y: Math.round(pos.y - 42),
      },
    };
  });
  return { ...dag, nodes };
}

function encodeScalar(val: unknown): string {
  if (val === null || val === undefined) return 'null';
  if (typeof val === 'number' || typeof val === 'boolean') return String(val);
  if (typeof val === 'string') {
    if (
      val === '' ||
      /[:\n\r#{}[\],&*!|>'"%@`?]/.test(val) ||
      /^\s|\s$/.test(val) ||
      val === 'true' ||
      val === 'false' ||
      val === 'null' ||
      !Number.isNaN(Number(val))
    ) {
      return JSON.stringify(val);
    }
    return val;
  }
  return JSON.stringify(val);
}

function dumpYamlValue(val: unknown, indent: number): string[] {
  const pad = ' '.repeat(indent);
  if (Array.isArray(val)) {
    if (val.length === 0) return ['[]'];
    const lines: string[] = [];
    for (const item of val) {
      if (item !== null && typeof item === 'object' && !Array.isArray(item)) {
        const entries = Object.entries(item as Record<string, unknown>).filter(
          ([, v]) => v !== undefined,
        );
        if (entries.length === 0) {
          lines.push(`${pad}- {}`);
          continue;
        }
        const [firstK, firstV] = entries[0];
        if (firstV !== null && typeof firstV === 'object') {
          lines.push(`${pad}- ${firstK}:`);
          lines.push(...dumpYamlValue(firstV, indent + 4));
        } else {
          lines.push(`${pad}- ${firstK}: ${encodeScalar(firstV)}`);
        }
        for (let i = 1; i < entries.length; i++) {
          const [k, v] = entries[i];
          if (v !== null && typeof v === 'object') {
            if (Array.isArray(v) && v.length === 0) {
              lines.push(`${pad}  ${k}: []`);
            } else if (!Array.isArray(v) && Object.keys(v).length === 0) {
              lines.push(`${pad}  ${k}: {}`);
            } else {
              lines.push(`${pad}  ${k}:`);
              lines.push(...dumpYamlValue(v, indent + 4));
            }
          } else {
            lines.push(`${pad}  ${k}: ${encodeScalar(v)}`);
          }
        }
      } else {
        lines.push(`${pad}- ${encodeScalar(item)}`);
      }
    }
    return lines;
  }
  if (val !== null && typeof val === 'object') {
    const entries = Object.entries(val as Record<string, unknown>).filter(
      ([, v]) => v !== undefined,
    );
    if (entries.length === 0) return ['{}'];
    const lines: string[] = [];
    for (const [k, v] of entries) {
      if (v !== null && typeof v === 'object') {
        if (Array.isArray(v) && v.length === 0) {
          lines.push(`${pad}${k}: []`);
        } else if (!Array.isArray(v) && Object.keys(v).length === 0) {
          lines.push(`${pad}${k}: {}`);
        } else {
          lines.push(`${pad}${k}:`);
          lines.push(...dumpYamlValue(v, indent + 2));
        }
      } else {
        lines.push(`${pad}${k}: ${encodeScalar(v)}`);
      }
    }
    return lines;
  }
  return [`${pad}${encodeScalar(val)}`];
}

/**
 * Lossless serialization of PlaybookDAG to clean deterministic YAML.
 */
export function playbookToYaml(dag: PlaybookDAG): string {
  const normalized: PlaybookDAG = {
    schemaVersion: dag.schemaVersion ?? 1,
    nodes: dag.nodes.map((n) => ({
      id: n.id,
      type: n.type,
      label: n.label,
      position: { x: Math.round(n.position.x), y: Math.round(n.position.y) },
      ...(n.config && Object.keys(n.config).length > 0 ? { config: n.config } : {}),
    })),
    edges: dag.edges.map((e) => ({
      id: e.id,
      source: e.source,
      ...(e.sourceHandle ? { sourceHandle: e.sourceHandle } : {}),
      target: e.target,
      ...(e.targetHandle ? { targetHandle: e.targetHandle } : {}),
      ...(e.label ? { label: e.label } : {}),
    })),
    ...(dag.viewport ? { viewport: dag.viewport } : {}),
  };
  return dumpYamlValue(normalized, 0).join('\n') + '\n';
}

function parseScalar(raw: string): unknown {
  const s = raw.trim();
  if (s === '[]') return [];
  if (s === '{}') return {};
  if (s === 'null' || s === '~') return null;
  if (s === 'true') return true;
  if (s === 'false') return false;
  if ((s.startsWith('"') && s.endsWith('"')) || (s.startsWith("'") && s.endsWith("'"))) {
    if (s.startsWith('"')) {
      try {
        return JSON.parse(s);
      } catch {
        return s.slice(1, -1);
      }
    }
    return s.slice(1, -1);
  }
  if (s.startsWith('{') || s.startsWith('[')) {
    try {
      return JSON.parse(s);
    } catch {
      return s;
    }
  }
  if (/^-?\d+(\.\d+)?$/.test(s)) {
    return Number(s);
  }
  return s;
}

interface RawLine {
  indent: number;
  text: string;
}

function parseYamlBlock(lines: RawLine[], idx: number, minIndent: number): [unknown, number] {
  if (idx >= lines.length || lines[idx].indent < minIndent) {
    return [{}, idx];
  }
  const baseIndent = lines[idx].indent;
  if (lines[idx].text.startsWith('-')) {
    const arr: unknown[] = [];
    while (
      idx < lines.length &&
      lines[idx].indent === baseIndent &&
      lines[idx].text.startsWith('-')
    ) {
      const rest = lines[idx].text.slice(1).trim();
      idx++;
      if (!rest) {
        const [child, nextIdx] = parseYamlBlock(lines, idx, baseIndent + 1);
        arr.push(child);
        idx = nextIdx;
        continue;
      }
      const colonIdx = findColonIndex(rest);
      if (colonIdx > 0) {
        const obj: Record<string, unknown> = {};
        const key = rest.slice(0, colonIdx).trim();
        const valRaw = rest.slice(colonIdx + 1).trim();
        if (valRaw) {
          obj[key] = parseScalar(valRaw);
        } else {
          const [child, nextIdx] = parseYamlBlock(lines, idx, baseIndent + 2);
          obj[key] = child;
          idx = nextIdx;
        }
        if (idx < lines.length && lines[idx].indent > baseIndent) {
          const [more, nextIdx] = parseYamlBlock(lines, idx, baseIndent + 1);
          if (more && typeof more === 'object' && !Array.isArray(more)) {
            Object.assign(obj, more);
          }
          idx = nextIdx;
        }
        arr.push(obj);
      } else {
        arr.push(parseScalar(rest));
      }
    }
    return [arr, idx];
  }

  const obj: Record<string, unknown> = {};
  while (
    idx < lines.length &&
    lines[idx].indent === baseIndent &&
    !lines[idx].text.startsWith('-')
  ) {
    const colonIdx = findColonIndex(lines[idx].text);
    if (colonIdx < 0) {
      idx++;
      continue;
    }
    const key = lines[idx].text.slice(0, colonIdx).trim();
    const valRaw = lines[idx].text.slice(colonIdx + 1).trim();
    idx++;
    if (valRaw) {
      obj[key] = parseScalar(valRaw);
    } else {
      const [child, nextIdx] = parseYamlBlock(lines, idx, baseIndent + 1);
      obj[key] = child;
      idx = nextIdx;
    }
  }
  return [obj, idx];
}

function findColonIndex(line: string): number {
  let quote = '';
  for (let i = 0; i < line.length; i++) {
    const ch = line[i];
    if (ch === '"' || ch === "'") {
      quote = quote === ch ? '' : quote || ch;
      continue;
    }
    if (!quote && ch === ':' && (i + 1 === line.length || line[i + 1] === ' ')) {
      return i;
    }
  }
  return -1;
}

/**
 * Parses YAML (or JSON) back into a normalized PlaybookDAG.
 */
export function yamlToPlaybook(text: string): PlaybookDAG {
  const trimmed = text.trim();
  if (!trimmed) {
    return { schemaVersion: 1, nodes: [], edges: [] };
  }
  if (trimmed.startsWith('{')) {
    const parsed = JSON.parse(trimmed) as PlaybookDAG;
    return normalizeParsedDag(parsed);
  }
  const rawLines: RawLine[] = [];
  for (const raw of trimmed.split(/\r?\n/)) {
    if (!raw.trim() || raw.trimStart().startsWith('#')) continue;
    const indent = raw.length - raw.trimStart().length;
    rawLines.push({ indent, text: raw.trim() });
  }
  const [root] = parseYamlBlock(rawLines, 0, 0);
  if (!root || typeof root !== 'object' || Array.isArray(root)) {
    throw new Error('Invalid playbook YAML');
  }
  return normalizeParsedDag(root as Partial<PlaybookDAG>);
}

function normalizeParsedDag(raw: Partial<PlaybookDAG>): PlaybookDAG {
  if (!Array.isArray(raw.nodes)) {
    throw new Error('Playbook nodes must be an array');
  }
  const nodes: DAGNode[] = raw.nodes.map((n, i) => ({
    id: String(n.id || `n_${i + 1}`),
    type: String(n.type || 'transform'),
    label: String(n.label ?? n.type ?? `Step ${i + 1}`),
    position: {
      x: Number(n.position?.x ?? 80 + i * 240),
      y: Number(n.position?.y ?? 140),
    },
    ...(n.config ? { config: n.config } : {}),
  }));
  const edges: DAGEdge[] = Array.isArray(raw.edges)
    ? raw.edges.map((e, i) => ({
        id: String(e.id || `e_${i + 1}`),
        source: String(e.source || ''),
        ...(e.sourceHandle ? { sourceHandle: String(e.sourceHandle) } : {}),
        target: String(e.target || ''),
        ...(e.targetHandle ? { targetHandle: String(e.targetHandle) } : {}),
        ...(e.label ? { label: String(e.label) } : {}),
      }))
    : [];
  return {
    schemaVersion: Number(raw.schemaVersion ?? 1),
    nodes,
    edges,
    ...(raw.viewport ? { viewport: raw.viewport } : {}),
  };
}
