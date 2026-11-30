import { table } from './table.js';
export function clipping(counts, total) {
  return table(['通道', '达到白点的像素', '比例'], counts.map((n, i) => [['R', 'G', 'B'][i], n, `${(100 * n / total).toFixed(2)}%`]));
}
