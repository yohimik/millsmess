import { createHash } from 'node:crypto';
import { copyFile, mkdir, readFile, writeFile } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const path = 'public/vision';
await mkdir(path, { recursive: true });
const model = path + '/face.task';
const digest = '64184e229b263107bc2b804c6625db1341ff2bb731874b0bcc2fe6544e0bc9ff';
const valid = (data: Uint8Array) => createHash('sha256').update(data).digest('hex') === digest;
if (!valid(await readFile(model).catch(() => Buffer.alloc(0)))) {
  const response = await fetch(
    'https://storage.googleapis.com/mediapipe-models/face_landmarker/face_landmarker/float16/1/face_landmarker.task',
  );
  const data = new Uint8Array(await response.arrayBuffer());
  if (!response.ok || !valid(data)) throw Error('Invalid Face Landmarker model');
  await writeFile(model, data);
}
const font = dirname(fileURLToPath(import.meta.resolve('@fontsource/anton/latin-400.css')));
await copyFile(join(font, 'LICENSE'), join(path, 'Anton-LICENSE.txt'));
const root = dirname(fileURLToPath(import.meta.resolve('@mediapipe/tasks-vision')));
for (const file of ['vision_wasm_internal', 'vision_wasm_module_internal']) {
  for (const ext of ['.js', '.wasm']) await copyFile(join(root, 'wasm', file + ext), join(path, file + ext));
}
for (const file of ['LICENSE', 'NOTICE']) await copyFile(join(root, file), join(path, file + '.txt'));
