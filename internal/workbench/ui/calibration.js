import { bytesToBase64 } from './base64.js';

// bindCalibration wires the optional calibration material: several capped PGM
// exposures and a bad pixel table recorded in original frame coordinates.
// Nothing here is required; a lone photo keeps using the manual settings.
export function bindCalibration(target, read, set, process, report) {
  const darkInput = target.querySelector('#dark-frames');
  const defectInput = target.querySelector('#defect-table');
  const darkNote = target.querySelector('#dark-count');
  const defectNote = target.querySelector('#defect-count');
  let darkFrames = [];
  let defects = [];

  const refresh = () => {
    darkNote.textContent = darkFrames.length ? `${darkFrames.length} 张遮光片` : '未载入遮光片';
    defectNote.textContent = defects.length ? `${defects.length} 个坏点` : '未载入坏点表';
  };

  const apply = async () => {
    try {
      const base = read();
      delete base.darkFrames;
      delete base.defects;
      const request = { ...base };
      if (darkFrames.length) request.darkFrames = darkFrames;
      if (defects.length) request.defects = defects;
      set(request);
      await process(request);
    } catch (error) {
      report(error);
    }
  };

  darkInput.addEventListener('change', async () => {
    const files = [...darkInput.files];
    if (!files.length) return;
    try {
      const frames = [];
      for (const file of files) {
        if (file.size > 1_000_000) throw new Error('遮光片文件过大');
        const bytes = new Uint8Array(await file.arrayBuffer());
        frames.push(bytesToBase64(bytes));
      }
      darkFrames = frames;
      refresh();
      await apply();
    } catch (error) {
      report(error);
    } finally {
      darkInput.value = '';
    }
  });

  defectInput.addEventListener('change', async () => {
    const file = defectInput.files[0];
    if (!file) return;
    try {
      if (file.size > 1_000_000) throw new Error('坏点表文件过大');
      defects = parseTable(await file.text());
      refresh();
      await apply();
    } catch (error) {
      report(error);
    } finally {
      defectInput.value = '';
    }
  });

  target.querySelector('#clear-dark').addEventListener('click', async () => {
    darkFrames = [];
    defects = [];
    refresh();
    await apply();
  });

  refresh();
}

// parseTable reads a bad pixel table in the original frame coordinates. It
// understands {"points": [{x, y}]}, [{"x", "y"}], [[x, y]], and plain text
// lines such as "12,4" or "12 4".
export function parseTable(text) {
  const trimmed = text.trim();
  if (trimmed.startsWith('{') || trimmed.startsWith('[')) {
    const data = JSON.parse(trimmed);
    const list = Array.isArray(data) ? data : data.points ?? data.pixels ?? data.defects ?? [];
    return list.map(normalizePoint);
  }
  return trimmed.split('\n')
    .map(line => line.replace(/#.*$/, '').trim())
    .filter(Boolean)
    .map(line => {
      const fields = line.split(/[\s,;]+/).filter(Boolean);
      if (fields.length !== 2) throw new Error('坏点表每行应为 x,y');
      return { x: Number(fields[0]), y: Number(fields[1]) };
    })
    .filter(point => Number.isFinite(point.x) && Number.isFinite(point.y));
}

function normalizePoint(item) {
  if (Array.isArray(item)) return { x: Number(item[0]), y: Number(item[1]) };
  return { x: Number(item.x), y: Number(item.y) };
}
