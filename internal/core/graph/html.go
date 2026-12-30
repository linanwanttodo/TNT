// 自包含 HTML 渲染：内联 Canvas + 轻量力导向布局（vanilla JS，无外部依赖）。
// 交互：悬停看名字/路径/行号，点击高亮直接邻居，搜索框定位并只画一层邻域，滚轮缩放、拖拽平移/拖节点。
package graph

import (
	"encoding/json"
	"strings"
)

// 渲染节点上限：超大图只画边数最高的部分，保证秒开（shortcut: 超过此数只取 top 节点，
// 需要看全图时用搜索定位单点一层邻域；若以后要全图渲染再切换 Canvas 分片/WebGL）。
const maxHTMLRenderNodes = 2500

// RenderHTML 返回自包含的 HTML 字符串，图数据内联在脚本里。
func RenderHTML(g *Graph) string {
	payload, err := json.Marshal(struct {
		Root  string  `json:"root"`
		Nodes []*Node `json:"nodes"`
		Edges []Edge  `json:"edges"`
	}{Root: g.Root, Nodes: g.Nodes, Edges: g.Edges})
	if err != nil {
		payload = []byte(`{"nodes":[],"edges":[]}`)
	}
	// 避免 JSON 中的 </script> 提前闭合脚本标签。
	safeJSON := strings.ReplaceAll(string(payload), "</", `<\/`)
	return strings.Replace(graphHTMLTemplate, "/*__GRAPH_JSON__*/", safeJSON, 1)
}

