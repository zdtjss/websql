<template>
  <div>
    <div class="ai-sql-panel-container">
      <div class="container">
        <!-- 会话历史消息 -->
        <div class="msg-list-wrapper">
          <ChatMessageList
            v-show="!showWelcome"
            ref="msgListRef"
            :visible-messages="chatHistory.visibleChatHistory.value"
            :hidden-msg-count="chatHistory.hiddenMsgCount.value"
            :loading="loading"
            :thinking-text="chatStream.thinkingText.value"
            :thinking-html="chatStream.thinkingHtml.value"
            :streaming-content="chatStream.streamingContent.value"
            :streaming-html="chatStream.streamingHtml.value"
            :streaming-exec-content="streamingExecContent"
            :streaming-exec-html="chatStream.streamingExecHtml.value"
            :retrying-msg="chatStream.retryingMsg.value"
            :can-retry="chatStream.canRetryMessage"
            :get-cached-html="mdRenderer.getCachedHtml"
            :highlight-sql="mdRenderer.highlightSql"
            @show-all="chatHistory.showAllHistory.value = true"
            @toggle-thinking="chatStream.toggleThinking"
            @copy="chatStream.copyMessage"
            @retry="chatStream.retryAssistantMessage"
            @extract-prompt="handleExtractPrompt"
          />
          <!-- 空态欢迎区：新会话/无消息时展示场景快捷入口 -->
          <ChatWelcome v-if="showWelcome" />
          <!-- 回复完成后的提示词沉淀建议：滑入、自动关闭、可手动关闭 -->
          <Transition name="prompt-suggestion-slide">
            <div v-if="promptSuggestionVisible" class="prompt-suggestion-anchor">
              <PromptExtractSuggestion
                @extract="handlePromptSuggestionExtract"
                @dismiss="handlePromptSuggestionDismiss"
              />
            </div>
          </Transition>
          <!-- 悬浮「回到底部」按钮：用户上滚离开底部时显示，AI 输出中带新消息红点 -->
          <Transition name="fade-up">
            <div v-if="showBackToBottom" class="back-to-bottom" title="回到底部并继续跟随" @click="scrollToBottom(true)">
              <span v-if="loading" class="new-msg-dot"></span>
              <el-icon :size="16"><Bottom /></el-icon>
            </div>
          </Transition>
        </div>

        <!-- 内联 SQL 确认区域 -->
        <SqlConfirmDialog
          v-model:visible="sqlConfirm.confirmVisible.value"
          :sql="sqlConfirm.confirmSQL.value"
          :operation-type="sqlConfirm.confirmOperationType.value"
          :risk-level="sqlConfirm.confirmRiskLevel.value"
          :description="sqlConfirm.confirmDescription.value"
          :table-name="sqlConfirm.confirmTableName.value"
          @confirm="sqlConfirm.handleConfirmExec"
          @cancel="sqlConfirm.handleConfirmCancel"
        />

        <!-- 多条 SQL 批量确认区域 -->
        <BatchSqlConfirmDialog
          :items="sqlConfirm.pendingSQLList.value"
          :select-all="sqlConfirm.selectAllChecked.value"
          :selected-count="sqlConfirm.selectedSQLCount.value"
          :highlight-sql="mdRenderer.highlightSql"
          @select-all="sqlConfirm.handleSelectAllChange"
          @confirm-selected="sqlConfirm.handleConfirmSelectedSQL"
          @cancel-all="sqlConfirm.handleCancelAllSQL"
        />

        <!-- 重试确认区域 -->
        <RetryConfirmDialog
          :visible="sqlConfirm.showRetryConfirm.value"
          :message="sqlConfirm.retryMessage.value"
          @continue="handleRetryContinue"
          @abort="sqlConfirm.showRetryConfirm.value = false"
        />

        <!-- 技能导出排队提示：排队中可一键降级为 Go 原生渲染 -->
        <Transition name="fade-up">
          <div v-if="queueWaiting" class="skill-queue-bar">
            <el-icon class="is-loading"><Loading /></el-icon>
            <span class="skill-queue-text">{{ queueBarText }}</span>
            <el-button
              size="small"
              text
              type="primary"
              :loading="degradeRequesting"
              title="跳过排队，使用内置导出快速生成文件（不支持自定义格式）"
              @click="handleSkillDegrade"
            >
              跳过排队，直接生成
            </el-button>
          </div>
        </Transition>

        <!-- 输入区域 -->
        <ChatInputArea
          v-model:question="question"
          v-model:selected-schemas="selectedSchemas"
          v-model:selected-tables="selectedTables"
          v-model:selected-model="selectedModel"
          :loading="loading"
          :has-uploaded-file="fileUpload.hasReady.value"
          :attachments="fileUpload.items.value"
          :processed-conn-list="processedConnList"
          :should-show-schema-selector="shouldShowSchemaSelector"
          :schemas-loading="schemasLoading"
          :table-list="tableList"
          :tables-loading="tablesLoading"
          :ai-model-list="aiModelList"
          :get-table-comment="getTableComment"
          @schema-change="handleSchemaChange"
          @send="handleSend"
          @stop="chatStream.stopGeneration"
          @remove-attachment="handleRemoveAttachment"
          @retry-attachment="handleRetryAttachment"
          @files-dropped="handleFilesDropped"
        >
          <template #toolbar>
            <div class="chat-toolbar">
              <!-- 文件上传（多文件；上传后以文件卡片形式展示在输入框上方，支持进度/重试/移除） -->
              <el-upload ref="excelUploadRef" :auto-upload="false" :show-file-list="false" :multiple="true"
                :accept="ACCEPT_ATTR" :on-change="handleFileChange" :disabled="fileUpload.uploading.value">
                <el-button class="toolbar-btn" size="small"
                  title="上传文件（Excel/CSV/文本/文档/图片/视频，可分析/结合数据库；图片/视频需模型具备对应能力）"
                  :loading="fileUpload.uploading.value">
                  <el-icon v-if="!fileUpload.uploading.value"><Upload /></el-icon>
                </el-button>
              </el-upload>
              <!-- 提示词 Popover -->
              <el-popover placement="top" :width="380" trigger="click" v-model:visible="promptPopoverVisible"
                @show="loadPrompts()">
                <div class="prompt-popover-body">
                  <!-- 从当前对话自动提取可复用提示词：与「我的/系统」同一行居右显示，不额外占用高度 -->
                  <el-button
                    v-if="activeTab === 'mine'"
                    class="prompt-extract-btn"
                    size="small"
                    text
                    type="primary"
                    :loading="promptExtracting"
                    :disabled="!canExtractPrompt"
                    title="由 AI 从本次对话提炼可复用的提示词，确认后保存到「我的」"
                    @click.stop="handleExtractPrompt"
                  >
                    <el-icon><MagicStick /></el-icon>
                    <span>AI 提取</span>
                  </el-button>
                  <el-tabs v-model="activeTab" class="prompt-tabs">
                    <el-tab-pane name="mine">
                      <template #label>
                        <span style="display: inline-flex; align-items: center; gap: 6px; width: 100%;">
                          我的
                          <el-icon v-if="myPromptLoading" class="is-loading" size="14"><Loading /></el-icon>
                          <el-icon :size="10" style="top: -10px;" @click="handlePromptAdd"><Plus /></el-icon>
                        </span>
                      </template>
                      <!-- 搜索行仅在需要时渲染，避免无搜索时白占高度 -->
                      <div v-if="myPromptsTotal > promptPageSize || !!promptSearchKeyword" class="prompt-toolbar-row">
                        <el-input v-model="promptSearchKeyword" class="prompt-search-input" size="small" placeholder="按标题搜索" clearable
                          @input="handlePromptSearchInput">
                          <template #prefix><el-icon><Search /></el-icon></template>
                        </el-input>
                      </div>
                      <div class="prompt-list">
                        <div v-if="myPromptLoading && myPrompts.length === 0" style="text-align: center; padding: 10px;">
                          <el-icon class="is-loading"><Loading /></el-icon>
                        </div>
                        <div v-else-if="myPrompts.length === 0" class="prompt-empty">
                          {{ promptSearchKeyword ? '没有匹配的提示词' : '暂无提示词，可从本次对话提取' }}
                        </div>
                        <div v-for="prompt in myPrompts" :key="prompt.id" class="prompt-item"
                          @click.stop="handlePromptSendToAI(prompt.content, { connSchemas: prompt.connSchemas, tables: prompt.tables })">
                          <div class="prompt-item-info">
                            <div class="prompt-item-title">{{ prompt.title }}</div>
                            <div v-if="prompt.connSchemas && prompt.connSchemas.length > 1" class="prompt-item-sub">
                              <el-icon size="12"><Coin /></el-icon>{{ prompt.connSchemas.length }} 个 Schema
                            </div>
                            <div v-else-if="prompt.connSchemas && prompt.connSchemas.length === 1" class="prompt-item-sub">
                              <el-icon size="12"><Coin /></el-icon>{{ prompt.connSchemas[0].schema }}
                            </div>
                            <div v-if="prompt.isShared" class="prompt-item-sub">
                              <el-icon size="12"><Share /></el-icon>{{ prompt.sharedByName || '他人分享' }}
                            </div>
                          </div>
                          <div class="prompt-item-actions">
                            <el-button text type="primary" @click.stop="handlePromptFillInput(prompt.content, { connSchemas: prompt.connSchemas, tables: prompt.tables })" title="填入输入框">
                              <el-icon><BottomLeft /></el-icon>
                            </el-button>
                            <el-button text type="primary">
                              <el-icon v-if="prompt.canEdit" @click.stop="handlePromptEdit(prompt.id)" title="编辑"><Edit /></el-icon>
                            </el-button>
                            <el-popconfirm v-if="prompt.canDelete" title="确定要删除？" @confirm="handleDeletePrompt(prompt)">
                              <template #reference>
                                <el-button style="margin-left: -10px;" text type="danger" title="删除" @click.stop>
                                  <el-icon><Delete /></el-icon>
                                </el-button>
                              </template>
                            </el-popconfirm>
                          </div>
                        </div>
                      </div>
                      <div v-if="myPromptsTotal > promptPageSize" class="prompt-pagination">
                        <el-pagination v-model:current-page="myPromptCurrentPage" :page-size="promptPageSize" :total="myPromptsTotal" layout="prev, pager, next" small @current-change="handleMyPromptPageChange" />
                      </div>
                    </el-tab-pane>
                    <el-tab-pane label="系统" name="system">
                      <div v-if="systemPromptsTotal > promptPageSize || !!promptSearchKeyword" class="prompt-search-box">
                        <el-input v-model="promptSearchKeyword" size="small" placeholder="按标题搜索" clearable
                          @input="handlePromptSearchInput">
                          <template #prefix><el-icon><Search /></el-icon></template>
                        </el-input>
                      </div>
                      <div class="prompt-list">
                        <div v-if="systemPromptLoading && systemPrompts.length === 0" style="text-align: center; padding: 10px;">
                          <el-icon class="is-loading"><Loading /></el-icon>
                        </div>
                        <div v-else-if="systemPrompts.length === 0" class="prompt-empty">
                          {{ promptSearchKeyword ? '没有匹配的系统提示词' : '暂无系统提示词' }}
                        </div>
                        <div v-for="prompt in systemPrompts" title="点击发送给大模型" :key="prompt.id" class="prompt-item"
                          @click.stop="handlePromptSendToAI(prompt.content, { connSchemas: prompt.connSchemas, tables: prompt.tables })">
                          <div class="prompt-item-info">
                            <div class="prompt-item-title">{{ prompt.title }}</div>
                            <div v-if="prompt.connSchemas && prompt.connSchemas.length > 1" class="prompt-item-sub">
                              <el-icon size="12"><Coin /></el-icon>{{ prompt.connSchemas.length }} 个 Schema
                            </div>
                            <div v-else-if="prompt.connSchemas && prompt.connSchemas.length === 1" class="prompt-item-sub">
                              <el-icon size="12"><Coin /></el-icon>{{ prompt.connSchemas[0].schema }}
                            </div>
                          </div>
                          <div class="prompt-item-actions">
                            <el-button size="small" text type="primary" @click.stop="handlePromptFillInput(prompt.content, { connSchemas: prompt.connSchemas, tables: prompt.tables })" title="填入输入框">
                              <el-icon><BottomLeft /></el-icon>
                            </el-button>
                            <el-button size="small" text type="info" @click.stop="handleViewPromptDetail(prompt)" title="查看">
                              <el-icon><View /></el-icon>
                            </el-button>
                          </div>
                        </div>
                      </div>
                      <div v-if="systemPromptsTotal > promptPageSize" class="prompt-pagination">
                        <el-pagination v-model:current-page="systemPromptCurrentPage" :page-size="promptPageSize" :total="systemPromptsTotal" layout="prev, pager, next" small @current-change="handleSystemPromptPageChange" />
                      </div>
                    </el-tab-pane>
                  </el-tabs>
                </div>
                <el-dialog v-model="promptDetailVisible" :title="promptDetail?.title || '提示词详情'" width="800px" :draggable="true" append-to-body>
                  <div v-if="promptDetail">
                    <div v-if="promptDetail.connSchemas && promptDetail.connSchemas.length" class="prompt-detail-meta">
                      <div class="prompt-detail-meta-label">关联 Schema</div>
                      <div class="prompt-detail-meta-tags">
                        <el-tag v-for="cs in promptDetail.connSchemas" :key="cs.connId + cs.schema" size="small" type="info">
                          <el-icon style="margin-right: 4px;"><Coin /></el-icon>{{ cs.schema }}
                        </el-tag>
                      </div>
                    </div>
                    <div v-if="promptDetail.tables && promptDetail.tables.length" class="prompt-detail-meta">
                      <div class="prompt-detail-meta-label">关联表</div>
                      <div class="prompt-detail-meta-tags">
                        <el-tooltip v-for="t in promptDetail.tables" :key="typeof t === 'string' ? t : t.name" :content="getTableComment(typeof t === 'string' ? t : t.name) || (typeof t === 'object' ? t.comment : '') || ''" :disabled="!(getTableComment(typeof t === 'string' ? t : t.name) || (typeof t === 'object' && t.comment))" placement="top">
                          <el-tag size="small">{{ typeof t === 'string' ? t : t.name }}</el-tag>
                        </el-tooltip>
                      </div>
                    </div>
                    <el-divider v-if="promptDetail.connSchemas?.length || promptDetail.tables?.length" style="margin: 12px 0;" />
                    <div class="prompt-detail-content markdown-body" v-html="mdRenderer.renderMarkdown(promptDetail.content)"></div>
                  </div>
                  <template #footer>
                    <el-button @click="promptDetailVisible = false">关闭</el-button>
                    <el-button type="primary" @click="handleFillFromDetail"><el-icon><BottomLeft /></el-icon>填入输入框</el-button>
                    <el-button type="primary" @click="handleSendFromDetail"><el-icon><Promotion /></el-icon>发送给大模型</el-button>
                  </template>
                </el-dialog>
                <template #reference>
                  <el-button class="toolbar-btn" size="small" title="常用提示词">
                    <el-icon><ChatLineRound /></el-icon>
                  </el-button>
                </template>
              </el-popover>
              <!-- 语音录入 -->
              <el-button class="toolbar-btn" :type="isRecording ? 'danger' : 'default'" size="small"
                @click="toggleRecording" :title="isRecording ? '停止录音' : '开始录音'">
                <el-icon style="vertical-align: middle;">
                  <component :is="isRecording ? VideoPause : Microphone" />
                </el-icon>
              </el-button>
              <!-- 会话操作：新建会话与历史会话入口 -->
              <div class="toolbar-modes">
                <el-button class="toolbar-btn mode-btn" size="small" @click="clearSession(true)" title="清空当前对话并新建会话">
                  <el-icon><Plus /></el-icon>
                </el-button>
                <el-popover placement="top" :width="380" trigger="click" v-model:visible="chatHistory.sessionHistoryVisible.value"
                  @show="chatHistory.loadSessionList()">
                  <ChatHistorySidebar
                    v-model:search-keyword="chatHistory.sessionSearchKeyword.value"
                    v-model:current-page="chatHistory.sessionCurrentPage.value"
                    v-model:page-size="chatHistory.sessionPageSize.value"
                    :session-list="chatHistory.sessionList.value"
                    :total="chatHistory.sessionListTotal.value"
                    :loading="chatHistory.loadingSessions.value"
                    :format-date="chatHistory.formatDate"
                    @search-input="chatHistory.handleSessionSearchInput"
                    @page-change="chatHistory.handleSessionPageChange"
                    @size-change="chatHistory.handleSessionSizeChange"
                    @click-session="chatHistory.handleClickSession"
                    @delete-session="chatHistory.deleteSession"
                  />
                  <template #reference>
                    <el-button class="toolbar-btn" size="small" title="历史会话">
                      <el-icon><Document /></el-icon>
                    </el-button>
                  </template>
                </el-popover>
              </div>
              <!-- 模式入口：使用轻量胶囊表达开关/跳转 -->
              <div v-if="!isRemote || canUseClassicView" class="toolbar-modes">
                <!-- 高级导出开关：仅桌面/本地模式提供（远程模式后端不注册 export_by_code，等同一律隐藏） -->
                <el-button v-if="!isRemote" class="toolbar-btn mode-btn" :class="{ 'is-on': advancedExport }" size="small"
                  @click="handleAdvancedExportToggle"
                  :title="advancedExport ? '高级导出已开启：本轮按需求输出报告级文件——优先内置 Word/PPT/Excel/HTML（封面/目录/指标卡/图表/结论），四类格式不满足时才用只读 Python 生成自定义格式；已导出文件有问题可在对话中直接说明，AI 会定位原文件局部修复并返回新版本（点击关闭）' : '开启高级导出：生成可直接汇报的报告级文件——优先 Word/PPT/Excel/HTML 内置报告导出，自定义格式（PDF/CSV/XML/ZIP 等）再降级只读 Python 生成；已导出文件有问题可在对话中直接指出，AI 将局部修复并保留原文件'">
                  <el-icon><DataAnalysis /></el-icon>
                </el-button>
                <el-button v-if="canUseClassicView" class="toolbar-btn mode-btn" size="small"
                  @click="$router.push('/classical')"
                  title="切换到经典视图：数据库树、SQL 编辑器、表管理与数据浏览">
                  <el-icon><Grid /></el-icon>
                </el-button>
              </div>
              <!-- 偏好与账户：靠近发送键，弱化为纯图标 -->
              <div class="toolbar-utility">
                <span class="toolbar-divider" aria-hidden="true"></span>
                <span v-if="isRemote && currentUser.isAdmin" class="role-badge role-badge--admin chat-admin-badge">管理员</span>
                <el-button class="toolbar-btn" size="small" @click="toggleTheme" :title="currentTheme === 'light' ? '切换到夜色模式' : '切换到日间模式'">
                  <el-icon><component :is="currentTheme === 'light' ? Moon : Sunny" /></el-icon>
                </el-button>
                <el-button v-if="currentUser.isAdmin || !isRemote" class="toolbar-btn" size="small" @click="openSystemManagement" title="系统设置">
                  <el-icon><Setting /></el-icon>
                </el-button>
                <el-button v-if="!loginSucc && isRemote" class="toolbar-btn" size="small" @click="showLoginDialog" title="登录">
                  <el-icon><User /></el-icon>
                </el-button>
                <el-dropdown v-else-if="loginSucc && isRemote" trigger="click" placement="top-end" @command="handleUserMenuCommand">
                  <el-button class="toolbar-btn" size="small" :title="currentUser.name || '用户菜单'">
                    <el-icon><User /></el-icon>
                  </el-button>
                  <template #dropdown>
                    <el-dropdown-menu>
                      <el-dropdown-item command="bio">
                        <el-icon><Key /></el-icon>生物识别
                      </el-dropdown-item>
                      <el-dropdown-item command="logout" divided>
                        <el-icon><SwitchButton /></el-icon>退出登录
                      </el-dropdown-item>
                    </el-dropdown-menu>
                  </template>
                </el-dropdown>
              </div>
            </div>
          </template>
        </ChatInputArea>
      </div>
    </div>
    <PromptEditDialog
      v-model="promptEditDialogVisible"
      :prompt-id="editingPromptId"
      :role-id="editingRoleId"
      :initial-title="promptInitialTitle"
      :initial-content="promptInitialContent"
      :initial-conn-schemas="promptInitialConnSchemas"
      :initial-tables="promptInitialTables"
      @saved="handlePromptSaved"
      @send-to-AI="handleSendToAIFromDialog"
    />
    <LoginDialog ref="loginDialogRef" v-model="loginDialogVisible" @login-success="handleLoginSuccess" />
    <BioAuthDialog v-model="bioDialogVisible" />
  </div>
