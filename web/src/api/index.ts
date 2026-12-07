import axios from 'axios';

const api = axios.create({ baseURL: '' });

// 关键：token 必须在每次请求时读取，不能在模块加载时算一次。
// 登录页写 localStorage 后是 SP-alternative 路由跳转（不重新加载页面），
// 如果 Authorization 用模块级静态头，登录后所有请求带的仍是登录前的空 token
// → 全部 401 → 拦截器清 token 跳回登录页，表现为"登录成功立刻被踢回登录界面"。
api.interceptors.request.use((cfg) => {
  const token = localStorage.getItem('router_token') || '';
  if (token) cfg.headers.Authorization = `Bearer ${token}`;
  else delete cfg.headers.Authorization;
  return cfg;
});

// 后端错误体是 {code, message, detail}：message 是英文类别（forbidden /
// unauthorized / invalid JSON body），detail 才是给人看的中文说明
// （"当前角色无权执行该操作"）。而页面里 153 处调用点统一是
//     ElMessage.error(e?.response?.data?.message || e.message)
// 于是用户看到的是 "forbidden"——既看不懂发生了什么，也不知道该怎么办。
//
// 在这里把 detail 提到 message 位置上，一次覆盖所有调用点。不写 err.message
// 是因为那些调用点优先读 data.message，改了 err.message 不生效。
// 已确认没有代码依赖 message 的文本做分支判断。
//
// 401 仍然清 token 跳登录。
api.interceptors.response.use(
  (res) => res,
  (err) => {
    const body = err?.response?.data;
    if (body && typeof body === 'object') {
      const detail = typeof body.detail === 'string' ? body.detail.trim() : '';
      const msg = typeof body.message === 'string' ? body.message.trim() : '';
      if (detail && detail !== msg) {
        // 历史约定：页面统一显示 message；detail 里留英文类别便于排查。
        // 但页面里读 detail 优先的写法也很常见（同一个中文说明换个字段名而已），
        // 让两种写法都拿到中文可读文案，英文类别另存 category，避免出现
        // "list files failed" / "read failed" 这种无信息量的英文提示。
        body.category = msg;
        body.detail = detail; // 中文（后端 detail 本来就是中文）
        body.message = detail;
      }
    }
    if (err?.response?.status === 401) {
      // 托管模式下 401 不是"登录过期"，而是设备侧拒了 agent 的凭据
      //（比如有人在本机改了 admin 密码）。此时清 token / 跳登录毫无帮助：
      // 登录页在托管模式下会被守卫弹回首页，形成死循环。
      // 报错让人去看 agent 日志，才是可行动的信息。
      if ((window as any).__CLOUD_MANAGED__ === true) {
        return Promise.reject(err);
      }
      localStorage.removeItem('router_token');
      if (window.location.pathname !== '/login') {
        // 静默跳转会让人以为是页面出问题；明确提示是登录态过期
        const reason = /expire/i.test(String(body?.category || body?.detail || '')) ? '登录已过期，请重新登录' : '登录已失效，请重新登录';
        window.alert(reason);
        window.location.href = '/login';
      }
    }
    return Promise.reject(err);
  },
);

export default api;
