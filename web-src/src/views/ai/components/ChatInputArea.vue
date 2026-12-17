<template>
  <div class="input-area">
    <!-- 输入卡片：上下文选择行 + 附件行 + 输入框 + 底栏（工具 / 发送） -->
    <div class="composer-card"
      :class="{ 'drop-active': isDraggingFiles }"
      @dragenter="handleDragEnter"
      @dragover="handleDragOver"
      @dragleave="handleDragLeave"
      @drop="handleDrop"
    >
      <!-- 拖放提示遮罩：文件拖到输入框内即视为上传 -->
      <div v-if="isDraggingFiles" class="drop-mask">
        <el-icon><Upload /></el-icon>
        <span>松开鼠标上传文件</span>
      </div>

      <!-- Schema / 表 / 模型 选择器：紧凑单行，占位符即字段名 -->
      <div class="table-selector-row">
        <!-- Schema 选择器 -->
        <div class="table-selector-container schema-col" v-if="shouldShowSchemaSelector">
          <el-tree-select
            v-model="schemasRef"
            :data="processedConnList"
            :props="treeSelectProps"
            :placeholder="schemasLoading ? '数据库 / Schema 加载中…' : '数据库 / Schema'"
            class="modern-tree-select"
            size="small"
            @change="emit('schema-change')"
            filterable
            multiple
            :check-on-click-node="true"
            collapse-tags
            collapse-tags-tooltip
          />
        </div>

        <!-- 表选择器 -->
        <div class="table-selector-container table-col">
          <el-select
            v-model="tablesRef"
            multiple
            filterable
            size="small"
            :placeholder="tablesLoading ? '相关表加载中…' : '相关表'"
            class="modern-select"
          >
            <template #tag="{ data, deleteTag, selectDisabled }">
              <el-tag
                v-for="item in data.slice(0, 2)"
                :key="item.value"
                :closable="!selectDisabled && !item.isDisabled"
                @close="deleteTag($event, item)"
                size="small"
                disable-transitions
              >
                <el-tooltip :content="getTableComment(item.currentLabel)" :disabled="!getTableComment(item.currentLabel)" placement="top">
                  <span>{{ item.currentLabel }}</span>
                </el-tooltip>
              </el-tag>
              <el-tooltip v-if="data.length > 2" placement="bottom">
                <template #content>
                  <div v-for="item in data.slice(2)" :key="'c-' + item.value" style="line-height: 2;">
                    {{ item.currentLabel }}<span v-if="getTableComment(item.currentLabel)" style="color: var(--text-secondary); margin-left: 6px;">{{ getTableComment(item.currentLabel) }}</span>
                  </div>
                </template>
                <el-tag size="small" type="info" disable-transitions>+ {{ data.length - 2 }}</el-tag>
              </el-tooltip>
            </template>
            <el-option v-for="table in tableList" :key="table.name + (table.schema || '')"
              :label="table.label || table.name"
              :value="table.label || table.name">
              <div class="table-option-content">
                <span class="table-option-name">{{ table.name }}</span>
                <span v-if="table.comment" class="table-option-comment">{{ table.comment }}</span>
                <span v-if="table.schema && selectedSchemas.length > 1" class="table-option-schema">{{ table.schema }}</span>
              </div>
            </el-option>
          </el-select>
        </div>

        <!-- AI 模型选择器 -->
        <div class="table-selector-container model-selector-container">
          <el-select v-model="modelRef" filterable size="small" placeholder="AI 模型" class="modern-select">
            <el-option v-for="model in aiModelList" :key="model.id"
              :label="model.model"
              :value="model.id">
              <div class="model-option-content">
                <span class="model-option-name">{{ model.model }}</span>
                <!-- 能力徽标：图片/视频输入能力（上传对应类型文件的前置条件） -->
                <span v-if="hasCapability(model, 'vision')" class="model-cap-badge" title="支持图片输入">图片</span>
                <span v-if="hasCapability(model, 'video')" class="model-cap-badge video" title="支持视频输入">视频</span>
              </div>
            </el-option>
          </el-select>
        </div>
      </div>

      <!-- 待发送文件卡片（上传进度/失败重试/移除；发送后进入聊天历史） -->
      <div v-if="attachments.length > 0" class="attachment-row">
        <ChatFileCard
          v-for="file in attachments"
          :key="file.localId"
          :file="file"
          mode="pending"
          @remove="emit('remove-attachment', $event)"
          @retry="emit('retry-attachment', $event)"
        />
      </div>

      <!-- 输入框：键入 @ 从当前已选 Schema 下全部表中搜索，已选中的表带「已选」标识 -->
      <el-mention
        ref="inputRef"
        v-model="questionRef"
        type="textarea"
        :autosize="{ minRows: 3, maxRows: 6 }"
        placeholder="描述你的需求：查询 / 分析 / 生成 SQL / 导出 / 导入，@ 引用表，可拖入文件（Ctrl+Enter 发送）"
        :disabled="loading"
        :options="mentionOptions"
        :filter-option="false"
        :loading="tablesLoading"
        popper-class="chat-mention-popper"
        class="question-input"
        @search="handleMentionSearch"
        @select="handleMentionSelect"
        @keydown="handleInputKeydown"
      >
        <template #header>
          <div class="mention-scope-hint" :title="mentionScopeText">{{ mentionScopeText }}</div>
        </template>
        <template #label="{ item }">
          <div class="mention-option-content">
            <!-- 表名与表注释共用同一提示：受控显示，滚动列表时立即收起，避免提示跟随滚动残留 -->
            <el-tooltip
              :content="item.comment"
              :disabled="!item.comment"
              :visible="mentionTipVisible && mentionTipKey === item.value"
              placement="top"
              popper-class="chat-mention-comment-tooltip"
            >
              <div class="mention-option-main" @mouseenter="openMentionTip(item)" @mouseleave="closeMentionTip(item)">
                <span class="mention-option-name">{{ item.name }}</span>
                <span v-if="item.comment" class="mention-option-comment">{{ item.comment }}</span>
              </div>
            </el-tooltip>
            <span v-if="item.selected" class="mention-option-selected">已选</span>
            <span v-if="item.schema && item.value !== item.name" class="mention-option-schema">{{ item.schema }}</span>
          </div>
        </template>
        <template #loading>
          <span>表列表加载中…</span>
        </template>
      </el-mention>

      <!-- 底栏：左侧工具按钮（由父组件插槽提供），右侧发送/停止 -->
      <div class="composer-footer">
        <div class="composer-tools">
          <slot name="toolbar" />
        </div>
        <el-button
          v-if="loading"
          type="danger"
          @click="emit('stop')"
          class="action-btn stop-btn"
          circle
          title="停止生成"
        >
          <el-icon><VideoPause /></el-icon>
        </el-button>
        <el-button
          v-else
          type="primary"
          :disabled="!question.trim() && !hasUploadedFile"
          @click="emit('send')"
          class="action-btn send-btn"
          circle
          title="发送（Ctrl+Enter）"
        >
          <el-icon><Promotion /></el-icon>
        </el-button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
