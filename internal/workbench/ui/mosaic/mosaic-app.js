import { element } from '../dom.js';
import { histogram } from '../histogram.js';
import { clipping } from '../clipping.js';
import { getJSON, jsonPost, jsonPut, formPost, formPut, request } from './mosaic-api.js';
import { probePGM } from './pgm.js';

const byId = id => document.getElementById(id);

const tabs = {
  single: byId('tab-single'),
  mosaic: byId('tab-mosaic'),
};
const modes = {
  single: byId('mode-single'),
  mosaic: byId('mode-mosaic'),
};
const statusLine = byId('m-status');
const output = byId('m-output');

let session = null;
let sessionId = null;
let pollTimer = null;

function setStatus(text, error = false) {
  statusLine.textContent = text || '';
  statusLine.classList.toggle('error', !!error);
}

function el(tag, text, cls) {
  const node = element(tag, text);
  if (cls) node.className = cls;
  return node;
}

function fmtTime(iso) {
  if (!iso) return '—';
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString('zh-CN', { hour12: false });
}

function esc(s) {
  return String(s ?? '');
}

// ---------- tab switching ----------
function showMode(name) {
  for (const [key, btn] of Object.entries(tabs)) {
    const active = key === name;
    btn.classList.toggle('active', active);
    btn.setAttribute('aria-selected', active ? 'true' : 'false');
  }
  modes.single.hidden = name !== 'single';
  modes.mosaic.hidden = name !== 'mosaic';
  if (name === 'mosaic' && !sessionId) {
    createSession().catch(err => setStatus(err.message, true));
  }
}
tabs.single.addEventListener('click', () => showMode('single'));
tabs.mosaic.addEventListener('click', () => showMode('mosaic'));

// ---------- session lifecycle ----------
async function createSession() {
  const settings = readSettingsForm();
  const data = await jsonPost('/api/mosaic/sessions', {
    width: numOrNull(byId('m-width').value),
    height: numOrNull(byId('m-height').value),
    settings,
  });
  session = data;
  sessionId = data.id;
  render();
  setStatus(`已创建拼片会话 ${sessionId}，请先上传完整标尺参考并逐条登记条带`);
  return data;
}

async function reload() {
  if (!sessionId) return;
  session = await getJSON(`/api/mosaic/sessions/${encodeURIComponent(sessionId)}`);
  render();
}

function numOrNull(v) {
  if (v === '' || v === null || v === undefined) return null;
  const n = Number(v);
  return Number.isFinite(n) ? n : null;
}

function readSettingsForm() {
  return {
    pattern: byId('m-pattern').value,
    method: byId('m-method').value,
    black: Number(byId('m-black').value),
    white: Number(byId('m-white').value),
    red: Number(byId('m-red').value),
    blue: Number(byId('m-blue').value),
    ev: Number(byId('m-ev').value),
  };
}

function settingsPayload() {
  return {
    ...readSettingsForm(),
    width: numOrNull(byId('m-width').value),
    height: numOrNull(byId('m-height').value),
  };
}

function syncSettingsForm() {
  if (!session) return;
  const s = session.settings || {};
  byId('m-pattern').value = s.pattern || 'RGGB';
  byId('m-method').value = s.method || 'bilinear';
  byId('m-black').value = s.black ?? 0;
  byId('m-white').value = s.white ?? 1;
  byId('m-red').value = s.red ?? 1;
  byId('m-blue').value = s.blue ?? 1;
  byId('m-ev').value = s.ev ?? 0;
  byId('m-width').value = session.width || '';
  byId('m-height').value = session.height || '';
  const ruler = byId('m-ruler-info');
  if (session.rulerRef) {
    ruler.textContent = `已登记标尺参考：${session.rulerRef.name}（${session.rulerRef.width}×${session.rulerRef.height}，等级 ${session.rulerRef.max}）`;
  } else {
    ruler.textContent = '尚未上传标尺参考。';
  }
  byId('m-demo2').disabled = !session.demo;
}

