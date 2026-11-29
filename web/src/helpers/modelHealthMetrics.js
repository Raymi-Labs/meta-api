const NON_GENERATIVE_ENDPOINTS = new Set([
  'embeddings',
  'jina-rerank',
  'decisions',
  'audio-speech',
  'audio-transcription',
  'audio-translation',
  'realtime',
]);

export const videoTimingMetrics = [
  { key: 'avg_video_wait_ms', label: '平均开始等待' },
  { key: 'avg_video_completion_ms', label: '平均完成耗时' },
];

export function supportsVideoTaskMetrics(model) {
  return Boolean(
    model?.supported_endpoint_types?.includes('openai-video') ||
      model?.output_modalities?.includes('video'),
  );
}

export function supportsTextGenerationMetrics(model) {
  if (!model || supportsVideoTaskMetrics(model)) return false;
  if (model.capabilities?.streaming === false) return false;
  if (
    Array.isArray(model.output_modalities) &&
    !model.output_modalities.includes('text')
  )
    return false;
  return !model.supported_endpoint_types?.some((endpoint) =>
    NON_GENERATIVE_ENDPOINTS.has(endpoint),
  );
}