const graphHTMLTemplate = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>TNT Code Graph</title>
<style>
  html,body{margin:0;height:100%;background:#0d1117;color:#c9d1d9;font:13px -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;overflow:hidden}
  #bar{position:fixed;top:0;left:0;right:0;height:46px;display:flex;align-items:center;gap:10px;padding:0 12px;background:#161b22cc;border-bottom:1px solid #30363d;backdrop-filter:blur(6px);z-index:10}
  #search{width:280px;padding:6px 10px;border-radius:6px;border:1px solid #30363d;background:#0d1117;color:#c9d1d9;outline:none}
  #search:focus{border-color:#58a6ff}
  button{padding:6px 10px;border-radius:6px;border:1px solid #30363d;background:#21262d;color:#c9d1d9;cursor:pointer}
  button:hover{border-color:#58a6ff}
  #stats{color:#8b949e;margin-left:auto}
  #tip{position:fixed;pointer-events:none;background:#161b22;border:1px solid #30363d;border-radius:6px;padding:6px 8px;font-size:12px;display:none;z-index:20;max-width:420px;white-space:pre-wrap}
  #legend{position:fixed;left:12px;bottom:12px;background:#161b22cc;border:1px solid #30363d;border-radius:6px;padding:8px 10px;font-size:11px;line-height:1.6;z-index:10}
  .dot{display:inline-block;width:9px;height:9px;border-radius:50%;margin-right:4px;vertical-align:middle}
  #hint{position:fixed;right:12px;bottom:12px;color:#8b949e;font-size:11px;z-index:10}
  canvas{display:block;cursor:grab}
  canvas.dragging{cursor:grabbing}
</style>
</head>
<body>
<div id="bar">
  <strong>Code Graph</strong>
  <input id="search" placeholder="搜索节点名/路径，回车聚焦一层邻域" autocomplete="off">
  <button id="reset">全图</button>
  <span id="stats"></span>
</div>
<div id="tip"></div>
<div id="legend"></div>
<div id="hint">滚轮缩放 · 拖拽平移/拖动节点 · 点击高亮邻居</div>
<canvas id="cv"></canvas>
<script>
const G = /*__GRAPH_JSON__*/;
const nodes = G.nodes || [];
const edges = G.edges || [];
const MAX_RENDER = 2500;
const COLORS = {dir:"#8b949e", file:"#58a6ff", func:"#3fb950", method:"#bc8cff", type:"#d29922", class:"#d29922", const:"#f778ba", symbol:"#7ee787"};
const EDGE_COLORS = {imports:"#58a6ff", tests:"#d29922", defines:"#484f58", contains:"#30363d", references:"#bc8cff", cochange:"#3fb950"};
function nodeColor(n){ return n.kind === "symbol" ? (COLORS[n.symbolKind] || COLORS.symbol) : (COLORS[n.kind] || "#7ee787"); }

const byId = new Map(nodes.map(n => [n.id, n]));
const adj = new Map();
nodes.forEach(n => adj.set(n.id, []));
const validEdges = [];
edges.forEach(e => { if (byId.has(e.source) && byId.has(e.target)) { validEdges.push(e); adj.get(e.source).push(e); adj.get(e.target).push(e); } });
function degree(id){ return (adj.get(id) || []).length; }

// 节点太多时按边数取 top，避免一次性画几万个节点。
let active = nodes.slice();
if (active.length > MAX_RENDER) {
  active = active.slice().sort((a,b) => degree(b.id) - degree(a.id)).slice(0, MAX_RENDER);
}
const activeIds = new Set(active.map(n => n.id));
const activeEdges = validEdges.filter(e => activeIds.has(e.source) && activeIds.has(e.target));

// 初始位置：螺旋展开；用格子分桶做近似斥力，避免 O(n^2)。
active.forEach((n, i) => { const a = i * 2.399963; const r = Math.sqrt(i + 1) * 20; n.x = Math.cos(a) * r; n.y = Math.sin(a) * r; n.vx = 0; n.vy = 0; });

function layout() {
  const n = active.length;
  if (n === 0) return;
  const idx = new Map(active.map((node, i) => [node.id, i]));
  const links = activeEdges.map(e => ({ s: idx.get(e.source), t: idx.get(e.target) }));
  const iters = n > 800 ? 45 : (n > 300 ? 90 : 150);
  const cell = 90;
  for (let it = 0; it < iters; it++) {
    const grid = new Map();
    for (let i = 0; i < n; i++) {
      const a = active[i];
      const key = Math.floor(a.x / cell) + "," + Math.floor(a.y / cell);
      let arr = grid.get(key);
      if (!arr) { arr = []; grid.set(key, arr); }
      arr.push(i);
    }
    for (let i = 0; i < n; i++) {
      const a = active[i];
      const cx = Math.floor(a.x / cell), cy = Math.floor(a.y / cell);
      for (let dx = -1; dx <= 1; dx++) for (let dy = -1; dy <= 1; dy++) {
        const arr = grid.get((cx + dx) + "," + (cy + dy));
        if (!arr) continue;
        for (let k = 0; k < arr.length; k++) {
          const j = arr[k];
          if (j <= i) continue;
          const b = active[j];
          let vx = a.x - b.x, vy = a.y - b.y;
          let d2 = vx * vx + vy * vy;
          if (d2 < 0.01) { vx = 0.1; vy = 0.1; d2 = 0.02; }
          if (d2 > cell * cell * 2) continue;
          const f = Math.min(900 / d2, 6) / Math.sqrt(d2);
          a.vx += vx * f; a.vy += vy * f;
          b.vx -= vx * f; b.vy -= vy * f;
        }
      }
      a.vx -= a.x * 0.0015; a.vy -= a.y * 0.0015;
    }
    for (let k = 0; k < links.length; k++) {
      const l = links[k];
      const a = active[l.s], b = active[l.t];
      let vx = b.x - a.x, vy = b.y - a.y;
      const d = Math.sqrt(vx * vx + vy * vy) || 0.01;
      const f = (d - 65) * 0.015 / d;
      a.vx += vx * f; a.vy += vy * f;
      b.vx -= vx * f; b.vy -= vy * f;
    }
    for (let i = 0; i < n; i++) {
      const a = active[i];
      a.vx *= 0.72; a.vy *= 0.72;
      const sp = Math.hypot(a.vx, a.vy);
      if (sp > 30) { a.vx *= 30 / sp; a.vy *= 30 / sp; }
      a.x += a.vx; a.y += a.vy;
    }
  }
}
layout();

const cv = document.getElementById("cv");
const ctx = cv.getContext("2d");
const tip = document.getElementById("tip");
const search = document.getElementById("search");
let W = 0, H = 0, dpr = window.devicePixelRatio || 1;
function resize() {
  W = window.innerWidth; H = window.innerHeight;
  cv.width = W * dpr; cv.height = H * dpr;
  cv.style.width = W + "px"; cv.style.height = H + "px";
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  draw();
}
window.addEventListener("resize", resize);

let view = { x: 0, y: 0, k: 1 };
let focusId = null;       // 只显示该节点一层邻域
let selectedId = null;    // 点击高亮的节点
let hoverId = null;
let matchSet = null;      // 搜索高亮集合
let dragNode = null;
let panning = false;
let lastMouse = { x: 0, y: 0 };

function toWorld(mx, my) { return { x: (mx - W / 2 - view.x) / view.k + 0, y: (my - H / 2 - view.y) / view.k }; }
function nodeRadius(n) { return Math.min(20, Math.max(4, 3.5 + Math.sqrt(degree(n.id)) * 1.7)); }

function visibleNodes() {
  if (!focusId) return active;
  const set = new Set([focusId]);
  (adj.get(focusId) || []).forEach(e => { if (e.source === focusId) set.add(e.target); else set.add(e.source); });
  return active.filter(n => set.has(n.id));
}

function draw() {
  ctx.clearRect(0, 0, W, H);
  ctx.fillStyle = "#0d1117";
  ctx.fillRect(0, 0, W, H);
  const vis = visibleNodes();
  const visIds = new Set(vis.map(n => n.id));
  const neighborSet = selectedId ? new Set((adj.get(selectedId) || []).map(e => e.source === selectedId ? e.target : e.source)) : null;
  ctx.save();
  ctx.translate(W / 2 + view.x, H / 2 + view.y);
  ctx.scale(view.k, view.k);

  // 边
  for (let i = 0; i < activeEdges.length; i++) {
    const e = activeEdges[i];
    if (!visIds.has(e.source) || !visIds.has(e.target)) continue;
    const a = byId.get(e.source), b = byId.get(e.target);
    let alpha = 0.35;
    if (selectedId) {
      const touches = e.source === selectedId || e.target === selectedId;
      alpha = touches ? 0.95 : 0.07;
    } else if (matchSet) {
      alpha = (matchSet.has(e.source) && matchSet.has(e.target)) ? 0.8 : 0.08;
    }
    ctx.globalAlpha = alpha;
    ctx.strokeStyle = EDGE_COLORS[e.kind] || "#484f58";
    ctx.lineWidth = e.kind === "cochange" ? 1 : 1 / Math.max(0.6, view.k * 0.7);
    ctx.beginPath();
    ctx.moveTo(a.x, a.y);
    ctx.lineTo(b.x, b.y);
    ctx.stroke();
  }
  ctx.globalAlpha = 1;

  // 节点
  for (let i = 0; i < vis.length; i++) {
    const n = vis[i];
    let alpha = 1;
    if (selectedId) {
      alpha = (n.id === selectedId || neighborSet.has(n.id)) ? 1 : 0.2;
    } else if (matchSet) {
      alpha = matchSet.has(n.id) ? 1 : 0.15;
    }
    ctx.globalAlpha = alpha;
    const r = nodeRadius(n);
    ctx.beginPath();
    ctx.arc(n.x, n.y, r, 0, Math.PI * 2);
    ctx.fillStyle = nodeColor(n);
    ctx.fill();
    if (n.id === selectedId || n.id === hoverId) {
      ctx.lineWidth = 2 / view.k;
      ctx.strokeStyle = "#f0f6fc";
      ctx.stroke();
    }
  }
  ctx.globalAlpha = 1;
  if (view.k > 1.15 || focusId) {
    ctx.fillStyle = "#c9d1d9";
    ctx.font = (11 / view.k) + "px sans-serif";
    ctx.textAlign = "center";
    for (let i = 0; i < vis.length; i++) {
      const n = vis[i];
      if (n.id === selectedId || n.id === hoverId || vis.length < 60) ctx.fillText(n.name, n.x, n.y - nodeRadius(n) - 3 / view.k);
    }
  }
  ctx.restore();
}

function findNodeAt(mx, my) {
  const p = toWorld(mx, my);
  const vis = visibleNodes();
  let best = null, bestD = Infinity;
  for (let i = 0; i < vis.length; i++) {
    const n = vis[i];
    const d = Math.hypot(n.x - p.x, n.y - p.y);
    const r = nodeRadius(n) + 4;
    if (d <= r && d < bestD) { best = n; bestD = d; }
  }
  return best;
}

function showTip(n, mx, my) {
  if (!n) { tip.style.display = "none"; return; }
  const lines = [n.name];
  if (n.kind === "symbol") lines.push("symbol (" + (n.symbolKind || "symbol") + ")");
  else lines.push(n.kind);
  lines.push(n.path + (n.startLine ? ":" + n.startLine + (n.endLine && n.endLine !== n.startLine ? "-" + n.endLine : "") : ""));
  lines.push("degree " + degree(n.id));
  tip.textContent = lines.join("\n");
  tip.style.display = "block";
  tip.style.left = Math.min(mx + 14, window.innerWidth - 380) + "px";
  tip.style.top = Math.min(my + 14, window.innerHeight - 120) + "px";
}

cv.addEventListener("mousemove", e => {
  const mx = e.clientX, my = e.clientY;
  if (dragNode) {
    const p = toWorld(mx, my);
    dragNode.x = p.x; dragNode.y = p.y;
    draw();
    return;
  }
  if (panning) {
    view.x += mx - lastMouse.x; view.y += my - lastMouse.y;
    lastMouse = { x: mx, y: my };
    draw();
    return;
  }
  const n = findNodeAt(mx, my);
  if (n && n.id !== hoverId) { hoverId = n.id; draw(); }
  if (!n && hoverId) { hoverId = null; draw(); }
  showTip(n, mx, my);
});

cv.addEventListener("mousedown", e => {
  const mx = e.clientX, my = e.clientY;
  const n = findNodeAt(mx, my);
  if (n) {
    dragNode = n;
    cv.classList.add("dragging");
  } else {
    panning = true;
    lastMouse = { x: mx, y: my };
    cv.classList.add("dragging");
  }
});
window.addEventListener("mouseup", () => {
  if (dragNode && dragNode.id === selectedId) { /* 保持选中 */ }
  dragNode = null; panning = false;
  cv.classList.remove("dragging");
});
cv.addEventListener("click", e => {
  const n = findNodeAt(e.clientX, e.clientY);
  selectedId = n ? n.id : null;
  draw();
});
cv.addEventListener("wheel", e => {
  e.preventDefault();
  const factor = e.deltaY < 0 ? 1.12 : 1 / 1.12;
  const before = toWorld(e.clientX, e.clientY);
  view.k = Math.min(6, Math.max(0.08, view.k * factor));
  const after = toWorld(e.clientX, e.clientY);
  view.x += (after.x - before.x) * view.k;
  view.y += (after.y - before.y) * view.k;
  draw();
}, { passive: false });

function applySearch(q) {
  q = (q || "").trim().toLowerCase();
  if (!q) { matchSet = null; focusId = null; selectedId = null; draw(); document.getElementById("stats").textContent = statsText(); return; }
  const matches = active.filter(n => n.name.toLowerCase().includes(q) || n.path.toLowerCase().includes(q));
  if (!matches.length) { matchSet = new Set(); draw(); return; }
  const top = matches.slice().sort((a, b) => degree(b.id) - degree(a.id))[0];
  focusId = top.id;
  selectedId = top.id;
  matchSet = new Set(matches.map(n => n.id));
  draw();
  document.getElementById("stats").textContent = "matches: " + matches.length + " · focus " + top.name + " (1-hop)";
}

search.addEventListener("keydown", e => {
  if (e.key === "Enter") applySearch(search.value);
  if (e.key === "Escape") { search.value = ""; applySearch(""); }
});
search.addEventListener("input", () => {
  if (!search.value.trim()) applySearch("");
});
document.getElementById("reset").addEventListener("click", () => {
  focusId = null; selectedId = null; matchSet = null; search.value = "";
  view = { x: 0, y: 0, k: 1 };
  document.getElementById("stats").textContent = statsText();
  draw();
});

function statsText() {
  const base = nodes.length + " nodes · " + edges.length + " edges";
  return active.length < nodes.length ? base + " (showing top " + active.length + " by degree)" : base;
}
document.getElementById("stats").textContent = statsText();

// 图例
(function () {
  const kinds = [["file", "文件"], ["dir", "目录"], ["func", "函数"], ["type", "类型"], ["method", "方法"], ["const", "常量"]];
  document.getElementById("legend").innerHTML = kinds.map(k =>
    '<span class="dot" style="background:' + COLORS[k[0]] + '"></span>' + k[1]).join("<br>");
})();

resize();
</script>
</body>
</html>`