// ---------- rendering ----------
function render() {
  syncSettingsForm();
  renderStripTable();
  renderOutput();
  renderEvents();
  byId('m-strip-count').textContent = session?.strips?.length ?? 0;
}

const STATE_LABEL = {
  ready: ['验收通过 · 可交付', 'ready'],
  unique: ['落位唯一', 'unique'],
  pinned: ['人工确认', 'pinned'],
  ambiguous: ['多种落位', 'ambiguous'],
  conflict: ['码值冲突', 'blocked'],
  missing: ['存在空缺', 'blocked'],
  idle: ['待分析', 'idle'],
};

function badge(text, cls) {
  return el('span', text, `badge ${cls}`);
}

function renderStripTable() {
  const wrap = byId('m-strip-table');
  wrap.replaceChildren();
  const strips = session?.strips || [];
  if (!strips.length) {
    wrap.append(el('p', '暂无条带。请在上方表单登记第一条 PGM 条带。', 'hint'));
    return;
  }
  const table = el('table');
  const thead = table.createTHead().insertRow();
  for (const h of ['条带', 'PGM / 横向范围', '起始行记录 → 找回落位', '标尺', '状态 / 候选', '操作']) {
    const th = el('th', h);
    th.scope = 'col';
    thead.append(th);
  }
  const body = table.createTBody();
  for (const st of strips) {
    const tr = body.insertRow();
    const idCell = tr.insertCell();
    idCell.append(el('strong', st.id));
    idCell.append(el('br'));
    idCell.append(el('span', st.label || '—', 'muted'));

    const matCell = tr.insertCell();
    matCell.textContent = `${st.fileName || '—'}；${st.width}×${st.height}；x [${st.x0}, ${st.x1})`;

    const yCell = tr.insertCell();
    yCell.textContent = `记录 yHint=${st.yHint} ±${st.ytol}（候选 [${st.yLo}, ${st.yHi}]）`;
    const pv = st.placement;
    if (pv) {
      yCell.append(el('br'));
      yCell.append(el('span', `找回起始行 y=${pv.y0}`, 'muted'));
      if (pv.rulerOffset) yCell.append(el('span', `（标尺对齐 ${pv.rulerOffset}）`, 'muted'));
    }

    const rulerCell = tr.insertCell();
    rulerCell.textContent = st.hasRuler ? `标尺段 ${st.rulerWidth}×${st.rulerHeight}` : '无';

    const stateCell = tr.insertCell();
    if (pv) {
      const [label, cls] = STATE_LABEL[pv.state] || [pv.state, 'idle'];
      stateCell.append(badge(label, cls));
      if (pv.state === 'ambiguous') {
        stateCell.append(el('div', `候选：${pv.candidates.filter(c => c.plausible).map(c => c.y0).join(' / ')}`, 'hint'));
        const select = el('select');
        select.setAttribute('aria-label', `${st.id} 候选落位`);
        for (const c of pv.candidates) {
          const opt = el('option', `y=${c.y0}（代价 ${c.cost.toFixed(4)}${c.plausible ? '，接近' : ''}）`);
          opt.value = String(c.y0);
          if (c.y0 === pv.y0) opt.selected = true;
          select.append(opt);
        }
        const pinBtn = el('button', '采用该落位');
        pinBtn.type = 'button';
        pinBtn.addEventListener('click', () => pinPlacement(st.id, Number(select.value)));
        const line = el('div', '', 'cand-line');
        line.append(select, pinBtn);
        stateCell.append(line);
        if (st.pinY != null) {
          const clear = el('button', '取消人工确认');
          clear.type = 'button';
          clear.addEventListener('click', () => pinPlacement(st.id, null, true));
          stateCell.append(clear);
        }
      }
    } else {
      stateCell.append(badge('未分析', 'idle'));
    }

    const actionCell = tr.insertCell();
    const actions = el('div', '', 'row-actions');
    const replace = el('button', '替换');
    replace.type = 'button';
    replace.addEventListener('click', () => beginReplace(st));
    const remove = el('button', '删除');
    remove.type = 'button';
    remove.addEventListener('click', () => removeStrip(st.id));
    actions.append(replace, remove);
    actionCell.append(actions);
  }
  wrap.append(table);
}

