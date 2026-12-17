<template>
  <div ref="containerRef" class="chat-messages">
    <!-- 加载更早消息的按钮 -->
    <button v-if="hiddenMsgCount > 0" type="button" class="load-more-msgs" @click="emit('show-all')">
      加载更早的 {{ hiddenMsgCount }} 条消息
    </button>

    <!-- 历史消息列表 -->
    <ChatMessageItem
      v-for="(msg, vIdx) in visibleMessages.msgs"
      :key="'h' + (visibleMessages.offset + vIdx)"
      :msg="msg"
      :can-retry="canRetry(msg)"
      :loading="loading"
      :retrying-msg="retryingMsg"
      :get-cached-html="getCachedHtml"
      :highlight-sql="highlightSql"
      @toggle-thinking="emit('toggle-thinking', $event)"
      @copy="emit('copy', $event)"
      @retry="emit('retry', $event)"
      @extract-prompt="emit('extract-prompt', $event)"
    />

    <!-- 实时思考过程（流式中） -->
    <div v-if="thinkingText && loading" class="thinking-block">
      <div class="thinking-label">
        <span class="thinking-dots" aria-hidden="true"><i></i><i></i><i></i></span>
        <span>思考中</span>
      </div>
      <div
        ref="liveThinkingRef"
        class="thinking-content markdown-body"
        v-html="thinkingHtml"
        @scroll.passive="handleLiveThinkingScroll"
      ></div>
    </div>

    <!-- 流式输出中 -->
    <div v-if="streamingContent" class="chat-bubble assistant">
      <div class="bubble-content markdown-body" v-html="streamingHtml"></div>
    </div>

    <!-- 危险SQL确认后的流式输出 -->
    <div v-if="streamingExecContent" class="chat-bubble assistant">
      <div class="bubble-content markdown-body" v-html="streamingExecHtml"></div>
    </div>

    <div v-if="loading" class="ai-typing" role="status" aria-label="AI 正在回复">
      <span></span><span></span><span></span>
    </div>
  </div>
</template>

<script setup lang="ts">
/**
 * 聊天消息列表组件。
 * 渲染历史消息、实时思考过程、流式输出内容。
 */
import { ref, watch } from 'vue'
import ChatMessageItem from './ChatMessageItem.vue'
import type { ChatMessage } from '../composables/useChatHistory'

const props = defineProps<{
  /** 可见消息窗口（包含 msgs 数组和 offset 偏移量） */
  visibleMessages: { msgs: ChatMessage[]; offset: number }
  /** 被隐藏的更早消息数 */
  hiddenMsgCount: number
  /** 是否正在加载 */
  loading: boolean
  /** 实时思考文本 */
  thinkingText: string
  /** 思考文本渲染后的 HTML */
  thinkingHtml: string
  /** 流式输出内容 */
  streamingContent: string
  /** 流式输出渲染后的 HTML */
  streamingHtml: string
  /** 确认后的流式执行内容 */
  streamingExecContent: string
  /** 确认后的流式执行内容渲染后的 HTML */
  streamingExecHtml: string
  /** 当前正在重试的消息引用 */
  retryingMsg: ChatMessage | null
  /** 判断消息是否可重试 */
  canRetry: (msg: ChatMessage) => boolean
  /** 获取缓存的 HTML 渲染结果 */
  getCachedHtml: (msg: ChatMessage) => string
  /** SQL 高亮函数 */
  highlightSql: (text: string) => string
}>()

const emit = defineEmits<{
  /** 展开全部历史消息 */
  (e: 'show-all'): void
  /** 切换思考块折叠状态 */
  (e: 'toggle-thinking', msg: ChatMessage): void
  /** 复制消息 */
  (e: 'copy', msg: ChatMessage): void
  /** 重试消息 */
  (e: 'retry', msg: ChatMessage): void
  /** 从本次对话提取可复用提示词 */
  (e: 'extract-prompt', msg: ChatMessage): void
}>()

/** 容器元素引用（父组件通过 ref 访问用于滚动控制） */
const containerRef = ref<HTMLElement | null>(null)

