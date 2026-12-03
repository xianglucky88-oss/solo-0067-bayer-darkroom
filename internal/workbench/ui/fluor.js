import { get, post } from './http.js';
import { editor } from './request.js';
import { status } from './status.js';
import { download, fileLink } from './download.js';
import { element } from './dom.js';
import { gallery } from './images.js';
import { table } from './table.js';
const byId = id => document.getElementById(id);
const message = status(byId('status'));
const report = error => message(error.message, true);
const edit = editor(byId('request'), byId('json-file'), summarize, report);
let output = null,
  revision = 0;
function summarize(value) {
  const sessions = value.sessions || [];
  byId('summary').textContent = sessions.length
    ? sessions.map((s, i) => `第 ${i + 1} 组 ${(s.frames || []).length} 张`).join('，')
    : '输入中没有照片组';
}
async function process(value) {
  const id = ++revision;
  byId('save').disabled = true;
  message('处理中…');
  try {
    const data = await post('/api/fluor/run', value);
    if (id !== revision) return;
    output = data;
    present(data, value);
    byId('save').disabled = false;
    message('处理完成');
  } catch (error) {
    if (id === revision) report(error);
  }
}
async function reset() {
  const id = ++revision;
  try {
    const value = await get('/api/fluor/demo');
    if (id !== revision) return;
    edit.write(value);
    summarize(value);
    await process(value);
  } catch (error) {
    if (id === revision) report(error);
  }
}
const fixed = (value, digits = 4) => Number(value).toFixed(digits);
function lightsTable(data, req) {
  const rows = [];
  data.lights.forEach((frames, s) => {
    frames.forEach((light, k) => {
      const nominal = req.sessions?.[s]?.frames?.[k] || {};
      rows.push([`第 ${s + 1} 组`, `第 ${k + 1} 张`, fixed(nominal.visible ?? 0, 2), fixed(nominal.uv ?? 0, 2), fixed(nominal.exposure ?? 1, 2), fixed(light.visible), fixed(light.uv)]);
    });
  });
  return table(['照片组', '照片', '标称可见', '标称紫外', '曝光', '实际可见光量（含漏光）', '实际荧光激发量'], rows);
}
function statsTable(data) {
  const s = data.stats;
  const percent = `${(100 * s.valid / s.total).toFixed(1)}%`;
  return table(['项目', '数值'], [
    ['可比较差值的像素', `${s.valid} / ${s.total}（${percent}）'],
    ['第一组成功分离荧光的像素', data.separated[0]],
    ['第二组成功分离荧光的像素', data.separated[1]],
    ['平均 |ΔF|（每通道）', fixed(s.meanAbs)],
    ['均方根 ΔF（每通道）', fixed(s.rms)],
    ['最大 |ΔF|（三通道合计）', fixed(s.maxAbs)]
  ]);
}
function homographyTable(h) {
  return table(['处理前 → 处理后', '', ''], [
    [fixed(h[0], 5), fixed(h[1], 5), fixed(h[2], 3)],
    [fixed(h[3], 5), fixed(h[4], 5), fixed(h[5], 3)],
    [fixed(h[6], 7), fixed(h[7], 7), fixed(h[8], 5)]
  ]);
}
function present(data, req) {
  const target = byId('result');
  const views = gallery([{
    data: data.overlay,
    label: '下载叠加图',
    name: 'overlay.png'
  }, {
    data: data.before,
    label: '下载处理前可见反射',
    name: 'before.png'
  }, {
    data: data.after,
    label: '下载处理后可见反射（已对准）',
    name: 'after-aligned.png'
  }, {
    data: data.differenceView,
    label: '下载差值伪彩图',
    name: 'difference-view.png'
  }, {
    data: data.mask,
    label: '下载有效范围',
    name: 'mask.png'
  }]);
  target.replaceChildren(
    element('h2', `荧光差值 · ${data.width} × ${data.height}`),
    element('p', '叠加图以处理前画面为底：红橙表示荧光增强，蓝表示荧光减弱；暗色为缺测或只有一组拍到的位置。'),
    views,
    fileLink('difference-signed-16bit.png', data.difference, 'image/png', '下载带符号线性差值（16 位 PNG，每通道 (ΔF+1)/2，0 对应 32768，无效位置以有效范围为准）'),
    element('h3', '灯光校准（两组同一量尺）'),
    lightsTable(data, req),
    element('h3', '差值统计'),
    statsTable(data),
    element('h3', '对准单应（像素坐标）'),
    homographyTable(data.homography)
  );
}
byId('demo').addEventListener('click', reset);
byId('run').addEventListener('click', () => {
  try {
    const value = edit.read();
    summarize(value);
    process(value);
  } catch (error) {
    report(error);
  }
});
byId('save').addEventListener('click', () => download('fluorescence-result.json', JSON.stringify(output, null, 2)));
reset();