function issueCard(issue) {
  const card = el('div', '', `issue-card ${issue.severity === 'warning' ? 'warning' : 'block'}`);
  const head = el('h4');
  head.append(el('span', issue.code, 'issue-code'));
  head.append(document.createTextNode(issue.message));
  card.append(head);
  if (issue.strips?.length) {
    const row = el('div');
    for (const sid of issue.strips) row.append(el('span', sid, 'chip'));
    card.append(row);
  }
  if (issue.regions?.length) {
    card.append(regionTable(issue.regions));
  }
  if (issue.points?.length) {
    const table = el('table');
    const hr = table.createTHead().insertRow();
    for (const h of ['全局 x', '全局 y', '条带 A 码值', '条带 B 码值', '差']) {
      const th = el('th', h);
      hr.append(th);
    }
    const tb = table.createTBody();
    for (const p of issue.points) {
      const r = tb.insertRow();
      r.insertCell().textContent = p.x;
      r.insertCell().textContent = p.y;
      r.insertCell().textContent = `${p.a.strip}：${p.a.value}`;
      r.insertCell().textContent = `${p.b.strip}：${p.b.value}`;
      r.insertCell().textContent = p.absDiff;
    }
    card.append(table);
  }
  if (issue.candidates?.length) {
    for (const c of issue.candidates) {
      const line = el('div', `候选起始行 y=${c.y0}：综合代价 ${c.cost.toFixed(5)}，标尺距离 ${c.rulerCost.toFixed(5)}，重叠失配 ${c.OverlapMismatch ?? c.overlapMismatch}/${c.overlapPixels}`, 'cand-line');
      card.append(line);
    }
    const first = issue.strips?.[0];
    if (first && issue.candidates.length === 2) {
      const btnRow = el('div', '', 'inline');
      for (const c of issue.candidates) {
        const b = el('button', `人工采用 y=${c.y0}（${first}）`);
        b.type = 'button';
        b.addEventListener('click', () => pinPlacement(first, c.y0));
        btnRow.append(b);
      }
      card.append(btnRow);
    }
  }
  return card;
}

function regionTable(regions) {
  const table = el('table');
  const hr = table.createTHead().insertRow();
  for (const h of ['x0', 'y0', 'x1', 'y1', '像素数']) {
    hr.append(el('th', h));
  }
  const tb = table.createTBody();
  for (const r of regions.slice(0, 50)) {
    const row = tb.insertRow();
    row.insertCell().textContent = r.x0;
    row.insertCell().textContent = r.y0;
    row.insertCell().textContent = r.x1;
    row.insertCell().textContent = r.y1;
    row.insertCell().textContent = r.pixels.toLocaleString('zh-CN');
  }
  if (regions.length > 50) {
    const row = tb.insertRow();
    row.insertCell().colSpan = 5;
    row.cells[0].textContent = `…另有 ${regions.length - 50} 处区域`;
  }
  return table;
}

