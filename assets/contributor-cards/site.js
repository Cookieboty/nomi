// src/bots.ts
var CODING_AGENT_KEYS = /* @__PURE__ */ new Set([
  "cursor",
  "cursoragent",
  "cursorbot",
  "cursoragentbot",
  "cursorai",
  "claude",
  "claudecode",
  "claudebot",
  "claudeagent",
  "claudecodebot",
  "claudecodeagent",
  "anthropicclaude",
  "anthropicclaudecode",
  "claudeai",
  "copilot",
  "githubcopilot",
  "copilotsweagent",
  "codex",
  "openaicodex",
  "codexagent",
  "devin",
  "devinai",
  "cognitiondevin",
  "sweepai",
  "coderabbitai",
  "sourceryai",
  "geminicodeassist",
  "googlelabsjules",
  "windsurf",
  "aider",
  "junie"
]);
var CODING_AGENT_NAMES = /* @__PURE__ */ new Set([
  "cursor agent",
  "cursor bot",
  "claude",
  "claude code",
  "github copilot",
  "copilot",
  "openai codex",
  "codex",
  "devin",
  "devin ai",
  "coderabbit",
  "gemini code assist",
  "jules"
]);
function loginKey(login) {
  return login.toLowerCase().replace(/\[bot\]$/i, "").replace(/[^a-z0-9]+/g, "");
}
function isBot(login, type) {
  if ((type).toLowerCase() === "bot") return true;
  const value = login.toLowerCase();
  if (value.includes("[bot]")) return true;
  return value.endsWith("bot") || /(^|[^a-z0-9])bot([^a-z0-9]|$)/.test(value);
}
function isCodingAgent(login, name) {
  const key = loginKey(login);
  if (CODING_AGENT_KEYS.has(key) || key.startsWith("cursoragent") || key.startsWith("claudecode")) {
    return true;
  }
  const display = (name ?? "").trim().toLowerCase().replace(/\s+/g, " ");
  return CODING_AGENT_NAMES.has(display);
}
function isExcludedAccount(login, type, name) {
  return isBot(login, type) || isCodingAgent(login, name);
}

// src/types.ts
var CARD_REPO = "nomi-agents/nomi";
var CARD_SLOGAN = "\u8BA9\u6BCF\u4E00\u79CD AI \u80FD\u529B\uFF0C\u90FD\u4E3A\u4F60\u6240\u7528\u3002";
var CARD_WIDTH = 750;
var CARD_HEIGHT = 1050;
var CARD_SHARE_WIDTH = 1500;
var CARD_SHARE_HEIGHT = 2100;
var RARITY_LABEL = {
  core: "\u6838\u5FC3 \xB7 Core",
  starlight: "\u661F\u5149 \xB7 Starlight",
  board: "\u770B\u677F \xB7 Board",
  build: "\u62FC\u88C5 \xB7 Build",
  ink: "\u58A8\u8FF9 \xB7 Ink"
};
var DEFAULT_CARD_THEME = "cyber";
var CARD_THEMES = ["cyber", "holo", "terminal", "atelier"];
var CARD_THEME_META = {
  cyber: {
    label: "\u66DC\u9ED1\u661F\u8F68",
    enLabel: "Obsidian Cyber",
    accent: "#FB9466",
    surface: "#12131A",
    dark: true
  },
  holo: {
    label: "\u68F1\u955C\u5168\u606F",
    enLabel: "Prism Holo",
    accent: "#38BDF8",
    surface: "#15192E",
    dark: true
  },
  terminal: {
    label: "\u6781\u5BA2\u7EC8\u7AEF",
    enLabel: "Terminal Blueprint",
    accent: "#34D399",
    surface: "#0B1615",
    dark: true
  },
  atelier: {
    label: "\u6696\u58A8\u7B94\u91D1",
    enLabel: "Warm Atelier",
    accent: "#F17F4E",
    surface: "#FCEFE1",
    dark: false
  }
};

// src/issue.ts
var MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
function sinceLabel(iso) {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return null;
  const month = MONTHS[date.getUTCMonth()];
  if (!month) return null;
  return `Since ${month} ${date.getUTCFullYear()}`;
}

// src/svg/wordmark.ts
var WORDMARK_VIEWBOX = { height: 256 };
var WORDMARK_PATHS = [
  {
    role: "ribbon",
    d: "M84 104 C96 96 112 104 120 128 C128 154 138 188 156 196",
    fill: "none",
    stroke: "#F7A67C",
    "stroke-width": "30",
    "stroke-linecap": "round"
  },
  {
    role: "ink",
    d: "M48 200 C48 120 64 70 100 70 C140 70 142 196 180 196 C204 196 214 176 214 150",
    fill: "none",
    stroke: "#33291F",
    "stroke-width": "40",
    "stroke-linecap": "round",
    "stroke-linejoin": "round"
  },
  {
    role: "star",
    d: "M200 30 C203 50 210 57 230 60 C210 63 203 70 200 90 C197 70 190 63 170 60 C190 57 197 50 200 30 Z",
    fill: "#FB9466"
  },
  {
    role: "ink",
    d: "M288.084 177.056Q284.256 177.056 282.21 174.94400000000002Q280.164 172.832 280.164 168.872V90.332Q280.164 86.24 282.21 84.062Q284.256 81.884 287.556 81.884Q290.592 81.884 292.11 83.006Q293.628 84.128 295.74 86.768L346.296 152.372H342.86400000000003V89.93599999999999Q342.86400000000003 86.10799999999999 344.91 83.996Q346.956 81.884 350.784 81.884Q354.612 81.884 356.592 83.996Q358.572 86.10799999999999 358.572 89.93599999999999V169.136Q358.572 172.832 356.724 174.94400000000002Q354.876 177.056 351.70799999999997 177.056Q348.672 177.056 346.89 175.868Q345.108 174.68 342.996 172.04L292.572 106.43599999999999H295.872V168.872Q295.872 172.832 293.892 174.94400000000002Q291.912 177.056 288.084 177.056Z",
    fill: "#33291F"
  },
  {
    role: "ink",
    d: "M404.752 177.32Q394.71999999999997 177.32 387.328 173.228Q379.936 169.136 375.844 161.546Q371.752 153.956 371.752 143.66Q371.752 135.872 374.062 129.734Q376.372 123.596 380.728 119.174Q385.084 114.752 391.156 112.442Q397.228 110.13199999999999 404.752 110.13199999999999Q414.784 110.13199999999999 422.176 114.22399999999999Q429.568 118.316 433.65999999999997 125.84Q437.752 133.364 437.752 143.66Q437.752 151.448 435.442 157.652Q433.132 163.856 428.776 168.278Q424.42 172.7 418.348 175.01Q412.276 177.32 404.752 177.32ZM404.752 164.78Q409.63599999999997 164.78 413.332 162.404Q417.028 160.028 419.074 155.34199999999998Q421.12 150.656 421.12 143.66Q421.12 133.1 416.632 127.886Q412.144 122.672 404.752 122.672Q399.868 122.672 396.172 124.982Q392.476 127.292 390.43 131.978Q388.384 136.664 388.384 143.66Q388.384 154.088 392.872 159.434Q397.36 164.78 404.752 164.78Z",
    fill: "#33291F"
  },
  {
    role: "ink",
    d: "M457.79600000000005 177.056Q453.836 177.056 451.72400000000005 174.878Q449.612 172.7 449.612 168.608V118.71199999999999Q449.612 114.62 451.72400000000005 112.50800000000001Q453.836 110.396 457.66400000000004 110.396Q461.492 110.396 463.60400000000004 112.50800000000001Q465.716 114.62 465.716 118.71199999999999V128.348L464.264 124.388Q466.90400000000005 117.788 472.44800000000004 113.96Q477.992 110.13199999999999 485.648 110.13199999999999Q493.43600000000004 110.13199999999999 498.452 113.828Q503.468 117.524 505.44800000000004 125.18H503.6Q506.24 118.184 512.312 114.15799999999999Q518.384 110.13199999999999 526.3040000000001 110.13199999999999Q533.696 110.13199999999999 538.514 113.036Q543.332 115.94 545.7080000000001 121.814Q548.0840000000001 127.68799999999999 548.0840000000001 136.664V168.608Q548.0840000000001 172.7 545.9060000000001 174.878Q543.7280000000001 177.056 539.768 177.056Q535.808 177.056 533.696 174.878Q531.5840000000001 172.7 531.5840000000001 168.608V137.324Q531.5840000000001 129.932 529.142 126.5Q526.7 123.068 520.892 123.068Q514.424 123.068 510.728 127.62199999999999Q507.03200000000004 132.176 507.03200000000004 140.228V168.608Q507.03200000000004 172.7 504.9200000000001 174.878Q502.80800000000005 177.056 498.848 177.056Q494.88800000000003 177.056 492.71000000000004 174.878Q490.53200000000004 172.7 490.53200000000004 168.608V137.324Q490.53200000000004 129.932 488.09000000000003 126.5Q485.648 123.068 479.97200000000004 123.068Q473.504 123.068 469.808 127.62199999999999Q466.112 132.176 466.112 140.228V168.608Q466.112 177.056 457.79600000000005 177.056Z",
    fill: "#33291F"
  },
  {
    role: "ink",
    d: "M571.296 176.924Q567.336 176.924 565.224 174.548Q563.1120000000001 172.172 563.1120000000001 167.948V119.50399999999999Q563.1120000000001 115.148 565.224 112.838Q567.336 110.52799999999999 571.296 110.52799999999999Q575.2560000000001 110.52799999999999 577.4340000000001 112.838Q579.6120000000001 115.148 579.6120000000001 119.50399999999999V167.948Q579.6120000000001 172.172 577.5 174.548Q575.388 176.924 571.296 176.924ZM571.296 98.252Q566.676 98.252 564.1020000000001 95.942Q561.528 93.63199999999999 561.528 89.53999999999999Q561.528 85.316 564.1020000000001 83.072Q566.676 80.82799999999999 571.296 80.82799999999999Q576.048 80.82799999999999 578.556 83.072Q581.0640000000001 85.316 581.0640000000001 89.53999999999999Q581.0640000000001 93.63199999999999 578.556 95.942Q576.048 98.252 571.296 98.252Z",
    fill: "#33291F"
  }
];
function resolveWordmarkPaths(dark) {
  if (!dark) return WORDMARK_PATHS.map((item) => ({ ...item }));
  return WORDMARK_PATHS.map((item) => {
    if (item.role !== "ink") return { ...item };
    return {
      ...item,
      fill: item.fill === "#33291F" ? "#FCEFE1" : item.fill,
      stroke: item.stroke === "#33291F" ? "#FCEFE1" : item.stroke
    };
  });
}

