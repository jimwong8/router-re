<template>
  <div class="cloud-console">
    <!-- 登录 -->
    <div v-if="!token" class="login-wrap">
      <el-card class="login-card" shadow="never">
        <template #header>
          <span class="login-title">router-re 远程管理中心</span>
        </template>
        <el-form @submit.prevent="login">
          <el-form-item>
            <el-input v-model="username" placeholder="账号" prefix-icon="User" autocomplete="username" />
          </el-form-item>
          <el-form-item>
            <el-input v-model="password" type="password" placeholder="密码" prefix-icon="Lock" show-password autocomplete="current-password" @keyup.enter="login" />
          </el-form-item>
          <el-button type="primary" style="width:100%" :loading="logging" @click="login">登录</el-button>
        </el-form>
        <p class="muted">会话 12 小时，所有操作写审计。</p>
      </el-card>
    </div>

    <!-- 主界面 -->
    <template v-else>
      <header class="cc-header">
        <span class="cc-title">
          <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="#4794eb" stroke-width="2">
            <rect x="2" y="14" width="20" height="7" rx="1.5"/><path d="M6 14V8a6 6 0 0112 0v6"/><circle cx="12" cy="17.5" r="1.2" fill="#4794eb"/>
          </svg>
          router-re 远程管理中心
        </span>
        <span class="pill" :class="offlineCount ? 'warn' : 'on'">{{ onlineCount }}/{{ devices.length }} 在线</span>
        <span v-if="alertCount" class="pill err">{{ alertCount }} 告警</span>
        <span class="sp"></span>
        <el-input v-model="searchQuery" placeholder="搜索设备名/IP" size="small" style="width:200px" clearable prefix-icon="Search" />
        <el-select v-model="statusFilter" size="small" style="width:100px;margin-left:8px" placeholder="状态">
          <el-option label="全部" value="" />
          <el-option label="在线" value="online" />
          <el-option label="离线" value="offline" />
        </el-select>
        <el-select v-if="allLabelKeys.length" v-model="labelFilter" size="small" style="width:130px;margin-left:8px" placeholder="标签" clearable>
          <el-option v-for="k in allLabelKeys" :key="k" :label="'标签:' + k" :value="k" />
        </el-select>
        <el-button size="small" style="margin-left:8px" @click="refreshAll" :loading="refreshing">刷新</el-button>
        <el-button size="small" type="danger" plain @click="logout">退出</el-button>
        <el-button size="small" plain @click="showChangePw=true">修改密码</el-button>
      </header>

      <main class="cc-main">
        <!-- 批量操作栏 -->
        <el-card v-if="selectedDevices.length > 0" shadow="never" style="margin-bottom:12px;padding:8px 16px">
          <div class="row" style="justify-content:space-between">
            <span>已选 {{ selectedDevices.length }} 台设备</span>
            <div class="row">
              <el-button size="small" type="warning" @click="batchReboot" :loading="batchLoading">批量重启</el-button>
              <el-button size="small" type="primary" @click="batchUpgrade" :loading="batchLoading">批量升级</el-button>
              <el-button size="small" @click="openBatchExec" :disabled="batchLoading">批量执行</el-button>
              <el-button size="small" @click="selectedDevices=[]">取消选择</el-button>
            </div>
          </div>
        </el-card>

        <!-- 选项卡 -->
        <el-tabs v-model="activeTab" type="card">
          <el-tab-pane label="概览" name="overview">
            <div class="cards">
              <el-card shadow="never" class="card" @click="activeTab='dev'">
                <div class="k">设备总数</div><div class="v">{{ devices.length }}</div>
                <div class="sub">托管中</div>
              </el-card>
              <el-card shadow="never" class="card" @click="statusFilter='online'; activeTab='dev'">
                <div class="k">在线</div><div class="v" style="color:#0f9f3c">{{ onlineCount }}</div>
                <div class="sub">在线率 {{ onlineRate }}%</div>
              </el-card>
              <el-card shadow="never" class="card" @click="statusFilter='offline'; activeTab='dev'">
                <div class="k">离线</div>
                <div class="v" :style="{color: offlineCount ? '#f05252' : '#8c8c8c'}">{{ offlineCount }}</div>
                <div class="sub">{{ offlineCount ? '需要关注' : '全部在线' }}</div>
              </el-card>
              <el-card shadow="never" class="card" @click="activeTab='alerts'">
                <div class="k">待处理告警</div>
                <div class="v" :style="{color: alertCount ? '#f05252' : '#0f9f3c'}">{{ alertCount }}</div>
                <div class="sub">{{ criticalCount }} 条严重</div>
              </el-card>
              <el-card shadow="never" class="card" @click="activeTab='rel'">
                <div class="k">待升级</div>
                <div class="v" :style="{color: outdatedCount ? '#d46b08' : '#0f9f3c'}">{{ outdatedCount }}</div>
                <div class="sub">当前 {{ latestVersion }}</div>
              </el-card>
              <el-card shadow="never" class="card">
                <div class="k">服务运行</div>
                <div class="v" style="font-size:19px">{{ dur(overview.server_uptime) }}</div>
                <div class="sub">{{ tokens.length }} 个令牌</div>
              </el-card>
            </div>

            <div class="dash dash-3">
              <div class="panel">
                <div class="panel-h">
                  <span class="panel-t">设备状态</span>
                  <span class="panel-more" @click="activeTab='dev'">全部设备 ›</span>
                </div>
                <div class="stat-line">
                  <span class="stat-num" :style="{color: offlineCount ? '#0f9f3c' : '#0f9f3c'}">{{ onlineCount }}</span>
                  <span class="stat-unit">/ {{ devices.length }} 台在线 · {{ onlineRate }}%</span>
                </div>
                <div class="bar-wrap">
                  <div class="bar" :style="{width: onlineRate + '%', background:'#1fcb4f'}"></div>
                </div>
                <div class="legend">
                  <span><i style="background:#1fcb4f"></i>在线 {{ onlineCount }}</span>
                  <span><i style="background:#d9d9d9"></i>离线 {{ offlineCount }}</span>
                  <span><i style="background:#faad14"></i>落后 {{ outdatedCount }}</span>
                </div>
                <div style="margin-top:10px">
                  <div v-for="d in devices.slice(0, 5)" :key="d.id" class="alert-row">
                    <span class="pill" :class="d.online ? 'on' : 'off'">{{ d.online ? '在线' : '离线' }}</span>
                    <span class="alert-msg">{{ d.name }}</span>
                    <span class="alert-time">{{ ago(d.last_seen) }}</span>
                  </div>
                  <div v-if="!devices.length" class="empty-hint">还没有设备接入</div>
                </div>
              </div>

              <div class="panel">
                <div class="panel-h">
                  <span class="panel-t">最近告警</span>
                  <span class="panel-more" @click="activeTab='alerts'">更多 ›</span>
                </div>
                <template v-if="alerts.length">
                  <div v-for="(a, i) in alerts.slice(0, 6)" :key="i" class="alert-row">
                    <span class="pill" :class="a.level === 'critical' ? 'err' : (a.level === 'warning' ? 'warn' : 'info')">{{ a.level === 'critical' ? '严重' : (a.level === 'warning' ? '警告' : '提示') }}</span>
                    <span class="alert-msg" :title="a.message">{{ a.message }}</span>
                    <span class="alert-time">{{ ago(a.ts) }}</span>
                  </div>
                </template>
                <div v-else class="empty-hint">暂无告警，一切正常</div>
              </div>

              <div class="panel">
                <div class="panel-h">
                  <span class="panel-t">版本分布</span>
                  <span class="panel-more" @click="activeTab='rel'">版本发布 ›</span>
                </div>
                <div class="stat-line">
                  <span class="stat-num" style="font-size:22px">{{ latestVersion || '—' }}</span>
                  <span class="stat-unit">当前发布</span>
                </div>
                <div style="margin-top:10px">
                  <div v-for="v in versionDist" :key="v.v" class="alert-row">
                    <span class="pill" :class="v.v === latestVersion ? 'on' : 'warn'">{{ v.v }}</span>
                    <span class="alert-msg">{{ v.n }} 台</span>
                    <span class="alert-time">{{ v.v === latestVersion ? '最新' : '落后' }}</span>
                  </div>
                  <div v-if="!versionDist.length" class="empty-hint">暂无设备</div>
                </div>
              </div>
            </div>
          </el-tab-pane>
          <el-tab-pane label="设备" name="dev">
            <!-- 分类计数标签：点一下就是筛选，和爱快云设备页的 路由(32)/AP(0) 一个意思 -->
            <div class="count-tabs">
              <div class="count-tab" :class="{ active: !statusFilter }" @click="statusFilter=''">
                全部<span class="n">({{ devices.length }})</span>
              </div>
              <div class="count-tab" :class="{ active: statusFilter==='online' }" @click="statusFilter='online'">
                在线<span class="n">({{ onlineCount }})</span>
              </div>
              <div class="count-tab" :class="{ active: statusFilter==='offline' }" @click="statusFilter='offline'">
                离线<span class="n">({{ offlineCount }})</span>
              </div>
              <div class="count-tab" :class="{ active: statusFilter==='outdated' }" @click="statusFilter='outdated'">
                待升级<span class="n">({{ outdatedCount }})</span>
              </div>
            </div>
            <!-- 分组统计：多站点之后，全量列表看不出哪一组掉队。
                 每组显示 在线/总数，点一下就是按该组筛选。 -->
            <div v-if="deviceGroups.length" class="label-groups">
              <span class="lg-title">分组</span>
              <div v-for="g in deviceGroups" :key="g.key" class="lg-item"
                   :class="{ active: labelFilter === g.key }"
                   @click="toggleGroup(g.key)">
                <span class="lg-key">{{ g.key }}</span>
                <span class="lg-count" :class="g.rate === 100 ? 'ok' : g.rate >= 60 ? 'warn' : 'bad'">
                  {{ g.online }}/{{ g.total }}
                </span>
              </div>
            </div>
            <el-table :data="filteredDevices" border stripe style="width:100%" @selection-change="onSelectionChange">
              <el-table-column type="selection" width="45" />
              <el-table-column label="类型" width="70" align="center">
                <template #default="{ row }">
                  <el-tag :color="deviceType(row).color" size="small" effect="plain" style="border:none;font-weight:bold">
                    {{ deviceType(row).label }}
                  </el-tag>
                </template>
              </el-table-column>
              <el-table-column label="状态" width="86">
                <template #default="{ row }">
                  <span class="pill" :class="row.online ? 'on' : 'off'">{{ row.online ? '在线' : '离线' }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="name" label="名称" min-width="140">
                <template #default="{ row }">
                  <b>{{ row.name }}</b>
                  <div class="muted small">{{ row.id }}</div>
                </template>
              </el-table-column>
              <el-table-column prop="model" label="型号" width="120" />
              <el-table-column label="版本" width="130">
                <template #default="{ row }">
                  <span>{{ row.version || '—' }}</span>
                  <el-tag v-if="isOutdated(row)" type="warning" size="small" effect="plain" style="margin-left:4px">可升级</el-tag>
                </template>
              </el-table-column>
              <el-table-column label="标签" width="190">
                <template #default="{ row }">
                  <template v-if="row.labels && Object.keys(row.labels).length">
                    <el-tag v-for="(v, k) in row.labels" :key="k" size="small" effect="plain" style="margin:0 3px 3px 0">
                      {{ k }}={{ v }}
                    </el-tag>
                  </template>
                  <span v-else class="muted">—</span>
                  <el-button link type="primary" size="small" style="margin-left:4px" @click="openLabels(row)">编辑</el-button>
                </template>
              </el-table-column>
              <el-table-column label="出口 IP" width="210">
                <template #default="{ row }">
                  <div class="mono" style="font-size:13px">{{ exitIP(row) || '—' }}</div>
                  <div v-if="row.remote_geo" class="muted small">{{ row.remote_geo }}</div>
                  <div v-else-if="exitIP(row) && isPrivateIP(exitIP(row))" class="muted small">内网地址</div>
                  <div v-else-if="exitIP(row)" class="muted small">归属查询中</div>
                </template>
              </el-table-column>
              <el-table-column label="最后心跳" width="110">
                <template #default="{ row }">{{ ago(row.last_seen) }}</template>
              </el-table-column>
              <el-table-column label="操作" width="300">
                <template #default="{ row }">
                  <button class="act" @click="openHomepage(row)" :disabled="!row.online">进入管理</button>
                  <button class="act" @click="openDetail(row)">详情</button>
                  <button class="act" @click="openExec(row)" :disabled="!row.online">执行</button>
                  <button class="act" @click="upgradeDevice(row)" :disabled="!row.online || !isOutdated(row)">升级</button>
                  <button class="act danger" @click="delDevice(row)">移除</button>
                </template>
              </el-table-column>
            </el-table>
            <p v-if="!filteredDevices.length" class="muted" style="margin-top:12px">
              {{ devices.length ? '没有匹配的设备' : '还没有设备。先在「注册令牌」生成一个令牌，然后在路由终端上注册。' }}
            </p>
          </el-tab-pane>

          <el-tab-pane label="版本发布" name="rel">
            <el-card v-if="latestRelease" shadow="never" style="margin-bottom:16px">
              <template #header>
                <div class="row" style="justify-content:space-between">
                  <span style="font-weight:600">当前发布版本</span>
                  <el-button size="small" @click="loadRelease" :loading="relLoading">重新读取</el-button>
                </div>
              </template>
              <div class="cards" style="margin:0">
                <div class="card" style="cursor:default">
                  <div class="k">版本</div><div class="v" style="font-size:20px">{{ latestRelease.version }}</div>
                </div>
                <div class="card" style="cursor:default">
                  <div class="k">大小</div><div class="v" style="font-size:20px">{{ formatBytes(latestRelease.size) }}</div>
                </div>
                <div class="card" style="cursor:default">
                  <div class="k">发布时间</div><div class="v" style="font-size:14px">{{ fmtTime(latestRelease.updated_at) }}</div>
                </div>
                <div class="card" style="cursor:default">
                  <div class="k">待升级</div>
                  <div class="v" :style="{color: outdatedCount ? 'var(--el-color-warning)' : 'var(--el-color-success)'}">{{ outdatedCount }}</div>
                </div>
              </div>
              <div v-if="latestRelease.sha256" class="muted small" style="margin-top:10px;word-break:break-all">
                SHA256 {{ latestRelease.sha256 }}
              </div>
              <div v-if="latestRelease.notes" class="muted small" style="margin-top:6px;white-space:pre-wrap">{{ latestRelease.notes }}</div>
            </el-card>
            <el-alert v-else type="info" :closable="false" show-icon style="margin-bottom:16px"
              title="云端还没有配置发布版本"
              description="在云端发布目录放置 mgmtd 二进制与 latest.json 后，这里会显示版本信息，并可对落后的设备一键升级。" />

            <div class="row" style="justify-content:space-between;margin-bottom:12px">
              <span class="muted">
                共 {{ devices.length }} 台，{{ devices.length - outdatedCount }} 台已是最新，{{ outdatedCount }} 台待升级
              </span>
              <el-button type="primary" :disabled="!outdatedCount || batchLoading" @click="upgradeAllOutdated" :loading="batchLoading">
                升级所有落后设备
              </el-button>
            </div>
            <el-table :data="devices" border stripe style="width:100%">
              <el-table-column label="设备" min-width="160">
                <template #default="{ row }">
                  <b>{{ row.name }}</b>
                  <div class="muted small">{{ row.id }}</div>
                </template>
              </el-table-column>
              <el-table-column label="状态" width="90">
                <template #default="{ row }">
                  <el-tag :type="row.online ? 'success' : 'info'" size="small">{{ row.online ? '在线' : '离线' }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column label="当前版本" width="140">
                <template #default="{ row }">{{ row.version || '—' }}</template>
              </el-table-column>
              <el-table-column label="对比" width="120">
                <template #default="{ row }">
                  <el-tag v-if="isOutdated(row)" type="warning" size="small" effect="plain">落后</el-tag>
                  <el-tag v-else type="success" size="small" effect="plain">最新</el-tag>
                </template>
              </el-table-column>
              <el-table-column label="最后心跳" width="120">
                <template #default="{ row }">{{ ago(row.last_seen) }}</template>
              </el-table-column>
              <el-table-column label="操作" width="120">
                <template #default="{ row }">
                  <el-button size="small" :disabled="!row.online || !isOutdated(row)" @click="upgradeDevice(row)">升级</el-button>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>

          <el-tab-pane label="注册令牌" name="tok">
            <div class="row" style="margin-bottom:12px">
              <el-input v-model="tokNote" placeholder="备注（哪台设备）" style="flex:1;min-width:200px" />
              <el-input-number v-model="tokTTL" :min="1" :max="10080" style="width:120px" title="有效期（分钟）" />
              <el-button type="primary" @click="createToken">生成注册令牌</el-button>
            </div>
            <p class="muted" style="margin-bottom:12px">令牌只显示一次。设备上执行：<code>mgmtd --cloud-enroll-token &lt;令牌&gt; --cloud-url https://1.1ai.best</code></p>
            <el-table :data="tokens" border stripe style="width:100%">
              <el-table-column prop="note" label="备注">
                <template #default="{ row }">{{ row.note || '—' }}</template>
              </el-table-column>
              <el-table-column label="创建" width="140">
                <template #default="{ row }">{{ fmtTime(row.created_at) }}</template>
              </el-table-column>
              <el-table-column label="过期" width="140">
                <template #default="{ row }">{{ fmtTime(row.expires_at) }}</template>
              </el-table-column>
              <el-table-column label="状态" width="90">
                <template #default="{ row }">
                  <el-tag v-if="row.used_at" type="info" size="small">已使用</el-tag>
                  <el-tag v-else-if="row.expires_at*1000 < Date.now()" type="warning" size="small">已过期</el-tag>
                  <el-tag v-else type="success" size="small">可用</el-tag>
                </template>
              </el-table-column>
              <el-table-column label="操作" width="90">
                <template #default="{ row }">
                  <el-button size="small" type="danger" plain @click="delToken(row.id)">删除</el-button>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>

          <el-tab-pane label="审计" name="aud">
            <div class="row" style="margin-bottom:12px">
              <el-input v-model="auditQ" placeholder="搜索操作者/设备/动作/详情" size="small" style="width:240px" clearable @keyup.enter="loadAudit" />
              <el-select v-model="auditDevice" size="small" style="width:150px;margin-left:8px" placeholder="设备" clearable>
                <el-option v-for="d in devices" :key="d.id" :label="d.name" :value="d.name" />
              </el-select>
              <el-select v-model="auditAction" size="small" style="width:150px;margin-left:8px" placeholder="动作" clearable>
                <el-option v-for="a in auditActions" :key="a" :label="a" :value="a" />
              </el-select>
              <el-select v-model="auditResult" size="small" style="width:110px;margin-left:8px" placeholder="结果" clearable>
                <el-option label="成功" value="ok" />
                <el-option label="失败" value="fail" />
                <el-option label="拒绝" value="deny" />
              </el-select>
              <el-button size="small" type="primary" style="margin-left:8px" @click="loadAudit">查询</el-button>
              <el-button size="small" @click="resetAuditFilter">清除</el-button>
              <el-button size="small" @click="exportAudit">导出 CSV</el-button>
              <span class="sp"></span>
              <span class="muted">匹配 {{ auditMatched }} / 共 {{ auditTotal }} 条</span>
            </div>
            <el-table :data="audit" border stripe style="width:100%">
              <el-table-column label="时间" width="150">
                <template #default="{ row }">{{ fmtTime(row.ts) }}</template>
              </el-table-column>
              <el-table-column prop="actor" label="操作者" width="140" />
              <el-table-column prop="device" label="设备" width="140">
                <template #default="{ row }">{{ row.device || '—' }}</template>
              </el-table-column>
              <el-table-column prop="action" label="动作" width="160" />
              <el-table-column label="结果" width="80">
                <template #default="{ row }">
                  <el-tag :type="row.result==='ok'?'success':(row.result==='deny'?'danger':'warning')" size="small">{{ row.result }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column prop="detail" label="详情" />
            </el-table>
          </el-tab-pane>

          <el-tab-pane label="告警" name="alert">
            <el-table v-if="alerts.length" :data="alerts" border stripe style="width:100%">
              <el-table-column label="时间" width="150">
                <template #default="{ row }">{{ fmtTime(row.ts) }}</template>
              </el-table-column>
              <el-table-column prop="device" label="设备" width="140" />
              <el-table-column prop="level" label="级别" width="90">
                <template #default="{ row }">
                  <el-tag :type="row.level==='critical'?'danger':(row.level==='warning'?'warning':'info')" size="small">{{ row.level }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column prop="message" label="消息" />
            </el-table>
            <el-empty v-else description="暂无告警" :image-size="80" />
          </el-tab-pane>

          <el-tab-pane label="能力边界" name="pol">
            <el-card shadow="never">
              <template #header>允许读取（GET）</template>
              <pre class="pol-pre">{{ (overview.policy?.reads || []).join('\n') }}</pre>
            </el-card>
            <el-card shadow="never" style="margin-top:12px">
              <template #header>允许写入（需二次确认）</template>
              <pre class="pol-pre">{{ (overview.policy?.writes || []).join('\n') }}</pre>
              <p class="muted" style="margin-top:10px">白名单在设备侧与云端各校验一次；不在表内的请求会被拒绝并写审计。</p>
            </el-card>
          </el-tab-pane>
        </el-tabs>

        <!-- 执行面板 -->
        <el-card v-if="execDev" shadow="never" style="margin-top:16px">
          <template #header>
            <span>执行 · {{ execDev.name }}{{ execDev.online ? '' : '（离线）' }}</span>
            <el-button size="small" style="float:right" @click="execDev = null">关闭</el-button>
          </template>
          <div class="row" style="margin-bottom:10px">
            <el-select v-model="execPath" style="flex:1;min-width:320px" filterable>
              <el-option v-for="p in execPaths" :key="p" :label="p" :value="p" />
            </el-select>
            <el-button type="primary" :loading="execLoading" @click="runExec">执行</el-button>
          </div>
          <el-input v-if="execIsWrite" v-model="execConfirm" placeholder="写操作需输入设备名确认" style="margin-bottom:10px" />
          <pre class="exec-out">{{ execOut }}</pre>
        </el-card>
      </main>

      <!-- 设备详情抽屉 -->
      <el-drawer v-model="detailVisible" title="设备详情" size="600px" :with-header="true">
        <div v-if="detailDev" class="detail-content">
          <el-descriptions :column="2" border size="small" style="margin-bottom:16px">
            <el-descriptions-item label="设备名">{{ detailDev.name }}</el-descriptions-item>
            <el-descriptions-item label="ID">{{ detailDev.id }}</el-descriptions-item>
            <el-descriptions-item label="状态">
              <el-tag :type="detailDev.online ? 'success' : 'info'" size="small">{{ detailDev.online ? '在线' : '离线' }}</el-tag>
            </el-descriptions-item>
            <el-descriptions-item label="型号">{{ detailDev.model || '—' }}</el-descriptions-item>
            <el-descriptions-item label="版本">{{ detailDev.version || '—' }}</el-descriptions-item>
            <el-descriptions-item label="出口 IP">
              <span class="mono">{{ exitIP(detailDev) || '—' }}</span>
              <span v-if="detailDev.remote_geo" class="muted" style="margin-left:8px">{{ detailDev.remote_geo }}</span>
            </el-descriptions-item>
            <el-descriptions-item label="连接来源">{{ detailDev.remote_ip || '—' }}</el-descriptions-item>
            <el-descriptions-item label="最后心跳">{{ ago(detailDev.last_seen) }}</el-descriptions-item>
          </el-descriptions>

          <el-card shadow="never" style="margin-bottom:12px" v-loading="detailLoading">
            <template #header>系统信息</template>
            <el-descriptions :column="2" border size="small" v-if="detailInfo">
              <el-descriptions-item label="主机名">{{ detailInfo.hostname || '—' }}</el-descriptions-item>
              <el-descriptions-item label="CPU">{{ detailInfo.cpu_model || '—' }}</el-descriptions-item>
              <el-descriptions-item label="CPU 核数">{{ detailInfo.cpu_cores || '—' }}</el-descriptions-item>
              <el-descriptions-item label="内存">{{ Math.round((detailInfo.mem_total_kb||0)/1024) }} MB (可用 {{ Math.round((detailInfo.mem_avail_kb||0)/1024) }} MB)</el-descriptions-item>
              <el-descriptions-item label="OS">{{ detailInfo.os_version || '—' }}</el-descriptions-item>
              <el-descriptions-item label="Go">{{ detailInfo.go_version || '—' }}</el-descriptions-item>
            </el-descriptions>
            <el-empty v-else description="加载中..." :image-size="40" />
          </el-card>

          <el-card shadow="never" style="margin-bottom:12px" v-loading="detailLoading">
            <template #header>实时状态</template>
            <el-row :gutter="12" v-if="detailStats">
              <el-col :span="8">
                <div class="detail-stat"><span class="k">CPU</span><span class="v">{{ (detailStats.cpu_percent||0).toFixed(1) }}%</span></div>
              </el-col>
              <el-col :span="8">
                <div class="detail-stat"><span class="k">内存</span><span class="v">{{ detailStats.mem_used_mb || 0 }}/{{ detailStats.mem_total_mb || 0 }} MB</span></div>
              </el-col>
              <el-col :span="8">
                <div class="detail-stat"><span class="k">负载</span><span class="v">{{ (detailStats.load1||0).toFixed(2) }}</span></div>
              </el-col>
              <el-col :span="8">
                <div class="detail-stat"><span class="k">连接数</span><span class="v">{{ detailStats.conntrack_count || 0 }}</span></div>
              </el-col>
              <el-col :span="8">
                <div class="detail-stat"><span class="k">↓ RX</span><span class="v">{{ formatBytes(detailStats.rx_bytes||0) }}</span></div>
              </el-col>
              <el-col :span="8">
                <div class="detail-stat"><span class="k">↑ TX</span><span class="v">{{ formatBytes(detailStats.tx_bytes||0) }}</span></div>
              </el-col>
            </el-row>
            <el-empty v-else description="加载中..." :image-size="40" />
          </el-card>

          <el-card shadow="never" style="margin-bottom:12px" v-loading="detailLoading">
            <template #header>接口</template>
            <el-table v-if="detailIfaces.length" :data="detailIfaces" border size="small" style="width:100%">
              <el-table-column prop="name" label="接口" width="120" />
              <el-table-column prop="ipaddr" label="IP" width="160" />
              <el-table-column label="RX" width="100">
                <template #default="{ row }">{{ formatBytes(row.rx_bytes) }}</template>
              </el-table-column>
              <el-table-column label="TX" width="100">
                <template #default="{ row }">{{ formatBytes(row.tx_bytes) }}</template>
              </el-table-column>
            </el-table>
            <el-empty v-else description="无接口数据" :image-size="40" />
          </el-card>

          <el-card shadow="never" style="margin-bottom:12px" v-loading="detailLoading">
            <template #header>WAN 状态</template>
            <el-table v-if="detailWan.length" :data="detailWan" border size="small" style="width:100%">
              <el-table-column prop="name" label="名称" width="100" />
              <el-table-column prop="interface" label="接口" width="90" />
              <el-table-column label="状态" width="80">
                <template #default="{ row }">
                  <el-tag :type="row.alive ? 'success' : 'danger'" size="small">{{ row.alive ? '在线' : '离线' }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column label="延迟" width="80">
                <template #default="{ row }">{{ row.alive ? row.latency_ms + 'ms' : '—' }}</template>
              </el-table-column>
            </el-table>
            <el-empty v-else description="无 WAN 数据" :image-size="40" />
          </el-card>

          <div class="row" style="margin-top:16px">
            <el-button type="primary" @click="openHomepage(detailDev)">打开主页</el-button>
            <el-button type="primary" @click="execFromDetail">远程执行</el-button>
            <el-button type="warning" @click="rebootDevice(detailDev)" :loading="rebootLoading">重启设备</el-button>
        <el-button type="primary" @click="upgradeDevice(detailDev)" :loading="upgradeLoading">在线升级</el-button>
          </div>
        </div>
      </el-drawer>
    <!-- 批量执行：对选中的设备跑同一个 API，结果并排看 -->
    <el-dialog v-model="batchExecVisible" title="批量执行" width="820px">
      <div class="row" style="margin-bottom:12px">
        <span style="margin-right:8px">接口</span>
        <el-select v-model="batchExecPath" filterable style="flex:1" :disabled="batchExecRunning">
          <el-option v-for="p in execPaths" :key="p" :label="p" :value="p" />
        </el-select>
        <el-button type="primary" style="margin-left:8px" :loading="batchExecRunning" @click="runBatchExec">
          执行
        </el-button>
      </div>
      <div class="muted small" style="margin-bottom:8px">
        已选 {{ batchExecTargets.length }} 台，其中在线 {{ batchExecTargets.filter(d => d.online).length }} 台。
        读操作 4 路并发；写操作串行并要求输入 CONFIRM。
      </div>
      <el-table :data="batchExecRows" border size="small" style="width:100%" max-height="380">
        <el-table-column prop="name" label="设备" width="150" />
        <el-table-column label="状态" width="110">
          <template #default="{ row }">
            <el-tag v-if="row.ok === true" type="success" size="small">{{ row.status }}</el-tag>
            <el-tag v-else-if="row.ok === false" type="danger" size="small">{{ row.status }}</el-tag>
            <el-tag v-else type="info" size="small">{{ row.status }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="summary" label="返回（截断）" min-width="420">
          <template #default="{ row }">
            <span class="mono small" style="word-break:break-all">{{ row.summary }}</span>
          </template>
        </el-table-column>
      </el-table>
      <template #footer>
        <el-button @click="batchExecVisible=false">关闭</el-button>
      </template>
    </el-dialog>

    <!-- 设备标签编辑。标签只用于分组筛选，不参与设备运行。 -->
    <el-dialog v-model="labelVisible" title="编辑设备标签" width="520px">
      <div class="muted small" style="margin-bottom:10px">
        设备：<b>{{ labelDev?.name }}</b>　（键只能用字母数字和 <code>_ . -</code>，值最长 64 位，最多 16 个）
      </div>
      <div v-for="(r, i) in labelRows" :key="i" class="row" style="margin-bottom:8px">
        <el-input v-model="r.k" placeholder="键，如 site" size="small" style="width:160px" />
        <el-input v-model="r.v" placeholder="值，如 fangchenggang" size="small" style="flex:1;margin:0 8px" />
        <el-button size="small" type="danger" plain @click="delLabelRow(i)">删</el-button>
      </div>
      <el-button size="small" @click="addLabelRow">+ 添加标签</el-button>
      <template #footer>
        <el-button @click="labelVisible=false">取消</el-button>
        <el-button type="primary" @click="saveLabels" :loading="labelSaving">保存</el-button>
      </template>
    </el-dialog>

    <!-- 修改密码对话框 -->
    <el-dialog v-model="showChangePw" title="修改密码" width="400px">
      <el-form @submit.prevent="doChangePw">
        <el-form-item label="当前密码">
          <el-input v-model="cpOld" type="password" show-password />
        </el-form-item>
        <el-form-item label="新密码">
          <el-input v-model="cpNew" type="password" show-password />
        </el-form-item>
        <el-form-item label="确认新密码">
          <el-input v-model="cpConfirm" type="password" show-password @keyup.enter="doChangePw" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="showChangePw=false">取消</el-button>
        <el-button type="primary" :loading="cpLoading" @click="doChangePw">确认修改</el-button>
      </template>
    </el-dialog>
    </template>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue';
import { ElMessage, ElMessageBox } from 'element-plus';

const token = ref<string>(localStorage.getItem('rr_cloud_token') || '');
const showChangePw = ref(false);
const cpOld = ref('');
const cpNew = ref('');
const cpConfirm = ref('');
const cpLoading = ref(false);
async function doChangePw() {
  if (!cpOld.value || !cpNew.value) { ElMessage.warning('请填写完整'); return; }
  if (cpNew.value !== cpConfirm.value) { ElMessage.error('两次新密码不一致'); return; }
  if (cpNew.value.length < 4) { ElMessage.error('新密码至少 4 位'); return; }
  cpLoading.value = true;
  try {
    await apiCall('/cloud/v1/change-password', { method:'POST', body: JSON.stringify({old_password: cpOld.value, new_password: cpNew.value}) });
    ElMessage.success('密码修改成功，请重新登录');
    showChangePw.value = false;
    cpOld.value = ''; cpNew.value = ''; cpConfirm.value = '';
    logout();
  } catch (e: any) {
    ElMessage.error(e?.message || '修改失败');
  } finally {
    cpLoading.value = false;
  }
}
const username = ref('admin');
const password = ref('');
const logging = ref(false);
const activeTab = ref('overview');
const devices = ref<any[]>([]);
const tokens = ref<any[]>([]);
const audit = ref<any[]>([]);
const overview = ref<any>({});
const alerts = ref<any[]>([]);
const searchQuery = ref('');
const statusFilter = ref('');
// 审计筛选：几百条记录没有筛选就等于查不了
const auditQ = ref('');
const auditDevice = ref('');
const auditAction = ref('');
const auditResult = ref('');
const auditActions = ref<string[]>([]);
const auditMatched = ref(0);
const auditTotal = ref(0);
const selectedDevices = ref<any[]>([]);
const refreshing = ref(false);
const rebootLoading = ref(false);
const upgradeLoading = ref(false);
const batchLoading = ref(false);

// 最新发布版本。设备表要拿它和每台的 version 比，才知道谁落后。
const latestRelease = ref<any>(null);
const relLoading = ref(false);

// 标签编辑
const labelDev = ref<any>(null);
const labelVisible = ref(false);
const labelRows = ref<{ k: string; v: string }[]>([]);
const labelSaving = ref(false);
const labelFilter = ref('');

// 后端有 Device.Labels 字段，但一个没有编辑入口的标签等于不存在。
function openLabels(row: any) {
  labelDev.value = row;
  const l = row.labels || {};
  labelRows.value = Object.entries(l).map(([k, v]) => ({ k, v: String(v) }));
  if (!labelRows.value.length) labelRows.value = [{ k: '', v: '' }];
  labelVisible.value = true;
}
function addLabelRow() {
  if (labelRows.value.length >= 16) { ElMessage.warning('最多 16 个标签'); return; }
  labelRows.value.push({ k: '', v: '' });
}
function delLabelRow(i: number) { labelRows.value.splice(i, 1); }

async function saveLabels() {
  const map: Record<string, string> = {};
  for (const r of labelRows.value) {
    const k = (r.k || '').trim();
    const v = (r.v || '').trim();
    if (!k) continue;
    if (!/^[A-Za-z0-9_.-]{1,32}$/.test(k)) { ElMessage.error('键只能用字母数字和 _ . -，最长 32 位'); return; }
    if (v.length > 64) { ElMessage.error('值最长 64 位'); return; }
    map[k] = v;
  }
  labelSaving.value = true;
  try {
    await apiCall('/cloud/v1/devices/' + labelDev.value.id + '/labels', {
      method: 'PATCH', body: JSON.stringify({ labels: map }),
    });
    ElMessage.success('标签已保存');
    labelVisible.value = false;
    await refreshAll();
  } catch (e: any) { ElMessage.error(e?.message || '保存失败'); }
  finally { labelSaving.value = false; }
}

// 已被任何设备使用过的标签键，用作筛选项
const allLabelKeys = computed(() => {
  const s = new Set<string>();
  for (const d of devices.value) for (const k of Object.keys(d.labels || {})) s.add(k);
  return [...s].sort();
});

// exec
const execDev = ref<any>(null);
const execPath = ref('/api/v1/system/info');
const execPaths = [
  '/api/v1/health', '/api/v1/system/info', '/api/v1/system/services', '/api/v1/system/disks',
  '/api/v1/system/processes', '/api/v1/system/time',
  '/api/v1/wan/status', '/api/v1/wan/links', '/api/v1/interfaces', '/api/v1/interfaces/config',
  '/api/v1/dns/config', '/api/v1/qos/limits', '/api/v1/conntrack', '/api/v1/dhcp/leases',
  '/api/v1/stats/current', '/api/v1/stats/interfaces', '/api/v1/clients',
  '/api/v1/threat/list', '/api/v1/threat/stats', '/api/v1/l7/rules', '/api/v1/l7/stats',
  '/api/v1/dpi/apps', '/api/v1/dpi/flow-stats', '/api/v1/dpi/tracker-stats',
  '/api/v1/alerts', '/api/v1/nat/rules', '/api/v1/route/table',
  '/api/v1/wireless/clients', '/api/v1/behavior/stats', '/api/v1/appid/stats',
  '/api/v1/firewall/rules', '/api/v1/tailscale/status', '/api/v1/easytier/status',
  'POST /api/v1/system/reboot', 'POST /api/v1/system/services/restart', 'POST /api/v1/dns/cache/clear',
];
const execConfirm = ref('');
const execOut = ref('选择一项后点「执行」。');
const execLoading = ref(false);

// 批量执行
const batchExecVisible = ref(false);
const batchExecPath = ref('/api/v1/wan/status');
const batchExecRows = ref<any[]>([]);
const batchExecRunning = ref(false);
// 打开弹窗时表格会被隐藏，Element Plus 会触发 selection-change 把选中清空。
// 所以进弹窗前先快照一份，后面全用这份，不去读 selectedDevices。
const batchExecTargets = ref<any[]>([]);

function openBatchExec() {
  batchExecTargets.value = [...selectedDevices.value];
  batchExecPath.value = '/api/v1/wan/status';
  batchExecRows.value = [];
  batchExecVisible.value = true;
}

// 把一条返回压成能塞进表格的一行：JSON 去掉空白后截断。
// 完整内容在这张表里没有意义，运维要的是"哪台不对"，细节点单台执行看。
function summarizeExec(raw: string): string {
  if (!raw) return '';
  try {
    const s = JSON.stringify(JSON.parse(raw));
    return s.length > 140 ? s.slice(0, 140) + '…' : s;
  } catch {
    return raw.replace(/\s+/g, ' ').slice(0, 140);
  }
}

async function runBatchExec() {
  const list = batchExecTargets.value.filter((d: any) => d.online);
  if (!list.length) { ElMessage.warning('选中的设备都不在线'); return; }

  const parts = batchExecPath.value.split(' ');
  const method = parts.length > 1 ? parts[0] : 'GET';
  const path = parts.length > 1 ? parts[1] : parts[0];
  const isWrite = method !== 'GET';

  if (isWrite) {
    // 批量写操作会在多台设备上同时触发重启/清缓存，必须让人明确确认一次
    const r = await ElMessageBox.prompt(
      '这是写操作 ' + method + ' ' + path + '，将对 ' + list.length + ' 台设备执行。输入 CONFIRM 继续：',
      '确认批量写操作',
      { inputValidator: (v: string) => v === 'CONFIRM' || '请输入 CONFIRM' },
    ).catch(() => null);
    if (!r) return;
  }

  batchExecRunning.value = true;
  batchExecRows.value = list.map((d: any) => ({ id: d.id, name: d.name, status: '等待', ok: null, summary: '' }));

  // 读操作 4 并发；写操作串行——同时让十台设备重启会一起掉线，也分不清谁失败
  const limit = isWrite ? 1 : 4;
  let cursor = 0;
  const worker = async () => {
    while (cursor < list.length) {
      const idx = cursor++;
      const row = batchExecRows.value[idx];
      row.status = '执行中';
      try {
        const r = await apiCall('/cloud/v1/devices/' + row.id + '/exec', {
          method: 'POST', body: JSON.stringify({ method, path }),
        });
        const ok = r.status >= 200 && r.status < 300;
        row.ok = ok;
        row.status = 'HTTP ' + r.status;
        const raw = r.body ? atob(r.body) : (r.error || '');
        row.summary = summarizeExec(raw);
      } catch (e: any) {
        row.ok = false;
        row.status = '失败';
        row.summary = e?.message || '失败';
      }
    }
  };
  await Promise.all(Array.from({ length: Math.min(limit, list.length) }, () => worker()));
  batchExecRunning.value = false;
  const bad = batchExecRows.value.filter((r: any) => r.ok === false).length;
  if (bad) ElMessage.warning('完成，' + bad + ' 台失败');
  else ElMessage.success('全部成功');
}

// detail drawer
const detailVisible = ref(false);
const detailDev = ref<any>(null);
const detailInfo = ref<any>(null);
const detailStats = ref<any>(null);
const detailIfaces = ref<any[]>([]);
const detailWan = ref<any[]>([]);
const detailLoading = ref(false);

// tokens
const tokNote = ref('');
const tokTTL = ref(60);

const onlineCount = computed(() => devices.value.filter(d => d.online).length);
const offlineCount = computed(() => devices.value.filter(d => !d.online).length);
const onlineRate = computed(() => (devices.value.length ? Math.round((onlineCount.value / devices.value.length) * 100) : 0));
const latestVersion = computed(() => latestRelease.value?.version || '');
const alertCount = computed(() => alerts.value.length);
const criticalCount = computed(() => alerts.value.filter((a: any) => a.level === 'critical').length);
// 版本分布：一眼看出有几台跑在旧版本上，比"待升级 N 台"更能说明散布情况
const versionDist = computed(() => {
  const m: Record<string, number> = {};
  for (const d of devices.value) {
    const v = (d as any).version || '未知';
    m[v] = (m[v] || 0) + 1;
  }
  return Object.entries(m)
    .map(([v, n]) => ({ v, n }))
    .sort((a, b) => (a.v === latestVersion.value ? -1 : b.v === latestVersion.value ? 1 : b.n - a.n));
});

// 版本落后：只有云端有发布版本、设备报了版本号、且两者不同才算。
// 设备版本为 dev 说明是本地构建，也归入"非发布版"提醒，但不参与一键升级。
function isOutdated(d: any) {
  const lv = latestVersion.value;
  if (!lv || !d.version) return false;
  return d.version !== lv;
}
const outdatedDevices = computed(() => devices.value.filter(isOutdated));
const outdatedCount = computed(() => outdatedDevices.value.length);

const filteredDevices = computed(() => {
  let list = devices.value;
  if (statusFilter.value === 'online') list = list.filter(d => d.online);
  else if (statusFilter.value === 'offline') list = list.filter(d => !d.online);
  else if (statusFilter.value === 'outdated') list = list.filter((d: any) => isOutdated(d));
  if (labelFilter.value) {
    list = list.filter(d => d.labels && d.labels[labelFilter.value] !== undefined);
  }
  if (searchQuery.value) {
    const q = searchQuery.value.toLowerCase();
    list = list.filter(d => (d.name || '').toLowerCase().includes(q) || (d.remote_ip || '').includes(q) || ((d as any).exit_ip || '').includes(q) || ((d as any).remote_geo || '').includes(q) || (d.id || '').includes(q)
      || Object.entries(d.labels || {}).some(([k, v]) => k.toLowerCase().includes(q) || String(v).toLowerCase().includes(q)));
  }
  return list;
});

const execIsWrite = computed(() => /^(POST|PUT|DELETE|PATCH) /.test(execPath.value));

async function apiCall(path: string, opt: any = {}) {
  const headers = Object.assign({'Content-Type':'application/json'}, opt.headers || {});
  if (token.value) headers['Authorization'] = 'Bearer ' + token.value;
  const r = await fetch(path, Object.assign({}, opt, { headers }));
  if (r.status === 401) { token.value = ''; localStorage.removeItem('rr_cloud_token'); throw new Error('会话已失效'); }
  const txt = await r.text();
  let js: any = null; try { js = JSON.parse(txt); } catch {}
  if (!r.ok) throw new Error((js && (js.detail || js.message)) || txt || ('HTTP ' + r.status));
  return js;
}

async function login() {
  logging.value = true;
  try {
    const r = await apiCall('/cloud/v1/login', { method:'POST', body: JSON.stringify({username:username.value, password:password.value}) });
    token.value = r.token;
    localStorage.setItem('rr_cloud_token', token.value);
    await refreshAll();
    ElMessage.success('登录成功');
  } catch (e: any) {
    ElMessage.error('登录失败：' + (e?.message || e));
  } finally { logging.value = false; }
}

function logout() { token.value = ''; localStorage.removeItem('rr_cloud_token'); }

async function refreshAll() {
  refreshing.value = true;
  try {
    overview.value = await apiCall('/cloud/v1/overview');
    const d = await apiCall('/cloud/v1/devices');
    devices.value = d.devices || [];
    const t = await apiCall('/cloud/v1/tokens');
    tokens.value = t.tokens || [];
    await loadAudit();
    await loadAlerts();
  } catch (e: any) { ElMessage.error(e?.message || '刷新失败'); }
  finally { refreshing.value = false; }
  // 版本信息独立加载：没配发布目录时 404 是正常的，
  // 不能让它把整页刷新拖成"刷新失败"。
  loadRelease();
}

async function loadRelease() {
  relLoading.value = true;
  try {
    const r = await apiCall('/cloud/v1/releases/latest');
    latestRelease.value = r?.release || null;
  } catch {
    latestRelease.value = null;
  } finally { relLoading.value = false; }
}

async function loadAudit() {
  try {
    const qs = new URLSearchParams({ limit: '300' });
    if (auditQ.value) qs.set('q', auditQ.value);
    if (auditDevice.value) qs.set('device', auditDevice.value);
    if (auditAction.value) qs.set('action', auditAction.value);
    if (auditResult.value) qs.set('result', auditResult.value);
    const a = await apiCall('/cloud/v1/audit?' + qs.toString());
    audit.value = a.entries || [];
    auditMatched.value = a.matched ?? audit.value.length;
    auditTotal.value = a.total ?? audit.value.length;
    // 动作清单从全量取，否则筛过一次之后下拉就只剩筛过的值
    if (!auditAction.value) {
      auditActions.value = [...new Set<string>((a.entries || []).map((e: any) => String(e.action || '')).filter(Boolean))].sort();
    }
  } catch { /* ignore */ }
}

// 设备自报的出口优先；直连场景下没有 exit_ip 才退回 TCP 对端。
// 走 SNI 分流时 TCP 对端永远是 127.0.0.1，显示它没有任何意义。
function exitIP(d: any) {
  if (!d) return '';
  if (d.exit_ip) return d.exit_ip;
  if (d.remote_ip && !isPrivateIP(d.remote_ip)) return d.remote_ip;
  return '';
}

// 内网地址不显示归属：127.0.0.1 / 10.x 查出来的城市是假的
function isPrivateIP(ip: string) {
  if (!ip) return false;
  if (/^(10\.|127\.|192\.168\.|169\.254\.)/.test(ip)) return true;
  if (/^172\.(1[6-9]|2\d|3[01])\./.test(ip)) return true;
  return /^(::1|f[cd][0-9a-f]{2}:)/i.test(ip);
}

// 每个标签 key 作为一组统计在线情况。设备可以同时属于多个组
// （比如 site=防城港 和 isp=联通），所以总数可能大于设备数。
const deviceGroups = computed(() => {
  const m = new Map<string, { key: string; total: number; online: number }>()
  for (const d of devices.value) {
    for (const k of Object.keys(d.labels || {})) {
      const g = m.get(k) || { key: k, total: 0, online: 0 }
      g.total++
      if (d.online) g.online++
      m.set(k, g)
    }
  }
  return [...m.values()]
    .sort((a, b) => b.total - a.total || a.key.localeCompare(b.key))
    .map(g => ({ ...g, rate: g.total ? Math.round((g.online / g.total) * 100) : 0 }))
})

function toggleGroup(key: string) {
  labelFilter.value = labelFilter.value === key ? '' : key
}

function resetAuditFilter() {
  auditQ.value = '';
  auditDevice.value = '';
  auditAction.value = '';
  auditResult.value = '';
  loadAudit();
}

// 导出当前筛选结果。前面加 BOM 是因为 Excel 打开无 BOM 的 UTF-8 CSV
// 会把中文当 ANSI 解码，整列变成乱码。
function exportAudit() {
  if (!audit.value.length) { ElMessage.info('当前没有可导出的记录'); return; }
  const esc = (v: any) => '"' + String(v ?? '').replace(/"/g, '""') + '"';
  const head = ['时间', '操作者', '设备', '动作', '结果', '详情'].map(esc).join(',');
  const body = audit.value.map((e: any) =>
    [fmtTime(e.ts), e.actor, e.device || '', e.action, e.result, e.detail || ''].map(esc).join(','),
  ).join('\r\n');
  const blob = new Blob(['\ufeff' + head + '\r\n' + body], { type: 'text/csv;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  const ts = new Date().toISOString().slice(0, 19).replace(/[:T]/g, '');
  a.href = url;
  a.download = 'audit-' + ts + '.csv';
  a.click();
  URL.revokeObjectURL(url);
  ElMessage.success('已导出 ' + audit.value.length + ' 条');
}

async function loadAlerts() {
  const now = Date.now() / 1000;
  const DAY = 86400;
  const newAlerts: any[] = [];

  for (const d of devices.value) {
    if (!d.online) {
      newAlerts.push({ ts: d.last_seen || now, device: d.name, level: 'warning', message: '设备离线' });
    } else if (isOutdated(d)) {
      newAlerts.push({
        ts: d.last_seen || now, device: d.name, level: 'info',
        message: '版本落后（' + d.version + ' → ' + latestVersion.value + '）',
      });
    }
  }

  // 安全事件独立取数：不能读 audit.value —— 那是审计页的筛选结果，
  // 用户在审计页筛一下，告警就跟着变，这不对。
  // 另外这里必须包含 fail：以前只认 deny，而登录失败、enroll 失败
  // 记的都是 fail，所以告警页一直是空的。
  try {
    const [fails, denies] = await Promise.all([
      apiCall('/cloud/v1/audit?result=fail&limit=60'),
      apiCall('/cloud/v1/audit?result=deny&limit=60'),
    ]);
    for (const e of (fails.entries || [])) {
      if (now - e.ts > DAY) continue; // 只报最近 24h，历史失败不该每天重复吵
      newAlerts.push({
        ts: e.ts, device: e.device || '—', level: 'critical',
        message: e.action + (e.detail ? ' · ' + e.detail : ''),
      });
    }
    for (const e of (denies.entries || [])) {
      if (now - e.ts > DAY) continue;
      newAlerts.push({
        ts: e.ts, device: e.device || '—', level: 'critical',
        message: '拒绝 · ' + e.action + (e.detail ? ' · ' + e.detail : ''),
      });
    }
  } catch { /* 告警取数失败不该让整页刷新失败 */ }

  alerts.value = newAlerts.sort((a, b) => b.ts - a.ts).slice(0, 50);
}

function onSelectionChange(rows: any[]) { selectedDevices.value = rows; }

async function openHomepage(row: any) {
  if (!row.online) {
    ElMessage.warning('设备离线，无法打开管理界面');
    return;
  }
  const token = localStorage.getItem('rr_cloud_token') || '';
  const base = '/cloud/v1/devices/' + row.id + '/ui/';
  // 先用带令牌的请求换一次 proxy_device cookie（HttpOnly，服务端种），
  // 再打开不带令牌的地址。令牌留在 URL 里会进浏览器历史、Referer 和
  // 服务端访问日志，而它等于这台设备的完整控制权。
  try {
    await fetch(base + '?token=' + encodeURIComponent(token), { credentials: 'include' });
  } catch {
    /* cookie 没设上也不阻断：下面的新窗口会再走一次认证 */
  }
  window.open(base, '_blank');
}

function openExec(row: any) { execDev.value = row; execConfirm.value = ''; execOut.value = '选择一项后点「执行」。'; }

async function runExec() {
  if (!execDev.value) return;
  execLoading.value = true;
  execOut.value = '执行中…';
  try {
    const parts = execPath.value.split(' ');
    const method = parts.length > 1 ? parts[0] : 'GET';
    const path = parts.length > 1 ? parts[1] : parts[0];
    const body: any = { method, path };
    if (execIsWrite.value && execConfirm.value) body.confirm = execConfirm.value;
    const r = await apiCall('/cloud/v1/devices/' + execDev.value.id + '/exec', { method:'POST', body: JSON.stringify(body) });
    let out = r.body ? atob(r.body) : '';
    try { out = JSON.stringify(JSON.parse(out), null, 2); } catch {}
    execOut.value = 'HTTP ' + r.status + (r.error ? ' · ' + r.error : '') + '\n\n' + out;
  } catch (e: any) {
    execOut.value = '失败：' + (e?.message || e);
  } finally { execLoading.value = false; }
}

async function delDevice(row: any) {
  if (!confirm('确认移除设备「' + row.name + '」？')) return;
  try { await apiCall('/cloud/v1/devices/' + row.id, { method:'DELETE' }); ElMessage.success('已移除'); refreshAll(); }
  catch (e: any) { ElMessage.error(e?.message || '失败'); }
}

async function createToken() {
  const ttl = tokTTL.value || 60;
  try {
    const r = await apiCall('/cloud/v1/tokens', { method:'POST', body: JSON.stringify({note: tokNote.value, ttl_minutes: ttl}) });
    ElMessage.success('令牌已生成，请立即复制');
    execOut.value = r.token + '\n\n设备上执行：\nmgmtd --cloud-enroll-token ' + r.token + ' --cloud-url https://1.1ai.best';
    execDev.value = null;
    refreshAll();
  } catch (e: any) { ElMessage.error(e?.message || '失败'); }
}

async function delToken(id: string) {
  if (!confirm('删除这个令牌？')) return;
  try { await apiCall('/cloud/v1/tokens/' + id, { method:'DELETE' }); refreshAll(); }
  catch (e: any) { ElMessage.error(e?.message || '失败'); }
}

// 设备详情
async function openDetail(row: any) {
  detailDev.value = row;
  detailVisible.value = true;
  detailInfo.value = null;
  detailStats.value = null;
  detailIfaces.value = [];
  detailWan.value = [];
  if (!row.online) return;
  detailLoading.value = true;
  try {
    const [info, stats, ifs, wan] = await Promise.all([
      apiCall('/cloud/v1/devices/' + row.id + '/exec', { method:'POST', body: JSON.stringify({method:'GET', path:'/api/v1/system/info'}) }),
      apiCall('/cloud/v1/devices/' + row.id + '/exec', { method:'POST', body: JSON.stringify({method:'GET', path:'/api/v1/stats/current'}) }),
      apiCall('/cloud/v1/devices/' + row.id + '/exec', { method:'POST', body: JSON.stringify({method:'GET', path:'/api/v1/interfaces'}) }),
      apiCall('/cloud/v1/devices/' + row.id + '/exec', { method:'POST', body: JSON.stringify({method:'GET', path:'/api/v1/wan/status'}) }),
    ]);
    detailInfo.value = info.body ? JSON.parse(atob(info.body)) : null;
    detailStats.value = stats.body ? JSON.parse(atob(stats.body)) : null;
    const ifsData = ifs.body ? JSON.parse(atob(ifs.body)) : null;
    detailIfaces.value = ifsData?.interfaces || [];
    const wanData = wan.body ? JSON.parse(atob(wan.body)) : null;
    detailWan.value = wanData?.status || [];
  } catch (e: any) {
    ElMessage.error('加载详情失败：' + (e?.message || e));
  } finally { detailLoading.value = false; }
}

function execFromDetail() {
  if (detailDev.value) { openExec(detailDev.value); detailVisible.value = false; }
}

async function rebootDevice(dev: any) {
  if (!dev) return;
  try {
    await ElMessageBox.confirm('确认重启设备「' + dev.name + '」？', '警告', { type: 'warning' });
  } catch { return; }
  rebootLoading.value = true;
  try {
    await apiCall('/cloud/v1/devices/' + dev.id + '/exec', { method:'POST', body: JSON.stringify({method:'POST', path:'/api/v1/system/reboot', confirm: dev.name}) });
    ElMessage.success('重启指令已发送');
  } catch (e: any) { ElMessage.error(e?.message || '失败'); }
  finally { rebootLoading.value = false; }
}

async function upgradeDevice(dev: any) {
  if (!dev) return;
  // 版本信息由云端解析：前端不拼下载地址、不自己算校验和，
  // 否则一个改过的页面就能把任意 URL 塞给设备的升级接口。
  let rel: any = null;
  try {
    const r = await apiCall('/cloud/v1/releases/latest');
    rel = r?.release || null;
  } catch { /* 拿不到版本也允许升级，只是提示少一点 */ }
  const desc = rel
    ? `将升级到 ${rel.version}（${(rel.size/1048576).toFixed(1)} MB）并重启服务。`
    : '将从云端下载最新版本并重启服务。';
  try {
    await ElMessageBox.confirm(
      '确认在线升级设备「' + dev.name + '」？\n' + desc + '\n升级期间设备会短暂断连。',
      '在线升级', { type: 'warning', confirmButtonText: '开始升级', cancelButtonText: '取消' }
    );
  } catch { return; }
  upgradeLoading.value = true;
  try {
    const r = await apiCall('/cloud/v1/devices/' + dev.id + '/upgrade', {
      method: 'POST',
      body: JSON.stringify({ confirm: dev.name }),
    });
    ElMessage.success('已下发 ' + (r?.version || '新版本') + '，设备正在重启');
  } catch (e: any) { ElMessage.error(e?.message || '升级失败'); }
  finally { upgradeLoading.value = false; }
}

async function batchReboot() {
  try {
    await ElMessageBox.confirm('确认重启 ' + selectedDevices.value.length + ' 台设备？', '批量重启', { type: 'warning' });
  } catch { return; }
  batchLoading.value = true;
  let ok = 0, fail = 0;
  for (const dev of selectedDevices.value) {
    try {
      await apiCall('/cloud/v1/devices/' + dev.id + '/exec', { method:'POST', body: JSON.stringify({method:'POST', path:'/api/v1/system/reboot', confirm: dev.name}) });
      ok++;
    } catch { fail++; }
  }
  batchLoading.value = false;
  ElMessage.success('重启完成：成功 ' + ok + '，失败 ' + fail);
  selectedDevices.value = [];
}

// 批量升级走逐台下发，不并发：设备升级会重启服务、抢下行带宽，
// 同时推十台既压中心也压链路，串行还能把失败的原因记清楚。
async function batchUpgrade() {
  const list = selectedDevices.value.filter((d: any) => d.online);
  if (!list.length) { ElMessage.warning('选中的设备都不在线'); return; }
  const ver = latestVersion.value ? '到 ' + latestVersion.value + ' ' : '到最新版本 ';
  try {
    await ElMessageBox.confirm(
      '确认把 ' + list.length + ' 台设备升级' + ver + '？\n升级期间各自断连，串行执行。',
      '批量升级', { type: 'warning', confirmButtonText: '开始升级' }
    );
  } catch { return; }
  batchLoading.value = true;
  let ok = 0; const fails: string[] = [];
  for (const dev of list) {
    try {
      await apiCall('/cloud/v1/devices/' + dev.id + '/upgrade', {
        method: 'POST', body: JSON.stringify({ confirm: dev.name }),
      });
      ok++;
    } catch (e: any) { fails.push(dev.name + '：' + (e?.message || '失败')); }
  }
  batchLoading.value = false;
  if (fails.length) ElMessage.warning('升级完成：成功 ' + ok + '，失败 ' + fails.length + '（' + fails[0] + '）');
  else ElMessage.success('已下发升级：' + ok + ' 台');
  selectedDevices.value = [];
  setTimeout(refreshAll, 3000);
}

async function upgradeAllOutdated() {
  const list = outdatedDevices.value.filter((d: any) => d.online && d.version !== 'dev');
  if (!list.length) { ElMessage.info('没有可升级的在线设备'); return; }
  try {
    await ElMessageBox.confirm(
      '有 ' + list.length + ' 台设备停留在旧版本，全部升级到 ' + latestVersion.value + '？',
      '升级所有落后设备', { type: 'warning', confirmButtonText: '全部升级' }
    );
  } catch { return; }
  batchLoading.value = true;
  let ok = 0; const fails: string[] = [];
  for (const dev of list) {
    try {
      await apiCall('/cloud/v1/devices/' + dev.id + '/upgrade', {
        method: 'POST', body: JSON.stringify({ confirm: dev.name }),
      });
      ok++;
    } catch (e: any) { fails.push(dev.name + '：' + (e?.message || '失败')); }
  }
  batchLoading.value = false;
  if (fails.length) ElMessage.warning('成功 ' + ok + '，失败 ' + fails.length);
  else ElMessage.success('已下发升级：' + ok + ' 台');
  setTimeout(refreshAll, 3000);
}

function fmtTime(ts: number) { if (!ts) return '—'; return new Date(ts * 1000).toLocaleString('zh-CN', { hour12:false }); }
function ago(ts: number) {
  if (!ts) return '从未';
  const s = Math.floor(Date.now()/1000) - ts;
  if (s < 60) return s + ' 秒前';
  if (s < 3600) return Math.floor(s/60) + ' 分钟前';
  if (s < 86400) return Math.floor(s/3600) + ' 小时前';
  return Math.floor(s/86400) + ' 天前';
}
function dur(sec: number) {
  if (!sec) return '—';
  const d = Math.floor(sec/86400), h = Math.floor(sec%86400/3600), m = Math.floor(sec%3600/60);
  return (d ? d + '天 ' : '') + (h ? h + '小时 ' : '') + m + '分';
}
function deviceType(row: any) {
  const model = (row.model || '').toLowerCase();
  const name = (row.name || '').toLowerCase();
  if (model.includes('ap') || name.includes('ap') || model.includes('access point')) {
    return { label: '无线 AP', icon: 'Wifi', color: '#409eff' };
  }
  if (model.includes('switch') || name.includes('switch') || model.includes('sw')) {
    return { label: '交换机', icon: 'Connection', color: '#67c23a' };
  }
  if (model.includes('router') || name.includes('router') || model.includes('ikuai') || model.includes('openwrt')) {
    return { label: '路由器', icon: 'Monitor', color: '#e6a23c' };
  }
  return { label: '网络设备', icon: 'Platform', color: '#909399' };
}
function formatBytes(b: number): string {
  if (!b) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0; let v = b;
  while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
  return v.toFixed(1) + ' ' + units[i];
}

let refreshTimer: any = null;
onMounted(() => {
  if (token.value) refreshAll();
  refreshTimer = setInterval(() => { if (token.value) refreshAll(); }, 15000);
});
onUnmounted(() => { if (refreshTimer) clearInterval(refreshTimer); });
</script>

<style scoped>
/* 视觉基准取自爱快云 ICC：页面淡蓝灰底，卡片纯白浮起，
   表头 12px/#666/#f9f9f9，状态用胶囊标签而不是小圆点。 */
.cloud-console { font-family: -apple-system, "Segoe UI", Roboto, "Noto Sans SC", sans-serif; background:#f6f7fd; min-height:100vh; }
.login-wrap { display:flex; align-items:center; justify-content:center; min-height:100vh; background:#f6f7fd; }
.login-card { width: 380px; }
.login-title { font-weight: 600; }
.muted { color: var(--el-text-color-secondary); font-size: 12px; }
.small { font-size: 11px; }
.mono { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
.cards { display:grid; grid-template-columns:repeat(auto-fit,minmax(150px,1fr)); gap:10px; margin-bottom:10px; }
.card { cursor:pointer; transition: transform .15s, box-shadow .15s; background:#fff; border:0 !important; border-radius:8px; }
.card:hover { transform: translateY(-2px); box-shadow:0 4px 14px rgba(23,42,80,.08); }
.card .k { color: #8c8c8c; font-size: 12px; }
.card .v { font-size: 24px; font-weight: 600; margin-top: 2px; line-height:1.25; }
.card .sub { color:#a0a0a0; font-size:11px; margin-top:2px; }
.row { display:flex; gap:10px; flex-wrap:wrap; align-items:center; }
.dot { display:inline-block; width:8px; height:8px; border-radius:50%; margin-right:6px; vertical-align:middle; }
.dot.on { background: #1fcb4f; box-shadow: 0 0 6px rgba(31,203,79,.6); }
.dot.off { background: #b8b8b8; }
.cc-header { display:flex; align-items:center; gap:10px; padding:0 20px; height:48px; background:#fff; box-shadow:0 4px 10px rgba(0,0,0,.03); position:sticky; top:0; z-index:10; flex-wrap:nowrap; }
.cc-title { font-size:15px; font-weight:600; display:flex; align-items:center; gap:8px; }
.cc-main { padding:10px; max-width:1680px; margin:0 auto; }
.sp { flex:1; }
.pol-pre { background:#f9f9f9; border:0; border-radius:8px; padding:12px; overflow:auto; max-height:420px; font-size:12px; margin:0; }
.exec-out { background:#f9f9f9; border:0; border-radius:8px; padding:12px; overflow:auto; max-height:420px; font-size:12px; margin:0; }
.detail-content { padding: 0 4px; }
.detail-stat { display:flex; flex-direction:column; gap:2px; padding:8px; background:#f6f7fd; border-radius:6px; margin-bottom:8px; }
.detail-stat .k { color: #8c8c8c; font-size:11px; }
.detail-stat .v { font-size:14px; font-weight:600; }

/* 状态胶囊：爱快云用 999px 圆角 + 12px 字 + 淡底深字，
   比 Element 的实心 tag 更轻，一排看过去不刺眼。 */
.pill { display:inline-block; padding:2px 10px; border-radius:999px; font-size:12px; line-height:18px; white-space:nowrap; }
.pill.on   { color:#0f9f3c; background:rgba(31,203,79,.12); }
.pill.off  { color:#8c8c8c; background:rgba(140,140,140,.12); }
.pill.warn { color:#d46b08; background:rgba(250,173,20,.14); }
.pill.err  { color:#cf1322; background:rgba(255,77,79,.12); }
.pill.info { color:#4794eb; background:rgba(71,148,235,.12); }

/* 表格：表头浅灰、12px、500 字重，正文 13px */
:deep(.el-table th.el-table__cell) {
  background:#f9f9f9 !important; color:#666 !important;
  font-size:12px !important; font-weight:500 !important; height:40px; padding:0;
}
:deep(.el-table td.el-table__cell) { font-size:13px; padding:8px 0; }
:deep(.el-table--border), :deep(.el-table--border .el-table__cell) { border-color:#f0f0f5; }
:deep(.el-table .cell) { padding:0 12px; }

/* 操作列用文字链接，和爱快云一致（远程登录 服务码 重启 都是无底色蓝字） */
.act { color:#4794eb; font-size:13px; cursor:pointer; background:none; border:0; padding:0; margin-right:10px; }
.act:hover { text-decoration:underline; }
.act.danger { color:#f05252; }
.act:disabled { color:#c8c8c8; cursor:not-allowed; text-decoration:none; }

/* 顶部计数标签：路由(32) 这种"分类+计数"，点击即筛选 */
.count-tabs { display:flex; gap:8px; flex-wrap:wrap; margin-bottom:10px; }
.count-tab {
  padding:4px 12px; border-radius:6px; font-size:13px; cursor:pointer;
  background:#fff; color:#595959; border:1px solid transparent; transition:all .15s;
}
.count-tab:hover { color:#4794eb; }
/* 分组条：比计数标签轻一档，避免两排同样重的控件抢注意力 */
.label-groups { display:flex; align-items:center; flex-wrap:wrap; gap:8px; margin:10px 0 4px; }
.lg-title { font-size:12px; color:#909399; margin-right:2px; }
.lg-item { display:inline-flex; align-items:center; gap:6px; padding:3px 10px; border-radius:999px;
           background:#f4f5f9; cursor:pointer; font-size:12px; color:#606266; transition:background .15s; }
.lg-item:hover { background:#e9ebf3; }
.lg-item.active { background:rgba(71,148,235,.12); color:#2563eb; }
.lg-key { font-weight:500; }
.lg-count { font-family:ui-monospace,monospace; font-weight:600; }
.lg-count.ok { color:#0f9f3c; }
.lg-count.warn { color:#d98c00; }
.lg-count.bad { color:#d33; }

.count-tab.active { background:#4794eb; color:#fff; }
.count-tab .n { opacity:.75; margin-left:2px; }

/* 仪表盘三栏 */
.dash { display:grid; gap:10px; }
.dash-3 { grid-template-columns:repeat(3,1fr); }
.dash-2 { grid-template-columns:2fr 1fr; }
@media (max-width:1100px){ .dash-3, .dash-2 { grid-template-columns:1fr; } }
.panel { background:#fff; border-radius:8px; padding:14px 16px; }
.panel-h { display:flex; align-items:center; justify-content:space-between; margin-bottom:12px; }
.panel-t { font-size:14px; font-weight:600; color:#262626; }
.panel-more { font-size:12px; color:#4794eb; cursor:pointer; }
.stat-line { display:flex; align-items:baseline; gap:8px; }
.stat-num { font-size:30px; font-weight:600; line-height:1.1; }
.stat-unit { font-size:12px; color:#8c8c8c; }
.legend { display:flex; gap:14px; font-size:12px; color:#8c8c8c; margin-top:10px; }
.legend i { display:inline-block; width:8px; height:8px; border-radius:50%; margin-right:5px; }
.alert-row { display:flex; align-items:center; gap:8px; padding:7px 0; border-bottom:1px solid #f5f5f8; font-size:13px; }
.alert-row:last-child { border-bottom:0; }
.alert-msg { flex:1; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; color:#434343; }
.alert-time { color:#a0a0a0; font-size:11px; white-space:nowrap; }
.bar-wrap { height:8px; background:#f0f2f8; border-radius:999px; overflow:hidden; margin-top:10px; }
.bar { height:100%; border-radius:999px; transition:width .4s; }
.empty-hint { color:#bfbfbf; font-size:12px; text-align:center; padding:24px 0; }
</style>
