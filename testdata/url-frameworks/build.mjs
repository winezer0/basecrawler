import {build} from 'esbuild';
import {writeFile, readFile, rm, readdir} from 'node:fs/promises';
import {createHash} from 'node:crypto';
import {resolve, dirname, relative} from 'node:path';
import {fileURLToPath} from 'node:url';

const root = dirname(fileURLToPath(import.meta.url));
const output = resolve(root, 'dist');
if (dirname(output) !== root || relative(root, output) !== 'dist') throw new Error('invalid output directory');
await rm(output, {recursive: true, force: true});
const hash = async path => createHash('sha256').update(await readFile(path)).digest('hex');
const sources = {};
for (const name of ['package.json', 'package-lock.json', 'build.mjs', 'vue.js', 'vue-child.js', 'react.jsx', 'react-child.jsx']) {
  sources[name] = await hash(resolve(root, name));
}

const result = await build({
  entryPoints: {vue: 'vue.js', react: 'react.jsx'},
  bundle: true, splitting: true, format: 'esm', outdir: 'dist',
  chunkNames: 'chunks/[name]-[hash]', metafile: true,
  define: {'process.env.NODE_ENV': '"production"', '__VUE_OPTIONS_API__': 'true',
    '__VUE_PROD_DEVTOOLS__': 'false', '__VUE_PROD_HYDRATION_MISMATCH_DETAILS__': 'false'},
});
await writeFile('dist/metafile.json', JSON.stringify(result.metafile, null, 2));
const assets = {};
async function collect(directory) {
  for (const entry of await readdir(directory, {withFileTypes: true})) {
    const path = resolve(directory, entry.name);
    if (entry.isDirectory()) await collect(path);
    else if (entry.name.endsWith('.js')) assets[relative(output, path).replaceAll('\\', '/')] = await hash(path);
  }
}
await collect(output);
await writeFile(resolve(output, 'build-contract.json'), JSON.stringify({sources, assets}, null, 2));
