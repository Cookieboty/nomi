// Pure-Dart lightweight Mermaid diagram renderer for flowchart/graph and sequenceDiagram.
// Complex or unsupported Mermaid syntax cleanly falls back so the caller displays source code.
import 'package:material_ui/material_ui.dart';

import '../icons.dart';
import '../theme.dart';

class MermaidFlowEdge {
  const MermaidFlowEdge({required this.from, required this.to, this.label = ''});
  final String from;
  final String to;
  final String label;
}

class MermaidFlowGraph {
  const MermaidFlowGraph({
    required this.direction,
    required this.nodes,
    required this.edges,
  });

  final String direction; // TD | TB | LR | RL
  final Map<String, String> nodes;
  final List<MermaidFlowEdge> edges;
}

class MermaidSeqStep {
  const MermaidSeqStep({
    required this.from,
    required this.to,
    required this.label,
    this.dashed = false,
  });
  final String from;
  final String to;
  final String label;
  final bool dashed;
}

class MermaidSequence {
  const MermaidSequence({required this.participants, required this.steps});
  final List<String> participants;
  final List<MermaidSeqStep> steps;
}

bool canRenderMermaidDiagram(String src) =>
    parseMermaidFlow(src) != null || parseMermaidSequence(src) != null;

MermaidFlowGraph? parseMermaidFlow(String src) {
  final lines = src
      .split('\n')
      .map((l) => l.trim())
      .where((l) => l.isNotEmpty && !l.startsWith('%%'))
      .toList();
  if (lines.length < 2) return null;
  final head = RegExp(r'^(?:flowchart|graph)\s+(TD|TB|BT|LR|RL)\b', caseSensitive: false)
      .firstMatch(lines.first);
  if (head == null) return null;
  final dir = head.group(1)!.toUpperCase();
  final nodes = <String, String>{};
  final edges = <MermaidFlowEdge>[];
  final edgeRe = RegExp(
    r'^([A-Za-z0-9_]+)(?:\s*[\[\(\{"]?([^\]\)\}"\|-]+)[\]\)\}"]?)?\s*(?:--+>|==+>|-\.+->|--\s*([^->]+?)\s*-->)\s*(?:\|([^|]+)\|)?\s*([A-Za-z0-9_]+)(?:\s*[\[\(\{"]?([^\]\)\}"]+)[\]\)\}"]?)?',
  );

  String cleanLabel(String? s, String fallback) {
    final v = (s ?? '').trim().replaceAll(RegExp(r'^["\x27]|["\x27]$'), '');
    return v.isEmpty ? fallback : v;
  }

  for (final raw in lines.skip(1)) {
    final line = raw.replaceAll(RegExp(r';\s*$'), '');
    if (line.startsWith('subgraph') || line == 'end' || line.startsWith('style') || line.startsWith('classDef')) {
      continue;
    }
    final m = edgeRe.firstMatch(line);
    if (m == null) continue;
    final from = m.group(1)!;
    final fromLabel = cleanLabel(m.group(2), from);
    final edgeLabel = (m.group(3) ?? m.group(4) ?? '').trim();
    final to = m.group(5)!;
    final toLabel = cleanLabel(m.group(6), to);
    nodes.putIfAbsent(from, () => fromLabel);
    if (m.group(2) != null && m.group(2)!.trim().isNotEmpty) nodes[from] = fromLabel;
    nodes.putIfAbsent(to, () => toLabel);
    if (m.group(6) != null && m.group(6)!.trim().isNotEmpty) nodes[to] = toLabel;
    edges.add(MermaidFlowEdge(from: from, to: to, label: edgeLabel));
  }
  if (edges.isEmpty || nodes.isEmpty) return null;
  return MermaidFlowGraph(direction: dir, nodes: nodes, edges: edges);
}

MermaidSequence? parseMermaidSequence(String src) {
  final lines = src
      .split('\n')
      .map((l) => l.trim())
      .where((l) => l.isNotEmpty && !l.startsWith('%%'))
      .toList();
  if (lines.length < 2) return null;
  if (!lines.first.toLowerCase().startsWith('sequencediagram')) return null;

  final participants = <String>[];
  final steps = <MermaidSeqStep>[];
  void ensure(String name) {
    if (!participants.contains(name)) participants.add(name);
  }

  final partRe = RegExp(r'^(?:participant|actor)\s+([A-Za-z0-9_]+)(?:\s+as\s+(.+))?$', caseSensitive: false);
  final msgRe = RegExp(r'^([A-Za-z0-9_]+)\s*(-->>|->>|-->|->)\s*([A-Za-z0-9_]+)\s*:\s*(.*)$');

  for (final line in lines.skip(1)) {
    final pm = partRe.firstMatch(line);
    if (pm != null) {
      ensure(pm.group(1)!);
      continue;
    }
    final mm = msgRe.firstMatch(line);
    if (mm != null) {
      final from = mm.group(1)!;
      final arrow = mm.group(2)!;
      final to = mm.group(3)!;
      final label = mm.group(4)!.trim();
      ensure(from);
      ensure(to);
      steps.add(MermaidSeqStep(from: from, to: to, label: label, dashed: arrow.startsWith('--')));
    }
  }
  if (steps.isEmpty || participants.isEmpty) return null;
  return MermaidSequence(participants: participants, steps: steps);
}

