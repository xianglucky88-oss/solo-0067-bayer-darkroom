// Minimal P5 PGM header probe so the registration form can prefill the
// accurate horizontal extent and warn about mismatches before upload.
export async function probePGM(file) {
  const head = new Uint8Array(await file.slice(0, 4096).arrayBuffer());
  let text = '';
  for (let i = 0; i < head.length; i++) text += String.fromCharCode(head[i]);
  if (!text.startsWith('P5')) throw new Error('不是 P5 二进制 PGM');
  const tokens = [];
  let i = 2;
  while (tokens.length < 3 && i < text.length) {
    while (i < text.length && /\s/.test(text[i])) i++;
    if (text[i] === '#') {
      while (i < text.length && text[i] !== '\n' && text[i] !== '\r') i++;
      continue;
    }
    let start = i;
    while (i < text.length && !/\s/.test(text[i]) && text[i] !== '#') i++;
    tokens.push(text.slice(start, i));
  }
  if (tokens.length < 3) throw new Error('PGM 标头不完整');
  const [w, h, max] = tokens.map(Number);
  if (!Number.isFinite(w) || !Number.isFinite(h) || !Number.isFinite(max)) {
    throw new Error('PGM 尺寸无效');
  }
  return { w, h, max };
}
