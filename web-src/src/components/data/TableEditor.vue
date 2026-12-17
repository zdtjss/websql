<template>
    <el-tabs v-model="activeName" type="card" class="table-editor-tabs" @tab-click="loadData">
        <el-tab-pane label="字段" name="colums">
            <div class="tab-body">
            <div class="tab-toolbar">
                <el-button size="small" @click="addColAtEnd">添加字段</el-button>
                <el-button size="small" type="danger" :disabled="selectedColumns.length === 0" @click="batchDelCols">删除选中</el-button>
                <el-button size="small" type="warning" plain :disabled="!columnOrderDirty || hasNewCol" @click="saveColumnOrder">保存顺序</el-button>
                <el-button size="small" :disabled="!columnOrderDirty" @click="resetColumnOrder">重置顺序</el-button>
            </div>
            <div class="tab-table">
            <el-table :data="columnList" style="width: 100%" class="col-table" height="100%" ref="colTableRef"
                :row-class-name="rowClassName" @selection-change="onColSelectionChange"
                @dragover="onTableDragOver" @drop="onTableDrop" @dragend="onDragEnd">
                <el-table-column type="selection" width="40" />
                <el-table-column width="36" align="center">
                    <template #default="scope">
                        <el-icon v-if="!scope.row.isNew" class="drag-handle" :size="14" title="拖拽调整字段顺序"
                            draggable="true" @dragstart="onDragStart($event, scope.row)">
                            <Rank />
                        </el-icon>
                    </template>
                </el-table-column>
                <el-table-column label="名称" width="240" resizable>
                    <template #default="scope">
                        <el-input v-if="scope.row.isNew" v-model="scope.row.columnName" size="small" />
                        <div v-if="!scope.row.isNew && !scope.row.onColumnNameEdit" class="column_name" @dblclick="scope.row.onColumnNameEdit = true">
                            <span>{{ scope.row.columnName }}</span>
                            <span class="modify_icon">
                                <el-icon :size="12" style="cursor: pointer;" title="修改名称"
                                    @click="scope.row.onColumnNameEdit = true">
                                    <Edit />
                                </el-icon>
                            </span>
                        </div>
                        <div v-if="scope.row.onColumnNameEdit" style="display:flex;align-items:center;gap:3px;">
                            <el-input v-model="scope.row.columnName" style="flex:1;min-width:100px;" size="small" />
                            <el-icon class="edit-action edit-save" title="保存" :size="14" @click="modifyColumnName(scope.row.idx, scope.row.columnName)"><Check /></el-icon>
                            <el-icon class="edit-action edit-cancel" title="取消" :size="14" @click="scope.row.onColumnNameEdit = false; scope.row.columnName = columnListOrigin[scope.row.idx].columnName"><Refresh /></el-icon>
                        </div>
                    </template>
                </el-table-column>
                <el-table-column label="类型" width="210" resizable>
                    <template #default="scope">
                        <el-autocomplete
                            v-if="scope.row.isNew"
                            v-model="scope.row.columnType"
                            :fetch-suggestions="queryTypeOptions"
                            style="width:100%;"
                            size="small"
                            clearable
                            placeholder="类型"
                        />
                        <div v-if="!scope.row.isNew && !scope.row.onColumnTypeEdit" class="column_type" @dblclick="scope.row.onColumnTypeEdit = true">
                            <span>{{ scope.row.columnType }}</span>
                            <span class="modify_icon">
                                <el-icon :size="12" style="cursor: pointer;" title="修改类型"
                                    @click="scope.row.onColumnTypeEdit = true">
                                    <Edit />
                                </el-icon>
                            </span>
                        </div>
                        <div v-if="scope.row.onColumnTypeEdit" style="display:flex;align-items:center;gap:3px;">
                            <el-autocomplete
                                v-model="scope.row.columnType"
                                :fetch-suggestions="queryTypeOptions"
                                style="flex:1;min-width:100px;"
                                size="small"
                                clearable
                            />
                            <el-icon class="edit-action edit-save" title="保存" :size="14" @click="modifyColumnType(scope.row.idx, scope.row.columnType)"><Check /></el-icon>
                            <el-icon class="edit-action edit-cancel" title="取消" :size="14" @click="scope.row.onColumnTypeEdit = false; scope.row.columnType = columnListOrigin[scope.row.idx].columnType"><Refresh /></el-icon>
                        </div>
                    </template>
                </el-table-column>
                <el-table-column label="默认值" width="140" resizable>
                    <template #default="scope">
                        <el-input v-if="scope.row.isNew" v-model="scope.row.columnDefault" size="small" placeholder="NULL" />
                        <div v-if="!scope.row.isNew && !scope.row.onColumnDefaultEdit" class="column_default" @dblclick="scope.row.onColumnDefaultEdit = true">
                            <span>{{ scope.row.columnDefault ?? 'NULL' }}</span>
                            <span class="modify_icon">
                                <el-icon :size="12" style="cursor: pointer;" title="修改默认值"
                                    @click="scope.row.onColumnDefaultEdit = true">
                                    <Edit />
                                </el-icon>
                            </span>
                        </div>
                        <div v-if="scope.row.onColumnDefaultEdit" style="display:flex;align-items:center;gap:3px;">
                            <el-input v-model="scope.row.columnDefault" style="flex:1;min-width:60px;" size="small" placeholder="NULL" />
                            <el-icon class="edit-action edit-save" title="保存" :size="14" @click="modifyColumnDefault(scope.row.idx, scope.row.columnDefault)"><Check /></el-icon>
                            <el-icon class="edit-action edit-cancel" title="取消" :size="14" @click="scope.row.onColumnDefaultEdit = false; scope.row.columnDefault = columnListOrigin[scope.row.idx].columnDefault"><Refresh /></el-icon>
                        </div>
                    </template>
                </el-table-column>
                <el-table-column label="可空" width="80" resizable>
                    <template #default="scope">
                        <el-switch v-model="scope.row.isNullable" class="ml-2" :disabled="scope.row.columnKey === 'PRI'"
                            style="margin-left: 10px; --el-switch-on-color: #13ce66;" active-value="YES"
                            inactive-value="NO" />
                    </template>
                </el-table-column>
                <el-table-column label="注释" resizable min-width="200">
                    <template #default="scope">
                        <el-input v-if="scope.row.isNew" v-model="scope.row.columnComment" size="small" type="textarea" autosize />
                        <div v-if="!scope.row.isNew && !scope.row.onColumnCommentEdit" class="column_comment" @dblclick="scope.row.onColumnCommentEdit = true">
                            <span>{{ scope.row.columnComment }}</span>
                            <span class="modify_icon">
                                <el-icon :size="12" style="cursor: pointer;" title="修改注释"
                                    @click="scope.row.onColumnCommentEdit = true">
                                    <Edit />
                                </el-icon>
                            </span>
                        </div>
                        <div v-if="scope.row.onColumnCommentEdit" style="display:flex;align-items:center;gap:3px;">
                            <el-input v-model="scope.row.columnComment" style="flex:1;min-width:100px;" size="small"
                                type="textarea" autosize />
                            <el-icon class="edit-action edit-save" title="保存" :size="14" @click="modifyColumnComment(scope.row.idx, scope.row.columnComment)"><Check /></el-icon>
                            <el-icon class="edit-action edit-cancel" title="取消" :size="14" @click="scope.row.onColumnCommentEdit = false; scope.row.columnComment = columnListOrigin[scope.row.idx].columnComment"><Refresh /></el-icon>
                        </div>
                    </template>
                </el-table-column>
                <el-table-column label="操作" width="100" resizable>
                    <template #default="scope">
                        <div v-if="scope.row.isNew" style="display:flex;align-items:center;gap:4px;">
                            <el-button size="small" type="primary" @click="doColAdd(scope.row)">保存</el-button>
                            <el-button size="small" @click="cancelAdd(scope.row.idx)">取消</el-button>
                        </div>
                    </template>
                </el-table-column>
            </el-table>
            </div>
            </div>
        </el-tab-pane>
        <el-tab-pane label="索引" name="indexes">
            <div class="tab-body">
            <div class="tab-toolbar">
                <el-button size="small" @click="showAddIndexDialog">新建索引</el-button>
            </div>
            <div class="tab-table">
            <el-table :data="indexList" style="width: 100%" class="col-table" row-key="rowKey" height="100%">
                <el-table-column label="索引名" width="200" resizable>
                    <template #default="scope">
                        <div v-if="!scope.row.onNameEdit" class="column_comment" @dblclick="scope.row.onNameEdit = true; scope.row._editName = scope.row.indexName">
                            <span>{{ scope.row.indexName }}</span>
                        </div>
                        <div v-else>
                            <el-input v-model="scope.row._editName" size="small" style="width: 150px;" />
                            <el-icon title="保存" style="cursor: pointer;margin-left:4px;margin-right:4px;" :size="12"
                                @click="renameIndex(scope.row)"><Check /></el-icon>
                            <el-icon title="取消" style="cursor: pointer;" :size="12"
                                @click="scope.row.onNameEdit = false"><Refresh /></el-icon>
                        </div>
                    </template>
                </el-table-column>
                <el-table-column prop="columnName" label="字段" width="200" resizable />
                <el-table-column label="唯一" width="80" resizable>
                    <template #default="scope">
                        <span>{{ scope.row.nonUnique == 0 ? '是' : '否' }}</span>
                    </template>
                </el-table-column>
                <el-table-column prop="seqInIndex" label="序号" width="60" resizable />
                <el-table-column prop="indexType" label="类型" width="120" resizable />
                <el-table-column label="注释" resizable>
                    <template #default="scope">
                        <div v-if="!scope.row.onCommentEdit" class="column_comment" @dblclick="scope.row.onCommentEdit = true; scope.row._editComment = scope.row.indexComment">
                            <span>{{ scope.row.indexComment || '-' }}</span>
                            <span class="modify_icon">
                                <el-icon :size="12" style="cursor: pointer;" title="修改注释"
                                    @click="scope.row.onCommentEdit = true; scope.row._editComment = scope.row.indexComment">
                                    <Edit />
                                </el-icon>
                            </span>
                        </div>
                        <div v-else>
                            <el-input v-model="scope.row._editComment" size="small" style="width: 140px;" />
                            <el-icon title="保存" style="cursor: pointer;margin-left:4px;margin-right:4px;" :size="12"
                                @click="saveIndexComment(scope.row)"><Check /></el-icon>
                            <el-icon title="取消" style="cursor: pointer;" :size="12"
                                @click="scope.row.onCommentEdit = false"><Refresh /></el-icon>
                        </div>
                    </template>
                </el-table-column>
                <el-table-column label="操作" width="70" resizable>
                    <template #default="scope">
                        <el-popconfirm :title="'删除索引 ' + scope.row.indexName + '？'" hide-after="0" @confirm="dropIndex(scope.row.indexName)">
                            <template #reference>
                                <el-icon title="删除索引" style="cursor: pointer;" :size="14">
                                    <Delete />
                                </el-icon>
                            </template>
                        </el-popconfirm>
                    </template>
                </el-table-column>
            </el-table>
            </div>
            </div>
        </el-tab-pane>

        <el-tab-pane label="外键" name="foreignKeys">
            <div style="margin-bottom: 8px;">
                <el-button size="small" @click="showAddFkDialog">新建外键</el-button>
            </div>
            <el-table :data="foreignKeyList" style="width: 100%" class="col-table" v-loading="fkLoading">
                <el-table-column prop="constraintName" label="约束名" min-width="180" show-overflow-tooltip resizable />
                <el-table-column prop="columnName" label="本表字段" width="160" resizable />
                <el-table-column prop="referencedTable" label="引用表" width="160" resizable />
                <el-table-column prop="referencedColumn" label="引用字段" width="160" resizable />
                <el-table-column prop="updateRule" label="ON UPDATE" width="120" resizable>
                    <template #default="scope">
                        <el-tag size="small" :type="ruleTagType(scope.row.updateRule)">{{ scope.row.updateRule || '-' }}</el-tag>
                    </template>
                </el-table-column>
                <el-table-column prop="deleteRule" label="ON DELETE" width="120" resizable>
                    <template #default="scope">
                        <el-tag size="small" :type="ruleTagType(scope.row.deleteRule)">{{ scope.row.deleteRule || '-' }}</el-tag>
                    </template>
                </el-table-column>
                <el-table-column label="操作" width="70" resizable>
                    <template #default="scope">
                        <el-popconfirm :title="'删除外键 ' + scope.row.constraintName + '？'" hide-after="0" @confirm="dropForeignKey(scope.row.constraintName)">
                            <template #reference>
                                <el-icon title="删除外键" style="cursor: pointer;" :size="14">
                                    <Delete />
                                </el-icon>
                            </template>
                        </el-popconfirm>
                    </template>
                </el-table-column>
            </el-table>
            <el-empty v-if="!fkLoading && foreignKeyList.length === 0" description="该表没有外键" />
        </el-tab-pane>

        <el-tab-pane label="选项" name="option">
            <div v-if="editableOptions.length > 0" style="padding: 10px;">
                <el-table :data="editableOptions" border size="small" style="width: 100%;">
                    <el-table-column label="选项" width="160" resizable>
                        <template #default="scope">{{ optionLabel(scope.row.key) }}</template>
                    </el-table-column>
                    <el-table-column label="值" resizable>
                        <template #default="scope">
                            <div v-if="!scope.row.editing" class="column_comment" @dblclick="scope.row.editing = true; scope.row._edit = scope.row.value">
                                <span>{{ scope.row.value ?? '-' }}</span>
                                <span v-if="EDITABLE_OPTIONS.has(scope.row.key)" class="modify_icon">
                                    <el-icon :size="12" style="cursor: pointer;" title="修改"
                                        @click="scope.row.editing = true; scope.row._edit = scope.row.value">
                                        <Edit />
                                    </el-icon>
                                </span>
                            </div>
                            <div v-else style="display:flex;align-items:center;gap:4px;">
                                <el-select v-if="scope.row.key === 'ENGINE'" v-model="scope.row._edit" size="small" style="width:160px;">
                                    <el-option v-for="e in ENGINE_OPTIONS" :key="e" :label="e" :value="e" />
                                </el-select>
                                <el-select v-else-if="scope.row.key === 'TABLE_COLLATION'" v-model="scope.row._edit" size="small" filterable style="width:220px;">
                                    <el-option v-for="c in COLLATION_OPTIONS" :key="c" :label="c" :value="c" />
                                </el-select>
                                <el-select v-else-if="scope.row.key === 'CHARACTER_SET_NAME'" v-model="scope.row._edit" size="small" filterable style="width:180px;">
                                    <el-option v-for="c in CHARSET_OPTIONS" :key="c" :label="c" :value="c" />
                                </el-select>
                                <el-input v-else v-model="scope.row._edit" size="small" style="width:200px;" />
                                <el-icon title="保存" style="cursor:pointer;" :size="12" @click="saveOption(scope.row)"><Check /></el-icon>
                                <el-icon title="取消" style="cursor:pointer;" :size="12" @click="scope.row.editing = false"><Refresh /></el-icon>
                            </div>
                        </template>
                    </el-table-column>
                </el-table>
            </div>
            <el-empty v-else description="暂不支持" />
        </el-tab-pane>

        <el-tab-pane label="统计" name="statistics">
            <div v-if="Object.keys(tableStatsData).length > 0" style="padding: 10px;">
                <el-descriptions :column="2" border>
                    <el-descriptions-item v-for="(val, key) in tableStatsData" :key="key" :label="statsLabel(key)">
                        {{ formatStatsValue(key, val) }}
                    </el-descriptions-item>
                </el-descriptions>
            </div>
            <el-empty v-else description="暂不支持" />
        </el-tab-pane>

        <el-tab-pane label="DDL" name="showCreate">
            <el-icon style="margin-top: 0px;position: absolute;right: 18px;cursor: pointer;z-index: 9999999;" size="16" @click="copyCreateScript">
                <CopyDocument />
            </el-icon>
            <div style="font-size: 18px;width: 100%; height: 100%;overflow-y: auto;overflow-x: hidden;">
                <pre><code class="language-sql" v-bind:innerHTML="tableCreateDdl" ref="tableCreateDdlRef"></code></pre>
            </div>
        </el-tab-pane>
    </el-tabs>

    <!-- 新建索引对话框 -->
    <el-dialog v-model="addIndexDialogVisible" title="新建索引" width="500px" :draggable="true" destroy-on-close>
        <el-form label-width="80px">
            <el-form-item label="索引名">
                <el-input v-model="newIndex.name" placeholder="idx_xxx" />
            </el-form-item>
            <el-form-item label="类型">
                <el-select v-model="newIndex.type" style="width: 100%;">
                    <el-option label="普通索引" value="INDEX" />
                    <el-option label="唯一索引" value="UNIQUE" />
                </el-select>
            </el-form-item>
            <el-form-item label="字段">
                <el-select v-model="newIndex.columns" multiple style="width: 100%;" placeholder="选择字段">
                    <el-option v-for="col in columnListOrigin" :key="col.columnName" :label="col.columnName" :value="col.columnName" />
                </el-select>
            </el-form-item>
        </el-form>
        <template #footer>
            <el-button @click="addIndexDialogVisible = false">取消</el-button>
            <el-button type="primary" @click="createIndex">创建</el-button>
        </template>
    </el-dialog>

    <!-- 新建外键对话框 -->
    <el-dialog v-model="addFkDialogVisible" title="新建外键" width="550px" :draggable="true" destroy-on-close>
        <el-form label-width="100px">
            <el-form-item label="约束名">
                <el-input v-model="newFk.constraintName" placeholder="fk_xxx" />
            </el-form-item>
            <el-form-item label="本表字段">
                <el-select v-model="newFk.columnName" style="width: 100%;" placeholder="选择字段">
                    <el-option v-for="col in columnListOrigin" :key="col.columnName" :label="col.columnName" :value="col.columnName" />
                </el-select>
            </el-form-item>
            <el-form-item label="引用表">
                <el-input v-model="newFk.referencedTable" placeholder="引用的表名" />
            </el-form-item>
            <el-form-item label="引用字段">
                <el-input v-model="newFk.referencedColumn" placeholder="引用的字段名" />
            </el-form-item>
            <el-form-item label="ON UPDATE">
                <el-select v-model="newFk.updateRule" style="width: 100%;">
                    <el-option label="RESTRICT" value="RESTRICT" />
                    <el-option label="CASCADE" value="CASCADE" />
                    <el-option label="SET NULL" value="SET NULL" />
                    <el-option label="NO ACTION" value="NO ACTION" />
                </el-select>
            </el-form-item>
            <el-form-item label="ON DELETE">
                <el-select v-model="newFk.deleteRule" style="width: 100%;">
                    <el-option label="RESTRICT" value="RESTRICT" />
                    <el-option label="CASCADE" value="CASCADE" />
                    <el-option label="SET NULL" value="SET NULL" />
                    <el-option label="NO ACTION" value="NO ACTION" />
                </el-select>
            </el-form-item>
        </el-form>
        <template #footer>
            <el-button @click="addFkDialogVisible = false">取消</el-button>
            <el-button type="primary" @click="createForeignKey">创建</el-button>
        </template>
    </el-dialog>

    <!-- 表结构变更预览：服务端生成方言 DDL，用户确认后再执行 -->
    <el-dialog v-model="ddlPreviewVisible" :title="ddlPreviewTitle" width="720px" :draggable="true" destroy-on-close>
        <el-alert v-if="ddlPreviewWarnings.length" type="warning" :closable="false" show-icon style="margin-bottom: 10px;">
            <div v-for="(w, i) in ddlPreviewWarnings" :key="i">{{ w }}</div>
        </el-alert>
        <div class="ddl-preview-label">即将执行的 SQL（不可回滚）</div>
        <pre class="ddl-preview-sql">{{ ddlPreviewSql }}</pre>
        <template #footer>
            <el-button @click="ddlPreviewVisible = false">取消</el-button>
            <el-button type="primary" :loading="ddlApplying" @click="confirmApplyDdl">确认执行</el-button>
        </template>
    </el-dialog>
