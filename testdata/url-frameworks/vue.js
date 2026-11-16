import {createApp, h} from 'vue';
import {createRouter, createWebHistory, RouterLink, RouterView} from 'vue-router';

const router = createRouter({history: createWebHistory(), routes: [{
  path: '/vue', component: {render: () => h('main', [
    h(RouterLink, {to: '/vue/child'}, () => 'Lazy child'), h(RouterView)
  ])}, children: [{path: 'child', component: () => import('./vue-child.js')}]
}]});
createApp({render: () => h(RouterView)}).use(router).mount('#app');