/**
 * 聊天输入区域组件。
 * 包含：卡片式输入区（上下文选择行、附件行、输入框、工具栏插槽、发送/停止按钮）。
 * 工具栏（文件上传、提示词、语音、模式入口等）由父组件通过具名插槽 "toolbar" 提供，位于输入卡片底栏。
 */
import { computed, nextTick, onBeforeUnmount, ref } from 'vue'
import { Promotion, Upload, VideoPause } from '@element-plus/icons-vue'
import ChatFileCard from './ChatFileCard.vue'
import type { FileAttachmentItem } from '../utils/uploadState'
import { buildMentionOptions, filterMentionOptions } from '../utils/mentionSearch'

const props = defineProps<{
  /** 输入框内容 */
  question: string
  /** 是否正在加载 */
  loading: boolean
  /** 是否有已上传文件（可发送） */
  hasUploadedFile: boolean
  /** 待发送文件队列（上传中/失败项也在其中） */
  attachments: FileAttachmentItem[]
  /** 选中的 schema 列表 */
  selectedSchemas: string[]
  /** 选中的表列表 */
  selectedTables: string[]
  /** 选中的 AI 模型 ID */
  selectedModel: string
  /** 处理后的连接列表（树结构） */
  processedConnList: any[]
  /** 是否显示 schema 选择器 */
  shouldShowSchemaSelector: boolean
  /** schema 是否加载中 */
  schemasLoading: boolean
  /** 表列表 */
  tableList: { name: string; comment?: string; schema?: string; label?: string }[]
  /** 表是否加载中 */
  tablesLoading: boolean
  /** AI 模型列表（含生效能力集合，用于图片/视频能力徽标） */
  aiModelList: { id: string; model: string; capabilities?: string[] | null }[]
  /** 获取表注释 */
  getTableComment: (value: string) => string
}>()

