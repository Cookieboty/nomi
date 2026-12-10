import dagre from '@dagrejs/dagre';
import { parseDocument, stringify } from 'yaml';

import type { DAGNode, DAGEdge, PlaybookDAG } from './types';

function isPlainObject(v: unknown): v is Record<string, unknown> {
  return v !== null && typeof v === 'object' && !Array.isArray(v);
}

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

/**
 * Lossless serialization of PlaybookDAG to clean deterministic YAML.
 */
export function playbookToYaml(dag: PlaybookDAG): string {
  const normalized: PlaybookDAG = {
    schemaVersion: dag.schemaVersion ?? 1,
    nodes: (dag.nodes ?? []).map((n) => ({
      id: n.id,
      type: n.type,
      label: n.label,
      position: {
        x: Math.round(Number.isFinite(n.position?.x) ? n.position.x : 0),
        y: Math.round(Number.isFinite(n.position?.y) ? n.position.y : 0),
      },
      ...(n.config && Object.keys(n.config).length > 0 ? { config: n.config } : {}),
    })),
    edges: (dag.edges ?? []).map((e) => ({
      id: e.id,
      source: e.source,
      ...(e.sourceHandle ? { sourceHandle: e.sourceHandle } : {}),
      target: e.target,
      ...(e.targetHandle ? { targetHandle: e.targetHandle } : {}),
      ...(e.label ? { label: e.label } : {}),
    })),
    ...(dag.viewport ? { viewport: dag.viewport } : {}),
  };
  return stringify(normalized, { indent: 2, lineWidth: 0 });
}

/**
 * Parses YAML (or JSON) strictly into a normalized PlaybookDAG without silent truncation or NaN coercion.
 */
export function yamlToPlaybook(text: string): PlaybookDAG {
  const trimmed = text.trim();
  if (!trimmed) {
    return { schemaVersion: 1, nodes: [], edges: [] };
  }
  const doc = parseDocument(trimmed, { prettyErrors: true, uniqueKeys: true });
  if (doc.errors.length > 0) {
    throw new Error(doc.errors[0].message);
  }
  const root = doc.toJS() as unknown;
  if (!isPlainObject(root)) {
    throw new Error('Invalid playbook YAML: root must be a mapping object');
  }
  return normalizeParsedDag(root);
}

function finiteNumber(v: unknown, fallback: number, fieldName: string): number {
  if (v === undefined) return fallback;
  if (typeof v !== 'number' || !Number.isFinite(v)) {
    throw new Error(`Invalid playbook YAML: ${fieldName} must be a finite number`);
  }
  return v;
}

function normalizeParsedDag(raw: Record<string, unknown>): PlaybookDAG {
  const svRaw = raw.schemaVersion;
  let schemaVersion = 1;
  if (svRaw !== undefined) {
    if (
      typeof svRaw !== 'number' ||
      !Number.isFinite(svRaw) ||
      !Number.isInteger(svRaw) ||
      svRaw <= 0
    ) {
      throw new Error('Invalid playbook YAML: schemaVersion must be a positive integer');
    }
    schemaVersion = svRaw;
  }

  if (!Array.isArray(raw.nodes)) {
    throw new Error('Playbook nodes must be an array');
  }
  const nodes: DAGNode[] = raw.nodes.map((item, i) => {
    if (!isPlainObject(item)) {
      throw new Error(`Invalid playbook YAML: nodes[${i}] must be an object`);
    }
    let posX = 80 + i * 240;
    let posY = 140;
    if (item.position !== undefined) {
      if (!isPlainObject(item.position)) {
        throw new Error(`Invalid playbook YAML: nodes[${i}].position must be an object`);
      }
      posX = finiteNumber(item.position.x, posX, `nodes[${i}].position.x`);
      posY = finiteNumber(item.position.y, posY, `nodes[${i}].position.y`);
    }
    let config: Record<string, unknown> | undefined;
    if (item.config !== undefined) {
      if (!isPlainObject(item.config)) {
        throw new Error(`Invalid playbook YAML: nodes[${i}].config must be an object`);
      }
      config = item.config;
    }
    const type = item.type === undefined ? 'transform' : String(item.type);
    return {
      id: String(item.id || `n_${i + 1}`),
      type,
      label: String(item.label ?? type ?? `Step ${i + 1}`),
      position: { x: posX, y: posY },
      ...(config ? { config } : {}),
    };
  });

  if (raw.edges !== undefined && !Array.isArray(raw.edges)) {
    throw new Error('Playbook edges must be an array');
  }
  const edges: DAGEdge[] = Array.isArray(raw.edges)
    ? raw.edges.map((item, i) => {
        if (!isPlainObject(item)) {
          throw new Error(`Invalid playbook YAML: edges[${i}] must be an object`);
        }
        return {
          id: String(item.id || `e_${i + 1}`),
          source: String(item.source || ''),
          ...(item.sourceHandle ? { sourceHandle: String(item.sourceHandle) } : {}),
          target: String(item.target || ''),
          ...(item.targetHandle ? { targetHandle: String(item.targetHandle) } : {}),
          ...(item.label ? { label: String(item.label) } : {}),
        };
      })
    : [];

  let viewport: PlaybookDAG['viewport'];
  if (raw.viewport !== undefined) {
    if (!isPlainObject(raw.viewport)) {
      throw new Error('Invalid playbook YAML: viewport must be an object');
    }
    viewport = {
      x: finiteNumber(raw.viewport.x, 0, 'viewport.x'),
      y: finiteNumber(raw.viewport.y, 0, 'viewport.y'),
      zoom: finiteNumber(raw.viewport.zoom, 1, 'viewport.zoom'),
    };
  }

  return {
    schemaVersion,
    nodes,
    edges,
    ...(viewport ? { viewport } : {}),
  };
}
