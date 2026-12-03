import { element } from './dom.js';
import { table } from './table.js';

let lastSignature = '';
let lastEv = null;

const cardStatusText = {
  used: '采用',
  excluded: '不采用'
};
const cellStatusText = {
  sufficient: '直接测量充足',
  shadow: '阴影（仍可用）',
  clipped: '反光触白',
  contaminated: '混入相邻色块',
  insufficient: '样点不足',
  empty: '无采样'
};

function fmt(v, digits = 3) {
  return typeof v === 'number' && Number.isFinite(v) ? v.toFixed(digits) : '—';
}

function signature(data) {
  const c = data.calibration;
  const e = data.evidence;
  if (!c && !e) return '';
  const cards = (c?.cards ?? []).map(k => `${k.id}:${k.status}:${k.level.toFixed(4)}`).join('|');
  const curve = (c?.curve ?? []).map(n => `${n.level.toFixed(4)},${n.red.toFixed(4)},${n.blue.toFixed(4)}`).join('|');
  const lines = (e?.lines ?? []).map(l => `${l.id}:${l.points.length}:${l.directRed}:${l.clipped.map(p => `${p.x},${p.y}`).join('/')}`).join('|');
  const miss = (e?.missing ?? []).map(p => `${p.x},${p.y}:${p.channels.join('')}`).join('|');
  return `${cards}#${curve}#${lines}#${miss}`;
}

function curveCanvas(cal) {
  const canvas = element('canvas');
  canvas.width = 560;
  canvas.height = 180;
  canvas.setAttribute('aria-label', '随亮度变化的红/蓝校正增益曲线');
  const ctx = canvas.getContext('2d');
  const pad = 34;
  const nodes = cal.curve ?? [];
  if (nodes.length < 2) return canvas;
  const levels = nodes.map(n => n.level);
  const gains = nodes.flatMap(n => [n.red, n.blue]);
  const l0 = Math.min(...levels), l1 = Math.max(...levels);
  const g0 = Math.min(0.8, ...gains), g1 = Math.max(1.2, ...gains);
  const X = l => pad + (l - l0) / Math.max(1e-6, l1 - l0) * (canvas.width - 2 * pad);
  const Y = g => canvas.height - pad - (g - g0) / Math.max(1e-6, g1 - g0) * (canvas.height - 2 * pad);
  ctx.strokeStyle = '#425157';
  ctx.strokeRect(pad, 12, canvas.width - 2 * pad, canvas.height - pad - 24);
  ctx.fillStyle = '#c6d0cc';
  ctx.font = '13px system-ui';
  ctx.fillText('暗卡亮度', pad, canvas.height - 10);
  ctx.fillText('亮卡亮度', canvas.width - pad - 52, canvas.height - 10);
  ctx.fillText('增益', 6, 20);
  const draw = (key, color) => {
    ctx.strokeStyle = color;
    ctx.lineWidth = 2.5;
    ctx.beginPath();
    nodes.forEach((n, i) => {
      const x = X(n.level), y = Y(n[key]);
      if (i) ctx.lineTo(x, y); else ctx.moveTo(x, y);
    });
    ctx.stroke();
    for (const n of nodes) {
      ctx.fillStyle = color;
      ctx.beginPath();
      ctx.arc(X(n.level), Y(n[key]), 3.5, 0, Math.PI * 2);
      ctx.fill();
    }
  };
  draw('red', '#ff8172');
  draw('blue', '#85b6ff');
  ctx.fillStyle = '#ff8172';
  ctx.fillText('R 增益', pad + 8, 28);
  ctx.fillStyle = '#85b6ff';
  ctx.fillText('B 增益', pad + 80, 28);
  return canvas;
}

function cardTable(cal) {
  const rows = cal.cards.map(c => {
    const counts = Object.entries(c.cellCounts ?? {})
      .map(([k, n]) => `${cellStatusText[k] ?? k}×${n}`)
      .join('；');
    return [
      c.id + (c.label ? `（${c.label}）` : ''),
      cardStatusText[c.status] ?? c.status,
      c.usable ? '是' : '否',
      fmt(c.level),
      `R ${fmt(c.median[0])} / G ${fmt(c.median[1])} / B ${fmt(c.median[2])}`,
      `${fmt(c.gains[0])} / ${fmt(c.gains[1])}`,
      `${c.validSamples[0]}/${c.validSamples[1]}/${c.validSamples[2]}`,
      counts || '—',
      c.reason || '—'
    ];
  });
  return table(['卡面', '结论', '参与校正', '亮度 L', '直接中位 RGB', 'R/B 增益', '有效样点 R/G/B', '单元证据', '说明'], rows);
}

