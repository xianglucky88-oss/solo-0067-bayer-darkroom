import { element } from './dom.js';
import { fileLink } from './download.js';
import { gallery } from './images.js';

const rows = segments => (segments && segments.length
  ? segments.map(s => `行 ${s[0]}–${s[1]}`).join('；')
  : '无');

const evidenceNames = code => {
  const names = [];
  if (code & 1) names.push('时窗超差');
  if (code & 2) names.push('陀螺缺段');
  if (code & 4) names.push('足迹出画');
  if (code & 8) names.push('拖影证据不足');
  return names.join('、') || '缺证';
};

// presentRolling 展示滚动快门重建结果、证据掩码与定时/几何/缺证报告。
export function presentRolling(target, data) {
  const t = data.report.timing;
  const g = data.report.gyro;
  const geo = data.report.geometry;
  const images = gallery([{
    data: data.preview,
    label: '下载预览（含缺证叠加）PNG',
    name: 'preview.png'
  }, {
    data: data.mosaic,
    label: '下载校正后 CFA 采样图',
    name: 'cfa.png'
  }]);
  const summary = [
    element('h2', `滚动快门重建 · ${data.width} × ${data.height}`),
    images,
    fileLink('linear16.png', data.linear, 'image/png', '下载线性 16 位 PNG'),
    fileLink('evidence-mask.bin', data.evidenceMask, 'application/octet-stream', '下载逐像素证据掩码'),
    element('h3', '定时标定'),
    element('p', `行间隔 ${fmt(t.rowIntervalSec)} s（区间 ${fmt(t.rowIntervalBounds[0])}–${fmt(t.rowIntervalBounds[1])}）；相对偏移 ${fmt(t.clockOffsetSec)} s；首行陀螺时刻 ${fmt(t.firstRowGyroTimeSec)} s`),
    element('p', `相容：${t.feasible ? '是' : '否'}；最大逐行时窗不确定度 ${fmt(t.maxRowUncertaintySec)} s，要求 ${fmt(t.requiredSec)} s；精度达标：${t.precisionPass ? '是' : '否'}`),
    element('p', `受影响行段：${rows(t.affectedRows)}`),
    element('h3', '陀螺记录'),
    element('p', `覆盖 ${fmt(g.coverage[0])}–${fmt(g.coverage[1])} s；峰值角速度 ${g.omegaMax.toFixed(3)} rad/s；缺段 ${g.gaps.length} 处；影响行段：${rows(g.affectedRows)}`),
    element('h3', '几何与去拖影'),
    element('p', `位置误差界 ${geo.positionErrorBoundPx.toFixed(3)} px / ${isFinite(geo.positionErrorBoundMm) ? geo.positionErrorBoundMm.toFixed(3) : '∞'} mm；取样尺度 ${geo.samplingScale.toFixed(4)} mm/px`),
    element('p', `足迹出画行段：${rows(geo.footprintRows)}；拖影证据不足行段：${rows(geo.desmearRows)}`)
  ];
  if (t.conflicts && t.conflicts.length) {
    summary.push(element('h3', '标定冲突'), element('ul', t.conflicts.map(c => element('li', c))));
  }
  if (data.report.regions && data.report.regions.length) {
    summary.push(element('h3', '缺证区域'),
      element('ul', data.report.regions.map(r => element('li', `${evidenceNames(r.code)}：${r.reason}（${r.rows[0]}–${r.rows[1]} 行）`))));
  }
  if (data.report.notes && data.report.notes.length) {
    summary.push(element('h3', '备注'), element('ul', data.report.notes.map(n => element('li', n))));
  }
  target.replaceChildren(...summary);
}

const fmt = v => (typeof v === 'number' && isFinite(v) ? v.toExponential(3) : String(v));
