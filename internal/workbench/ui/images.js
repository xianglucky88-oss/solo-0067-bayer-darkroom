import { element } from './dom.js';
import { fileLink } from './download.js';
export function gallery(items) {
  const grid = element('div');
  grid.className = 'views';
  for (const {
    data,
    label,
    name
  } of items) {
    const figure = element('figure');
    const image = element('img');
    image.src = `data:image/png;base64,${data}`;
    image.alt = label;
    const caption = element('figcaption');
    caption.append(fileLink(name, data, 'image/png', label));
    figure.append(image, caption);
    grid.append(figure);
  }
  return grid;
}
