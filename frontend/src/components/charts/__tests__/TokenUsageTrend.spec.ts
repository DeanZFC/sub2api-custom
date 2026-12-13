import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'

import TokenUsageTrend from '../TokenUsageTrend.vue'

const messages: Record<string, string> = {
  'admin.dashboard.tokenUsageTrend': 'Token Usage Trend',
  'admin.dashboard.noDataAvailable': 'No data available',
}

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => messages[key] ?? key,
    }),
  }
})

vi.mock('vue-chartjs', () => ({
  Line: {
    props: ['data', 'options'],
    template: '<div class="chart-data">{{ JSON.stringify(data) }}</div>',
  },
}))

describe('TokenUsageTrend', () => {
  it('uses the eligible backend rate despite synchronous input in token totals', () => {
    const wrapper = mount(TokenUsageTrend, {
      props: {
        trendData: [
          {
            date: '2026-05-08',
            requests: 1,
            input_tokens: 100500,
            cache_hit_rate: 0.75,
            output_tokens: 100,
            cache_creation_tokens: 0,
            cache_read_tokens: 1500,
            cost: 0.01,
            actual_cost: 0.005,
          },
        ],
      },
      global: {
        stubs: {
          LoadingSpinner: true,
        },
      },
    })

    const chartData = JSON.parse(wrapper.find('.chart-data').text())
    const hitRateDataset = chartData.datasets.find(
      (ds: any) => ds.label === 'Cache Hit Rate'
    )
    // Hit rate = 1500 / (500 + 1500 + 0) * 100 = 75%
    expect(hitRateDataset.data[0]).toBe(75)
  })

  it('leaves a gap when no eligible prompt tokens exist', () => {
    const wrapper = mount(TokenUsageTrend, {
      props: {
        trendData: [
          {
            date: '2026-05-08',
            requests: 0,
            input_tokens: 0,
            output_tokens: 0,
            cache_creation_tokens: 0,
            cache_read_tokens: 0,
            cost: 0,
            actual_cost: 0,
          },
        ],
      },
      global: {
        stubs: {
          LoadingSpinner: true,
        },
      },
    })

    const chartData = JSON.parse(wrapper.find('.chart-data').text())
    const hitRateDataset = chartData.datasets.find(
      (ds: any) => ds.label === 'Cache Hit Rate'
    )
    expect(hitRateDataset.data[0]).toBeNull()
  })

  it('includes cache_creation_tokens in denominator for Anthropic models', () => {
    const wrapper = mount(TokenUsageTrend, {
      props: {
        trendData: [
          {
            date: '2026-05-08',
            requests: 1,
            input_tokens: 200,
            cache_hit_rate: 0.5,
            output_tokens: 50,
            cache_creation_tokens: 300,
            cache_read_tokens: 500,
            cost: 0.02,
            actual_cost: 0.01,
          },
        ],
      },
      global: {
        stubs: {
          LoadingSpinner: true,
        },
      },
    })

    const chartData = JSON.parse(wrapper.find('.chart-data').text())
    const hitRateDataset = chartData.datasets.find(
      (ds: any) => ds.label === 'Cache Hit Rate'
    )
    // Hit rate = 500 / (200 + 500 + 300) * 100 = 50%
    expect(hitRateDataset.data[0]).toBe(50)
  })
})
it('preserves measured zero beside missing samples', () => {
  const point = { date: '2026-10-23', requests: 1, input_tokens: 100, output_tokens: 10, cache_creation_tokens: 0, cache_read_tokens: 0, total_tokens: 110, cost: 0.01, actual_cost: 0.01 }
  const wrapper = mount(TokenUsageTrend, {
    props: { trendData: [{ ...point, cache_hit_rate: 0 }, { ...point, cache_hit_rate: null }, point] },
    global: { stubs: { LoadingSpinner: true } },
  })
  const data = JSON.parse(wrapper.get('.chart-data').text())
  expect(data.datasets.find((ds: { label: string }) => ds.label === 'Cache Hit Rate').data).toEqual([0, null, null])
})

it('refreshes canvas colors after switching the theme without changing the data series', async () => {
  const html = document.documentElement
  const initialDark = html.classList.contains('dark')
  html.classList.remove('dark')
  const wrapper = mount(TokenUsageTrend, {
    props: {
      trendData: [
        { date: '2026-12-12', requests: 1, input_tokens: 100, output_tokens: 20, cache_creation_tokens: 0, cache_read_tokens: 0, total_tokens: 120, cost: 0.01, actual_cost: 0.01 },
      ],
    },
    global: { stubs: { LoadingSpinner: true } },
  })
  try {
    const readSeries = () => JSON.parse(wrapper.get('.chart-data').text()).datasets
    const light = readSeries()
    html.classList.add('dark')
    await vi.waitFor(() => expect(readSeries()[0].borderColor).not.toBe(light[0].borderColor))
    const dark = readSeries()
    expect(dark.map((series: { data: unknown }) => series.data)).toEqual(light.map((series: { data: unknown }) => series.data))
    html.classList.remove('dark')
    await vi.waitFor(() => expect(readSeries()[0].borderColor).toBe(light[0].borderColor))
  } finally {
    wrapper.unmount()
    html.classList.toggle('dark', initialDark)
  }
})
