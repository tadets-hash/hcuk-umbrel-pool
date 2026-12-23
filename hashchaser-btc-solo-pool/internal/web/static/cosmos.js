// HashChaser Cosmos 3D-Isometric Block & Orbit Renderer (v1.0.0-beta.2)
(function () {
  const stars = Array.from({ length: 150 }, () => ({
    x: Math.random(),
    y: Math.random(),
    r: Math.random() * 1.35 + 0.3,
    a: Math.random() * 0.65 + 0.2,
    sp: Math.random() * 0.015 + 0.004
  }));

  // Live share-pulse beams & outer forcefield impacts
  const shareBeams = [];
  const shieldRipples = [];
  const blockCelebrations = [];
  const shieldShards = [];
  const workerPositions = new Map(); // workerName -> { x, y, nx, ny, ringIdx, ang, port }
  const hoverState = { dash: { x: -999, y: -999 }, fs: { x: -999, y: -999 } };

  let lastFrameT = performance.now() / 1000;
  let simTime = 0;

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

  function fmtHashShort(hps) {
    if (!hps || hps <= 0) return '0 H/s';
    if (hps >= 1e15) return (hps / 1e15).toFixed(2) + ' PH/s';
    if (hps >= 1e12) return (hps / 1e12).toFixed(2) + ' TH/s';
    if (hps >= 1e9) return (hps / 1e9).toFixed(1) + ' GH/s';
    if (hps >= 1e6) return (hps / 1e6).toFixed(1) + ' MH/s';
    return (hps / 1e3).toFixed(0) + ' KH/s';
  }

  function getVisuals(state) {
    const v = (state && state.visuals) || {};
    return {
      objectStyle: v.cosmos_object_style || 'auto',
      workerLabels: v.cosmos_worker_labels || 'always',
      sharePulses: v.cosmos_share_pulses !== false,
      orbitSpeed: v.cosmos_orbit_speed || 'normal',
      blockStyle: v.cosmos_block_style || 'gold'
    };
  }

  function speedMultiplier(speed) {
    switch (speed) {
      case 'still': return 0;
      case 'slow': return 0.42;
      case 'fast': return 2.15;
      default: return 1.0;
    }
  }

  // Trigger a normal accepted share beam: strikes the OUTER forcefield shield ring (never penetrates the cube!)
  window.HCUK_TriggerShareSpark = function (portName, workerName, shareDiff) {
    const visuals = getVisuals(window.HCUK_CosmosState);
    if (!visuals.sharePulses) return;
    const pos = workerName ? workerPositions.get(workerName) : null;
    shareBeams.push({
      worker: workerName || '',
      port: portName || 'Orbit',
      color: portColor(portName),
      // Store normalized offset from centre if worker position is known, else random orbit angle
      hasPos: !!pos,
      ox: pos ? pos.nx : Math.cos(Math.random() * Math.PI * 2) * 2.8,
      oy: pos ? pos.ny : Math.sin(Math.random() * Math.PI * 2) * 1.5,
      t: 0,
      impacted: false,
      diff: shareDiff || 0
    });
    if (shareBeams.length > 60) shareBeams.shift();
  };

  // Trigger Block Found celebration: winning beam shatters/drops the outer forcefield and penetrates the block cube!
  window.HCUK_TriggerBlockFound = function (payload) {
    const p = payload || {};
    const port = p.port_name || 'Orbit';
    const worker = p.finder_worker || '';
    const pos = worker ? workerPositions.get(worker) : null;
    const col = portColor(port);

    blockCelebrations.push({
      t: 0,
      duration: 6.5,
      height: p.height || (window.HCUK_CosmosState && window.HCUK_CosmosState.height) || 0,
      worker: worker || 'Winner',
      port: port,
      color: col,
      isTest: !!p.is_test,
      ox: pos ? pos.nx : -2.6,
      oy: pos ? pos.ny : -1.2,
      shattered: false
    });
  };

  function spawnShieldShatter(color) {
    const count = 18;
    for (let i = 0; i < count; i++) {
      const a0 = (i / count) * Math.PI * 2;
      const a1 = a0 + (Math.PI * 2 / count) * 0.72;
      const mid = (a0 + a1) * 0.5;
      shieldShards.push({
        a0, a1, mid,
        dist: 0,
        vel: 0.45 + Math.random() * 0.75,
        rot: 0,
        rotVel: (Math.random() - 0.5) * 2.2,
        alpha: 1.0,
        color: i % 3 === 0 ? color : '#F7931A'
      });
    }
  }

  function drawIsoBlock(ctx, cx, cy, sz, state, visuals, shieldIntegrity) {
    const h = sz * 0.56;
    const w = sz * 0.92;
    const topY = cy - sz * 0.85;
    const style = visuals.blockStyle || 'gold';
    const isHcuk = style === 'hcuk';
    const isWire = style === 'wireframe';

    const shieldR = sz * 1.48;
    const glowRGB = isHcuk ? '234, 88, 12' : '247, 147, 26';

    // Translucent BTC force field sphere + outer shield ring (fades/drops during block-found shatter!)
    if (shieldIntegrity > 0.02) {
      const grad = ctx.createRadialGradient(cx, cy, sz * 0.35, cx, cy, sz * 1.88);
      grad.addColorStop(0, 'rgba(' + glowRGB + ', ' + (0.26 * shieldIntegrity).toFixed(3) + ')');
      grad.addColorStop(0.58, 'rgba(' + glowRGB + ', ' + (0.10 * shieldIntegrity).toFixed(3) + ')');
      grad.addColorStop(1, 'rgba(' + glowRGB + ', 0)');
      ctx.fillStyle = grad;
      ctx.beginPath();
      ctx.arc(cx, cy, sz * 1.88, 0, Math.PI * 2);
      ctx.fill();

      ctx.save();
      ctx.strokeStyle = 'rgba(' + glowRGB + ', ' + (0.55 * shieldIntegrity).toFixed(3) + ')';
      ctx.lineWidth = 1.8;
      ctx.beginPath();
      ctx.arc(cx, cy, shieldR, 0, Math.PI * 2);
      ctx.stroke();

      ctx.strokeStyle = 'rgba(' + glowRGB + ', ' + (0.22 * shieldIntegrity).toFixed(3) + ')';
      ctx.lineWidth = 1;
      ctx.setLineDash([5, 6]);
      ctx.beginPath();
      ctx.arc(cx, cy, sz * 1.66, 0, Math.PI * 2);
      ctx.stroke();
      ctx.restore();
    }

    // Cube geometry
    const drawFaces = () => {
      // Top face
      ctx.beginPath();
      ctx.moveTo(cx, topY);
      ctx.lineTo(cx + w, topY + h);
      ctx.lineTo(cx, topY + h * 2);
      ctx.lineTo(cx - w, topY + h);
      ctx.closePath();
      if (isWire) {
        ctx.fillStyle = 'rgba(247, 147, 26, 0.14)';
        ctx.fill();
        ctx.strokeStyle = '#FDBA4D';
        ctx.lineWidth = 1.8;
        ctx.stroke();
      } else {
        const gTop = ctx.createLinearGradient(cx - w, topY, cx + w, topY + h * 2);
        gTop.addColorStop(0, isHcuk ? '#FB923C' : '#FDBA4D');
        gTop.addColorStop(1, isHcuk ? '#EA580C' : '#F59E0B');
        ctx.fillStyle = gTop;
        ctx.fill();
      }

      // Left face
      ctx.beginPath();
      ctx.moveTo(cx - w, topY + h);
      ctx.lineTo(cx, topY + h * 2);
      ctx.lineTo(cx, topY + h * 2 + sz * 1.05);
      ctx.lineTo(cx - w, topY + h + sz * 1.05);
      ctx.closePath();
      if (isWire) {
        ctx.fillStyle = 'rgba(247, 147, 26, 0.08)';
        ctx.fill();
        ctx.strokeStyle = '#F7931A';
        ctx.lineWidth = 1.6;
        ctx.stroke();
      } else {
        ctx.fillStyle = isHcuk ? '#C2410C' : '#F7931A';
        ctx.fill();
      }

      // Right face
      ctx.beginPath();
      ctx.moveTo(cx + w, topY + h);
      ctx.lineTo(cx, topY + h * 2);
      ctx.lineTo(cx, topY + h * 2 + sz * 1.05);
      ctx.lineTo(cx + w, topY + h + sz * 1.05);
      ctx.closePath();
      if (isWire) {
        ctx.fillStyle = 'rgba(194, 100, 8, 0.06)';
        ctx.fill();
        ctx.strokeStyle = '#EA580C';
        ctx.lineWidth = 1.6;
        ctx.stroke();
      } else {
        ctx.fillStyle = isHcuk ? '#7C2D12' : '#C26408';
        ctx.fill();
      }
    };
    drawFaces();

    // Block face labels
    const heightStr = state.height ? Number(state.height).toLocaleString() : 'SYNCING';
    const subsidyStr = ((state.subsidy_sats || 312500000) / 1e8).toFixed(3) + ' BTC';
    const feesStr = ((state.fees_sats || 0) / 1e8).toFixed(4) + ' BTC';
    const diffStr = fmtDiff(state.difficulty || 0);
    const bestStr = fmtDiff(state.best_share || 0);

    const topTxtCol = isWire ? '#FEF3C7' : '#0B0F18';
    const leftTxtCol = isWire ? '#FDBA4D' : '#0B0F18';

    // Top text
    ctx.fillStyle = topTxtCol;
    ctx.textAlign = 'center';
    ctx.font = '700 ' + Math.round(sz * 0.14) + 'px Inter, sans-serif';
    ctx.fillText('BLOCK HEIGHT', cx, topY + h * 0.85);
    ctx.font = '700 ' + Math.round(sz * 0.27) + 'px Orb, sans-serif';
    ctx.fillText(heightStr, cx, topY + h * 1.28);

    // Left text (skewed)
    ctx.save();
    ctx.translate(cx - w * 0.5, topY + h * 1.52 + sz * 0.48);
    ctx.transform(1, 0.55, 0, 1, 0, 0);
    ctx.fillStyle = leftTxtCol;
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

  function drawMinerObject(ctx, x, y, col, style, portName, ang) {
    let shape = style;
    if (shape === 'auto') {
      if (portName === 'Orbit' || portName === 'SV2') shape = 'satellites';
      else if (portName === 'Supernova') shape = 'comets';
      else if (portName === 'Spark') shape = 'asteroids';
      else shape = 'satellites';
    }

    // Soft halo
    ctx.fillStyle = col + '2E';
    ctx.beginPath();
    ctx.arc(x, y, 13, 0, Math.PI * 2);
    ctx.fill();

    ctx.save();
    ctx.translate(x, y);
    if (shape === 'satellites') {
      ctx.fillStyle = col;
      ctx.fillRect(-11, -3, 7, 6);
      ctx.fillRect(4, -3, 7, 6);
      ctx.fillStyle = '#E5E7EB';
      ctx.fillRect(-3, -4, 6, 8);
    } else if (shape === 'asteroids') {
      ctx.rotate(ang * 0.7);
      ctx.fillStyle = col;
      ctx.beginPath();
      ctx.moveTo(6, -1);
      ctx.lineTo(3, 5);
      ctx.lineTo(-4, 6);
      ctx.lineTo(-6, 0);
      ctx.lineTo(-3, -6);
      ctx.lineTo(4, -5);
      ctx.closePath();
      ctx.fill();
      ctx.strokeStyle = '#FFFFFF55';
      ctx.lineWidth = 1;
      ctx.stroke();
    } else if (shape === 'comets') {
      const tailAng = ang + Math.PI * 0.5;
      const tx = Math.cos(tailAng) * 18;
      const ty = Math.sin(tailAng) * 10;
      const cg = ctx.createLinearGradient(0, 0, tx, ty);
      cg.addColorStop(0, col);
      cg.addColorStop(1, col + '00');
      ctx.strokeStyle = cg;
      ctx.lineWidth = 4;
      ctx.lineCap = 'round';
      ctx.beginPath();
      ctx.moveTo(0, 0);
      ctx.lineTo(tx, ty);
      ctx.stroke();
      ctx.fillStyle = '#FFFFFF';
      ctx.beginPath();
      ctx.arc(0, 0, 4.5, 0, Math.PI * 2);
      ctx.fill();
    } else if (shape === 'rings') {
      ctx.strokeStyle = col;
      ctx.lineWidth = 2.2;
      ctx.beginPath();
      ctx.arc(0, 0, 6, 0, Math.PI * 2);
      ctx.stroke();
      ctx.fillStyle = '#FFFFFF';
      ctx.beginPath();
      ctx.arc(0, 0, 2, 0, Math.PI * 2);
      ctx.fill();
    } else {
      // 'dots'
      ctx.fillStyle = col;
      ctx.beginPath();
      ctx.arc(0, 0, 5.2, 0, Math.PI * 2);
      ctx.fill();
      ctx.fillStyle = '#FFFFFFBB';
      ctx.beginPath();
      ctx.arc(-1.5, -1.5, 1.8, 0, Math.PI * 2);
      ctx.fill();
    }
    ctx.restore();
  }

  function renderCanvas(canvas, state, fullscreen, dt) {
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
    const nowT = performance.now() / 1000;
    const visuals = getVisuals(state);

    ctx.clearRect(0, 0, W, H);

    // Stars
    for (const s of stars) {
      const alpha = s.a * (0.65 + 0.35 * Math.sin(nowT * 2.2 * s.sp * 60 + s.x * 20));
      ctx.fillStyle = 'rgba(226, 232, 240, ' + alpha.toFixed(2) + ')';
      ctx.beginPath();
      ctx.arc(s.x * W, s.y * H, s.r, 0, Math.PI * 2);
      ctx.fill();
    }

    const cx = W * 0.5;
    const cy = H * 0.52;
    const sz = Math.min(W, H) * (fullscreen ? 0.15 : 0.175);
    const shieldR = sz * 1.48;

    // Determine shield integrity (drops to 0 when block found shatters the forcefield, then recharges!)
    let shieldIntegrity = 1.0;
    for (const cel of blockCelebrations) {
      if (cel.t >= 0.45 && cel.t < 4.5) {
        shieldIntegrity = 0;
      } else if (cel.t >= 4.5 && cel.t < cel.duration) {
        shieldIntegrity = Math.min(shieldIntegrity, (cel.t - 4.5) / (cel.duration - 4.5));
      }
    }

    // Orbit rings
    const rings = [
      { rx: sz * 2.35, ry: sz * 1.25, rot: -0.25, color: 'rgba(56,189,248,0.30)' },
      { rx: sz * 2.95, ry: sz * 1.55, rot: 0.22, color: 'rgba(247,147,26,0.34)' },
      { rx: sz * 3.48, ry: sz * 1.82, rot: -0.08, color: 'rgba(168,85,247,0.28)' },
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
    drawIsoBlock(ctx, cx, cy, sz, state, visuals, shieldIntegrity);

    // Draw outer shield impact ripples (port-coloured glowing arcs on the outer forcefield ring!)
    for (let i = shieldRipples.length - 1; i >= 0; i--) {
      const rp = shieldRipples[i];
      rp.t += dt * 1.55;
      if (rp.t >= 1) {
        shieldRipples.splice(i, 1);
        continue;
      }
      const alpha = (1 - rp.t);
      const spread = 0.14 + rp.t * 0.62;
      const ix = cx + Math.cos(rp.angle) * shieldR;
      const iy = cy + Math.sin(rp.angle) * shieldR;

      // Glowing arc rippling along the shield ring
      ctx.save();
      ctx.strokeStyle = rp.color;
      ctx.globalAlpha = alpha * 0.92;
      ctx.lineWidth = 3.2 * (1 - rp.t * 0.5);
      ctx.beginPath();
      ctx.arc(cx, cy, shieldR, rp.angle - spread, rp.angle + spread);
      ctx.stroke();

      // Secondary outer ripple halo on the shield surface
      ctx.globalAlpha = alpha * 0.55;
      ctx.lineWidth = 1.6;
      ctx.beginPath();
      ctx.arc(ix, iy, 5 + rp.t * 22, 0, Math.PI * 2);
      ctx.stroke();

      // Bright impact flare right on the shield edge
      const ig = ctx.createRadialGradient(ix, iy, 1, ix, iy, 14 * (1 - rp.t * 0.4));
      ig.addColorStop(0, '#FFFFFF');
      ig.addColorStop(0.35, rp.color);
      ig.addColorStop(1, 'rgba(0,0,0,0)');
      ctx.globalAlpha = alpha * 0.95;
      ctx.fillStyle = ig;
      ctx.beginPath();
      ctx.arc(ix, iy, 14 * (1 - rp.t * 0.4), 0, Math.PI * 2);
      ctx.fill();
      ctx.restore();
    }

    // Draw shattered forcefield shards during block-found celebration
    for (let i = shieldShards.length - 1; i >= 0; i--) {
      const sh = shieldShards[i];
      sh.dist += sh.vel * sz * dt;
      sh.rot += sh.rotVel * dt;
      sh.alpha -= dt * 0.55;
      if (sh.alpha <= 0) {
        shieldShards.splice(i, 1);
        continue;
      }
      ctx.save();
      ctx.translate(cx + Math.cos(sh.mid) * sh.dist, cy + Math.sin(sh.mid) * sh.dist);
      ctx.rotate(sh.rot);
      ctx.strokeStyle = sh.color;
      ctx.globalAlpha = Math.max(0, sh.alpha);
      ctx.lineWidth = 2.6;
      ctx.beginPath();
      ctx.arc(0, 0, shieldR, sh.a0, sh.a1);
      ctx.stroke();
      ctx.restore();
    }

    // Orbiting miners (or graceful default ambient orbiters if 0 miners yet)
    const miners = (state.miners && state.miners.length > 0)
      ? state.miners
      : [
          { worker: 'Awaiting miners', port_name: 'Orbit', ambient: true },
          { worker: 'Spark Ready', port_name: 'Spark', ambient: true },
          { worker: 'SV2 Ready', port_name: 'SV2', ambient: true }
        ];

    const fsOverlay = document.getElementById('fsOverlay');
    const isPure = fullscreen && fsOverlay && fsOverlay.classList.contains('pure');
    const fsLabelsOff = fullscreen && fsOverlay && fsOverlay.classList.contains('no-labels');
    const ptr = fullscreen ? hoverState.fs : hoverState.dash;

    miners.forEach((m, idx) => {
      const ring = rings[idx % rings.length];
      const ang = simTime * (0.28 + (idx % 3) * 0.09) + idx * (Math.PI * 2 / miners.length);
      const lx = Math.cos(ang) * ring.rx;
      const ly = Math.sin(ang) * ring.ry;
      const cosR = Math.cos(ring.rot), sinR = Math.sin(ring.rot);
      const x = cx + lx * cosR - ly * sinR;
      const y = cy + lx * sinR + ly * cosR;
      const col = portColor(m.port_name);

      if (!m.ambient && m.worker) {
        workerPositions.set(m.worker, {
          x, y,
          nx: (x - cx) / sz,
          ny: (y - cy) / sz,
          ringIdx: idx % rings.length,
          ang,
          port: m.port_name
        });
      }

      drawMinerObject(ctx, x, y, col, visuals.objectStyle, m.port_name, ang);

      // Worker labels (respecting Pure Space, Fullscreen Labels toggle, and Settings: always / hover / off)
      if (!m.ambient && !isPure && !fsLabelsOff) {
        const distPtr = Math.hypot(ptr.x - x, ptr.y - y);
        const hovered = distPtr < 28;
        const showLabel = visuals.workerLabels === 'always' || (visuals.workerLabels === 'hover' && hovered);
        if (showLabel) {
          ctx.textAlign = 'center';
          ctx.fillStyle = hovered ? '#FFFFFF' : '#E2E8F0';
          ctx.font = (fullscreen ? '700 12px' : '600 10.5px') + ' Inter, sans-serif';
          ctx.fillText(m.worker, x, y + (fullscreen ? 21 : 18));
          if (fullscreen && m.hashrate_hps > 0) {
            ctx.fillStyle = col;
            ctx.font = '600 10.5px "JetBrains Mono", monospace';
            ctx.fillText(fmtHashShort(m.hashrate_hps), x, y + 34);
          }
        }
      }
    });

    // Normal share-pulse beams: fly from worker to the OUTER forcefield ring (r = shieldR), NEVER into the cube!
    for (let i = shareBeams.length - 1; i >= 0; i--) {
      const bm = shareBeams[i];
      bm.t += dt * 2.15;
      if (bm.t >= 1) {
        shareBeams.splice(i, 1);
        continue;
      }
      // Re-anchor to live worker position if available
      const livePos = bm.worker ? workerPositions.get(bm.worker) : null;
      const sx0 = cx + (livePos ? livePos.nx : bm.ox) * sz;
      const sy0 = cy + (livePos ? livePos.ny : bm.oy) * sz;
      const angleToCenter = Math.atan2(sy0 - cy, sx0 - cx);
      // Target point sits squarely ON the outer forcefield shield ring!
      const tx = cx + Math.cos(angleToCenter) * shieldR;
      const ty = cy + Math.sin(angleToCenter) * shieldR;

      // Head travels from worker (0) -> outer shield (0.85), then triggers shield ripple!
      const prog = Math.min(1, bm.t / 0.85);
      const tailProg = Math.max(0, prog - 0.32);
      const hx = sx0 + (tx - sx0) * prog;
      const hy = sy0 + (ty - sy0) * prog;
      const bx = sx0 + (tx - sx0) * tailProg;
      const by = sy0 + (ty - sy0) * tailProg;

      if (prog >= 1 && !bm.impacted) {
        bm.impacted = true;
        shieldRipples.push({ angle: angleToCenter, color: bm.color, t: 0 });
      }

      if (prog < 1) {
        ctx.save();
        const lg = ctx.createLinearGradient(bx, by, hx, hy);
        lg.addColorStop(0, bm.color + '00');
        lg.addColorStop(0.65, bm.color);
        lg.addColorStop(1, '#FFFFFF');
        ctx.strokeStyle = lg;
        ctx.lineWidth = 2.6;
        ctx.lineCap = 'round';
        ctx.beginPath();
        ctx.moveTo(bx, by);
        ctx.lineTo(hx, hy);
        ctx.stroke();

        ctx.fillStyle = '#FFFFFF';
        ctx.beginPath();
        ctx.arc(hx, hy, 2.8, 0, Math.PI * 2);
        ctx.fill();
        ctx.restore();
      }
    }

    // Block Found Celebrations: winning beam shatters shield & penetrates straight into the centre block cube!
    for (let i = blockCelebrations.length - 1; i >= 0; i--) {
      const cel = blockCelebrations[i];
      cel.t += dt;
      if (cel.t >= cel.duration) {
        blockCelebrations.splice(i, 1);
        continue;
      }
      const sx0 = cx + cel.ox * sz;
      const sy0 = cy + cel.oy * sz;
      const ang = Math.atan2(sy0 - cy, sx0 - cx);

      // Phase 1 (0 -> 0.45s): heavy winning beam strikes shield -> shatters it!
      // Phase 2 (0.45 -> 0.9s): winning beam breaks right through into the centre cube (cx, cy)!
      if (cel.t < 1.1) {
        const p = Math.min(1, cel.t / 0.85);
        const hx = sx0 + (cx - sx0) * p;
        const hy = sy0 + (cy - sy0) * p;
        if (cel.t >= 0.45 && !cel.shattered) {
          cel.shattered = true;
          spawnShieldShatter(cel.color);
          shieldRipples.push({ angle: ang, color: '#FEF08A', t: 0 });
        }
        ctx.save();
        const lg = ctx.createLinearGradient(sx0, sy0, hx, hy);
        lg.addColorStop(0, cel.color + '00');
        lg.addColorStop(0.5, cel.color);
        lg.addColorStop(1, '#FEF08A');
        ctx.strokeStyle = lg;
        ctx.lineWidth = 5;
        ctx.lineCap = 'round';
        ctx.beginPath();
        ctx.moveTo(sx0, sy0);
        ctx.lineTo(hx, hy);
        ctx.stroke();
        ctx.restore();
      }

      // Golden shockwave rings expanding from the block cube after impact
      if (cel.t >= 0.65) {
        const waveT = (cel.t - 0.65) / 2.2;
        if (waveT < 1) {
          ctx.save();
          ctx.strokeStyle = '#FEF08A';
          ctx.globalAlpha = (1 - waveT) * 0.9;
          ctx.lineWidth = 4 * (1 - waveT);
          ctx.beginPath();
          ctx.arc(cx, cy, sz * (0.6 + waveT * 3.2), 0, Math.PI * 2);
          ctx.stroke();
          ctx.restore();
        }
        // Celebratory banner above cube
        if (!isPure) {
          const fade = cel.t > cel.duration - 1.2 ? (cel.duration - cel.t) / 1.2 : 1;
          ctx.save();
          ctx.globalAlpha = Math.max(0, Math.min(1, fade));
          ctx.textAlign = 'center';
          ctx.fillStyle = '#FEF08A';
          ctx.font = '700 ' + Math.round(sz * 0.24) + 'px Orb, sans-serif';
          const title = (cel.isTest ? '[TEST] ' : '') + 'BLOCK FOUND!';
          ctx.fillText(title, cx, cy - sz * 1.95);
          ctx.fillStyle = '#F8FAFC';
          ctx.font = '600 ' + Math.round(sz * 0.14) + 'px Inter, sans-serif';
          ctx.fillText('#' + Number(cel.height).toLocaleString() + ' · Found by ' + cel.worker + ' (' + cel.port + ')', cx, cy - sz * 1.65);
          ctx.restore();
        }
      }
    }
  }

  window.HCUK_CosmosState = {
    height: 0,
    subsidy_sats: 312500000,
    fees_sats: 0,
    difficulty: 0,
    best_share: 0,
    miners: [],
    visuals: {
      cosmos_object_style: 'auto',
      cosmos_worker_labels: 'always',
      cosmos_share_pulses: true,
      cosmos_orbit_speed: 'normal',
      cosmos_block_style: 'gold'
    }
  };

  function bindHover(id, key) {
    const el = document.getElementById(id);
    if (!el) return;
    el.addEventListener('mousemove', (e) => {
      const r = el.getBoundingClientRect();
      hoverState[key].x = e.clientX - r.left;
      hoverState[key].y = e.clientY - r.top;
    });
    el.addEventListener('mouseleave', () => {
      hoverState[key].x = -999;
      hoverState[key].y = -999;
    });
  }
  window.addEventListener('DOMContentLoaded', () => {
    bindHover('dashCosmos', 'dash');
    bindHover('fsCosmos', 'fs');
  });

  function loop() {
    const nowT = performance.now() / 1000;
    const dt = Math.min(0.05, Math.max(0.001, nowT - lastFrameT));
    lastFrameT = nowT;
    const visuals = getVisuals(window.HCUK_CosmosState);
    simTime += dt * speedMultiplier(visuals.orbitSpeed);

    const dashCanvas = document.getElementById('dashCosmos');
    if (dashCanvas && dashCanvas.offsetParent !== null) {
      renderCanvas(dashCanvas, window.HCUK_CosmosState, false, dt);
    }
    const fsOverlay = document.getElementById('fsOverlay');
    if (fsOverlay && fsOverlay.classList.contains('on')) {
      renderCanvas(document.getElementById('fsCosmos'), window.HCUK_CosmosState, true, dt);
    }
    requestAnimationFrame(loop);
  }
  requestAnimationFrame(loop);
})();
