/**
 * 模型是不是「生图模型」：只看名字（中转站列出来的模型只有 id，models.dev 目录也不收非对话模型）。
 * 生图模型不能拿来对话或给 agent 用，对话 / agent 的模型选择器里不列；
 * 「图片模型」的选择器只列它们。认不准时按对话模型处理（宁可多列，也不把对话模型藏掉）。
 */

/** 专门的生图模型族（OpenAI gpt-image / DALL·E、Google Imagen、FLUX、SD、Midjourney、即梦 / Seedream …） */
const FAMILIES =
  /^(?:doubao-|bytedance-|stability-|bfl-)?(gpt-image|chatgpt-image|dall-?e|imagen|flux|stable-diffusion|sdxl|sd-?3|midjourney|mj-|seedream|seededit|jimeng|cogview|wanx|wan\d.*-t2i|kolors|recraft|ideogram|hidream|playground-v|nano-banana)/;
/** 名字里带一个独立的 image 段（gemini-2.5-flash-image、qwen-image、hunyuan-image-3 …） */
const IMAGE_SEGMENT = /(^|[-_.])image(?=$|[-_.\d])/;
/** gemini-nano-banana-3 等：官方仍走 generateContent 生图 */
const NANO_BANANA = /nano-banana/;

/** 生视频模型族 */
const VIDEO_FAMILIES =
  /(seedance|sora|kling|hailuo|vidu|cogvideo|runway|happyhorse|(?:^|[-_.])(?:veo|pika|luma|t2v|i2v)(?:$|[-_.\d])|wan(?:x?\d|\d).*-(?:t2v|i2v)|(?:^|[-_.])video(?:$|[-_.\d]))/i;

export function isVideoModel(id: string): boolean {
  const name = (id || '').toLowerCase();
  const base = name.slice(name.lastIndexOf('/') + 1);
  return VIDEO_FAMILIES.test(base);
}

export function isImageModel(id: string): boolean {
  const name = (id || '').toLowerCase();
  // 只看最后一段：`供应商/厂商/模型` 里前面的段不算
  const base = name.slice(name.lastIndexOf('/') + 1);
  if (isVideoModel(id)) return false;
  return FAMILIES.test(base) || IMAGE_SEGMENT.test(base) || NANO_BANANA.test(base);
}

const NON_CHAT_PARTS = [
  'embed',
  'rerank',
  'tts',
  'whisper',
  'audio',
  'speech',
  'realtime',
  'moderation',
  'safeguard',
  'ocr',
  'lyria',
  'voxtral',
  'pixtral',
  'dall-e',
  'flux',
  'video',
  'seedance',
  'seedream',
  'happyhorse',
  'kling',
  'sora',
  'wan2',
  'wanx',
  'hailuo',
  'vidu',
  'jimeng',
  'imagen',
  'cogvideo',
  'cogview',
  'midjourney',
  'ideogram',
  'recraft',
  'runway',
  'kolors',
  'kandinsky',
  'live-translate',
  'nano-banana',
];
const NON_CHAT_TOKEN = /(?:^|[-_./])(?:veo|pika|luma|t2i|i2i|t2v|i2v)(?:$|[-_.\d])/i;

/**
 * 判断模型是否为非文本 / 非编码模型（生图、生视频、语音、向量、重排、审核、OCR 等），
 * 与 Go 网关 models.IsNonChatModel 规则对齐，避免误入对话或 Agent 模型目录。
 */
export function isNonChatModel(id: string): boolean {
  if (isImageModel(id) || isVideoModel(id)) return true;
  const raw = (id || '').trim().toLowerCase();
  const bare = raw.slice(raw.lastIndexOf('/') + 1);
  if (!bare) return false;
  return NON_CHAT_PARTS.some((part) => bare.includes(part)) || NON_CHAT_TOKEN.test(bare);
}
