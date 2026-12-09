#!/usr/bin/env python3
"""
纯标准库生成 Windows NSIS 安装器顶部品牌头图（24-bit 未压缩 BMP，无任何第三方依赖）。
默认尺寸 960x256（对应 480x128 逻辑像素 @200% DPI，高分屏下依然锐利）：
- 暖奶油渐变画布（#FFFDF9 -> #F4EAE0）+ 右上角柔和日落橙光晕 + 底部 2px 暖灰分隔线
- 左侧圆角方块品牌图标（与 scripts/brand/build-app-icon.py 同源三次贝塞尔曲线 + 距离场抗锯齿）
- 右侧装饰性胶囊光条与微光星点（不硬编码文字，保持多语言清晰度）

用法：python3 apps/desktop-go/packaging/windows/build-installer-assets.py <out_banner.bmp>
"""
import math
import os
import struct
import sys


def hex_rgb(s: str) -> tuple[float, float, float]:
    s = s.lstrip('#')
    return (int(s[0:2], 16), int(s[2:4], 16), int(s[4:6], 16))


def lerp(a: float, b: float, t: float) -> float:
    return a + (b - a) * t


def blend(dst: tuple[float, float, float], src: tuple[float, float, float], alpha: float) -> tuple[float, float, float]:
    if alpha <= 0.0:
        return dst
    if alpha >= 1.0:
        return src
    inv = 1.0 - alpha
    return (dst[0] * inv + src[0] * alpha, dst[1] * inv + src[1] * alpha, dst[2] * inv + src[2] * alpha)


def clamp01(v: float) -> float:
    return 0.0 if v < 0.0 else (1.0 if v > 1.0 else v)


def smoothstep(edge0: float, edge1: float, x: float) -> float:
    t = clamp01((x - edge0) / (edge1 - edge0))
    return t * t * (3.0 - 2.0 * t)


def sample_cubic(p0, p1, p2, p3, steps=72):
    pts = []
    for i in range(steps + 1):
        t = i / steps
        u = 1.0 - t
        x = (u ** 3) * p0[0] + 3 * (u ** 2) * t * p1[0] + 3 * u * (t ** 2) * p2[0] + (t ** 3) * p3[0]
        y = (u ** 3) * p0[1] + 3 * (u ** 2) * t * p1[1] + 3 * u * (t ** 2) * p2[1] + (t ** 3) * p3[1]
        pts.append((x, y))
    return pts


def dist_to_polyline(px: float, py: float, poly: list[tuple[float, float]]) -> float:
    best = 1e9
    for i in range(len(poly) - 1):
        ax, ay = poly[i]
        bx, by = poly[i + 1]
        vx, vy = bx - ax, by - ay
        wx, wy = px - ax, py - ay
        len2 = vx * vx + vy * vy
        t = 0.0 if len2 <= 1e-9 else clamp01((wx * vx + wy * vy) / len2)
        dx = px - (ax + t * vx)
        dy = py - (ay + t * vy)
        d2 = dx * dx + dy * dy
        if d2 < best:
            best = d2
    return math.sqrt(best)


def sd_round_rect(px: float, py: float, cx: float, cy: float, hw: float, hh: float, r: float) -> float:
    qx = abs(px - cx) - hw + r
    qy = abs(py - py + 0.0)
    qy = abs(py - cy) - hh + r
    ox = max(qx, 0.0)
    oy = max(qy, 0.0)
    return math.hypot(ox, oy) + min(max(qx, qy), 0.0) - r


def sparkle_alpha(px: float, py: float, cx: float, cy: float, r: float, aa: float) -> float:
    dx = abs(px - cx) / r
    dy = abs(py - cy) / r
    # 凹四角星形状：(|x|^0.55 + |y|^0.55) <= 1
    if dx > 1.05 or dy > 1.05:
        return 0.0
    v = (dx ** 0.55) + (dy ** 0.55)
    # 近似像素距离
    d = (v - 1.0) * r * 0.62
    return clamp01(0.5 - d / aa)


