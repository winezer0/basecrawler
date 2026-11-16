import {h, onMounted} from 'vue';
export default {setup() {
  onMounted(() => fetch('/api/vue/child?mode=lazy', {headers: {'X-Framework-Proof': window.__frameworkProof || '', 'X-View-Route': window.location.pathname}}));
  return () => h('section', 'Vue lazy child');
}};
