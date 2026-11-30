export function bindAsset(target, read, set, process, report) {
  const input = target.querySelector('input');
  input.addEventListener('change', async () => {
    const file = input.files[0];
    if (!file) return;
    try {
      if (file.size > 1000000) throw new Error('PGM 文件过大');
      const buffer = new Uint8Array(await file.arrayBuffer());
      let text = '';
      for (let i = 0; i < buffer.length; i += 8192) text += String.fromCharCode(...buffer.subarray(i, i + 8192));
      const req = {
        ...read(),
        raw: btoa(text)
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
