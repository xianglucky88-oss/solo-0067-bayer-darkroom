export function element(tag, text) {
  const item = document.createElement(tag);
  if (text !== undefined) item.textContent = text;
  return item;
}
export function labeled(text, control) {
  const label = element('label');
  label.append(document.createTextNode(text), control);
  return label;
}
