import { sanitizeUrl } from '@/utils/url'
import { apiClient } from './client'

export type KeyTestMode = 'regular' | 'compact' | 'image' | 'search'

export interface KeyTestResult {
  model: string
  text?: string
  usage?: { prompt_tokens?: number; completion_tokens?: number }
  images?: string[]
}

export class KeyTestError extends Error {}

interface ChatText { content?: string; reasoning_content?: string }
interface InlineImage { data?: string; mimeType?: string; mime_type?: string }
interface GatewayResult {
  type?: string
  error?: { message?: string } | string
  message?: string
  model?: string
  modelVersion?: string
  usage?: KeyTestResult['usage'] & { input_tokens?: number; output_tokens?: number }
  usageMetadata?: { promptTokenCount?: number; candidatesTokenCount?: number }
  choices?: Array<{ message?: ChatText; delta?: ChatText; finish_reason?: string }>
  response?: GatewayResult
  status?: string
  item?: { type?: string }
  output?: Array<{ type?: string }>
  data?: Array<{ b64_json?: string; url?: string }>
  candidates?: Array<{ content?: { parts?: Array<{ inlineData?: InlineImage; inline_data?: InlineImage }> } }>
  results?: Array<{ title: string; snippet: string; url: string }> | null
}

/** Uses the authenticated owner's key ID; never requests or stores the secret. */
export async function getKeyTestModels(keyId: number, signal?: AbortSignal): Promise<string[]> {
  const { data } = await apiClient.get<{ data: Array<{ id: string }> }>('/key-tests/' + keyId + '/models', { signal })
  return [...new Set((data.data ?? []).map(model => model.id).filter(Boolean))]
}

function imageURLs(data: GatewayResult): string[] {
  const images: string[] = []
  const append = (url?: string) => {
    if (typeof url !== 'string') return
    const safe = sanitizeUrl(url)
    if (safe.startsWith('https://')) images.push(safe)
    else if (/^data:image\/(?:png|jpe?g|webp|gif|avif);base64,[a-z0-9+/]+={0,2}$/i.test(url)) images.push(url)
  }
  if (Array.isArray(data.data)) {
    for (const item of data.data) append(item?.b64_json ? 'data:image/png;base64,' + item.b64_json : item?.url)
  }
  const parts = data.candidates?.[0]?.content?.parts
  if (Array.isArray(parts)) {
    for (const part of parts) {
      const image = part?.inlineData ?? part?.inline_data
      if (image?.data) append(`data:${image.mimeType ?? image.mime_type};base64,${image.data}`)
    }
  }
  if (!images.length) throw new KeyTestError('keys.test.imageMissing')
  return images
}

// Axios decodes ordinary JSON bodies. Streaming gateways return SSE text instead.
function* gatewayEvents(data: GatewayResult | string): Generator<GatewayResult> {
  if (typeof data !== 'string') {
    if (data) yield data
    return
  }
  for (const frame of data.split(/\r?\n\r?\n/)) {
    const lines = frame.split(/\r?\n/)
    const payload = lines.filter(line => line.startsWith('data:')).map(line => line.slice(5).trim()).join('\n')
    if (!payload || payload === '[DONE]') continue
    let event: GatewayResult
    try {
      event = JSON.parse(payload)
    } catch {
      throw new KeyTestError('keys.test.incomplete')
    }
    if (!event || typeof event !== 'object') throw new KeyTestError('keys.test.incomplete')
    event.type ||= lines.find(line => line.startsWith('event:'))?.slice(6).trim()
    yield event
  }
}

function isCompaction(item?: { type?: string }) {
  return item?.type === 'compaction' || item?.type === 'compaction_summary'
}