class MermaidDiagramView extends StatelessWidget {
  const MermaidDiagramView({super.key, required this.source});
  final String source;

  @override
  Widget build(BuildContext context) {
    final flow = parseMermaidFlow(source);
    if (flow != null) {
      return _FlowDiagram(graph: flow);
    }
    final seq = parseMermaidSequence(source);
    if (seq != null) {
      return _SequenceDiagram(seq: seq);
    }
    return const SizedBox.shrink();
  }
}

class _FlowDiagram extends StatelessWidget {
  const _FlowDiagram({required this.graph});
  final MermaidFlowGraph graph;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    final isHorizontal = graph.direction == 'LR' || graph.direction == 'RL';
    final children = <Widget>[];
    for (var i = 0; i < graph.edges.length; i++) {
      final e = graph.edges[i];
      if (i > 0) children.add(const SizedBox(height: Space.x2));
      final fromNode = _NodePill(label: graph.nodes[e.from] ?? e.from);
      final toNode = _NodePill(label: graph.nodes[e.to] ?? e.to);
      final arrow = Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          NomiIcon(
            isHorizontal ? NomiIconData.arrowRight : NomiIconData.arrowDown,
            size: IconSizes.xs,
            color: c.accentText,
          ),
          if (e.label.isNotEmpty) ...[
            const SizedBox(width: 4),
            Text(
              e.label,
              style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600),
            ),
          ],
        ],
      );
      children.add(
        isHorizontal
            ? Wrap(
                crossAxisAlignment: WrapCrossAlignment.center,
                spacing: Space.x2,
                runSpacing: Space.x1_5,
                children: [fromNode, arrow, toNode],
              )
            : Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  fromNode,
                  Padding(
                    padding: const EdgeInsets.only(left: Space.x3, top: 2, bottom: 2),
                    child: arrow,
                  ),
                  toNode,
                ],
              ),
      );
    }
    return Container(
      key: const ValueKey('md-mermaid-diagram'),
      padding: const EdgeInsets.all(Space.x3),
      width: double.infinity,
      child: SingleChildScrollView(
        scrollDirection: Axis.horizontal,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: children,
        ),
      ),
    );
  }
}

class _NodePill extends StatelessWidget {
  const _NodePill({required this.label});
  final String label;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: Space.x3, vertical: Space.x1_5),
      decoration: BoxDecoration(
        color: c.surface,
        borderRadius: BorderRadius.circular(Radii.sm),
        border: Border.all(color: c.accent.withValues(alpha: 0.45), width: 1),
      ),
      child: Text(label, style: t.caption.copyWith(color: c.text, fontWeight: FontWeight.w600)),
    );
  }
}

class _SequenceDiagram extends StatelessWidget {
  const _SequenceDiagram({required this.seq});
  final MermaidSequence seq;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    return Container(
      key: const ValueKey('md-mermaid-sequence'),
      padding: const EdgeInsets.all(Space.x3),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Wrap(
            spacing: Space.x2,
            runSpacing: Space.x1_5,
            children: [
              for (final p in seq.participants) _NodePill(label: p),
            ],
          ),
          const SizedBox(height: Space.x2_5),
          for (var i = 0; i < seq.steps.length; i++) ...[
            if (i > 0) const SizedBox(height: Space.x1_5),
            Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                Text(seq.steps[i].from, style: t.caption.copyWith(color: c.text, fontWeight: FontWeight.w600)),
                const SizedBox(width: Space.x1_5),
                NomiIcon(
                  NomiIconData.arrowRight,
                  size: IconSizes.xs,
                  color: seq.steps[i].dashed ? c.textSecondary : c.accentText,
                ),
                const SizedBox(width: Space.x1_5),
                Text(seq.steps[i].to, style: t.caption.copyWith(color: c.text, fontWeight: FontWeight.w600)),
                if (seq.steps[i].label.isNotEmpty) ...[
                  const SizedBox(width: Space.x2),
                  Flexible(
                    child: Text(seq.steps[i].label, style: t.caption.copyWith(color: c.textSecondary)),
                  ),
                ],
              ],
            ),
          ],
        ],
      ),
    );
  }
}
