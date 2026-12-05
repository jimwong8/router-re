<template>
  <el-container class="app">
    <el-header v-if="!isLogin" class="topbar">
      <div class="brand">router-re</div>
      <button class="icon-btn" :title="collapsed ? '展开菜单' : '收起菜单'" @click="collapsed = !collapsed">
        {{ collapsed ? '☰' : '«' }}
      </button>
      <span class="crumb">{{ crumb }}</span>
      <div class="spacer" />
      <el-tag v-if="managed" size="small" type="success" effect="plain" style="margin-right: 8px">
        云端托管
      </el-tag>
      <span class="user">{{ username }}</span>
      <button v-if="!managed" class="icon-btn" @click="showChangePw = true">修改密码</button>
      <button v-if="!managed" class="icon-btn" @click="logout">退出</button>
    </el-header>

    <el-container class="body">
      <!-- 窄屏下侧栏是抽屉：::width 只在宽屏生效，窄屏用 transform 推入推出 -->
      <div v-if="!isLogin && !collapsed" class="sidebar-mask" @click="collapsed = true" />
      <el-aside v-if="!isLogin" :width="collapsed ? '0px' : '232px'" class="sidebar" :class="{ open: !collapsed }">
        <el-menu
          class="nav-menu"
          :default-active="activePath"
          :default-openeds="openedGroups"
          @select="onMenuSelect"
          router
          unique-opened
        >
          <el-sub-menu v-for="g in groups" :key="g.title" :index="g.title">
            <template #title>
              <span class="group-title">{{ g.title }}</span>
              <span class="group-count">{{ g.items.length }}</span>
            </template>
            <el-menu-item v-for="it in g.items" :key="it.path" :index="it.path">
              <span class="item-label">{{ it.label }}</span>
            </el-menu-item>
          </el-sub-menu>
        </el-menu>
      </el-aside>

      <el-main class="main">
        <router-view />
      </el-main>
    </el-container>

    <!-- 修改密码：任何已登录用户改自己的密码（后端校验旧密码、身份取自 token） -->
    <el-dialog v-model="showChangePw" title="修改密码" width="400px">
      <el-form label-width="90px">
        <el-form-item label="当前密码">
          <el-input v-model="cpOld" type="password" show-password autocomplete="current-password" />
        </el-form-item>
        <el-form-item label="新密码">
          <el-input v-model="cpNew" type="password" show-password placeholder="8-64 位，含字母和数字" autocomplete="new-password" />
        </el-form-item>
        <el-form-item label="确认新密码">
          <el-input v-model="cpConfirm" type="password" show-password autocomplete="new-password" @keyup.enter="doChangePw" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="showChangePw = false">取消</el-button>
        <el-button type="primary" :loading="cpBusy" @click="doChangePw">确定</el-button>
      </template>
    </el-dialog>
  </el-container>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { ElMessage } from 'element-plus';
import api from './api';

import { navGroups, type NavGroup } from './nav';

// 分组骨架照 iKuai 4.0（虚拟专网、对象管理、扩展服务…），只挂真实存在的路由
const groups: NavGroup[] = navGroups;

const route = useRoute();
const router = useRouter();
const collapsed = ref(typeof window !== 'undefined' && window.innerWidth <= 820);

// 窄屏点完菜单就收起抽屉，宽屏保持展开状态不变
function onMenuSelect() {
  if (window.innerWidth <= 820) collapsed.value = true;
}

const activePath = computed(() => route.path);
const isLogin = computed(() => route.path === '/login');
const username = ref(localStorage.getItem('router_user') || 'admin');

// 由云代理注入的 window.__CLOUD_MANAGED__ 决定是否处于托管模式。
// 托管时设备身份由 router-agent 注入，本页不提供改密/退出：
// 改设备密码会让 agent 保存的凭据失效，而"退出"在这里没有意义。
const managed = ref((window as any).__CLOUD_MANAGED__ === true);

// 面包屑：分组 / 页面，和侧栏的分组名一致
const currentGroup = computed(() =>
  groups.find((g) => g.items.some((it) => it.path === route.path)),
);
const crumb = computed(() => {
  const g = currentGroup.value;
  if (!g) return '';
  const it = g.items.find((i) => i.path === route.path);
  if (!it) return g.title;
  // 分组名和页面名相同时不重复（"系统概览 / 系统概览" 读起来像 bug）
  return it.label === g.title ? g.title : `${g.title} / ${it.label}`;
});

// 当前页所在分组默认展开，否则进了页面看不到高亮在哪
const openedGroups = computed(() =>
  groups.filter((g) => g.items.some((it) => it.path === route.path)).map((g) => g.title),
);

function logout() {
  localStorage.removeItem('router_token');
  localStorage.removeItem('router_user');
  router.push('/login');
}

// 修改自己密码
const showChangePw = ref(false);
const cpOld = ref('');
const cpNew = ref('');
const cpConfirm = ref('');
const cpBusy = ref(false);
async function doChangePw() {
  if (!cpOld.value) { ElMessage.error('请输入当前密码'); return; }
  if (cpNew.value.length < 8) { ElMessage.error('新密码至少 8 位'); return; }
  if (cpNew.value !== cpConfirm.value) { ElMessage.error('两次新密码不一致'); return; }
  cpBusy.value = true;
  try {
    await api.post('/api/v1/auth/password', { old_password: cpOld.value, new_password: cpNew.value });
    showChangePw.value = false;
    ElMessage.success('密码已修改，请重新登录');
    // 改密后旧 token 失效，主动登出回到登录页
    logout();
  } catch (e: any) {
    // 后端 400 时 detail 已被拦截器提到 message，这里直接展示
    ElMessage.error(e?.response?.data?.message || '修改失败');
  } finally {
    cpBusy.value = false;
  }
}
</script>