const emit = defineEmits<{
  /** 更新输入框内容 */
  (e: 'update:question', val: string): void
  /** 更新选中的 schema 列表 */
  (e: 'update:selected-schemas', val: string[]): void
  /** 更新选中的表列表 */
  (e: 'update:selected-tables', val: string[]): void
  /** 更新选中的 AI 模型 ID */
  (e: 'update:selected-model', val: string): void
  /** schema 变化 */
  (e: 'schema-change'): void
  /** 发送消息 */
  (e: 'send'): void
  /** 停止生成 */
  (e: 'stop'): void
  /** 移除待发送文件 */
  (e: 'remove-attachment', file: FileAttachmentItem): void
  /** 重试上传失败的文件 */
  (e: 'retry-attachment', file: FileAttachmentItem): void
  /** 拖放文件到输入框（与「上传文件」按钮同一上传链路） */
  (e: 'files-dropped', files: File[]): void
}>()

/** 模型是否具备指定能力（vision/video） */
function hasCapability(model: { capabilities?: string[] | null }, capability: string): boolean {
  return (model.capabilities || []).includes(capability)
}

/** 输入框引用（ElMention）：供父组件聚焦 */
const inputRef = ref<any>(null)
function focus(): void {
  const elInput = inputRef.value?.input ?? inputRef.value
  elInput?.focus?.()
}
defineExpose({ focus })

// ── 拖放上传：文件拖到输入框内即视为上传 ──
/** 是否为文件拖拽（拖选文本框内文字时不触发上传提示） */
const isDraggingFiles = ref(false)
/** 进入/离开计数：输入框内子元素会导致 dragenter/dragleave 频繁成对触发 */
let dragDepth = 0

function hasFilePayload(e: DragEvent): boolean {
  return Array.from(e.dataTransfer?.types || []).includes('Files')
}

function handleDragEnter(e: DragEvent): void {
  if (!hasFilePayload(e)) return
  // 仅在拖入文件时接管默认行为，保留输入框内拖选文字的正常交互
  e.preventDefault()
  dragDepth++
  isDraggingFiles.value = true
}

function handleDragOver(e: DragEvent): void {
  if (!hasFilePayload(e)) return
  e.preventDefault()
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy'
}

function handleDragLeave(): void {
  if (!isDraggingFiles.value) return
  dragDepth = Math.max(0, dragDepth - 1)
  if (dragDepth === 0) isDraggingFiles.value = false
}

function handleDrop(e: DragEvent): void {
  const files = Array.from(e.dataTransfer?.files || [])
  if (files.length === 0) return
  e.preventDefault()
  dragDepth = 0
  isDraggingFiles.value = false
  emit('files-dropped', files)
}

const questionRef = computed({
  get: () => props.question,
  set: (v: string) => emit('update:question', v),
})

// ── @ 引用表：始终从当前已选 Schema 下的全部表中搜索，已选中的表带标识 ──
/** 当前 @ 搜索词（由 ElMention 的 search 事件给出） */
const mentionPattern = ref('')
/** 全部候选表（附带 selected 标识） */
const mentionSourceOptions = computed(() =>
  buildMentionOptions(props.tableList, props.selectedTables),
)
/** 按搜索词模糊过滤并按相关度排序后的候选项 */
const mentionOptions = computed(() => filterMentionOptions(mentionSourceOptions.value, mentionPattern.value))

/** 当前已选 Schema 名（selectedSchemas 元素形如 connId::schema） */
const mentionSchemaNames = computed(() =>
  props.selectedSchemas
    .map((value) => {
      const index = value.indexOf('::')
      return index >= 0 ? value.slice(index + 2) : value
    })
    .filter((name) => !!name),
)

/** 弹层顶部范围提示：展示实际 Schema 名与表数量 */
const mentionScopeText = computed(() => {
  const names = mentionSchemaNames.value
  const scope = names.length > 0 ? `${names.join('、')} 下的全部表` : '全部表'
  const count = props.tableList.length > 0 ? `（共 ${props.tableList.length} 张）` : ''
  return `搜索 ${scope}${count}`
})