function evidenceView(ev) {
  const wrap = element('div');
  const summary = element('p');
  summary.innerHTML = '';
  const lines = ev.lines ?? [];
  summary.textContent = `确认 ${lines.length} 条一像素字线；缺证像素 ${ev.missingCount} 处；反光触白的红色感光点 ${ev.clippedCount} 个。品红标记（${ev.marker}）已同时画入预览与线性底图。`;
  wrap.append(summary);
  if (lines.length) {
    const rows = lines.map(l => [
      l.id, l.orientation, l.length, l.directRed,
      l.bbox.join(','),
      (l.clipped ?? []).map(p => `(${p.x},${p.y})`).join(' ') || '—',
      l.missing.length
    ]);
    wrap.append(table(['字线', '走向', '确认像素', '同侧红支持', '包围盒 x0,y0,x1,y1', '触白红点', '缺证位置数'], rows));
  }
  const missingRows = (ev.missing ?? []).slice(0, 60).map(p => [
    `(${p.x},${p.y})`,
    (p.channels ?? []).join('/'),
    (p.reasons ?? []).map(r => ({ clipped: '反光触白', 'cross-boundary': '跨边界取样', 'no-same-side': '无同侧支持' }[r] ?? r)).join('、')
  ]);
  if (missingRows.length) {
    wrap.append(element('h4', `缺证位置（前 ${missingRows.length} 处${ev.missing.length > 60 ? ` / 共 ${ev.missing.length}` : ''}）`));
    wrap.append(table(['坐标', '缺证通道', '原因'], missingRows));
  }
  return wrap;
}

export function calibrationView(data, input) {
  const cal = data.calibration;
  const ev = data.evidence;
  const fragment = document.createDocumentFragment();
  if (!cal && !ev) return fragment;

  const sig = signature(data);
  const evValue = input?.ev;
  if (sig && sig === lastSignature && evValue !== lastEv) {
    const badge = element('p');
    badge.className = 'consistency-badge';
    badge.textContent = `曝光复看 EV ${lastEv} → ${evValue}：原片实测资格、所用卡面（${cal?.curve?.length ?? 0} 块）与可确认字线位置保持一致，校色依据未随成片触白范围变化。`;
    fragment.append(badge);
  }
  lastSignature = sig;
  lastEv = evValue ?? null;

  if (cal) {
    fragment.append(element('h3', '中性卡校准（原片直接测量）'));
    const status = element('p');
    status.className = cal.accepted ? 'cal-ok' : 'cal-bad';
    status.textContent = cal.accepted
      ? `校正已接受：${cal.curve.length} 个亮度节点，亮度跨度 ${fmt(cal.levelSpread)}，明暗次序检查通过；暗端增益 ${fmt(cal.darkEndpointGains?.[0])}/${fmt(cal.darkEndpointGains?.[1])}，亮端 ${fmt(cal.lightEndpointGains?.[0])}/${fmt(cal.lightEndpointGains?.[1])}（R/B）。区间外延续最近端点校正。`
      : `校正被拒绝：${(cal.rejectedReasons ?? []).join('；')}。已回退到手工红/蓝增益，未应用卡面曲线。`;
    fragment.append(status);
    if (cal.accepted) fragment.append(curveCanvas(cal));
    fragment.append(cardTable(cal));
  }
  if (ev) {
    fragment.append(element('h3', '字线与纸底交界证据'));
    fragment.append(evidenceView(ev));
  }
  const legend = element('p');
  legend.className = 'marker-legend';
  legend.textContent = '图例：绿色卡面轮廓=测量可用；红色轮廓=整圈无足够直接测量；绿色单元=直接测量充足，琥珀=阴影，白色=反光触白，蓝色=相邻色块污染；预览/线性图中的品红像素=该位置颜色缺证。';
  fragment.append(legend);
  return fragment;
}
