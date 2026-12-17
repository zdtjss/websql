<template>
  <!-- 思考过程（历史中的，可折叠） -->
  <div v-if="msg.role === 'thinking'" class="thinking-block">
    <button type="button" class="thinking-label" :aria-expanded="!msg.collapsed" @click="emit('toggle-thinking', msg)">
      <el-icon class="thinking-arrow" :class="{ expanded: !msg.collapsed }"><ArrowRight /></el-icon>
      <span>思考过程</span>
      <span class="thinking-toggle">{{ msg.collapsed ? '展开' : '收起' }}</span>
    </button>
    <div v-show="!msg.collapsed" class="thinking-content markdown-body" v-html="getCachedHtml(msg)"></div>
  </div>

  <!-- 用户上传的文件卡片（类微信独立气泡） -->
  <div v-else-if="msg.role === 'file' && msg.file" class="chat-bubble file">
    <ChatFileCard :file="msg.file" mode="history" />
  </div>

  <!-- 用户消息 -->
  <div v-else-if="msg.role === 'user'" class="chat-bubble user">
    <div class="bubble-content markdown-body" v-html="getCachedHtml(msg)"></div>
  </div>

  <!-- AI 消息 -->
  <div v-else-if="msg.role === 'assistant'" class="chat-bubble assistant">
    <div v-if="msg.hasSql" class="bubble-content">
      <pre class="sql-pre"><code v-html="highlightSql(msg.content)" /></pre>
    </div>
    <div v-else class="bubble-content markdown-body" v-html="getCachedHtml(msg)"></div>
    <!-- AI 消息操作栏：位于消息底部，hover / focus 时显示 -->
    <div class="msg-action-bar">
      <el-button
        class="msg-action-btn"
        size="small"
        text
        :title="msg._copied ? '已复制' : '复制'"
        @click="emit('copy', msg)"
      >
        <el-icon><CopyDocument /></el-icon>
        <span v-if="msg._copied" class="msg-action-text">已复制</span>
      </el-button>
      <el-button
        class="msg-action-btn"
        size="small"
        text
        title="从本次对话提取提示词"
        :disabled="loading"
        @click="emit('extract-prompt', msg)"
      >
        <el-icon><MagicStick /></el-icon>
      </el-button>
      <el-button
        class="msg-action-btn"
        size="small"
        text
        title="重试"
        :loading="retryingMsg === msg"
        :disabled="!canRetry || loading"
        @click="emit('retry', msg)"
      >
        <el-icon v-if="retryingMsg !== msg"><RefreshRight /></el-icon>
        <span v-if="retryingMsg !== msg" class="msg-action-text">重试</span>
      </el-button>
    </div>
  </div>

  <!-- 工具调用 -->
  <div v-else-if="msg.role === 'tool_call'" class="tool-call-block">
    <el-icon><Operation /></el-icon>
    <span>{{ msg.content }}</span>
  </div>
</template>

<script setup lang="ts">
/**
 * 单条聊天消息渲染组件。
 * 根据消息角色（thinking / user / assistant / tool_call）渲染不同样式。
 * 气泡、思考块、Markdown 等公共样式统一在 styles/chat-global.css 中维护。
 */
import { ArrowRight, CopyDocument, MagicStick, Operation, RefreshRight } from '@element-plus/icons-vue'
import ChatFileCard from './ChatFileCard.vue'
import type { ChatMessage } from '../composables/useChatHistory'

defineProps<{
  /** 消息对象 */
  msg: ChatMessage
  /** 是否可以重试 */
  canRetry: boolean
  /** 是否正在加载（禁用重试按钮） */
  loading: boolean
  /** 当前正在重试的消息引用 */
  retryingMsg: ChatMessage | null
  /** 获取缓存的 HTML 渲染结果 */
  getCachedHtml: (msg: ChatMessage) => string
  /** SQL 高亮函数 */
  highlightSql: (text: string) => string
}>()

const emit = defineEmits<{
  /** 切换思考块折叠状态 */
  (e: 'toggle-thinking', msg: ChatMessage): void
  /** 复制消息 */
  (e: 'copy', msg: ChatMessage): void
  /** 重试消息 */
  (e: 'retry', msg: ChatMessage): void
  /** 从本次对话提取可复用提示词 */
  (e: 'extract-prompt', msg: ChatMessage): void
}>()
</script>

<style scoped>
/* ========== AI 消息操作栏（复制/重试/提取提示词） ========== */
.msg-action-bar {
  display: flex;
  align-items: center;
  gap: 2px;
  height: 26px;
  margin-top: 4px;
  margin-left: -6px;
  opacity: 0;
  transition: opacity 0.15s ease;
}

.chat-bubble.assistant:hover .msg-action-bar,
.chat-bubble.assistant:focus-within .msg-action-bar {
  opacity: 1;
}

/* 覆盖 Element Plus 相邻按钮默认的 margin-left: 12px */
.msg-action-bar .msg-action-btn {
  font-size: 12px !important;
  color: var(--text-tertiary);
  padding: 2px 6px !important;
  margin-left: 0;
  height: 24px;
}

.msg-action-btn:hover {
  color: var(--accent-color);
}

.msg-action-btn.is-disabled {
  opacity: 0.4;
}

.msg-action-text {
  margin-left: 2px;
}

@media (hover: none) {
  .msg-action-bar {
    opacity: 1;
  }
}

@media (prefers-reduced-motion: reduce) {
  .msg-action-bar {
    transition: none;
  }
}

/* ========== 思考过程折叠箭头 ========== */
.thinking-arrow {
  font-size: 12px;
  transition: transform 0.15s ease;
}

.thinking-arrow.expanded {
  transform: rotate(90deg);
}

.thinking-toggle {
  margin-left: auto;
  font-size: 12px;
  font-weight: 400;
  color: var(--text-tertiary);
}

/* ========== SQL 代码块 ========== */
.sql-pre {
  margin: 0;
  padding: 12px 14px;
  overflow: auto;
  font-family: 'Consolas', 'Monaco', 'Courier New', monospace;
  font-size: 13px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-all;
  background: #1e1e1e;
  color: #d4d4d4;
  border-radius: 10px;
  border: 1px solid var(--border-primary);
}

.sql-pre::-webkit-scrollbar {
  height: 6px;
}

.sql-pre::-webkit-scrollbar-thumb {
  background: #505050;
  border-radius: 3px;
}
</style>