function renderOutput() {
  output.replaceChildren();
  if (!session) {
    output.append(el('p', '尚未创建拼片会话。'));
    return;
  }
  const rep = session.report;
  const status = session.building ? 'building' : (rep?.status || 'idle');
  const bannerText = {
    building: '新一轮拼片正在显影与编码；上一份已交付版本仍可在下方下载，不受影响。',
    ready: `落位全部唯一、覆盖完整且重叠码值一致：第 ${session.currentRev || 0} 版可交付完整 16 位线性 PNG。`,
    ambiguous: '仍有多种落位且会得到不同底图：已暂缓交付整图，请补传覆盖更多有效纹理与刻度的条带，或在条带表中人工确认候选。',
    conflict: '重叠条带存在码值冲突：已暂缓交付整图，请核对并重传相关条带。',
    missing: '存在缺条或覆盖空缺（含替换造成的独有覆盖空缺）：已暂缓交付整图，请补齐材料。',
    idle: '材料登记后将自动分析落位；也可点击「分析落位」重新检查。',
  }[status] || '等待分析';
  output.append(el('div', bannerText, `banner ${status}`));

  if (session.job?.status === 'error' && !session.building) {
    output.append(el('div', `本轮显影未完成：${session.job.error || '未知错误'}`, 'banner missing'));
  }

  // Build controls.
  const buildBar = el('div', '', 'toolbar');
  const buildBtn = el('button', session.building ? '显影中…' : '分析并显影，生成完整交付', 'primary');
  buildBtn.id = 'm-build';
  buildBtn.disabled = session.building;
  buildBtn.type = 'button';
  buildBtn.addEventListener('click', buildDelivery);
  buildBar.append(buildBtn);
  const analyzeBtn = el('button', '重新分析落位');
  analyzeBtn.type = 'button';
  analyzeBtn.addEventListener('click', async () => {
    try {
      setStatus('正在分析…');
      session = await jsonPost(`/api/mosaic/sessions/${sessionId}/analyze`, {});
      // analyze endpoint returns the report, not the session; refetch view.
      await reload();
      setStatus(`分析完成：${session.report?.status || '未知状态'}`);
    } catch (err) {
      setStatus(err.message, true);
    }
  });
  buildBar.append(analyzeBtn);
  output.append(buildBar);
  output.append(el('p', '显影沿用当前黑白点、白平衡、曝光与两种重建方式；调整设置或替换条带后无需重传其余材料。大幅模式按 ≤40 万样点/像素分带流式重建。', 'hint'));

  // Issues.
  if (rep?.issues?.length) {
    output.append(el('h3', `检查报告（${rep.issues.length} 项）`));
    const list = el('div');
    for (const issue of rep.issues) list.append(issueCard(issue));
    output.append(list);
  } else if (rep) {
    output.append(el('h3', '检查报告'));
    output.append(el('p', '未发现缺条、码值冲突或多落位问题。', 'hint'));
  }

  // Deliveries (immutable revisions; old ones stay downloadable).
  output.append(el('h3', `交付版本（${session.deliveries.length}）`));
  if (!session.deliveries.length) {
    output.append(el('p', '尚无成功交付。检查报告通过后点击「分析并显影」生成第一版；之后每轮新拼片都会保留历史版本下载。', 'hint'));
  }
  const deliveryList = el('div');
  for (const d of [...session.deliveries].reverse()) {
    deliveryList.append(deliveryCard(d, d.rev === session.currentRev));
  }
  output.append(deliveryList);

  renderEventsInto(output);
}

