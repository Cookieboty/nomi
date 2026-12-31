import 'dart:math' as math;

import 'package:material_ui/material_ui.dart';

import 'icons.dart';
import 'theme.dart';
import 'widgets.dart';

const _spritePalette = [
  Color(0xFF14B89B),
  Color(0xFFFF6200),
  Color(0xFF18181B),
  Color(0xFFFF3347),
  Color(0xFF1677FF),
  Color(0xFF7C4DFF),
];

const _brandTiles = [
  (bg: Color(0xFFFFF7EE), border: Color(0xFFF7DFC6), dark: false),
  (bg: Color(0xFFFFF1EA), border: Color(0xFFFFD2BD), dark: false),
  (bg: Color(0xFF2E3440), border: Color(0xFF3B4252), dark: true),
  (bg: Color(0xFFEBFCF5), border: Color(0xFFBCEFE0), dark: false),
  (bg: Color(0xFFEFF5FF), border: Color(0xFFC7DFFF), dark: false),
  (bg: Color(0xFFF6F1FF), border: Color(0xFFDCD0FF), dark: false),
];

int _hashSeed(String seed) {
  var h = 2166136261;
  for (final code in seed.codeUnits) {
    h ^= code;
    h = (h * 16777619) & 0xFFFFFFFF;
  }
  return h;
}

({int colorIdx, int shapeIdx}) _resolveSprite(String seed, String icon) {
  if (icon.startsWith('sprite:')) {
    final parts = icon.split(':');
    if (parts.length == 3) {
      final c = int.tryParse(parts[1]);
      final s = int.tryParse(parts[2]);
      if (c != null && s != null) {
        return (
          colorIdx: ((c % _spritePalette.length) + _spritePalette.length) % _spritePalette.length,
          shapeIdx: ((s % 6) + 6) % 6,
        );
      }
    }
  }
  final h = _hashSeed(seed.isEmpty ? 'bot' : seed);
  return (colorIdx: h % _spritePalette.length, shapeIdx: (h >> 4) % 6);
}

/// Cross-platform Bot avatar aligned with desktop `BotAvatar.tsx`.
class BotAvatarWidget extends StatelessWidget {
  const BotAvatarWidget({
    super.key,
    required this.seed,
    this.icon = '',
    this.size = 40,
    this.badge = 'none',
  });

  final String seed;
  final String icon;
  final double size;
  final String badge; // none | running | pending | disabled

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    Widget core;
    if (icon.startsWith('nomi:')) {
      final idx = (int.tryParse(icon.substring(5)) ?? 0) % _brandTiles.length;
      final tile = _brandTiles[idx < 0 ? 0 : idx];
      core = Container(
        width: size,
        height: size,
        decoration: BoxDecoration(
          color: tile.bg,
          borderRadius: BorderRadius.circular(size * 0.28),
          border: Border.all(color: tile.border, width: 0.9),
        ),
        alignment: Alignment.center,
        child: NomiMark(size: size * 0.56, onDark: tile.dark),
      );
    } else if (icon.startsWith('cartoon:') || icon.startsWith('pet:')) {
      final h = _hashSeed(icon);
      final bg = _spritePalette[h % _spritePalette.length];
      final glyph = icon.startsWith('pet:') ? NomiIconData.terminal2 : NomiIconData.sparkles;
      core = Container(
        width: size,
        height: size,
        decoration: BoxDecoration(
          color: bg.withValues(alpha: 0.14),
          borderRadius: BorderRadius.circular(size * 0.28),
          border: Border.all(color: bg.withValues(alpha: 0.35), width: 0.9),
        ),
        alignment: Alignment.center,
        child: NomiIcon(glyph, size: size * 0.52, color: bg),
      );
    } else {
      final sp = _resolveSprite(seed, icon);
      core = SizedBox(
        width: size,
        height: size,
        child: CustomPaint(
          painter: _SpritePainter(
            color: _spritePalette[sp.colorIdx],
            shapeIdx: sp.shapeIdx,
            dimmed: badge == 'disabled',
          ),
        ),
      );
    }

