// HashChaser Cosmos 3D-Isometric Block & Orbit Renderer
(function () {
  const stars = Array.from({ length: 140 }, () => ({
    x: Math.random(),
    y: Math.random(),
    r: Math.random() * 1.3 + 0.3,
    a: Math.random() * 0.65 + 0.2,
    sp: Math.random() * 0.015 + 0.004
  }));

  const sparks = [];
  window.HCUK_TriggerShareSpark = function (portName) {
    sparks.push({
      angle: Math.random() * Math.PI * 2,
      t: 0,
      color: portColor(portName)
    });
  };

  function portColor(name) {
    switch (name) {
      case 'Spark': return '#38BDF8';
      case 'Orbit': return '#F7931A';
      case 'Supernova': return '#A855F7';
      case 'SV2': return '#22C55E';
      case 'Family': return '#F472B6';
      default: return '#F7931A';
    }
  }

  function fmtDiff(d) {
    if (!d || d <= 0) return '0';
    if (d >= 1e12) return (d / 1e12).toFixed(2) + ' T';
    if (d >= 1e9) return (d / 1e9).toFixed(2) + ' G';
    if (d >= 1e6) return (d / 1e6).toFixed(2) + ' M';
    if (d >= 1e3) return (d / 1e3).toFixed(1) + ' K';
    return d.toFixed(2);
  }

  function drawIsoBlock(ctx, cx, cy, sz, state) {
    const h = sz * 0.56;
    const w = sz * 0.92;
    const topY = cy - sz * 0.85;

    // Translucent BTC force field sphere + hex ring
    const grad = ctx.createRadialGradient(cx, cy, sz * 0.4, cx, cy, sz * 1.85);
    grad.addColorStop(0, 'rgba(247, 147, 26, 0.26)');
    grad.addColorStop(0.55, 'rgba(247, 147, 26, 0.09)');
    grad.addColorStop(1, 'rgba(247, 147, 26, 0)');
    ctx.fillStyle = grad;
    ctx.beginPath();
    ctx.arc(cx, cy, sz * 1.85, 0, Math.PI * 2);
    ctx.fill();

    ctx.save();
    ctx.strokeStyle = 'rgba(247, 147, 26, 0.48)';
    ctx.lineWidth = 1.6;
    ctx.beginPath();
    ctx.arc(cx, cy, sz * 1.48, 0, Math.PI * 2);
    ctx.stroke();

    ctx.strokeStyle = 'rgba(247, 147, 26, 0.20)';
    ctx.lineWidth = 1;
    ctx.setLineDash([5, 6]);
    ctx.beginPath();
    ctx.arc(cx, cy, sz * 1.66, 0, Math.PI * 2);
    ctx.stroke();
    ctx.restore();

    // Top face
    ctx.beginPath();
    ctx.moveTo(cx, topY);
    ctx.lineTo(cx + w, topY + h);
    ctx.lineTo(cx, topY + h * 2);
    ctx.lineTo(cx - w, topY + h);
    ctx.closePath();
    const gTop = ctx.createLinearGradient(cx - w, topY, cx + w, topY + h * 2);
    gTop.addColorStop(0, '#FDBA4D');
    gTop.addColorStop(1, '#F59E0B');
    ctx.fillStyle = gTop;
    ctx.fill();

    // Left face
    ctx.beginPath();
    ctx.moveTo(cx - w, topY + h);
    ctx.lineTo(cx, topY + h * 2);
    ctx.lineTo(cx, topY + h * 2 + sz * 1.05);
    ctx.lineTo(cx - w, topY + h + sz * 1.05);
    ctx.closePath();
    ctx.fillStyle = '#F7931A';
    ctx.fill();

    // Right face
    ctx.beginPath();
    ctx.moveTo(cx + w, topY + h);
    ctx.lineTo(cx, topY + h * 2);
    ctx.lineTo(cx, topY + h * 2 + sz * 1.05);
    ctx.lineTo(cx + w, topY + h + sz * 1.05);
    ctx.closePath();
    ctx.fillStyle = '#C26408';
    ctx.fill();

    // Block face labels
    const heightStr = state.height ? Number(state.height).toLocaleString() : 'SYNCING';
    const subsidyStr = ((state.subsidy_sats || 312500000) / 1e8).toFixed(3) + ' BTC';
    const feesStr = ((state.fees_sats || 0) / 1e8).toFixed(4) + ' BTC';
    const diffStr = fmtDiff(state.difficulty || 0);
    const bestStr = fmtDiff(state.best_share || 0);

    // Top text
    ctx.fillStyle = '#0B0F18';
    ctx.textAlign = 'center';
    ctx.font = '700 ' + Math.round(sz * 0.14) + 'px Inter, sans-serif';
    ctx.fillText('BLOCK HEIGHT', cx, topY + h * 0.85);
    ctx.font = '700 ' + Math.round(sz * 0.27) + 'px Orb, sans-serif';
    ctx.fillText(heightStr, cx, topY + h * 1.28);

    // Left text (skewed)
    ctx.save();
    ctx.translate(cx - w * 0.5, topY + h * 1.52 + sz * 0.48);
    ctx.transform(1, 0.55, 0, 1, 0, 0);
    ctx.fillStyle = '#0B0F18';
    ctx.textAlign = 'center';
    ctx.font = '700 ' + Math.round(sz * 0.11) + 'px Inter, sans-serif';
    ctx.fillText('REWARD', 0, -sz * 0.22);
    ctx.font = '700 ' + Math.round(sz * 0.13) + 'px Orb, sans-serif';
    ctx.fillText(subsidyStr, 0, -sz * 0.04);
    ctx.font = '700 ' + Math.round(sz * 0.10) + 'px Inter, sans-serif';
    ctx.fillText('FEES', 0, sz * 0.17);
    ctx.font = '700 ' + Math.round(sz * 0.115) + 'px Orb, sans-serif';
    ctx.fillText(feesStr, 0, sz * 0.34);
    ctx.restore();

    // Right text (skewed)
    ctx.save();
    ctx.translate(cx + w * 0.5, topY + h * 1.52 + sz * 0.48);
    ctx.transform(1, -0.55, 0, 1, 0, 0);
    ctx.fillStyle = '#FEF3C7';
    ctx.textAlign = 'center';
    ctx.font = '700 ' + Math.round(sz * 0.10) + 'px Inter, sans-serif';
    ctx.fillText('NETWORK DIFF', 0, -sz * 0.22);
    ctx.font = '700 ' + Math.round(sz * 0.13) + 'px Orb, sans-serif';
    ctx.fillText(diffStr, 0, -sz * 0.04);
    ctx.font = '700 ' + Math.round(sz * 0.10) + 'px Inter, sans-serif';
    ctx.fillText('POOL BEST SHARE', 0, sz * 0.17);
    ctx.font = '700 ' + Math.round(sz * 0.12) + 'px Orb, sans-serif';
    ctx.fillText(bestStr, 0, sz * 0.34);
    ctx.restore();
  }

  function drawDistantPlanet(ctx, x, y, r, color, ticker, label, t) {
    // Translucent coin-coloured force field
    const g = ctx.createRadialGradient(x, y, r * 0.2, x, y, r * 2.4);
    g.addColorStop(0, color + '55');
    g.addColorStop(0.5, color + '18');
    g.addColorStop(1, color + '00');
    ctx.fillStyle = g;
    ctx.beginPath();
    ctx.arc(x, y, r * 2.4, 0, Math.PI * 2);
    ctx.fill();

    // Orbits coloured by coin ticker
    for (let i = 0; i < 3; i++) {
      ctx.save();
      ctx.translate(x, y);
      ctx.rotate(i * 0.72 + t * 0.08 * (i % 2 === 0 ? 1 : -1));
      ctx.strokeStyle = color + '66';
      ctx.lineWidth = 1.1;
      ctx.beginPath();
      ctx.ellipse(0, 0, r * (1.45 + i * 0.32), r * (0.58 + i * 0.12), 0, 0, Math.PI * 2);
      ctx.stroke();
      const ang = t * (0.7 + i * 0.25) + i * 2.1;
      const ox = Math.cos(ang) * r * (1.45 + i * 0.32);
      const oy = Math.sin(ang) * r * (0.58 + i * 0.12);
      ctx.fillStyle = color;
      ctx.beginPath();
      ctx.arc(ox, oy, 2.4, 0, Math.PI * 2);
      ctx.fill();
      ctx.restore();
    }

    // Core planet sphere
    const pg = ctx.createRadialGradient(x - r * 0.3, y - r * 0.3, r * 0.1, x, y, r);
    pg.addColorStop(0, '#FFFFFF');
    pg.addColorStop(0.35, color);
    pg.addColorStop(1, '#090C12');
    ctx.fillStyle = pg;
    ctx.beginPath();
    ctx.arc(x, y, r, 0, Math.PI * 2);
    ctx.fill();

    ctx.fillStyle = color;
    ctx.textAlign = 'center';
    ctx.font = '700 13px Orb, sans-serif';
    ctx.fillText(ticker, x, y + r * 2.65);
    ctx.fillStyle = '#94A3B8';
    ctx.font = '500 11px Inter, sans-serif';
    ctx.fillText(label, x, y + r * 2.65 + 15);
  }

  function renderCanvas(canvas, state, fullscreen) {
    if (!canvas) return;
    const dpr = window.devicePixelRatio || 1;
    const rect = canvas.getBoundingClientRect();
    if (rect.width < 20 || rect.height < 20) return;
    if (canvas.width !== Math.round(rect.width * dpr) || canvas.height !== Math.round(rect.height * dpr)) {
      canvas.width = Math.round(rect.width * dpr);
      canvas.height = Math.round(rect.height * dpr);
    }
    const ctx = canvas.getContext('2d');
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    const W = rect.width;
    const H = rect.height;
    const t = performance.now() / 1000;

    // Background space
    ctx.clearRect(0, 0, W, H);

    // Stars
    for (const s of stars) {
      const alpha = s.a * (0.65 + 0.35 * Math.sin(t * 2.2 * s.sp * 60 + s.x * 20));
      ctx.fillStyle = 'rgba(226, 232, 240, ' + alpha.toFixed(2) + ')';
      ctx.beginPath();
      ctx.arc(s.x * W, s.y * H, s.r, 0, Math.PI * 2);
      ctx.fill();
    }

    const cx = W * 0.5;
    const cy = H * 0.52;
    const sz = Math.min(W, H) * (fullscreen ? 0.145 : 0.175);

    // Distant planets in Fullscreen Cosmos (BTC orange central + BCH green, DGB blue, XEC teal)
    if (fullscreen) {
      drawDistantPlanet(ctx, W * 0.13, H * 0.24, 30, '#22C55E', 'BCH', 'distant fleet · green orbit', t);
      drawDistantPlanet(ctx, W * 0.86, H * 0.24, 24, '#14B8A6', 'XEC', 'distant fleet · teal orbit', t);
      drawDistantPlanet(ctx, W * 0.87, H * 0.74, 28, '#38BDF8', 'DGB', 'distant fleet · blue orbit', t);
    }

    // Orbit rings
    const rings = [
      { rx: sz * 2.35, ry: sz * 1.25, rot: -0.25, color: 'rgba(56,189,248,0.34)' },
      { rx: sz * 2.95, ry: sz * 1.55, rot: 0.22, color: 'rgba(247,147,26,0.36)' },
      { rx: sz * 3.45, ry: sz * 1.80, rot: -0.08, color: 'rgba(168,85,247,0.30)' },
    ];
    for (const r of rings) {
      ctx.save();
      ctx.translate(cx, cy);
      ctx.rotate(r.rot);
      ctx.strokeStyle = r.color;
      ctx.lineWidth = 1.1;
      ctx.beginPath();
      ctx.ellipse(0, 0, r.rx, r.ry, 0, 0, Math.PI * 2);
      ctx.stroke();
      ctx.restore();
    }

    // Central 3D Bitcoin block + force field
    drawIsoBlock(ctx, cx, cy, sz, state);

    // Orbiting miners (or graceful default ambient orbiters if 0 miners yet)
    const miners = (state.miners && state.miners.length > 0)
      ? state.miners
      : [
          { worker: 'Awaiting miners', port_name: 'Orbit', ambient: true },
          { worker: 'Spark Ready', port_name: 'Spark', ambient: true },
          { worker: 'SV2 Ready', port_name: 'SV2', ambient: true }
        ];

    miners.forEach((m, idx) => {
      const ring = rings[idx % rings.length];
      const ang = t * (0.28 + (idx % 3) * 0.09) + idx * (Math.PI * 2 / miners.length);
      const lx = Math.cos(ang) * ring.rx;
      const ly = Math.sin(ang) * ring.ry;
      const cosR = Math.cos(ring.rot), sinR = Math.sin(ring.rot);
      const x = cx + lx * cosR - ly * sinR;
      const y = cy + lx * sinR + ly * cosR;
      const col = portColor(m.port_name);

      // Glow
      ctx.fillStyle = col + '33';
      ctx.beginPath();
      ctx.arc(x, y, 13, 0, Math.PI * 2);
      ctx.fill();

      // Icon shape by port
      ctx.fillStyle = col;
      if (m.port_name === 'Orbit' || m.port_name === 'SV2') {
        // Satellite with solar panels
        ctx.fillRect(x - 11, y - 3, 7, 6);
        ctx.fillRect(x + 4, y - 3, 7, 6);
        ctx.fillStyle = '#E5E7EB';
        ctx.fillRect(x - 3, y - 4, 6, 8);
      } else if (m.port_name === 'Supernova') {
        // Comet with tail
        ctx.beginPath();
        ctx.arc(x, y, 5.5, 0, Math.PI * 2);
        ctx.fill();
      } else {
        // Asteroid / probe
        ctx.beginPath();
        ctx.arc(x, y, 5, 0, Math.PI * 2);
        ctx.fill();
      }

      if (!m.ambient && !fullscreen) {
        ctx.fillStyle = '#CBD5E1';
        ctx.font = '600 10.5px Inter, sans-serif';
        ctx.textAlign = 'center';
        ctx.fillText(m.worker, x, y + 18);
      }
    });

    // Share sparks flying inward to the block
    for (let i = sparks.length - 1; i >= 0; i--) {
      const sp = sparks[i];
      sp.t += 0.035;
      if (sp.t >= 1) {
        sparks.splice(i, 1);
        continue;
      }
      const dist = sz * 2.8 * (1 - sp.t);
      const sx = cx + Math.cos(sp.angle) * dist;
      const sy = cy + Math.sin(sp.angle) * dist * 0.55;
      ctx.fillStyle = sp.color;
      ctx.beginPath();
      ctx.arc(sx, sy, 3.5 * (1 - sp.t * 0.5), 0, Math.PI * 2);
      ctx.fill();
    }
  }

  window.HCUK_CosmosState = { height: 0, subsidy_sats: 312500000, fees_sats: 0, difficulty: 0, best_share: 0, miners: [] };

  function loop() {
    const dashCanvas = document.getElementById('dashCosmos');
    if (dashCanvas && dashCanvas.offsetParent !== null) {
      renderCanvas(dashCanvas, window.HCUK_CosmosState, false);
    }
    const fsOverlay = document.getElementById('fsOverlay');
    if (fsOverlay && fsOverlay.classList.contains('on')) {
      renderCanvas(document.getElementById('fsCosmos'), window.HCUK_CosmosState, true);
    }
    requestAnimationFrame(loop);
  }
  requestAnimationFrame(loop);
})();
