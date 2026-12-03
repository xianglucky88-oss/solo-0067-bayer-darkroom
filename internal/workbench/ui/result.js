import { element } from './dom.js';
import { fileLink } from './download.js';
import { gallery } from './images.js';
import { histogram } from './histogram.js';
import { clipping } from './clipping.js';
import { highlightPanel } from './highlight.js';
export function present(target, data) {
  const total = data.width * data.height;
  const views = [{
    data: data.preview,
    label: '下载 sRGB PNG',
    name: 'preview.png'
  }];
  if (data.highlights) {
    views.unshift({
      data: data.highlights.annotated,
      label: '下载高光标注预览 PNG',
      name: 'preview-highlight-annotated.png'
    });
    views.push({
      data: data.highlights.markers,
      label: '下载透明高光标记图 PNG',
      name: 'highlight-markers.png'
    });
  }
  views.push({
    data: data.mosaic,
    label: '下载 CFA 采样图',
    name: 'cfa.png'
  });
  const preview = gallery(views);
  const sections = [
    element('h2', `显影 · ${data.width} × ${data.height}`),
    preview,
    fileLink('linear16.png', data.linear, 'image/png', '下载线性 16 位 PNG'),
    data.highlights ? highlightPanel(data.highlights, total) : null,
    element('h3', '线性输出剪切'),
    clipping(data.clipped, total),
    element('h3', '显影后 RGB 直方图'),
    histogram(data.histogram)
  ].filter(Boolean);
  target.replaceChildren(...sections);
}
