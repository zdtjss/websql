<template>
  <div class="input-area">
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

    <!-- 输入卡片：附件行 + 输入框 + 底栏（工具 / 发送） -->
    <div class="textarea-wrapper"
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
      <el-input
        v-model="questionRef"
        type="textarea"
        :autosize="{ minRows: 2, maxRows: 6 }"
        placeholder="描述你的需求：查询 / 分析 / 生成 SQL / 导出 / 导入，可拖入文件（Ctrl+Enter 发送）"
        :disabled="loading"
        @keydown.ctrl.enter="emit('send')"
        class="question-input"
      />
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
 * 包含：紧凑上下文选择器行（Schema / 表 / 模型）、输入卡片、工具栏插槽、发送/停止按钮。
 * 工具栏（文件上传、提示词、历史会话等）由父组件通过具名插槽 "toolbar" 提供，位于输入卡片底栏。
 */
import { computed, ref } from 'vue'
import { Promotion, Upload, VideoPause } from '@element-plus/icons-vue'
import ChatFileCard from './ChatFileCard.vue'
import type { FileAttachmentItem } from '../utils/uploadState'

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
  padding: 10px 20px 12px;
  background: var(--bg-secondary);
  border-top: 1px solid var(--border-primary);
  box-sizing: border-box;
}

/* ========== 选择器行：紧凑单行，占位符即字段名 ========== */
.table-selector-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 8px;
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

/* 紧凑触发器：细边框、圆角 8px，亮暗主题统一走变量 */
.table-selector-row :deep(.el-select__wrapper) {
  min-height: 26px;
  padding: 1px 8px;
  border-radius: 8px;
  background: var(--bg-primary);
  box-shadow: 0 0 0 1px var(--border-primary) inset;
  transition: box-shadow 0.2s ease;
}

.table-selector-row :deep(.el-select__wrapper:hover) {
  box-shadow: 0 0 0 1px var(--border-secondary) inset;
}

.table-selector-row :deep(.el-select__wrapper.is-focused) {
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
  padding: 10px 10px 0;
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

/* ========== 输入卡片 ========== */
.input-action-row {
  flex-shrink: 0;
}

.textarea-wrapper {
  position: relative;
  display: flex;
  flex-direction: column;
  border: 1px solid var(--border-primary);
  border-radius: 12px;
  background: var(--bg-primary);
  transition: border-color 0.2s ease, box-shadow 0.2s ease;
  box-sizing: border-box;
}

.textarea-wrapper:hover {
  border-color: var(--border-secondary);
}

.textarea-wrapper:focus-within {
  border-color: var(--accent-color);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent-color) 14%, transparent);
}

/* 拖放上传：悬停态与提示遮罩 */
.textarea-wrapper.drop-active {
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
  border-radius: 11px;
  background: color-mix(in srgb, var(--accent-color) 8%, transparent);
  color: var(--accent-color);
  font-size: 13px;
  font-weight: 600;
  pointer-events: none;
}

.drop-mask :deep(.el-icon) {
  font-size: 16px;
}

.question-input :deep(.el-textarea__inner) {
  border: none;
  border-radius: 12px;
  background: transparent;
  box-shadow: none;
  transition: all 0.25s ease;
  font-size: 14px;
  line-height: 1.6;
  padding: 10px 12px 4px;
  resize: none;
  color: var(--text-primary);
}

.question-input :deep(.el-textarea__inner::placeholder) {
  color: var(--text-tertiary);
}

.question-input :deep(.el-textarea__inner:hover),
.question-input :deep(.el-textarea__inner:focus) {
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
  padding: 4px 8px 8px 10px;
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
  width: 32px;
  height: 32px;
  transition: background-color 0.2s ease, box-shadow 0.2s ease;
}

.action-btn :deep(.el-icon) {
  font-size: 15px;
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
</style>