function deliveryCard(d, isCurrent) {
  const card = el('div', '', `delivery-card${isCurrent ? ' current' : ''}`);
  const head = el('div', '', 'delivery-head');
  head.append(el('h3', `第 ${d.rev} 版交付`));
  if (isCurrent) head.append(badge('当前可下载', 'ready'));
  head.append(el('span', fmtTime(d.createdAt), 'muted'));
  head.append(el('span', `${d.width}×${d.height}`, 'muted'));
  card.append(head);
  const s = d.settings || {};
  card.append(el('p', `设置：${s.pattern} / ${s.method}；黑点 ${s.black}、白点 ${s.white}；R×${s.red} B×${s.blue}；EV ${s.ev}`, 'hint'));

  const buttons = el('div', '', 'download-buttons');
  const linear = el('a', '下载线性 16 位 PNG', 'primary');
  linear.href = d.urls.linear;
  linear.download = `bayer-mosaic-linear16-rev${d.rev}.png`;
  const preview = el('a', '下载 sRGB 预览 PNG');
  preview.href = d.urls.preview;
  preview.download = `bayer-mosaic-preview-rev${d.rev}.png`;
  const cfa = el('a', '下载 CFA 采样图');
  cfa.href = d.urls.cfa;
  cfa.download = `bayer-mosaic-cfa-rev${d.rev}.png`;
  buttons.append(linear, preview, cfa);
  card.append(buttons);

  if (isCurrent) {
    const fig = el('figure', '', 'delivery-preview');
    const img = el('img');
    img.src = d.urls.preview;
    img.alt = `第 ${d.rev} 版拼片显影预览`;
    fig.append(img);
    card.append(fig);
    if (d.clipped) card.append(clipping(d.clipped, d.width * d.height));
    if (d.histogram) {
      const h3 = el('h4', '8 位预览 RGB 直方图');
      card.append(h3);
      card.append(histogram(d.histogram));
    }
  }
  return card;
}

function renderEventsInto(container) {
  const events = session?.events || [];
  if (!events.length) return;
  const box = el('details');
  box.open = false;
  const summary = el('summary', `操作记录（${events.length}）`);
  box.append(summary);
  const log = el('div', '', 'event-log');
  for (const e of [...events].reverse().slice(0, 40)) {
    log.append(el('div', `${fmtTime(e.at)} [${e.kind}] ${e.message}`));
  }
  box.append(log);
  container.append(box);
}

function renderEvents() {
  // Events are rendered inside the output panel; nothing separate here.
}

// ---------- actions ----------
async function runAction(fn, okMessage) {
  setStatus('处理中…');
  try {
    await fn();
    if (okMessage) setStatus(okMessage);
  } catch (err) {
    setStatus(err.message || '操作失败', true);
    if (err.data?.report) {
      session = { ...(session || {}), report: err.data.report };
      renderOutput();
    }
    try { await reload(); } catch { /* keep current view */ }
  }
}

byId('m-new').addEventListener('click', () => runAction(createSession));

byId('m-demo1').addEventListener('click', () => runAction(async () => {
  const data = await jsonPost('/api/mosaic/demo/session', { round: 1 });
  session = data;
  sessionId = data.id;
  render();
  byId('m-demo2').disabled = false;
}, '已载入验收场景第一轮：A/B/C/D 已登记，条带 C 有两种落位，整图暂缓交付'));

byId('m-demo2').addEventListener('click', () => runAction(async () => {
  const data = await jsonPost(`/api/mosaic/sessions/${encodeURIComponent(sessionId)}/demo/supplement`, {});
  session = data;
  render();
  byId('m-demo2').disabled = true;
}, '第二轮补传条带 E 已登记：C 的落位已唯一，可显影交付'));

byId('m-refresh').addEventListener('click', () => runAction(reload, '状态已刷新'));

byId('m-save-settings').addEventListener('click', () => runAction(async () => {
  if (!sessionId) await createSession();
  await jsonPut(`/api/mosaic/sessions/${encodeURIComponent(sessionId)}/settings`, settingsPayload());
  await reload();
}, '显影设置已保存；下次显影生效，其余条带无需重传'));

byId('m-ruler-file').addEventListener('change', event => {
  const file = event.target.files[0];
  if (!file) return;
  runAction(async () => {
    if (!sessionId) await createSession();
    const fd = new FormData();
    fd.append('ruler', file);
    await formPost(`/api/mosaic/sessions/${encodeURIComponent(sessionId)}/ruler`, fd);
    await reload();
  }, `标尺参考已上传：${file.name}`).finally(() => { event.target.value = ''; });
});

