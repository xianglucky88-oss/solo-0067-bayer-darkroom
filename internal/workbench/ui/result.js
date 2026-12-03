import { element } from './dom.js';
import { fileLink } from './download.js';
import { gallery } from './images.js';
import { histogram } from './histogram.js';
import { clipping } from './clipping.js';
import { calibrationView } from './calibration.js';

export function present(target, data, input) {
  const items = [{
    data: data.preview,
    label: '下载 sRGB 预览 PNG（品红=缺证标记）',
    name: 'preview.png'
  }, {
    data: data.mosaic,
    label: '下载 CFA 采样图（圈选底图）',
    name: 'cfa.png'
  }];
  if (data.evidencePng) {
    items.push({
      data: data.evidencePng,
      label: '下载缺证掩码 PNG',
      name: 'evidence-mask.png'
    });
  }
  if (data.cardsOverlayPng) {
    items.push({
      data: data.cardsOverlayPng,
      label: '下载卡面证据叠加图 PNG',
      name: 'cards-evidence.png'
    });
  }
  target.replaceChildren(
    element('h2', `显影 · ${data.width} × ${data.height}`),
    gallery(items),
    fileLink('linear16.png', data.linear, 'image/png', '下载线性 16 位 PNG（含缺证标记）'),
    element('h3', '线性输出剪切'),
    clipping(data.clipped, data.width * data.height),
    element('h3', '显影后 RGB 直方图'),
    histogram(data.histogram),
    calibrationView(data, input)
  );
}
