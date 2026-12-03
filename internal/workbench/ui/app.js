import { get, run, runFlat } from './http.js';
import { mount } from './form.js';
import { editor } from './request.js';
import { status } from './status.js';
import { download } from './download.js';
import { present } from './result.js';
import { presentFlat } from './flat.js';
import { bindAsset } from './asset.js';
const byId = id => document.getElementById(id);
const form = byId('controls');
const save = byId('save');
const target = byId('result');
const message = status(byId('status'));
const report = error => message(error.message, true);
const flatMode = () => byId('mode')?.value === 'flat';
const setFields = mount(form, (key, value) => {
  try {
    edit.write({
      ...edit.read(),
      [key]: value
    });
  } catch (error) {
    report(error);
  }
});
const edit = editor(byId('request'), byId('json-file'), setFields, report);
const set = value => {
  edit.write(value);
  setFields(value);
};
let output,
  revision = 0;
const reportFor = (error, id) => {
  if (id === revision) report(error);
};
async function process(input) {
  const id = ++revision;
  save.disabled = true;
  message('处理中…');
  try {
    const flat = flatMode();
    const data = await (flat ? runFlat(input) : run(input));
    if (id !== revision) return;
    if (flat) {
      presentFlat(target, data);
    } else {
      present(target, data, input, replacement => {
        set(replacement);
        return process(replacement);
      });
    }
    output = data;
    save.disabled = false;
    message('处理完成');
  } catch (error) {
    reportFor(error, id);
  }
}
async function reset() {
  const id = ++revision;
  try {
    const path = flatMode() ? '/api/flat-demo' : '/api/demo';
    const input = await get(path);
    if (id === revision) {
      set(input);
      await process(input);
    }
  } catch (error) {
    reportFor(error, id);
  }
}
form.addEventListener('submit', event => {
  event.preventDefault();
  try {
    process(edit.read());
  } catch (error) {
    report(error);
  }
});
byId('demo').addEventListener('click', reset);
byId('mode')?.addEventListener('change', reset);
save.addEventListener('click', () => download('bayer-darkroom-result.json', JSON.stringify(output, null, 2)));
bindAsset(byId('asset'), edit.read, set, process, report);
reset();