// Auto-fill x1 from the PGM header when a strip file is chosen.
byId('m-strip-file').addEventListener('change', async event => {
  const file = event.target.files[0];
  if (!file) return;
  try {
    const info = await probePGM(file);
    const x0 = Number(byId('m-x0').value || 0);
    const x1Input = byId('m-x1');
    if (x1Input.value === '' || Number(x1Input.value) === x0 || Number(x1Input.value) === 0) {
      x1Input.value = String(x0 + info.w);
    }
    setStatus(`已读取 PGM：${info.w}×${info.h}，最大等级 ${info.max}；请核对横向范围与起始行提示`);
  } catch (err) {
    setStatus(err.message, true);
  }
});

function resetStripForm() {
  byId('m-strip-id').value = '';
  byId('m-strip-label').value = '';
  byId('m-strip-file').value = '';
  byId('m-strip-ruler').value = '';
  byId('m-x0').value = '0';
  byId('m-x1').value = '';
  byId('m-yhint').value = '';
  byId('m-ytol').value = '8';
  byId('m-strip-replacing').value = '';
  byId('m-strip-form-title').textContent = '逐条登记条带';
  byId('m-strip-submit').textContent = '登记条带';
  byId('m-strip-cancel-replace').hidden = true;
}

function beginReplace(st) {
  byId('m-strip-replacing').value = st.id;
  byId('m-strip-id').value = st.id;
  byId('m-strip-label').value = st.label || '';
  byId('m-x0').value = st.x0;
  byId('m-x1').value = st.x1;
  byId('m-yhint').value = st.yHint;
  byId('m-ytol').value = st.ytol;
  byId('m-strip-form-title').textContent = `替换条带 ${st.id}（重新选择 PGM 即更换材料；不选文件则只保存登记信息）`;
  byId('m-strip-submit').textContent = '保存替换 / 登记';
  byId('m-strip-cancel-replace').hidden = false;
  byId('m-strip-file').focus();
  byId('mode-mosaic').scrollIntoView({ behavior: 'smooth', block: 'start' });
}

byId('m-strip-cancel-replace').addEventListener('click', resetStripForm);

byId('m-strip-submit').addEventListener('click', () => runAction(async () => {
  if (!sessionId) await createSession();
  const replacing = byId('m-strip-replacing').value;
  const file = byId('m-strip-file').files[0];
  const base = `/api/mosaic/sessions/${encodeURIComponent(sessionId)}/strips`;
  if (replacing && !file) {
    // Metadata-only edit / manual range correction.
    const body = {
      label: byId('m-strip-label').value,
      x0: Number(byId('m-x0').value),
      x1: Number(byId('m-x1').value),
      yHint: Number(byId('m-yhint').value),
      yTol: Number(byId('m-ytol').value),
    };
    await jsonPut(`${base}/${encodeURIComponent(replacing)}`, body);
  } else {
    if (!file) throw new Error('请选择条带 PGM 文件');
    const fd = new FormData();
    fd.append('id', replacing || byId('m-strip-id').value || '');
    fd.append('label', byId('m-strip-label').value);
    fd.append('x0', byId('m-x0').value || '0');
    if (byId('m-x1').value !== '') fd.append('x1', byId('m-x1').value);
    fd.append('yHint', byId('m-yhint').value === '' ? '0' : byId('m-yhint').value);
    fd.append('yTol', byId('m-ytol').value || '0');
    fd.append('file', file);
    const ruler = byId('m-strip-ruler').files[0];
    if (ruler) fd.append('ruler', ruler);
    await formPost(base, fd);
  }
  resetStripForm();
  await reload();
  setStatus(replacing ? `条带 ${replacing} 已替换并重新分析` : '条带已登记并自动分析落位');
}));

async function removeStrip(sid) {
  if (!window.confirm(`确认删除条带 ${sid}？删除后将重新检查覆盖与落位。`)) return;
  await runAction(async () => {
    await request(`/api/mosaic/sessions/${encodeURIComponent(sessionId)}/strips/${encodeURIComponent(sid)}`, { method: 'DELETE' });
    if (byId('m-strip-replacing').value === sid) resetStripForm();
    await reload();
  }, `条带 ${sid} 已删除`);
}

