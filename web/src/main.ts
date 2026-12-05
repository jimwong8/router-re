import { createApp } from 'vue';
import App from './App.vue';
import router from './router';
import ElementPlus from 'element-plus';
import zhCn from 'element-plus/es/locale/lang/zh-cn';
import 'element-plus/dist/index.css';

const app = createApp(App);
app.use(router);
// 不传 locale 时 Element Plus 用英文内置文案：空表格显示 "No Data"，
// 分页显示 "Go to"，日期面板全英文——整站看着像半成品。
app.use(ElementPlus, { locale: zhCn });
app.mount('#app');
