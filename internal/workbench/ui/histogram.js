import { element } from './dom.js';
export function histogram(bins) {
  const canvas = element('canvas');
  canvas.width = 720;
  canvas.height = 220;
  canvas.setAttribute('aria-label', '8 位预览 RGB 直方图');
  const ctx = canvas.getContext('2d');
  const peak = Math.max(1, ...bins.flat());
  ctx.strokeStyle = '#68777b';
  ctx.strokeRect(28, 10, 672, 168);
  ctx.fillStyle = '#c9d3d0';
  ctx.font = '14px system-ui';
  ctx.fillText('0', 28, 202);
  ctx.fillText('255', 672, 202);
  for (const [channel, color] of ['#ff8172', '#a4e985', '#85b6ff'].entries()) {
    ctx.strokeStyle = color;
    ctx.lineWidth = 2;
    ctx.beginPath();
    bins[channel].forEach((value, i) => {
      const x = 28 + i * 672 / 31,
        y = 178 - 168 * value / peak;
      if (i) ctx.lineTo(x, y);else ctx.moveTo(x, y);
    });
    ctx.stroke();
  }
  return canvas;
}