async function pinPlacement(sid, y, clear = false) {
  await runAction(async () => {
    await jsonPut(`/api/mosaic/sessions/${encodeURIComponent(sessionId)}/strips/${encodeURIComponent(sid)}`,
      clear ? { clearPin: true } : { pinY: y });
    await reload();
  }, clear ? `已取消 ${sid} 的人工落位确认` : `已人工确认 ${sid} 起始行 y=${y}，重新分析`);
}

byId('m-point-query').addEventListener('click', async () => {
  const x = byId('m-point-x').value;
  const y = byId('m-point-y').value;
  const target = byId('m-point-result');
  if (x === '' || y === '') {
    target.replaceChildren(el('p', '请输入整数坐标 x 与 y。', 'hint'));
    return;
  }
  try {
    const data = await getJSON(`/api/mosaic/sessions/${encodeURIComponent(sessionId || '')}/point?x=${encodeURIComponent(x)}&y=${encodeURIComponent(y)}`);
    const box = el('div');
    box.append(el('p', `点位 (${data.x}, ${data.y}) 来自 ${data.stripCount} 条带；码值${data.agree ? '一致' : '不一致（冲突）'}`, data.agree ? 'hint' : 'error'));
    const table = el('table');
    const hr = table.createTHead().insertRow();
    for (const h of ['条带', '名称', '条带内坐标', '码值', '等级']) hr.append(el('th', h));
    const tb = table.createTBody();
    for (const s of data.sources) {
      const r = tb.insertRow();
      r.insertCell().textContent = s.stripId;
      r.insertCell().textContent = s.label || '';
      r.insertCell().textContent = `(${s.localX}, ${s.localY})`;
      r.insertCell().textContent = s.value;
      r.insertCell().textContent = s.max;
    }
    box.append(table);
    target.replaceChildren(box);
  } catch (err) {
    target.replaceChildren(el('p', err.message, 'error'));
  }
});

async function buildDelivery() {
  if (!sessionId) {
    setStatus('请先创建会话或载入验收场景', true);
    return;
  }
  const settings = settingsPayload();
  // Persist settings (and canvas dims) first so the build uses the form values.
  try {
    await jsonPut(`/api/mosaic/sessions/${encodeURIComponent(sessionId)}/settings`, settings);
  } catch (err) {
    setStatus(err.message, true);
    return;
  }
  try {
    setStatus('已启动拼片显影（大幅模式分带流式重建）…');
    await jsonPost(`/api/mosaic/sessions/${encodeURIComponent(sessionId)}/build`, { async: true, settings });
    if (pollTimer) clearInterval(pollTimer);
    pollTimer = setInterval(pollSession, 700);
    pollSession();
  } catch (err) {
    setStatus(err.message, true);
  }
}

async function pollSession() {
  try {
    const data = await getJSON(`/api/mosaic/sessions/${encodeURIComponent(sessionId)}`);
    session = data;
    renderStripTable();
    renderOutput();
    byId('m-strip-count').textContent = session.strips?.length ?? 0;
    if (!data.building) {
      clearInterval(pollTimer);
      pollTimer = null;
      syncSettingsForm();
      if (data.job?.status === 'done') {
        setStatus(`第 ${data.currentRev} 版交付完成，可下载线性 16 位 PNG`);
      } else if (data.job?.status === 'error') {
        setStatus(data.job.error || '本轮拼片未通过检查，上一版交付仍可下载', true);
      }
    }
  } catch (err) {
    clearInterval(pollTimer);
    pollTimer = null;
    setStatus(err.message, true);
  }
}

// Deep link: /#mosaic opens the strip workbench directly.
if (window.location.hash === '#mosaic') {
  showMode('mosaic');
}
