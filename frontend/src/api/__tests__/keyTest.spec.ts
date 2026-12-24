import { beforeEach, describe, expect, it, vi } from 'vitest'
import { getKeyTestModels, KeyTestError, keyTestErrorMessage, runKeyTest } from '../keyTest'

const { get, post } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
vi.mock('../client', () => ({ apiClient: { get, post } }))

const signal = new AbortController().signal
const frame = (data: object) => `data: ${JSON.stringify(data)}\r\n\r\n`
const delta = (content: string) => frame({ choices: [{ delta: { content } }] })
const completed = frame({ type: 'response.completed', response: {
  model: 'returned-model', output: [], usage: { input_tokens: 10, output_tokens: 2 },
} })
const compactItem = { type: 'compaction', encrypted_content: 'not-for-display' }

beforeEach(() => vi.resetAllMocks())

describe('API key tests', () => {
  it('discovers unique models with the owned key ID only', async () => {
    get.mockResolvedValue({ data: { data: [{ id: 'a' }, { id: '' }, { id: 'a' }, { id: 'b' }] } })
    await expect(getKeyTestModels(7, signal)).resolves.toEqual(['a', 'b'])
    expect(get).toHaveBeenCalledWith('/key-tests/7/models', { signal })
    expect(post).not.toHaveBeenCalled()
  })

  it('streams complete chat frames and reads usage after finish_reason without sending a prompt', async () => {
    const onText = vi.fn()
    const response = ': ping\r\n\r\n' + delta('你') + delta('好')
    post.mockImplementationOnce(async (_url, _body, options) => {
      const progress = (responseText: string) => options.onDownloadProgress({ event: { target: { responseText } } })
      progress(response.slice(0, -3))
      expect(onText).toHaveBeenCalledWith('你')
      progress(response)
      progress(response)
      expect(onText.mock.calls).toEqual([['你'], ['你好']])
      return { data: response + frame({ choices: [{ finish_reason: 'stop' }] }) +
        frame({ model: 'served', choices: [], usage: { prompt_tokens: 4, completion_tokens: 2 } }) + 'data: [DONE]' }
    })
    const result = await runKeyTest(7, 'a', signal, { mode: 'regular', prompt: 'ignored', onText })
    expect(post).toHaveBeenCalledWith('/key-tests/7', { model: 'a', mode: 'regular' }, expect.objectContaining({ signal }))
    expect(result).toEqual({ model: 'served', text: '你好', usage: { prompt_tokens: 4, completion_tokens: 2 } })
  })

  it('also accepts JSON from compatible providers', async () => {
    post.mockResolvedValue({ data: { choices: [{ message: { content: 'OK' }, finish_reason: 'stop' }] } })
    await expect(runKeyTest(7, 'a', signal, { mode: 'regular' })).resolves.toEqual({ model: 'a', text: 'OK' })
  })

  it.each([
    delta('partial') + 'data: [DONE]',
    delta('partial') + 'data: {',
    delta('partial') + frame({ choices: [{ finish_reason: 'length' }] }),
    { choices: [{ message: { content: 'partial' }, finish_reason: 'max_tokens' }] },
    '<html>not a gateway response</html>',
  ])('rejects incomplete chat responses %#', async data => {
    post.mockResolvedValue({ data })
    await expect(runKeyTest(7, 'a', signal, { mode: 'regular' })).rejects.toThrow('keys.test.incomplete')
  })

  it('checks the actual compact item even when the completed frame has an empty output', async () => {
    post.mockResolvedValue({ data: 'event: response.output_item.done\r\n' + frame({ item: compactItem }) + completed })
    const onText = vi.fn()
    const result = await runKeyTest(7, 'a', signal, { mode: 'compact', onText, prompt: 'ignored' })
    expect(post).toHaveBeenCalledWith('/key-tests/7', { model: 'a', mode: 'compact' }, expect.objectContaining({ signal }))
    expect(onText).not.toHaveBeenCalled()
    expect(result).toEqual({ model: 'returned-model', usage: { prompt_tokens: 10, completion_tokens: 2 } })
  })

  it.each([
    { output: [compactItem] },
    frame({ type: 'response.completed', response: { output: [{ type: 'compaction_summary' }] } }),
    frame({ type: 'response.output_item.added', item: compactItem }) + completed,
  ])('recognizes native and compatible compact results %#', async data => {
    post.mockResolvedValue({ data })
    const result = await runKeyTest(7, 'a', signal, { mode: 'compact' })
    expect(JSON.stringify(result)).not.toContain('not-for-display')
  })

  it.each([
    [completed, 'keys.test.compactMissing'],
    [{ output: [{ type: 'message' }] }, 'keys.test.compactMissing'],
    [frame({ type: 'response.output_item.done', item: compactItem }), 'keys.test.incomplete'],
    [{ status: 'incomplete', output: [compactItem] }, 'keys.test.incomplete'],
    [frame({ type: 'response.failed', response: { error: { message: 'Unavailable' } } }), 'Unavailable'],
    [frame({ type: 'error', message: 'Denied' }), 'Denied'],
  ])('rejects missing compaction items, truncated streams, and gateway errors %#', async (data, message) => {
    post.mockResolvedValue({ data })
    await expect(runKeyTest(7, 'a', signal, { mode: 'compact' })).rejects.toThrow(message as string)
    expect(post).toHaveBeenCalledTimes(1)
  })

  it('only returns HTTPS or raster images with a prompt in image mode', async () => {
    post.mockResolvedValue({ data: { data: [
      { b64_json: 'iVBORw0KGgo=' }, { url: 'https://example.org/test.png' }, { url: 'javascript:alert(1)' },
      { url: 'data:image/svg+xml;base64,PHN2Zz4=' }, { url: 'http://example.org/image.png' },
    ] } })
    const result = await runKeyTest(7, 'gpt-image-1', signal, { mode: 'image', prompt: 'cat' })
    expect(post).toHaveBeenCalledWith('/key-tests/7', { model: 'gpt-image-1', mode: 'image', prompt: 'cat' }, expect.objectContaining({ signal }))
    expect(result.images).toEqual(['data:image/png;base64,iVBORw0KGgo=', 'https://example.org/test.png'])
  })

  it('normalizes Gemini image parts and usage', async () => {
    post.mockResolvedValue({ data: {
      candidates: [{ content: { parts: [{ text: 'hello' }, { inlineData: { mimeType: 'image/jpeg', data: '/9j/4AAQ' } }] } }],
      usageMetadata: { promptTokenCount: 6, candidatesTokenCount: 8 },
    } })
    const result = await runKeyTest(7, 'gemini-image', signal, { mode: 'image', prompt: 'cat' })
    expect(result.images).toEqual(['data:image/jpeg;base64,/9j/4AAQ'])
    expect(result.usage).toEqual({ prompt_tokens: 6, completion_tokens: 8 })
  })

  it('fails when a gateway returns text or invalid image URLs only', async () => {
    post.mockResolvedValue({ data: { data: [{ url: 'data:text/html;base64,QQ==' }] } })
    await expect(runKeyTest(7, 'a', signal, { mode: 'image' })).rejects.toMatchObject({
      constructor: KeyTestError, message: 'keys.test.imageMissing',
    })
  })

  it('uses standalone Grok search without passing a model and returns plain text', async () => {
    post.mockResolvedValue({ data: { query: 'xAI', provider: 'grok', results: [
      { title: 'xAI', snippet: 'Grok', url: 'https://x.ai/' },
      { title: 'Docs', snippet: '', url: 'https://docs.x.ai/' },
    ] } })
    const result = await runKeyTest(7, '', signal, { mode: 'search', prompt: 'xAI' })
    expect(post).toHaveBeenCalledWith('/key-tests/7', { mode: 'search', prompt: 'xAI' }, expect.objectContaining({ signal }))
    expect(result).toEqual({ model: 'grok-web-search', text: 'xAI\nGrok\nhttps://x.ai/\n\nDocs\nhttps://docs.x.ai/' })
  })

  it('distinguishes an empty search result list from a malformed search response', async () => {
    post.mockResolvedValueOnce({ data: { results: [] } }).mockResolvedValueOnce({ data: { results: null } }).mockResolvedValueOnce({ data: {} })
    const search = () => runKeyTest(7, '', signal, { mode: 'search', prompt: 'xAI' })
    await expect(search()).resolves.toEqual({ model: 'grok-web-search', text: '' })
    await expect(search()).resolves.toEqual({ model: 'grok-web-search', text: '' })
    await expect(search()).rejects.toThrow('keys.test.incomplete')
  })

  it('preserves API errors without retrying a charged request', async () => {
    const failure = { error: { message: 'Quota exhausted' } }
    post.mockRejectedValue(failure)
    await expect(runKeyTest(7, 'a', signal, { mode: 'regular' })).rejects.toBe(failure)
    expect(post).toHaveBeenCalledTimes(1)
    expect(keyTestErrorMessage(failure, 'fallback')).toBe('Quota exhausted')
  })
})
