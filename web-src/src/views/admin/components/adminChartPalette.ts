import { computed } from 'vue'
import { useTheme } from '@/utils/useTheme'

export interface AdminChartPalette {
  accent: string
  accent2: string
  accent3: string
  accent4: string
  accent5: string
  accent6: string
  muted: string
  text: string
  axis: string
  gridSplit: string
  tooltipBg: string
  tooltipBorder: string
  tooltipText: string
}

/** 管理驾驶舱图表色板：canvas 无法直接读取 CSS 变量，随主题切换重绘 */
export function useAdminChartPalette() {
  const { currentTheme } = useTheme()
  return computed<AdminChartPalette>(() =>
    currentTheme.value === 'dark'
      ? {
          accent: '#a78bfa',
          accent2: '#22d3ee',
          accent3: '#34d399',
          accent4: '#fbbf24',
          accent5: '#fb7185',
          accent6: '#60a5fa',
          muted: '#64748b',
          text: '#9ca3af',
          axis: 'rgba(255, 255, 255, 0.10)',
          gridSplit: 'rgba(255, 255, 255, 0.06)',
          tooltipBg: '#1e1b2e',
          tooltipBorder: 'rgba(167, 139, 250, 0.35)',
          tooltipText: '#e5e7eb',
        }
      : {
          accent: '#6d28d9',
          accent2: '#0891b2',
          accent3: '#059669',
          accent4: '#d97706',
          accent5: '#e11d48',
          accent6: '#2563eb',
          muted: '#94a3b8',
          text: '#6b7280',
          axis: 'rgba(17, 24, 39, 0.08)',
          gridSplit: 'rgba(17, 24, 39, 0.06)',
          tooltipBg: '#ffffff',
          tooltipBorder: '#ddd6fe',
          tooltipText: '#303133',
        },
  )
}

/** 将 #rrggbb 转为带透明度的 rgba，用于面积渐变等场景 */
export function withAlpha(hex: string, alpha: number): string {
  const raw = hex.replace('#', '')
  if (raw.length !== 6) return hex
  const r = parseInt(raw.slice(0, 2), 16)
  const g = parseInt(raw.slice(2, 4), 16)
  const b = parseInt(raw.slice(4, 6), 16)
  return `rgba(${r}, ${g}, ${b}, ${alpha})`
}

export function areaGradient(color: string, topAlpha = 0.24, bottomAlpha = 0.01) {
  return {
    type: 'linear',
    x: 0,
    y: 0,
    x2: 0,
    y2: 1,
    colorStops: [
      { offset: 0, color: withAlpha(color, topAlpha) },
      { offset: 1, color: withAlpha(color, bottomAlpha) },
    ],
  }
}