function handleMentionSearch(pattern: string): void {
  mentionPattern.value = pattern || ''
  hideMentionTip()
}

/** 从 @ 弹层选中表：同步加入已选表，随 tableContext 一起发送给后端；已选表再次选择时只插入文本，不重复加入 */
function handleMentionSelect(option: { value?: string }): void {
  hideMentionTip()
  const value = option?.value
  if (!value || props.selectedTables.includes(value)) return
  emit('update:selected-tables', [...props.selectedTables, value])
}

// ── 表注释提示：受控显隐，滚动任意容器时立即收起，避免提示随列表滚动而残留 ──
const mentionTipVisible = ref(false)
const mentionTipKey = ref('')

function openMentionTip(item: { value?: string; comment?: string }): void {
  if (!item?.comment || !item.value) {
    hideMentionTip()
    return
  }
  mentionTipKey.value = item.value
  mentionTipVisible.value = true
  // 捕获阶段监听滚动（含弹出层内部滚动条），滚动时立即收起提示
  window.addEventListener('scroll', hideMentionTip, true)
}

function closeMentionTip(item?: { value?: string }): void {
  // 仅当离开的正是当前提示项时收起，避免快速切换表时旧项的 mouseleave 误关新提示
  if (item?.value && item.value !== mentionTipKey.value) return
  hideMentionTip()
}

function hideMentionTip(): void {
  mentionTipVisible.value = false
  mentionTipKey.value = ''
  window.removeEventListener('scroll', hideMentionTip, true)
}

onBeforeUnmount(() => {
  window.removeEventListener('scroll', hideMentionTip, true)
})

/**
 * 输入框键盘事件：Ctrl+Enter 发送。
 * 下拉层打开时 ElMention 会把 Enter 当作“选中当前项”，需先拦截其内置处理，
 * 保证 Ctrl+Enter 始终只触发发送。
 */
function handleInputKeydown(e: KeyboardEvent): void {
  if (mentionTipVisible.value) hideMentionTip()
  if (e.isComposing) return
  if (!e.ctrlKey || e.key !== 'Enter') return
  e.preventDefault()
  e.stopImmediatePropagation()
  emit('send')
  // 发送成功后输入框会被清空，推迟到父组件更新完成再收起仍停留在旧位置的下拉层
  nextTick(() => {
    if (!props.question) closeMentionDropdown()
  })
}

/** 收起 @ 下拉层：先失焦触发关闭，再恢复焦点，避免发送后弹层残留 */
function closeMentionDropdown(): void {
  const inst = inputRef.value
  if (!inst?.dropdownVisible) return
  const elInput = inst.input
  elInput?.blur?.()
  nextTick(() => { elInput?.focus?.() })
}

/** el-tree-select 的 props 配置（value 非 TreeOptionProps 标准字段，需 as any） */
const treeSelectProps = { label: 'label', value: 'value', children: 'children', disabled: 'disabled' } as any

const schemasRef = computed({
  get: () => props.selectedSchemas,
  set: (v: string[]) => emit('update:selected-schemas', v),
})

const tablesRef = computed({
  get: () => props.selectedTables,
  set: (v: string[]) => emit('update:selected-tables', v),
})

const modelRef = computed({
  get: () => props.selectedModel,
  set: (v: string) => emit('update:selected-model', v),
})
</script>

<style scoped>
/* ========== 输入区外壳 ========== */
.input-area {
  flex-shrink: 0;
  width: 100%;
  padding: 8px 0 14px;
  background: transparent;
  box-sizing: border-box;
}

/* ========== 输入卡片：选择器行 / 附件 / 输入框 / 底栏 ========== */
.composer-card {
  position: relative;
  display: flex;
  flex-direction: column;
  border: 1px solid var(--border-primary);
  border-radius: 14px;
  background: var(--bg-primary);
  transition: border-color 0.2s ease, box-shadow 0.2s ease;
  box-sizing: border-box;
}

.composer-card:hover {
  border-color: var(--border-secondary);
}

.composer-card:focus-within {
  border-color: var(--accent-color);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent-color) 12%, transparent);
}