/**
 * 实时思考区贴底控制：
 * 思考区有自身最大高度与内部滚动条（.thinking-content max-height: 400px; overflow-y: auto），
 * 内容增长时需独立自动置底；用户主动上滚后暂停，拖回最下方时恢复。
 */
const liveThinkingRef = ref<HTMLElement | null>(null)
let liveThinkingStick = true
let lastThinkingScrollTop = 0
let lastThinkingScrollHeight = 0

function handleLiveThinkingScroll(): void {
  const el = liveThinkingRef.value
  if (!el) return
  const top = el.scrollTop
  const height = el.scrollHeight
  const scrolledUp = top < lastThinkingScrollTop
  const layoutShrank = height < lastThinkingScrollHeight
  lastThinkingScrollTop = top
  lastThinkingScrollHeight = height

  if (scrolledUp && !layoutShrank) {
    liveThinkingStick = false
  } else if (height - top - el.clientHeight < 16) {
    liveThinkingStick = true
  }
}

function followLiveThinkingBottom(): void {
  if (!liveThinkingStick) return
  const el = liveThinkingRef.value
  if (!el) return
  el.scrollTop = el.scrollHeight
}

// 思考内容按节流策略渲染后才写入 DOM，post flush 时 DOM 已更新，可直接置底
watch(() => props.thinkingHtml, () => { followLiveThinkingBottom() }, { flush: 'post' })

// 新一轮思考开始或思考结束（清空）时重置贴底状态，避免上一轮用户上滚影响下一轮
watch(() => props.thinkingText, (text) => {
  if (!text) {
    liveThinkingStick = true
    lastThinkingScrollTop = 0
    lastThinkingScrollHeight = 0
  }
})

defineExpose({ containerRef })
</script>

<style scoped>
.chat-messages {
  flex: 1;
  min-height: 0;
  margin-top: 12px;
  overflow-y: auto;
  overflow-x: hidden;
  display: flex;
  flex-direction: column;
  gap: 20px;
  padding: 24px 20px 16px;
  box-sizing: border-box;
  background: var(--bg-primary);
  border: 1px solid var(--border-primary);
  border-radius: 16px;
  box-shadow: 0 2px 12px rgba(0, 0, 0, 0.05);
  scrollbar-width: thin;
  scrollbar-color: var(--scrollbar-thumb) transparent;
}

.chat-messages::-webkit-scrollbar {
  width: 6px;
}

.chat-messages::-webkit-scrollbar-track {
  background: transparent;
}

.chat-messages::-webkit-scrollbar-thumb {
  background: var(--scrollbar-thumb);
  border-radius: 3px;
}

.chat-messages::-webkit-scrollbar-thumb:hover {
  background: var(--scrollbar-thumb-hover);
}

/* 流式思考中的呼吸点 */
.thinking-dots {
  display: inline-flex;
  align-items: center;
  gap: 3px;
}

.thinking-dots i {
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: var(--text-tertiary);
  animation: thinking-bounce 1.2s ease-in-out infinite;
}

.thinking-dots i:nth-child(2) {
  animation-delay: 0.15s;
}

.thinking-dots i:nth-child(3) {
  animation-delay: 0.3s;
}

@keyframes thinking-bounce {
  0%, 60%, 100% {
    opacity: 0.35;
    transform: translateY(0);
  }

  30% {
    opacity: 1;
    transform: translateY(-2px);
  }
}

/* 回复生成中的三点指示 */
.ai-typing {
  align-self: flex-start;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px;
}

.ai-typing span {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--text-tertiary);
  animation: typing-bounce 1.2s ease-in-out infinite;
}

.ai-typing span:nth-child(2) {
  animation-delay: 0.15s;
}

.ai-typing span:nth-child(3) {
  animation-delay: 0.3s;
}

@keyframes typing-bounce {
  0%, 60%, 100% {
    opacity: 0.35;
    transform: translateY(0);
  }

  30% {
    opacity: 1;
    transform: translateY(-3px);
  }
}

@media (prefers-reduced-motion: reduce) {
  .thinking-dots i,
  .ai-typing span {
    animation: none;
    opacity: 0.6;
  }
}
</style>
