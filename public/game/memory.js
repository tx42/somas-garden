// Reading the empathy agent's private memory. The bank is packed little-endian
// float32 (base64 in JSON) and mirrors encodeEntries in empathy-agent/mem.go.
// Nothing here mutates the simulation: it only decodes and reproduces the
// state-similarity retrieval used for the lookahead's root neighbours.

export const PHASE_NAMES = {
  0: "Placement",
  1: "Ranking",
  2: "Harvest",
  3: "Motions",
  4: "Voting",
  5: "Exchange",
  6: "Supper",
};

export function phaseName(code) {
  return PHASE_NAMES[code] || `Phase ${code}`;
}

const DEFAULT_RETRIEVAL = {
  kernel: "cosine",
  h: 1,
  kRoot: 20,
  probMode: "softmax",
  tau: 0.2,
  memMode: "local",
  ha: 0.15,
};

const AUX = 10;

/**
 * Decodes {c, b} into {core, entries, pending}. `entries` is the committed
 * bank; `pending` is today's queue (`core.pe`), which joins the bank at close.
 * Returns null for any other memory shape.
 */
export function decodeMemory(raw) {
  if (!raw || typeof raw !== "object") return null;
  const core = raw.c;
  if (!core || typeof core !== "object" || !Number.isInteger(core.v)) return null;
  const entries = decodeBank(raw.b);
  const pending = decodeBank(core.pe);
  for (let i = 0; i < pending.length; i++) {
    pending[i].index = entries.length + i;
    pending[i].pending = true;
  }
  return { core, entries, pending };
}

function base64Floats(value) {
  if (typeof value !== "string" || !value) return new Float32Array(0);
  try {
    const binary = atob(value);
    const bytes = new Uint8Array(binary.length);
    for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
    const view = new DataView(bytes.buffer);
    const out = new Float32Array(Math.floor(bytes.length / 4));
    for (let i = 0; i < out.length; i++) out[i] = view.getFloat32(i * 4, true);
    return out;
  } catch {
    return new Float32Array(0);
  }
}

function decodeBank(value) {
  const f = base64Floats(value);
  const n = f.length;
  const entries = [];
  let i = 0;
  const take = (k) => {
    if (i + k > n) {
      i = n;
      return null;
    }
    const out = f.subarray(i, i + k);
    i += k;
    return out;
  };
  while (i < n) {
    const h = take(6);
    if (!h) break;
    const entry = {
      index: entries.length,
      ph: h[0] | 0,
      day: h[1] | 0,
      mo: h[2] | 0,
      w: h[3],
      nx: h[4] | 0,
      hasG: h[5] !== 0,
      g: take(4) || new Float32Array(4),
      cum: take(4) || new Float32Array(4),
      aux: take(AUX) || new Float32Array(AUX),
      p: take(4) || new Float32Array(4),
    };
    const vectors = [];
    for (let k = 0; k < 3; k++) {
      const len = take(1);
      if (!len) break;
      vectors.push(take(len[0] | 0) || new Float32Array(0));
    }
    entry.x = vectors[0] || new Float32Array(0);
    entry.a = vectors[1] || new Float32Array(0);
    entry.o = vectors[2] || new Float32Array(0);
    entry.isCluster = entry.mo === -1;
    entries.push(entry);
  }
  return entries;
}

/** Absolute day of a normal entry; null for a cluster centre. */
export function absoluteDay(entry) {
  if (entry.mo < 1) return null;
  return entry.day;
}

/** Mean/sd of each state feature over one phase, floored at 0.05 like zFor. */
export function zStats(entries, ph) {
  let mu = null;
  let sd = null;
  let n = 0;
  for (const e of entries) {
    if (e.ph !== ph) continue;
    if (!mu) {
      mu = new Float64Array(e.x.length);
      sd = new Float64Array(e.x.length);
    }
    if (e.x.length !== mu.length) continue;
    n++;
    for (let k = 0; k < e.x.length; k++) {
      mu[k] += e.x[k];
      sd[k] += e.x[k] * e.x[k];
    }
  }
  if (!n) return null;
  for (let k = 0; k < mu.length; k++) {
    mu[k] /= n;
    sd[k] = Math.sqrt(Math.max(0, sd[k] / n - mu[k] * mu[k]));
    if (sd[k] < 0.05) sd[k] = 0.05;
  }
  return { mu, sd };
}

