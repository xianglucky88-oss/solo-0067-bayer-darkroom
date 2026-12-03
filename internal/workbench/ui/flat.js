import { element } from './dom.js';
import { table } from './table.js';
import { fileLink } from './download.js';
import { gallery } from './images.js';

const fmt = (v, d = 3) => (typeof v === 'number' && Number.isFinite(v) ? v.toFixed(d) : '—');
const int = v => (typeof v === 'number' && Number.isFinite(v) ? String(v) : '—');
const yn = b => (b ? '是' : '否');

function badge(ok, text) {
  const s = element('span', text);
  s.className = `badge ${ok ? 'pass' : 'fail'}`;
  return s;
}

// 支持单元格为 Node 的表格（用于带判定徽标的核验表）。
function richTable(headers, rows) {
  const tab = element('table');
  const head = tab.createTHead().insertRow();
  for (const h of headers) {
    const cell = element('th', h);
    cell.scope = 'col';
    head.append(cell);
  }
  const body = tab.createTBody();
  for (const row of rows) {
    const tr = body.insertRow();
    for (const value of row) {
      const cell = tr.insertCell();
      if (value instanceof Node) cell.append(value);
      else cell.textContent = value ?? '—';
    }
  }
  const wrap = element('div');
  wrap.className = 'scroll';
  wrap.append(tab);
  return wrap;
}

function sectionTitle(text) {
  return element('h3', text);
}

function conflictList(conflicts) {
  if (!conflicts || conflicts.length === 0) {
    const p = element('p', '材料相容：曝光记录相互解释，设备绑定一致，未检出冲突。');
    p.className = 'ok-line';
    return p;
  }
  return richTable(['类型', '材料', '说明'], conflicts.map(c => [c.kind, c.target, c.detail]));
}

function reconciliationTable(items) {
  return table(
    ['平场', '记录 EV ± 误差', '实测 ΔEV', '记录 ΔEV', '采纳尺度', '可信/触白像素', '可解释', '参与拟合', '备注'],
    (items || []).map(r => [
      r.id,
      `${fmt(r.recordEV, 3)} ± ${fmt(r.recordEVError, 3)}`,
      fmt(r.measuredDeltaEV, 3),
      fmt(r.recordedDeltaEV, 3),
      fmt(r.adoptedScale, 4),
      `${int(r.trustedPixels)} / ${int(r.clippedPixels)}`,
      yn(r.explainable),
      yn(r.included),
      r.notes || ''
    ])
  );
}

function phasesTable(calibration) {
  return table(
    ['滤色位置 p', 'CFA 色', '中心响应电平', '角点补偿倍数', '观测样点', '拟合 RMSE'],
    (calibration?.phases || []).map(p => [
      int(p.phase), p.color, fmt(p.centerLevel, 4), fmt(p.cornerGain, 3),
      int(p.observations), fmt(p.robustRmse, 5)
    ])
  );
}

function verifyBlock(report) {
  const box = element('div');
  if (report.verifyFlat) {
    const v = report.verifyFlat;
    box.append(sectionTitle('留存平场核验（不参与校正）'));
    box.append(richTable(['项目', '结果'], [
      ['平场', v.flatId],
      ['结论', badge(v.pass, v.pass ? '残差合格' : '残差超限')],
      ['最大残差变异系数', `${fmt(v.maxResidual, 5)}（限 ${fmt(v.tolerance, 3)}）`],
      ['四位置 CV', (v.residualCv || []).map(x => fmt(x, 4)).join(' / ')],
      ['可信样点', int(v.trustedPixels)],
      ['说明', (v.notes || []).join('；')]
    ]));
  }
  if (report.neutral) {
    const n = report.neutral;
    box.append(sectionTitle('中性背景均匀性核验（彩色细边场景）'));
    box.append(richTable(['项目', '结果'], [
      ['结论', badge(n.pass, n.pass ? '均匀且中性' : '均匀性/中性超差')],
      ['传感器矩形', `[${(n.region || []).join(', ')}]`],
      ['均匀性 CV', `${fmt(n.uniformity, 5)}（限 ${fmt(n.tolerance, 3)}）`],
      ['通道色偏', fmt(n.chroma, 5)],
      ['四位置均值', (n.mean || []).map(x => fmt(x, 4)).join(' / ')],
      ['说明', (n.notes || []).join('；')]
    ]));
  }
  return box;
}

function noiseChecksTable(checks) {
  if (!checks || checks.length === 0) return null;
  return richTable(
    ['核验点', '传感器坐标', '位置/颜色', '所需倍数', '倍数在限内', '原始噪声', '允许噪声', '补偿后噪声', '噪声判定', '总判定'],
    checks.map(c => [
      c.label,
      `(${c.sx}, ${c.sy}) → 图内 (${c.x}, ${c.y})`,
      `p=${c.phase} ${c.colorName}`,
      fmt(c.multiplierRequired, 4),
      badge(c.multiplierWithinCap, c.multiplierWithinCap ? '是' : '否'),
      fmt(c.noiseRaw, 4),
      fmt(c.noiseAllowed, 4),
      fmt(c.noiseAfterRequired, 4),
      badge(c.noisePass, c.noisePass ? '合格' : '超限'),
      badge(c.pass, c.pass ? '合格' : '缺少依据')
    ])
  );
}