/* ========== 选择器行：紧凑单行，占位符即字段名 ========== */
.table-selector-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  padding: 8px 10px;
  border-bottom: 1px solid var(--border-primary);
  flex-shrink: 0;
}

.table-selector-container {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.table-selector-row .table-selector-container.schema-col {
  flex: 0 0 21%;
}

.table-selector-row .table-selector-container.table-col {
  flex: 1 1 auto;
}

.table-selector-row .table-selector-container.model-selector-container {
  flex: 0 0 19%;
}

.modern-tree-select,
.modern-select {
  width: 100%;
  margin: 0;
}

/* 紧凑触发器：胶囊、极浅底色，亮暗主题统一走变量 */
.table-selector-row :deep(.el-select__wrapper) {
  min-height: 26px;
  padding: 1px 10px;
  border-radius: 999px;
  background: var(--bg-secondary);
  box-shadow: 0 0 0 1px var(--border-primary) inset;
  transition: box-shadow 0.2s ease, background-color 0.2s ease;
}

.table-selector-row :deep(.el-select__wrapper:hover) {
  box-shadow: 0 0 0 1px var(--border-secondary) inset;
}

.table-selector-row :deep(.el-select__wrapper.is-focused) {
  background: var(--bg-primary);
  box-shadow: 0 0 0 1px var(--accent-color) inset;
}

.table-selector-row :deep(.el-select__placeholder) {
  font-size: 12.5px;
  color: var(--text-primary);
}

.table-selector-row :deep(.el-select__placeholder.is-transparent) {
  color: var(--text-secondary);
}

.table-selector-row :deep(.el-tag) {
  height: 20px;
  font-size: 12px;
}

/* ========== 待发送文件卡片（位于输入卡片内部上方） ========== */
.attachment-row {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  padding: 8px 12px 0;
  max-height: 132px;
  overflow-y: auto;
  flex-shrink: 0;
}

.attachment-row::-webkit-scrollbar {
  width: 4px;
}

.attachment-row::-webkit-scrollbar-thumb {
  background: var(--border-secondary);
  border-radius: 2px;
}

/* 拖放上传：卡片悬停态与提示遮罩 */
.composer-card.drop-active {
  border-style: dashed;
  border-color: var(--accent-color);
  background: color-mix(in srgb, var(--accent-color) 4%, var(--bg-primary));
}

.drop-mask {
  position: absolute;
  inset: 0;
  z-index: 2;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  border-radius: 13px;
  background: color-mix(in srgb, var(--accent-color) 8%, transparent);
  color: var(--accent-color);
  font-size: 13px;
  font-weight: 600;
  pointer-events: none;
}

.drop-mask :deep(.el-icon) {
  font-size: 16px;
}

/* ========== 输入框（ElMention 内部仍是 ElInput，class 落在内层根元素上） ========== */
.composer-card :deep(.el-mention .el-textarea__inner) {
  border: none;
  border-radius: 0;
  background: transparent;
  box-shadow: none;
  transition: none;
  font-size: 14px;
  line-height: 1.65;
  padding: 10px 14px 4px;
  resize: none;
  color: var(--text-primary);
}

.composer-card :deep(.el-mention .el-textarea__inner::placeholder) {
  color: var(--text-tertiary);
}

.composer-card :deep(.el-mention .el-textarea__inner:hover),
.composer-card :deep(.el-mention .el-textarea__inner:focus) {
  border: none;
  box-shadow: none;
  outline: none;
}

/* ========== 输入卡片底栏：工具按钮 + 发送/停止 ========== */
.composer-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 4px 10px 8px 12px;
}

.composer-tools {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 2px;
}

.action-btn {
  flex-shrink: 0;
  width: 36px;
  height: 36px;
  transition: background-color 0.2s ease, box-shadow 0.2s ease;
}

.action-btn :deep(.el-icon) {
  font-size: 16px;
}

.send-btn:hover:not(:disabled) {
  box-shadow: 0 2px 8px color-mix(in srgb, var(--accent-color) 35%, transparent);
}

.send-btn:disabled {
  opacity: 0.45;
}

.stop-btn {
  animation: stopPulse 1.5s ease-in-out infinite;
}

@keyframes stopPulse {
  0%, 100% { opacity: 1; }
  50% { opacity: 0.72; }
}

@media (prefers-reduced-motion: reduce) {
  .stop-btn {
    animation: none;
  }
}

