import { apiClient } from './client'

export interface IntelligenceGroup {
  id: number
  name: string
  models: string[]
  has_legacy_results?: boolean
}
export interface IntelligenceRound {
  id: string
  started_at: string
  finished_at: string
  state: 'pass' | 'partial' | 'degraded' | 'unknown'
  types?: { key: string; name?: string }[]
}
export interface IntelligenceProbe {
  run_id?: string
  kind: 'fingerprint' | 'capability'
  day: string
  samples: IntelligenceProbeSample[]
}
export interface IntelligenceProbeSample {
  model: string
  status: 'pass' | 'fail' | 'unknown'
  started_at: string
  finished_at: string
  fingerprint?: {
    conclusion: 'match' | 'deviation' | 'inconclusive'
    used?: number
    confidence?: number
    sequences?: { expected: number; parsed: number; minimum: number; accepted: boolean }[]
  }
  capability?: {
    questions: {
      family: 'candy' | 'state' | 'instructions'
      verdict: 'pass' | 'fail'
      prompt?: string
      expected?: string
      answer?: string
    }[]
  }
}
export interface IntelligenceSample {
  model: string
  effort: string
  verdict: 'pass'
  checks: { key: string; name?: string; status: 'pass' | 'fail' | 'unknown'; detail: string }[]
  artwork_status: 'default' | 'approved' | 'not_selected'
  artworks?: { key: string; name: string; html: string }[]
  output_html: string
}
export interface RoundDetail {
  samples: IntelligenceSample[]
}
const base = '/user/intelligence/groups'
export async function intelligenceDirectory(signal?: AbortSignal) {
  return (await apiClient.get<{ rounds_visible: boolean; groups: IntelligenceGroup[] }>('/user/intelligence/directory', { signal })).data
}
export async function intelligenceRounds(group: number, model?: string, signal?: AbortSignal) {
  return (
    (await apiClient.get<{ rounds: IntelligenceRound[] }>(`${base}/${group}/rounds`, { params: { model }, signal })).data
      .rounds || []
  )
}
export async function intelligenceProbes(
  group: number, model?: string, signal?: AbortSignal, scope?: { run: string } | { view: 'rounds' },
) {
  return (
    await apiClient.get<{ probes: IntelligenceProbe[] }>(`${base}/${group}/probes`, { params: { model, ...scope }, signal })
  ).data.probes || []
}
export async function intelligenceRound(group: number, run: string, model?: string, signal?: AbortSignal) {
  return (
    await apiClient.get<RoundDetail>(`${base}/${group}/rounds/${encodeURIComponent(run)}`, { params: { model }, signal })
  ).data
}