<style scoped>
.crumb {
  color: #9aa0b5;
  font-size: 13px;
  margin-left: 4px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.nav-menu :deep(.el-menu-item.is-active) {
  position: relative;
}

.nav-menu :deep(.el-menu-item.is-active)::before {
  content: '';
  position: absolute;
  left: 0;
  top: 6px;
  bottom: 6px;
  width: 3px;
  border-radius: 0 2px 2px 0;
  background: #4f8cff;
}

.app {
  min-height: 100vh;
}

.topbar {
  display: flex;
  align-items: center;
  gap: 12px;
  height: 56px;
  padding: 0 18px;
  background: #1a1a2e;
  color: #fff;
  position: sticky;
  top: 0;
  z-index: 20;
}

.brand {
  font-size: 17px;
  font-weight: 700;
  letter-spacing: 0.4px;
  white-space: nowrap;
  flex: 0 0 auto;
  margin-right: 8px;
}

.icon-btn {
  background: transparent;
  border: 1px solid rgba(255, 255, 255, 0.22);
  color: #d8d8e8;
  border-radius: 6px;
  cursor: pointer;
  font-size: 14px;
  line-height: 1;
  min-width: 34px;
  padding: 8px 12px;
  transition: background 0.15s, color 0.15s, border-color 0.15s;
}

.icon-btn:hover {
  background: rgba(255, 255, 255, 0.12);
  color: #fff;
  border-color: rgba(255, 255, 255, 0.4);
}

.spacer {
  flex: 1 1 auto;
}

.user {
  color: #b8b8cc;
  font-size: 13px;
  white-space: nowrap;
}

.body {
  align-items: stretch;
  height: calc(100vh - 56px);
}

.sidebar {
  background: #1a1a2e;
  overflow-x: hidden;
  overflow-y: auto;
  transition: width 0.2s ease;
  border-right: 1px solid #26263f;
}

/* 顶栏与侧栏固定，只有内容区滚动——否则长菜单会把整页顶下去，
   顶栏滚出视口后连退出按钮都找不到 */

.nav-menu {
  background: #1a1a2e;
  border-right: none;
  --el-menu-bg-color: #1a1a2e;
  --el-menu-text-color: #c8c8dc;
  --el-menu-hover-bg-color: #24243c;
  --el-menu-active-color: #ffffff;
}

.nav-menu :deep(.el-sub-menu__title) {
  display: flex;
  align-items: center;
  height: 40px;
  line-height: 40px;
  font-size: 13px;
  font-weight: 600;
  letter-spacing: 0.3px;
  color: #9d9dc0;
}

.nav-menu :deep(.el-sub-menu__title:hover) {
  background: #202036;
  color: #e8e8f5;
}

/* 子项处于激活态时，父分组标题也点亮，否则左侧只剩一条竖线看不出归属 */
.nav-menu :deep(.el-sub-menu.is-active > .el-sub-menu__title) {
  color: #ffffff;
}

.group-title {
  flex: 1;
}

.group-count {
  font-size: 11px;
  color: #6a6a8c;
  margin-right: 14px;
  min-width: 18px;
  text-align: right;
  font-weight: 400;
}

/* 子菜单左侧引导线：让子项与所属分组有视觉从属关系，而不是像孤立浮块 */
.nav-menu :deep(.el-menu--inline) {
  border-left: 1px solid rgba(255, 255, 255, 0.08);
  margin-left: 18px;
}

.nav-menu :deep(.el-menu-item) {
  height: 36px;
  line-height: 36px;
  font-size: 13px;
  padding-left: 26px !important;
}

.nav-menu :deep(.el-menu-item.is-active) {
  background: #2d2d4d;
  color: #fff;
  border-left: 3px solid #4a7dff;
  padding-left: 23px !important;
}

/* 侧栏滚动条收细，避免 47 项展开后出现粗灰条破坏深色面板 */
.sidebar::-webkit-scrollbar {
  width: 6px;
}

.sidebar::-webkit-scrollbar-thumb {
  background: rgba(255, 255, 255, 0.28);
  border-radius: 3px;
}

.sidebar::-webkit-scrollbar-thumb:hover {
  background: rgba(255, 255, 255, 0.45);
}

.sidebar::-webkit-scrollbar-track {
  background: rgba(255, 255, 255, 0.05);
}

.item-label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.main {
  padding: 0;
  background: #f5f7fa;
  height: 100%;
  overflow-x: hidden;
  overflow-y: auto;
}

/* 窄屏抽屉。原来这里直接 display:none，而顶栏的 ☰ 按钮点的是 collapsed，
   只改 el-aside 的 width —— 被 display:none 压住，按钮等于摆设。 */
.sidebar-mask {
  display: none;
  position: fixed;
  left: 0; right: 0; top: 64px; bottom: 0;
  z-index: 1400;
  background: rgba(0, 0, 0, .34);
}
@media (max-width: 820px) {
  .sidebar-mask { display: block; }
  .sidebar {
    display: block;
    position: fixed;
    left: 0;
    top: 64px;
    bottom: 0;
    width: 232px !important;
    z-index: 1500;
    transform: translateX(-100%);
    transition: transform .18s ease;
    box-shadow: 4px 0 20px rgba(0, 0, 0, .16);
  }
  .sidebar.open { transform: translateX(0); }
}
</style>
