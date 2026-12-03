import { element } from './dom.js';

const CELL_COLORS = {
  sufficient: 'rgba(90,220,130,0.28)',
  shadow: 'rgba(246,189,132,0.42)',
  clipped: 'rgba(255,255,255,0.62)',
  contaminated: 'rgba(120,170,255,0.45)',
  insufficient: 'rgba(150,150,150,0.35)',
  empty: 'rgba(150,150,150,0.35)'
};
const STATUS_STROKE = { used: '#7ee08a', excluded: '#ff8a72' };
const STATUS_TEXT = { used: '测量可用', excluded: '无足够直接测量' };

function regionContains(c, x, y) {
  if (Array.isArray(c.points) && c.points.length >= 3) {
    let inside = false;
    for (let i = 0, j = c.points.length - 1; i < c.points.length; j = i++) {
      const [xi, yi] = c.points[i];
      const [xj, yj] = c.points[j];
      if ((yi > y) !== (yj > y) && x < xj + ((y - yj) * (xi - xj)) / (yi - yj)) inside = !inside;
    }
    return inside;
  }
  if (c.r > 0) {
    const dx = x - c.cx, dy = y - c.cy;
    return dx * dx + dy * dy <= c.r * c.r;
  }
  if (c.w > 0 && c.h > 0) {
    return x >= c.x && x < c.x + c.w && y >= c.y && y < c.y + c.h;
  }
  return false;
}

function tracePath(ctx, c) {
  ctx.beginPath();
  if (Array.isArray(c.points) && c.points.length >= 3) {
    ctx.moveTo(c.points[0][0], c.points[0][1]);
    for (let i = 1; i < c.points.length; i++) ctx.lineTo(c.points[i][0], c.points[i][1]);
    ctx.closePath();
  } else if (c.r > 0) {
    ctx.arc(c.cx, c.cy, c.r, 0, Math.PI * 2);
  } else {
    ctx.rect(c.x, c.y, c.w, c.h);
  }
}