</template>
<script setup>
import { computed, ref, useTemplateRef, watch } from 'vue'
import { Check, CopyDocument, Delete, Edit, Rank, Refresh } from '@element-plus/icons-vue'
import http from '@/api/index'
import { useDbSchemaStore } from '@/stores/dbSchema'
const dbSchemaProxy = useDbSchemaStore()
import { format } from 'sql-formatter'
import { highlightSql } from '@/utils/lazyDeps'
import copyToClipboard from '@/utils/copy-to-clipboard'
import { getSqlDialect } from '@/utils/sqlHelper'
import { applyDdl, planDdl } from '@/api/sql'
import { handleError } from '@/utils/errorHandler'

const activeName = ref("colums")

let columnListOrigin = []
const columnList = ref([])
const tableCreateDdl = ref("")
const tableCreateDdlRef = useTemplateRef('tableCreateDdlRef')

const indexList = ref([])
const tableOptionsData = ref({})
const tableStatsData = ref({})

const foreignKeyList = ref([])
const fkLoading = ref(false)

const selectedColumns = ref([])
const colTableRef = useTemplateRef('colTableRef')
const columnOrderDirty = ref(false)
let dragColIdx = null
const hasNewCol = computed(() => columnList.value.some(c => c.isNew))

const addIndexDialogVisible = ref(false)
const newIndex = ref({ name: "", type: "INDEX", columns: [] })

