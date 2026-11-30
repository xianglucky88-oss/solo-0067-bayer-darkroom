import { element } from './dom.js';
export function table(headers, rows) {
  const tab = element('table');
  const header = tab.createTHead().insertRow();
  for (const label of headers) {
    const cell = element('th', label);
    cell.scope = 'col';
    header.append(cell);
  }
  const body = tab.createTBody();
  for (const row of rows) {
    const tr = body.insertRow();
    for (const value of row) tr.insertCell().textContent = value ?? '—';
  }
  const wrap = element('div');
  wrap.className = 'scroll';
  wrap.append(tab);
  return wrap;
}