// src/svg/render.ts
var CARD_PALETTE = {
  ink: "#33291F",
  cream: "#FCEFE1",
  warm: "#6E5F4E",
  orange: "#FB9466",
  orangeDeep: "#F17F4E",
  peach: "#F7A67C",
  peachSoft: "#FDBA94",
  sans: "'PingFang SC', 'Microsoft YaHei', 'Noto Sans SC', 'Noto Sans CJK SC', 'Source Han Sans SC', 'Noto Sans', 'WenQuanYi Micro Hei', sans-serif",
  mono: "ui-monospace, 'SFMono-Regular', 'Cascadia Mono', 'Segoe UI Mono', 'DejaVu Sans Mono', 'Noto Sans Mono', monospace"
};
var RARITY_ACCENT = {
  core: CARD_PALETTE.orangeDeep,
  starlight: CARD_PALETTE.orange,
  board: CARD_PALETTE.peach,
  build: CARD_PALETTE.warm,
  ink: CARD_PALETTE.ink
};
var SAFE_DATA_IMAGE_RE = /^data:image\/(png|jpeg|jpg|webp|gif);base64,[A-Za-z0-9+/=]+$/;
var STAT_BOX_XS = [73, 227, 381, 535];
var STAT_BOX_W = 142;
var STAT_BOX_H = 104;
var STAT_BOX_Y = 564;
function escapeXml(value) {
  return value.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;").replaceAll("'", "&apos;");
}
function safeAvatarHref(href) {
  if (!href) return null;
  if (SAFE_DATA_IMAGE_RE.test(href)) return href;
  try {
    const url = new URL(href);
    if (url.protocol === "https:" && url.hostname === "avatars.githubusercontent.com") return href;
  } catch {
    return null;
  }
  return null;
}
function sizedAvatarUrl(href, size = 292) {
  if (!href) return null;
  try {
    const url = new URL(href);
    if (url.protocol !== "https:" || url.hostname !== "avatars.githubusercontent.com") return null;
    const clamped = Math.max(16, Math.min(512, Math.round(size)));
    url.searchParams.set("s", String(clamped));
    return url.toString();
  } catch {
    return null;
  }
}
function cardFileName(card, ext) {
  const serial = card.serial.replace("#", "");
  const safeLogin = card.login.replace(/[^a-zA-Z0-9._-]/g, "_");
  return `${serial}-${safeLogin}.${ext}`;
}
function initials(displayName, login) {
  const source = displayName.trim() || login.trim() || "?";
  const parts = source.split(/[\s._-]+/).map((part) => part.replace(/^[^\p{L}\p{N}]+|[^\p{L}\p{N}]+$/gu, "")).filter(Boolean);
  if (parts.length >= 2) {
    const first2 = [...parts[0] ?? ""][0] ?? "";
    const second = [...parts[1] ?? ""][0] ?? "";
    if (first2 && second && first2.charCodeAt(0) < 128 && second.charCodeAt(0) < 128) {
      return (first2 + second).toUpperCase();
    }
  }
  const chars = [...source.replace(/\s/g, "")];
  const first = chars[0] ?? "?";
  if (first.charCodeAt(0) < 128) return first.toUpperCase();
  return first;
}
function deriveContributorBadges(card) {
  const list = [];
  if (card.role === "Maintainer") list.push("PROJECT ARCHITECT");
  if (card.mergedPrs >= 5 || card.commits >= 50) list.push("CORE BUILDER");
  else if (card.mergedPrs >= 1 || card.commits >= 1) list.push("CODE CONTRIBUTOR");
  if (card.prReviews >= 1) list.push("CODE REVIEWER");
  if ((card.closedIssues ?? 0) >= 3) list.push("ISSUE HUNTER");
  else if ((card.closedIssues ?? 0) >= 1) list.push("SIGNAL FINDER");
  if (list.length === 0) list.push("OPEN SOURCE");
  return list.slice(0, 2);
}
function fnv1a32(input) {
  let hash = 2166136261;
  for (let i = 0; i < input.length; i += 1) {
    hash ^= input.charCodeAt(i);
    hash = Math.imul(hash, 16777619);
  }
  return hash >>> 0;
}
function generateBarcodeBars(card) {
  let seed = fnv1a32(`${card.id}:${card.login}:${card.serial}`) || 2654435769;
  const bars = [];
  let cursorX = 482;
  const maxRight = 652;
  while (cursorX < maxRight - 4) {
    seed ^= seed << 13;
    seed ^= seed >>> 17;
    seed ^= seed << 5;
    const u = seed >>> 0;
    const width = 2 + u % 3;
    if (cursorX + width > maxRight) break;
    const height = 26 + (u >>> 4) % 19;
    const y = 736 + Math.round((46 - height) / 2);
    const opacity = Number((0.48 + (u >>> 10) % 45 / 100).toFixed(2));
    bars.push({ x: cursorX, y, width, height, opacity });
    cursorX += width + 2 + (u >>> 16) % 2;
  }
  return bars;
}
function fingerprintHex(card) {
  return fnv1a32(`${card.serial}:${card.id}:${card.login}`).toString(16).toUpperCase().padStart(8, "0").slice(0, 6);
}
function estimatedWidth(text, size) {
  let width = 0;
  for (const ch of text) {
    if (ch === " ") width += size * 0.34;
    else if (ch.charCodeAt(0) > 255) width += size;
    else width += size * 0.56;
  }
  return width;
}
function fittedSize(text, preferred, maxWidth, minimum) {
  const width = estimatedWidth(text, preferred);
  if (width <= maxWidth) return preferred;
  return Math.max(minimum, Math.floor(preferred * maxWidth / width));
}
function resolveThemePalette(theme, rarity, role) {
  const highTier = rarity === "core" || rarity === "starlight";
  if (theme === "holo") {
    const accent2 = rarity === "core" ? "#38BDF8" : rarity === "starlight" ? "#A78BFA" : "#7DD3FC";
    const secondary = rarity === "core" ? "#F472B6" : "#38BDF8";
    return {
      dark: true,
      pattern: "prism",
      patternStroke: "#93C5FD",
      patternOpacity: 0.08,
      bgStops: ["#0D1024", "#161B38", "#0F152B"],
      glowPrimary: accent2,
      glowPrimaryOpacity: highTier ? 0.28 : 0.18,
      glowSecondary: secondary,
      glowSecondaryOpacity: 0.16,
      foilStops: ["#67E8F9", "#A78BFA", "#F472B6"],
      textPrimary: "#F8FAFC",
      textMuted: "#CBD5E1",
      textSubtle: "#94A3B8",
      panelBg: "#1E2547",
      panelOpacity: 0.72,
      panelBorder: "#818CF8",
      panelBorderOpacity: 0.32,
      accentPrimary: accent2,
      accentSecondary: secondary,
      accentSoft: "rgba(129, 140, 248, 0.16)",
      roleBg: role === "Maintainer" ? "#38BDF8" : "#1E2547",
      roleText: role === "Maintainer" ? "#091022" : "#E2E8F0",
      roleBorder: role === "Maintainer" ? "#7DD3FC" : accent2,
      hudCornerColor: "#7DD3FC",
      hudCornerOpacity: highTier ? 0.8 : 0.5
    };
  }
  if (theme === "terminal") {
    const accent2 = rarity === "core" ? "#34D399" : rarity === "starlight" ? "#2DD4BF" : "#6EE7B7";
    const secondary = "#10B981";
    return {
      dark: true,
      pattern: "terminal",
      patternStroke: "#34D399",
      patternOpacity: 0.08,
      bgStops: ["#06100F", "#0B1B18", "#071211"],
      glowPrimary: accent2,
      glowPrimaryOpacity: highTier ? 0.24 : 0.15,
      glowSecondary: "#059669",
      glowSecondaryOpacity: 0.16,
      foilStops: ["#A7F3D0", "#34D399", "#0EA5E9"],
      textPrimary: "#ECFDF5",
      textMuted: "#A7F3D0",
      textSubtle: "#6EE7B7",
      panelBg: "#0E2420",
      panelOpacity: 0.78,
      panelBorder: "#34D399",
      panelBorderOpacity: 0.28,
      accentPrimary: accent2,
      accentSecondary: secondary,
      accentSoft: "rgba(52, 211, 153, 0.14)",
      roleBg: role === "Maintainer" ? "#34D399" : "#0E2420",
      roleText: role === "Maintainer" ? "#051411" : "#ECFDF5",
      roleBorder: accent2,
      hudCornerColor: "#34D399",
      hudCornerOpacity: highTier ? 0.85 : 0.55
    };
  }
  if (theme === "atelier") {
    const accent2 = rarity === "core" || rarity === "starlight" ? CARD_PALETTE.orangeDeep : rarity === "board" ? CARD_PALETTE.orange : CARD_PALETTE.warm;
    return {
      dark: false,
      pattern: "dots",
      patternStroke: CARD_PALETTE.ink,
      patternOpacity: 0.07,
      bgStops: ["#FDF5EC", CARD_PALETTE.cream, "#F7E7D5"],
      glowPrimary: CARD_PALETTE.peachSoft,
      glowPrimaryOpacity: highTier ? 0.48 : 0.28,
      glowSecondary: CARD_PALETTE.peach,
      glowSecondaryOpacity: 0.22,
      foilStops: [CARD_PALETTE.peachSoft, CARD_PALETTE.orange, CARD_PALETTE.orangeDeep],
      textPrimary: CARD_PALETTE.ink,
      textMuted: CARD_PALETTE.warm,
      textSubtle: "#8C7A66",
      panelBg: "#FFFFFF",
      panelOpacity: 0.62,
      panelBorder: CARD_PALETTE.ink,
      panelBorderOpacity: 0.16,
      accentPrimary: accent2,
      accentSecondary: CARD_PALETTE.orange,
      accentSoft: "rgba(241, 127, 78, 0.12)",
      roleBg: role === "Maintainer" ? CARD_PALETTE.ink : "#FFFFFF",
      roleText: role === "Maintainer" ? CARD_PALETTE.cream : CARD_PALETTE.ink,
      roleBorder: role === "Maintainer" ? CARD_PALETTE.ink : accent2,
      hudCornerColor: highTier ? CARD_PALETTE.orangeDeep : CARD_PALETTE.ink,
      hudCornerOpacity: highTier ? 0.68 : 0.35
    };
  }
  const accent = rarity === "core" ? CARD_PALETTE.orange : rarity === "starlight" ? CARD_PALETTE.peachSoft : rarity === "board" ? "#FDBA74" : "#D6C7B8";
  return {
    dark: true,
    pattern: "grid",
    patternStroke: "#FB9466",
    patternOpacity: 0.065,
    bgStops: ["#0B0C11", "#141723", "#0D0E14"],
    glowPrimary: CARD_PALETTE.orange,
    glowPrimaryOpacity: highTier ? 0.26 : 0.15,
    glowSecondary: CARD_PALETTE.orangeDeep,
    glowSecondaryOpacity: 0.15,
    foilStops: ["#FDE68A", CARD_PALETTE.orange, CARD_PALETTE.orangeDeep],
    textPrimary: "#FCF5EE",
    textMuted: "#D6C7B8",
    textSubtle: "#9A8C7E",
    panelBg: "#191C2A",
    panelOpacity: 0.78,
    panelBorder: "#FB9466",
    panelBorderOpacity: highTier ? 0.34 : 0.22,
    accentPrimary: accent,
    accentSecondary: CARD_PALETTE.orangeDeep,
    accentSoft: "rgba(251, 148, 102, 0.15)",
    roleBg: role === "Maintainer" ? CARD_PALETTE.orange : "#191C2A",
    roleText: role === "Maintainer" ? "#1C140E" : "#FCF5EE",
    roleBorder: role === "Maintainer" ? CARD_PALETTE.peachSoft : accent,
    hudCornerColor: CARD_PALETTE.orange,
    hudCornerOpacity: highTier ? 0.82 : 0.48
  };
}
function frameRects(rarity, palette) {
  if (rarity === "core") {
    return [
      { x: 12, y: 12, width: 726, height: 1026, rx: 24, stroke: "foil", strokeWidth: 3.5 },
      {
        x: 22,
        y: 22,
        width: 706,
        height: 1006,
        rx: 18,
        stroke: palette.accentSecondary,
        strokeWidth: 1,
        strokeOpacity: "0.55"
      }
    ];
  }
  if (rarity === "starlight") {
    return [{ x: 16, y: 16, width: 718, height: 1018, rx: 22, stroke: "foil", strokeWidth: 2.2 }];
  }
  if (rarity === "board") {
    return [
      {
        x: 16,
        y: 16,
        width: 718,
        height: 1018,
        rx: 22,
        stroke: palette.accentPrimary,
        strokeWidth: 1.75,
        strokeOpacity: "0.72"
      }
    ];
  }
  if (rarity === "build") {
    return [
      {
        x: 16,
        y: 16,
        width: 718,
        height: 1018,
        rx: 22,
        stroke: palette.panelBorder,
        strokeWidth: 1.5,
        strokeOpacity: "0.55"
      }
    ];
  }
  return [
    {
      x: 18,
      y: 18,
      width: 714,
      height: 1014,
      rx: 22,
      stroke: palette.panelBorder,
      strokeWidth: 1,
      strokeOpacity: "0.35"
    }
  ];
}
function buildHudCorners() {
  return [
    "M 34 54 L 34 34 L 54 34",
    "M 696 34 L 716 34 L 716 54",
    "M 34 996 L 34 1016 L 54 1016",
    "M 696 1016 L 716 1016 L 716 996"
  ];
}
function computeCardLayout(card, theme = DEFAULT_CARD_THEME) {
  const safeTheme = CARD_THEME_META[theme] ? theme : DEFAULT_CARD_THEME;
  const themeMeta = CARD_THEME_META[safeTheme];
  const palette = resolveThemePalette(safeTheme, card.rarity, card.role);
  const baseId = `c${card.serial.replace(/[^a-zA-Z0-9]/g, "")}${card.login.replace(/[^a-zA-Z0-9]/g, "")}`;
  const editionYear = card.serial.match(/^NOMI-(\d{4})-/)?.[1] ?? "2026";
  const name = card.displayName.trim() || card.login;
  const nameSize = fittedSize(name, 46, 610, 26);
  const handle = `@${card.login}`;
  const handleSize = fittedSize(handle, 19, 610, 14);
  const badgeTexts = deriveContributorBadges(card);
  const badgeWidths = badgeTexts.map(
    (text) => Math.max(120, Math.round(estimatedWidth(text, 11) + 28))
  );
  const badgeGap = 10;
  const totalBadgesW = badgeWidths.reduce((sum, w) => sum + w, 0) + Math.max(0, badgeWidths.length - 1) * badgeGap;
  let badgeCursorX = (CARD_WIDTH - totalBadgesW) / 2;
  const badges = badgeTexts.map((text, idx) => {
    const width = badgeWidths[idx] ?? 130;
    const pill = {
      x: badgeCursorX,
      width,
      textX: badgeCursorX + width / 2,
      text
    };
    badgeCursorX += width + badgeGap;
    return pill;
  });
  const raritySize = 15;
  const rarityWidth = Math.round(estimatedWidth(card.rarityLabel, raritySize) + 32);
  const roleLabel = card.role.toUpperCase();
  const roleSize = 14;
  const roleWidth = Math.max(154, Math.round(estimatedWidth(roleLabel, roleSize) + 42));
  const closedIssues = card.closedIssues ?? 0;
  const rawStats = [
    { label: "PR", value: card.mergedPrs },
    { label: "COMMITS", value: card.commits },
    { label: "REVIEWS", value: card.prReviews },
    { label: "ISSUES", value: closedIssues }
  ];
  const stats = rawStats.map((item, idx) => {
    const boxX = STAT_BOX_XS[idx] ?? 73;
    return {
      boxX,
      centerX: boxX + STAT_BOX_W / 2,
      label: item.label,
      value: item.value,
      active: item.value > 0
    };
  });
  const numberSize = stats.some((item) => item.value > 9999) ? 26 : 34;
  const mark = initials(name, card.login);
  const markSize = [...mark].length > 1 ? 68 : 92;
  const foil = card.rarity === "core" || card.rarity === "starlight";
  return {
    baseId,
    theme: safeTheme,
    themeLabel: themeMeta.enLabel.toUpperCase(),
    dark: themeMeta.dark,
    palette,
    editionYear,
    name,
    nameSize,
    handle,
    handleSize,
    badges,
    raritySize,
    rarityWidth,
    rarityTextX: CARD_WIDTH - 46 - rarityWidth / 2,
    rarityPill: {
      x: CARD_WIDTH - 46 - rarityWidth,
      y: 38,
      width: rarityWidth,
      height: 32,
      rx: 16,
      stroke: foil ? palette.accentPrimary : palette.panelBorder,
      fill: palette.accentSoft
    },
    roleLabel,
    roleSize,
    roleWidth,
    numberSize,
    stats,
    statBoxWidth: STAT_BOX_W,
    statBoxHeight: STAT_BOX_H,
    statBoxY: STAT_BOX_Y,
    barcodeBars: generateBarcodeBars(card),
    fingerprint: fingerprintHex(card),
    mark,
    markSize,
    foil,
    cx: CARD_WIDTH / 2,
    avatarR: 122,
    avatarCy: 252,
    frames: frameRects(card.rarity, palette),
    hudCorners: buildHudCorners()
  };
}
function patternDefsMarkup(id, palette) {
  if (palette.pattern === "prism") {
    return `<pattern id="${id}-pat" width="44" height="44" patternUnits="userSpaceOnUse">
      <path d="M 0 44 L 44 0 M -11 11 L 11 -11 M 33 55 L 55 33" stroke="${palette.patternStroke}" stroke-opacity="${palette.patternOpacity}" stroke-width="1"/>
    </pattern>`;
  }
  if (palette.pattern === "terminal") {
    return `<pattern id="${id}-pat" width="24" height="24" patternUnits="userSpaceOnUse">
      <path d="M 24 0 L 0 0 0 24" fill="none" stroke="${palette.patternStroke}" stroke-opacity="${palette.patternOpacity}" stroke-width="0.8"/>
      <circle cx="0" cy="0" r="1.2" fill="${palette.patternStroke}" fill-opacity="${palette.patternOpacity * 1.8}"/>
    </pattern>`;
  }
  if (palette.pattern === "dots") {
    return `<pattern id="${id}-pat" width="24" height="24" patternUnits="userSpaceOnUse">
      <circle cx="12" cy="12" r="1.15" fill="${palette.patternStroke}" fill-opacity="${palette.patternOpacity}"/>
    </pattern>`;
  }
  return `<pattern id="${id}-pat" width="32" height="32" patternUnits="userSpaceOnUse">
    <path d="M 32 0 L 0 0 0 32" fill="none" stroke="${palette.patternStroke}" stroke-opacity="${palette.patternOpacity}" stroke-width="0.8"/>
  </pattern>`;
}
function wordmark(x, y, height, dark) {
  const scale = height / WORDMARK_VIEWBOX.height;
  const paths = resolveWordmarkPaths(dark).map((path) => pathMarkup(path)).join("");
  return `<g transform="translate(${x} ${y}) scale(${scale})">${paths}</g>`;
}
function pathMarkup(path) {
  const attrs = [
    `d="${path.d}"`,
    path.fill ? `fill="${path.fill}"` : "",
    path.stroke ? `stroke="${path.stroke}"` : "",
    path["stroke-width"] ? `stroke-width="${path["stroke-width"]}"` : "",
    path["stroke-linecap"] ? `stroke-linecap="${path["stroke-linecap"]}"` : "",
    path["stroke-linejoin"] ? `stroke-linejoin="${path["stroke-linejoin"]}"` : ""
  ].filter(Boolean).join(" ");
  return `<path ${attrs}/>`;
}
function framesMarkup(frames, id) {
  return frames.map((item) => {
    const stroke = item.stroke === "foil" ? `url(#${id}-foil)` : item.stroke;
    const opacity = item.strokeOpacity ? ` stroke-opacity="${item.strokeOpacity}"` : "";
    return `<rect x="${item.x}" y="${item.y}" width="${item.width}" height="${item.height}" rx="${item.rx}" fill="none" stroke="${stroke}" stroke-width="${item.strokeWidth}"${opacity}/>`;
  }).join("");
}
function renderCardSvg(card, options = {}) {
  const layout = computeCardLayout(card, options.theme ?? DEFAULT_CARD_THEME);
  const { palette } = layout;
  const safePrefix = options.idPrefix ? options.idPrefix.replace(/[^a-zA-Z0-9_-]/g, "") : "";
  const id = safePrefix ? `${safePrefix}-${layout.baseId}` : layout.baseId;
  const sans = options.fontFamily ? escapeXml(options.fontFamily) : CARD_PALETTE.sans;
  const avatar = safeAvatarHref(options.avatarHref ?? null);
  const title = options.standalone ? `<title>${escapeXml(`${layout.name} (@${card.login}) ${card.rarityLabel}`)}</title>` : "";
  const avatarBody = avatar ? `<image href="${escapeXml(avatar)}" x="${layout.cx - layout.avatarR}" y="${layout.avatarCy - layout.avatarR}" width="${layout.avatarR * 2}" height="${layout.avatarR * 2}" clip-path="url(#${id}-avatar)" preserveAspectRatio="xMidYMid slice"/>` : `<text x="${layout.cx}" y="${layout.avatarCy + layout.markSize * 0.34}" text-anchor="middle" font-family="${sans}" font-size="${layout.markSize}" font-weight="700" fill="${palette.textPrimary}">${escapeXml(layout.mark)}</text>`;
  const svgAttrs = [
    'xmlns="http://www.w3.org/2000/svg"',
    `width="${CARD_WIDTH}"`,
    `height="${CARD_HEIGHT}"`,
    `viewBox="0 0 ${CARD_WIDTH} ${CARD_HEIGHT}"`,
    'role="img"',
    options.standalone ? "" : 'aria-hidden="true" focusable="false"',
    'xml:lang="zh-Hans"'
  ].filter(Boolean).join(" ");
  const badgesMarkup = layout.badges.map(
    (b) => `<rect x="${b.x}" y="506" width="${b.width}" height="24" rx="12" fill="${palette.accentSoft}" stroke="${palette.panelBorder}" stroke-opacity="${palette.panelBorderOpacity}" stroke-width="1"/><text x="${b.textX}" y="522" text-anchor="middle" font-family="${CARD_PALETTE.mono}" font-size="10.5" font-weight="600" letter-spacing="0.08em" fill="${palette.textMuted}">${escapeXml(b.text)}</text>`
  ).join("");
  const statsMarkup = layout.stats.map((item) => {
    const barColor = item.active ? palette.accentPrimary : palette.panelBorder;
    const barOpacity = item.active ? "0.95" : "0.35";
    const valColor = item.active ? palette.textPrimary : palette.textSubtle;
    const labelColor = item.active ? palette.accentPrimary : palette.textSubtle;
    return `<rect x="${item.boxX}" y="${layout.statBoxY}" width="${layout.statBoxWidth}" height="${layout.statBoxHeight}" rx="14" fill="${palette.panelBg}" fill-opacity="${palette.panelOpacity}" stroke="${palette.panelBorder}" stroke-opacity="${palette.panelBorderOpacity}" stroke-width="1"/>
  <rect x="${item.centerX - 14}" y="${layout.statBoxY + 11}" width="28" height="3" rx="1.5" fill="${barColor}" fill-opacity="${barOpacity}"/>
  <text x="${item.centerX}" y="${layout.statBoxY + 41}" text-anchor="middle" font-family="${CARD_PALETTE.mono}" font-size="11" font-weight="600" letter-spacing="0.14em" fill="${labelColor}">${escapeXml(item.label)}</text>
  <text x="${item.centerX}" y="${layout.statBoxY + 84}" text-anchor="middle" font-family="${CARD_PALETTE.mono}" font-size="${layout.numberSize}" font-weight="700" fill="${valColor}">${item.value}</text>`;
  }).join("");
  const barcodeMarkup = layout.barcodeBars.map(
    (bar) => `<rect x="${bar.x}" y="${bar.y}" width="${bar.width}" height="${bar.height}" rx="1" fill="${palette.textPrimary}" fill-opacity="${bar.opacity}"/>`
  ).join("");
  const hudMarkup = layout.hudCorners.map(
    (d) => `<path d="${d}" fill="none" stroke="${palette.hudCornerColor}" stroke-opacity="${palette.hudCornerOpacity}" stroke-width="2" stroke-linecap="square"/>`
  ).join("");
  return `<?xml version="1.0" encoding="UTF-8"?>
<svg ${svgAttrs}>
${title}
<defs>
  <clipPath id="${id}-card"><rect width="${CARD_WIDTH}" height="${CARD_HEIGHT}" rx="30"/></clipPath>
  <clipPath id="${id}-avatar"><circle cx="${layout.cx}" cy="${layout.avatarCy}" r="${layout.avatarR}"/></clipPath>
  <linearGradient id="${id}-bg" x1="0" y1="0" x2="1" y2="1">
    <stop offset="0" stop-color="${palette.bgStops[0]}"/>
    <stop offset="0.52" stop-color="${palette.bgStops[1]}"/>
    <stop offset="1" stop-color="${palette.bgStops[2]}"/>
  </linearGradient>
  <radialGradient id="${id}-glow" cx="0.5" cy="0.24" r="0.48">
    <stop offset="0" stop-color="${palette.glowPrimary}" stop-opacity="${palette.glowPrimaryOpacity}"/>
    <stop offset="1" stop-color="${palette.glowPrimary}" stop-opacity="0"/>
  </radialGradient>
  <radialGradient id="${id}-glow2" cx="0.82" cy="0.82" r="0.42">
    <stop offset="0" stop-color="${palette.glowSecondary}" stop-opacity="${palette.glowSecondaryOpacity}"/>
    <stop offset="1" stop-color="${palette.glowSecondary}" stop-opacity="0"/>
  </radialGradient>
  <linearGradient id="${id}-foil" x1="0" y1="0" x2="1" y2="1">
    <stop offset="0" stop-color="${palette.foilStops[0]}"/>
    <stop offset="0.5" stop-color="${palette.foilStops[1]}"/>
    <stop offset="1" stop-color="${palette.foilStops[2]}"/>
  </linearGradient>
  ${patternDefsMarkup(id, palette)}
</defs>
<g clip-path="url(#${id}-card)">
  <rect width="${CARD_WIDTH}" height="${CARD_HEIGHT}" fill="url(#${id}-bg)"/>
  <rect width="${CARD_WIDTH}" height="${CARD_HEIGHT}" fill="url(#${id}-pat)"/>
  <rect width="${CARD_WIDTH}" height="${CARD_HEIGHT}" fill="url(#${id}-glow)"/>
  <rect width="${CARD_WIDTH}" height="${CARD_HEIGHT}" fill="url(#${id}-glow2)"/>
  ${framesMarkup(layout.frames, id)}
  ${hudMarkup}
  ${wordmark(46, 36, 32, layout.dark)}
  <rect x="${layout.rarityPill.x}" y="${layout.rarityPill.y}" width="${layout.rarityPill.width}" height="${layout.rarityPill.height}" rx="${layout.rarityPill.rx}" fill="${layout.rarityPill.fill}" stroke="${layout.rarityPill.stroke}" stroke-width="1.25"/>
  <text x="${layout.rarityTextX}" y="59" text-anchor="middle" font-family="${sans}" font-size="${layout.raritySize}" font-weight="600" fill="${palette.accentPrimary}">${escapeXml(card.rarityLabel)}</text>
  <text x="702" y="88" text-anchor="end" font-family="${CARD_PALETTE.mono}" font-size="10" letter-spacing="0.18em" fill="${palette.textSubtle}">EDITION ${escapeXml(layout.editionYear)}</text>
  <circle cx="${layout.cx}" cy="${layout.avatarCy}" r="${layout.avatarR + 22}" fill="none" stroke="${palette.accentPrimary}" stroke-opacity="0.38" stroke-width="1.25" stroke-dasharray="3 7"/>
  <circle cx="${layout.cx}" cy="${layout.avatarCy}" r="${layout.avatarR + 12}" fill="none" stroke="${layout.foil ? `url(#${id}-foil)` : palette.panelBorder}" stroke-opacity="${layout.foil ? "0.85" : "0.42"}" stroke-width="1.5"/>
  <circle cx="${layout.cx - layout.avatarR - 22}" cy="${layout.avatarCy}" r="3" fill="${palette.accentPrimary}"/>
  <circle cx="${layout.cx + layout.avatarR + 22}" cy="${layout.avatarCy}" r="3" fill="${palette.accentPrimary}"/>
  <circle cx="${layout.cx}" cy="${layout.avatarCy}" r="${layout.avatarR}" fill="${palette.panelBg}" fill-opacity="0.85"/>
  ${avatarBody}
  <circle cx="${layout.cx}" cy="${layout.avatarCy}" r="${layout.avatarR - 0.75}" fill="none" stroke="${palette.roleBorder}" stroke-width="1.75"/>
  <rect x="${layout.cx - layout.roleWidth / 2}" y="359" width="${layout.roleWidth}" height="32" rx="16" fill="${palette.roleBg}" stroke="${palette.roleBorder}" stroke-width="1.25"/>
  <text x="${layout.cx}" y="380" text-anchor="middle" font-family="${CARD_PALETTE.mono}" font-size="${layout.roleSize}" font-weight="700" letter-spacing="0.12em" fill="${palette.roleText}">${escapeXml(layout.roleLabel)}</text>
  <text x="${layout.cx}" y="446" text-anchor="middle" font-family="${sans}" font-size="${layout.nameSize}" font-weight="700" fill="${palette.textPrimary}">${escapeXml(layout.name)}</text>
  <text x="${layout.cx}" y="482" text-anchor="middle" font-family="${CARD_PALETTE.mono}" font-size="${layout.handleSize}" fill="${palette.textMuted}">${escapeXml(layout.handle)}</text>
  ${badgesMarkup}
  ${statsMarkup}
  <rect x="73" y="708" width="604" height="148" rx="16" fill="${palette.panelBg}" fill-opacity="${palette.panelOpacity}" stroke="${palette.panelBorder}" stroke-opacity="${palette.panelBorderOpacity}" stroke-width="1"/>
  <line x1="456" y1="726" x2="456" y2="838" stroke="${palette.panelBorder}" stroke-opacity="${palette.panelBorderOpacity}" stroke-dasharray="3 4"/>
  <text x="98" y="740" font-family="${CARD_PALETTE.mono}" font-size="10" letter-spacing="0.16em" fill="${palette.textSubtle}">REPOSITORY // VERIFIED PASS</text>
  <text x="98" y="768" font-family="${CARD_PALETTE.mono}" font-size="17" font-weight="650" fill="${palette.textPrimary}">${escapeXml(CARD_REPO)}</text>
  <text x="98" y="798" font-family="${CARD_PALETTE.mono}" font-size="13" letter-spacing="0.1em" fill="${palette.textMuted}">${escapeXml(card.sinceLabel.toUpperCase())}</text>
  <text x="98" y="832" font-family="${CARD_PALETTE.mono}" font-size="18" font-weight="700" letter-spacing="0.08em" fill="${palette.accentPrimary}">${escapeXml(card.serial)}</text>
  ${barcodeMarkup}
  <text x="567" y="814" text-anchor="middle" font-family="${CARD_PALETTE.mono}" font-size="11" letter-spacing="0.12em" fill="${palette.textMuted}">SIG // ${layout.fingerprint}</text>
  <text x="567" y="834" text-anchor="middle" font-family="${CARD_PALETTE.mono}" font-size="9.5" letter-spacing="0.14em" fill="${palette.textSubtle}">5:7 VECTOR</text>
  <line x1="176" y1="918" x2="348" y2="918" stroke="${palette.panelBorder}" stroke-opacity="0.32"/>
  <path d="M375 906 C377 914 379 916 387 918 C379 920 377 922 375 930 C373 922 371 920 363 918 C371 916 373 914 375 906 Z" fill="${CARD_PALETTE.orange}"/>
  <line x1="402" y1="918" x2="574" y2="918" stroke="${palette.panelBorder}" stroke-opacity="0.32"/>
  <text x="${layout.cx}" y="964" text-anchor="middle" font-family="${sans}" font-size="16" fill="${palette.textMuted}">${escapeXml(CARD_SLOGAN)}</text>
  <text x="48" y="1004" font-family="${CARD_PALETTE.mono}" font-size="9.5" letter-spacing="0.14em" fill="${palette.textSubtle}">OPEN SOURCE COMMEMORATIVE</text>
  <text x="702" y="1004" text-anchor="end" font-family="${CARD_PALETTE.mono}" font-size="9.5" letter-spacing="0.14em" fill="${palette.textSubtle}">${escapeXml(layout.themeLabel)}</text>
</g>
</svg>
`;
}

// src/svg/rasterize.ts
var MAX_AVATAR_CACHE = 12;
var avatarDataCache = /* @__PURE__ */ new Map();
function setCachedAvatar(key, value) {
  if (avatarDataCache.has(key)) {
    avatarDataCache.delete(key);
  } else if (avatarDataCache.size >= MAX_AVATAR_CACHE) {
    const oldest = avatarDataCache.keys().next().value;
    if (oldest !== void 0) avatarDataCache.delete(oldest);
  }
  avatarDataCache.set(key, value);
}
async function loadAvatarDataUrl(avatarUrl, size = 292) {
  if (!avatarUrl) return null;
  if (avatarUrl.startsWith("data:")) {
    return safeAvatarHref(avatarUrl);
  }
  const targetUrl = sizedAvatarUrl(avatarUrl, size);
  if (!targetUrl) return null;
  const cached = avatarDataCache.get(targetUrl);
  if (cached) {
    setCachedAvatar(targetUrl, cached);
    return cached;
  }
  if (typeof Image === "undefined" || typeof document === "undefined") return null;
  const clamped = Math.max(16, Math.min(512, Math.round(size)));
  const image = new Image();
  image.crossOrigin = "anonymous";
  image.decoding = "async";
  try {
    await new Promise((resolve, reject) => {
      image.onload = () => resolve();
      image.onerror = () => reject(new Error("Avatar load failed"));
      image.src = targetUrl;
    });
  } catch {
    return null;
  }
  const canvas = document.createElement("canvas");
  canvas.width = clamped;
  canvas.height = clamped;
  try {
    const context = canvas.getContext("2d");
    if (!context) return null;
    const nw = image.naturalWidth || clamped;
    const nh = image.naturalHeight || clamped;
    const side = Math.min(nw, nh);
    const sx = Math.max(0, (nw - side) / 2);
    const sy = Math.max(0, (nh - side) / 2);
    context.drawImage(image, sx, sy, side, side, 0, 0, clamped, clamped);
    const dataUrl = canvas.toDataURL("image/png");
    const safe = safeAvatarHref(dataUrl);
    if (safe) setCachedAvatar(targetUrl, safe);
    return safe;
  } catch {
    return null;
  } finally {
    canvas.width = 0;
    canvas.height = 0;
  }
}
async function rasterizeSvgToPng(svg, width = CARD_SHARE_WIDTH, height = CARD_SHARE_HEIGHT) {
  const blob = new Blob([svg], { type: "image/svg+xml;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const canvas = document.createElement("canvas");
  try {
    const image = new Image();
    image.decoding = "sync";
    await new Promise((resolve, reject) => {
      image.onload = () => resolve();
      image.onerror = () => reject(new Error("Could not draw the card."));
      image.src = url;
    });
    canvas.width = width;
    canvas.height = height;
    const context = canvas.getContext("2d");
    if (!context) throw new Error("Could not draw the card.");
    context.drawImage(image, 0, 0, width, height);
    const png = await new Promise((resolve) => {
      canvas.toBlob((result) => resolve(result), "image/png");
    });
    if (!png) throw new Error("Could not draw the card.");
    return png;
  } finally {
    canvas.width = 0;
    canvas.height = 0;
    URL.revokeObjectURL(url);
  }
}
async function copyPngToClipboard(renderPng) {
  const clipboard = typeof navigator !== "undefined" ? navigator.clipboard : void 0;
  if (!clipboard || typeof clipboard.write !== "function" || typeof ClipboardItem !== "function") {
    throw new Error("Clipboard image write is unavailable.");
  }
  const pngPromise = Promise.resolve().then(renderPng);
  pngPromise.catch(() => void 0);
  let item;
  try {
    item = new ClipboardItem({ "image/png": pngPromise });
  } catch (err) {
    if (err instanceof TypeError) {
      const blob = await pngPromise;
      await clipboard.write([new ClipboardItem({ "image/png": blob })]);
      return;
    }
    throw err;
  }
  await clipboard.write([item]);
}
function triggerBlobDownload(blob, name) {
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = name;
  link.style.display = "none";
  document.body.append(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1e3);
}

// src/render.ts
var VALID_RARITIES = /* @__PURE__ */ new Set(["core", "starlight", "board", "build", "ink"]);
function toCount(value) {
  return typeof value === "number" && Number.isFinite(value) && value > 0 ? Math.floor(value) : 0;
}
function sanitizeCard(value) {
  if (!value || typeof value !== "object") return null;
  const raw = value;
  if (typeof raw.id !== "number" || !Number.isFinite(raw.id) || typeof raw.login !== "string" || !raw.login.trim() || typeof raw.serial !== "string" || !raw.serial.trim()) {
    return null;
  }
  const displayName = typeof raw.displayName === "string" && raw.displayName.trim() ? raw.displayName : raw.login;
  if (isExcludedAccount(raw.login, "User", displayName)) return null;
  const rarity = typeof raw.rarity === "string" && VALID_RARITIES.has(raw.rarity) ? raw.rarity : "ink";
  const role = raw.role === "Maintainer" ? "Maintainer" : "Contributor";
  const firstContribution = typeof raw.firstContribution === "string" ? raw.firstContribution : "";
  const since = typeof raw.sinceLabel === "string" && raw.sinceLabel ? raw.sinceLabel : sinceLabel(firstContribution) ?? "";
  return {
    id: raw.id,
    login: raw.login,
    displayName,
    avatarUrl: typeof raw.avatarUrl === "string" ? safeAvatarHref(raw.avatarUrl) : null,
    role,
    rarity,
    rarityLabel: typeof raw.rarityLabel === "string" && raw.rarityLabel ? raw.rarityLabel : RARITY_LABEL[rarity],
    mergedPrs: toCount(raw.mergedPrs),
    commits: toCount(raw.commits),
    prReviews: toCount(raw.prReviews),
    closedIssues: toCount(raw.closedIssues),
    firstContribution,
    sinceLabel: since,
    serial: raw.serial
  };
}
var ACCEPTED_CARD_REPOS = /* @__PURE__ */ new Set([CARD_REPO, "Cookieboty/nomi", "Cookieboty/nomi-ai"]);
function sanitizeEdition(value) {
  if (!value || typeof value !== "object") return null;
  const raw = value;
  if (typeof raw.repo !== "string" || !ACCEPTED_CARD_REPOS.has(raw.repo) || !Array.isArray(raw.cards)) {
    return null;
  }
  if (typeof raw.editionYear !== "number" || !Number.isFinite(raw.editionYear)) return null;
  if (typeof raw.generatedAt !== "string") return null;
  const cards = raw.cards.flatMap((item) => {
    const clean = sanitizeCard(item);
    return clean ? [clean] : [];
  });
  return {
    repo: CARD_REPO,
    editionYear: raw.editionYear,
    generatedAt: raw.generatedAt,
    permissions: raw.permissions === "resolved" ? "resolved" : "unavailable",
    cards
  };
}

// src/site.ts
var THEME_KEY = "nomi:site:contribTheme";
var RARITY_ORDER = ["core", "starlight", "board", "build", "ink"];
var root = document.querySelector("[data-contributor-cards]");
if (root) void boot(root);
function readInitialTheme(params) {
  const fromQuery = params.get("theme");
  if (fromQuery && CARD_THEMES.includes(fromQuery)) {
    return fromQuery;
  }
  try {
    const saved = window.localStorage.getItem(THEME_KEY);
    if (saved && CARD_THEMES.includes(saved)) return saved;
  } catch {
  }
  return DEFAULT_CARD_THEME;
}
function saveTheme(theme) {
  try {
    window.localStorage.setItem(THEME_KEY, theme);
  } catch {
  }
}
function syncUrl(login, theme) {
  try {
    const next = new URL(window.location.href);
    next.searchParams.set("u", login);
    next.searchParams.set("theme", theme);
    window.history.replaceState(null, "", next.toString());
  } catch {
  }
}
async function boot(host) {
  const cardsUrl = host.dataset.cards;
  const status = host.querySelector("[data-contrib-status]");
  const detail = host.querySelector("[data-contrib-detail]");
  const wall = host.querySelector("[data-contrib-wall]");
  const filtersHost = host.querySelector("[data-contrib-filters]");
  const form = host.querySelector("[data-contrib-lookup]");
  const input = host.querySelector("[data-contrib-login]");
  if (!cardsUrl || !wall || !detail) return;
  let edition;
  try {
    const response = await fetch(cardsUrl);
    if (!response.ok) throw new Error(String(response.status));
    edition = sanitizeEdition(await response.json());
  } catch {
    detail.replaceChildren();
    if (status) status.textContent = label(host, "load", "Could not load this edition.");
    return;
  }
  const cards = edition?.cards ?? [];
  if (cards.length === 0) {
    detail.replaceChildren();
    if (status) {
      status.textContent = label(host, "empty", "This snapshot has no contributor cards yet.");
    }
    return;
  }
  updateStats(host, edition, cards);
  const params = new URLSearchParams(window.location.search);
  const queryUser = (params.get("u") || params.get("user") || params.get("login") || "").trim().replace(/^@/, "");
  let currentTheme = readInitialTheme(params);
  let activeRarity = "all";
  let activeCard = findCard(cards, queryUser) ?? cards[0];
  if (queryUser && input) input.value = queryUser;
  const wallItems = [];
  const applyFilter = (nextRarity) => {
    activeRarity = nextRarity;
    if (filtersHost) {
      for (const btn of filtersHost.querySelectorAll("button[data-rarity]")) {
        btn.setAttribute("aria-pressed", String(btn.dataset.rarity === activeRarity));
      }
    }
    for (const item of wallItems) {
      item.button.hidden = activeRarity !== "all" && item.card.rarity !== activeRarity;
    }
  };
  const renderSelected = (card, scrollToView) => {
    activeCard = card;
    syncUrl(card.login, currentTheme);
    detail.hidden = false;
    detail.dataset.activeTheme = currentTheme;
    detail.replaceChildren(
      detailView(host, card, currentTheme, (nextTheme) => {
        currentTheme = nextTheme;
        saveTheme(nextTheme);
        renderSelected(activeCard, false);
      })
    );
    for (const item of wallItems) {
      item.button.setAttribute("aria-pressed", String(item.card.id === card.id));
    }
    if (status) status.textContent = "";
    if (scrollToView) detail.scrollIntoView({ behavior: "smooth", block: "nearest" });
  };
  for (const card of cards) {
    const button = wallButton(card, () => renderSelected(card, true));
    wallItems.push({ card, button });
    wall.append(button);
  }
  if (filtersHost) {
    buildFilters(host, filtersHost, cards, (nextRarity) => applyFilter(nextRarity));
  }
  renderSelected(activeCard, false);
  form?.addEventListener("submit", (event) => {
    event.preventDefault();
    const raw = input?.value.trim().replace(/^@/, "") ?? "";
    if (!raw) {
      applyFilter("all");
      if (status) status.textContent = "";
      return;
    }
    const matched = findCard(cards, raw);
    if (!matched) {
      if (status) {
        status.textContent = label(host, "missing", "This snapshot has no card for that account.");
      }
      return;
    }
    applyFilter("all");
    if (input) input.value = matched.login;
    renderSelected(matched, true);
  });
}
function findCard(cards, query) {
  if (!query) return null;
  const target = query.toLowerCase();
  return cards.find(
    (item) => item.login.toLowerCase() === target || item.displayName.toLowerCase() === target
  ) ?? null;
}
function updateStats(host, edition, cards) {
  const totalPrs = cards.reduce((sum, item) => sum + item.mergedPrs, 0);
  const totalCommits = cards.reduce((sum, item) => sum + item.commits, 0);
  const totalIssues = cards.reduce((sum, item) => sum + (item.closedIssues ?? 0), 0);
  const values = {
    count: cards.length,
    prs: totalPrs,
    commits: totalCommits,
    issues: totalIssues
  };
  for (const [key, value] of Object.entries(values)) {
    const el = host.querySelector(`[data-contrib-stat="${key}"]`);
    if (el) el.textContent = value.toLocaleString();
  }
  const meta = host.querySelector("[data-contrib-meta]");
  if (meta && edition) {
    const day = (edition.generatedAt || "").slice(0, 10);
    meta.textContent = meta.textContent.replace("{0}", String(edition.editionYear)).replace("{1}", String(cards.length)).replace("{2}", day);
  }
}
function buildFilters(host, container, cards, onSelect) {
  const counts = /* @__PURE__ */ new Map();
  for (const card of cards) {
    counts.set(card.rarity, (counts.get(card.rarity) ?? 0) + 1);
  }
  const allBtn = document.createElement("button");
  allBtn.type = "button";
  allBtn.className = "contrib-filter-chip";
  allBtn.dataset.rarity = "all";
  allBtn.setAttribute("aria-pressed", "true");
  allBtn.textContent = `${label(host, "filter-all", "All")} (${cards.length})`;
  allBtn.addEventListener("click", () => onSelect("all"));
  container.append(allBtn);
  for (const rarity of RARITY_ORDER) {
    const count = counts.get(rarity) ?? 0;
    if (count === 0) continue;
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "contrib-filter-chip";
    btn.dataset.rarity = rarity;
    btn.setAttribute("aria-pressed", "false");
    const dot = document.createElement("span");
    dot.className = "contrib-rarity-dot";
    dot.style.backgroundColor = RARITY_ACCENT[rarity];
    dot.setAttribute("aria-hidden", "true");
    const text = document.createElement("span");
    text.textContent = `${RARITY_LABEL[rarity]} (${count})`;
    btn.append(dot, text);
    btn.addEventListener("click", () => onSelect(rarity));
    container.append(btn);
  }
}
function label(host, name, fallback) {
  return host.querySelector(`[data-label="${name}"]`)?.textContent?.trim() || fallback;
}
function formatMetrics(card) {
  const parts = [];
  if (card.mergedPrs > 0) parts.push(`${card.mergedPrs} PR`);
  if (card.commits > 0) parts.push(`${card.commits} Commits`);
  if (card.prReviews > 0) parts.push(`${card.prReviews} Reviews`);
  if ((card.closedIssues ?? 0) > 0) parts.push(`${card.closedIssues} Issues`);
  return parts.length > 0 ? parts.join(" \xB7 ") : "Open Source";
}
function wallButton(card, onSelect) {
  const button = document.createElement("button");
  button.type = "button";
  button.className = "contrib-person";
  button.dataset.rarity = card.rarity;
  button.setAttribute("aria-pressed", "false");
  const top = document.createElement("span");
  top.className = "contrib-person-top";
  const avatarBox = document.createElement("span");
  avatarBox.className = "contrib-avatar";
  avatarBox.style.borderColor = RARITY_ACCENT[card.rarity];
  const fallbackMark = document.createElement("span");
  fallbackMark.className = "contrib-avatar-fallback";
  fallbackMark.textContent = initials(card.displayName, card.login);
  avatarBox.append(fallbackMark);
  const thumbUrl = sizedAvatarUrl(card.avatarUrl, 88);
  if (thumbUrl) {
    const img = document.createElement("img");
    img.alt = "";
    img.width = 44;
    img.height = 44;
    img.loading = "lazy";
    img.decoding = "async";
    img.src = thumbUrl;
    img.addEventListener("error", () => img.remove());
    avatarBox.append(img);
  }
  const info = document.createElement("span");
  info.className = "contrib-person-info";
  const name = document.createElement("strong");
  name.textContent = card.displayName;
  const meta = document.createElement("span");
  meta.className = "contrib-person-meta";
  const dot = document.createElement("span");
  dot.className = "contrib-rarity-dot";
  dot.style.backgroundColor = RARITY_ACCENT[card.rarity];
  dot.setAttribute("aria-hidden", "true");
  const handle = document.createElement("span");
  handle.textContent = `@${card.login} \xB7 ${card.rarityLabel}`;
  meta.append(dot, handle);
  info.append(name, meta);
  const serial = document.createElement("span");
  serial.className = "contrib-serial";
  serial.textContent = `#${card.serial.split("#")[1] ?? card.serial}`;
  top.append(avatarBox, info, serial);
  const metrics = document.createElement("span");
  metrics.className = "contrib-person-metrics";
  metrics.textContent = formatMetrics(card);
  button.append(top, metrics);
  button.addEventListener("click", onSelect);
  return button;
}
function parseSvgNode(svgMarkup) {
  const parsed = new DOMParser().parseFromString(svgMarkup, "image/svg+xml");
  const parsedRoot = parsed.documentElement;
  if (!(parsedRoot instanceof SVGSVGElement) || parsedRoot.querySelector("parsererror")) {
    return null;
  }
  return document.importNode(parsedRoot, true);
}
function detailView(host, card, theme, onThemeChange) {
  const fragment = document.createDocumentFragment();
  const themesBar = document.createElement("div");
  themesBar.className = "contrib-themes";
  themesBar.setAttribute("role", "radiogroup");
  themesBar.setAttribute("aria-label", label(host, "style", "Card style"));
  for (const item of CARD_THEMES) {
    const meta = CARD_THEME_META[item];
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "contrib-theme-chip";
    btn.setAttribute("role", "radio");
    btn.setAttribute("aria-checked", String(item === theme));
    const swatch = document.createElement("span");
    swatch.className = "contrib-theme-swatch";
    swatch.style.backgroundColor = meta.surface;
    swatch.style.borderColor = meta.accent;
    swatch.setAttribute("aria-hidden", "true");
    const swatchDot = document.createElement("span");
    swatchDot.className = "contrib-theme-swatch-dot";
    swatchDot.style.backgroundColor = meta.accent;
    swatch.append(swatchDot);
    const text = document.createElement("span");
    text.textContent = label(host, `theme-${item}`, meta.label);
    btn.append(swatch, text);
    btn.addEventListener("click", () => {
      if (item !== theme) onThemeChange(item);
    });
    themesBar.append(btn);
  }
  const stage = document.createElement("div");
  stage.className = "contrib-stage";
  const card3d = document.createElement("div");
  card3d.className = "contrib-card-3d";
  const previewWrap = document.createElement("div");
  previewWrap.className = "contrib-detail-card";
  previewWrap.setAttribute("role", "img");
  previewWrap.setAttribute("aria-label", `${card.displayName} (@${card.login})`);
  const svgMarkup = renderCardSvg(card, {
    avatarHref: sizedAvatarUrl(card.avatarUrl, 292),
    standalone: false,
    idPrefix: "site-detail",
    theme
  });
  const svgNode = parseSvgNode(svgMarkup);
  if (svgNode) previewWrap.append(svgNode);
  const sheen = document.createElement("div");
  sheen.className = "contrib-holo-sheen";
  sheen.setAttribute("aria-hidden", "true");
  card3d.append(previewWrap, sheen);
  stage.append(card3d);
  stage.addEventListener("pointermove", (event) => {
    const rect = stage.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    const px = (event.clientX - rect.left) / rect.width;
    const py = (event.clientY - rect.top) / rect.height;
    const ry = ((px - 0.5) * 12).toFixed(2);
    const rx = ((0.5 - py) * 12).toFixed(2);
    stage.style.setProperty("--card-rx", `${rx}deg`);
    stage.style.setProperty("--card-ry", `${ry}deg`);
    stage.style.setProperty("--card-gx", `${(px * 100).toFixed(1)}%`);
    stage.style.setProperty("--card-gy", `${(py * 100).toFixed(1)}%`);
  });
  stage.addEventListener("pointerleave", () => {
    stage.style.removeProperty("--card-rx");
    stage.style.removeProperty("--card-ry");
    stage.style.removeProperty("--card-gx");
    stage.style.removeProperty("--card-gy");
  });
  const actionStatus = document.createElement("p");
  actionStatus.className = "contrib-action-status";
  actionStatus.setAttribute("role", "status");
  const actions = document.createElement("div");
  actions.className = "contrib-actions";
  const pngButton = actionButton(
    label(host, "png", "Download PNG"),
    "btn btn-primary btn-sm",
    () => {
      void downloadPng(host, card, theme, actionStatus);
    }
  );
  const svgButton = actionButton(label(host, "svg", "Download SVG"), "btn btn-ghost btn-sm", () => {
    void downloadSvg(host, card, theme, actionStatus);
  });
  const copyImgButton = actionButton(
    label(host, "copy-image", "Copy image"),
    "btn btn-ghost btn-sm",
    () => {
      void copyShareImage(host, card, theme, actionStatus);
    }
  );
  const copyLinkButton = actionButton(
    label(host, "copy-link", "Copy link"),
    "btn btn-ghost btn-sm",
    () => {
      void copyCardLink(host, actionStatus);
    }
  );
  actions.append(pngButton, svgButton, copyImgButton, copyLinkButton);
  fragment.append(themesBar, stage, actions, actionStatus);
  return fragment;
}
function actionButton(text, className, onClick) {
  const element = document.createElement("button");
  element.type = "button";
  element.className = className;
  element.textContent = text;
  element.addEventListener("click", onClick);
  return element;
}
async function renderStandaloneSvg(card, theme) {
  const avatarData = await loadAvatarDataUrl(card.avatarUrl, 292);
  return renderCardSvg(card, { avatarHref: avatarData, standalone: true, theme });
}
async function downloadSvg(host, card, theme, status) {
  try {
    const svg = await renderStandaloneSvg(card, theme);
    const blob = new Blob([svg], { type: "image/svg+xml;charset=utf-8" });
    triggerBlobDownload(blob, cardFileName(card, "svg"));
    status.textContent = "";
  } catch {
    status.textContent = label(host, "download", "Could not download this card.");
  }
}
async function downloadPng(host, card, theme, status) {
  try {
    const svg = await renderStandaloneSvg(card, theme);
    const png = await rasterizeSvgToPng(svg, CARD_SHARE_WIDTH, CARD_SHARE_HEIGHT);
    triggerBlobDownload(png, cardFileName(card, "png"));
    status.textContent = "";
  } catch {
    status.textContent = label(host, "download", "Could not download this card.");
  }
}
async function copyShareImage(host, card, theme, status) {
  try {
    await copyPngToClipboard(async () => {
      const svg = await renderStandaloneSvg(card, theme);
      return rasterizeSvgToPng(svg, CARD_SHARE_WIDTH, CARD_SHARE_HEIGHT);
    });
    status.textContent = label(host, "copied-image", "Share image copied.");
  } catch {
    status.textContent = label(
      host,
      "copy-image-failed",
      "Couldn't copy image. Download PNG instead."
    );
  }
}
async function copyCardLink(host, status) {
  try {
    await navigator.clipboard.writeText(window.location.href);
    status.textContent = label(host, "copied-link", "Card link copied.");
  } catch {
    status.textContent = label(
      host,
      "copy-image-failed",
      "Couldn't copy image. Download PNG instead."
    );
  }
}
//# sourceMappingURL=site.js.map
//# sourceMappingURL=site.js.map