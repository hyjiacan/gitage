<template>
  <div>
    <div class="admin-toolbar">
      <div class="inline-form">
        <el-input v-model="filterOwner" clearable placeholder="按 owner 筛选" style="width: 160px" @keyup.enter="applyFilters" @clear="applyFilters" />
        <el-input v-model="filterRepo" clearable placeholder="按 repo 筛选" style="width: 160px" @keyup.enter="applyFilters" @clear="applyFilters" />
        <el-select v-model="filterVisibility" clearable placeholder="可见性" style="width: 140px" @change="onFilterChange">
          <el-option label="公开" value="public" />
          <el-option label="登录可见" value="logged_in" />
          <el-option label="指定用户" value="restricted" />
          <el-option label="仅管理员" value="admin_only" />
        </el-select>
        <el-select v-model="filterStatus" clearable placeholder="状态" style="width: 130px" @change="onFilterChange">
          <el-option label="启用" value="enabled" />
          <el-option label="禁用" value="disabled" />
          <el-option label="凭据禁用" value="credential_disabled" />
        </el-select>
        <el-button @click="applyFilters">筛选</el-button>
        <el-button v-if="hasFilters" link type="primary" @click="clearFilters">清除筛选</el-button>
        <span class="faint">共 {{ filteredItems.length }} 条</span>
      </div>
      <div class="admin-view-head actions-only">
        <el-button v-if="canMutate" type="primary" @click="openCreate">新增仓库绑定</el-button>
      </div>
    </div>

    <div v-if="blockedReason" class="warning-alert" role="status">
      <span>{{ blockedReason }}</span>
    </div>
    <div v-if="auditorScopeNote" class="warning-alert" role="status">
      <span>{{ auditorScopeNote }}</span>
    </div>

    <div v-if="error" class="error-alert" role="alert">
      <span>加载失败：{{ error }}<template v-if="items.length > 0">（当前显示的是上次加载的数据）</template></span>
      <el-button size="small" @click="load()">重试</el-button>
    </div>

    <LoadingState v-if="loading && items.length === 0" text="正在加载仓库绑定…" :rows="5" />
    <EmptyState
      v-else-if="!error && filteredItems.length === 0"
      :title="items.length === 0 ? '还没有仓库绑定' : '没有匹配的仓库绑定'"
      :description="items.length === 0 ? (canMutate ? '先创建平台凭据，再绑定仓库并注册 Webhook。' : blockedReason || '当前账号没有可见的仓库绑定。') : '当前筛选条件下没有仓库绑定，可清除筛选条件。'"
    >
      <el-button v-if="hasFilters && items.length > 0" @click="clearFilters">清除筛选</el-button>
      <el-button v-else-if="canMutate" type="primary" @click="openCreate">新增仓库绑定</el-button>
    </EmptyState>
    <div v-else-if="filteredItems.length > 0" class="table-wrap">
      <el-table :data="pagedItems" style="width: 100%">
        <el-table-column label="仓库" min-width="170" show-overflow-tooltip>
          <template #default="{ row }">
            <span class="mono-text">{{ row.owner }}/{{ row.repo }}</span>
          </template>
        </el-table-column>
        <el-table-column label="仓库类型" width="110">
          <template #default="{ row }">
            <span class="badge badge-muted" :title="platformHint(row.platform)">{{ platformLabel(row.platform) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="分支" min-width="120">
          <template #default="{ row }">
            <span class="mono-text branch-cell" :title="row.branch">{{ row.branch }}</span>
            <div v-if="row.branchKey !== row.branch" class="faint mono-text branch-cell" :title="row.branchKey">路径：{{ row.branchKey }}</div>
          </template>
        </el-table-column>
        <el-table-column label="占用空间" width="110" align="right">
          <template #default="{ row }">
            <span
              class="mono-text"
              :title="`已发布内容 ${formatSize(row.contentSizeBytes || 0)} · 检出缓存 ${formatSize(row.checkoutSizeBytes || 0)}`"
            >{{ formatSize(row.sizeBytes || 0) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="凭据" min-width="150" show-overflow-tooltip>
          <template #default="{ row }">
            <span v-if="row.credentialName" class="cell-ellipsis" :title="row.credentialName">{{ row.credentialName }}</span>
            <span v-else class="faint" title="凭据可能已被删除或无权查看">未知凭据</span>
          </template>
        </el-table-column>
        <el-table-column label="Webhook" width="110">
          <template #default="{ row }">
            <span v-if="row.webhookId" class="status-pill status-success" :title="'Webhook 已配置'"><span class="dot"></span>已配置</span>
            <span v-else class="status-pill" :title="'Webhook 未配置'"><span class="dot"></span>未配置</span>
          </template>
        </el-table-column>
        <el-table-column label="Hook 名称" min-width="190" show-overflow-tooltip>
          <template #default="{ row }">
            <span v-if="row.hookName" class="mono-text" :title="row.hookName">{{ row.hookName }}</span>
            <span v-else class="faint" :title="row.hookNameEffective || ''">自动（{{ row.hookNameEffective || '—' }}）</span>
          </template>
        </el-table-column>
        <el-table-column label="可见性" width="110">
          <template #default="{ row }">
            <span class="badge" :class="visibilityBadge(row.visibility)" :title="visibilityHint(row.visibility)">{{ visibilityLabel(row.visibility) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="自动部署" width="90">
          <template #default="{ row }">
            <span v-if="row.autoDeploy" class="badge badge-success">开启</span>
            <span v-else class="badge badge-muted">关闭</span>
          </template>
        </el-table-column>
        <el-table-column v-if="scope === 'admin'" label="归属" width="110" show-overflow-tooltip>
          <template #default="{ row }">{{ row.ownerUsername || (row.ownerUserId ? '用户创建' : '系统') }}</template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <span v-if="row.enabled && row.credentialEnabled !== false" class="badge badge-success">启用</span>
            <span v-else class="badge badge-muted">{{ row.enabled ? '凭据禁用' : '禁用' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="160" fixed="right">
          <template #default="{ row }">
            <div class="row-actions">
              <el-button
                v-if="canMutate"
                size="small"
                type="primary"
                plain
                :loading="deployingId === row.id"
                :disabled="!!deployingId || !row.enabled || row.credentialEnabled === false"
                @click="onDeploy(row)"
              >
                手动部署
              </el-button>
              <el-dropdown trigger="click" @command="(cmd: string) => onRowCommand(cmd, row)">
                <el-button size="small" :aria-label="`仓库 ${row.owner}/${row.repo} 的更多操作`">更多 ▾</el-button>
                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item command="hook" :disabled="!canMutate || row.credentialEnabled === false || busyId === row.id">
                      {{ row.webhookId ? '更新 Webhook' : '注册 Webhook' }}
                    </el-dropdown-item>
                    <el-dropdown-item v-if="row.webhookId && canMutate" command="delete-hook" :disabled="busyId === row.id">删除 Webhook</el-dropdown-item>
                    <el-dropdown-item command="config">查看配置</el-dropdown-item>
                    <el-dropdown-item command="open">打开站点</el-dropdown-item>
                    <el-dropdown-item v-if="canManageVisibility(row)" command="visibility">可见性</el-dropdown-item>
                    <el-dropdown-item v-if="canMutate" command="edit" divided>编辑</el-dropdown-item>
                    <el-dropdown-item v-if="scope === 'admin' && auth.canWriteAdmin" command="transfer">转移归属</el-dropdown-item>
                    <el-dropdown-item v-if="canMutate" command="unlink" divided>解绑仓库</el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>
            </div>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <div v-if="!error && filteredItems.length > pageSize" class="pager">
      <el-pagination v-model:current-page="page" :page-size="pageSize" :total="filteredItems.length" layout="prev, pager, next, total" background @current-change="onPageChange" />
    </div>

    <!-- Create dialog -->
    <el-dialog v-model="createOpen" title="新增仓库绑定" width="min(580px, 94vw)">
      <el-form label-position="top" @submit.prevent>
        <el-form-item label="平台凭据" required :error="createErrors.credentialId">
          <el-select v-model="createForm.credentialId" placeholder="选择凭据" style="width: 100%" @change="onCredentialChange">
            <el-option
              v-for="c in credentials"
              :key="c.id"
              :label="`${c.name}（${c.platform} · ${c.baseUrl}）${c.enabled === false ? '（已禁用）' : ''}`"
              :value="c.id"
              :disabled="c.enabled === false"
            />
          </el-select>
          <div v-if="credentials.length === 0" class="faint">还没有凭据，请先到「{{ scope === 'admin' ? '全部凭据' : '我的凭据' }}」页面创建。</div>
          <div v-else-if="credentials.every((c) => c.enabled === false)" class="faint">当前所有凭据均已禁用，请先启用或新建可用凭据。</div>
        </el-form-item>

        <el-form-item label="仓库来源">
          <el-radio-group v-model="createForm.source" @change="onSourceChange">
            <el-radio-button value="platform">从平台选择</el-radio-button>
            <el-radio-button value="manual">手动输入</el-radio-button>
          </el-radio-group>
          <div class="faint source-hint">
            {{ createForm.source === 'platform' ? '最多显示前 20 条匹配结果，不代表该凭据下的全部仓库；输入关键字缩小范围（主要匹配仓库名称/路径），搜不到可切换「手动输入」填写仓库 URL。' : '可直接粘贴仓库 URL 自动解析 owner / repo，也可手动填写；适合列表未返回或自定义分支。' }}
          </div>
        </el-form-item>

        <template v-if="createForm.source === 'platform'">
          <el-form-item label="选择仓库">
            <el-select-v2
              v-model="selectedRepoFullName"
              :options="repoSelectOptions"
              filterable
              remote
              :remote-method="filterRepos"
              :debounce="300"
              clearable
              :loading="reposLoading"
              :item-height="34"
              :height="288"
              popper-class="repo-select-popper"
              no-data-text="未获取到仓库，可输入关键字搜索，或切换「手动输入」填写仓库 URL"
              no-match-text="没有匹配的仓库，请调整关键字，或切换「手动输入」填写仓库 URL"
              placeholder="输入关键字搜索仓库（最多显示前 20 条）"
              style="width: 100%"
              @change="onRepoSelect"
            >
              <template #loading>
                <span>正在搜索仓库…</span>
              </template>
              <template #empty>
                <span>{{ repoEmptyText }}</span>
              </template>
              <template #default="{ item }">
                <div class="repo-option">
                  <span class="mono-text repo-option-name" :title="item.label">{{ item.label }}</span>
                  <span v-if="item.private" class="badge badge-warning repo-option-badge">私有</span>
                  <span v-if="item.description" class="faint repo-option-desc" :title="item.description">{{ item.description }}</span>
                </div>
              </template>
            </el-select-v2>
            <div v-if="!createForm.credentialId" class="faint source-hint">请先选择平台凭据。</div>
            <div v-else-if="reposLoading" class="faint source-hint" role="status">正在搜索仓库…</div>
            <div v-else-if="reposError" class="error-alert repo-error" role="alert">
              <span>仓库加载失败：{{ reposError }}（可切换为「手动输入」）</span>
              <el-button size="small" @click="loadRepos(reposKeyword)">重试</el-button>
            </div>
            <div v-else-if="reposLoadedFor === createForm.credentialId && repos.length === 0" class="faint source-hint">
              <template v-if="reposKeyword">未找到匹配「{{ reposKeyword }}」的仓库（仅显示前 20 条匹配结果，不代表全部仓库）；可调整关键字，或切换「手动输入」填写仓库 URL。</template>
              <template v-else>未返回仓库（仅显示前 20 条匹配结果，不代表全部仓库）；可点击重试、输入关键字搜索，或切换「手动输入」填写仓库 URL。</template>
              <el-button size="small" link type="primary" @click="loadRepos(reposKeyword)">重试</el-button>
            </div>
            <div v-else-if="reposLoadedFor === createForm.credentialId && repos.length > 0" class="faint source-hint repo-count-hint" role="status">
              仅显示前 20 条匹配结果，不代表该凭据下的全部仓库；可输入关键字缩小范围（主要匹配仓库名称/路径），或切换「手动输入」填写仓库 URL。
            </div>
            <div
              v-if="reposLoadedFor === createForm.credentialId && (reposTruncated || repos.length >= 20)"
              class="warning-alert repo-warning"
              role="status"
            >
              <span>最多显示前 20 条匹配结果，可能还有更多匹配仓库未列出；请输入更精确的关键字搜索更多，或切换「手动输入」填写仓库 URL。</span>
            </div>
            <div v-if="reposLoadedFor === createForm.credentialId && reposWarnings.length > 0" class="warning-alert repo-warning" role="status">
              <span v-for="(w, idx) in reposWarnings" :key="idx" class="repo-warning-line">{{ w }}</span>
            </div>
          </el-form-item>

          <el-form-item label="仓库 owner" required :error="createErrors.owner">
            <el-input v-model="createForm.owner" placeholder="例如 teamcity" />
          </el-form-item>
          <el-form-item label="仓库名 repo" required :error="createErrors.repo">
            <el-input v-model="createForm.repo" placeholder="例如 docs" />
          </el-form-item>
          <el-form-item label="分支" required :error="createErrors.branch">
            <el-select-v2
              v-model="createForm.branch"
              :options="branchSelectOptions"
              filterable
              allow-create
              default-first-option
              :loading="branchesLoading"
              :item-height="34"
              :height="240"
              no-data-text="未获取到分支列表，可直接输入分支名"
              no-match-text="无匹配分支，按回车直接使用输入的分支名"
              placeholder="选择或输入分支"
              style="width: 100%"
            >
              <template #loading>
                <span>正在加载分支列表…</span>
              </template>
              <template #default="{ item }">
                <span class="mono-text">{{ item.label }}</span>
                <span v-if="item.default" class="badge badge-info branch-option-default">默认</span>
              </template>
            </el-select-v2>
            <div v-if="branchesLoading" class="faint source-hint" role="status">正在加载分支列表…</div>
            <div v-else-if="branchesError" class="error-alert repo-error" role="alert">
              <span>分支加载失败：{{ branchesError }}（可直接输入分支名）</span>
              <el-button size="small" @click="loadBranches()">重试</el-button>
            </div>
            <div v-else-if="branchesLoadedFor && branches.length === 0" class="faint source-hint">
              未获取到分支列表，可直接输入分支名（支持 feature/x 多级分支）。
            </div>
            <div v-else class="faint source-hint">支持直接输入多级分支，例如 feature/x。</div>
            <div v-if="branchesLoadedFor && branchesTruncated" class="warning-alert repo-warning" role="status">
              <span>分支列表已达到分页上限，仅显示前 {{ branches.length }} 条，可能还有更多分支未列出；可直接输入分支名。</span>
            </div>
          </el-form-item>
        </template>

        <template v-else>
          <el-form-item label="仓库 URL（可选）">
            <el-input
              v-model="repoUrlInput"
              clearable
              placeholder="粘贴仓库地址，例如 https://gitlab.example.com/group/sub/repo.git"
              @input="onRepoUrlInput"
              @blur="onRepoUrlInput"
            />
            <div v-if="parsedRepoUrl" class="faint source-hint" role="status">
              已解析：owner = <span class="mono-text">{{ parsedRepoUrl.owner }}</span>，repo =
              <span class="mono-text">{{ parsedRepoUrl.repo }}</span>
            </div>
            <div v-else-if="repoUrlInput.trim()" class="faint source-hint">暂未识别出仓库地址，请检查格式或直接填写下方 owner / repo。</div>
            <div v-else class="faint source-hint">支持 HTTPS / SSH（git@host:group/repo.git）及浏览器中的仓库页面地址。</div>
          </el-form-item>
          <el-form-item label="仓库 owner" required :error="createErrors.owner">
            <el-input v-model="createForm.owner" placeholder="例如 teamcity 或 group/sub" />
          </el-form-item>
          <el-form-item label="仓库名 repo" required :error="createErrors.repo">
            <el-input v-model="createForm.repo" placeholder="例如 docs" />
          </el-form-item>
          <el-form-item label="分支" required :error="createErrors.branch">
            <el-input v-model="createForm.branch" placeholder="master（支持 feature/x 多级分支）" />
          </el-form-item>
        </template>

        <el-form-item label="Hook 名称" :error="createErrors.hookName">
          <el-input v-model="createForm.hookName" clearable :placeholder="createHookNamePlaceholder" />
          <div class="faint source-hint">
            可选；留空使用自动默认名。名称不超过 100 个字符，不能包含换行/制表符等控制字符；修改名称后需重新注册 Hook 以同步到平台。
          </div>
        </el-form-item>
        <el-form-item label="内容可见性">
          <el-select v-model="createForm.visibility" style="width: 100%">
            <el-option label="公开（所有人）" value="public" />
            <el-option label="任意登录用户" value="logged_in" />
            <el-option label="仅所有者、管理员与授权用户" value="restricted" />
            <el-option label="仅管理员" value="admin_only" />
          </el-select>
          <div class="faint source-hint">创建后所有者可在「可见性」中维护授权用户列表。</div>
        </el-form-item>
        <el-form-item>
          <el-checkbox v-model="createForm.autoDeploy">启用自动部署（Webhook 推送时自动部署）</el-checkbox>
        </el-form-item>
        <el-form-item>
          <el-checkbox v-model="createForm.registerHook">保存后立即在平台幂等注册 Webhook</el-checkbox>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitCreate">保存</el-button>
      </template>
    </el-dialog>

    <!-- Edit dialog -->
    <el-dialog v-model="editOpen" title="编辑仓库绑定" width="min(480px, 94vw)">
      <el-form label-position="top" @submit.prevent>
        <el-form-item label="平台凭据" required :error="editErrors.credentialId">
          <el-select v-model="editForm.credentialId" style="width: 100%" @change="loadEditBranches">
            <el-option
              v-for="c in credentials"
              :key="c.id"
              :label="`${c.name}（${c.platform}）${c.enabled === false ? '（已禁用）' : ''}`"
              :value="c.id"
              :disabled="c.enabled === false && c.id !== editForm.credentialId"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="分支" required :error="editErrors.branch">
          <el-select-v2
            v-model="editForm.branch"
            :options="editBranchOptions"
            filterable
            allow-create
            default-first-option
            :loading="editBranchesLoading"
            :item-height="34"
            :height="220"
            no-data-text="未获取到分支列表，可直接输入分支名"
            no-match-text="无匹配分支，按回车直接使用输入的分支名"
            placeholder="选择或输入分支"
            style="width: 100%"
          >
            <template #loading>
              <span>正在加载分支列表…</span>
            </template>
          </el-select-v2>
          <div v-if="editBranchesLoading" class="faint source-hint" role="status">正在加载分支列表…</div>
          <div v-else-if="editBranchesError" class="error-alert repo-error" role="alert">
            <span>分支加载失败：{{ editBranchesError }}（可直接输入分支名）</span>
            <el-button size="small" @click="loadEditBranches">重试</el-button>
          </div>
          <div v-else class="faint source-hint">支持直接输入多级分支，例如 feature/x。</div>
        </el-form-item>
        <el-form-item label="Hook 名称" :error="editErrors.hookName">
          <el-input v-model="editForm.hookName" clearable :placeholder="editHookNamePlaceholder" />
          <div class="faint source-hint">
            留空恢复自动默认名；名称不超过 100 个字符，不能包含控制字符。保存后若有效名称变化，需重新注册 Hook 以同步到平台。
          </div>
        </el-form-item>
        <el-form-item>
          <el-checkbox v-model="editForm.enabled">启用该仓库绑定（禁用后 Webhook 不会入队）</el-checkbox>
        </el-form-item>
        <el-form-item>
          <el-checkbox v-model="editForm.autoDeploy">启用自动部署（关闭后仅允许手动部署，Webhook 推送被忽略）</el-checkbox>
        </el-form-item>
        <el-form-item label="内容可见性">
          <el-select v-model="editForm.visibility" style="width: 100%">
            <el-option label="公开（所有人）" value="public" />
            <el-option label="任意登录用户" value="logged_in" />
            <el-option label="仅所有者、管理员与授权用户" value="restricted" />
            <el-option label="仅管理员" value="admin_only" />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitEdit">保存</el-button>
      </template>
    </el-dialog>

    <!-- Unlink dialog -->
    <el-dialog v-model="unlinkOpen" title="解绑仓库" width="min(460px, 94vw)">
      <p>确认解绑 <span class="mono-text">{{ unlinkTarget?.owner }}/{{ unlinkTarget?.repo }}@{{ unlinkTarget?.branch }}</span>？</p>
      <p class="faint">解绑会删除本地绑定与关联部署任务记录，已部署的静态内容仍保留在 projects 目录中。</p>
      <el-checkbox v-model="unlinkDeleteHook" :disabled="!unlinkTarget?.webhookId">同时删除平台侧的 Webhook</el-checkbox>
      <template #footer>
        <el-button @click="unlinkOpen = false">取消</el-button>
        <el-button type="danger" :loading="saving" @click="submitUnlink">确认解绑</el-button>
      </template>
    </el-dialog>

    <!-- Config dialog -->
    <el-dialog v-model="configOpen" :title="`${configFileName}（只读）`" width="min(640px, 94vw)">
      <div v-if="configLoading" class="loading-block">加载中…</div>
      <template v-else>
        <div v-if="configParseError" class="warning-alert" role="alert">
          <span>配置文件解析失败，已回退到默认规则：{{ configParseError }}</span>
        </div>
        <p class="hint">
          来源：{{ configSourceLabel }}<template v-if="configFile">（{{ configFile }}）</template>。内容配置文件在仓库根目录维护，支持
          gitage.config.json / .yml / .yaml / .toml（按此顺序优先），控制台不提供在线编辑。
        </p>
        <pre class="config-pre">{{ configRaw || '（未找到配置文件，将使用默认配置）' }}</pre>
      </template>
      <template #footer>
        <el-button @click="configOpen = false">关闭</el-button>
      </template>
    </el-dialog>

    <!-- Hook registered dialog -->
    <el-dialog v-model="secretOpen" title="Webhook 已注册" width="min(560px, 94vw)">
      <div class="secret-once">
        <strong>平台 Webhook 已自动写入 Secret，服务端也已加密保存，无需手动记录。</strong>
        以下内容仅供手动配置平台 Webhook 或排障时参考：
        <div style="margin-top: 8px"><code>{{ secretValue }}</code></div>
      </div>
      <p class="faint">回调地址：{{ secretHookUrl }}</p>
      <template #footer>
        <el-button type="primary" @click="secretOpen = false">关闭</el-button>
      </template>
    </el-dialog>

    <!-- Transfer dialog (admin) -->
    <el-dialog v-model="transferOpen" title="转移仓库归属" width="min(460px, 94vw)">
      <p>将 <span class="mono-text">{{ transferTarget?.owner }}/{{ transferTarget?.repo }}@{{ transferTarget?.branch }}</span> 转移给其他用户，现有部署记录保持不变。</p>
      <el-select
        v-model="transferUsername"
        filterable
        remote
        :remote-method="searchTransferUsers"
        :loading="transferSearching"
        placeholder="按用户名搜索目标用户"
        style="width: 100%"
      >
        <el-option v-for="u in transferOptions" :key="u.id" :label="`${u.username}${u.displayName ? `（${u.displayName}）` : ''}`" :value="u.username" />
      </el-select>
      <template #footer>
        <el-button @click="transferOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" :disabled="!transferUsername" @click="submitTransfer">确认转移</el-button>
      </template>
    </el-dialog>

    <VisibilityDialog
      v-if="visibilityTarget"
      v-model="visibilityOpen"
      :scope="scope"
      :binding-id="visibilityTarget.id"
      :binding-title="`${visibilityTarget.owner}/${visibilityTarget.repo}@${visibilityTarget.branch}`"
      @saved="load"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, h, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { Binding, Credential, CredentialBranch, CredentialRepo, UserOption, Visibility } from '@/types'
import type { Scope } from '@/api'
import {
  adminTransferBinding,
  createBinding,
  deleteBinding,
  deleteHook,
  deployBinding,
  getBindingConfig,
  listBindings,
  listCredentialBranches,
  listCredentialRepos,
  listCredentials,
  registerHook,
  searchUsers,
  updateBinding,
} from '@/api'
import { errorMessage } from '@/api/client'
import { publicProjectPath } from '@/utils/path'
import { parseRepoUrl } from '@/utils/repoUrl'
import { formatSize } from '@/utils/time'
import EmptyState from '@/components/EmptyState.vue'
import LoadingState from '@/components/LoadingState.vue'
import VisibilityDialog from '@/components/VisibilityDialog.vue'
import { useAuthStore } from '@/stores/auth'
import { useMetaStore } from '@/stores/meta'

const props = defineProps<{ scope: Scope }>()
const auth = useAuthStore()
const meta = useMetaStore()
const router = useRouter()

const blockedReason = computed(() => {
  if (auth.isAuditor) return '只读审计员仅可查看，不能创建、修改、解绑或部署仓库绑定。'
  if (props.scope === 'admin') return ''
  if (!meta.userFeaturesEnabled && !auth.isAdmin) return '管理员已关闭平台功能，非管理员暂不可创建凭据、仓库绑定或手动部署。'
  if (auth.user && auth.user.role === 'user' && !auth.user.trusted) return '当前账号未获得平台功能权限（可信用户），请联系管理员授权。'
  return ''
})
const canMutate = computed(() => !blockedReason.value)
const auditorScopeNote = computed(() => {
  if (!(props.scope === 'admin' && auth.isAuditor)) return ''
  return '只读审计员当前仅能查看本人名下的仓库绑定，无法查看或修改其他用户的绑定；全量只读查看范围待管理员确认。'
})

function visibilityLabel(v: string): string {
  return { public: '公开', logged_in: '登录可见', restricted: '指定用户', admin_only: '仅管理员' }[v] || v || '公开'
}
const platformLabels: Record<string, string> = {
  gitea: 'Gitea',
  gogs: 'Gogs',
  gitlab: 'GitLab',
  github: 'GitHub',
}
function platformLabel(platform?: string): string {
  const key = (platform || '').toLowerCase()
  if (!key) return '未知类型'
  return platformLabels[key] || platform || '未知类型'
}
function platformHint(platform?: string): string {
  return platform ? `仓库托管平台：${platformLabel(platform)}（${platform}）` : '未获取到仓库平台信息'
}
function visibilityHint(v: string): string {
  return {
    public: '任何访客均可查看',
    logged_in: '任意登录用户可查看',
    restricted: '仅所有者、管理员与授权用户可查看',
    admin_only: '仅管理员可查看',
  }[v] || ''
}
function visibilityBadge(v: string): string {
  if (v === 'public') return 'badge-info'
  if (v === 'logged_in') return 'badge-primary'
  if (v === 'restricted') return 'badge-warning'
  if (v === 'admin_only') return 'badge-danger'
  return 'badge-muted'
}
function canManageVisibility(row: Binding): boolean {
  if (auth.isAuditor) return false
  if (auth.isAdmin) return true
  return !!auth.user && row.ownerUserId === auth.user.id
}

const items = ref<Binding[]>([])
const credentials = ref<Credential[]>([])
const loading = ref(true)
const error = ref('')
const saving = ref(false)
const busyId = ref('')
const deployingId = ref('')

const filterOwner = ref('')
const filterRepo = ref('')
const filterVisibility = ref('')
const filterStatus = ref('')
const appliedOwner = ref('')
const appliedRepo = ref('')
const page = ref(1)
const pageSize = 10

const hasFilters = computed(
  () => !!(filterOwner.value.trim() || filterRepo.value.trim() || filterVisibility.value || filterStatus.value || appliedOwner.value || appliedRepo.value),
)

const filteredItems = computed(() => {
  return items.value.filter((row) => {
    if (filterVisibility.value && row.visibility !== filterVisibility.value) return false
    if (filterStatus.value === 'enabled') return row.enabled && row.credentialEnabled !== false
    if (filterStatus.value === 'disabled') return !row.enabled
    if (filterStatus.value === 'credential_disabled') return row.enabled && row.credentialEnabled === false
    return true
  })
})

const pagedItems = computed(() => {
  const start = (page.value - 1) * pageSize
  return filteredItems.value.slice(start, start + pageSize)
})

watch(
  () => filteredItems.value.length,
  (len) => {
    const maxPage = Math.max(1, Math.ceil(len / pageSize))
    if (page.value > maxPage) page.value = maxPage
  },
)

function applyFilters() {
  appliedOwner.value = filterOwner.value.trim()
  appliedRepo.value = filterRepo.value.trim()
  page.value = 1
  load()
}

function onFilterChange() {
  page.value = 1
}

function clearFilters() {
  filterOwner.value = ''
  filterRepo.value = ''
  filterVisibility.value = ''
  filterStatus.value = ''
  appliedOwner.value = ''
  appliedRepo.value = ''
  page.value = 1
  load()
}

function onPageChange(p: number) {
  page.value = p
}

const createOpen = ref(false)
const createForm = reactive({
  credentialId: '',
  source: 'platform' as 'platform' | 'manual',
  owner: '',
  repo: '',
  branch: 'master',
  registerHook: true,
  visibility: 'public' as Visibility,
  autoDeploy: true,
  hookName: '',
})

const selectedRepoFullName = ref('')
const repoUrlInput = ref('')
const parsedRepoUrl = computed(() => parseRepoUrl(repoUrlInput.value))
const repos = ref<CredentialRepo[]>([])
const reposLoading = ref(false)
const reposError = ref('')
const reposLoadedFor = ref('')
const reposTruncated = ref(false)
const reposWarnings = ref<string[]>([])
const repoQuery = ref('')
const reposKeyword = ref('')
const branches = ref<CredentialBranch[]>([])
const branchesLoading = ref(false)
const branchesError = ref('')
const branchesLoadedFor = ref('')
const branchesTruncated = ref(false)
let reposReqSeq = 0
let branchesReqSeq = 0

// Remote search returns at most 20 repositories; options reflect the latest
// server response as-is (no local filtering), keeping fullName as value/label.
const repoSelectOptions = computed(() =>
  repos.value.map((r) => ({
    value: r.fullName,
    label: r.fullName,
    private: r.private,
    description: r.description || '',
  })),
)

const repoEmptyText = computed(() => {
  if (reposLoading.value) return '正在搜索仓库…'
  if (reposError.value) return '仓库加载失败，可切换「手动输入」填写仓库 URL'
  if (reposKeyword.value) {
    return `未找到匹配「${reposKeyword.value}」的仓库（最多显示前 20 条匹配结果，不代表全部仓库），可调整关键字或切换「手动输入」`
  }
  return '未返回仓库（最多显示前 20 条匹配结果，不代表全部仓库），可输入关键字搜索，或切换「手动输入」填写仓库 URL'
})

const branchSelectOptions = computed(() => {
  const options = branches.value.map((b) => ({ value: b.name, label: b.name, default: !!b.default }))
  if (createForm.branch && !options.some((o) => o.value === createForm.branch)) {
    options.unshift({ value: createForm.branch, label: createForm.branch, default: false })
  }
  return options
})

// select-v2 calls remote-method after its built-in 300ms debounce; the request
// sequence guard in loadRepos discards stale responses.
function filterRepos(query: string) {
  const q = query || ''
  repoQuery.value = q
  loadRepos(q, { resetSelection: false })
}

function onRepoUrlInput() {
  const parsed = parsedRepoUrl.value
  if (!parsed) return
  createForm.owner = parsed.owner
  createForm.repo = parsed.repo
}

const editOpen = ref(false)
const editId = ref('')
const editTarget = ref<Binding | null>(null)
const editForm = reactive({
  credentialId: '',
  branch: '',
  enabled: true,
  autoDeploy: true,
  visibility: 'public' as Visibility,
  hookName: '',
})
const editBranches = ref<CredentialBranch[]>([])
const editBranchesLoading = ref(false)
const editBranchesError = ref('')
let editBranchesReqSeq = 0

const editBranchOptions = computed(() => {
  const options = editBranches.value.map((b) => ({ value: b.name, label: b.name }))
  if (editForm.branch && !options.some((o) => o.value === editForm.branch)) {
    options.unshift({ value: editForm.branch, label: editForm.branch })
  }
  return options
})

// Keeps the preview formula in sync with the backend for display only; names
// over 100 runes are left to the backend truncation+hash algorithm.
function normalizeHookNamePreview(s: string): string {
  return Array.from(s)
    .map((ch) => (/[A-Za-z0-9/._-]/.test(ch) ? ch : '-'))
    .join('')
}

function defaultHookNamePreview(owner: string, repo: string, branch: string): string {
  const o = owner.trim()
  const r = repo.trim()
  const b = branch.trim()
  if (!o || !r || !b) return ''
  const name = `gitage-${normalizeHookNamePreview(`${o}/${r}-${b}`)}`
  if (Array.from(name).length > 100) return ''
  return name
}

function hookNameValidationError(raw: string): string {
  if (/[\u0000-\u001f\u007f-\u009f]/.test(raw)) return 'Hook 名称不能包含控制字符（如换行、制表符）'
  if (Array.from(raw.trim()).length > 100) return 'Hook 名称不能超过 100 个字符'
  return ''
}

const createHookNamePlaceholder = computed(() => {
  const preview = defaultHookNamePreview(createForm.owner, createForm.repo, createForm.branch)
  return preview ? `自动：${preview}` : '自动：留空使用默认名（超长时由服务端截断并加哈希）'
})

const editHookNamePlaceholder = computed(() => {
  const target = editTarget.value
  if (!target) return '自动：留空使用默认名'
  const preview = defaultHookNamePreview(target.owner, target.repo, editForm.branch)
  if (preview) return `自动：${preview}`
  if (!target.hookName && editForm.branch.trim() === target.branch && target.hookNameEffective) {
    return `自动：${target.hookNameEffective}`
  }
  return '自动：留空使用默认名（超长时由服务端截断并加哈希）'
})

const createErrors = computed<Record<string, string>>(() => {
  const errs: Record<string, string> = {}
  if (!createForm.credentialId) errs.credentialId = '请选择平台凭据'
  if (!createForm.owner.trim()) errs.owner = '请填写仓库 owner'
  if (!createForm.repo.trim()) errs.repo = '请填写仓库名 repo'
  const branch = createForm.branch.trim()
  if (!branch) errs.branch = '请选择或输入分支'
  else if (/\s/.test(branch)) errs.branch = '分支名不能包含空白字符'
  const hookErr = hookNameValidationError(createForm.hookName)
  if (hookErr) errs.hookName = hookErr
  return errs
})

const editErrors = computed<Record<string, string>>(() => {
  const errs: Record<string, string> = {}
  if (!editForm.credentialId) errs.credentialId = '请选择平台凭据'
  const branch = editForm.branch.trim()
  if (!branch) errs.branch = '请选择或输入分支'
  else if (/\s/.test(branch)) errs.branch = '分支名不能包含空白字符'
  const hookErr = hookNameValidationError(editForm.hookName)
  if (hookErr) errs.hookName = hookErr
  return errs
})

const visibilityOpen = ref(false)
const visibilityTarget = ref<Binding | null>(null)

const transferOpen = ref(false)
const transferTarget = ref<Binding | null>(null)
const transferUsername = ref('')
const transferOptions = ref<UserOption[]>([])
const transferSearching = ref(false)

const unlinkOpen = ref(false)
const unlinkTarget = ref<Binding | null>(null)
const unlinkDeleteHook = ref(false)

const configOpen = ref(false)
const configLoading = ref(false)
const configRaw = ref('')
const configSource = ref('')
const configFile = ref('')
const configParseError = ref('')
const configFileName = computed(() => configFile.value || 'gitage.config.*')

const secretOpen = ref(false)
const secretValue = ref('')
const secretHookUrl = ref('')

const configSourceLabel = computed(() => {
  switch (configSource.value) {
    case 'deployed':
      return '已部署分支目录'
    case 'platform':
      return 'Git 平台 API（当前分支）'
    case 'default':
      return '默认配置'
    default:
      return configSource.value || '—'
  }
})

async function load() {
  if (items.value.length === 0) loading.value = true
  error.value = ''
  try {
    const [b, c] = await Promise.all([
      listBindings(props.scope, {
        owner: appliedOwner.value || undefined,
        repo: appliedRepo.value || undefined,
      }),
      listCredentials(props.scope),
    ])
    items.value = b.items
    credentials.value = c.items
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

function resetBranches() {
  branchesReqSeq++
  branches.value = []
  branchesError.value = ''
  branchesLoading.value = false
  branchesLoadedFor.value = ''
  branchesTruncated.value = false
}

function resetRepoDiscovery() {
  reposReqSeq++
  selectedRepoFullName.value = ''
  repos.value = []
  reposError.value = ''
  reposLoading.value = false
  reposLoadedFor.value = ''
  reposTruncated.value = false
  reposWarnings.value = []
  repoQuery.value = ''
  reposKeyword.value = ''
  resetBranches()
}

function openCreate() {
  resetRepoDiscovery()
  repoUrlInput.value = ''
  createForm.credentialId = credentials.value.find((c) => c.enabled !== false)?.id || ''
  createForm.source = 'platform'
  createForm.owner = ''
  createForm.repo = ''
  createForm.branch = 'master'
  createForm.registerHook = true
  createForm.visibility = 'public'
  createForm.hookName = ''
  createForm.autoDeploy = meta.info.features?.deployAutoDefault !== false
  createOpen.value = true
  if (createForm.credentialId) loadRepos('')
}

async function loadRepos(keyword = repoQuery.value, opts: { resetSelection?: boolean } = {}) {
  const credId = createForm.credentialId
  const q = (keyword || '').trim()
  repoQuery.value = q
  reposReqSeq++
  const mySeq = reposReqSeq
  if (opts.resetSelection !== false) {
    selectedRepoFullName.value = ''
    resetBranches()
  }
  repos.value = []
  reposError.value = ''
  reposTruncated.value = false
  reposWarnings.value = []
  if (!credId) {
    reposLoading.value = false
    reposLoadedFor.value = ''
    reposKeyword.value = ''
    return
  }
  reposLoading.value = true
  reposLoadedFor.value = credId
  try {
    const res = await listCredentialRepos(props.scope, credId, q)
    if (mySeq !== reposReqSeq || createForm.credentialId !== credId) return
    repos.value = res.items || []
    reposKeyword.value = q
    reposTruncated.value = !!res.truncated || repos.value.length >= 20
    reposWarnings.value = Array.isArray(res.warnings) ? res.warnings : []
    const match = repos.value.find(
      (r) => r.owner === createForm.owner.trim() && r.repo === createForm.repo.trim(),
    )
    if (match) {
      selectedRepoFullName.value = match.fullName
      if (!createForm.branch.trim()) createForm.branch = match.defaultBranch || 'master'
      if (!branches.value.length && !branchesLoading.value) loadBranches()
    }
  } catch (e) {
    if (mySeq !== reposReqSeq || createForm.credentialId !== credId) return
    reposError.value = errorMessage(e)
    repos.value = []
    reposTruncated.value = false
    reposWarnings.value = []
    reposKeyword.value = q
  } finally {
    if (mySeq === reposReqSeq) reposLoading.value = false
  }
}

async function loadBranches() {
  const credId = createForm.credentialId
  const owner = createForm.owner.trim()
  const repoName = createForm.repo.trim()
  branchesReqSeq++
  const mySeq = branchesReqSeq
  branches.value = []
  branchesError.value = ''
  branchesLoadedFor.value = ''
  branchesTruncated.value = false
  if (!credId || !owner || !repoName) {
    branchesLoading.value = false
    return
  }
  const key = `${credId}|${owner}/${repoName}`
  branchesLoading.value = true
  try {
    const res = await listCredentialBranches(props.scope, credId, owner, repoName)
    if (mySeq !== branchesReqSeq) return
    branches.value = res.items || []
    branchesTruncated.value = !!res.truncated
    const current = createForm.branch
    if (!current || !branches.value.some((b) => b.name === current)) {
      const def = branches.value.find((b) => b.default)?.name
      if (def) createForm.branch = def
      else if (!current) createForm.branch = branches.value[0]?.name || 'master'
    }
  } catch (e) {
    if (mySeq !== branchesReqSeq) return
    branchesError.value = errorMessage(e)
    branches.value = []
    branchesTruncated.value = false
  } finally {
    if (mySeq === branchesReqSeq) {
      branchesLoading.value = false
      branchesLoadedFor.value = key
    }
  }
}

function resetFormForCredential() {
  resetRepoDiscovery()
  createForm.owner = ''
  createForm.repo = ''
  createForm.branch = 'master'
}

function onCredentialChange() {
  resetFormForCredential()
  const cred = credentials.value.find((c) => c.id === createForm.credentialId)
  if (cred && /^file:/i.test(cred.baseUrl || '')) {
    // 本地路径镜像无法通过平台 API 列出仓库，自动切换为手动输入。
    createForm.source = 'manual'
    return
  }
  if (createForm.source === 'platform' && createForm.credentialId) loadRepos('')
}

function onSourceChange() {
  if (createForm.source === 'manual') {
    selectedRepoFullName.value = ''
    return
  }
  if (!createForm.credentialId) return
  if (reposLoadedFor.value !== createForm.credentialId) {
    loadRepos('')
    return
  }
  const match = repos.value.find((r) => r.owner === createForm.owner.trim() && r.repo === createForm.repo.trim())
  if (match) {
    selectedRepoFullName.value = match.fullName
    if (!createForm.branch.trim()) createForm.branch = match.defaultBranch || 'master'
    if (!branches.value.length && !branchesLoading.value) loadBranches()
  } else {
    selectedRepoFullName.value = ''
  }
}

function onRepoSelect(value: string | undefined) {
  repoQuery.value = ''
  const repo = value ? repos.value.find((r) => r.fullName === value) : undefined
  if (!repo) {
    createForm.owner = ''
    createForm.repo = ''
    createForm.branch = 'master'
    resetBranches()
    return
  }
  createForm.owner = repo.owner
  createForm.repo = repo.repo
  createForm.branch = repo.defaultBranch || 'master'
  loadBranches()
}

function showSecret(binding: Binding) {
  if (binding.webhookSecret) {
    secretValue.value = binding.webhookSecret
    secretHookUrl.value = binding.hookUrl
    secretOpen.value = true
  }
}

async function submitCreate() {
  const errs = createErrors.value
  const firstError = Object.values(errs)[0]
  if (firstError) {
    ElMessage.warning(firstError)
    return
  }
  saving.value = true
  try {
    const res = await createBinding(props.scope, {
      credentialId: createForm.credentialId,
      owner: createForm.owner.trim(),
      repo: createForm.repo.trim(),
      branch: createForm.branch.trim(),
      registerHook: createForm.registerHook,
      visibility: createForm.visibility,
      autoDeploy: createForm.autoDeploy,
      hookName: createForm.hookName.trim(),
    })
    createOpen.value = false
    if (res.webhookSecret) {
      showSecret(res)
      ElMessage.success('仓库绑定已创建，Webhook 已注册')
    } else {
      ElMessage.success('仓库绑定已创建')
    }
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
    await load()
  } finally {
    saving.value = false
  }
}

function openProjectPage(row: Binding) {
  window.open(publicProjectPath(row.owner, row.repo, row.branchKey), '_blank', 'noopener,noreferrer')
}

async function loadEditBranches() {
  const target = editTarget.value
  const credId = editForm.credentialId
  editBranchesReqSeq++
  const mySeq = editBranchesReqSeq
  editBranches.value = []
  editBranchesError.value = ''
  if (!target || !credId) {
    editBranchesLoading.value = false
    return
  }
  editBranchesLoading.value = true
  try {
    const res = await listCredentialBranches(props.scope, credId, target.owner, target.repo)
    if (mySeq !== editBranchesReqSeq) return
    editBranches.value = res.items || []
  } catch (e) {
    if (mySeq !== editBranchesReqSeq) return
    editBranchesError.value = errorMessage(e)
    editBranches.value = []
  } finally {
    if (mySeq === editBranchesReqSeq) editBranchesLoading.value = false
  }
}

function openEdit(row: Binding) {
  editId.value = row.id
  editTarget.value = row
  editForm.credentialId = row.credentialId
  editForm.branch = row.branch
  editForm.enabled = row.enabled
  editForm.autoDeploy = row.autoDeploy !== false
  editForm.visibility = row.visibility || 'public'
  editForm.hookName = row.hookName || ''
  editOpen.value = true
  loadEditBranches()
}

async function submitEdit() {
  const errs = editErrors.value
  const firstError = Object.values(errs)[0]
  if (firstError) {
    ElMessage.warning(firstError)
    return
  }
  saving.value = true
  try {
    const target = editTarget.value
    const oldEffective = target
      ? target.hookNameEffective || defaultHookNamePreview(target.owner, target.repo, target.branch)
      : ''
    const oldWebhookId = target?.webhookId || ''
    const updated = await updateBinding(props.scope, editId.value, {
      credentialId: editForm.credentialId,
      branch: editForm.branch.trim(),
      enabled: editForm.enabled,
      autoDeploy: editForm.autoDeploy,
      visibility: editForm.visibility,
      hookName: editForm.hookName.trim(),
    })
    editOpen.value = false
    const newEffective = updated?.hookNameEffective || ''
    if (oldWebhookId && oldEffective && newEffective && oldEffective !== newEffective) {
      ElMessage({
        type: 'warning',
        duration: 8000,
        showClose: true,
        message: 'Hook 名称已变更，需重新注册 Hook 以同步名称：请在操作列选择「更新 Webhook」。',
      })
    } else {
      ElMessage.success('仓库绑定已更新')
    }
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

async function onRegisterHook(row: Binding) {
  busyId.value = row.id
  try {
    const res = await registerHook(props.scope, row.id)
    showSecret(res)
    ElMessage.success(row.webhookId ? 'Webhook 已更新' : 'Webhook 已注册')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    busyId.value = ''
  }
}

async function onDeleteHook(row: Binding) {
  try {
    await ElMessageBox.confirm(`确认删除 ${row.owner}/${row.repo} 在平台上的 Webhook？`, '删除 Webhook', { type: 'warning', confirmButtonText: '删除' })
  } catch {
    return
  }
  busyId.value = row.id
  try {
    await deleteHook(props.scope, row.id)
    ElMessage.success('平台 Webhook 已删除')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    busyId.value = ''
  }
}

async function onDeploy(row: Binding) {
  if (deployingId.value) return
  deployingId.value = row.id
  try {
    const res = await deployBinding(props.scope, row.id)
    const taskPath = props.scope === 'admin' ? '/manage/system/deploys' : '/manage/deploys'
    const shortId = res.task.id.slice(-8)
    ElMessage({
      type: 'success',
      duration: 6000,
      message: h('span', [
        `已创建手动部署任务 ${shortId}，`,
        h(
          'a',
          {
            class: 'msg-action-link',
            href: taskPath,
            onClick: (e: MouseEvent) => {
              e.preventDefault()
              router.push(taskPath)
            },
          },
          '查看任务进度',
        ),
      ]),
    })
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    deployingId.value = ''
  }
}

async function onViewConfig(row: Binding) {
  configOpen.value = true
  configLoading.value = true
  configRaw.value = ''
  configSource.value = ''
  configFile.value = ''
  configParseError.value = ''
  try {
    const res = await getBindingConfig(props.scope, row.id)
    configSource.value = res.source
    configFile.value = res.file || ''
    configParseError.value = res.parseError || ''
    if (res.raw) {
      try {
        configRaw.value = JSON.stringify(JSON.parse(res.raw), null, 2)
      } catch {
        configRaw.value = res.raw
      }
    } else {
      configRaw.value = ''
    }
  } catch (e) {
    ElMessage.error(errorMessage(e))
    configOpen.value = false
  } finally {
    configLoading.value = false
  }
}

function onRowCommand(cmd: string, row: Binding) {
  if (cmd === 'hook') onRegisterHook(row)
  else if (cmd === 'delete-hook') onDeleteHook(row)
  else if (cmd === 'config') onViewConfig(row)
  else if (cmd === 'open') openProjectPage(row)
  else if (cmd === 'visibility') openVisibility(row)
  else if (cmd === 'edit') openEdit(row)
  else if (cmd === 'transfer') openTransfer(row)
  else if (cmd === 'unlink') openUnlink(row)
}

function openUnlink(row: Binding) {
  unlinkTarget.value = row
  unlinkDeleteHook.value = !!row.webhookId
  unlinkOpen.value = true
}

async function submitUnlink() {
  if (!unlinkTarget.value) return
  saving.value = true
  try {
    await deleteBinding(props.scope, unlinkTarget.value.id, unlinkDeleteHook.value)
    unlinkOpen.value = false
    ElMessage.success('仓库绑定已解绑')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

function openVisibility(row: Binding) {
  visibilityTarget.value = row
  visibilityOpen.value = true
}

async function searchTransferUsers(q: string) {
  const keyword = (q || '').trim()
  if (!keyword) return
  transferSearching.value = true
  try {
    const res = await searchUsers(keyword)
    transferOptions.value = res.items
  } catch {
    transferOptions.value = []
  } finally {
    transferSearching.value = false
  }
}

function openTransfer(row: Binding) {
  transferTarget.value = row
  transferUsername.value = ''
  transferOptions.value = row.ownerUsername ? [{ id: row.ownerUserId, username: row.ownerUsername, displayName: '' }] : []
  transferOpen.value = true
}

async function submitTransfer() {
  if (!transferTarget.value || !transferUsername.value.trim()) return
  saving.value = true
  try {
    await adminTransferBinding(transferTarget.value.id, { username: transferUsername.value.trim() })
    transferOpen.value = false
    ElMessage.success('仓库归属已转移')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

onMounted(() => {
  meta.load().catch(() => undefined)
  load()
})
watch(
  () => props.scope,
  () => {
    page.value = 1
    clearFilters()
  },
)

watch(
  () => [createForm.owner, createForm.repo],
  () => {
    if (createForm.source !== 'platform') return
    const match = repos.value.find((r) => r.owner === createForm.owner.trim() && r.repo === createForm.repo.trim())
    selectedRepoFullName.value = match ? match.fullName : ''
  },
)
</script>

<style scoped>
.config-pre {
  background: var(--code-bg);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  padding: 12px;
  font-family: var(--font-mono);
  font-size: 12px;
  line-height: 1.55;
  overflow: auto;
  max-height: 420px;
  margin: 0;
}
.source-hint {
  margin-top: 4px;
  line-height: 1.5;
}
.repo-error {
  margin-top: 6px;
  margin-bottom: 0;
  width: 100%;
}
.repo-warning {
  margin-top: 6px;
  margin-bottom: 0;
  width: 100%;
  font-size: 12px;
}
.repo-warning-line {
  display: block;
}
.repo-option {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  width: 100%;
  max-width: 100%;
  overflow: hidden;
  line-height: 1.4;
}
.repo-option-name {
  flex: 0 1 auto;
  max-width: 62%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.repo-option-badge {
  flex: none;
}
.repo-option-desc {
  flex: 1 1 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
}
.branch-option-default {
  margin-left: 6px;
}
.badge-muted {
  background: var(--surface-muted);
  color: var(--text-muted);
}
.branch-cell,
.cell-ellipsis {
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.row-actions {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-wrap: wrap;
}
</style>

<style>
/* The select-v2 popper is teleported to body, so these rules must be global. */
.repo-select-popper {
  width: auto;
  max-width: min(560px, 92vw);
}
.repo-select-popper .el-select-dropdown__list {
  max-width: 100%;
  box-sizing: border-box;
}
.repo-select-popper .el-select-dropdown__item {
  overflow: hidden;
}
</style>
