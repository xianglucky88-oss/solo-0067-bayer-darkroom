import { element } from './dom.js';
import { table } from './table.js';

const legend = [{
  key: 'missing',
  color: '#ff4060',
  name: '原片失证',
  desc: '局部三通道均打白、无可用测量；仅给均匀中性白，不生成纹理'
}, {
  key: 'recovered',
  color: '#ffb340',
  name: '局部可修复',
  desc: '部分通道先饱和，已由同刻线可信颜色样点复原，实测通道与轮廓保留'
}, {
  key: 'outputOnly',
  color: '#60b4ff',
  name: '输出触白',
  desc: '原片仍有测量，仅因当前曝光/白平衡在输出端触白'
}];

export function highlightPanel(report, total) {
  const wrap = element('div');
  wrap.append(element('h3', '高光修复标记'));

  const swatches = element('div');
  swatches.className = 'legend';
  for (const item of legend) {
    const row = element('div');
    row.className = 'legend-row';
    const swatch = element('span');
    swatch.className = 'swatch';
    swatch.style.background = item.color;
    const text = element('span');
    text.textContent = `${item.name} — ${item.desc}`;
    row.append(swatch, text);
    swatches.append(row);
  }
  wrap.append(swatches);

  const counts = report.counts;
  wrap.append(table(['标记', '像素数', '占比'], [
    ['原片失证', counts.missing, `${(100 * counts.missing / total).toFixed(2)}%`],
    ['局部可修复', counts.recovered, `${(100 * counts.recovered / total).toFixed(2)}%`],
    ['输出触白', counts.outputOnly, `${(100 * counts.outputOnly / total).toFixed(2)}%`]
  ]));
  return wrap;
}