const addFkDialogVisible = ref(false)
const newFk = ref({ constraintName: "", columnName: "", referencedTable: "", referencedColumn: "", updateRule: "RESTRICT", deleteRule: "RESTRICT" })

// computed list for editable options table
const editableOptions = ref([])

// keys that can be modified via ALTER TABLE
const EDITABLE_OPTIONS = new Set(['TABLE_COMMENT', 'ENGINE', 'TABLE_COLLATION', 'CHARACTER_SET_NAME', 'AUTO_INCREMENT'])

const ENGINE_OPTIONS = ['InnoDB', 'MyISAM', 'MEMORY', 'CSV', 'ARCHIVE', 'BLACKHOLE', 'NDB']

const CHARSET_OPTIONS = [
    'utf8mb4', 'utf8', 'latin1', 'gbk', 'gb2312', 'ascii',
    'binary', 'utf16', 'utf32', 'ucs2', 'cp1251', 'cp1256',
]

const COLLATION_OPTIONS = [
    'utf8mb4_general_ci', 'utf8mb4_unicode_ci', 'utf8mb4_bin',
    'utf8mb4_0900_ai_ci', 'utf8mb4_0900_as_cs',
    'utf8_general_ci', 'utf8_unicode_ci', 'utf8_bin',
    'latin1_swedish_ci', 'latin1_general_ci', 'latin1_bin',
    'gbk_chinese_ci', 'gbk_bin',
    'gb2312_chinese_ci', 'ascii_general_ci', 'ascii_bin',
]

const COL_TYPE_OPTIONS = [
    'VARCHAR', 'CHAR', 'INT', 'BIGINT', 'TINYINT', 'SMALLINT',
    'FLOAT', 'DOUBLE', 'DECIMAL', 'TEXT', 'LONGTEXT', 'MEDIUMTEXT',
    'DATETIME', 'DATE', 'TIME', 'TIMESTAMP',
    'BOOLEAN', 'BLOB', 'LONGBLOB', 'MEDIUMBLOB',
    'ENUM', 'SET', 'JSON', 'YEAR',
    'VARCHAR2', 'NUMBER', 'CLOB', 'NCLOB', 'RAW',
    'NVARCHAR2', 'LONG', 'BFILE', 'ROWID', 'UROWID',
    'INTERVAL YEAR TO MONTH', 'INTERVAL DAY TO SECOND',
    'TIMESTAMP WITH TIME ZONE', 'TIMESTAMP WITH LOCAL TIME ZONE',
]

function getDbType() {
    return (tableMeta.dbType || dbSchemaProxy.getDbType(tableMeta.schema) || '').toLowerCase()
}

function isOracle() { return getDbType() === 'oracle' }
function isMysql() { return getDbType() === 'mysql' }

function quoteIdent(name) {
    if (isOracle()) return '"' + (name || '').toUpperCase() + '"'
    return '`' + name + '`'
}

