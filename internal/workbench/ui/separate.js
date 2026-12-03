const byId = id => document.getElementById(id);
const statusEl = byId('status');
const resultEl = byId('result');

function setStatus(text, error = false) {
  statusEl.textContent = text;
  statusEl.classList.toggle('error', error);
}

function el(tag, text) {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  return node;
}

function pngLink(name, b64, label) {
  const a = el('a', label || `下载 ${name}`);
  a.download = name;
  a.href = `data:image/png;base64,${b64}`;
  return a;
}

function figure(b64, label, name) {
  const fig = el('figure');
  const img = el('img');
  img.src = `data:image/png;base64,${b64}`;
  img.alt = label;
  const cap = el('figcaption');
  cap.append(pngLink(name, b64, label + '（PNG 下载）'));
  fig.append(img, cap);
  return fig;
}

function table(headers, rows) {
  const wrap = el('div');
  wrap.className = 'scroll';
  const tab = el('table');
  const head = tab.createTHead().insertRow();
  for (const h of headers) head.insertCell().textContent = h;
  const body = tab.createTBody();
  for (const row of rows) {
    const tr = body.insertRow();
    for (const cell of row) tr.insertCell().textContent = cell ?? '—';
  }
  wrap.append(tab);
  return wrap;
}

function badge(pass) {
  const b = el('span', pass ? '通过' : '未通过');
  b.className = `badge ${pass ? 'ok' : 'bad'}`;
  return b;
}

function render(data) {
  const r = data.report;
  resultEl.replaceChildren();

  const h2 = el('h2', `分离结果 · ${data.width} × ${data.height}`);
  resultEl.append(h2);

  const summary = el('div');
  summary.className = 'metricgrid';
  const metrics = [
    ['状态', r.status],
    ['标定可加性验收', r.calibration.accepted ? '通过' : '未通过'],
    ['标定残差 RMSE', r.calibration.additivity_rmse.toFixed(4)],
    ['可交付像素', `${(r.coverage.deliverable_fraction * 100).toFixed(1)}%`],
    ['无法还原像素', String(r.coverage.blocked_pixels)],
    ['阻塞区域数', String(r.blocked_zones.length)],
  ];
  for (const [k, v] of metrics) {
    const card = el('div');
    card.className = 'metric';
    card.append(el('span', k), el('strong', v));
    summary.append(card);
  }
  resultEl.append(summary);

  // 标定参数
  resultEl.append(el('h3', '纸厚透印标定（α 衰减 / σ 散核）'));
  const calRows = r.calibration.thicknesses.map(t => [
    t.key,
    t.alpha.map(a => a.toFixed(3)).join(' / '),
    t.sigma ? t.sigma.toFixed(2) : '—',
    t.boundary_sigma ? t.boundary_sigma.toFixed(2) : '—',
    t.add_rmse.toFixed(4),
    (t.samples || []).join(', '),
  ]);
  resultEl.append(table(['厚度键', 'α(R/G/B)', 'σ(px)', '交界软宽', '可加残差', '标定样片'], calRows));
  if (r.calibration.notes?.length) {
    const notes = el('ul');
    for (const n of r.calibration.notes) notes.append(el('li', n));
    resultEl.append(notes);
  }

  // 独立验收样片
  if (data.validation?.length) {
    resultEl.append(el('h3', '未参与标定的独立双面样片验收'));
    const vRows = data.validation.map(c => [
      c.id, c.kind, c.pass ? '✓' : '✗',
      c.front_rmse.toFixed(4), c.back_rmse.toFixed(4),
      c.front_max_abs.toFixed(3), c.back_max_abs.toFixed(3),
      c.front_paper_rmse?.toFixed(4) ?? '—', c.back_paper_rmse?.toFixed(4) ?? '—',
      c.overlap_light_retention ? c.overlap_light_retention.toFixed(3) : '—',
      c.overlap_light_std_ratio ? c.overlap_light_std_ratio.toFixed(3) : '—',
      (c.deliverable_fraction * 100).toFixed(1) + '%',
    ]);
    resultEl.append(table([
      '样片', '类型', '结论', '前RMSE', '后RMSE', '前Max', '后Max',
      '前纸白RMSE', '后纸白RMSE', '浅笔保留', '浅笔std比', '交付率',
    ], vRows));
  }

  // 无法还原范围
  resultEl.append(el('h3', '无法还原范围（按原因聚合）'));
  if (r.blocked_zones.length === 0) {
    resultEl.append(el('p', '全部纸区均在交付容差内可分离。'));
  } else {
    const zRows = r.blocked_zones.map(z => [
      z.reason, z.detail || '', String(z.area_pixels), `[${z.bbox.join(', ')}]`,
      (z.fraction * 100).toFixed(2) + '%',
    ]);
    resultEl.append(table(['原因', '说明', '面积(px)', '包围盒 x0,y0,x1,y1', '占比'], zRows));
  }

  // 图像产物
  resultEl.append(el('h3', '两面线性图与预览（各自正向阅读）'));
  const gallery = el('div');
  gallery.className = 'views';
  gallery.append(
    figure(data.front_preview, '正面预览（去透印）', 'front_preview.png'),
    figure(data.back_preview, '背面预览（正向阅读）', 'back_preview.png'),
    figure(data.front_overlay, '正面不可还原范围叠加', 'front_overlay.png'),
    figure(data.back_overlay, '背面不可还原范围叠加', 'back_overlay.png'),
    figure(data.blocked_mask, '无法还原掩码（白=不可还原，P 坐标）', 'blocked_mask.png'),
  );
  resultEl.append(gallery);

  const links = el('div');
  links.className = 'inline';
  links.append(
    pngLink('front_linear.png', data.front_linear, '下载正面线性 16 位 PNG'),
    pngLink('back_linear.png', data.back_linear, '下载背面线性 16 位 PNG'),
  );
  resultEl.append(links);
  for (const n of r.notes || []) resultEl.append(el('p', n));
}

async function postJob(job) {
  setStatus('处理中…（标定 + 分离 + 独立验收，约数秒）');
  const res = await fetch('/api/separate', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(job),
  });
  const data = await res.json().catch(() => null);
  if (!res.ok) throw new Error(data?.error || `HTTP ${res.status}`);
  render(data);
  const failed = (data.validation || []).some(c => !c.pass) || !data.report.calibration.accepted;
  setStatus(failed ? '完成，但存在未通过验收/阻塞范围（见报告）' : '处理完成，独立样片验收全部通过');
}

byId('demo').addEventListener('click', async () => {
  try {
    setStatus('正在获取完整合成样例…');
    const resp = await fetch('/api/separate-demo');
    if (!resp.ok) throw new Error(`demo HTTP ${resp.status}`);
    const job = await resp.json();
    await postJob(job);
  } catch (e) {
    setStatus(e.message, true);
  }
});

byId('run').addEventListener('click', async () => {
  try {
    const text = byId('job').value;
    if (!text.trim()) throw new Error('请先粘贴任务 JSON，或点击“载入并运行完整合成样例”');
    await postJob(JSON.parse(text));
  } catch (e) {
    setStatus(e.message, true);
  }
});

byId('job-file').addEventListener('change', async event => {
  const file = event.target.files[0];
  if (!file) return;
  try {
    const text = await file.text();
    byId('job').value = text;
    setStatus(`已载入 ${file.name}，点击“运行文本框中的任务 JSON”`);
  } catch (e) {
    setStatus(e.message, true);
  } finally {
    event.target.value = '';
  }
});

// 打开页面即自动运行内置样例，便于直接看到完整效果。
byId('demo').click();
