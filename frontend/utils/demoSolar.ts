export const DEMO_SOLAR_V1_HTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>3D 太阳系 · 初版</title>
<style>
  html, body { margin: 0; height: 100%; overflow: hidden; background: #05070f; font-family: system-ui, -apple-system, "Segoe UI", sans-serif; }
  canvas { display: block; width: 100vw; height: 100vh; touch-action: none; }
  .hint { position: fixed; left: 12px; bottom: 10px; color: #9fb3d1; font-size: 12px; pointer-events: none; }
</style>
</head>
<body>
<canvas id="c"></canvas>
<div class="hint">初版 · 拖拽旋转 · 滚轮缩放</div>
<script>
(function () {
  var canvas = document.getElementById('c');
  var ctx = canvas.getContext('2d');
  var dpr = Math.min(window.devicePixelRatio || 1, 2);
  var W = 0, H = 0, cx = 0, cy = 0;
  var yaw = -0.35, pitch = -0.55, zoom = 1;
  var dragging = false, lastX = 0, lastY = 0;
  var planets = [
    { name: '水星', orbit: 70, radius: 3.2, color: '#c8c2b8', period: 0.24, angle: 0.2 },
    { name: '金星', orbit: 100, radius: 5.2, color: '#e8c17a', period: 0.62, angle: 1.4 },
    { name: '地球', orbit: 132, radius: 5.6, color: '#4a90d9', period: 1, angle: 2.5 },
    { name: '火星', orbit: 166, radius: 4.4, color: '#d1684b', period: 1.88, angle: 3.7 },
    { name: '木星', orbit: 214, radius: 10.5, color: '#d9b48c', period: 11.86, angle: 5.0 },
    { name: '土星', orbit: 258, radius: 8.6, color: '#e0cf9a', period: 29.46, angle: 0.9 },
    { name: '天王星', orbit: 296, radius: 6.6, color: '#8fd3d8', period: 84.01, angle: 2.1 },
    { name: '海王星', orbit: 330, radius: 6.4, color: '#5777d6', period: 164.8, angle: 4.2 }
  ];
  var stars = [];
  for (var i = 0; i < 140; i++) {
    stars.push({ x: Math.random(), y: Math.random(), r: Math.random() * 1.3 + 0.2, a: Math.random() * 0.7 + 0.2 });
  }
  function resize() {
    W = window.innerWidth; H = window.innerHeight;
    canvas.width = Math.floor(W * dpr); canvas.height = Math.floor(H * dpr);
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    cx = W / 2; cy = H / 2;
  }
  function project(x, y, z) {
    var cosY = Math.cos(yaw), sinY = Math.sin(yaw);
    var rx = x * cosY - z * sinY;
    var rz = x * sinY + z * cosY;
    var cosP = Math.cos(pitch), sinP = Math.sin(pitch);
    var ry = y * cosP - rz * sinP;
    var rz2 = y * sinP + rz * cosP;
    var scale = 900 / (900 + rz2);
    return { x: cx + rx * scale * zoom, y: cy + ry * scale * zoom, scale: scale };
  }
  function drawOrbit(radius) {
    ctx.beginPath();
    for (var i = 0; i <= 64; i++) {
      var a = (i / 64) * Math.PI * 2;
      var p = project(Math.cos(a) * radius, 0, Math.sin(a) * radius);
      if (i === 0) ctx.moveTo(p.x, p.y); else ctx.lineTo(p.x, p.y);
    }
    ctx.strokeStyle = 'rgba(120,150,200,0.22)';
    ctx.lineWidth = 1;
    ctx.stroke();
  }
  function draw(t) {
    ctx.fillStyle = '#05070f';
    ctx.fillRect(0, 0, W, H);
    for (var s = 0; s < stars.length; s++) {
      ctx.globalAlpha = stars[s].a;
      ctx.fillStyle = '#ffffff';
      ctx.beginPath();
      ctx.arc(stars[s].x * W, stars[s].y * H, stars[s].r, 0, Math.PI * 2);
      ctx.fill();
    }
    ctx.globalAlpha = 1;
    for (var o = 0; o < planets.length; o++) drawOrbit(planets[o].orbit);
    var sun = project(0, 0, 0);
    var glow = ctx.createRadialGradient(sun.x, sun.y, 2, sun.x, sun.y, 42 * zoom);
    glow.addColorStop(0, 'rgba(255,214,102,0.95)');
    glow.addColorStop(0.35, 'rgba(255,165,60,0.35)');
    glow.addColorStop(1, 'rgba(255,140,0,0)');
    ctx.fillStyle = glow;
    ctx.beginPath(); ctx.arc(sun.x, sun.y, 42 * zoom, 0, Math.PI * 2); ctx.fill();
    ctx.fillStyle = '#ffd666';
    ctx.beginPath(); ctx.arc(sun.x, sun.y, 13 * zoom, 0, Math.PI * 2); ctx.fill();
    ctx.font = '11px system-ui, sans-serif';
    for (var i = 0; i < planets.length; i++) {
      var pl = planets[i];
      var ang = pl.angle + (t / 1000) * (0.6 / pl.period);
      var p = project(Math.cos(ang) * pl.orbit, 0, Math.sin(ang) * pl.orbit);
      ctx.fillStyle = pl.color;
      ctx.beginPath(); ctx.arc(p.x, p.y, Math.max(1.4, pl.radius * p.scale * zoom), 0, Math.PI * 2); ctx.fill();
      ctx.fillStyle = 'rgba(207,225,255,0.78)';
      ctx.fillText(pl.name, p.x + 7, p.y - 6);
    }
    requestAnimationFrame(draw);
  }
  canvas.addEventListener('pointerdown', function (e) {
    dragging = true; lastX = e.clientX; lastY = e.clientY;
    if (canvas.setPointerCapture) canvas.setPointerCapture(e.pointerId);
  });
  canvas.addEventListener('pointermove', function (e) {
    if (!dragging) return;
    yaw += (e.clientX - lastX) * 0.006;
    pitch = Math.max(-1.35, Math.min(-0.08, pitch + (e.clientY - lastY) * 0.005));
    lastX = e.clientX; lastY = e.clientY;
  });
  canvas.addEventListener('pointerup', function () { dragging = false; });
  canvas.addEventListener('pointercancel', function () { dragging = false; });
  canvas.addEventListener('wheel', function (e) {
    e.preventDefault();
    zoom = Math.max(0.45, Math.min(2.4, zoom * (e.deltaY > 0 ? 0.92 : 1.08)));
  }, { passive: false });
  window.addEventListener('resize', resize);
  resize();
  requestAnimationFrame(draw);
})();
</script>
</body>
</html>`

export const DEMO_SOLAR_V2_HTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>3D 太阳系 · 终版</title>
<style>
  html, body { margin: 0; height: 100%; overflow: hidden; background: #04060d; font-family: system-ui, -apple-system, "Segoe UI", sans-serif; }
  canvas { display: block; width: 100vw; height: 100vh; touch-action: none; }
  .hint { position: fixed; left: 12px; bottom: 10px; color: #9fb3d1; font-size: 12px; pointer-events: none; }
  .reset { position: fixed; top: 12px; right: 12px; border: 1px solid rgba(159,179,209,0.4); border-radius: 6px; background: rgba(10,18,35,0.75); color: #dce8ff; font-size: 12px; padding: 6px 12px; cursor: pointer; }
  .reset:hover { background: rgba(30,50,85,0.85); }
</style>
</head>
<body>
<canvas id="c"></canvas>
<button class="reset" id="reset" type="button">重置视角</button>
<div class="hint">终版 · 惯性拖拽 · 双指缩放 · 星尘背景</div>
<script>
(function () {
  var canvas = document.getElementById('c');
  var ctx = canvas.getContext('2d');
  var resetBtn = document.getElementById('reset');
  var dpr = Math.min(window.devicePixelRatio || 1, 2);
  var W = 0, H = 0, cx = 0, cy = 0;
  var DEFAULT_YAW = -0.35, DEFAULT_PITCH = -0.55, DEFAULT_ZOOM = 1;
  var yaw = DEFAULT_YAW, pitch = DEFAULT_PITCH, zoom = DEFAULT_ZOOM;
  var velYaw = 0, velPitch = 0;
  var pointers = {};
  var pointerCount = 0;
  var lastX = 0, lastY = 0, lastPinch = 0;
  var planets = [
    { name: '水星', orbit: 66, radius: 3.1, color: '#c8c2b8', period: 0.24, angle: 0.2 },
    { name: '金星', orbit: 96, radius: 5.1, color: '#e8c17a', period: 0.62, angle: 1.4 },
    { name: '地球', orbit: 128, radius: 5.6, color: '#4a90d9', period: 1, angle: 2.5 },
    { name: '火星', orbit: 160, radius: 4.3, color: '#d1684b', period: 1.88, angle: 3.7 },
    { name: '木星', orbit: 206, radius: 10.2, color: '#d9b48c', period: 11.86, angle: 5.0 },
    { name: '土星', orbit: 248, radius: 8.4, color: '#e0cf9a', period: 29.46, angle: 0.9 },
    { name: '天王星', orbit: 284, radius: 6.4, color: '#8fd3d8', period: 84.01, angle: 2.1 },
    { name: '海王星', orbit: 316, radius: 6.2, color: '#5777d6', period: 164.8, angle: 4.2 }
  ];
  var dust = [];
  function initDust() {
    dust = [];
    var count = window.innerWidth > 760 ? 220 : 130;
    for (var i = 0; i < count; i++) {
      dust.push({
        x: Math.random(),
        y: Math.random(),
        r: Math.random() * 1.5 + 0.2,
        a: Math.random() * 0.65 + 0.15,
        dx: (Math.random() - 0.5) * 0.00002,
        dy: (Math.random() - 0.5) * 0.00002
      });
    }
  }
  function resize() {
    W = window.innerWidth; H = window.innerHeight;
    canvas.width = Math.floor(W * dpr); canvas.height = Math.floor(H * dpr);
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    cx = W / 2; cy = H / 2;
    initDust();
  }
  function project(x, y, z) {
    var cosY = Math.cos(yaw), sinY = Math.sin(yaw);
    var rx = x * cosY - z * sinY;
    var rz = x * sinY + z * cosY;
    var cosP = Math.cos(pitch), sinP = Math.sin(pitch);
    var ry = y * cosP - rz * sinP;
    var rz2 = y * sinP + rz * cosP;
    var scale = 900 / (900 + rz2);
    return { x: cx + rx * scale * zoom, y: cy + ry * scale * zoom, scale: scale };
  }
  function drawOrbit(radius) {
    ctx.beginPath();
    for (var i = 0; i <= 64; i++) {
      var a = (i / 64) * Math.PI * 2;
      var p = project(Math.cos(a) * radius, 0, Math.sin(a) * radius);
      if (i === 0) ctx.moveTo(p.x, p.y); else ctx.lineTo(p.x, p.y);
    }
    ctx.strokeStyle = 'rgba(120,150,200,0.22)';
    ctx.lineWidth = 1;
    ctx.stroke();
  }
  function drawDust(t) {
    for (var i = 0; i < dust.length; i++) {
      var d = dust[i];
      d.x += d.dx; d.y += d.dy;
      if (d.x < 0) d.x = 1; if (d.x > 1) d.x = 0;
      if (d.y < 0) d.y = 1; if (d.y > 1) d.y = 0;
      var twinkle = 0.65 + 0.35 * Math.sin(t / 900 + i);
      ctx.globalAlpha = d.a * twinkle;
      ctx.fillStyle = i % 7 === 0 ? '#ffe9c4' : '#ffffff';
      ctx.beginPath();
      ctx.arc(d.x * W, d.y * H, d.r, 0, Math.PI * 2);
      ctx.fill();
    }
    ctx.globalAlpha = 1;
  }
  function draw(t) {
    if (pointerCount === 0) {
      yaw += velYaw;
      pitch = Math.max(-1.35, Math.min(-0.08, pitch + velPitch));
      velYaw *= 0.94;
      velPitch *= 0.94;
      if (Math.abs(velYaw) < 0.0001) velYaw = 0;
      if (Math.abs(velPitch) < 0.0001) velPitch = 0;
    } else {
      velYaw = 0; velPitch = 0;
    }
    ctx.fillStyle = '#04060d';
    ctx.fillRect(0, 0, W, H);
    drawDust(t);
    for (var o = 0; o < planets.length; o++) drawOrbit(planets[o].orbit);
    var sun = project(0, 0, 0);
    var glow = ctx.createRadialGradient(sun.x, sun.y, 2, sun.x, sun.y, 44 * zoom);
    glow.addColorStop(0, 'rgba(255,214,102,0.95)');
    glow.addColorStop(0.35, 'rgba(255,165,60,0.35)');
    glow.addColorStop(1, 'rgba(255,140,0,0)');
    ctx.fillStyle = glow;
    ctx.beginPath(); ctx.arc(sun.x, sun.y, 44 * zoom, 0, Math.PI * 2); ctx.fill();
    ctx.fillStyle = '#ffd666';
    ctx.beginPath(); ctx.arc(sun.x, sun.y, 13 * zoom, 0, Math.PI * 2); ctx.fill();
    ctx.font = '11px system-ui, sans-serif';
    for (var i = 0; i < planets.length; i++) {
      var pl = planets[i];
      var ang = pl.angle + (t / 1000) * (0.6 / pl.period);
      var p = project(Math.cos(ang) * pl.orbit, 0, Math.sin(ang) * pl.orbit);
      ctx.fillStyle = pl.color;
      ctx.beginPath(); ctx.arc(p.x, p.y, Math.max(1.4, pl.radius * p.scale * zoom), 0, Math.PI * 2); ctx.fill();
      ctx.fillStyle = 'rgba(207,225,255,0.78)';
      ctx.fillText(pl.name, p.x + 7, p.y - 6);
    }
    requestAnimationFrame(draw);
  }
  function pointerList() {
    var list = [];
    for (var id in pointers) {
      if (Object.prototype.hasOwnProperty.call(pointers, id)) list.push(pointers[id]);
    }
    return list;
  }
  function distance(a, b) {
    var dx = a.x - b.x, dy = a.y - b.y;
    return Math.sqrt(dx * dx + dy * dy);
  }
  canvas.addEventListener('pointerdown', function (e) {
    pointers[e.pointerId] = { x: e.clientX, y: e.clientY };
    pointerCount = pointerList().length;
    if (canvas.setPointerCapture) canvas.setPointerCapture(e.pointerId);
    if (pointerCount === 1) {
      lastX = e.clientX; lastY = e.clientY;
      velYaw = 0; velPitch = 0;
    } else if (pointerCount === 2) {
      var list = pointerList();
      lastPinch = distance(list[0], list[1]);
    }
  });
  canvas.addEventListener('pointermove', function (e) {
    if (!pointers[e.pointerId]) return;
    pointers[e.pointerId].x = e.clientX;
    pointers[e.pointerId].y = e.clientY;
    var list = pointerList();
    if (list.length === 1) {
      var dx = e.clientX - lastX, dy = e.clientY - lastY;
      yaw += dx * 0.006;
      pitch = Math.max(-1.35, Math.min(-0.08, pitch + dy * 0.005));
      velYaw = dx * 0.0016;
      velPitch = dy * 0.0012;
      lastX = e.clientX; lastY = e.clientY;
    } else if (list.length >= 2) {
      var dist = distance(list[0], list[1]);
      if (lastPinch > 0 && dist > 0) {
        zoom = Math.max(0.45, Math.min(2.4, zoom * (dist / lastPinch)));
      }
      lastPinch = dist;
    }
  });
  function release(e) {
    if (!pointers[e.pointerId]) return;
    delete pointers[e.pointerId];
    pointerCount = pointerList().length;
    if (pointerCount === 1) {
      var list = pointerList();
      lastX = list[0].x; lastY = list[0].y; lastPinch = 0;
    }
  }
  canvas.addEventListener('pointerup', release);
  canvas.addEventListener('pointercancel', release);
  canvas.addEventListener('wheel', function (e) {
    e.preventDefault();
    zoom = Math.max(0.45, Math.min(2.4, zoom * (e.deltaY > 0 ? 0.92 : 1.08)));
  }, { passive: false });
  resetBtn.addEventListener('click', function () {
    yaw = DEFAULT_YAW; pitch = DEFAULT_PITCH; zoom = DEFAULT_ZOOM;
    velYaw = 0; velPitch = 0;
  });
  window.addEventListener('resize', resize);
  resize();
  requestAnimationFrame(draw);
})();
</script>
</body>
</html>`