/* ========== 下拉选项样式 ========== */
.table-option-content {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 2px 0;
  width: 100%;
}

.table-option-name {
  font-weight: 600;
  color: var(--text-primary);
  font-size: 13px;
  flex-shrink: 0;
}

.table-option-comment {
  font-size: 12px;
  color: var(--text-tertiary);
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.table-option-comment::before {
  content: '\2014 ';
  color: var(--text-placeholder);
}

.table-option-schema {
  font-size: 11px;
  color: var(--accent-color);
  background: var(--bg-active);
  padding: 1px 6px;
  border-radius: 4px;
  font-weight: 500;
  flex-shrink: 0;
}

.model-option-content {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
}

.model-option-name {
  font-weight: 600;
  color: var(--text-primary);
  font-size: 13px;
}

/* 模型能力徽标（图片/视频输入） */
.model-cap-badge {
  font-size: 10px;
  line-height: 1;
  padding: 2px 5px;
  border-radius: 4px;
  background: var(--bg-active);
  color: var(--accent-color);
  flex-shrink: 0;
}

.model-cap-badge.video {
  background: color-mix(in srgb, var(--success-color) 14%, transparent);
  color: var(--success-color);
}

/* ========== @ 引用表下拉层（popper 挂到 body，用 :global + popper-class 限定） ========== */
:global(.chat-mention-popper.el-popper) {
  background: var(--bg-primary);
  border-color: var(--border-primary);
  box-shadow: 0 6px 20px rgba(0, 0, 0, 0.14);
}

:global(.chat-mention-popper.el-popper .el-popper__arrow::before) {
  background: var(--bg-primary);
  border-color: var(--border-primary);
}

:global(.chat-mention-popper .el-mention-dropdown) {
  --el-mention-font-size: 13px;
  --el-mention-option-color: var(--text-primary);
  --el-mention-option-hover-background: var(--bg-hover);
  --el-mention-option-selected-color: var(--accent-color);
  --el-mention-option-loading-color: var(--text-secondary);
  --el-mention-max-height: 180px;
  --el-mention-option-min-width: 220px;
  min-width: 220px;
  max-width: 360px;
}

:global(.chat-mention-popper .el-mention-dropdown__item) {
  display: flex;
  align-items: center;
  height: auto;
  min-height: 34px;
  line-height: 1.4;
  padding: 6px 12px;
}

:global(.chat-mention-popper .mention-scope-hint) {
  font-size: 12px;
  color: var(--text-tertiary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

:global(.chat-mention-comment-tooltip) {
  max-width: 320px;
  line-height: 1.5;
  white-space: normal;
  word-break: break-word;
}

:global(.chat-mention-popper .mention-option-content) {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  min-width: 0;
}

:global(.chat-mention-popper .mention-option-main) {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 1;
  min-width: 0;
}

:global(.chat-mention-popper .mention-option-name) {
  font-weight: 600;
  color: var(--text-primary);
  font-size: 13px;
  flex-shrink: 0;
}

:global(.chat-mention-popper .mention-option-comment) {
  font-size: 12px;
  color: var(--text-tertiary);
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

:global(.chat-mention-popper .mention-option-comment::before) {
  content: '\2014 ';
  color: var(--text-placeholder);
}

:global(.chat-mention-popper .mention-option-selected) {
  font-size: 11px;
  line-height: 1;
  padding: 2px 5px;
  border-radius: 4px;
  background: color-mix(in srgb, var(--success-color) 14%, transparent);
  color: var(--success-color);
  flex-shrink: 0;
}

:global(.chat-mention-popper .mention-option-schema) {
  font-size: 11px;
  color: var(--accent-color);
  background: var(--bg-active);
  padding: 1px 6px;
  border-radius: 4px;
  font-weight: 500;
  flex-shrink: 0;
}

@media (max-width: 768px) {
  .input-area {
    padding: 6px 0 10px;
  }

  .table-selector-row {
    gap: 6px;
    padding: 8px;
  }

  .table-selector-row .table-selector-container.schema-col {
    flex: 1 1 calc(50% - 3px);
  }

  .table-selector-row .table-selector-container.model-selector-container {
    flex: 1 1 calc(50% - 3px);
  }

  .table-selector-row .table-selector-container.table-col {
    flex: 1 1 100%;
  }
}
</style>
