import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vitest/config'

// 前端单测仅覆盖纯逻辑模块（复制格式、错误文案、DDL 生成等），
// 不引入 DOM 环境，保证在 CI 上快速稳定。
export default defineConfig({
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  test: {
    environment: 'node',
    include: ['src/**/*.spec.ts'],
    reporters: ['default'],
  },
})
