<template>
  <div>
    <el-card shadow="never">
      <template #header><span>安全增强</span></template>

      <el-tabs v-model="tab">
        <!-- ===== Tab 1: DDoS 防护 ===== -->
        <el-tab-pane label="DDoS 防护" name="ddos">
          <el-alert
            v-if="ddosSource"
            type="info"
            :closable="false"
            show-icon
            :title="`配置来源：${ddosSource}`"
            style="margin-bottom:12px"
          />

          <el-divider content-position="left">SYN Flood</el-divider>
          <el-form inline size="small" label-width="70px">
            <el-form-item label="PPS"><el-input-number v-model="cfg.syn_flood.pps" :min="0" style="width:120px" /></el-form-item>
            <el-form-item label="BPS"><el-input-number v-model="cfg.syn_flood.bps" :min="0" style="width:120px" /></el-form-item>
            <el-form-item label="Burst"><el-input-number v-model="cfg.syn_flood.burst" :min="0" style="width:120px" /></el-form-item>
            <el-form-item label="动作">
              <el-select v-model="cfg.syn_flood.action" style="width:130px">
                <el-option label="丢弃 drop" value="drop" /><el-option label="记录 log" value="log" /><el-option label="限速 ratelimit" value="ratelimit" />
              </el-select>
            </el-form-item>
          </el-form>

          <el-divider content-position="left">ICMP Flood</el-divider>
          <el-form inline size="small" label-width="70px">
            <el-form-item label="PPS"><el-input-number v-model="cfg.icmp_flood.pps" :min="0" style="width:120px" /></el-form-item>
            <el-form-item label="BPS"><el-input-number v-model="cfg.icmp_flood.bps" :min="0" style="width:120px" /></el-form-item>
            <el-form-item label="Burst"><el-input-number v-model="cfg.icmp_flood.burst" :min="0" style="width:120px" /></el-form-item>
            <el-form-item label="动作">
              <el-select v-model="cfg.icmp_flood.action" style="width:130px">
                <el-option label="丢弃 drop" value="drop" /><el-option label="记录 log" value="log" /><el-option label="限速 ratelimit" value="ratelimit" />
              </el-select>
            </el-form-item>
          </el-form>

          <el-divider content-position="left">UDP Flood</el-divider>
          <el-form inline size="small" label-width="70px">
            <el-form-item label="PPS"><el-input-number v-model="cfg.udp_flood.pps" :min="0" style="width:120px" /></el-form-item>
            <el-form-item label="BPS"><el-input-number v-model="cfg.udp_flood.bps" :min="0" style="width:120px" /></el-form-item>
            <el-form-item label="Burst"><el-input-number v-model="cfg.udp_flood.burst" :min="0" style="width:120px" /></el-form-item>
            <el-form-item label="动作">
              <el-select v-model="cfg.udp_flood.action" style="width:130px">
                <el-option label="丢弃 drop" value="drop" /><el-option label="记录 log" value="log" /><el-option label="限速 ratelimit" value="ratelimit" />
              </el-select>
            </el-form-item>
          </el-form>

          <el-divider content-position="left">ACK Flood</el-divider>
          <el-form inline size="small" label-width="70px">
            <el-form-item label="PPS"><el-input-number v-model="cfg.ack_flood.pps" :min="0" style="width:120px" /></el-form-item>
            <el-form-item label="BPS"><el-input-number v-model="cfg.ack_flood.bps" :min="0" style="width:120px" /></el-form-item>
            <el-form-item label="Burst"><el-input-number v-model="cfg.ack_flood.burst" :min="0" style="width:120px" /></el-form-item>
            <el-form-item label="动作">
              <el-select v-model="cfg.ack_flood.action" style="width:130px">
                <el-option label="丢弃 drop" value="drop" /><el-option label="记录 log" value="log" /><el-option label="限速 ratelimit" value="ratelimit" />
              </el-select>
            </el-form-item>
          </el-form>

          <el-divider content-position="left">其它</el-divider>
          <el-form inline size="small" label-width="130px">
            <el-form-item label="Ping of Death">
              <el-switch v-model="cfg.ping_of_death" />
            </el-form-item>
            <el-form-item label="端口扫描 PPS">
              <el-input-number v-model="cfg.port_scan_pps" :min="0" style="width:120px" />
            </el-form-item>
            <el-form-item label="端口扫描窗口">
              <el-input-number v-model="cfg.port_scan_window" :min="0" style="width:120px" />
            </el-form-item>
            <el-form-item label="封禁秒数">
              <el-input-number v-model="cfg.block_seconds" :min="0" style="width:120px" />
            </el-form-item>
          </el-form>

          <el-divider content-position="left">白名单</el-divider>
          <div v-for="(w, i) in cfg.whitelist" :key="i" style="display:flex; gap:8px; margin-bottom:6px; max-width:520px">
            <PresetInput v-model="cfg.whitelist[i]" :presets="IP_OR_CIDR" placeholder="IP / CIDR，如 1.2.3.4 或 10.0.0.0/8" />
            <el-button :disabled="whitelistSaving" @click="removeWhitelist(i)">删除</el-button>
          </div>
          <el-empty v-if="!cfg.whitelist.length" description="暂无白名单条目" :image-size="40" style="padding-top:0" />
          <el-input
            v-model="newWhitelist"
            placeholder="输入 IP / CIDR 后点击添加，如 192.168.1.100"
            style="max-width:400px; margin-top:6px"
            @keyup.enter="addWhitelist"
          >
            <template #append><el-button :disabled="whitelistSaving" @click="addWhitelist">添加</el-button></template>
          </el-input>

          <!-- 后端拒绝 0.0.0.0/0 的 detail 会显示在这里 -->
          <el-alert
            v-if="ddosDetail"
            type="error"
            :closable="false"
            show-icon
            :title="ddosDetail"
            style="margin-top:12px"
          />

          <div style="margin-top:14px; display:flex; gap:10px">
            <el-button type="primary" :loading="ddosPreviewing" @click="previewDDoS">预览规则</el-button>
            <el-button type="primary" plain :loading="ddosApplying" @click="applyDDoS">应用</el-button>
          </div>

          <pre v-if="ddosNft" class="tool-pre">{{ ddosNft }}</pre>
          <el-alert
            v-if="ddosAppResp"
            :type="ddosAppResp.applied ? 'success' : 'danger'"
            :closable="false"
            show-icon
            :title="ddosAppResp.applied ? '已应用' : '应用失败'"
            style="margin-top:8px"
          />
          <pre v-if="ddosAppResp && ddosAppResp.output" class="tool-pre">{{ ddosAppResp.output }}</pre>
        </el-tab-pane>

        <!-- ===== Tab 2: 时间段策略 ===== -->
        <el-tab-pane label="时间段策略" name="timesched">
          <el-descriptions v-if="tsHeader" :column="3" border size="small" style="margin-bottom:12px">
            <el-descriptions-item label="当前时间">{{ tsHeader.now }}</el-descriptions-item>
            <el-descriptions-item label="时区">{{ tsHeader.timezone }}</el-descriptions-item>
            <el-descriptions-item label="规则数">{{ tsHeader.count }}</el-descriptions-item>
          </el-descriptions>

          <div style="margin-bottom:10px">
            <el-button type="primary" size="small" @click="openNewRule">新增规则</el-button>
            <el-button size="small" :loading="tsLoading" @click="loadTimeSchedule" style="margin-left:8px">刷新</el-button>
          </div>

          <el-table :data="tsRules" size="small" border style="width:100%" empty-text="暂无时间段规则">
            <el-table-column prop="name" label="名称" min-width="120" />
            <el-table-column label="星期" min-width="120">
              <template #default="{ row }">{{ fmtDays(row.days) }}</template>
            </el-table-column>
            <el-table-column label="时间段" width="120">
              <template #default="{ row }">{{ fmtMin(row.start_min) }} - {{ fmtMin(row.end_min) }}</template>
            </el-table-column>
            <el-table-column label="目标" min-width="120">
              <template #default="{ row }">{{ (row.targets || []).join(', ') || '全部' }}</template>
            </el-table-column>
            <el-table-column label="动作" width="100">
              <template #default="{ row }">{{ actionLabel(row.action) }}</template>
            </el-table-column>
            <el-table-column label="限速(kbps)" width="100">
              <template #default="{ row }">{{ row.rate_kbps || '—' }}</template>
            </el-table-column>
            <el-table-column label="启用" width="70">
              <template #default="{ row }">{{ row.enabled ? '是' : '否' }}</template>
            </el-table-column>
            <el-table-column label="当前生效" width="100">
              <template #default="{ row }">
                <el-tag :type="row.active_now ? 'success' : 'info'" size="small">{{ row.active_now ? '生效' : '未生效' }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column label="操作" width="80">
              <template #default="{ row }">
                <el-button size="small" type="danger" @click="deleteTimeSchedule(row.id)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>

          <!-- 后端拒绝跨零点的 detail 显示在这里 -->
          <el-alert v-if="tsDetail" type="error" :closable="false" show-icon :title="tsDetail" style="margin-top:12px" />

          <div v-if="tsNft" style="margin-top:12px">
            <div style="display:flex; gap:10px; margin-bottom:8px">
              <el-button type="primary" size="small" :loading="tsPreviewing" @click="previewTimeSchedule">预览规则</el-button>
              <el-button type="primary" plain size="small" :loading="tsApplying" @click="applyTimeSchedule">应用</el-button>
            </div>
            <pre class="tool-pre">{{ tsNft }}</pre>
            <el-alert
              v-if="tsAppResp"
              :type="tsAppResp.applied ? 'success' : 'danger'"
              :closable="false"
              show-icon
              :title="tsAppResp.applied ? '已应用' : '应用失败'"
              style="margin-top:8px"
            />
            <pre v-if="tsAppResp && tsAppResp.output" class="tool-pre">{{ tsAppResp.output }}</pre>
          </div>

          <!-- 新增规则弹窗 -->
          <el-dialog v-model="ruleDialog" title="新增时间段规则" width="560px">
            <el-form label-width="110px" size="small">
              <el-form-item label="规则名">
                <el-input v-model="newRule.name" placeholder="如：工作日限制办公网" />
              </el-form-item>
              <el-form-item label="生效星期">
                <el-checkbox-group v-model="newRule.days">
                  <el-checkbox :value="0">周日</el-checkbox>
                  <el-checkbox :value="1">周一</el-checkbox>
                  <el-checkbox :value="2">周二</el-checkbox>
                  <el-checkbox :value="3">周三</el-checkbox>
                  <el-checkbox :value="4">周四</el-checkbox>
                  <el-checkbox :value="5">周五</el-checkbox>
                  <el-checkbox :value="6">周六</el-checkbox>
                </el-checkbox-group>
              </el-form-item>
              <el-form-item label="开始时刻">
                <el-time-picker v-model="startTime" format="HH:mm" value-format="HH:mm" style="width:130px" />
              </el-form-item>
              <el-form-item label="结束时刻">
                <el-time-picker v-model="endTime" format="HH:mm" value-format="HH:mm" style="width:130px" />
              </el-form-item>
              <el-form-item label="目标">
                <el-input v-model="newRule.targetsText" placeholder="逗号分隔，如 ip:10.0.0.0/8、port:443；留空为全部" />
              </el-form-item>
              <el-form-item label="动作">
                <el-select v-model="newRule.action" style="width:180px">
                  <el-option label="阻断 block" value="block" />
                  <el-option label="限速 ratelimit" value="ratelimit" />
                  <el-option label="仅允许 allow_only" value="allow_only" />
                </el-select>
              </el-form-item>
              <el-form-item label="限速(kbps)">
                <el-input-number v-model="newRule.rate_kbps" :min="0" style="width:150px" />
              </el-form-item>
              <el-form-item label="启用">
                <el-switch v-model="newRule.enabled" />
              </el-form-item>
            </el-form>
            <div v-if="ruleError" style="margin-bottom:8px">
              <el-alert type="error" :closable="false" show-icon :title="ruleError" />
            </div>
            <template #footer>
              <el-button size="small" @click="ruleDialog = false">取消</el-button>
              <el-button size="small" type="primary" @click="saveNewRule">确定</el-button>
            </template>
          </el-dialog>
        </el-tab-pane>

        <!-- ===== Tab 3: Firewall Rules ===== -->
        <el-tab-pane label="防火墙规则" name="firewall">
          <el-alert v-if="fwDetail" type="error" :closable="false" show-icon :title="fwDetail" style="margin-bottom:12px" />
          <el-form inline size="small" label-width="70px" style="margin-bottom:10px">
            <el-form-item>
              <el-button type="primary" size="small" :loading="fwLoading" @click="loadFirewall">加载</el-button>
              <el-button type="primary" size="small" :loading="fwSaving" @click="saveFirewall" style="margin-left:8px">保存</el-button>
            </el-form-item>
          </el-form>
          <el-table :data="fwRules" size="small" border style="width:100%" empty-text="暂无防火墙规则">
            <!-- 链必须可编辑：jump 到自定义链的前提是"有一条规则把该链声明为 chain"。
                 原来这里是只读文本、固定 input，用户在界面上根本无法声明 lan 之类的
                 自定义链，于是"跳转目标"填什么都只会得到 422「目标链未声明」。 -->
            <el-table-column prop="Chain" label="链" width="140">
              <template #default="scope">
                <el-select v-model="scope.row.Chain" size="small" filterable allow-create
                           default-first-option style="width:100%" placeholder="链">
                  <el-option v-for="c in FW_CHAINS" :key="c" :label="c" :value="c" />
                </el-select>
              </template>
            </el-table-column>
            <el-table-column prop="Src" label="源地址" min-width="150">
              <template #default="scope">
                <AddrInput v-model="scope.row.Src" size="small" placeholder="IP/CIDR，或模式 fd00:200:*、@device:<MAC>；留空为全部" />
              </template>
            </el-table-column>
            <el-table-column prop="Dst" label="目的地址" min-width="150">
              <template #default="scope">
                <AddrInput v-model="scope.row.Dst" size="small" placeholder="IP/CIDR，或模式 fd00:200:*、@device:<MAC>；留空为全部" />
              </template>
            </el-table-column>
            <el-table-column prop="Proto" label="协议" width="100">
              <template #default="scope">
                <el-select v-model="scope.row.Proto" size="small" placeholder="任意" style="width:100%">
                  <el-option label="任意" value="" />
                  <el-option label="tcp" value="tcp" />
                  <el-option label="udp" value="udp" />
                  <el-option label="icmp" value="icmp" />
                </el-select>
              </template>
            </el-table-column>
            <el-table-column prop="DPort" label="目的端口" width="120">
              <template #default="scope">
                <PresetInput v-model="scope.row.DPort" :presets="PORTS" size="small" placeholder="如 80 或 8000-9000" style="width:100%" />
              </template>
            </el-table-column>
            <el-table-column prop="Jump" label="跳转目标" width="130">
              <template #default="scope">
                <!-- 填了目标链等于 "jump <target>"：把包交给这条自定义链继续匹配。
                     留空就是普通规则。后端会校验目标链必须已在别的规则里声明过。 -->
                <el-input v-model="scope.row.Jump" size="small" placeholder="如 lan（留空不跳转）" />
              </template>
            </el-table-column>
            <el-table-column prop="Action" label="动作" width="120">
              <template #default="scope">
                <el-select v-model="scope.row.Action" size="small" style="width:100%">
                  <el-option label="接受 accept" value="accept" />
                  <el-option label="丢弃 drop" value="drop" />
                  <el-option label="拒绝 reject" value="reject" />
                </el-select>
              </template>
            </el-table-column>
            <!-- 操作列固定在右侧：8 列在小屏（<1000px）会横向溢出，
                 不固定的话滚动时看不到"删除"，用户会以为这行删不掉。 -->
            <el-table-column label="操作" width="90" fixed="right">
              <template #default="scope">
                <el-button size="small" type="danger" @click="removeFirewallRule(scope.$index)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
          <div style="display:flex; gap:8px; margin-top:10px">
            <el-button type="primary" size="small" @click="addFirewallRule">新增规则</el-button>
          </div>
          <div v-if="fwNft" style="margin-top:12px">
            <div style="font-weight:bold; margin-bottom:4px">渲染的 nftables：</div>
            <pre class="tool-pre">{{ fwNft }}</pre>
          </div>
        </el-tab-pane>

        <!-- ===== Tab 4: NAT Rules ===== -->
        <el-tab-pane label="NAT 规则" name="nat">
          <el-alert v-if="natDetail" type="error" :closable="false" show-icon :title="natDetail" style="margin-bottom:12px" />
          <el-form inline size="small" label-width="70px" style="margin-bottom:10px">
            <el-form-item>
              <el-button type="primary" size="small" :loading="natLoading" @click="loadNAT">加载</el-button>
              <el-button type="primary" size="small" :loading="natSaving" @click="saveNAT" style="margin-left:8px">保存</el-button>
            </el-form-item>
          </el-form>
          <el-table :data="natRules" size="small" border style="width:100%" empty-text="暂无 NAT 规则">
            <el-table-column prop="Type" label="类型" width="120">
              <template #default="scope">
                <el-select v-model="scope.row.Type" size="small" style="width:100%">
                  <el-option label="源 NAT (masquerade)" value="masquerade" />
                  <el-option label="端口映射 (portforward)" value="portforward" />
                </el-select>
              </template>
            </el-table-column>
            <el-table-column prop="Interface" label="出接口" width="120">
              <template #default="scope">
                <PresetInput v-model="scope.row.Interface" :presets="IFACES" size="small" placeholder="如 eth0" style="width:100%" />
              </template>
            </el-table-column>
            <el-table-column prop="Proto" label="协议" width="90">
              <template #default="scope">
                <el-select v-model="scope.row.Proto" size="small" placeholder="任意" style="width:100%">
                  <el-option label="任意" value="" />
                  <el-option label="tcp" value="tcp" />
                  <el-option label="udp" value="udp" />
                </el-select>
              </template>
            </el-table-column>
            <el-table-column prop="SrcPort" label="源端口" width="120">
              <template #default="scope">
                <PresetInput v-model="scope.row.SrcPort" :presets="PORTS" size="small" placeholder="如 80" style="width:100%" />
              </template>
            </el-table-column>
            <el-table-column prop="DstAddr" label="目的地址" width="140">
              <template #default="scope">
                <PresetInput v-model="scope.row.DstAddr" :presets="PRIVATE_IPS" size="small" placeholder="如 192.168.1.10" style="width:100%" />
              </template>
            </el-table-column>
            <el-table-column prop="DstPort" label="目的端口" width="120">
              <template #default="scope">
                <PresetInput v-model="scope.row.DstPort" :presets="PORTS" size="small" placeholder="如 80" style="width:100%" />
              </template>
            </el-table-column>
            <el-table-column prop="ToPort" label="映射端口" width="120">
              <template #default="scope">
                <PresetInput v-model="scope.row.ToPort" :presets="PORTS" size="small" placeholder="如 8080" style="width:100%" />
              </template>
            </el-table-column>
            <el-table-column label="操作" width="90">
              <template #default="scope">
                <el-button size="small" type="danger" @click="removeNATRule(scope.$index)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
          <div style="display:flex; gap:8px; margin-top:10px">
            <el-button type="primary" size="small" @click="addNATRule">新增规则</el-button>
          </div>
          <div v-if="natNft" style="margin-top:12px">
            <div style="font-weight:bold; margin-bottom:4px">渲染的 nftables：</div>
            <pre class="tool-pre">{{ natNft }}</pre>
          </div>
        </el-tab-pane>

        <!-- ===== Tab 5b: 端口映射 ===== -->
        <el-tab-pane label="端口映射" name="portmap">
          <el-alert v-if="portmapDetail" type="error" :closable="false" show-icon :title="portmapDetail" style="margin-bottom:12px" />
          <el-form inline size="small" label-width="70px" style="margin-bottom:10px">
            <el-form-item>
              <el-button type="primary" size="small" :loading="portmapLoading" @click="loadPortmap">加载</el-button>
              <el-button type="primary" size="small" :loading="portmapSaving" @click="savePortmap" style="margin-left:8px">保存</el-button>
            </el-form-item>
          </el-form>
          <el-table :data="portmapRules" size="small" border style="width:100%" empty-text="暂无端口映射规则">
            <el-table-column prop="name" label="名称" min-width="120">
              <template #default="scope">
                <el-input v-model="scope.row.name" size="small" placeholder="如 web" />
              </template>
            </el-table-column>
            <el-table-column prop="proto" label="协议" width="90">
              <template #default="scope">
                <el-select v-model="scope.row.proto" size="small" style="width:100%">
                  <el-option label="tcp" value="tcp" />
                  <el-option label="udp" value="udp" />
                </el-select>
              </template>
            </el-table-column>
            <el-table-column prop="ext_port" label="外部端口" width="120">
              <template #default="scope">
                <PresetInput v-model="scope.row.ext_port" :presets="PORTS" size="small" placeholder="如 8080" style="width:100%" />
              </template>
            </el-table-column>
            <el-table-column prop="int_ip" label="内网 IP" min-width="150">
              <template #default="scope">
                <PresetInput v-model="scope.row.int_ip" :presets="PRIVATE_IPS" size="small" placeholder="如 192.168.1.10" style="width:100%" />
              </template>
            </el-table-column>
            <el-table-column prop="int_port" label="内网端口" width="120">
              <template #default="scope">
                <PresetInput v-model="scope.row.int_port" :presets="PORTS" size="small" placeholder="如 80" style="width:100%" />
              </template>
            </el-table-column>
            <el-table-column label="启用" width="80">
              <template #default="scope">
                <el-switch v-model="scope.row.enabled" size="small" />
              </template>
            </el-table-column>
            <!-- 保存是整份列表覆盖语义，未保存的新行没有 id，不能拿它去 DELETE；按索引删。 -->
            <el-table-column label="操作" width="90" fixed="right">
              <template #default="scope">
                <el-button size="small" type="danger" @click="removePortmapRule(scope.$index)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
          <div style="display:flex; gap:8px; margin-top:10px">
            <el-button type="primary" size="small" @click="addPortmapRule">新增规则</el-button>
          </div>
        </el-tab-pane>

        <!-- ===== Tab 5: Webfilter ===== -->
        <el-tab-pane label="Web 过滤" name="webfilter">
          <el-alert v-if="wfDetail" type="error" :closable="false" show-icon :title="wfDetail" style="margin-bottom:12px" />
          <el-form inline size="small" label-width="70px" style="margin-bottom:10px">
            <el-form-item>
              <el-button type="primary" size="small" :loading="wfLoading" @click="loadWebfilter">加载规则</el-button>
              <el-button type="primary" size="small" :loading="wfSaving" @click="saveWebfilter" style="margin-left:8px">保存规则</el-button>
              <el-button type="success" size="small" :loading="wfApplying" @click="applyWebfilter" style="margin-left:8px">应用到系统</el-button>
              <el-button size="small" :loading="wfStatusLoading" @click="loadWebfilterStatus" style="margin-left:8px">应用状态</el-button>
            </el-form-item>
          </el-form>
          <el-table :data="wfRules" size="small" border style="width:100%" empty-text="暂无过滤规则">
            <el-table-column prop="Domain" label="域名 / IP" min-width="220">
              <template #default="scope">
                <PresetInput v-model="scope.row.Domain" :presets="HOSTS" size="small" placeholder="如 example.com 或 1.2.3.4" style="width:100%" />
              </template>
            </el-table-column>
            <el-table-column prop="Action" label="动作" width="120">
              <template #default="scope">
                <el-select v-model="scope.row.Action" size="small" style="width:100%">
                  <el-option label="拦截 block" value="block" />
                  <el-option label="允许 allow" value="allow" />
                </el-select>
              </template>
            </el-table-column>
            <el-table-column prop="Enabled" label="启用" width="80">
              <template #default="scope">
                <el-switch v-model="scope.row.Enabled" />
              </template>
            </el-table-column>
            <el-table-column label="操作" width="90">
              <template #default="scope">
                <el-button size="small" type="danger" @click="removeWebfilterRule(scope.$index)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
          <div style="display:flex; gap:8px; margin-top:10px">
            <el-button type="primary" size="small" @click="addWebfilterRule">新增规则</el-button>
          </div>
          <div v-if="wfDnsmasq" style="margin-top:12px">
            <div style="font-weight:bold; margin-bottom:4px">dnsmasq 配置预览：</div>
            <pre class="tool-pre">{{ wfDnsmasq }}</pre>
          </div>
          <div v-if="wfApplyStatus" style="margin-top:12px">
            <div style="font-weight:bold; margin-bottom:4px">最近应用状态：</div>
            <pre class="tool-pre">{{ wfApplyStatus }}</pre>
          </div>
        </el-tab-pane>
        <!-- ===== Tab 6: 防火墙日志分析 ===== -->
        <el-tab-pane label="防火墙日志分析" name="fwlog">
          <el-alert v-if="fwlogDetail" type="error" :closable="false" show-icon :title="fwlogDetail" style="margin-bottom:12px" />
          <div style="display:flex; gap:8px; margin-bottom:12px">
            <el-button type="primary" size="small" :loading="fwlogLoading" @click="loadFwLogAnalysis">加载分析</el-button>
            <el-button size="small" :loading="fwlogSuggLoading" @click="loadFwLogSuggestions">加载封禁建议</el-button>
          </div>

          <el-alert v-if="fwlogAvailable === false" type="warning" :closable="false" show-icon
            :title="fwlogReason || '防火墙日志不可用'" style="margin-bottom:12px" />

          <el-descriptions v-if="fwlogSummary" :column="4" border size="small" style="margin-bottom:12px">
            <el-descriptions-item label="日志条数">{{ fwlogCount }}</el-descriptions-item>
            <el-descriptions-item v-for="(v, k) in fwlogSummary" :key="k" :label="String(k)">
              <pre style="margin:0; white-space:pre-wrap">{{ typeof v === 'object' ? JSON.stringify(v) : v }}</pre>
            </el-descriptions-item>
          </el-descriptions>

          <el-divider content-position="left">Top Talkers（按丢弃数降序）</el-divider>
          <el-table :data="fwlogTopTalkers" size="small" border style="width:100%" empty-text="暂无数据">
            <el-table-column prop="ip" label="源 IP" min-width="160" />
            <el-table-column prop="total" label="总数" width="90" />
            <el-table-column prop="dropped" label="丢弃" width="90" />
            <el-table-column prop="bytes" label="字节" width="120" />
          </el-table>

          <el-divider content-position="left">可疑来源（60s 窗口内 drop>50）</el-divider>
          <el-tag v-for="ip in fwlogSuspicious" :key="ip" type="danger" style="margin:0 6px 6px 0">{{ ip }}</el-tag>
          <el-empty v-if="!fwlogSuspicious.length" description="无可疑来源" :image-size="40" style="padding:8px 0" />

          <el-divider content-position="left">封禁建议（仅建议，不会自动封禁）</el-divider>
          <el-alert type="info" :closable="false" show-icon title="这些只是建议，不会自动封禁；请手动加入防火墙规则。" style="margin-bottom:8px" />
          <el-table :data="fwlogSuggestions" size="small" border style="width:100%" empty-text="暂无建议">
            <el-table-column prop="src_ip" label="源 IP" min-width="160" />
            <el-table-column prop="count" label="丢弃次数" width="110" />
            <el-table-column prop="reason" label="原因" min-width="180" />
          </el-table>
          <div v-if="fwlogNote" style="margin-top:8px; font-size:13px; color:#606266">{{ fwlogNote }}</div>
          <div v-if="fwlogApplied !== null" style="margin-top:4px; font-size:13px; color:#606266">applied={{ fwlogApplied }}</div>
        </el-tab-pane>
        <!-- ===== Tab 7: ARP 绑定（IP-MAC） ===== -->
        <el-tab-pane label="ARP 绑定" name="arpbind">
          <el-alert v-if="arpbDetail" type="error" :closable="false" show-icon :title="arpbDetail" style="margin-bottom:12px" />
          <div style="display:flex; gap:8px; margin-bottom:12px; align-items:center; flex-wrap:wrap">
            <el-button type="primary" size="small" :loading="arpbLoading" @click="loadArpBindings">刷新在线终端</el-button>
            <el-button type="primary" size="small" :disabled="!arpbSelected.length" :loading="arpbBinding"
              @click="bindSelectedArp">批量绑定（{{ arpbSelected.length }}）</el-button>
            <el-input v-model="arpbFilter" size="small" placeholder="按 IP / MAC / 接口过滤" clearable style="width:220px" />
            <el-checkbox v-model="arpbOnlyUnbound" size="small">只看未绑定</el-checkbox>
            <span style="font-size:13px; color:#606266">
              在线 {{ arpbOnline }} · 已绑定 {{ arpbBound }}
            </span>
          </div>
          <el-alert type="info" :closable="false" show-icon style="margin-bottom:8px"
            title="绑定会写入内核邻居表 permanent 条目（ip neigh replace … nud permanent）；重启后由 systemd 保留，解绑即删除该条目。" />
          <el-table :data="arpbFiltered" size="small" border style="width:100%" empty-text="暂无在线终端"
            @selection-change="onArpSelect">
            <el-table-column type="selection" width="46" />
            <el-table-column prop="IP" label="IP" min-width="140" />
            <el-table-column prop="MAC" label="MAC" min-width="170">
              <template #default="scope">
                <span v-if="scope.row.MAC" style="font-family:ui-monospace,monospace">{{ scope.row.MAC }}</span>
                <span v-else style="color:#c0c4cc">—</span>
              </template>
            </el-table-column>
            <el-table-column prop="Iface" label="接口" min-width="110" />
            <el-table-column label="状态" width="120">
              <template #default="scope">
                <el-tag size="small" :type="arpbStateType(scope.row.State)">{{ scope.row.State }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column label="绑定" width="100">
              <template #default="scope">
                <el-tag size="small" :type="scope.row.Bound ? 'success' : 'info'">
                  {{ scope.row.Bound ? '已绑定' : '未绑定' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column label="操作" width="110" fixed="right">
              <template #default="scope">
                <el-button v-if="scope.row.Bound" size="small" type="danger"
                  :loading="arpbRowBusy === scope.row.Iface + '|' + scope.row.IP"
                  @click="unbindArpRow(scope.row)">解绑</el-button>
                <el-button v-else size="small" type="primary" :disabled="!scope.row.MAC"
                  :loading="arpbRowBusy === scope.row.Iface + '|' + scope.row.IP"
                  @click="bindArpRow(scope.row)">绑定</el-button>
              </template>
            </el-table-column>
          </el-table>
          <div v-if="arpbLastResults.length" style="margin-top:12px">
            <div style="font-weight:bold; margin-bottom:4px">最近一次批量结果：</div>
            <pre class="tool-pre">{{ arpbResultsText }}</pre>
          </div>
        </el-tab-pane>
      </el-tabs>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import PresetInput from '../components/PresetInput.vue';
import AddrInput from '../components/AddrInput.vue';
import { CIDRS, HOSTS, IFACES, IP_OR_CIDR, PORTS, PRIVATE_IPS } from '../utils/presets';
import { ref, reactive, onMounted, computed } from 'vue';
import { ElMessage, ElMessageBox } from 'element-plus';
import api from '../api';

function showError(e: any, fallback: string) {
  const d = e?.response?.data;
  if (d?.message) {
    ElMessage.error(d.detail ? `${d.message}：${d.detail}` : d.message);
  } else {
    ElMessage.error(fallback);
  }
}

function errDetail(e: any): string {
  const d = e?.response?.data;
  if (d?.detail) return String(d.detail);
  if (d?.message) return String(d.message);
  return '';
}
// 配置是否加载失败：失败时表单是空的，保存必须被拦下，否则会用空数据覆盖真实配置。
const LoadFailed = ref(false);

const tab = ref('timesched');
const WEEKDAYS = ['周日', '周一', '周二', '周三', '周四', '周五', '周六'];
function fmtDays(days: number[] | undefined): string {
  if (!days || !days.length) return '每天';
  return days.map(d => WEEKDAYS[d] ?? d).join(',');
}
function fmtMin(m: number): string {
  if (m == null) return '—';
  const h = Math.floor(m / 60);
  const mm = m % 60;
  return `${String(h).padStart(2, '0')}:${String(mm).padStart(2, '0')}`;
}
function actionLabel(a: string): string {
  switch (a) {
    case 'block': return '阻断';
    case 'ratelimit': return '限速';
    case 'allow_only': return '仅允许';
    default: return a;
  }
}

// ---- Tab 1: DDoS ----
const ddosSource = ref('');
const ddosDetail = ref('');
const ddosNft = ref('');
const ddosPreviewing = ref(false);
const ddosApplying = ref(false);
const ddosAppResp = ref<any>(null);
const newWhitelist = ref('');
const whitelistSaving = ref(false);

const cfg = reactive({
  syn_flood: { pps: 0, bps: 0, burst: 0, action: 'drop', log_prefix: '' },
  icmp_flood: { pps: 0, bps: 0, burst: 0, action: 'drop', log_prefix: '' },
  udp_flood: { pps: 0, bps: 0, burst: 0, action: 'drop', log_prefix: '' },
  ack_flood: { pps: 0, bps: 0, burst: 0, action: 'drop', log_prefix: '' },
  ping_of_death: false,
  port_scan_pps: 0,
  port_scan_window: 10,
  block_seconds: 600,
  whitelist: [] as string[],
});

async function loadDDoS() {
  LoadFailed.value = false; // 每次重新加载先清标志，否则一次失败会永久锁死保存
  try {
    const res = await api.get('/api/v1/security/ddos');
    const d = res.data || {};
    ddosSource.value = d.source || '';
    if (d.config) {
      // 防御：后端历史版本可能把 nil slice 序列化成 null，
      // 直接 Object.assign 会用 null 覆盖掉初始的 []，模板里 .length 立刻崩，
      // 而症状是整个 tab 空白 —— 极难定位。数组字段一律兜底成 []。
      const c = { ...d.config };
      if (!Array.isArray(c.whitelist)) c.whitelist = [];
      Object.assign(cfg, c);
    }
  } catch (e: any) {
    LoadFailed.value = true;
    showError(e, '加载 DDoS 配置失败');
  }
}

function addWhitelist() {
  const v = newWhitelist.value.trim();
  if (!v) return;
  cfg.whitelist.push(v);
  newWhitelist.value = '';
}
function removeWhitelist(i: number) {
  cfg.whitelist.splice(i, 1);
}

async function previewDDoS() {
  ddosDetail.value = '';
  ddosNft.value = '';
  ddosAppResp.value = null;
  ddosPreviewing.value = true;
  try {
    const res = await api.post('/api/v1/security/ddos', { config: cfg });
    if (res.data?.nft) ddosNft.value = res.data.nft;
  } catch (e: any) {
    LoadFailed.value = true;
    ddosDetail.value = errDetail(e) || '预览失败';
    showError(e, '预览 DDoS 规则失败');
  } finally {
    ddosPreviewing.value = false;
  }
}

async function applyDDoS() {
  // 加载失败时表单是空的，此时保存会把真实配置覆盖成空。拦在入口，
  // 而不是只记一个没人读的标记。
  if (LoadFailed.value) { ElMessage.error('配置加载失败，保存会用空数据覆盖现有设置；请刷新页面后重试'); return }
  ddosDetail.value = '';
  ddosAppResp.value = null;
  ddosApplying.value = true;
  try {
    const res = await api.post('/api/v1/security/ddos', { config: cfg, confirm: true });
    ddosAppResp.value = res.data || {};
    if (res.data?.nft) ddosNft.value = res.data.nft;
  } catch (e: any) {
    LoadFailed.value = true;
    ddosDetail.value = errDetail(e) || '应用失败';
    showError(e, '应用 DDoS 配置失败');
  } finally {
    ddosApplying.value = false;
  }
}

// ---- Tab 2: 时间段策略 ----
const tsLoading = ref(false);
const tsHeader = ref<any>(null);
const tsRules = ref<any[]>([]);
const tsDetail = ref('');
const tsNft = ref('');
const tsPreviewing = ref(false);
const tsApplying = ref(false);
const tsAppResp = ref<any>(null);

const ruleDialog = ref(false);
const ruleError = ref('');
const startTime = ref('09:00');
const endTime = ref('18:00');
const newRule = reactive({
  name: '',
  days: [] as number[],
  targetsText: '',
  action: 'block',
  rate_kbps: 0,
  enabled: true,
});

async function loadTimeSchedule() {
  LoadFailed.value = false; // 每次重新加载先清标志，否则一次失败会永久锁死保存
  tsLoading.value = true;
  tsDetail.value = '';
  try {
    const res = await api.get('/api/v1/policy/timeschedule');
    const d = res.data || {};
    tsHeader.value = { now: d.now, timezone: d.timezone, count: d.count };
    tsRules.value = d.rules || [];
  } catch (e: any) {
    LoadFailed.value = true;
    showError(e, '加载时间段策略失败');
  } finally {
    tsLoading.value = false;
  }
}

function timeToMin(t: string): number {
  const [h, m] = t.split(':').map(Number);
  return (h || 0) * 60 + (m || 0);
}

function openNewRule() {
  ruleError.value = '';
  newRule.name = '';
  newRule.days = [];
  newRule.targetsText = '';
  newRule.action = 'block';
  newRule.rate_kbps = 0;
  newRule.enabled = true;
  startTime.value = '09:00';
  endTime.value = '18:00';
  ruleDialog.value = true;
}

function saveNewRule() {
  ruleError.value = '';
  if (!newRule.name.trim()) { ruleError.value = '规则名不能为空'; return; }
  const sm = timeToMin(startTime.value);
  const em = timeToMin(endTime.value);
  if (em <= sm) { ruleError.value = '结束时刻必须晚于开始时刻（跨零点必须拆成两条规则：如 23:00-24:00 与 00:00-02:00）'; return; }
  const rule: any = {
    name: newRule.name.trim(),
    days: [...newRule.days],
    start_min: sm,
    end_min: em,
    targets: newRule.targetsText.split(',').map(s => s.trim()).filter(Boolean),
    action: newRule.action,
    rate_kbps: newRule.rate_kbps,
    enabled: newRule.enabled,
  };
  tsRules.value.push(rule);
  ruleDialog.value = false;
  // 重新加载 nft 预览
  previewTimeSchedule();
}

async function previewTimeSchedule() {
  tsDetail.value = '';
  tsNft.value = '';
  tsAppResp.value = null;
  tsPreviewing.value = true;
  try {
    const res = await api.post('/api/v1/policy/timeschedule', { rules: tsRules.value });
    if (res.data?.nft) tsNft.value = res.data.nft;
  } catch (e: any) {
    LoadFailed.value = true;
    tsDetail.value = errDetail(e) || '预览失败';
    showError(e, '预览时间段规则失败');
  } finally {
    tsPreviewing.value = false;
  }
}

async function applyTimeSchedule() {
  // 加载失败时表单是空的，此时保存会把真实配置覆盖成空。拦在入口，
  // 而不是只记一个没人读的标记。
  if (LoadFailed.value) { ElMessage.error('配置加载失败，保存会用空数据覆盖现有设置；请刷新页面后重试'); return }
  tsDetail.value = '';
  tsAppResp.value = null;
  tsApplying.value = true;
  try {
    const res = await api.post('/api/v1/policy/timeschedule', { rules: tsRules.value, confirm: true });
    tsAppResp.value = res.data || {};
    if (res.data?.nft) tsNft.value = res.data.nft;
  } catch (e: any) {
    LoadFailed.value = true;
    tsDetail.value = errDetail(e) || '应用失败';
    showError(e, '应用时间段规则失败');
  } finally {
    tsApplying.value = false;
  }
}

// ---------- Tab 3: Firewall Rules ----------
const fwLoading = ref(false);
const fwSaving = ref(false);
const fwDetail = ref('');
const fwRules = ref<{Chain: string; Src: string; Dst: string; Proto: string; DPort: string; Action: string; Jump: string}[]>([]);
// 内置链 + 允许用户自己敲链名（allow-create）。自定义链只有在"某条规则的链等于它"
// 时才算声明，后端会校验 jump 的目标必须已声明。
const FW_CHAINS = ['input', 'forward', 'output'];
const fwNft = ref('');

async function loadFirewall() {
  LoadFailed.value = false; // 每次重新加载先清标志，否则一次失败会永久锁死保存
  fwLoading.value = true;
  fwDetail.value = '';
  fwNft.value = '';
  try {
    const res = await api.get('/api/v1/firewall/rules');
    const d = res.data || {};
    fwRules.value = d.rules || [];
    if (d.nft) fwNft.value = d.nft;
  } catch (e: any) {
    LoadFailed.value = true;
    fwDetail.value = errDetail(e) || '加载防火墙规则失败';
    showError(e, '加载防火墙规则失败');
  } finally {
    fwLoading.value = false;
  }
}

function addFirewallRule() {
  fwRules.value.push({ Chain: 'input', Src: '', Dst: '', Proto: '', DPort: '', Action: 'accept', Jump: '' });
}

function removeFirewallRule(index: number) {
  fwRules.value.splice(index, 1);
}

async function saveFirewall() {
  // 加载失败时表单是空的，此时保存会把真实配置覆盖成空。拦在入口，
  // 而不是只记一个没人读的标记。
  if (LoadFailed.value) { ElMessage.error('配置加载失败，保存会用空数据覆盖现有设置；请刷新页面后重试'); return }
  fwSaving.value = true;
  fwDetail.value = '';
  fwNft.value = '';
  try {
    // 填了 Jump 的规则，后端要求 Action 为空或 "jump"；这里统一成 "jump"，
    // 免得用户填了目标链却因为 Action 还是 accept 被校验拒掉。
    const payload = fwRules.value.map((r) => (r.Jump ? { ...r, Action: 'jump' } : r));
    const res = await api.post('/api/v1/firewall/rules', { rules: payload });
    const d = res.data || {};
    fwRules.value = d.rules || [];
    if (d.nft) fwNft.value = d.nft;
    // 模式规则（* / @）当前未命中地址时后端仍保存成功（前缀到位后自动生效），
    // resolved_warnings 是用户唯一能知道「这条暂时没生效」的地方，必须提示。
    if (Array.isArray(d.resolved_warnings) && d.resolved_warnings.length) {
      ElMessage.warning(`部分模式规则当前未生效：${d.resolved_warnings.join('；')}`);
    }
  } catch (e: any) {
    LoadFailed.value = true;
    fwDetail.value = errDetail(e) || '保存防火墙规则失败';
    showError(e, '保存防火墙规则失败');
  } finally {
    fwSaving.value = false;
  }
}

// ---------- Tab 4: NAT Rules ----------
const natLoading = ref(false);
const natSaving = ref(false);
const natDetail = ref('');
const natRules = ref<{Type: string; Interface: string; Proto: string; SrcPort: string; DstAddr: string; DstPort: string; ToPort: string}[]>([]);
const natNft = ref('');

async function loadNAT() {
  LoadFailed.value = false; // 每次重新加载先清标志，否则一次失败会永久锁死保存
  natLoading.value = true;
  natDetail.value = '';
  natNft.value = '';
  try {
    const res = await api.get('/api/v1/nat/rules');
    const d = res.data || {};
    natRules.value = (d.rules || []).map((r: any) => ({
      Type: r.type ?? r.Type ?? 'masquerade',
      Interface: r.interface ?? r.Interface ?? '',
      Proto: r.proto ?? r.Proto ?? '',
      SrcPort: r.src_port ?? r.SrcPort ?? '',
      DstAddr: r.dst_addr ?? r.DstAddr ?? '',
      DstPort: r.dst_port ?? r.DstPort ?? '',
      ToPort: r.to_port ?? r.ToPort ?? '',
    }));
    if (d.nft) natNft.value = d.nft;
  } catch (e: any) {
    LoadFailed.value = true;
    natDetail.value = errDetail(e) || '加载 NAT 规则失败';
    showError(e, '加载 NAT 规则失败');
  } finally {
    natLoading.value = false;
  }
}

function addNATRule() {
  natRules.value.push({ Type: 'masquerade', Interface: '', Proto: '', SrcPort: '', DstAddr: '', DstPort: '', ToPort: '' });
}

function removeNATRule(index: number) {
  natRules.value.splice(index, 1);
}

async function saveNAT() {
  // 加载失败时表单是空的，此时保存会把真实配置覆盖成空。拦在入口，
  // 而不是只记一个没人读的标记。
  if (LoadFailed.value) { ElMessage.error('配置加载失败，保存会用空数据覆盖现有设置；请刷新页面后重试'); return }
  natSaving.value = true;
  natDetail.value = '';
  natNft.value = '';
  try {
    const wire = natRules.value.map((r) => ({
      type: r.Type, interface: r.Interface, proto: r.Proto,
      src_port: r.SrcPort, dst_addr: r.DstAddr, dst_port: r.DstPort, to_port: r.ToPort,
    }));
    const res = await api.post('/api/v1/nat/rules', { rules: wire });
    const d = res.data || {};
    natRules.value = (d.rules || []).map((r: any) => ({
      Type: r.type ?? r.Type ?? 'masquerade',
      Interface: r.interface ?? r.Interface ?? '',
      Proto: r.proto ?? r.Proto ?? '',
      SrcPort: r.src_port ?? r.SrcPort ?? '',
      DstAddr: r.dst_addr ?? r.DstAddr ?? '',
      DstPort: r.dst_port ?? r.DstPort ?? '',
      ToPort: r.to_port ?? r.ToPort ?? '',
    }));
    if (d.nft) natNft.value = d.nft;
  } catch (e: any) {
    LoadFailed.value = true;
    natDetail.value = errDetail(e) || '保存 NAT 规则失败';
    showError(e, '保存 NAT 规则失败');
  } finally {
    natSaving.value = false;
  }
}

// ---------- Tab 5: Webfilter ----------
const wfLoading = ref(false);
const wfSaving = ref(false);
const wfApplying = ref(false);
const wfStatusLoading = ref(false);
const wfDetail = ref('');
const wfRules = ref<{Domain: string; Action: string; Enabled: boolean}[]>([]);
const wfDnsmasq = ref('');
const wfApplyStatus = ref<string>('');

async function loadWebfilter() {
  LoadFailed.value = false; // 每次重新加载先清标志，否则一次失败会永久锁死保存
  wfLoading.value = true;
  wfDetail.value = '';
  wfDnsmasq.value = '';
  try {
    const res = await api.get('/api/v1/webfilter/rules');
    const d = res.data || {};
    wfRules.value = (d.rules || []).map((r: any) => ({
      Domain: r.domain ?? r.Domain ?? '',
      Action: r.action ?? r.Action ?? 'block',
      Enabled: r.enabled ?? r.Enabled ?? false,
    }));
    if (d.dnsmasq) wfDnsmasq.value = d.dnsmasq;
  } catch (e: any) {
    LoadFailed.value = true;
    wfDetail.value = errDetail(e) || '加载 Web 过滤规则失败';
    showError(e, '加载 Web 过滤规则失败');
  } finally {
    wfLoading.value = false;
  }
}

function addWebfilterRule() {
  wfRules.value.push({ Domain: '', Action: 'block', Enabled: true });
}

function removeWebfilterRule(index: number) {
  wfRules.value.splice(index, 1);
}

async function saveWebfilter() {
  // 加载失败时表单是空的，此时保存会把真实配置覆盖成空。拦在入口，
  // 而不是只记一个没人读的标记。
  if (LoadFailed.value) { ElMessage.error('配置加载失败，保存会用空数据覆盖现有设置；请刷新页面后重试'); return }
  wfSaving.value = true;
  wfDetail.value = '';
  wfDnsmasq.value = '';
  try {
    const wire = wfRules.value.map((r) => ({ domain: r.Domain, action: r.Action, enabled: r.Enabled }));
    const res = await api.post('/api/v1/webfilter/rules', { rules: wire });
    const d = res.data || {};
    wfRules.value = (d.rules || []).map((r: any) => ({
      Domain: r.domain ?? r.Domain ?? '',
      Action: r.action ?? r.Action ?? 'block',
      Enabled: r.enabled ?? r.Enabled ?? false,
    }));
    if (d.dnsmasq) wfDnsmasq.value = d.dnsmasq;
    if (d.detail) {
      wfDetail.value = d.detail;
      if (d.applied) ElMessage.success(d.detail);
      else ElMessage.warning(d.detail);
    }
  } catch (e: any) {
    LoadFailed.value = true;
    wfDetail.value = errDetail(e) || '保存 Web 过滤规则失败';
    showError(e, '保存 Web 过滤规则失败');
  } finally {
    wfSaving.value = false;
  }
}

async function applyWebfilter() {
  // 加载失败时表单是空的，此时保存会把真实配置覆盖成空。拦在入口，
  // 而不是只记一个没人读的标记。
  if (LoadFailed.value) { ElMessage.error('配置加载失败，保存会用空数据覆盖现有设置；请刷新页面后重试'); return }
  wfApplying.value = true;
  wfDetail.value = '';
  wfApplyStatus.value = '';
  try {
    const wire = wfRules.value.map((r) => ({ domain: r.Domain, action: r.Action, enabled: r.Enabled }));
    const res = await api.post('/api/v1/webfilter/apply', { rules: wire });
    const d = res.data || {};
    if (d.ok) {
      ElMessage.success('应用成功');
      if (d.script) wfApplyStatus.value = d.script;
    } else {
      wfDetail.value = '应用失败';
    }
  } catch (e: any) {
    LoadFailed.value = true;
    wfDetail.value = errDetail(e) || '应用 Web 过滤失败';
    showError(e, '应用 Web 过滤失败');
  } finally {
    wfApplying.value = false;
  }
}

async function loadWebfilterStatus() {
  LoadFailed.value = false; // 每次重新加载先清标志，否则一次失败会永久锁死保存
  wfStatusLoading.value = true;
  wfApplyStatus.value = '';
  try {
    const res = await api.get('/api/v1/webfilter/apply-status');
    const d = res.data || {};
    const parts: string[] = [];
    parts.push(`ok: ${d.ok}`);
    if (d.error) parts.push(`error: ${d.error}`);
    if (d.script) parts.push(`script:\n${d.script}`);
    if (d.applied_at) parts.push(`applied_at: ${new Date(d.applied_at * 1000).toLocaleString()}`);
    wfApplyStatus.value = parts.join('\n');
  } catch (e: any) {
    LoadFailed.value = true;
    wfApplyStatus.value = errDetail(e) || '获取应用状态失败';
    showError(e, '获取应用状态失败');
  } finally {
    wfStatusLoading.value = false;
  }
}

onMounted(() => { loadDDoS(); loadTimeSchedule(); loadArpBindings(); });

// ---------- Tab 7: ARP 绑定（IP-MAC） ----------
interface ArpBindingRow {
  Iface: string;
  IP: string;
  MAC: string;
  State: string;
  Bound: boolean;
}
interface ArpBindResultRow {
  iface: string;
  ip: string;
  mac?: string;
  ok: boolean;
  already?: boolean;
  error?: string;
}
const arpbRows = ref<ArpBindingRow[]>([]);
const arpbSelected = ref<ArpBindingRow[]>([]);
const arpbFilter = ref('');
const arpbOnlyUnbound = ref(false);
const arpbOnline = ref(0);
const arpbBound = ref(0);
const arpbDetail = ref('');
const arpbLoading = ref(false);
const arpbBinding = ref(false);
const arpbRowBusy = ref('');
const arpbLastResults = ref<ArpBindResultRow[]>([]);

const arpbFiltered = computed(() => {
  const q = arpbFilter.value.trim().toLowerCase();
  return arpbRows.value.filter((r) => {
    if (arpbOnlyUnbound.value && r.Bound) return false;
    if (!q) return true;
    return `${r.IP} ${r.MAC} ${r.Iface}`.toLowerCase().includes(q);
  });
});

const arpbResultsText = computed(() =>
  arpbLastResults.value
    .map((r) => `${r.ok ? '✓' : '✗'} ${r.ip} ${r.mac || ''} @ ${r.iface}${r.ok ? '' : ' — ' + (r.error || '失败')}`)
    .join('\n'),
);

function arpbStateType(state: string): 'success' | 'warning' | 'info' | 'danger' {
  const s = (state || '').toUpperCase();
  if (s === 'PERMANENT') return 'success';
  if (s === 'REACHABLE') return 'success';
  if (s === 'STALE' || s === 'DELAY' || s === 'PROBE') return 'warning';
  return 'info';
}

function onArpSelect(rows: ArpBindingRow[]) {
  arpbSelected.value = rows;
}

async function loadArpBindings() {
  arpbLoading.value = true;
  arpbDetail.value = '';
  try {
    const res = await api.get('/api/v1/arp/bindings');
    const d = res.data || {};
    arpbRows.value = d.bindings || [];
    arpbOnline.value = d.online ?? 0;
    arpbBound.value = d.bound ?? 0;
  } catch (e: any) {
    arpbDetail.value = errDetail(e) || '加载在线终端失败';
    showError(e, '加载在线终端失败');
  } finally {
    arpbLoading.value = false;
  }
}

async function bindSelectedArp() {
  const items = arpbSelected.value.filter((r) => r.MAC && !r.Bound);
  if (!items.length) {
    ElMessage.warning('请选择至少一台未绑定且有 MAC 的终端');
    return;
  }
  arpbBinding.value = true;
  arpbDetail.value = '';
  try {
    const res = await api.post('/api/v1/arp/bindings', {
      bindings: items.map((r) => ({ iface: r.Iface, ip: r.IP, mac: r.MAC })),
    });
    const d = res.data || {};
    arpbLastResults.value = d.results || [];
    if (d.failed) ElMessage.warning(`绑定完成：成功 ${d.ok}，失败 ${d.failed}`);
    else ElMessage.success(`已绑定 ${d.ok} 台终端`);
  } catch (e: any) {
    const body = e?.response?.data;
    arpbLastResults.value = body?.results || [];
    arpbDetail.value = errDetail(e) || '批量绑定失败';
    showError(e, '批量绑定失败');
  } finally {
    arpbBinding.value = false;
    await loadArpBindings();
  }
}

async function bindArpRow(row: ArpBindingRow) {
  arpbRowBusy.value = row.Iface + '|' + row.IP;
  try {
    await api.post('/api/v1/arp/bindings', {
      bindings: [{ iface: row.Iface, ip: row.IP, mac: row.MAC }],
    });
    ElMessage.success(`已绑定 ${row.IP}`);
  } catch (e: any) {
    showError(e, `绑定 ${row.IP} 失败`);
  } finally {
    arpbRowBusy.value = '';
    await loadArpBindings();
  }
}

async function unbindArpRow(row: ArpBindingRow) {
  try {
    await ElMessageBox.confirm(`确定解绑 ${row.IP}（${row.MAC}）？`, '提示', { type: 'warning' });
  } catch {
    return;
  }
  arpbRowBusy.value = row.Iface + '|' + row.IP;
  try {
    await api.delete('/api/v1/arp/bindings', {
      data: { bindings: [{ iface: row.Iface, ip: row.IP }] },
    });
    ElMessage.success(`已解绑 ${row.IP}`);
  } catch (e: any) {
    showError(e, `解绑 ${row.IP} 失败`);
  } finally {
    arpbRowBusy.value = '';
    await loadArpBindings();
  }
}

// ---------- Tab 2: TimeSchedule Delete ----------
async function deleteTimeSchedule(id: string) {
  try {
    await ElMessageBox.confirm('确定删除该时间段规则？', '提示', { type: 'warning' });
  } catch {
    return;
  }
  try {
    const res = await api.delete('/api/v1/policy/timeschedule/' + encodeURIComponent(id));
    if (res.data?.deleted) {
      ElMessage.success('已删除');
    } else {
      ElMessage.warning('规则不存在或已删除');
    }
    await loadTimeSchedule();
  } catch (e: any) {
    LoadFailed.value = true;
    showError(e, '删除失败');
  }
}

// ---------- Portmap ----------
// 后端结构体 mgmtd/internal/portmap.Rule：id/name/proto(tcp|udp)/ext_port/int_ip/int_port/enabled。
// 端口是 int，从输入框回来的是字符串，保存前统一转数字，否则后端 json 解码直接 400。
const portmapLoading = ref(false);
const portmapSaving = ref(false);
const portmapDetail = ref('');
const portmapRules = ref<any[]>([]);

function toPortInt(v: any): number {
  if (typeof v === 'number') return v;
  const n = parseInt(String(v ?? '').trim(), 10);
  return Number.isFinite(n) ? n : 0;
}

async function loadPortmap() {
  LoadFailed.value = false; // 每次重新加载先清标志，否则一次失败会永久锁死保存
  portmapLoading.value = true;
  portmapDetail.value = '';
  try {
    const res = await api.get('/api/v1/portmap/rules');
    const d = res.data || {};
    portmapRules.value = d.rules || [];
  } catch (e: any) {
    LoadFailed.value = true;
    portmapDetail.value = errDetail(e) || '加载端口映射规则失败';
    showError(e, '加载端口映射规则失败');
  } finally {
    portmapLoading.value = false;
  }
}

function addPortmapRule() {
  // 新行没有 id（后端只存规则内容，id 由调用方给，0 表示未分配）；proto 由后端校验，默认 tcp。
  portmapRules.value.push({ id: 0, name: '', proto: 'tcp', ext_port: '', int_ip: '', int_port: '', enabled: true });
}

function removePortmapRule(index: number) {
  portmapRules.value.splice(index, 1);
}

async function savePortmap() {
  // 加载失败时表单是空的，此时保存会把真实配置覆盖成空。拦在入口。
  if (LoadFailed.value) { ElMessage.error('配置加载失败，保存会用空数据覆盖现有设置；请刷新页面后重试'); return }
  if (!portmapRules.value.length) { ElMessage.warning('至少需要一条端口映射规则：请先新增一行'); return }
  portmapSaving.value = true;
  portmapDetail.value = '';
  try {
    // 成功即代表已落盘并下发，不用再 GET 一遍：后端把 req.Rules 原样回填。
    const rules = portmapRules.value.map((r) => ({
      ...r,
      ext_port: toPortInt(r.ext_port),
      int_port: toPortInt(r.int_port),
      enabled: !!r.enabled,
    }));
    const res = await api.post('/api/v1/portmap/rules', { rules });
    const d = res.data || {};
    portmapRules.value = d.rules || rules;
    ElMessage.success(d.applied === false ? '已保存（未下发 nftables）' : '已保存');
  } catch (e: any) {
    portmapDetail.value = errDetail(e) || '保存端口映射规则失败';
    showError(e, '保存端口映射规则失败');
  } finally {
    portmapSaving.value = false;
  }
}

async function deletePortmapRule(id: number) {
  try {
    await ElMessageBox.confirm('确定删除该端口映射规则？', '提示', { type: 'warning' });
  } catch {
    return;
  }
  try {
    const res = await api.delete('/api/v1/portmap/rules/' + encodeURIComponent(String(id)));
    // 后端删到空列表时不再下发 nft，成功但不 applied；这里别再动 LoadFailed，重载由 loadPortmap 自己重置。
    if (res.data?.deleted) {
      ElMessage.success('已删除');
    } else {
      ElMessage.warning('规则不存在或已删除');
    }
    await loadPortmap();
  } catch (e: any) {
    portmapDetail.value = errDetail(e) || '删除失败';
    showError(e, '删除失败');
  }
}

// ---------- 防火墙日志分析 ----------
// GET /api/v1/firewall/log/analysis -> {available, reason?, count, summary, top_talkers, suspicious, suggestions}
// GET /api/v1/firewall/log/suggestions -> {available, reason?, suggestions, applied, note}
const fwlogLoading = ref(false);
const fwlogSuggLoading = ref(false);
const fwlogDetail = ref('');
const fwlogAvailable = ref<boolean | null>(null);
const fwlogReason = ref('');
const fwlogCount = ref(0);
const fwlogSummary = ref<any>(null);
const fwlogTopTalkers = ref<any[]>([]);
const fwlogSuspicious = ref<string[]>([]);
const fwlogSuggestions = ref<any[]>([]);
const fwlogNote = ref('');
const fwlogApplied = ref<boolean | null>(null);

function fwlogErr(e: any, fallback: string) {
  fwlogDetail.value = errDetail(e) || fallback;
  showError(e, fallback);
}

async function loadFwLogAnalysis() {
  LoadFailed.value = false; // 每次重新加载先清标志，否则一次失败会永久锁死保存
  fwlogLoading.value = true;
  fwlogDetail.value = '';
  try {
    const res = await api.get('/api/v1/firewall/log/analysis');
    const d = res.data || {};
    fwlogAvailable.value = d.available !== false;
    fwlogReason.value = d.reason || '';
    fwlogCount.value = d.count || 0;
    fwlogSummary.value = d.summary || null;
    fwlogTopTalkers.value = d.top_talkers || [];
    fwlogSuspicious.value = d.suspicious || [];
    fwlogSuggestions.value = d.suggestions || [];
  } catch (e: any) {
    LoadFailed.value = true;
    fwlogErr(e, '加载防火墙日志分析失败');
  } finally {
    fwlogLoading.value = false;
  }
}

async function loadFwLogSuggestions() {
  LoadFailed.value = false; // 每次重新加载先清标志，否则一次失败会永久锁死保存
  fwlogSuggLoading.value = true;
  fwlogDetail.value = '';
  try {
    const res = await api.get('/api/v1/firewall/log/suggestions');
    const d = res.data || {};
    fwlogAvailable.value = d.available !== false;
    fwlogReason.value = d.reason || '';
    fwlogSuggestions.value = d.suggestions || [];
    fwlogApplied.value = (d.applied === undefined ? null : !!d.applied);
    fwlogNote.value = d.note || '';
  } catch (e: any) {
    LoadFailed.value = true;
    fwlogErr(e, '加载封禁建议失败');
  } finally {
    fwlogSuggLoading.value = false;
  }
}
</script>

<style scoped>
.tool-pre {
  background: #f5f7fa;
  border: 1px solid #ebeef5;
  border-radius: 6px;
  padding: 10px 12px;
  font-size: 12px;
  line-height: 1.5;
  font-family: ui-monospace, SFMono-Regular, "Courier New", monospace;
  overflow: auto;
  max-height: 400px;
  white-space: pre-wrap;
  word-break: break-all;
  margin-top: 8px;
}
</style>