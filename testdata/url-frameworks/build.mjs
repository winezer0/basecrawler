import {build} from 'esbuild';
import {writeFile} from 'node:fs/promises';

const result = await build({
  entryPoints: {vue: 'vue.js', react: 'react.jsx'},
  bundle: true, splitting: true, format: 'esm', outdir: 'dist',
  chunkNames: 'chunks/[name]-[hash]', metafile: true,
  define: {'process.env.NODE_ENV': '"production"', '__VUE_OPTIONS_API__': 'true',
    '__VUE_PROD_DEVTOOLS__': 'false', '__VUE_PROD_HYDRATION_MISMATCH_DETAILS__': 'false'},
});
await writeFile('dist/metafile.json', JSON.stringify(result.metafile, null, 2));
