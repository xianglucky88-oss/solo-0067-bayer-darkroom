export function element(tag, text, children) {
  const item = document.createElement(tag);
  if (text !== undefined && text !== null) item.textContent = text;
  if (children) for (const child of children) if (child) item.append(child);
  return item;
}
export function labeled(text, control) {
  const label = element('label');
  label.append(document.createTextNode(text), control);
  return label;
}