</template>

<script setup lang="ts">
import ChatMessageList from './components/ChatMessageList.vue'
import ChatInputArea from './components/ChatInputArea.vue'
import PromptExtractSuggestion from './components/PromptExtractSuggestion.vue'
import SqlConfirmDialog from './components/SqlConfirmDialog.vue'
import BatchSqlConfirmDialog from './components/BatchSqlConfirmDialog.vue'
import RetryConfirmDialog from './components/RetryConfirmDialog.vue'
import ChatHistorySidebar from './components/ChatHistorySidebar.vue'
import ChatWelcome from './components/ChatWelcome.vue'
import PromptEditDialog from '@/components/ai/PromptEditDialog.vue'
import LoginDialog from '@/components/auth/LoginDialog.vue'
import BioAuthDialog from '@/components/auth/BioAuthDialog.vue'
import { preloadVditor } from '@/utils/vditorLoader'
import { usePromptEditDialog } from '@/components/ai/usePromptEditDialog'
import { getPromptList, delPrompt, getAIModels, requestSkillDegrade, extractPrompt } from '@/api/ai'
import { listTableNames, listTableNamesBySchemas } from '@/api/conn'
import { resolveSoleSchemaSelection } from './utils/schemaSelection'
import { logout as logoutApi, getSysMode } from '@/api/auth'
import { ensureClassicViewPermission } from '@/router'
import { unwrapResponse } from '@/utils/dbMetadata'
import { useTheme } from '@/utils/useTheme'
import { bioSkipAutoLoginKey } from '@/utils/bioAuth'
import { clearPendingSync } from '@/composables/useStorage'
import { useAuthStore } from '@/stores/auth'
import { useMarkdownRenderer } from './composables/useMarkdownRenderer'
import { useChatHistory } from './composables/useChatHistory'
import { useSqlConfirm } from './composables/useSqlConfirm'
import { useChatStream, type SkillQueueNotice } from './composables/useChatStream'
import { useFileUpload } from './composables/useFileUpload'
import { ACCEPT_ATTR } from './utils/fileTypes'
import { Bottom, BottomLeft, ChatLineRound, Coin, DataAnalysis, Delete, Document, Edit, Grid, Key, Loading, MagicStick, Microphone, Moon, Plus, Promotion, Search, Setting, Share, Sunny, SwitchButton, Upload, User, VideoPause, View } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import { computed, nextTick, onMounted, onUnmounted, reactive, ref, useTemplateRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import './styles/chat-global.css'

// ── 主题与存储 ──
const { currentTheme, toggleTheme } = useTheme()
const router = useRouter()
const authStore = useAuthStore()
const bioDialogVisible = ref(false)

// ── ChatView 专属状态 ──
const question = ref('')
// 高级导出模式开关：开启后本轮以报告级交付为目标（内置报告导出优先，自定义格式才降级 export_by_code）
const advancedExport = ref(false)
const selectedTables = ref<string[]>([])
const selectedSchemas = ref<string[]>([])
const selectedModel = ref('')
const sessionId = ref('')
const tableList = ref<{ name: string; comment?: string; schema?: string; label?: string }[]>([])
const msgListComponent = useTemplateRef('msgListRef')
// ChatMessageList 通过 defineExpose 暴露 containerRef（DOM 元素）
const msgContainer = computed<HTMLElement | null>(() => (msgListComponent.value as any)?.containerRef ?? null)
const isRecording = ref(false)
let speechRecognition: unknown = null

// ── 共享状态（由 ChatView 创建，传递给 useChatStream 和 useSqlConfirm） ──
const loading = ref(false)
const abortController = ref<AbortController | null>(null)
const streamingExecContent = ref('')
// 技能执行排队状态（useChatStream 与 useSqlConfirm 共享：确认后的执行同样可能排队）
const queueNotice = ref<SkillQueueNotice | null>(null)

// ── 登录/认证状态 ──
const isRemote = ref(sessionStorage.getItem('isRemote') === 'true')
const canUseClassicView = ref(false)
const showLoginBtn = ref(true)
const loginDialogVisible = ref(false)
const loginForm = ref({ name: '', password: '' })
const loginName = ref()
function parseCurrentUser() {
  try {
    const stored = sessionStorage.getItem('currentUser')
    return stored ? JSON.parse(stored) : { id: '', name: '', isAdmin: false }
  } catch {
    return { id: '', name: '', isAdmin: false }
  }
}
const currentUser = ref(parseCurrentUser())
const loginSucc = ref(!!sessionStorage.getItem('authentication'))
const logining = ref(false)
const loginRules = reactive({
  name: [{ required: true, message: '请输入用户名', trigger: 'blur' }],
  password: [{ required: true, message: '请输入密码', trigger: 'blur' }],
})

// ── 连接/Schema/表 状态 ──
const connList = ref<unknown[]>([])
const connSchemaList = ref<unknown[]>([])
const schemasLoading = ref(false)
const tablesLoading = ref(false)
const aiModelList = ref<{ id: string; model: string; capabilities?: string[] | null }[]>([])
const modelLoading = ref(false)

// ── 提示词状态 ──
const { visible: promptEditDialogVisible, promptId: editingPromptId, roleId: editingRoleId, initialTitle: promptInitialTitle, initialContent: promptInitialContent, initialConnSchemas: promptInitialConnSchemas, initialTables: promptInitialTables, openDialog: openPromptEditDialog, closeDialog: closePromptEditDialog, triggerSaved: triggerPromptSaved, setSendToAIHandler, handleSendToAI: handleSendToAIFromDialog } = usePromptEditDialog()
const promptPopoverVisible = ref(false)
const myPrompts = ref<any[]>([])
const systemPrompts = ref<any[]>([])
const myPromptsTotal = ref(0)
const systemPromptsTotal = ref(0)
const myPromptLoading = ref(false)
const systemPromptLoading = ref(false)
const activeTab = ref('mine')
const promptDetailVisible = ref(false)
const promptDetail = ref<any>(null)
const promptSearchKeyword = ref('')
const myPromptCurrentPage = ref(1)
const systemPromptCurrentPage = ref(1)
const promptPageSize = ref(10)
const promptExtracting = ref(false)
// 回复完成后的提示词沉淀建议：自动关闭、可手动关闭；手动关闭后本次会话不再打扰
const promptSuggestionVisible = ref(false)
let promptSuggestionSuppressed = false
let promptSuggestionAutoDismissCount = 0
let promptSearchDebounceTimer: ReturnType<typeof setTimeout> | null = null

// ── 文件上传（新链路：暂存 + 延迟解析，多文件队列） ──
const excelUploadRef = useTemplateRef('excelUploadRef')

// ── 后期绑定的函数包装器（解决 composable 间循环依赖） ──
let doRenderMermaidBlocksFn = async (_scroll?: boolean): Promise<void> => { }
let resetCurrentSessionFn = (_showMsg?: boolean): void => { }

// ── 辅助函数 ──
/** 贴底状态：true 时流式思考/回复内容更新自动滚动到底部；用户主动上滚后解除，回到底部时恢复 */
const stickToBottom = ref(true)
/** 是否显示悬浮「回到底部」按钮（用户已离开底部） */
const showBackToBottom = computed(() => !stickToBottom.value)
/** 上一次滚动位置与内容高度：用于区分用户主动上滚与布局收缩导致的滚动位置回退 */
let lastScrollTop = 0
let lastScrollHeight = 0

/**
 * 滚动事件处理：同步贴底状态。
 * - 用户主动上滚（滚轮/拖动滚动条/键盘/触屏）→ 立即解除自动滚动（即使仍在底部容差内）；
 * - 滚回或拖动滚动条到最下方（80px 容差内）→ 自动恢复跟随；
 * - 布局收缩导致的滚动位置被动回退不算用户上滚。
 */
function handleMsgScroll(): void {
  const el = msgContainer.value
  if (!el) return
  const top = el.scrollTop
  const height = el.scrollHeight
  const scrolledUp = top < lastScrollTop
  const layoutShrank = height < lastScrollHeight
  lastScrollTop = top
  lastScrollHeight = height

  if (scrolledUp && !layoutShrank) {
    stickToBottom.value = false
    // 用户上滚查看历史时收起沉淀建议，避免遮挡内容
    promptSuggestionVisible.value = false
  } else if (height - top - el.clientHeight < 80) {
    stickToBottom.value = true
  }
}

/** 处于贴底状态时立即滚动到底部（供内容真正写入 DOM 后调用） */
function followBottomIfSticky(): void {
  if (!stickToBottom.value) return
  const el = msgContainer.value
  if (!el) return
  el.scrollTop = el.scrollHeight
}

function scrollToBottom(force?: boolean): void {
  if (force) stickToBottom.value = true
  nextTick(() => {
    const el = msgContainer.value
    if (!el || (!force && !stickToBottom.value)) return
    el.scrollTop = el.scrollHeight
  })
}

function handleSessionExpired(): void {
  loginSucc.value = false
  canUseClassicView.value = false
  currentUser.value = { id: '', name: '', isAdmin: false }
  authStore.clearAuth()
  // 保留 isRemote/isDesktop：会话过期不代表部署模式变化
  nextTick(() => { loginDialogVisible.value = true })
}

function parseSchemaValue(value: string): { connId: string; schema: string } | null {
  const idx = value.indexOf('::')
  if (idx === -1) return null
  return { connId: value.substring(0, idx), schema: value.substring(idx + 2) }
}

function getPrimaryConnId(): string {
  if (selectedSchemas.value.length > 0) {
    const parsed = parseSchemaValue(selectedSchemas.value[0])
    if (parsed) return parsed.connId
  }
  return ''
}

function buildRequestSchemas(): { connId: string; schema: string }[] {
  return selectedSchemas.value
    .map((v) => parseSchemaValue(v))
    .filter((p): p is { connId: string; schema: string } => !!p && p.schema !== '')
    .map((p) => ({ connId: p.connId, schema: p.schema }))
}

function getTableComment(value: string): string {
  const found = tableList.value.find((t) => (t.label || t.name) === value)
  return found?.comment || ''
}

// ── 计算属性 ──
const processedConnList = computed(() => buildSchemaTree(connSchemaList.value))

const shouldShowSchemaSelector = computed(() => {
  if (schemasLoading.value) return true
  if (connSchemaList.value.length > 1) return true
  if (connSchemaList.value.length === 1) {
    const conn = connSchemaList.value[0] as { schemas?: unknown[] }
    const schemaCount = (conn.schemas || []).length
    if (schemaCount > 1) return true
  }
  return false
})

// ── 1. 创建 useChatHistory（需要后期绑定的 doRenderMermaidBlocks 和 resetCurrentSession） ──
const chatHistory = useChatHistory({
  sessionId,
  selectedSchemas,
  selectedTables,
  tableList,
  loadTableListForSchemas,
  doRenderMermaidBlocks: (...args: [boolean?]) => doRenderMermaidBlocksFn(...args),
  scrollToBottom,
  handleSessionExpired,
  resetCurrentSession: (...args: [boolean?]) => resetCurrentSessionFn(...args),
})

// ── 空态欢迎区 ──
/** 空态欢迎区：无消息且未在生成时展示 */
const showWelcome = computed(() => chatHistory.chatHistory.value.length === 0 && !loading.value)

// ── 2. 创建 useMarkdownRenderer（需要 chatHistory） ──
const mdRenderer = useMarkdownRenderer({
  chatHistory: chatHistory.chatHistory,
  msgContainer,
  currentTheme,
  onFixMermaid: (source: string, errorMsg: string) => {
    // 后期绑定：调用 chatStream.streamChatResponse 发送修复请求
    // 此时 chatStream 尚未创建，但调用时已可用（闭包捕获）
    handleFixMermaid(source, errorMsg)
  },
})

// 更新后期绑定
doRenderMermaidBlocksFn = mdRenderer.doRenderMermaidBlocks

// ── 3. 创建 useSqlConfirm（需要 chatHistory、共享状态） ──
const sqlConfirm = useSqlConfirm({
  chatHistory: chatHistory.chatHistory,
  loading,
  abortController,
  sessionId,
  streamingExecContent,
  queueNotice,
  buildRequestSchemas,
  getPrimaryConnId,
  scrollToBottom,
  handleSessionExpired,
})

// ── 3.5 创建 useFileUpload（多文件队列：上传进度/重试/移除；能力校验用当前模型能力） ──
const fileUpload = useFileUpload({
  selectedModel,
  aiModelList,
  handleSessionExpired,
})

// ── 4. 创建 useChatStream（需要以上所有） ──
const chatStream = useChatStream({
  chatHistory: chatHistory.chatHistory,
  showAllHistory: chatHistory.showAllHistory,
  sessionId,
  selectedSchemas,
  selectedTables,
  selectedModel,
  question,
  advancedExport,
  uploads: fileUpload.items,
  markAttachmentsSent: fileUpload.markSent,
  loading,
  abortController,
  streamingExecContent,
  queueNotice,
  buildRequestSchemas,
  getPrimaryConnId,
  scrollToBottom,
  handleSessionExpired,
  renderMarkdown: mdRenderer.renderMarkdown,
  doRenderMermaidBlocks: mdRenderer.doRenderMermaidBlocks,
  countClosedMermaidBlocks: mdRenderer.countClosedMermaidBlocks,
  showConfirmDialog: sqlConfirm.showConfirmDialog,
  setBatchPendingSQL: sqlConfirm.setBatchPendingSQL,
  resetDetectFlag: sqlConfirm.resetDetectFlag,
  pendingSQLList: sqlConfirm.pendingSQLList,
  showRetryConfirm: sqlConfirm.showRetryConfirm,
  retryMessage: sqlConfirm.retryMessage,
  lastQuestion: sqlConfirm.lastQuestion,
})

// ── 技能导出排队：内联状态条 + 一键降级为 Go 原生渲染 ──
const degradeRequesting = ref(false)
const queueWaiting = computed(() => queueNotice.value?.phase === 'waiting')
const queueBarText = computed(() => {
  const notice = queueNotice.value
  if (!notice) return ''
  const seconds = Math.max(0, Math.round(notice.waitMs / 1000))
  const ahead = notice.ahead > 0 ? `前面还有 ${notice.ahead} 个任务，` : ''
  return `技能导出排队中（${ahead}已等 ${seconds}s）`
})

async function handleSkillDegrade(): Promise<void> {
  if (!sessionId.value || degradeRequesting.value) return
  degradeRequesting.value = true
  try {
    const res = await requestSkillDegrade(sessionId.value)
    const result = unwrapResponse<{ degraded?: boolean }>(res)
    if (result?.degraded) {
      ElMessage.success('已跳过排队，正在直接生成文件')
    } else {
      ElMessage.info('当前没有排队中的导出任务')
    }
  } catch {
    ElMessage.error('切换失败，请稍后重试')
  } finally {
    degradeRequesting.value = false
  }
}

// ── 5. Mermaid AI 修复：渲染失败时一键让 AI 修正语法 ──
function handleFixMermaid(source: string, errorMsg: string): void {
  if (loading.value) {
    ElMessage.warning('AI 正在响应中，请稍后再试')
    return
  }
  // 构造一条精确的修复指令，包含原始源码和解析错误
  const fixPrompt = `我刚才生成的 Mermaid 图表渲染失败，请修复语法错误并重新输出完整的 mermaid 代码块。

**解析错误**：
${errorMsg}

**原始代码**：
\`\`\`
${source}
\`\`\`

请直接输出修复后的完整 \`\`\`mermaid 代码块，不需要解释。`

  // 以用户消息形式发送修复请求（不显示在输入框，直接走 streamChatResponse）
  chatHistory.chatHistory.value.push({ role: 'user', content: '🔧 修复图表渲染错误' })
  void chatStream.streamChatResponse(fixPrompt, null)
}

// ── 6. 定义 clearSession（协调所有 composable 的重置） ──
function clearSession(showMsg?: boolean): void {
  chatStream.stopGeneration()
  // 释放已发送文件卡片的本地预览地址（Object URL），避免图片/视频内存泄漏
  for (const m of chatHistory.chatHistory.value) {
    if (m.role === 'file' && m.file?.previewUrl) URL.revokeObjectURL(m.file.previewUrl)
  }
  chatHistory.clearMessages()
  sessionId.value = ''
  chatStream.resetStreamState()
  sqlConfirm.resetConfirmState()
  fileUpload.reset()
  if (showMsg) {
    ElMessage({ message: '已新建会话', type: 'success' })
  }
}

// 更新后期绑定
resetCurrentSessionFn = clearSession

// ── 重试继续 ──
function handleRetryContinue(): void {
  sqlConfirm.showRetryConfirm.value = false
  if (sqlConfirm.lastQuestion.value) {
    question.value = sqlConfirm.lastQuestion.value
    nextTick(() => { void chatStream.sendMessage() })
  }
}

// ── Schema 树构建 ──
function buildSchemaTree(rawList: any[]): any[] {
  const dirMap = new Map<string, any[]>()
  const noDir: any[] = []
  for (const item of rawList) {
    const schemas = item.schemas || []
    const dbType = item.dbType || ''
    if (item.available === false) {
      const node = { label: item.name, value: item.connId + '::', connId: item.connId, schemaName: '', disabled: true, isSchemaLeaf: false, dbType }
      const dir = item.dirName
      if (dir) { if (!dirMap.has(dir)) dirMap.set(dir, []); dirMap.get(dir)!.push(node) } else { noDir.push(node) }
      continue
    }
    if (schemas.length <= 1) {
      const singleSchema = schemas.length === 1 ? schemas[0].name : (item.dbSchema || '')
      const node = { label: item.name, value: item.connId + '::' + singleSchema, connId: item.connId, schemaName: singleSchema, disabled: false, isSchemaLeaf: true, dbType }
      const dir = item.dirName
      if (dir) { if (!dirMap.has(dir)) dirMap.set(dir, []); dirMap.get(dir)!.push(node) } else { noDir.push(node) }
    } else {
      const schemaChildren = schemas.map((s: any) => ({ label: s.name, value: item.connId + '::' + s.name, connId: item.connId, schemaName: s.name, disabled: false, isSchemaLeaf: true, dbType }))
      const connNode = { label: item.name, value: '__conn__' + item.connId, disabled: true, children: schemaChildren, dbType }
      const dir = item.dirName
      if (dir) { if (!dirMap.has(dir)) dirMap.set(dir, []); dirMap.get(dir)!.push(connNode) } else { noDir.push(connNode) }
    }
  }
  const tree: any[] = []
  for (const [dirName, children] of dirMap) {
    tree.push({ label: dirName, value: '__dir__' + dirName, disabled: true, children })
  }
  tree.push(...noDir)
  return tree
}

// ── 连接列表加载 ──
/**
 * 只有一个可选连接且只有一个 Schema 时自动选中。
 *
 * 修复 D-01：这种场景下选择器按 shouldShowSchemaSelector 隐藏，
 * 而发送前又要求 selectedSchemas 非空，导致整条 AI 对话被「请选择至少一个数据库 Schema」拦死。
 */
function autoSelectSoleSchema(): void {
  const auto = resolveSoleSchemaSelection(
    connSchemaList.value as { connId?: string; dbSchema?: string; schemas?: { name?: string }[] }[],
    selectedSchemas.value,
  )
  if (auto.length === 0) return
  selectedSchemas.value = auto
  // 选中后补齐表列表，与用户手动选择的行为一致
  void loadTableListForSchemas()
}

async function loadConnList(): Promise<void> {
  schemasLoading.value = true
  const auth = sessionStorage.getItem('authentication') || ''
  const apiBase = import.meta.env.VITE_API_URL || ''
  try {
    const resp = await fetch(apiBase + '/listUserConnSchemasStream', { headers: { Authorization: auth } })
    if (!resp.ok) {
      if (resp.status === 401) { handleSessionExpired(); return }
      throw new Error('HTTP ' + resp.status)
    }
    const reader = resp.body!.getReader()
    const decoder = new TextDecoder()
    let buf = ''
    while (true) {
      const { done, value } = await reader.read()
      if (done) break
      buf += decoder.decode(value, { stream: true })
      const lines = buf.split('\n')
      buf = lines.pop() || ''
      for (const line of lines) {
        if (!line.startsWith('data: ')) continue
        const data = line.slice(6).trim()
        if (!data) continue
        try {
          const parsed = JSON.parse(data)
          if (parsed.connId) {
            connSchemaList.value.push(parsed)
            if (schemasLoading.value) schemasLoading.value = false
          }
        } catch { /* ignore */ }
      }
    }
  } catch (e) {
    console.error('[ChatView] 加载连接列表失败:', e)
  } finally {
    schemasLoading.value = false
    autoSelectSoleSchema()
  }
}

// ── 表列表加载 ──
async function loadTableListForSchemas(): Promise<void> {
  tablesLoading.value = true
  if (selectedSchemas.value.length === 0) {
    tableList.value = []
    tablesLoading.value = false
    return
  }
  try {
    const schemaRefs = selectedSchemas.value.map((v) => parseSchemaValue(v)).filter(Boolean) as { connId: string; schema: string }[]
    if (schemaRefs.length === 0) {
      tableList.value = []
      tablesLoading.value = false
      return
    }
    const resp = await listTableNamesBySchemas(schemaRefs)
    const tables = resp.data.data || []
    const allTables = tables.map((t: any) => {
      const hasSchema = t.schema && selectedSchemas.value.length > 1
      return { name: t.name, comment: t.comment || '', schema: t.schema || '', label: hasSchema ? t.schema + '.' + t.name : t.name }
    })
    tableList.value = allTables
    if (selectedTables.value.length > 0) {
      const newValues = allTables.map((t) => t.label || t.name)
      selectedTables.value = selectedTables.value.filter((name) => newValues.includes(name))
    }
  } catch (e) {
    tableList.value = []
    if ((e as any).response && (e as any).response.status === 401) handleSessionExpired()
  } finally {
    tablesLoading.value = false
  }
}

function handleSchemaChange(): void {
  void loadTableListForSchemas()
}

// ── AI 模型列表 ──
function loadModelList(): void {
  modelLoading.value = true
  getAIModels().then((resp) => {
    if (resp.data && resp.data.data) {
      const data = resp.data.data
      if (data.aiModelList && Array.isArray(data.aiModelList) && data.aiModelList.length > 0) {
        aiModelList.value = data.aiModelList
        selectedModel.value = data.selectedModelId || data.aiModelList[0].id
      } else {
        aiModelList.value = []
        selectedModel.value = ''
      }
    }
  }).catch(() => {
    aiModelList.value = []
    selectedModel.value = ''
  }).finally(() => {
    modelLoading.value = false
  })
}

// ── 提示词管理 ──
async function fetchPrompts(tab: string): Promise<void> {
  const params: any = { tab, page: tab === 'mine' ? myPromptCurrentPage.value : systemPromptCurrentPage.value, pageSize: promptPageSize.value }
  const keyword = promptSearchKeyword.value.trim()
  if (keyword) params.keyword = keyword
  const targetLoading = tab === 'mine' ? myPromptLoading : systemPromptLoading
  targetLoading.value = true
  try {
    const resp = await getPromptList(params)
    const data = resp.data.data || {}
    const items = (data.items || []).map((p: any) => ({ ...p, isShared: p.createdBy !== p.currentUserId && !p.isRolePrompt }))
    if (tab === 'mine') { myPrompts.value = items; myPromptsTotal.value = data.total || 0 }
    else { systemPrompts.value = items; systemPromptsTotal.value = data.total || 0 }
  } catch (e) {
    console.error(`加载${tab === 'mine' ? '我的' : '系统'}提示词失败:`, e)
    if (tab === 'mine') { myPrompts.value = []; myPromptsTotal.value = 0 }
    else { systemPrompts.value = []; systemPromptsTotal.value = 0 }
  } finally {
    targetLoading.value = false
  }
}

function loadPrompts(): Promise<void[]> {
  promptSearchKeyword.value = ''
  myPromptCurrentPage.value = 1
  systemPromptCurrentPage.value = 1
  return Promise.all([fetchPrompts('mine'), fetchPrompts('system')])
}

function handlePromptSearchInput(): void {
  myPromptCurrentPage.value = 1
  systemPromptCurrentPage.value = 1
  if (promptSearchDebounceTimer) clearTimeout(promptSearchDebounceTimer)
  promptSearchDebounceTimer = setTimeout(() => {
    promptSearchDebounceTimer = null
    void Promise.all([fetchPrompts('mine'), fetchPrompts('system')])
  }, 300)
}

function handleMyPromptPageChange(page: number): void { myPromptCurrentPage.value = page; void fetchPrompts('mine') }
function handleSystemPromptPageChange(page: number): void { systemPromptCurrentPage.value = page; void fetchPrompts('system') }

function applyPromptToInput(content: string, connInfo: any, send: boolean): void {
  question.value = content
  if (connInfo && connInfo.connSchemas && connInfo.connSchemas.length > 0) {
    selectedSchemas.value = connInfo.connSchemas.map((cs: any) => cs.connId + '::' + cs.schema)
  }
  if (connInfo && connInfo.tables && connInfo.tables.length > 0) {
    const tableNames = connInfo.tables.map((t: any) => typeof t === 'string' ? t : t.name)
    nextTick(() => {
      loadTableListForSchemas().then(() => {
        const availableNames = tableList.value.map((t) => t.label || t.name)
        selectedTables.value = tableNames.filter((t: string) => availableNames.includes(t))
        if (send) nextTick(() => { void chatStream.sendMessage() })
      })
    })
  } else {
    selectedTables.value = []
    if (send) nextTick(() => { void chatStream.sendMessage() })
  }
}

function handlePromptSendToAI(content: string, connInfo: any): void {
  promptPopoverVisible.value = false
  promptEditDialogVisible.value = false
  applyPromptToInput(content, connInfo, true)
}

function handlePromptFillInput(content: string, connInfo: any): void {
  promptPopoverVisible.value = false
  applyPromptToInput(content, connInfo, false)
}

/** 是否具备提取条件：已产生会话且当前没有进行中的回复 */
const canExtractPrompt = computed(() => {
  if (loading.value || !sessionId.value) return false
  return chatHistory.chatHistory.value.some((m) => m.role === 'user')
})

/** 最后一条有效 AI 回复是否适合作为提示词来源 */
function shouldSuggestPromptExtraction(): boolean {
  const history = chatHistory.chatHistory.value
  let lastUserId = -1
  let lastAssistantId = -1
  for (let i = history.length - 1; i >= 0; i--) {
    const role = history[i].role
    if (lastAssistantId < 0 && role === 'assistant') lastAssistantId = i
    if (role === 'user') {
      lastUserId = i
      break
    }
  }
  if (lastUserId < 0 || lastAssistantId < 0 || lastAssistantId <= lastUserId) return false
  const content = (history[lastAssistantId].content || '').trim()
  if (content.length < 20) return false
  // 错误、手动中止、响应中断类提示不作为沉淀来源
  return !content.startsWith('❌') && !content.startsWith('⏹') && !content.includes('响应中断')
}

/**
 * 回复完成后询问用户是否沉淀为常用提示词。
 * 仅在正常完成、且有实质回复时出现；提取中、弹窗打开、等待 SQL 确认等场景不打扰。
 */
function maybeShowPromptSuggestion(): void {
  if (promptSuggestionSuppressed || promptSuggestionVisible.value) return
  if (promptExtracting.value || promptEditDialogVisible.value || promptPopoverVisible.value) return
  if (loading.value || !sessionId.value) return
  if (!stickToBottom.value) return
  if (sqlConfirm.confirmVisible.value || sqlConfirm.pendingSQLList.value.length > 0 || sqlConfirm.showRetryConfirm.value) return
  if (!shouldSuggestPromptExtraction()) return
  promptSuggestionVisible.value = true
}

function handlePromptSuggestionExtract(): void {
  promptSuggestionVisible.value = false
  promptSuggestionSuppressed = true
  void handleExtractPrompt()
}

function handlePromptSuggestionDismiss(manual: boolean): void {
  promptSuggestionVisible.value = false
  if (manual) {
    // 用户主动关闭：本次会话不再打扰，需要时仍可从工具栏/消息操作栏手动提取
    promptSuggestionSuppressed = true
    return
  }
  // 连续两次自动消失说明用户不感兴趣，本次会话不再打扰
  promptSuggestionAutoDismissCount += 1
  if (promptSuggestionAutoDismissCount >= 2) {
    promptSuggestionSuppressed = true
  }
}

watch(loading, (now, prev) => {
  if (now) {
    promptSuggestionVisible.value = false
    return
  }
  if (prev) nextTick(() => maybeShowPromptSuggestion())
})

// 新会话/切换历史会话时重置打扰抑制状态
watch(sessionId, () => {
  promptSuggestionVisible.value = false
  promptSuggestionSuppressed = false
  promptSuggestionAutoDismissCount = 0
})

// 打开提示词弹层时收起建议，避免与弹层重叠
watch(promptPopoverVisible, (visible) => {
  if (visible) promptSuggestionVisible.value = false
})

// 打开提示词编辑弹窗时同样收起建议
watch(promptEditDialogVisible, (visible) => {
  if (visible) promptSuggestionVisible.value = false
})

// 用户开始输入下一个问题时收起建议，不再打扰
watch(question, (value) => {
  if (value.trim() && promptSuggestionVisible.value) promptSuggestionVisible.value = false
})

/**
 * 从本次对话自动提取可复用提示词。
 * 服务端读取当前会话（按现有权限投影过滤）后交给 AI 抽象成模板，
 * 这里只负责把结果预填进新增提示词弹窗，由用户确认后保存到「我的提示词」。
 */
async function handleExtractPrompt(): Promise<void> {
  if (promptExtracting.value) return
  if (loading.value) {
    ElMessage.warning('AI 正在回复，请等待本轮结束后再提取')
    return
  }
  if (!sessionId.value) {
    ElMessage.warning('请先与 AI 进行对话后再提取')
    return
  }

  promptExtracting.value = true
  const loadingMessage = ElMessage({
    message: 'AI 正在从本次对话提炼提示词…',
    type: 'info',
    duration: 0,
  })
  try {
    const resp = await extractPrompt({ sessionId: sessionId.value, modelId: selectedModel.value })
    const result = unwrapResponse<{ title?: string; content?: string }>(resp)
    if (!result?.content?.trim()) {
      ElMessage.info('当前对话内容较少，暂无法提取提示词，请补充更多需求描述')
      return
    }
    promptPopoverVisible.value = false
    promptSuggestionVisible.value = false
    // 已经提取过一次，本次会话不再弹出沉淀建议
    promptSuggestionSuppressed = true
    // 连接/Schema 与相关表直接取当前会话页面的选择：历史会话加载时已由会话上下文还原，
    // 比服务端二次拼接更准确
    openPromptEditDialog({
      initialTitle: result.title || '',
      initialContent: result.content,
      initialConnSchemas: selectedSchemas.value.map(parseSchemaValue).filter(Boolean),
      initialTables: [...selectedTables.value],
    })
  } catch (e) {
    const message = (e as any)?.response?.data?.msg || (e as any)?.response?.data?.message || (e as any)?.message || '提取失败，请稍后重试'
    ElMessage.error(message)
  } finally {
    loadingMessage.close()
    promptExtracting.value = false
  }
}

// 高级导出开关：切换后本轮（后续）对话以报告级交付为目标——
// 优先内置报告导出（Word/PPT/Excel/HTML），四类格式不满足时才降级 export_by_code。
const ADVANCED_EXPORT_PROMPT = '请执行高级导出：优先使用内置报告导出（Word/PPT/Excel/HTML）生成排版专业、可直接汇报的文件；' +
  '如需 PDF/CSV/XML/ZIP 等自定义格式，再用 export_by_code 编写只读 Python 代码（仅查询、禁止写操作）生成，' +
  '并返回下载链接与文件说明（类型、页数/行数等）。'

function handleAdvancedExportToggle(): void {
  advancedExport.value = !advancedExport.value
  ElMessage({
    message: advancedExport.value
      ? '已开启高级导出：优先用内置 Word/PPT/Excel/HTML 生成可汇报的报告级文件；已导出文件有问题可在对话中直接说明，AI 会定位原文件做局部修复并返回新版本（仅查询、禁止写操作）'
      : '已关闭高级导出',
    type: advancedExport.value ? 'success' : 'info',
  })
}

// 远程模式不提供高级导出（后端不注册 export_by_code）；部署模式变化时立即清空开关状态。
watch(isRemote, (remote) => {
  if (remote) advancedExport.value = false
})

// 开关模式下的发送：开启高级导出且输入为空时补一条默认指令，等价于“一键高级导出”；
// 输入非空时保持用户原文不变（由后端按开关注入高级导出约束）。
function handleSend(): void {
  if (advancedExport.value && !question.value.trim()) {
    question.value = ADVANCED_EXPORT_PROMPT
  }
  void chatStream.sendMessage()
}

function handlePromptAdd(): void { openPromptEditDialog() }
function handlePromptEdit(promptId: string): void { openPromptEditDialog({ promptId }) }
function handlePromptSaved(): void { void loadPrompts(); triggerPromptSaved() }

async function handleDeletePrompt(prompt: any): Promise<void> {
  try {
    await delPrompt(prompt.id)
    ElMessage.success('删除成功')
    void loadPrompts()
  } catch (e: any) {
    // 403/400 的文案已由请求拦截器统一提示；无响应体时给出兜底提示
    if (!e?.response?.data?.msg) ElMessage.error('删除失败')
  }
}

function handleViewPromptDetail(prompt: any): void { promptDetail.value = prompt; promptDetailVisible.value = true }
function handleSendFromDetail(): void {
  if (promptDetail.value) {
    handlePromptSendToAI(promptDetail.value.content, { connSchemas: promptDetail.value.connSchemas, tables: promptDetail.value.tables })
    promptDetailVisible.value = false
  }
}
function handleFillFromDetail(): void {
  if (promptDetail.value) {
    handlePromptFillInput(promptDetail.value.content, { connSchemas: promptDetail.value.connSchemas, tables: promptDetail.value.tables })
    promptDetailVisible.value = false
  }
}

// ── 文件上传（新链路） ──
// el-upload 多选时 on-change 会按文件逐个触发（同一事件循环内），
// 这里用微任务缓冲合并为一批，避免逐个弹错误提示、并只清理一次内部文件列表。
let pendingRawFiles: File[] = []
let pendingFlushScheduled = false

function handleFileChange(file: any): void {
  const raw = file?.raw as File | undefined
  if (raw) pendingRawFiles.push(raw)
  if (pendingFlushScheduled) return
  pendingFlushScheduled = true
  queueMicrotask(() => {
    pendingFlushScheduled = false
    const batch = pendingRawFiles
    pendingRawFiles = []
    fileUpload.addFiles(batch)
    // 清理 el-upload 内部列表：否则同名文件再次选择不会触发 on-change
    excelUploadRef.value?.clearFiles()
  })
}

/** 移除待发送文件（已上传成功的同步删除服务端暂存） */
function handleRemoveAttachment(file: { localId: string }): void {
  fileUpload.remove(file.localId)
}

/** 重试上传失败的文件 */
function handleRetryAttachment(file: { localId: string }): void {
  fileUpload.retry(file.localId)
}

/** 拖放文件到输入框：与「上传文件」按钮走同一链路（格式/体积/模型能力校验一致） */
function handleFilesDropped(files: File[]): void {
  fileUpload.addFiles(files)
}

// ── 语音识别 ──
function initSpeechRecognition(): any {
  const SR = (window as any).SpeechRecognition || (window as any).webkitSpeechRecognition
  if (!SR) { ElMessage({ message: '浏览器不支持语音识别', type: 'warning' }); return null }
  const recognition = new SR()
  recognition.lang = 'zh-CN'
  recognition.continuous = true
  recognition.interimResults = true
  recognition.onstart = () => { isRecording.value = true }
  recognition.onresult = (event: any) => {
    let finalTranscript = ''
    for (let i = event.resultIndex; i < event.results.length; i++) {
      if (event.results[i].isFinal) finalTranscript += event.results[i][0].transcript
    }
    if (finalTranscript) question.value += (question.value ? ' ' : '') + finalTranscript
  }
  recognition.onerror = (event: any) => {
    if (event.error === 'not-allowed') ElMessage({ message: '请允许使用麦克风', type: 'error' })
    isRecording.value = false
  }
  recognition.onend = () => { isRecording.value = false }
  return recognition
}

function toggleRecording(): void {
  if (isRecording.value) {
    (speechRecognition as any)?.stop()
    isRecording.value = false
  } else {
    if (!speechRecognition) speechRecognition = initSpeechRecognition()
    if (!speechRecognition) return
    try { (speechRecognition as any).start(); ElMessage({ message: '开始语音录入...', type: 'info' }) }
    catch { ElMessage({ message: '无法启动语音识别', type: 'error' }) }
  }
}

// ── 登录/认证 ──
function logout(): void {
  logoutApi().then((resp) => {
    currentUser.value = {}
    loginSucc.value = false
    canUseClassicView.value = false
    ElMessage(resp.data.data)
    // 标记显式退出登录：下次打开登录框不自动唤起生物识别
    sessionStorage.setItem(bioSkipAutoLoginKey, '1')
    authStore.clearAuth()
    clearPendingSync()
    // 保留 isRemote/isDesktop：部署模式不随登录态变化
    clearSession()
    // 清空历史会话浮层与搜索状态，避免共享终端残留上一账号内容
    chatHistory.clearSessionList()
  })
}

function handleUserMenuCommand(command: string): void {
  if (command === 'bio') {
    bioDialogVisible.value = true
  } else if (command === 'logout') {
    logout()
  }
}

const loginDialogRef = useTemplateRef('loginDialogRef')

function showLoginDialog(): void { loginDialogVisible.value = true }

function handleSessionExpiredEvent(event: Event): void {
  if (window.location.pathname === '/classical') return
  const message = (event as CustomEvent).detail?.message || ''
  if (message) ElMessage({ message, type: 'warning' })
  handleSessionExpired()
}

function handleLoginSuccess(userData: any): void {
  // 切换账号（非登出后登录）时清空上一用户的消息与会话列表，避免上下文继承
  const previousUserId = currentUser.value?.id
  if (previousUserId && userData?.id && previousUserId !== userData.id) {
    clearSession()
    chatHistory.clearSessionList()
  }
  currentUser.value = userData
  loginSucc.value = true
  authStore.setUser(userData)
  authStore.setRemote(isRemote.value)
  void loadConnList().then(() => {

    if (selectedSchemas.value.length > 0) void loadTableListForSchemas()
  })
  loadModelList()
  checkClassicViewPermission()
  void loadPrompts()
}

function checkClassicViewPermission(): void {
  ensureClassicViewPermission().then((allowed) => {
    canUseClassicView.value = allowed
  }).catch(() => { canUseClassicView.value = false })
}

function openSystemManagement(): void {
  router.push('/admin/settings/general')
}

function getSysModel(): void {
  getSysMode().then((resp) => {
    const data = resp.data as any
    isRemote.value = data?.isRemote ?? data?.data?.isRemote ?? false
    sessionStorage.setItem('isRemote', isRemote.value.toString())
    authStore.setRemote(isRemote.value)
    if (!loginSucc.value && isRemote.value) loginDialogVisible.value = true
  })
}

// ── Mermaid 事件绑定到 msgContainer ──
let _prevMsgEl: HTMLElement | null = null
/** 监听消息区 DOM 内容增长：思考/回复的 HTML 经节流渲染后才写入 DOM，需在真正增长后再次贴底 */
let msgContentObserver: MutationObserver | null = null
function attachMsgContainerEvents(el: HTMLElement | null): void {
  if (!el || el === _prevMsgEl) return
  detachMsgContainerEvents(_prevMsgEl)
  _prevMsgEl = el
  el.addEventListener('scroll', handleMsgScroll, { passive: true })
  el.addEventListener('wheel', mdRenderer.handleMermaidWheel, { passive: false })
  el.addEventListener('mousedown', mdRenderer.handleMermaidMouseDown)
  el.addEventListener('mousedown', mdRenderer.handleMermaidResizeDown)
  msgContentObserver?.disconnect()
  msgContentObserver = new MutationObserver(() => { followBottomIfSticky() })
  msgContentObserver.observe(el, { childList: true, subtree: true, characterData: true })
}
function detachMsgContainerEvents(el: HTMLElement | null): void {
  msgContentObserver?.disconnect()
  msgContentObserver = null
  if (!el) return
  el.removeEventListener('scroll', handleMsgScroll)
  el.removeEventListener('wheel', mdRenderer.handleMermaidWheel)
  el.removeEventListener('mousedown', mdRenderer.handleMermaidMouseDown)
  el.removeEventListener('mousedown', mdRenderer.handleMermaidResizeDown)
}

watch(msgContainer, (newEl, oldEl) => {
  if (oldEl && oldEl !== newEl) detachMsgContainerEvents(oldEl)
  if (newEl) attachMsgContainerEvents(newEl)
}, { flush: 'post' })

// ── selectedTables 持久化 ──
watch(selectedTables, (val) => {
  try { sessionStorage.setItem('lastSelectedTables', JSON.stringify(val)) } catch { /* ignore */ }
}, { deep: true })

// ── 生命周期 ──
onMounted(() => {
  const { initTheme } = useTheme()
  initTheme()
  // 首屏为空态欢迎页时先让出主线程，空闲后再加载 markdown/katex/highlight，
  // 避免与首次进入页面的分包下载/渲染争抢资源；有消息渲染时会由 mdReady 自动重渲染。
  const startHeavyDeps = () => { void mdRenderer.initHeavyDeps() }
  if (typeof window.requestIdleCallback === 'function') {
    window.requestIdleCallback(startHeavyDeps, { timeout: 1500 })
  } else {
    window.setTimeout(startHeavyDeps, 300)
  }
  mdRenderer.setupMermaidObserver()
  setSendToAIHandler(handlePromptSendToAI)
  getSysModel()
  loadModelList()
  // 预热文件能力自检（环境解析器可用性/体积上限），用于文件选择阶段的前置校验提示
  void fileUpload.ensureFileSupport()
  void loadConnList().then(() => {
    if (loginSucc.value || !isRemote.value) {
      void loadTableListForSchemas().then(() => {
        const savedTables = sessionStorage.getItem('lastSelectedTables')
        if (savedTables) {
          try {
            const parsedTables = JSON.parse(savedTables)
            if (Array.isArray(parsedTables) && parsedTables.length > 0) {
              selectedTables.value = parsedTables.filter((t: string) => tableList.value.some((tl) => tl.label === t || tl.name === t))
            }
          } catch { /* ignore */ }
        }
      })
    }
  })
  if (loginSucc.value || !isRemote.value) checkClassicViewPermission()
  document.addEventListener('keydown', mdRenderer.handleEscKey)
  document.addEventListener('keydown', mdRenderer.handleMermaidKeyDown)
  document.addEventListener('keyup', mdRenderer.handleMermaidKeyUp)
  document.addEventListener('mousemove', mdRenderer.handleMermaidMouseMove)
  document.addEventListener('mouseup', mdRenderer.handleMermaidMouseUp)
  document.addEventListener('mousemove', mdRenderer.handleMermaidResizeMove)
  document.addEventListener('mouseup', mdRenderer.handleMermaidResizeUp)
  document.addEventListener('click', mdRenderer.handleMermaidToolbarClick)
  window.addEventListener('session-expired', handleSessionExpiredEvent)
  document.addEventListener('click', mdRenderer.handleExportLinkClick)
  document.addEventListener('click', mdRenderer.handleCodeCopyClick)
  const authorization = new URLSearchParams(window.location.search).get('authorization')
  showLoginBtn.value = !authorization
  nextTick(() => { if (msgContainer.value) attachMsgContainerEvents(msgContainer.value) })
  if (window.requestIdleCallback) {
    window.requestIdleCallback(() => preloadVditor(), { timeout: 5000 })
  } else {
    setTimeout(() => preloadVditor(), 3000)
  }
})

onUnmounted(() => {
  document.removeEventListener('keydown', mdRenderer.handleEscKey)
  document.removeEventListener('keydown', mdRenderer.handleMermaidKeyDown)
  document.removeEventListener('keyup', mdRenderer.handleMermaidKeyUp)
  document.removeEventListener('mousemove', mdRenderer.handleMermaidMouseMove)
  document.removeEventListener('mouseup', mdRenderer.handleMermaidMouseUp)
  document.removeEventListener('mousemove', mdRenderer.handleMermaidResizeMove)
  document.removeEventListener('mouseup', mdRenderer.handleMermaidResizeUp)
  document.removeEventListener('click', mdRenderer.handleMermaidToolbarClick)
  window.removeEventListener('session-expired', handleSessionExpiredEvent)
  document.removeEventListener('click', mdRenderer.handleExportLinkClick)
  document.removeEventListener('click', mdRenderer.handleCodeCopyClick)
  detachMsgContainerEvents(_prevMsgEl)
  _prevMsgEl = null
  mdRenderer.teardownMermaidObserver()
  document.body.classList.remove('mermaid-ctrl-held', 'mermaid-dragging')
})
</script>


<style scoped>
/* ========== 外层容器 - 填满整个视口 ========== */
.ai-sql-panel-container {
  height: 100vh;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  background: var(--bg-primary);
}

/* 内容容器：消息区与输入区共用同一居中列宽，随分辨率适度放大 */
.container {
  flex: 1;
  min-height: 0;
  width: 100%;
  max-width: clamp(900px, 52vw, 1500px);
  margin: 0 auto;
  padding: 0 24px;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  background: transparent;
}

/* 消息列表包裹层：承载贴底跟随的悬浮按钮 */
.msg-list-wrapper {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  position: relative;
}

/* 提示词沉淀建议：右下角紧凑提示条，与「回到底部」垂直错开 */
.prompt-suggestion-anchor {
  position: absolute;
  right: 24px;
  bottom: 64px;
  z-index: 6;
  pointer-events: none;
}

.prompt-suggestion-anchor > * {
  pointer-events: auto;
}

.prompt-suggestion-slide-enter-active,
.prompt-suggestion-slide-leave-active {
  transition: opacity 0.25s ease, transform 0.25s ease;
}

.prompt-suggestion-slide-enter-from,
.prompt-suggestion-slide-leave-to {
  opacity: 0;
  transform: translateY(8px);
}

/* 悬浮「回到底部」按钮 */
.back-to-bottom {
  position: absolute;
  right: 24px;
  bottom: 20px;
  width: 36px;
  height: 36px;
  border-radius: 50%;
  background: var(--bg-primary, #fff);
  border: 1px solid var(--border-primary);
  box-shadow: 0 2px 10px rgba(0, 0, 0, 0.15);
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  z-index: 10;
  color: var(--text-secondary, #606266);
  transition: color 0.2s, transform 0.2s, box-shadow 0.2s;
}

.back-to-bottom:hover {
  color: var(--accent-color, #007acc);
  transform: translateY(-2px);
  box-shadow: 0 4px 14px rgba(0, 122, 204, 0.25);
}

/* AI 输出中且用户已离开底部时的新消息提示红点 */
.new-msg-dot {
  position: absolute;
  top: -3px;
  right: -3px;
  width: 9px;
  height: 9px;
  border-radius: 50%;
  background: var(--el-color-danger, #f56c6c);
  animation: msg-dot-pulse 1.2s ease-in-out infinite;
}

@keyframes msg-dot-pulse {
  0%, 100% { opacity: 1; transform: scale(1); }
  50% { opacity: 0.5; transform: scale(0.8); }
}

/* 悬浮按钮出入场动画 */
.fade-up-enter-active,
.fade-up-leave-active {
  transition: opacity 0.2s ease, transform 0.2s ease;
}

.fade-up-enter-from,
.fade-up-leave-to {
  opacity: 0;
  transform: translateY(8px);
}

/* 工具栏：高频工具图标组 + 模式胶囊组 */
.chat-toolbar {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 2px;
  flex-wrap: wrap;
}

.chat-toolbar .el-button {
  margin-left: 0;
}

.toolbar-btn {
  width: 26px;
  height: 26px;
  padding: 0;
  border: none;
  border-radius: 8px;
  background: transparent;
  color: var(--text-tertiary);
  font-weight: 500;
  transition: color 0.15s ease, background-color 0.15s ease;
}

.toolbar-btn:hover,
.toolbar-btn:focus-visible {
  color: var(--accent-color);
  background: var(--bg-hover);
}

/* 录音态：红色图标 */
.toolbar-btn.el-button--danger {
  color: var(--danger-color);
  background: var(--bg-hover);
  border-color: transparent;
}

.toolbar-btn :deep(.el-icon) {
  font-size: 15px;
}

/* 模式入口：分隔线 + 轻量胶囊（高级导出开关 / 经典视图） */
.toolbar-modes {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  margin-left: 4px;
}

.chat-admin-badge {
  margin-right: 2px;
}

.toolbar-divider {
  width: 1px;
  height: 16px;
  background: var(--border-primary);
}

/* 偏好与账户图标：贴近发送键，视觉弱化 */
.toolbar-utility {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  margin-left: auto;
  padding-left: 4px;
}

.toolbar-btn.mode-btn {
  width: auto;
  height: 26px;
  padding: 0 10px;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: 1px solid var(--border-primary);
  border-radius: 999px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
}

.toolbar-btn.mode-btn:hover,
.toolbar-btn.mode-btn:focus-visible {
  color: var(--accent-color);
  border-color: var(--border-inline);
  background: var(--bg-hover);
}

.toolbar-btn.mode-btn.is-on {
  color: var(--accent-color);
  background: var(--bg-active);
  border-color: var(--border-inline);
}

.toolbar-btn.mode-btn :deep(.el-icon) {
  font-size: 13px;
}

:deep(.el-select-dropdown__item.selected) {
  background: linear-gradient(90deg, rgba(0, 122, 204, 0.1) 0%, transparent 100%);
  color: var(--accent-color);
  font-weight: 600;
}

/* 空状态美化 */
:deep(.el-empty) {
  padding: 20px 0;
}

:deep(.el-empty__description) {
  color: var(--text-tertiary);
  font-size: 13px;
}

/* 骨架屏美化 */
:deep(.el-skeleton) {
  border-radius: 8px;
}

:deep(.el-skeleton__item) {
  background: linear-gradient(90deg, var(--bg-hover) 25%, var(--bg-active) 50%, var(--bg-hover) 75%);
  background-size: 200% 100%;
  animation: shimmer 1.5s infinite;
  border-radius: 6px;
}

@keyframes shimmer {
  0% {
    background-position: 200% 0;
  }

  100% {
    background-position: -200% 0;
  }
}

/* 滚动条全局美化 */
:deep(.el-drawer__body) {
  padding: 3px;
  scrollbar-width: thin;
  scrollbar-color: var(--text-tertiary) rgba(0, 0, 0, 0.05);
}

:deep(.el-drawer__header) {
  margin-bottom: 3px;
}

/* Popover 美化 */
:deep(.el-popover) {
  border-radius: 12px;
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.15);
  border: 1px solid var(--border-primary);
}



/* 多条 SQL 批量确认 */
.multi-sql-confirm {
  border: 2px solid var(--warning-color);
  border-radius: 8px;
  padding: 16px;
  background: var(--bg-row-changed);
  margin: 8px 16px;
  flex-shrink: 0;
}
.sql-confirm-item {
  margin: 8px 0;
  padding: 8px;
  background: var(--bg-primary);
  border-radius: 6px;
  border: 1px solid var(--border-primary);
}
.sql-confirm-header {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 6px;
}
.sql-preview-code {
  margin: 0;
  padding: 8px;
  background: var(--bg-secondary);
  border-radius: 4px;
  font-family: 'Consolas', monospace;
  font-size: 12px;
  max-height: 100px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-all;
}

/* 重试确认 */
.retry-confirm-block {
  border: 1px solid var(--warning-color);
  border-radius: 8px;
  padding: 16px;
  background: var(--bg-row-changed);
  margin: 8px 16px;
  flex-shrink: 0;
}

/* 提示词弹窗 */
.prompt-popover-body {
  position: relative;
  display: flex;
  flex-direction: column;
}

.prompt-popover-body .prompt-toolbar {
  flex-shrink: 0;
}

/* 搜索与提取按钮同一行：不额外占用列表上方高度 */
.prompt-popover-body .prompt-toolbar-row {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 4px 8px 8px;
}

.prompt-popover-body .prompt-toolbar-row .prompt-search-input {
  flex: 1;
  min-width: 0;
}

/* 提取按钮悬浮在 Tabs 标题行右侧（标题行高 36px），不占用额外高度 */
.prompt-popover-body .prompt-extract-btn {
  position: absolute;
  top: 6px;
  right: 0;
  z-index: 2;
  height: 24px;
  padding: 0 4px;
  font-size: 12px;
}

.prompt-popover-body .prompt-search-box {
  flex-shrink: 0;
  padding: 4px 8px 8px;
}

.prompt-popover-body .prompt-pagination {
  flex-shrink: 0;
  display: flex;
  justify-content: center;
  padding-top: 4px;
  border-top: 1px solid var(--border-primary);
}

.prompt-popover-body .prompt-pagination :deep(.el-pager li),
.prompt-popover-body .prompt-pagination :deep(.btn-prev),
.prompt-popover-body .prompt-pagination :deep(.btn-next) {
  background: transparent !important;
}

/* 列表高度随内容收缩，超过上限才滚动 */
.prompt-popover-body .prompt-list {
  max-height: 320px;
  overflow-y: auto;
  padding: 0 8px 8px;
}

.prompt-popover-body .prompt-empty {
  text-align: center;
  color: var(--text-tertiary);
  padding: 20px 0;
  font-size: 14px;
}

.prompt-popover-body .prompt-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px;
  border-radius: 8px;
  cursor: pointer;
  transition: background-color 0.15s ease;
  margin-bottom: 2px;
}

.prompt-popover-body .prompt-item:hover {
  background: var(--bg-hover);
}

.prompt-popover-body .prompt-item-info {
  flex: 1;
  min-width: 0;
}

.prompt-popover-body .prompt-item-title {
  font-size: 14px;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-weight: 500;
}

.prompt-popover-body .prompt-item-sub {
  display: flex;
  align-items: center;
  gap: 4px;
  font-size: 12px;
  color: var(--text-tertiary);
  margin-top: 2px;
}

.prompt-popover-body .prompt-item-actions {
  display: flex;
  gap: 0;
  opacity: 0;
  transition: opacity 0.2s;
  flex-shrink: 0;
}

.prompt-popover-body .prompt-item-actions .el-button {
  padding: 4px;
  margin-left: 0 !important;
}

.prompt-popover-body .prompt-item:hover .prompt-item-actions {
  opacity: 1;
}

.prompt-detail-meta {
  margin-bottom: 8px;
}

.prompt-detail-meta-label {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  margin-bottom: 6px;
}

.prompt-detail-meta-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  max-height: 120px;
  overflow-y: auto;
}

.prompt-detail-content {
  max-height: 50vh;
  overflow-y: auto;
}

/* ========== 技能导出排队状态条 ========== */
.skill-queue-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0 0 8px;
  padding: 8px 12px;
  border-radius: 10px;
  background: var(--bg-active);
  border: 1px solid var(--border-inline);
  color: var(--text-secondary);
  font-size: 13px;
}

.skill-queue-text {
  flex: 1;
  min-width: 0;
}

@media (max-width: 768px) {
  .container {
    padding: 0 12px;
  }

  .prompt-suggestion-anchor {
    right: 12px;
    bottom: 60px;
  }

  .back-to-bottom {
    right: 12px;
    bottom: 16px;
  }
}

@media (prefers-reduced-motion: reduce) {
  .prompt-suggestion-slide-enter-active,
  .prompt-suggestion-slide-leave-active,
  .fade-up-enter-active,
  .fade-up-leave-active {
    transition: none;
  }

  .new-msg-dot {
    animation: none;
  }
}
</style>