export function createCardEditor(panel, onChange) {
  const canvas = panel.querySelector('#card-canvas');
  const ctx = canvas.getContext('2d');
  const listEl = panel.querySelector('#card-list');
  const deleteBtn = panel.querySelector('#card-delete');
  const hint = panel.querySelector('#card-hint');
  const toolButtons = [...panel.querySelectorAll('[data-tool]')];

  let tool = 'rect';
  let cards = [];
  let cal = null;
  let bg = null;
  let selectedId = null;
  let draft = null;
  let idSeq = 0;

  const setTool = next => {
    tool = next;
    for (const b of toolButtons) b.classList.toggle('active', b.dataset.tool === tool);
    canvas.style.cursor = tool === 'select' ? 'pointer' : 'crosshair';
    hint.textContent = {
      rect: '在原片上按住拖出矩形，圈住一块中性卡面（可包含阴影、反光或相邻色块）。',
      free: '按住并沿卡面边缘自由圈出，松开即完成一块卡面。',
      select: '点击卡面选中，可用“删除选中卡面”或行内 × 移除。'
    }[tool];
  };
  for (const b of toolButtons) b.addEventListener('click', () => setTool(b.dataset.tool));
  setTool('rect');

  const nextId = () => {
    idSeq += 1;
    return `card-${idSeq}`;
  };

  const statusOf = id => cal?.cards?.find(c => c.id === id) ?? null;

  function draw() {
    const w = canvas.width, h = canvas.height;
    ctx.clearRect(0, 0, w, h);
    if (bg) ctx.drawImage(bg, 0, 0, w, h);
    else {
      ctx.fillStyle = '#10191d';
      ctx.fillRect(0, 0, w, h);
    }
    // 单元证据着色。
    for (const cr of cal?.cards ?? []) {
      for (const cell of cr.cells ?? []) {
        ctx.fillStyle = CELL_COLORS[cell.status] ?? 'transparent';
        ctx.fillRect(cell.x, cell.y, cell.w, cell.h);
      }
    }
    // 卡面轮廓与半透明填充。
    for (const c of cards) {
      const report = statusOf(c.id);
      const stroke = report ? (STATUS_STROKE[report.status] ?? '#f6bd84') : '#f6bd84';
      tracePath(ctx, c);
      ctx.fillStyle = stroke === '#7ee08a' ? 'rgba(126,224,138,0.10)'
        : stroke === '#ff8a72' ? 'rgba(255,138,114,0.12)' : 'rgba(246,189,132,0.10)';
      ctx.fill();
      ctx.lineWidth = c.id === selectedId ? 2.5 : 1.5;
      ctx.strokeStyle = c.id === selectedId ? '#ffffff' : stroke;
      ctx.stroke();
    }
    // 正在绘制的草稿。
    if (draft) {
      ctx.strokeStyle = '#f6bd84';
      ctx.lineWidth = 1.5;
      ctx.setLineDash([5, 4]);
      ctx.beginPath();
      if (draft.kind === 'rect') ctx.rect(draft.x0, draft.y0, draft.x1 - draft.x0, draft.y1 - draft.y0);
      else {
        draft.pts.forEach(([x, y], i) => i ? ctx.lineTo(x, y) : ctx.moveTo(x, y));
      }
      ctx.stroke();
      ctx.setLineDash([]);
    }
  }

  function renderList() {
    listEl.replaceChildren();
    if (!cards.length) {
      const empty = element('p');
      empty.className = 'card-list-empty';
      empty.textContent = '尚未圈选卡面。请在上方原片上圈出由暗到亮的几块中性卡。';
      listEl.append(empty);
    }
    for (const c of cards) {
      const report = statusOf(c.id);
      const row = element('div');
      row.className = 'card-row' + (c.id === selectedId ? ' selected' : '');
      const name = element('button', `${c.id}${c.label ? ' · ' + c.label : ''}`);
      name.type = 'button';
      name.className = 'card-name';
      name.addEventListener('click', () => {
        selectedId = c.id;
        deleteBtn.disabled = false;
        renderList();
        draw();
      });
      const badge = element('span', report ? (STATUS_TEXT[report.status] ?? report.status) : '测量中…');
      badge.className = 'card-badge ' + (report?.usable ? 'ok' : report ? 'bad' : 'pending');
      const del = element('button', '×');
      del.type = 'button';
      del.className = 'card-del';
      del.setAttribute('aria-label', `删除 ${c.id}`);
      del.addEventListener('click', () => removeCard(c.id));
      row.append(name, badge, del);
      listEl.append(row);
    }
    deleteBtn.disabled = !selectedId;
  }

  function commit() {
    renderList();
    draw();
    onChange(cards.map(c => ({ ...c })));
  }

  function removeCard(id) {
    cards = cards.filter(c => c.id !== id);
    if (selectedId === id) selectedId = null;
    deleteBtn.disabled = !selectedId;
    commit();
  }
  deleteBtn.addEventListener('click', () => { if (selectedId) removeCard(selectedId); });

  function eventPoint(e) {
    const rect = canvas.getBoundingClientRect();
    return [
      Math.max(0, Math.min(canvas.width - 1, Math.floor((e.clientX - rect.left) * canvas.width / rect.width))),
      Math.max(0, Math.min(canvas.height - 1, Math.floor((e.clientY - rect.top) * canvas.height / rect.height)))
    ];
  }

  canvas.addEventListener('pointerdown', e => {
    canvas.setPointerCapture(e.pointerId);
    const [x, y] = eventPoint(e);
    if (tool === 'select') {
      let hit = null;
      for (let i = cards.length - 1; i >= 0; i--) {
        if (regionContains(cards[i], x + 0.5, y + 0.5)) { hit = cards[i]; break; }
      }
      selectedId = hit ? hit.id : null;
      deleteBtn.disabled = !selectedId;
      renderList();
      draw();
      return;
    }
    if (tool === 'rect') draft = { kind: 'rect', x0: x, y0: y, x1: x, y1: y };
    else draft = { kind: 'free', pts: [[x, y]] };
    draw();
  });

  canvas.addEventListener('pointermove', e => {
    if (!draft) return;
    const [x, y] = eventPoint(e);
    if (draft.kind === 'rect') { draft.x1 = x; draft.y1 = y; }
    else {
      const last = draft.pts[draft.pts.length - 1];
      if (Math.hypot(x - last[0], y - last[1]) >= 2) draft.pts.push([x, y]);
    }
    draw();
  });

  function finish(e) {
    if (!draft) return;
    const d = draft;
    draft = null;
    let region = null;
    if (d.kind === 'rect') {
      const x = Math.min(d.x0, d.x1), y = Math.min(d.y0, d.y1);
      const w = Math.abs(d.x1 - d.x0) + 1, h = Math.abs(d.y1 - d.y0) + 1;
      if (w >= 4 && h >= 4) region = { id: nextId(), X: x, Y: y, W: w, H: h };
    } else if (d.pts.length >= 4) {
      const xs = d.pts.map(p => p[0]), ys = d.pts.map(p => p[1]);
      if (Math.max(...xs) - Math.min(...xs) >= 4 && Math.max(...ys) - Math.min(...ys) >= 4) {
        region = { id: nextId(), Points: d.pts };
      }
    }
    if (region) {
      cards.push(region);
      selectedId = region.id;
      commit();
    } else {
      draw();
    }
  }
  canvas.addEventListener('pointerup', finish);
  canvas.addEventListener('pointercancel', () => { draft = null; draw(); });

  function sync(data, request) {
    canvas.width = data.width;
    canvas.height = data.height;
    cards = (request?.cards ?? []).map(c => ({ ...c }));
    cal = data.calibration ?? null;
    idSeq = Math.max(idSeq, ...cards.map(c => {
      const m = /^card-(\d+)$/.exec(c.id || '');
      return m ? Number(m[1]) : 0;
    }), 0);
    const src = `data:image/png;base64,${data.mosaic}`;
    const img = new Image();
    img.onload = () => { bg = img; draw(); };
    img.src = src;
    renderList();
    draw();
  }

  renderList();
  return { sync, draw };
}
