export function editor(textarea, picker, onLoad, onError) {
  const read = () => {
    const input = JSON.parse(textarea.value);
    if (input === null || typeof input !== 'object' || Array.isArray(input)) throw new Error('请输入 JSON 对象');
    return input;
  };
  const write = input => {
    textarea.value = JSON.stringify(input, null, 2);
  };
  picker.addEventListener('change', async () => {
    const file = picker.files[0];
    if (!file) return;
    try {
      if (file.size > 16 * 1024 * 1024) throw new Error('请求文件超过 16 MiB');
      textarea.value = await file.text();
      onLoad(read());
    } catch (error) {
      onError(error);
    } finally {
      picker.value = '';
    }
  });
  textarea.addEventListener('change', () => {
    try {
      onLoad(read());
    } catch (error) {
      onError(error);
    }
  });
  return {
    read,
    write
  };
}