function marksTable(marks) {
  if (!marks || marks.length === 0) {
    const p = element('p', '无点位级缺证标记。');
    p.className = 'ok-line';
    return p;
  }
  return richTable(
    ['图像坐标', '传感器坐标', '相位', '颜色', '原因码', '原因', '细节'],
    marks.map(m => [
      `(${m.x}, ${m.y})`, `(${m.sx}, ${m.sy})`, int(m.phase), m.colorName || '—',
      int(m.code), m.reason, m.detail || ''
    ])
  );
}

function regionsTable(regions) {
  if (!regions || regions.length === 0) return element('p', '无区域标记。');
  return table(
    ['图像矩形 [x0,y0,x1,y1)', '传感器矩形', '码', '颜色', '像素数', '原因'],
    regions.map(r => [
      `[${(r.rect || []).join(', ')}]`, `[${(r.sensor || []).join(', ')}]`,
      int(r.code), r.colorName, int(r.count), r.reason
    ])
  );
}

function photoBlock(p, title) {
  const box = element('section');
  const head = element('h3', `${title} · ${p.id}（${p.width}×${p.height}，原点 [${(p.origin || []).join(',')}]）`);
  head.append(' ');
  head.append(badge(p.report?.applicable !== false, p.report?.applicable !== false ? '校正适用' : '设备不符·未校正'));
  box.append(head);
  box.append(gallery([
    { data: p.preview, label: '下载叠加缺证标记的预览 PNG', name: `${p.id}-preview-marked.png` },
    { data: p.previewClean, label: '下载干净 sRGB 预览 PNG', name: `${p.id}-preview.png` },
    { data: p.mask, label: '下载缺证掩码 PNG（码值×8）', name: `${p.id}-mask.png` }
  ]));
  const lin = element('div');
  lin.className = 'download-row';
  lin.append(fileLink(`${p.id}-linear16.png`, p.linear, 'image/png', '下载线性 16 位 PNG 底图'));
  box.append(lin);
  const rep = p.report || {};
  box.append(richTable(['统计项', '值'], [
    ['最大所需补偿倍数', fmt(rep.maxRequiredGain, 3)],
    ['倍数超最大限像素', int(rep.cappedByMax)],
    ['补偿后噪声超限像素', int(rep.noiseOver)],
    ['当地颜色无法确认像素', int(rep.colorUnconfirmed)],
    ['线性输出剪切 R/G/B', (rep.clipped || [0, 0, 0]).join(' / ')]
  ]));
  box.append(sectionTitle('缺证区域（按原因码+颜色压缩）'));
  box.append(regionsTable(rep.regions));
  if (rep.criticalMarks?.length) {
    box.append(sectionTitle('点位级缺少依据的位置与颜色'));
    box.append(marksTable(rep.criticalMarks));
  }
  return box;
}

export function presentFlat(target, data) {
  target.replaceChildren();
  const r = data.report || {};
  const cal = data.calibration || {};
  const root = element('div');

  const h = element('h2', `平场校正报告 · 传感器 ${(r.sensor || cal.sensor || []).join(' × ')}`);
  root.append(h);
  const equip = r.equipment || cal.equipment || {};
  const eq = element('p');
  eq.innerHTML = '';
  eq.append(document.createTextNode(
    `适用绑定：机身 ${equip.body || '—'} ｜ 镜头 ${equip.lens || '—'} ｜ 光圈 ${equip.aperture || '—'}；有效场中心 (${fmt(r.center?.[0] ?? cal.center?.[0], 1)}, ${fmt(r.center?.[1] ?? cal.center?.[1], 1)})`
  ));
  root.append(eq);
  const feasible = element('p');
  feasible.append(badge(r.feasible, r.feasible ? '校正可行' : '校正不可行'));
  feasible.append(document.createTextNode('  缺证颜色以叠加预览与掩码给出：品红=材料冲突，红=倍数越限，琥珀=噪声超限，青=颜色无法确认，紫=核验异常。'));
  root.append(feasible);

  root.append(sectionTitle('材料冲突与核验结论'));
  root.append(conflictList(r.conflicts));
  if (r.notes?.length) {
    const notes = element('ul');
    for (const n of r.notes) {
      const li = element('li', n);
      notes.append(li);
    }
    root.append(notes);
  }

  root.append(sectionTitle('多张平场的曝光相互解释'));
  root.append(reconciliationTable(r.reconciliation));

  root.append(sectionTitle('四种滤色位置的传感器坐标校正'));
  root.append(phasesTable(r.calibration));

  root.append(verifyBlock(r));

  root.append(sectionTitle('细边旁两处补偿/噪声核验'));
  const checks = noiseChecksTable(r.noiseChecks);
  if (checks) root.append(checks);

  root.append(sectionTitle(`交付线性底图（${(data.photos || []).length} 张，全图与裁幅共用同一传感器坐标校正）`));
  for (const p of data.photos || []) {
    root.append(photoBlock(p, '交付照片'));
  }
  if (data.edge) {
    root.append(photoBlock(data.edge, '核验场景'));
  }
  target.append(root);
}
