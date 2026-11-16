import {h, onMounted} from 'vue';
export default {setup() {
  onMounted(() => fetch('/api/vue/child?mode=lazy'));
  return () => h('section', 'Vue lazy child');
}};
