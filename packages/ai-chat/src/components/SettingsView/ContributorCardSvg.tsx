/**
 * 动态单张贡献者纪念卡（React SVG 组件）。
 * 所有多风格视觉、几何布局、画像标签与基因条码复用 @nomi-ai/contributor-cards/render，
 * 不使用 dangerouslySetInnerHTML，也不常驻 base64 字符串。
 */
import {
  CARD_HEIGHT,
  CARD_PALETTE,
  CARD_REPO,
  CARD_SLOGAN,
  CARD_WIDTH,
  DEFAULT_CARD_THEME,
  WORDMARK_VIEWBOX,
  computeCardLayout,
  resolveWordmarkPaths,
  sizedAvatarUrl,
  type CardTheme,
  type CardThemePalette,
  type PublishedCard,
} from '@nomi-ai/contributor-cards/render';
import React, { memo, useEffect, useId, useMemo, useState } from 'react';

export interface ContributorCardSvgProps {
  card: PublishedCard;
  ariaLabel: string;
  theme?: CardTheme;
  className?: string;
}

const WORDMARK_SCALE = 32 / WORDMARK_VIEWBOX.height;

const CardPatternDefs: React.FC<{ id: string; palette: CardThemePalette }> = ({ id, palette }) => {
  if (palette.pattern === 'prism') {
    return (
      <pattern id={`${id}-pat`} width={44} height={44} patternUnits="userSpaceOnUse">
        <path
          d="M 0 44 L 44 0 M -11 11 L 11 -11 M 33 55 L 55 33"
          stroke={palette.patternStroke}
          strokeOpacity={palette.patternOpacity}
          strokeWidth={1}
        />
      </pattern>
    );
  }
  if (palette.pattern === 'terminal') {
    return (
      <pattern id={`${id}-pat`} width={24} height={24} patternUnits="userSpaceOnUse">
        <path
          d="M 24 0 L 0 0 0 24"
          fill="none"
          stroke={palette.patternStroke}
          strokeOpacity={palette.patternOpacity}
          strokeWidth={0.8}
        />
        <circle
          cx={0}
          cy={0}
          r={1.2}
          fill={palette.patternStroke}
          fillOpacity={palette.patternOpacity * 1.8}
        />
      </pattern>
    );
  }
  if (palette.pattern === 'dots') {
    return (
      <pattern id={`${id}-pat`} width={24} height={24} patternUnits="userSpaceOnUse">
        <circle
          cx={12}
          cy={12}
          r={1.15}
          fill={palette.patternStroke}
          fillOpacity={palette.patternOpacity}
        />
      </pattern>
    );
  }
  return (
    <pattern id={`${id}-pat`} width={32} height={32} patternUnits="userSpaceOnUse">
      <path
        d="M 32 0 L 0 0 0 32"
        fill="none"
        stroke={palette.patternStroke}
        strokeOpacity={palette.patternOpacity}
        strokeWidth={0.8}
      />
    </pattern>
  );
};

