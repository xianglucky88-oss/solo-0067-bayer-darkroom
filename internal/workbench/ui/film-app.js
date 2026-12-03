import { get, run } from './http.js';
import { status } from './status.js';
import { download } from './download.js';
import { presentFilm } from './film.js';

const byId = id => document.getElementById(id);
const textarea = byId('film-request');
const target = byId('film-result');
const save = byId('film-save');
const message = status(byId('film-status'));
let output;
let revision = 0;

async function process(input) {
  const id = ++revision;
  save.disabled = true;
  message('处理中…');
  try {
    const data = await runFilm(input);
    if (id !== revision) return;
    presentFilm(target, data);
    output = data;
    save.disabled = false;
    message('处理完成');
  } catch (error) {
    if (id === revision) message(error.message, true);
  }
}

function runFilm(input) {
  return get('/api/film', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input)
  });
}

byId('film-run').addEventListener('click', () => {
  try {
    process(JSON.parse(textarea.value));
  } catch (error) {
    message(error.message, true);
  }
});

byId('film-demo').addEventListener('click', async () => {
  const id = ++revision;
  try {
    const input = await get('/api/film-demo');
    if (id !== revision) return;
    textarea.value = JSON.stringify(input, null, 2);
    await process(input);
  } catch (error) {
    if (id === revision) message(error.message, true);
  }
});

byId('film-json').addEventListener('change', async event => {
  const file = event.target.files[0];
  if (!file) return;
  try {
    if (file.size > 16 * 1024 * 1024) throw new Error('请求文件超过 16 MiB');
    textarea.value = await file.text();
    await process(JSON.parse(textarea.value));
  } catch (error) {
    message(error.message, true);
  } finally {
    event.target.value = '';
  }
});

save.addEventListener('click', () => download('film-darkroom-result.json', JSON.stringify(output, null, 2)));
