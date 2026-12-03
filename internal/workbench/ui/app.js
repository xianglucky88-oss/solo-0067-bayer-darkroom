import { get, run } from './http.js';
import { mount } from './form.js';
import { editor } from './request.js';
import { status } from './status.js';
import { download } from './download.js';
import { present } from './result.js';
import { bindAsset } from './asset.js';
import { createCardEditor } from './cards.js';
const byId = id => document.getElementById(id);
const form = byId('controls');
const save = byId('save');
const target = byId('result');
const mode = byId('mode');
const cardPanel = byId('card-panel');
const message = status(byId('status'));
const report = error => message(error.message, true);
const setFields = mount(form, (key, value) => {
  try {
    edit.write({
      ...edit.read(),
      [key]: value
    });
    if (mode.value === 'cards') scheduleCardRun();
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

// 卡面圈选编辑器：改动写回请求并防抖重算；报告返回后刷新证据着色。
const cardEditor = createCardEditor(cardPanel, cards => {
  try {
    edit.write({ ...edit.read(), cards });
    scheduleCardRun();
  } catch (error) {
    report(error);
  }
});
let cardTimer = 0;
function scheduleCardRun() {
  clearTimeout(cardTimer);
  cardTimer = setTimeout(() => {
    try {
      process(edit.read());
    } catch (error) {
      report(error);
    }
  }, 350);
}

async function process(input) {
  const id = ++revision;
  save.disabled = true;
  message('处理中…');
  try {
    const data = await run(input);
    if (id !== revision) return;
    present(target, data, input, replacement => {
      set(replacement);
      return process(replacement);
    });
    if (mode.value === 'cards' && data.calibration) {
      cardEditor.sync(data, input);
    }
    output = data;
    save.disabled = false;
    message(data.calibration
      ? (data.calibration.accepted ? '卡面校准完成，缺证位置已标注' : '卡面校正被拒绝，已回退手工白平衡')
      : '处理完成');
  } catch (error) {
    reportFor(error, id);
  }
}
async function reset() {
  const id = ++revision;
  try {
    const input = await get('/api/demo');
    if (id === revision) {
      set(input);
      await process(input);
    }
  } catch (error) {
    reportFor(error, id);
  }
}
async function loadCardDemo() {
  try {
    message('载入卡面校色示例…');
    const input = await get('/api/demo?scene=cards');
    set(input);
    await process(input);
  } catch (error) {
    report(error);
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
byId('demo').addEventListener('click', () => {
  if (mode.value === 'cards') loadCardDemo();
  else reset();
});
mode.addEventListener('change', () => {
  const cardsMode = mode.value === 'cards';
  cardPanel.hidden = !cardsMode;
  if (cardsMode) loadCardDemo();
});
save.addEventListener('click', () => download('bayer-darkroom-result.json', JSON.stringify(output, null, 2)));
bindAsset(byId('asset'), edit.read, set, process, report);
reset();