export function simState(x, y, z, kernel = "cosine", h = 1) {
  if (!z || x.length !== y.length || x.length !== z.mu.length) return 0;
  let dot = 0;
  let nx = 0;
  let ny = 0;
  let d2 = 0;
  for (let k = 0; k < x.length; k++) {
    const a = (x[k] - z.mu[k]) / z.sd[k];
    const b = (y[k] - z.mu[k]) / z.sd[k];
    dot += a * b;
    nx += a * a;
    ny += b * b;
    d2 += (a - b) * (a - b);
  }
  if (kernel === "rbf") return Math.exp(-d2 / (2 * h * h * Math.max(1, x.length)));
  if (nx === 0 || ny === 0) return 0;
  return dot / Math.sqrt(nx * ny);
}

/** 1 − RMS distance between two action vectors already scaled to about [0, 1]. */
export function simAction(a, b) {
  if (!a || !b || a.length !== b.length || !a.length) return 0;
  let d = 0;
  for (let k = 0; k < a.length; k++) d += (a[k] - b[k]) * (a[k] - b[k]);
  return Math.max(0, 1 - Math.sqrt(d / a.length));
}

/** Options the agent draws from its personality and the built-in defaults. */
export function retrievalOptions(core) {
  const number = (value, fallback) => (Number.isFinite(value) ? value : fallback);
  return {
    ...DEFAULT_RETRIEVAL,
    gamma: Math.max(1, number(core?.p?.ga, 3)),
    depth: Math.max(1, number(core?.p?.l, 2)),
  };
}

/**
 * The root state-only retrieval for one decision. `pool` should already be
 * limited to memories available before that decision (and the same phase).
 * Returns neighbours sorted by state similarity, with branch probabilities and
 * the local action-weighted share that actually feeds f_mem.
 */
export function retrieve(pool, entry, options = {}) {
  const opts = { ...DEFAULT_RETRIEVAL, ...options };
  const z = zStats(pool, entry.ph);
  if (!z) return [];
  const hits = [];
  for (const other of pool) {
    if (other.ph !== entry.ph || other.index === entry.index) continue;
    const sim = simState(entry.x, other.x, z, opts.kernel, opts.h);
    hits.push({ entry: other, sim });
  }
  hits.sort((a, b) => b.sim - a.sim);
  const root = hits.slice(0, Math.max(1, opts.kRoot, opts.gamma || 1));
  let total = 0;
  for (const h of root) {
    h.p =
      opts.probMode === "normalised"
        ? h.entry.w * Math.max(0, h.sim)
        : h.entry.w * Math.exp(h.sim / Math.max(1e-6, opts.tau));
    total += h.p;
  }
  for (const h of root) h.p = total > 0 ? h.p / total : 0;
  let local = 0;
  for (const h of root) {
    const d = 1 - simAction(entry.a, h.entry.a);
    h.actionSim = simAction(entry.a, h.entry.a);
    h.local =
      opts.memMode === "local" ? h.p * Math.exp(-(d * d) / (2 * opts.ha * opts.ha)) : h.p;
    local += h.local;
  }
  for (const h of root) h.local = local > 0 ? h.local / local : 0;
  return root;
}

/**
 * Per-phase accuracy weight wAcc and prediction errors from core.ac.
 * wAcc = MSE_model / (MSE_model + MSE_memory) · n / (n + N0).
 */
export function accuracySummary(core, n0 = 50) {
  const ac = Array.isArray(core?.ac) ? core.ac : [];
  return ac.map((a, ph) => {
    const n = Number(a?.[0] || 0);
    const mod = n ? Number(a[3] || 0) / n : 0;
    const mem = n ? Number(a[4] || 0) / n : 0;
    const acc = n ? (mod / Math.max(1e-9, mod + mem)) * (n / (n + n0)) : 0;
    return { ph, n, mod, mem, acc };
  });
}

/** The weighted return the agent actually received for a scored memory. */
export function actualReturn(entry, personality) {
  if (!entry.hasG) return null;
  const gf = personality?.gf ?? 1;
  const gm = personality?.gm ?? 1;
  return gf * entry.g[0] + gm * entry.g[1];
}