function parseResult(model: string, mode: KeyTestMode, data: GatewayResult | string, partial = false): KeyTestResult {
  const result: KeyTestResult = { model }
  let text = ''
  let reasoning = ''
  let finished = false
  let compacted = false
  for (const event of gatewayEvents(data)) {
    const response = event.response ?? event
    const error = event.error ?? response.error
    const type = event.type || ''
    if (error || ['error', 'response.failed', 'response.incomplete', 'response.cancelled'].includes(type)) {
      const message = typeof error === 'string' ? error : error?.message ?? event.message
      if (typeof message === 'string' && message.trim()) throw new Error(message)
      throw new KeyTestError('keys.test.incomplete')
    }
    result.model = response.model || response.modelVersion || result.model
    const { usage, usageMetadata } = response
    if (usage || usageMetadata) {
      result.usage = {
        prompt_tokens: usage?.prompt_tokens ?? usage?.input_tokens ?? usageMetadata?.promptTokenCount,
        completion_tokens: usage?.completion_tokens ?? usage?.output_tokens ?? usageMetadata?.candidatesTokenCount,
      }
    }
    if (mode === 'image') return { ...result, images: imageURLs(response) }
    if (mode === 'search') {
      // The gateway serializes its nil slice as null when there are no sources.
      const results = response.results === null ? [] : response.results
      if (!Array.isArray(results)) throw new KeyTestError('keys.test.incomplete')
      const text = results.map(item => [item?.title, item?.snippet, item?.url]
        .filter(value => typeof value === 'string' && value.trim()).join('\n')).join('\n\n')
      return { model: 'grok-web-search', text }
    }
    if (mode === 'compact') {
      if (type === 'response.output_item.done' || type === 'response.output_item.added') {
        compacted ||= isCompaction(event.item)
      }
      if (type === 'response.completed' || type === 'response.done' || typeof data !== 'string') {
        if (response.status && response.status !== 'completed') throw new KeyTestError('keys.test.incomplete')
        compacted ||= Array.isArray(response.output) && response.output.some(isCompaction)
        finished = true
      }
    } else {
      const choice = response.choices?.[0]
      const content = choice?.delta ?? choice?.message
      if (typeof content?.content === 'string') text += content.content
      if (typeof content?.reasoning_content === 'string') reasoning += content.reasoning_content
      const reason = choice?.finish_reason
      if (typeof reason === 'string' && reason.trim()) {
        if (/^(length|max[-_]tokens|max[-_]output(?:[-_]tokens)?|truncated|incomplete|content[-_]filter|error)$/i.test(reason.trim())) {
          throw new KeyTestError('keys.test.incomplete')
        }
        finished = true
      }
    }
  }
  if (mode === 'regular') result.text = text || reasoning
  if (partial) return result
  if (!finished || (mode === 'regular' && !result.text?.trim())) throw new KeyTestError('keys.test.incomplete')
  if (mode === 'compact' && !compacted) throw new KeyTestError('keys.test.compactMissing')
  return result
}

export async function runKeyTest(
  keyId: number,
  model: string,
  signal: AbortSignal,
  { mode, prompt, onText }: { mode: KeyTestMode; prompt?: string; onText?: (fullText: string) => void }
): Promise<KeyTestResult> {
  const body = mode === 'search' ? { mode, prompt } : mode === 'image' ? { model, mode, prompt } : { model, mode }
  let shown = ''
  const { data } = await apiClient.post<GatewayResult | string>('/key-tests/' + keyId, body, {
    signal,
    timeout: 120000,
    // The browser XHR adapter exposes cumulative text. Preview only complete frames
    // of this bounded chat probe; validate the final response even without progress.
    onDownloadProgress: mode === 'regular' && onText ? ({ event }) => {
      const raw = event?.target?.responseText
      if (signal.aborted || typeof raw !== 'string') return
      const end = Math.max(raw.lastIndexOf('\n\n'), raw.lastIndexOf('\r\n\r\n'))
      if (end < 0) return
      let text: string | undefined
      try {
        text = parseResult(model, mode, raw.slice(0, end), true).text
      } catch {
        // Throwing in an XHR event would bypass the request's error handler.
        return
      }
      if (text && shown !== text) {
        shown = text
        onText(text)
      }
    } : undefined,
  })
  return parseResult(model, mode, data)
}

export function keyTestErrorMessage(error: unknown, fallback: string): string {
  const value = error as { error?: { message?: string }; message?: string } | undefined
  return value?.error?.message || value?.message || fallback
}
