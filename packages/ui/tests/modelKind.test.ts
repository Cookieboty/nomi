import { describe, expect, it } from 'vitest';

import { isImageModel, isNonChatModel, isVideoModel } from '../src/modelKind';

describe('isImageModel', () => {
  it.each([
    'gpt-image-2',
    'openai/gpt-image-2.5-flare',
    'amux/openai/gpt-image-2.5-sunburst',
    'dall-e-3',
    'imagen-4.0-generate',
    'black-forest-labs/flux-1.1-pro',
    'gemini-2.5-flash-image',
    'qwen-image',
    'hunyuan-image-3',
    'doubao-seedream-4-0',
    'stable-diffusion-xl',
    'midjourney',
    'gemini-nano-banana-3',
    'gemini-nano-banana-2.1',
    'wan2.6-image',
  ])('生图模型：%s', (id) => expect(isImageModel(id)).toBe(true));

  it.each([
    'gpt-6-astra',
    'openai/gpt-6.1-sol',
    'anthropic/claude-fable-5',
    'gemini-3-flash-preview',
    'qwen3-vl-plus',
    'glm-5v',
    'imagine-chat', // 只是名字像
    'deepseek-v4',
    'doubao-seedance-2-0',
    'wan2.6-t2v',
  ])('对话模型：%s', (id) => expect(isImageModel(id)).toBe(false));
});

describe('isVideoModel', () => {
  it.each(['seedance-1.0', 'doubao-seedance-2-0', 'wan2.6-t2v', 'wan2.7-t2v', 'sora-2'])(
    '生视频：%s',
    (id) => expect(isVideoModel(id)).toBe(true),
  );
  it.each(['wan2.6-t2i', 'wan2.6-image', 'gpt-image-2', 'gemini-nano-banana-3'])(
    '非视频：%s',
    (id) => expect(isVideoModel(id)).toBe(false),
  );
});

describe('isNonChatModel', () => {
  it.each([
    'happyhorse-1.0',
    'maas/happyhorse-1.0',
    'sora-2',
    'kling-v1.6',
    'veo-3',
    'seedance-1.0',
    'text-embedding-3-large',
    'bge-reranker',
    'tts-1',
    'whisper-large-v3',
    'gpt-4o-realtime',
    'omni-moderation',
  ])('非文本模型：%s', (id) => expect(isNonChatModel(id)).toBe(true));

  it.each([
    'deepseek-v4.1-flash',
    'gpt-6.1-sol',
    'claude-fable-5',
    'gemini-3-flash-preview',
    'qwen3-vl-plus',
    'imagine-chat',
    'kimi-k2.5',
    'minimax-m2.5',
    'grok-4',
  ])('文本模型：%s', (id) => expect(isNonChatModel(id)).toBe(false));
});