def build_banner(out_path: str, w: int = 960, h: int = 256) -> None:
    bg_top = hex_rgb('#FFFDF9')
    bg_bot = hex_rgb('#F4EAE0')
    glow_orange = hex_rgb('#FB9466')
    glow_cream = hex_rgb('#E7B596')
    border_col = hex_rgb('#E5DDD2')

    tile_top = hex_rgb('#43362B')
    tile_bot = hex_rgb('#1F1813')
    tile_rim = hex_rgb('#5E4C3D')
    cream = hex_rgb('#FFF6EC')
    orange = hex_rgb('#FB9466')
    orange_soft = hex_rgb('#F7A67C')
    pill_bg = hex_rgb('#EADFD3')
    pill_accent = hex_rgb('#E69D79')

    # 图标盒坐标：居中偏左，136x136 像素（对应 @2x 下 68pt）
    icon_size = 136.0
    icon_x0 = 64.0
    icon_y0 = (h - icon_size) / 2.0
    icon_cx = icon_x0 + icon_size / 2.0
    icon_cy = icon_y0 + icon_size / 2.0
    icon_r = icon_size * 0.235

    # 同源 N 曲线（256x256 坐标映射到 136x136 图标内，同 build-app-icon.py 的比例）
    k = icon_size / 896.0
    sc = 2.5 * k
    tx = icon_x0 + 128.0 * k
    ty = icon_y0 + 112.0 * k

    def map_pt(u: float, v: float) -> tuple[float, float]:
        return (tx + u * sc, ty + v * sc)

    sec_poly = sample_cubic(
        map_pt(84, 104), map_pt(96, 96), map_pt(112, 104), map_pt(120, 128), 36
    ) + sample_cubic(
        map_pt(120, 128), map_pt(128, 154), map_pt(138, 188), map_pt(156, 196), 36
    )[1:]

    pri_poly = (
        sample_cubic(map_pt(48, 200), map_pt(48, 120), map_pt(64, 70), map_pt(100, 70), 40)
        + sample_cubic(map_pt(100, 70), map_pt(140, 70), map_pt(142, 196), map_pt(180, 196), 56)[1:]
        + sample_cubic(map_pt(180, 196), map_pt(204, 196), map_pt(214, 176), map_pt(214, 150), 28)[1:]
    )
    star_cx, star_cy = map_pt(200, 60)
    star_r = 30.0 * sc
    w1_r = (40.0 * sc) * 0.5
    w2_r = (30.0 * sc) * 0.5

    row_stride = (w * 3 + 3) & ~3
    buf = bytearray(row_stride * h)

    # BMP 像素行自底向上存储
    for y in range(h):
        ty_norm = y / (h - 1)
        base_r = lerp(bg_top[0], bg_bot[0], ty_norm)
        base_g = lerp(bg_top[1], bg_bot[1], ty_norm)
        base_b = lerp(bg_top[2], bg_bot[2], ty_norm)
        base = (base_r, base_g, base_b)

        is_bottom_border = y >= h - 2
        bmp_row = (h - 1 - y) * row_stride

        for x in range(w):
            col = base
            # 右上角柔和日落橙径向辉光
            gx = (x - w * 0.84) / (w * 0.42)
            gy = (y - h * 0.12) / (h * 0.95)
            gd = gx * gx + gy * gy
            if gd < 1.0:
                col = blend(col, glow_orange, ((1.0 - gd) ** 2) * 0.14)

            # 左下角极淡暖沙色辉光
            lx = (x - w * 0.18) / (w * 0.30)
            ly = (y - h * 0.95) / (h * 0.85)
            ld = lx * lx + ly * ly
            if ld < 1.0:
                col = blend(col, glow_cream, ((1.0 - ld) ** 2) * 0.12)

            # 右侧装饰胶囊线条与星光（留出纯背景呼吸感，不压迫主视图）
            if x > 620:
                d_p1 = sd_round_rect(x, y, 795, 102, 74, 9, 9)
                if d_p1 < 1.5:
                    col = blend(col, pill_bg, clamp01(0.5 - d_p1) * 0.72)
                d_p2 = sd_round_rect(x, y, 835, 138, 48, 7, 7)
                if d_p2 < 1.5:
                    col = blend(col, pill_accent, clamp01(0.5 - d_p2) * 0.48)
                d_p3 = sd_round_rect(x, y, 760, 170, 32, 6, 6)
                if d_p3 < 1.5:
                    col = blend(col, pill_bg, clamp01(0.5 - d_p3) * 0.65)
                sa_bg = sparkle_alpha(x, y, 895, 76, 16, 1.2)
                if sa_bg > 0.0:
                    col = blend(col, glow_orange, sa_bg * 0.55)
                sa_sm = sparkle_alpha(x, y, 704, 114, 9, 1.1)
                if sa_sm > 0.0:
                    col = blend(col, glow_orange, sa_sm * 0.42)

            # 左侧品牌图标盒 + 柔和投影
            if 44 <= x <= 220 and 40 <= y <= 230:
                # 投影
                d_sh = sd_round_rect(x, y - 5.0, icon_cx, icon_cy, icon_size / 2, icon_size / 2, icon_r)
                if 0.0 <= d_sh < 20.0:
                    sh_a = ((1.0 - d_sh / 20.0) ** 2.2) * 0.18
                    col = blend(col, (31.0, 24.0, 19.0), sh_a)

                # 圆角方框主体
                d_tile = sd_round_rect(x, y, icon_cx, icon_cy, icon_size / 2, icon_size / 2, icon_r)
                if d_tile < 1.2:
                    t_alpha = clamp01(0.5 - d_tile / 1.2)
                    t_grad = clamp01((y - icon_y0) / icon_size)
                    t_col = (
                        lerp(tile_top[0], tile_bot[0], t_grad),
                        lerp(tile_top[1], tile_bot[1], t_grad),
                        lerp(tile_top[2], tile_bot[2], t_grad),
                    )
                    # 1.5px 顶光描边质感
                    if -2.0 <= d_tile <= 0.0 and y < icon_cy:
                        t_col = blend(t_col, tile_rim, 0.45 * (1.0 - (y - icon_y0) / (icon_size * 0.5)))

                    if d_tile < 0.0:
                        # 内部曲线距离场
                        d_sec = dist_to_polyline(x, y, sec_poly) - w2_r
                        if d_sec < 1.2:
                            t_col = blend(t_col, orange_soft, clamp01(0.5 - d_sec / 1.2))
                        d_pri = dist_to_polyline(x, y, pri_poly) - w1_r
                        if d_pri < 1.2:
                            t_col = blend(t_col, cream, clamp01(0.5 - d_pri / 1.2))
                        sa = sparkle_alpha(x, y, star_cx, star_cy, star_r, 1.15)
                        if sa > 0.0:
                            t_col = blend(t_col, orange, sa)

                    col = blend(col, t_col, t_alpha)

            if is_bottom_border:
                col = border_col

            off = bmp_row + x * 3
            buf[off] = int(col[2] + 0.5)
            buf[off + 1] = int(col[1] + 0.5)
            buf[off + 2] = int(col[0] + 0.5)

    os.makedirs(os.path.dirname(os.path.abspath(out_path)), exist_ok=True)
    pixel_size = len(buf)
    file_size = 54 + pixel_size
    bmp_header = struct.pack('<2sIHHI', b'BM', file_size, 0, 0, 54)
    dib_header = struct.pack('<IiiHHIIiiII', 40, w, h, 1, 24, 0, pixel_size, 3780, 3780, 0, 0)
    with open(out_path, 'wb') as f:
        f.write(bmp_header)
        f.write(dib_header)
        f.write(buf)
    print(f'wrote {out_path} ({w}x{h}, {file_size} bytes)')


if __name__ == '__main__':
    out = sys.argv[1] if len(sys.argv) > 1 else 'banner.bmp'
    build_banner(out)