function escapeStr(str) {
    return (str || '').replace(/'/g, "''")
}

// 当前列的完整定义（类型/可空性/默认值/注释），交给服务端生成方言 DDL。
function currentColumnDef(col, overrides = {}) {
    const nullable = typeof col.isNullable === 'boolean'
        ? col.isNullable
        : col.isNullable === undefined || col.isNullable === null || col.isNullable === ''
            ? undefined
            : String(col.isNullable).toUpperCase() !== 'NO'
    return {
        name: col.columnName || '',
        type: col.columnType || '',
        nullable,
        default: col.columnDefault ?? null,
        comment: col.columnComment || '',
        ...overrides,
    }
}

// 表结构变更预览状态
const ddlPreviewVisible = ref(false)
const ddlPreviewTitle = ref('')
const ddlPreviewSql = ref('')
const ddlPreviewWarnings = ref([])
const ddlApplying = ref(false)
let pendingDdlPlan = null
let pendingDdlSuccess = null

// 统一的 DDL 入口：服务端生成计划 → 用户确认 SQL → 按计划执行。
// 不再在前端拼 SQL：方言差异（默认值表达式、NOT NULL、标识符转义）统一由服务端处理。
async function applyDdlChanges(changes, actionLabel, onSuccess) {
    if (!changes || changes.length === 0) return
    let plan = null
    try {
        const resp = await planDdl({
            connId: tableMeta.connId,
            schema: tableMeta.schema,
            table: tableMeta.tableName,
            changes,
        })
        plan = resp?.data?.data
    } catch (e) {
        handleError(e, `${actionLabel}（生成预览）`)
        return
    }

    if (!plan || !plan.statements || plan.statements.length === 0) {
        const detail = plan?.unsupported?.length
            ? `当前数据库不支持：${plan.unsupported.join(', ')}`
            : '未生成任何语句'
        ElMessage({
            message: `${actionLabel}：${detail}。请在 SQL 编辑器中重建表后迁移数据`,
            type: 'warning',
        })
        return
    }

    pendingDdlPlan = plan
    pendingDdlSuccess = onSuccess
    ddlPreviewTitle.value = `${actionLabel} - 确认执行`
    ddlPreviewSql.value = plan.statements.map(s => s.sql).join(';\n')
    ddlPreviewWarnings.value = [
        ...(plan.warnings || []),
        ...plan.statements.filter(s => s.message).map(s => s.message),
    ]
    ddlPreviewVisible.value = true
}

async function confirmApplyDdl() {
    if (!pendingDdlPlan) return
    ddlApplying.value = true
    try {
        const resp = await applyDdl({
            planId: pendingDdlPlan.planId,
            connId: tableMeta.connId,
            schema: tableMeta.schema,
        })
        const data = resp?.data?.data
        if (data?.partial) {
            // 已部分生效：DDL 不可回滚，必须把“到哪里失败了”告诉用户
            const failedSql = data?.failed?.sql ? `\n失败语句：${data.failed.sql}` : ''
            ElMessage({
                message: `部分执行成功（${data.executed?.length || 0} 条），后续语句失败：${data.error || '未知错误'}${failedSql}`,
                type: 'error',
                duration: 8000,
            })
        } else {
            ElMessage({ message: '表结构已更新', type: 'success' })
        }
        ddlPreviewVisible.value = false
        if (pendingDdlSuccess) pendingDdlSuccess()
    } catch (e) {
        handleError(e, '执行表结构变更')
    } finally {
        ddlApplying.value = false
        pendingDdlPlan = null
        pendingDdlSuccess = null
    }
}

function queryTypeOptions(queryString, cb) {
    const results = COL_TYPE_OPTIONS
        .filter(t => t.toLowerCase().includes((queryString || '').toLowerCase()))
        .map(t => ({ value: t }))
    cb(results)
}

const { tableMeta } = defineProps({
    tableMeta: Object,
})

const emit = defineEmits(['tableDrop'])

watch(() => tableMeta, (newVal, oldVal) => {
    if (newVal && newVal !== oldVal) {
        tableCreateDdl.value = ""
        activeName.value = 'colums'
        loadData('colums')
    }
}, { deep: true, immediate: true });

function getPostBody() {
    return { connId: tableMeta.connId, schema: tableMeta.schema, tableName: tableMeta.tableName }
}

function loadData(pane) {
    if (!tableMeta || !tableMeta.connId) return
    // el-tabs @tab-click passes a TabsPaneContext; paneName is the tab's name value
    const name = pane?.paneName ?? pane?.props?.name ?? pane
    if (name === "colums") {
        http.post("/listTableColumns", getPostBody())
            .then((resp) => {
                columnList.value = resp.data.data
                for (let i = 0; i < columnList.value.length; i++) {
                    columnList.value[i]['idx'] = i
                }
                columnListOrigin = JSON.parse(JSON.stringify(columnList.value))
                columnOrderDirty.value = false
            })
    } else if (name === "indexes") {
        loadIndexes()
    } else if (name === "foreignKeys") {
        loadForeignKeys()
    } else if (name === "option") {
        loadOptions()
    } else if (name === "statistics") {
        loadStatistics()
    } else if (name === "showCreate") {
        loadCreateDdl()
    }
}

function loadIndexes() {
    return http.post("/listIndexes", getPostBody())
        .then((resp) => {
            const raw = resp.data.data || []
            indexList.value = raw.map((r, i) => ({
                rowKey: i,
                indexName: r.INDEX_NAME || r.index_name || r.indexName,
                columnName: r.COLUMN_NAME || r.column_name || r.columnName,
                nonUnique: r.NON_UNIQUE ?? r.non_unique ?? r.nonUnique,
                seqInIndex: r.SEQ_IN_INDEX || r.seq_in_index || r.seqInIndex,
                indexType: r.INDEX_TYPE || r.index_type || r.indexType,
                indexComment: r.INDEX_COMMENT || r.index_comment || r.indexComment || '',
            }))
            return indexList.value
        })
}

function loadForeignKeys() {
    const dbType = getDbType()
    let sql = ''
    if (dbType === 'mysql') {
        sql = `SELECT k.CONSTRAINT_NAME, k.COLUMN_NAME, k.REFERENCED_TABLE_NAME, k.REFERENCED_COLUMN_NAME, r.UPDATE_RULE, r.DELETE_RULE FROM information_schema.KEY_COLUMN_USAGE k JOIN information_schema.REFERENTIAL_CONSTRAINTS r ON k.CONSTRAINT_NAME = r.CONSTRAINT_NAME AND k.CONSTRAINT_SCHEMA = r.CONSTRAINT_SCHEMA WHERE k.TABLE_SCHEMA = '${tableMeta.schema}' AND k.TABLE_NAME = '${tableMeta.tableName}' AND k.REFERENCED_TABLE_NAME IS NOT NULL`
    } else if (dbType === 'sqlite') {
        sql = `PRAGMA foreign_key_list('${tableMeta.tableName}')`
    } else if (dbType === 'oracle') {
        sql = `SELECT a.constraint_name, a.column_name, c_pk.table_name AS referenced_table_name, c_pk.column_name AS referenced_column_name, c.update_rule, c.delete_rule FROM all_cons_columns a JOIN all_constraints c ON a.constraint_name = c.constraint_name AND a.owner = c.owner JOIN all_cons_columns c_pk ON c.r_constraint_name = c_pk.constraint_name AND c.r_owner = c_pk.owner WHERE c.constraint_type = 'R' AND c.table_name = '${(tableMeta.tableName || '').toUpperCase()}' AND c.owner = '${(tableMeta.schema || '').toUpperCase()}'`
    }
    if (!sql) {
        foreignKeyList.value = []
        return
    }
    fkLoading.value = true
    const params = new URLSearchParams()
    params.append('connId', tableMeta.connId)
    params.append('schema', tableMeta.schema)
    params.append('sql', sql)
    params.append('maxLine', '100')
    return http.post('/execSQL', params)
        .then((resp) => {
            const data = resp.data.data?.data || []
            if (dbType === 'sqlite') {
                foreignKeyList.value = data.map(r => ({
                    constraintName: 'FK_' + r.id,
                    columnName: r.from,
                    referencedTable: r.table,
                    referencedColumn: r.to,
                    updateRule: r.on_update || 'NO ACTION',
                    deleteRule: r.on_delete || 'NO ACTION',
                }))
            } else if (dbType === 'oracle') {
                foreignKeyList.value = data.map(r => ({
                    constraintName: r.CONSTRAINT_NAME || r.constraint_name,
                    columnName: r.COLUMN_NAME || r.column_name,
                    referencedTable: r.REFERENCED_TABLE_NAME || r.referenced_table_name,
                    referencedColumn: r.REFERENCED_COLUMN_NAME || r.referenced_column_name,
                    updateRule: r.UPDATE_RULE || r.update_rule || 'NO ACTION',
                    deleteRule: r.DELETE_RULE || r.delete_rule || 'NO ACTION',
                }))
            } else {
                foreignKeyList.value = data.map(r => ({
                    constraintName: r.CONSTRAINT_NAME || r.constraint_name || r.CONSTRAINT_NAME,
                    columnName: r.COLUMN_NAME || r.column_name || r.COLUMN_NAME,
                    referencedTable: r.REFERENCED_TABLE_NAME || r.referenced_table_name || r.REFERENCED_TABLE_NAME,
                    referencedColumn: r.REFERENCED_COLUMN_NAME || r.referenced_column_name || r.REFERENCED_COLUMN_NAME,
                    updateRule: r.UPDATE_RULE || r.update_rule || r.UPDATE_RULE || '-',
                    deleteRule: r.DELETE_RULE || r.delete_rule || r.DELETE_RULE || '-',
                }))
            }
            return foreignKeyList.value
        })
        .catch(() => { foreignKeyList.value = [] })
        .finally(() => { fkLoading.value = false })
}

function ruleTagType(rule) {
    if (!rule) return 'info'
    const r = rule.toUpperCase()
    if (r === 'CASCADE') return 'danger'
    if (r === 'SET NULL') return 'warning'
    if (r === 'RESTRICT' || r === 'NO ACTION') return ''
    return 'info'
}

function loadOptions() {
    http.post("/tableOptions", getPostBody())
        .then((resp) => {
            tableOptionsData.value = resp.data.data || {}
            const options = Object.entries(tableOptionsData.value).map(([key, value]) => ({
                key, value, editing: false, _edit: value
            }))
            // Extract CHARACTER_SET_NAME from TABLE_COLLATION
            const collation = tableOptionsData.value['TABLE_COLLATION']
            if (collation) {
                const charset = collation.split('_')[0]
                options.push({
                    key: 'CHARACTER_SET_NAME',
                    value: charset,
                    editing: false,
                    _edit: charset
                })
            }
            editableOptions.value = options
        })
}

function loadStatistics() {
    http.post("/tableStatistics", getPostBody())
        .then((resp) => { tableStatsData.value = resp.data.data || {} })
}

function loadCreateDdl() {
    let sqlStr = ""
    if (isOracle()) {
        sqlStr = "select dbms_metadata.get_ddl('TABLE','" + tableMeta.tableName.toUpperCase() + "') from dual"
    } else if (isMysql()) {
        sqlStr = "show create table `" + tableMeta.tableName + "`"
    } else {
        tableCreateDdl.value = "暂不支持"
        return
    }
    const params = new URLSearchParams()
    params.append("connId", tableMeta.connId)
    params.append("schema", tableMeta.schema)
    params.append("sql", sqlStr)
    params.append("maxLine", 1)
    http.post("/execSQL", params)
        .then((resp) => {
            const data = resp.data.data.data[0]
            const sql = format(data[Object.keys(data)[0].trim()] || "", { language: getSqlLang() })
            highlightSql(sql).then(html => { tableCreateDdl.value = html })
        }).catch((error) => { console.log(error) });
}

function saveOption(row) {
    const val = row._edit
    let sql = ""
    if (row.key === 'TABLE_COMMENT') {
        if (isOracle()) {
            sql = "COMMENT ON TABLE " + quoteIdent(tableMeta.tableName) + " IS '" + escapeStr(val) + "'"
        } else {
            sql = "ALTER TABLE `" + tableMeta.tableName + "` COMMENT = '" + val + "'"
        }
    } else if (row.key === 'ENGINE') {
        if (isOracle()) {
            ElMessage({ message: 'Oracle 不支持修改存储引擎', type: 'warning' })
            row.editing = false
            return
        }
        sql = "ALTER TABLE `" + tableMeta.tableName + "` ENGINE = " + val
    } else if (row.key === 'TABLE_COLLATION') {
        if (isOracle()) {
            ElMessage({ message: 'Oracle 不支持修改排序规则', type: 'warning' })
            row.editing = false
            return
        }
        sql = "ALTER TABLE `" + tableMeta.tableName + "` COLLATE = " + val
    } else if (row.key === 'CHARACTER_SET_NAME') {
        if (isOracle()) {
            ElMessage({ message: 'Oracle 不支持修改字符集', type: 'warning' })
            row.editing = false
            return
        }
        const collation = val + '_general_ci'
        sql = "ALTER TABLE `" + tableMeta.tableName + "` COLLATE = " + collation
    } else if (row.key === 'AUTO_INCREMENT') {
        if (isOracle()) {
            ElMessage({ message: 'Oracle 不支持 AUTO_INCREMENT', type: 'warning' })
            row.editing = false
            return
        }
        sql = "ALTER TABLE `" + tableMeta.tableName + "` AUTO_INCREMENT = " + val
    }
    if (!sql) return
    execSql(sql, () => {
        row.value = val
        row.editing = false
        ElMessage({ message: '修改成功', type: 'success' })
    })
}

function saveIndexComment(row) {
    if (isOracle()) {
        ElMessage({ message: 'Oracle 不支持修改索引注释（需 19c+）', type: 'warning' })
        row.onCommentEdit = false
        return
    }
    if (isMysql()) {
        execSql("DROP INDEX `" + row.indexName + "` ON `" + tableMeta.tableName + "`", () => {
            const unique = row.nonUnique == 0 ? 'UNIQUE ' : ''
            execSql("CREATE " + unique + "INDEX `" + row.indexName + "` ON `" + tableMeta.tableName + "` (`" + row.columnName + "`) COMMENT '" + escapeStr(row._editComment) + "'", () => {
                row.indexComment = row._editComment
                row.onCommentEdit = false
                ElMessage({ message: '索引注释已更新', type: 'success' })
            })
        })
        return
    }
    ElMessage({ message: '当前数据库不支持修改索引注释', type: 'warning' })
    row.onCommentEdit = false
}

function renameIndex(row) {
    if (isOracle()) {
        execSql("ALTER INDEX " + quoteIdent(row.indexName) + " RENAME TO " + quoteIdent(row._editName), () => {
            row.indexName = row._editName
            row.onNameEdit = false
            ElMessage({ message: '索引已重命名', type: 'success' })
        })
        return
    }
    if (isMysql()) {
        execSql("DROP INDEX `" + row.indexName + "` ON `" + tableMeta.tableName + "`", () => {
            const unique = row.nonUnique == 0 ? 'UNIQUE ' : ''
            execSql("CREATE " + unique + "INDEX `" + row._editName + "` ON `" + tableMeta.tableName + "` (`" + row.columnName + "`) COMMENT '" + (row.indexComment || '') + "'", () => {
                row.indexName = row._editName
                row.onNameEdit = false
                ElMessage({ message: '索引已重命名', type: 'success' })
            })
        })
        return
    }
    ElMessage({ message: '当前数据库不支持重命名索引', type: 'warning' })
    row.onNameEdit = false
}

function getSqlLang() {
    return getSqlDialect(getDbType())
}

const OPTION_LABELS = {
    ENGINE: '存储引擎', TABLE_COLLATION: '排序规则', CHARACTER_SET_NAME: '字符集', TABLE_COMMENT: '表注释',
    ROW_FORMAT: '行格式', AUTO_INCREMENT: '自增值', CREATE_OPTIONS: '创建选项',
    TABLESPACE_NAME: '表空间', PCT_FREE: 'PCT_FREE', INI_TRANS: 'INI_TRANS',
    LOGGING: '日志', COMPRESSION: '压缩', TABLE_NAME: '表名',
}
function optionLabel(key) { return OPTION_LABELS[key] || key }

const STATS_LABELS = {
    TABLE_ROWS: '行数(估算)', DATA_LENGTH: '数据大小', INDEX_LENGTH: '索引大小',
    DATA_FREE: '碎片空间', AVG_ROW_LENGTH: '平均行长', CREATE_TIME: '创建时间',
    UPDATE_TIME: '更新时间', NUM_ROWS: '行数(估算)', BLOCKS: '数据块数',
    AVG_ROW_LEN: '平均行长', LAST_ANALYZED: '最后分析时间',
}
function statsLabel(key) { return STATS_LABELS[key] || key }

function formatStatsValue(key, val) {
    if (val === null || val === undefined) return '-'
    if (['DATA_LENGTH', 'INDEX_LENGTH', 'DATA_FREE'].includes(key)) {
        const num = Number(val)
        if (isNaN(num)) return val
        if (num >= 1073741824) return (num / 1073741824).toFixed(2) + ' GB'
        if (num >= 1048576) return (num / 1048576).toFixed(2) + ' MB'
        if (num >= 1024) return (num / 1024).toFixed(2) + ' KB'
        return num + ' B'
    }
    return val
}

// ========== 字段操作 ==========
function modifyColumnName(seq, newName) {
    const col = columnListOrigin[seq]
    if (!newName || newName === col.columnName) {
        columnList.value[seq].onColumnNameEdit = false
        return
    }
    applyDdlChanges(
        [{
            kind: 'rename_column',
            oldName: col.columnName,
            name: newName,
            column: currentColumnDef(col, { name: newName }),
        }],
        '重命名字段',
        () => {
            columnListOrigin[seq].columnName = newName
            columnList.value[seq].onColumnNameEdit = false
        }
    )
}

function modifyColumnType(seq, newType) {
    const col = columnListOrigin[seq]
    applyDdlChanges(
        [{ kind: 'modify_column', column: currentColumnDef(col, { type: newType }) }],
        '修改字段类型',
        () => {
            columnListOrigin[seq].columnType = newType
            columnList.value[seq].onColumnTypeEdit = false
        }
    )
}

function modifyColumnDefault(seq, newDefault) {
    const col = columnListOrigin[seq]
    applyDdlChanges(
        [{ kind: 'modify_column', column: currentColumnDef(col, { default: newDefault }) }],
        '修改字段默认值',
        () => {
            columnListOrigin[seq].columnDefault = newDefault
            columnList.value[seq].onColumnDefaultEdit = false
        }
    )
}

function modifyColumnComment(seq, newComment) {
    const col = columnListOrigin[seq]
    applyDdlChanges(
        [{ kind: 'modify_column', column: currentColumnDef(col, { comment: newComment }) }],
        '修改字段注释',
        () => {
            columnListOrigin[seq].columnComment = newComment
            columnList.value[seq].onColumnCommentEdit = false
        }
    )
}

function addCol(targetIdx) {
    const index = columnList.value.findIndex(item => item.idx === targetIdx);
    if (index !== -1) {
        for (let i = index + 1; i < columnList.value.length; i++) {
            columnList.value[i].idx += 1;
        }
        columnList.value.splice(index + 1, 0, { isNew: true, columnName: "", columnType: "", isNullable: "YES", columnComment: "", columnDefault: "", after: columnList.value[index].columnName });
    }
}

function cancelAdd(targetIdx) {
    const index = columnList.value.findIndex(item => item.idx === targetIdx);
    if (index === -1) return
    for (let i = index + 1; i < columnList.value.length; i++) {
        columnList.value[i].idx -= 1;
    }
    columnList.value.splice(index, 1);
}

function doColAdd(column) {
    if (!column.columnName || !column.columnType) {
        ElMessage({ message: '请先填写字段名与字段类型', type: 'warning' })
        return
    }
    applyDdlChanges(
        [{ kind: 'add_column', column: currentColumnDef(column, { after: column.after || '' }) }],
        '新增字段',
        () => loadData('colums')
    )
}

function delCol(seq) {
    const tbl = quoteIdent(tableMeta.tableName)
    const col = quoteIdent(columnListOrigin[seq].columnName)
    if (isOracle()) {
        execSql("ALTER TABLE " + tbl + " DROP COLUMN " + col, () => loadData('colums'))
        return
    }
    execSql("alter table " + tbl + " drop column " + col, () => loadData('colums'))
}

function onColSelectionChange(selection) {
    selectedColumns.value = selection
}

function addColAtEnd() {
    const newIdx = columnList.value.length
    for (let i = 0; i < columnList.value.length; i++) {
        if (columnList.value[i].isNew) {
            ElMessage({ message: '请先完成当前新增', type: 'warning' })
            return
        }
    }
    const lastCol = columnList.value.length > 0 ? columnList.value[columnList.value.length - 1] : null
    columnList.value.push({ isNew: true, idx: newIdx, columnName: "", columnType: "", isNullable: "YES", columnComment: "", columnDefault: "", after: lastCol ? lastCol.columnName : "" })
}

function batchDelCols() {
    const names = selectedColumns.value.map(c => c.columnName)
    if (names.length === 0) return
    ElMessageBox.confirm(
        `确定要删除选中的 ${names.length} 个字段吗？`,
        '批量删除字段',
        { confirmButtonText: '确定删除', cancelButtonText: '取消', type: 'warning' }
    ).then(() => {
        const seqs = selectedColumns.value.map(c => c.idx).sort((a, b) => b - a)
        const tbl = quoteIdent(tableMeta.tableName)
        const sqls = seqs.map(s => {
            const col = quoteIdent(columnListOrigin[s].columnName)
            if (isOracle()) return "ALTER TABLE " + tbl + " DROP COLUMN " + col
            return "alter table " + tbl + " drop column " + col
        })
        const sep = isOracle() ? '\n/\n' : ';'
        execSql(sqls.join(sep), () => {
            selectedColumns.value = []
            loadData('colums')
            ElMessage({ message: `已删除 ${names.length} 个字段`, type: 'success' })
        })
    }).catch(() => {})
}

// ========== 字段顺序调整 ==========
function rowClassName({ row }) {
    return 'col-row-' + row.idx
}

function onDragStart(e, row) {
    dragColIdx = row.idx
    e.dataTransfer.effectAllowed = 'move'
    // Firefox 需要设置 data 才能触发拖拽
    e.dataTransfer.setData('text/plain', String(row.idx))
}

function onDragEnd() {
    dragColIdx = null
    clearDragOverClass()
}

function clearDragOverClass() {
    const root = colTableRef.value?.$el
    if (!root) return
    root.querySelectorAll('tr.col-drag-over').forEach(tr => tr.classList.remove('col-drag-over'))
}

function getRowIdxOfTr(tr) {
    const m = /col-row-(\d+)/.exec(tr.className || '')
    return m ? Number(m[1]) : null
}

function onTableDragOver(e) {
    e.preventDefault()
    e.dataTransfer.dropEffect = 'move'
    if (dragColIdx == null) return
    const tr = e.target?.closest ? e.target.closest('tr') : null
    if (!tr || tr.classList.contains('col-drag-over')) return
    const idx = getRowIdxOfTr(tr)
    if (idx == null) return
    const row = columnList.value.find(c => c.idx === idx)
    if (!row || row.isNew) return // 新增行不可作为落点
    clearDragOverClass()
    tr.classList.add('col-drag-over')
}

function onTableDrop(e) {
    e.preventDefault()
    const tr = e.target?.closest ? e.target.closest('tr') : null
    const targetIdx = tr ? getRowIdxOfTr(tr) : null
    if (targetIdx == null || dragColIdx == null) {
        onDragEnd()
        return
    }
    const list = [...columnList.value]
    const from = list.findIndex(c => c.idx === dragColIdx)
    const to = list.findIndex(c => c.idx === targetIdx)
    if (from === -1 || to === -1 || from === to) {
        onDragEnd()
        return
    }
    const moved = list.splice(from, 1)[0]
    // 鼠标位于目标行下半部 → 插入到目标行之后
    const rect = tr.getBoundingClientRect()
    const insertAfter = e.clientY > rect.top + rect.height / 2
    const targetPos = to > from ? to - 1 : to
    let dest = insertAfter ? targetPos + 1 : targetPos
    // 落点不能越过最后一个新增字段
    let lastRealPos = -1
    list.forEach((c, i) => { if (!c.isNew) lastRealPos = i })
    dest = Math.min(dest, lastRealPos + 1)
    list.splice(dest, 0, moved)
    list.forEach((c, i) => { c.idx = i })
    columnList.value = list
    columnOrderDirty.value = true
    onDragEnd()
}

function resetColumnOrder() {
    columnList.value = JSON.parse(JSON.stringify(columnListOrigin))
    columnList.value.forEach((c, i) => { c.idx = i })
    columnOrderDirty.value = false
    ElMessage({ message: '已恢复原字段顺序', type: 'info' })
}

function saveColumnOrder() {
    if (hasNewCol.value) {
        ElMessage({ message: '请先完成新增字段再保存顺序', type: 'warning' })
        return
    }
    if (getDbType() === 'sqlite') {
        ElMessage({ message: 'SQLite 暂不支持调整字段顺序，可使用“结构同步”功能', type: 'warning' })
        resetColumnOrder()
        return
    }
    const newList = [...columnList.value]
    const oldNames = columnListOrigin.map(c => c.columnName)
    const newNames = newList.map(c => c.columnName)
    if (JSON.stringify(oldNames) === JSON.stringify(newNames)) {
        columnOrderDirty.value = false
        ElMessage({ message: '字段顺序未发生变化', type: 'info' })
        return
    }
    if (isOracle()) {
        syncOracleColumnOrder(newList)
        return
    }
    // MySQL / MariaDB：仅为真正移动的字段生成 MODIFY ... AFTER/FIRST
    // （处于最长公共子序列中的字段相对顺序未变，无需修改；被挤位的字段无需处理）
    const moves = computeOrderMoves(oldNames, newNames)
    // 字段排序：走服务端 DDL 计划（MySQL 用 MODIFY ... AFTER/FIRST）
    const changes = moves.map(k => ({
        kind: 'modify_column',
        column: {
            ...currentColumnDef(newList[k]),
            after: k > 0 ? newList[k - 1].columnName : '',
            first: k === 0,
        },
    }))
    if (changes.length === 0) {
        columnOrderDirty.value = false
        ElMessage({ message: '字段顺序未发生变化', type: 'info' })
        return
    }
    applyDdlChanges(changes, '调整字段顺序', () => {
        columnOrderDirty.value = false
        ElMessage({ message: '字段顺序已更新', type: 'success' })
        loadData('colums')
    })
}

// 计算调整字段顺序所需的最小移动集合：
// 新旧顺序的最长公共子序列（LCS）中的字段相对顺序未变，无需移动；
// 其余字段按新顺序依次 MODIFY ... AFTER 新顺序中的前一列（首列用 FIRST）。
// 按新顺序从前到后执行可保证 AFTER 引用的前驱列已处于正确位置。
// 返回需要移动的字段在新顺序中的下标数组
function computeOrderMoves(oldNames, newNames) {
    const n = oldNames.length
    const m = newNames.length
    const dp = Array.from({ length: n + 1 }, () => new Array(m + 1).fill(0))
    for (let i = 1; i <= n; i++) {
        for (let j = 1; j <= m; j++) {
            dp[i][j] = oldNames[i - 1] === newNames[j - 1]
                ? dp[i - 1][j - 1] + 1
                : Math.max(dp[i - 1][j], dp[i][j - 1])
        }
    }
    // 回溯 LCS，得到无需移动的字段集合
    const keep = new Set()
    let i = n
    let j = m
    while (i > 0 && j > 0) {
        if (oldNames[i - 1] === newNames[j - 1]) {
            keep.add(newNames[j - 1])
            i--
            j--
        } else if (dp[i - 1][j] >= dp[i][j - 1]) {
            i--
        } else {
            j--
        }
    }
    const moves = []
    for (let k = 0; k < m; k++) {
        if (!keep.has(newNames[k])) moves.push(k)
    }
    return moves
}

function execSqlPromise(sql) {
    const params = new URLSearchParams()
    params.append("connId", tableMeta.connId)
    params.append("schema", tableMeta.schema)
    params.append("tableName", tableMeta.tableName)
    params.append("sql", sql)
    params.append("maxLine", 1)
    return http.post("/execSQL", params).then((resp) => resp.data)
}

// Oracle 字段顺序同步：先探测版本，仅 12c+ 支持原生 INVISIBLE/VISIBLE 技巧
// 10g/11g 或版本无法确认时不执行任何变更，提示用户自行处理
function syncOracleColumnOrder(newList) {
    getOracleVersion().then((version) => {
        if (version == null) {
            ElMessage({ message: '无法确认 Oracle 版本，请在 SQL 控制台确认；仅 Oracle 12c+ 支持调整字段顺序', type: 'warning' })
            resetColumnOrder()
            return
        }
        if (version < 12) {
            ElMessage({ message: 'Oracle ' + version + 'g 不支持调整字段顺序（需 12c+），请使用“结构同步”或自行重建表处理', type: 'warning' })
            resetColumnOrder()
            return
        }
        runOracleInvisibleReorder(newList)
    })
}

// 探测 Oracle 主版本号（v$instance 优先，失败时降级 product_component_version；均失败返回 null）
function parseOracleVersion(text) {
    const m = /^(\d+)/.exec(String(text || '').trim())
    return m ? parseInt(m[1], 10) : null
}

async function getOracleVersion() {
    try {
        const resp = await execSqlPromise('SELECT version FROM v$instance')
        const rows = resp?.data?.data || []
        const v = rows[0] && (rows[0].VERSION ?? rows[0].version)
        if (v != null) {
            const ver = parseOracleVersion(String(v))
            if (ver != null) return ver
        }
    } catch (e) { console.log('v$instance 查询失败', e) }
    try {
        const resp = await execSqlPromise("SELECT version FROM product_component_version WHERE product LIKE 'Oracle Database%'")
        const rows = resp?.data?.data || []
        const v = rows[0] && (rows[0].VERSION ?? rows[0].version)
        if (v != null) {
            const ver = parseOracleVersion(String(v))
            if (ver != null) return ver
        }
    } catch (e) { console.log('product_component_version 查询失败', e) }
    return null
}

// Oracle 12c+：通过 INVISIBLE/VISIBLE 技巧重排字段：
// 先将全部字段设为 INVISIBLE，再按新顺序设为 VISIBLE（visible 列按声明顺序排在末尾）。
// 两条语句必须串行执行；第二条失败时按原顺序恢复可见性，避免表处于全不可见状态。
function runOracleInvisibleReorder(newList) {
    const tbl = quoteIdent(tableMeta.tableName)
    const colNames = newList.map(c => quoteIdent(c.columnName))
    const invisibleSQL = "ALTER TABLE " + tbl + " MODIFY (" + colNames.map(n => n + " INVISIBLE").join(", ") + ")"
    const visibleSQL = "ALTER TABLE " + tbl + " MODIFY (" + colNames.map(n => n + " VISIBLE").join(", ") + ")"
    ElMessageBox.confirm(
        'Oracle 通过 INVISIBLE/VISIBLE 技巧调整字段顺序（需 Oracle 12c+），两条语句执行期间该表所有字段将暂时不可见，请勿在此期间访问该表。是否继续？',
        '保存字段顺序',
        { confirmButtonText: '确认执行', cancelButtonText: '取消', type: 'warning' }
    ).then(async () => {
        try {
            await execSqlPromise(invisibleSQL)
            try {
                await execSqlPromise(visibleSQL)
            } catch (err) {
                // 第二条失败：按原顺序恢复可见性，避免表处于全不可见状态
                const restoreSQL = "ALTER TABLE " + tbl + " MODIFY (" + columnListOrigin.map(c => quoteIdent(c.columnName) + " VISIBLE").join(", ") + ")"
                try { await execSqlPromise(restoreSQL) } catch (e2) { console.log('恢复字段可见性失败', e2) }
                throw err
            }
            ElMessage({ message: '字段顺序已更新', type: 'success' })
            loadData('colums')
        } catch (err) {
            ElMessage({ message: '字段顺序调整失败：' + (err?.message || '未知错误'), type: 'error' })
            loadData('colums')
        }
    }).catch(() => {})
}


// ========== 索引操作 ==========
function showAddIndexDialog() {
    newIndex.value = { name: "", type: "INDEX", columns: [] }
    addIndexDialogVisible.value = true
}

function createIndex() {
    if (!newIndex.value.name || newIndex.value.columns.length === 0) {
        ElMessage({ message: "请填写索引名和选择字段", type: "warning" })
        return
    }
    const prefix = newIndex.value.type === "UNIQUE" ? "CREATE UNIQUE INDEX" : "CREATE INDEX"
    const tbl = quoteIdent(tableMeta.tableName)
    const idx = quoteIdent(newIndex.value.name)
    const cols = newIndex.value.columns.map(c => quoteIdent(c)).join(", ")
    const sql = prefix + " " + idx + " ON " + tbl + " (" + cols + ")"
    execSql(sql, () => {
        addIndexDialogVisible.value = false
        loadIndexes()
        ElMessage({ message: "索引创建成功", type: "success" })
    })
}

function dropIndex(indexName) {
    const dbType = getDbType()
    let sql = ""
    if (dbType === "mysql") {
        sql = "DROP INDEX `" + indexName + "` ON `" + tableMeta.tableName + "`"
    } else if (dbType === "oracle") {
        sql = "DROP INDEX \"" + indexName.toUpperCase() + "\""
    } else {
        sql = "DROP INDEX `" + indexName + "`"
    }
    execSql(sql, () => {
        loadIndexes()
        ElMessage({ message: "索引已删除", type: "success" })
    })
}

// ========== 外键操作 ==========
function showAddFkDialog() {
    newFk.value = { constraintName: "", columnName: "", referencedTable: "", referencedColumn: "", updateRule: "RESTRICT", deleteRule: "RESTRICT" }
    addFkDialogVisible.value = true
}

function createForeignKey() {
    const fk = newFk.value
    if (!fk.constraintName || !fk.columnName || !fk.referencedTable || !fk.referencedColumn) {
        ElMessage({ message: "请填写完整的外键信息", type: "warning" })
        return
    }
    let sql = ""
    const tbl = quoteIdent(tableMeta.tableName)
    const con = quoteIdent(fk.constraintName)
    const col = quoteIdent(fk.columnName)
    const refTbl = quoteIdent(fk.referencedTable)
    const refCol = quoteIdent(fk.referencedColumn)
    if (isOracle()) {
        sql = "ALTER TABLE " + tbl + " ADD CONSTRAINT " + con + " FOREIGN KEY (" + col + ") REFERENCES " + refTbl + " (" + refCol + ")"
        if (fk.deleteRule === 'CASCADE') sql += " ON DELETE CASCADE"
        else if (fk.deleteRule === 'SET NULL') sql += " ON DELETE SET NULL"
        if (fk.updateRule && fk.updateRule !== 'RESTRICT' && fk.updateRule !== 'NO ACTION') {
            ElMessage({ message: 'Oracle 不支持 ON UPDATE，该规则将被忽略', type: 'warning' })
        }
    } else {
        sql = "ALTER TABLE `" + tableMeta.tableName + "` ADD CONSTRAINT `" + fk.constraintName + "` FOREIGN KEY (`" + fk.columnName + "`) REFERENCES `" + fk.referencedTable + "` (`" + fk.referencedColumn + "`) ON UPDATE " + fk.updateRule + " ON DELETE " + fk.deleteRule
    }
    execSql(sql, () => {
        addFkDialogVisible.value = false
        loadForeignKeys()
        ElMessage({ message: "外键创建成功", type: "success" })
    })
}

function dropForeignKey(constraintName) {
    const tbl = quoteIdent(tableMeta.tableName)
    const con = quoteIdent(constraintName)
    if (isOracle()) {
        execSql("ALTER TABLE " + tbl + " DROP CONSTRAINT " + con, () => {
            loadForeignKeys()
            ElMessage({ message: "外键已删除", type: "success" })
        })
        return
    }
    execSql("ALTER TABLE `" + tableMeta.tableName + "` DROP FOREIGN KEY `" + constraintName + "`", () => {
        loadForeignKeys()
        ElMessage({ message: "外键已删除", type: "success" })
    })
}

// ========== 通用 ==========
function execSql(sql, succ) {
    const params = new URLSearchParams()
    params.append("connId", tableMeta.connId)
    params.append("schema", tableMeta.schema)
    params.append("tableName", tableMeta.tableName)
    params.append("sql", sql)
    params.append("maxLine", 1)
    http.post("/execSQL", params)
        .then((resp) => { if (succ) succ(resp) })
        // 表结构变更失败必须让用户看到原因：原先只 console.log，导致“点了保存但没反应”
        .catch((error) => { handleError(error, '执行表结构变更') });
}

function copyCreateScript() {
    copyToClipboard(tableCreateDdlRef.value.innerText,
        () => ElMessage({ message: "已复制到粘贴板", type: "success" }),
        () => ElMessage({ message: "复制失败", type: "error" })
    )
}
</script>

<style lang="less" scoped>
/* 表结构变更预览 */
.ddl-preview-label {
    font-size: 12px;
    color: var(--db-text-tertiary);
    margin-bottom: 6px;
}

.ddl-preview-sql {
    margin: 0;
    padding: 10px;
    max-height: 320px;
    overflow: auto;
    font-family: Consolas, Menlo, Monaco, monospace;
    font-size: 12px;
    line-height: 1.6;
    white-space: pre-wrap;
    word-break: break-all;
    background: var(--bg-toolbar);
    border: 1px solid var(--border-primary);
    border-radius: 4px;
}

.table-editor-tabs {
    display: flex;
    flex-direction: column;
    max-height: calc(65vh - 54px);

    :deep(.el-tabs__header) {
        margin-bottom: 0;
        background: var(--bg-toolbar);
        border-bottom: 1px solid var(--border-primary);
        padding: 0 8px;
    }

    :deep(.el-tabs__item) {
        font-size: 13px;
        height: 34px;
        line-height: 34px;
        border-radius: 6px 6px 0 0;
    }

    :deep(.el-tabs__item.is-active) {
        background: var(--bg-primary);
        font-weight: 500;
    }

    :deep(.el-tabs__content) {
        flex: 1;
        min-height: 0;
        overflow: auto;
        padding: 8px;
    }

    :deep(.el-tab-pane) {
        height: 100%;
    }
}

/* 工具栏 + 表格纵向撑满，表格自身滚动，避免底部行被遮挡 */
.tab-body {
    height: 100%;
    min-height: 0;
    display: flex;
    flex-direction: column;
}

.tab-toolbar {
    flex-shrink: 0;
    display: flex;
    gap: 8px;
    margin-bottom: 8px;
}

.tab-table {
    flex: 1;
    min-height: 0;
    overflow: hidden;
}

/* 在 TableManager 页面内使用时，撑满剩余高度 */

.col-table {
    width: 100%;
    height: 100%;
    overflow-y: auto;
    overflow-x: hidden;
}

.modify_icon {
    width: 16px;
    height: 16px;
    position: relative;
    right: -5px;
    top: 50%;
    transform: translateY(-50%);
    cursor: pointer;
    opacity: 0;
    transition: opacity 0.15s ease;
}

.column_name:hover .modify_icon,
.column_type:hover .modify_icon,
.column_default:hover .modify_icon,
.column_comment:hover .modify_icon {
    opacity: 1;
}

.column_name,
.column_type,
.column_default,
.column_comment {
    cursor: pointer;
}

.modify_icon:hover {
    opacity: 0.8 !important;
}

.edit-action {
    cursor: pointer;
    padding: 2px;
    border-radius: 3px;
    transition: background .15s;
}
.edit-save:hover {
    background: #e1f3d8;
    color: #67c23a;
}
.edit-cancel:hover {
    background: #fef0f0;
    color: #f56c6c;
}

.drag-handle {
    cursor: grab;
    color: var(--el-text-color-secondary);
}
.drag-handle:hover {
    color: var(--el-color-primary);
}
.drag-handle:active {
    cursor: grabbing;
}

:deep(tr.col-drag-over) {
    outline: 1px dashed var(--el-color-primary);
    outline-offset: -1px;
    background: var(--el-color-primary-light-9);
}
</style>

<style>
.el-table .cell {
    padding: 0 5px !important;
}
</style>
