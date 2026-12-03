import { bytesToBase64 } from './base64.js';

export function bindAsset(target, read, set, process, report) {
  const input = target.querySelector('input');
  input.addEventListener('change', async () => {
    const file = input.files[0];
    if (!file) return;
    try {
      if (file.size > 1000000) throw new Error('PGM 文件过大');
      const bytes = new Uint8Array(await file.arrayBuffer());
      const req = {
        ...read(),
        raw: bytesToBase64(bytes)
      };
      set(req);
      await process(req);
    } catch (error) {
      report(error);
    } finally {
      input.value = '';
    }
  });
}
