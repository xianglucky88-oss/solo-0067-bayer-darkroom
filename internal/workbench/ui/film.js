import { element } from './dom.js';
import { fileLink } from './download.js';
import { gallery } from './images.js';
import { histogram } from './histogram.js';
import { clipping } from './clipping.js';
import { table } from './table.js';

// presentFilm 渲染双档彩色负片的显影结果，
// 重点展示配准位移、不可还原颜色区域、混淆阶梯与颜色标块对照。
export function presentFilm(target, data) {
  const preview = gallery([{
    data: data.preview,
    label: '下载 sRGB 预览（洋红棋盘格=不可还原颜色）',
    name: 'film-preview.png'
  }, {
    data: data.mosaic,
    label: '下载 A 档 CFA 采样图',
    name: 'cfa.png'
  }, {
    data: data.unknown,
    label: '下载不可还原颜色掩膜',
    name: 'unknown-mask.png'
  }]);
  const regionRows = data.unknownRegions.map(r => [r.x, r.y, `${r.w}×${r.h}`, r.pixels]);
  const patchRows = data.patches.map((p, i) => [
    i + 1,
    fmt(p.measured),
    fmt(p.target),
    p.error.toFixed(4)
  ]);
  const merged = data.mergedSteps.map(pair => `第 ${pair[0] + 1}、${pair[1] + 1} 级`).join('；') || '无';
  target.replaceChildren(
    element('h2', `双档负片显影 · ${data.width} × ${data.height}`),
    element('p', `配准位移 (${data.shiftX}, ${data.shiftY})；不可还原颜色 ${data.unknownCount} 像素；混淆阶梯：${merged}`),
    preview,
    fileLink('linear16.png', data.linear, 'image/png', '下载线性 16 位 PNG（不可还原位置 alpha=0）'),
    element('h3', '线性输出剪切'),
    clipping(data.clipped, data.width * data.height),
    element('h3', '不可还原颜色区域'),
    table(['X', 'Y', '尺寸', '像素数'], regionRows),
    element('h3', '颜色标块实测与独立正片对照'),
    table(['标块', '实测线性 RGB', '参考线性 RGB', 'RMSE'], patchRows),
    element('h3', '显影后 RGB 直方图'),
    histogram(data.histogram)
  );
}

function fmt(c) {
  return `[${c.map(v => Number(v).toFixed(3)).join(', ')}]`;
}