    if (badge == 'disabled') {
      core = Opacity(opacity: 0.55, child: core);
    }

    if (badge == 'none') return core;

    final dotColor = switch (badge) {
      'running' => c.success,
      'pending' => c.accent,
      _ => c.textTertiary,
    };
    final dotSize = math.max(9.0, size * 0.26);
    return SizedBox(
      width: size,
      height: size,
      child: Stack(
        clipBehavior: Clip.none,
        children: [
          core,
          Positioned(
            right: -1,
            bottom: -1,
            child: Container(
              width: dotSize,
              height: dotSize,
              decoration: BoxDecoration(
                color: dotColor,
                shape: BoxShape.circle,
                border: Border.all(color: c.surface, width: 1.8),
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _SpritePainter extends CustomPainter {
  const _SpritePainter({
    required this.color,
    required this.shapeIdx,
    required this.dimmed,
  });

  final Color color;
  final int shapeIdx;
  final bool dimmed;

  @override
  void paint(Canvas canvas, Size size) {
    final w = size.width;
    final h = size.height;
    final cx = w / 2;
    final cy = h / 2;
    final r = math.min(w, h) * 0.44;
    final paint = Paint()
      ..color = dimmed ? color.withValues(alpha: 0.65) : color
      ..style = PaintingStyle.fill;

    final path = Path();
    switch (shapeIdx % 6) {
      case 1:
        path.addRRect(
          RRect.fromRectAndRadius(
            Rect.fromCenter(center: Offset(cx, cy), width: r * 1.9, height: r * 1.9),
            Radius.circular(r * 0.58),
          ),
        );
      case 2:
        path.addOval(Rect.fromCircle(center: Offset(cx, cy), radius: r));
      case 3:
        const points = 12;
        for (var i = 0; i < points; i++) {
          final a = (i * 2 * math.pi) / points;
          final rr = i.isEven ? r * 1.03 : r * 0.87;
          final x = cx + math.cos(a) * rr;
          final y = cy + math.sin(a) * rr;
          if (i == 0) {
            path.moveTo(x, y);
          } else {
            path.lineTo(x, y);
          }
        }
        path.close();
      case 4:
        path.addOval(Rect.fromCenter(center: Offset(cx, cy + h * 0.02), width: r * 1.88, height: r * 1.98));
      case 5:
        canvas.save();
        canvas.translate(cx, cy);
        canvas.rotate(-0.18);
        path.addRRect(
          RRect.fromRectAndRadius(
            Rect.fromCenter(center: Offset.zero, width: r * 1.92, height: r * 1.8),
            Radius.circular(r * 0.72),
          ),
        );
        canvas.drawPath(path, paint);
        canvas.restore();
        _drawEyes(canvas, w, h);
        return;
      default:
        path.addRRect(
          RRect.fromRectAndRadius(
            Rect.fromCenter(center: Offset(cx, cy), width: r * 1.95, height: r * 1.9),
            Radius.circular(r * 0.86),
          ),
        );
    }
    canvas.drawPath(path, paint);
    _drawEyes(canvas, w, h);
  }

  void _drawEyes(Canvas canvas, double w, double h) {
    final eyePaint = Paint()..color = Colors.white;
    final erX = w * 0.068;
    final erY = h * 0.088;
    canvas.drawOval(Rect.fromCenter(center: Offset(w * 0.39, h * 0.45), width: erX * 2, height: erY * 2), eyePaint);
    canvas.drawOval(Rect.fromCenter(center: Offset(w * 0.61, h * 0.45), width: erX * 2, height: erY * 2), eyePaint);
  }

  @override
  bool shouldRepaint(covariant _SpritePainter old) =>
      old.color != color || old.shapeIdx != shapeIdx || old.dimmed != dimmed;
}
