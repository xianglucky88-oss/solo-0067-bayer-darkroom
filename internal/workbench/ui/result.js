import { element } from './dom.js';
import { fileLink } from './download.js';
import { gallery } from './images.js';
import { histogram } from './histogram.js';
import { clipping } from './clipping.js';
export function present(target, data) {
  const preview = gallery([{
    data: data.preview,
    label: '下载 sRGB PNG',
    name: 'preview.png'
  }, {
    data: data.mosaic,
    label: '下载 CFA 采样图',
    name: 'cfa.png'
  }]);
  target.replaceChildren(element('h2', `显影 · ${data.width} × ${data.height}`), preview, fileLink('linear16.png', data.linear, 'image/png', '下载线性 16 位 PNG'), element('h3', '线性输出剪切'), clipping(data.clipped, data.width * data.height), element('h3', '显影后 RGB 直方图'), histogram(data.histogram));
}
