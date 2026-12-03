import { element } from './dom.js';
import { fileLink } from './download.js';
import { gallery } from './images.js';
import { histogram } from './histogram.js';
import { clipping } from './clipping.js';
import { table } from './table.js';

const colorLabel = {
  R: 'R',
  G: 'G',
  B: 'B'
};

function darkSection(dark) {
  if (!dark) return null;
  const rows = dark.issues.length
    ? dark.issues.map(issue => [
        `第 ${issue.row} 行`,
        `位置 ${issue.position}（${issue.label}）`,
        `${issue.samples} / ${issue.required}`,
        issue.fallback,
        issue.black.toFixed(4)
      ])
    : [['—', '—', '—', '全部行与位置均达到取样要求', '—']];
  return element('section', undefined, [
    element('h3', `暗场黑点 · ${dark.frames} 张遮光片`),
    element('p', `按行、按滤色位置分别测量黑点（两种绿位置分开）。最大等级 ${dark.max}。`),
    table(['行', '位置', '有效取样 / 要求', '替代方式', '采用黑点'], rows)
  ]);
}

function defectSection(defects) {
  if (!defects) return null;
  const rows = [
    ['坏点表条目', defects.table],
    ['已应用', defects.applied],
    ['重复条目', defects.duplicate],
    ['越界条目', defects.outOfRange],
    ['邻域实测推估', defects.adjacent],
    ['宽邻域推估', defects.weak],
    ['无同色支持', defects.unresolved],
    ['需复核像素', defects.review],
    ['按通道 R/G/B', `${defects.perColor[0]} / ${defects.perColor[1]} / ${defects.perColor[2]}`]
  ];
  return element('section', undefined, [
    element('h3', '坏点处理'),
    table(['项目', '数量'], rows)
  ]);
}

function measurementSection(measurement) {
  if (!measurement) return null;
  return element('section', undefined, [
    element('h3', '测量上限'),
    element('p', `白点 ${(measurement.level * 100).toFixed(1)}%：达到上限的感光点在黑点校正后仍不作为可信测量。`),
    table(['项目', '数量'], [
      ['达到上限总数', measurement.total],
      ['R / G / B', `${measurement.saturated[0]} / ${measurement.saturated[1]} / ${measurement.saturated[2]}`]
    ])
  ]);
}

function provenanceSection(data) {
  const items = [];
  if (data.estimatedMask) {
    items.push({
      data: data.estimatedMask,
      label: '下载推估标记 PNG',
      name: 'estimated.png'
    });
  }
  if (data.reviewMask) {
    items.push({
      data: data.reviewMask,
      label: '下载复核标记 PNG',
      name: 'review.png'
    });
  }
  if (data.diagnostics) {
    items.push({
      data: data.diagnostics,
      label: '下载诊断叠层 PNG',
      name: 'diagnostics.png'
    });
  }
  if (!items.length) return null;
  return element('section', undefined, [
    element('h3', '实测与推估'),
    element('p', `推估像素 ${data.estimatedPixels}，需复核像素 ${data.reviewPixels}。推估值不计为可信测量。`),
    gallery(items)
  ]);
}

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
  const parts = [
    element('h2', `显影 · ${data.width} × ${data.height}`),
    preview,
    fileLink('linear16.png', data.linear, 'image/png', '下载线性 16 位 PNG'),
    element('h3', '线性输出剪切'),
    clipping(data.clipped, data.width * data.height),
    element('h3', '显影后 RGB 直方图'),
    histogram(data.histogram)
  ];
  for (const section of [
    darkSection(data.dark),
    defectSection(data.defects),
    measurementSection(data.measurement),
    provenanceSection(data)
  ]) {
    if (section) parts.push(section);
  }
  target.replaceChildren(...parts);
}