const ContributorCardSvgBase: React.FC<ContributorCardSvgProps> = ({
  card,
  ariaLabel,
  theme = DEFAULT_CARD_THEME,
  className,
}) => {
  const reactId = useId();
  const idPrefix = reactId.replace(/[^a-zA-Z0-9_-]/g, '');
  const layout = useMemo(() => computeCardLayout(card, theme), [card, theme]);
  const wordmarkPaths = useMemo(() => resolveWordmarkPaths(layout.dark), [layout.dark]);
  const { palette } = layout;
  const id = `${idPrefix}-${layout.baseId}`;
  const avatarHref = sizedAvatarUrl(card.avatarUrl, 292);
  const [avatarStatus, setAvatarStatus] = useState<{ href: string; ok: boolean } | null>(null);

  const avatarLoaded = Boolean(avatarHref && avatarStatus?.href === avatarHref && avatarStatus.ok);

  useEffect(() => {
    if (!avatarHref || typeof Image === 'undefined') return undefined;
    let cancelled = false;
    const probe = new Image();
    probe.decoding = 'async';
    probe.onload = () => {
      if (!cancelled) setAvatarStatus({ href: avatarHref, ok: true });
    };
    probe.onerror = () => {
      if (!cancelled) setAvatarStatus({ href: avatarHref, ok: false });
    };
    probe.src = avatarHref;
    return () => {
      cancelled = true;
    };
  }, [avatarHref]);

  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width={CARD_WIDTH}
      height={CARD_HEIGHT}
      viewBox={`0 0 ${CARD_WIDTH} ${CARD_HEIGHT}`}
      role="img"
      aria-label={ariaLabel}
      xmlLang="zh-Hans"
      className={className}
      data-testid="contributor-cards-preview"
      data-theme={layout.theme}
    >
      <defs>
        <clipPath id={`${id}-card`}>
          <rect width={CARD_WIDTH} height={CARD_HEIGHT} rx={30} />
        </clipPath>
        <clipPath id={`${id}-avatar`}>
          <circle cx={layout.cx} cy={layout.avatarCy} r={layout.avatarR} />
        </clipPath>
        <linearGradient id={`${id}-bg`} x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stopColor={palette.bgStops[0]} />
          <stop offset="0.52" stopColor={palette.bgStops[1]} />
          <stop offset="1" stopColor={palette.bgStops[2]} />
        </linearGradient>
        <radialGradient id={`${id}-glow`} cx="0.5" cy="0.24" r="0.48">
          <stop
            offset="0"
            stopColor={palette.glowPrimary}
            stopOpacity={palette.glowPrimaryOpacity}
          />
          <stop offset="1" stopColor={palette.glowPrimary} stopOpacity={0} />
        </radialGradient>
        <radialGradient id={`${id}-glow2`} cx="0.82" cy="0.82" r="0.42">
          <stop
            offset="0"
            stopColor={palette.glowSecondary}
            stopOpacity={palette.glowSecondaryOpacity}
          />
          <stop offset="1" stopColor={palette.glowSecondary} stopOpacity={0} />
        </radialGradient>
        <linearGradient id={`${id}-foil`} x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stopColor={palette.foilStops[0]} />
          <stop offset="0.5" stopColor={palette.foilStops[1]} />
          <stop offset="1" stopColor={palette.foilStops[2]} />
        </linearGradient>
        <CardPatternDefs id={id} palette={palette} />
      </defs>
      <g clipPath={`url(#${id}-card)`}>
        <rect width={CARD_WIDTH} height={CARD_HEIGHT} fill={`url(#${id}-bg)`} />
        <rect width={CARD_WIDTH} height={CARD_HEIGHT} fill={`url(#${id}-pat)`} />
        <rect width={CARD_WIDTH} height={CARD_HEIGHT} fill={`url(#${id}-glow)`} />
        <rect width={CARD_WIDTH} height={CARD_HEIGHT} fill={`url(#${id}-glow2)`} />

        {layout.frames.map((item, idx) => (
          <rect
            key={idx}
            x={item.x}
            y={item.y}
            width={item.width}
            height={item.height}
            rx={item.rx}
            fill="none"
            stroke={item.stroke === 'foil' ? `url(#${id}-foil)` : item.stroke}
            strokeWidth={item.strokeWidth}
            strokeOpacity={item.strokeOpacity}
          />
        ))}
        {layout.hudCorners.map((d, idx) => (
          <path
            key={idx}
            d={d}
            fill="none"
            stroke={palette.hudCornerColor}
            strokeOpacity={palette.hudCornerOpacity}
            strokeWidth={2}
            strokeLinecap="square"
          />
        ))}

        <g transform={`translate(46 36) scale(${WORDMARK_SCALE})`}>
          {wordmarkPaths.map((path, idx) => (
            <path
              key={idx}
              d={path.d}
              fill={path.fill}
              stroke={path.stroke}
              strokeWidth={path['stroke-width']}
              strokeLinecap={path['stroke-linecap'] as 'round' | 'butt' | 'square' | undefined}
              strokeLinejoin={path['stroke-linejoin'] as 'round' | 'miter' | 'bevel' | undefined}
            />
          ))}
        </g>

        <rect
          x={layout.rarityPill.x}
          y={layout.rarityPill.y}
          width={layout.rarityPill.width}
          height={layout.rarityPill.height}
          rx={layout.rarityPill.rx}
          fill={layout.rarityPill.fill}
          stroke={layout.rarityPill.stroke}
          strokeWidth={1.25}
        />
        <text
          x={layout.rarityTextX}
          y={59}
          textAnchor="middle"
          fontFamily={CARD_PALETTE.sans}
          fontSize={layout.raritySize}
          fontWeight={600}
          fill={palette.accentPrimary}
        >
          {card.rarityLabel}
        </text>
        <text
          x={702}
          y={88}
          textAnchor="end"
          fontFamily={CARD_PALETTE.mono}
          fontSize={10}
          letterSpacing="0.18em"
          fill={palette.textSubtle}
        >
          {`EDITION ${layout.editionYear}`}
        </text>

        <circle
          cx={layout.cx}
          cy={layout.avatarCy}
          r={layout.avatarR + 22}
          fill="none"
          stroke={palette.accentPrimary}
          strokeOpacity={0.38}
          strokeWidth={1.25}
          strokeDasharray="3 7"
        />
        <circle
          cx={layout.cx}
          cy={layout.avatarCy}
          r={layout.avatarR + 12}
          fill="none"
          stroke={layout.foil ? `url(#${id}-foil)` : palette.panelBorder}
          strokeOpacity={layout.foil ? 0.85 : 0.42}
          strokeWidth={1.5}
        />
        <circle
          cx={layout.cx - layout.avatarR - 22}
          cy={layout.avatarCy}
          r={3}
          fill={palette.accentPrimary}
        />
        <circle
          cx={layout.cx + layout.avatarR + 22}
          cy={layout.avatarCy}
          r={3}
          fill={palette.accentPrimary}
        />
        <circle
          cx={layout.cx}
          cy={layout.avatarCy}
          r={layout.avatarR}
          fill={palette.panelBg}
          fillOpacity={0.85}
        />
        {!avatarLoaded ? (
          <text
            x={layout.cx}
            y={layout.avatarCy + layout.markSize * 0.34}
            textAnchor="middle"
            fontFamily={CARD_PALETTE.sans}
            fontSize={layout.markSize}
            fontWeight={700}
            fill={palette.textPrimary}
          >
            {layout.mark}
          </text>
        ) : null}
        {avatarLoaded && avatarHref ? (
          <image
            href={avatarHref}
            x={layout.cx - layout.avatarR}
            y={layout.avatarCy - layout.avatarR}
            width={layout.avatarR * 2}
            height={layout.avatarR * 2}
            clipPath={`url(#${id}-avatar)`}
            preserveAspectRatio="xMidYMid slice"
          />
        ) : null}
        <circle
          cx={layout.cx}
          cy={layout.avatarCy}
          r={layout.avatarR - 0.75}
          fill="none"
          stroke={palette.roleBorder}
          strokeWidth={1.75}
        />
        <rect
          x={layout.cx - layout.roleWidth / 2}
          y={359}
          width={layout.roleWidth}
          height={32}
          rx={16}
          fill={palette.roleBg}
          stroke={palette.roleBorder}
          strokeWidth={1.25}
        />
        <text
          x={layout.cx}
          y={380}
          textAnchor="middle"
          fontFamily={CARD_PALETTE.mono}
          fontSize={layout.roleSize}
          fontWeight={700}
          letterSpacing="0.12em"
          fill={palette.roleText}
        >
          {layout.roleLabel}
        </text>

        <text
          x={layout.cx}
          y={446}
          textAnchor="middle"
          fontFamily={CARD_PALETTE.sans}
          fontSize={layout.nameSize}
          fontWeight={700}
          fill={palette.textPrimary}
        >
          {layout.name}
        </text>
        <text
          x={layout.cx}
          y={482}
          textAnchor="middle"
          fontFamily={CARD_PALETTE.mono}
          fontSize={layout.handleSize}
          fill={palette.textMuted}
        >
          {layout.handle}
        </text>

        {layout.badges.map((badge) => (
          <g key={badge.text}>
            <rect
              x={badge.x}
              y={506}
              width={badge.width}
              height={24}
              rx={12}
              fill={palette.accentSoft}
              stroke={palette.panelBorder}
              strokeOpacity={palette.panelBorderOpacity}
              strokeWidth={1}
            />
            <text
              x={badge.textX}
              y={522}
              textAnchor="middle"
              fontFamily={CARD_PALETTE.mono}
              fontSize={10.5}
              fontWeight={600}
              letterSpacing="0.08em"
              fill={palette.textMuted}
            >
              {badge.text}
            </text>
          </g>
        ))}

        {layout.stats.map((item) => (
          <g key={item.label}>
            <rect
              x={item.boxX}
              y={layout.statBoxY}
              width={layout.statBoxWidth}
              height={layout.statBoxHeight}
              rx={14}
              fill={palette.panelBg}
              fillOpacity={palette.panelOpacity}
              stroke={palette.panelBorder}
              strokeOpacity={palette.panelBorderOpacity}
              strokeWidth={1}
            />
            <rect
              x={item.centerX - 14}
              y={layout.statBoxY + 11}
              width={28}
              height={3}
              rx={1.5}
              fill={item.active ? palette.accentPrimary : palette.panelBorder}
              fillOpacity={item.active ? 0.95 : 0.35}
            />
            <text
              x={item.centerX}
              y={layout.statBoxY + 41}
              textAnchor="middle"
              fontFamily={CARD_PALETTE.mono}
              fontSize={11}
              fontWeight={600}
              letterSpacing="0.14em"
              fill={item.active ? palette.accentPrimary : palette.textSubtle}
            >
              {item.label}
            </text>
            <text
              x={item.centerX}
              y={layout.statBoxY + 84}
              textAnchor="middle"
              fontFamily={CARD_PALETTE.mono}
              fontSize={layout.numberSize}
              fontWeight={700}
              fill={item.active ? palette.textPrimary : palette.textSubtle}
            >
              {item.value}
            </text>
          </g>
        ))}

        <rect
          x={73}
          y={708}
          width={604}
          height={148}
          rx={16}
          fill={palette.panelBg}
          fillOpacity={palette.panelOpacity}
          stroke={palette.panelBorder}
          strokeOpacity={palette.panelBorderOpacity}
          strokeWidth={1}
        />
        <line
          x1={456}
          y1={726}
          x2={456}
          y2={838}
          stroke={palette.panelBorder}
          strokeOpacity={palette.panelBorderOpacity}
          strokeDasharray="3 4"
        />
        <text
          x={98}
          y={740}
          fontFamily={CARD_PALETTE.mono}
          fontSize={10}
          letterSpacing="0.16em"
          fill={palette.textSubtle}
        >
          REPOSITORY // VERIFIED PASS
        </text>
        <text
          x={98}
          y={768}
          fontFamily={CARD_PALETTE.mono}
          fontSize={17}
          fontWeight={650}
          fill={palette.textPrimary}
        >
          {CARD_REPO}
        </text>
        <text
          x={98}
          y={798}
          fontFamily={CARD_PALETTE.mono}
          fontSize={13}
          letterSpacing="0.1em"
          fill={palette.textMuted}
        >
          {card.sinceLabel.toUpperCase()}
        </text>
        <text
          x={98}
          y={832}
          fontFamily={CARD_PALETTE.mono}
          fontSize={18}
          fontWeight={700}
          letterSpacing="0.08em"
          fill={palette.accentPrimary}
        >
          {card.serial}
        </text>

        {layout.barcodeBars.map((bar, idx) => (
          <rect
            key={idx}
            x={bar.x}
            y={bar.y}
            width={bar.width}
            height={bar.height}
            rx={1}
            fill={palette.textPrimary}
            fillOpacity={bar.opacity}
          />
        ))}
        <text
          x={567}
          y={814}
          textAnchor="middle"
          fontFamily={CARD_PALETTE.mono}
          fontSize={11}
          letterSpacing="0.12em"
          fill={palette.textMuted}
        >
          {`SIG // ${layout.fingerprint}`}
        </text>
        <text
          x={567}
          y={834}
          textAnchor="middle"
          fontFamily={CARD_PALETTE.mono}
          fontSize={9.5}
          letterSpacing="0.14em"
          fill={palette.textSubtle}
        >
          5:7 VECTOR
        </text>

        <line
          x1={176}
          y1={918}
          x2={348}
          y2={918}
          stroke={palette.panelBorder}
          strokeOpacity={0.32}
        />
        <path
          d="M375 906 C377 914 379 916 387 918 C379 920 377 922 375 930 C373 922 371 920 363 918 C371 916 373 914 375 906 Z"
          fill={CARD_PALETTE.orange}
        />
        <line
          x1={402}
          y1={918}
          x2={574}
          y2={918}
          stroke={palette.panelBorder}
          strokeOpacity={0.32}
        />
        <text
          x={layout.cx}
          y={964}
          textAnchor="middle"
          fontFamily={CARD_PALETTE.sans}
          fontSize={16}
          fill={palette.textMuted}
        >
          {CARD_SLOGAN}
        </text>
        <text
          x={48}
          y={1004}
          fontFamily={CARD_PALETTE.mono}
          fontSize={9.5}
          letterSpacing="0.14em"
          fill={palette.textSubtle}
        >
          OPEN SOURCE COMMEMORATIVE
        </text>
        <text
          x={702}
          y={1004}
          textAnchor="end"
          fontFamily={CARD_PALETTE.mono}
          fontSize={9.5}
          letterSpacing="0.14em"
          fill={palette.textSubtle}
        >
          {layout.themeLabel}
        </text>
      </g>
    </svg>
  );
};

export const ContributorCardSvg = memo(ContributorCardSvgBase);
