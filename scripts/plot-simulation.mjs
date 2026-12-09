import { readdir, readFile, writeFile } from "node:fs/promises";
import { basename, dirname, join, resolve } from "node:path";

function parseCsv(text, label) {
  const rows = [];
  let row = [];
  let field = "";
  let quoted = false;

  for (let i = 0; i < text.length; i++) {
    const char = text[i];
    if (quoted) {
      if (char === '"' && text[i + 1] === '"') {
        field += '"';
        i++;
      } else if (char === '"') {
        quoted = false;
      } else {
        field += char;
      }
    } else if (char === '"' && field.length === 0) {
      quoted = true;
    } else if (char === ",") {
      row.push(field);
      field = "";
    } else if (char === "\n" || char === "\r") {
      row.push(field);
      if (row.some((cell) => cell !== "")) rows.push(row);
      row = [];
      field = "";
      if (char === "\r" && text[i + 1] === "\n") i++;
    } else {
      field += char;
    }
  }
  if (quoted) throw new Error(`${label}: unterminated quoted CSV field`);
  if (field !== "" || row.length) {
    row.push(field);
    if (row.some((cell) => cell !== "")) rows.push(row);
  }
  if (!rows.length) throw new Error(`${label}: CSV is empty`);

  const headers = rows
    .shift()
    .map((header, i) => (i === 0 ? header.replace(/^\uFEFF/, "") : header).trim());
  const records = rows.map((cells, rowIndex) => {
    if (cells.length !== headers.length) {
      throw new Error(
        `${label}: row ${rowIndex + 2} has ${cells.length} cells; expected ${headers.length}`,
      );
    }
    return Object.fromEntries(headers.map((header, i) => [header, cells[i]]));
  });
  return { headers, records };
}

const plotPalette = [
  "#3977a8",
  "#de7b24",
  "#438b5a",
  "#ce4f55",
  "#398f91",
  "#9a62a1",
  "#8b6d3f",
  "#687685",
];
const markerColors = {
  government: "#7546b8",
  blight: "#d34f43",
  failure: "#242424",
  month: "#64748b",
  death: "#202a33",
};

function parseArgs(args) {
  const options = {};
  for (let i = 0; i < args.length; i++) {
    if (args[i] === "--help" || args[i] === "-h") {
      options.help = true;
      continue;
    }
    if (
      ![
        "--dir",
        "--run",
        "--teams",
        "--plots",
        "--amoeboids",
        "--replay",
        "--out",
      ].includes(args[i])
    ) {
      throw new Error(`Unknown option: ${args[i]}`);
    }
    const option = args[i];
    const value = args[++i];
    if (!value || value.startsWith("--")) {
      throw new Error(`Expected a value after ${option}`);
    }
    options[option.slice(2)] = value;
  }
  return options;
}

function usage() {
  return [
    "Create a standalone HTML dashboard from a simulation's CSV exports and replay.",
    "",
    "Usage:",
    "  node scripts/plot-simulation.mjs --dir <folder> --run <run-id> [--replay <file.json>] [--out <charts.html>]",
    "  node scripts/plot-simulation.mjs --teams <file.csv> --plots <file.csv> --amoeboids <file.csv> --replay <file.json> [--run <run-id>] [--out <charts.html>]",
    "",
    "Use --dir and --run for conventionally named exports, or pass the exact file paths.",
    "CSV paths must use the exported teams-by-day, plots-by-day, and amoeboids-by-month formats.",
    "The replay JSON is required for per-resident Gini, office ownership and sanctions.",
    "With --dir and --run, one matching amoeboids-<run-id>*.json file is selected automatically.",
  ].join("\n");
}

function inferRunId(teamsPath) {
  return basename(teamsPath).match(/^amoeboids-(.+)-teams-by-day\.csv$/)?.[1];
}

function requireColumns(csv, columns, label) {
  const missing = columns.filter((column) => !csv.headers.includes(column));
  if (missing.length) {
    throw new Error(`${label}: missing required columns: ${missing.join(", ")}`);
  }
}

function number(row, key) {
  const value = row[key]?.trim();
  if (value === undefined || value === "") return 0;
  const parsed = Number(value);
  if (!Number.isFinite(parsed)) {
    throw new Error(`Expected a number in column "${key}", got "${value}"`);
  }
  return parsed;
}

function escapeHtml(value) {
  return String(value)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

function fmt(value, digits = 0) {
  return Number(value || 0).toLocaleString("en-US", {
    maximumFractionDigits: digits,
  });
}

function niceMax(value) {
  if (value <= 0) return 1;
  const magnitude = 10 ** Math.floor(Math.log10(value));
  return Math.ceil(value / magnitude) * magnitude;
}

function gini(values) {
  if (!values.length) return null;
  const sorted = values.map((value) => Math.max(0, value)).sort((a, b) => a - b);
  const total = sorted.reduce((sum, value) => sum + value, 0);
  if (total === 0) return 0;
  const weighted = sorted.reduce(
    (sum, value, i) => sum + (2 * (i + 1) - sorted.length - 1) * value,
    0,
  );
  return weighted / (sorted.length * total);
}

function svgText(x, y, text, attrs = "") {
  return `<text x="${x}" y="${y}" ${attrs}>${escapeHtml(text)}</text>`;
}

function chartFrame({ days, height = 300, rightAxis = false }) {
  const margin = { top: 24, right: rightAxis ? 64 : 20, bottom: 44, left: 62 };
  const plotWidth = Math.max(820, days.length * 15);
  const width = margin.left + plotWidth + margin.right;
  const plotHeight = height - margin.top - margin.bottom;
  const x = (index) => margin.left + (index + 0.5) * (plotWidth / days.length);
  const y = (value, max) => margin.top + plotHeight * (1 - value / max);
  const step = plotWidth / days.length;
  const parts = [];

  for (let tick = 0; tick <= 4; tick++) {
    const value = tick / 4;
    const py = margin.top + plotHeight * (1 - value);
    parts.push(
      `<line x1="${margin.left}" y1="${py}" x2="${margin.left + plotWidth}" y2="${py}" class="grid"/>`,
    );
  }
  const stride = days.length > 50 ? 5 : days.length > 24 ? 3 : 1;
  days.forEach((day, i) => {
    if (i % stride !== 0 && day.day !== 1) return;
    const px = x(i);
    parts.push(
      `<line x1="${px}" y1="${margin.top + plotHeight}" x2="${px}" y2="${margin.top + plotHeight + 5}" class="axis"/>`,
      svgText(
        px,
        height - 15,
        `${day.month}/${day.day}`,
        'class="tick" text-anchor="middle"',
      ),
    );
  });
  parts.push(
    `<line x1="${margin.left}" y1="${margin.top + plotHeight}" x2="${margin.left + plotWidth}" y2="${margin.top + plotHeight}" class="axis"/>`,
  );
  return {
    body: parts.join(""),
    height,
    margin,
    plotHeight,
    plotWidth,
    step,
    width,
    x,
    y,
  };
}

function yAxisLabels(frame, max, right = false, digits = 0) {
  const { height, margin, plotHeight } = frame;
  const x = right ? margin.left + frame.plotWidth + 10 : margin.left - 10;
  const anchor = right ? "start" : "end";
  return Array.from({ length: 5 }, (_, i) => {
    const ratio = i / 4;
    const y = margin.top + plotHeight * ratio + 4;
    return svgText(
      x,
      y,
      fmt(max * (1 - ratio), digits),
      `class="tick" text-anchor="${anchor}"`,
    );
  }).join("");
}

function wrapSvg(frame, label, content) {
  return `<svg class="chart-svg" role="img" aria-label="${escapeHtml(label)}" viewBox="0 0 ${frame.width} ${frame.height}" width="${frame.width}" height="${frame.height}">${frame.body}${content}</svg>`;
}

function legend(items) {
  return `<div class="legend">${items
    .map(
      ({ color, label, name, dashed = false, icon }) =>
        `<span>${icon ? `<b class="legend-icon">${escapeHtml(icon)}</b>` : `<i class="${dashed ? "dash" : ""}" style="--swatch:${escapeHtml(color)}"></i>`}${escapeHtml(label || name || "")}</span>`,
    )
    .join("")}</div>`;
}

function stackedBars(days, series, options = {}) {
  const frame = chartFrame({ days, rightAxis: Boolean(options.secondary) });
  const totals = days.map((_, i) =>
    series.reduce((sum, item) => sum + item.values[i], 0),
  );
  const max = niceMax(Math.max(0, ...totals));
  const secondaryMax = options.secondary
    ? niceMax(Math.max(0, ...options.secondary.values))
    : 0;
  const baseline = frame.margin.top + frame.plotHeight;
  const barWidth = Math.max(2, Math.min(13, frame.step * 0.68));
  const parts = [
    yAxisLabels(frame, max),
    options.secondary ? yAxisLabels(frame, secondaryMax, true) : "",
  ];

  if (options.markers) {
    days.forEach((day, i) => {
      const monthChange = (options.markers.get(day.absoluteDay) || []).find(
        (marker) => marker.type === "month",
      );
      if (!monthChange) return;
      const x = frame.x(i) - frame.step / 2;
      parts.push(
        `<rect x="${x}" y="${frame.margin.top}" width="${frame.step}" height="${frame.plotHeight}" fill="${markerColors.month}" fill-opacity="0.08"><title>${escapeHtml(monthChange.label)}</title></rect>`,
        `<line x1="${frame.x(i)}" y1="${frame.margin.top}" x2="${frame.x(i)}" y2="${baseline}" stroke="${markerColors.month}" stroke-opacity="0.5" stroke-dasharray="4 4"/>`,
      );
    });
  }

  days.forEach((day, i) => {
    let accumulated = 0;
    for (const item of series) {
      const value = item.values[i];
      if (value <= 0) continue;
      const next = accumulated + value;
      const top = frame.y(next, max);
      const bottom = frame.y(accumulated, max);
      parts.push(
        `<rect x="${frame.x(i) - barWidth / 2}" y="${top}" width="${barWidth}" height="${Math.max(0.7, bottom - top)}" fill="${escapeHtml(item.color)}"><title>${escapeHtml(item.name)} - month ${day.month}, day ${day.day}: ${fmt(value)} ${escapeHtml(options.unit || "")}</title></rect>`,
      );
      accumulated = next;
    }
  });

  if (options.secondary) {
    const points = options.secondary.values
      .map((value, i) => `${frame.x(i)},${frame.y(value, secondaryMax)}`)
      .join(" ");
    parts.push(
      `<polyline points="${points}" fill="none" stroke="${escapeHtml(options.secondary.color)}" stroke-width="2.5"/>`,
    );
    options.secondary.values.forEach((value, i) => {
      parts.push(
        `<circle cx="${frame.x(i)}" cy="${frame.y(value, secondaryMax)}" r="2.5" fill="${escapeHtml(options.secondary.color)}"><title>${escapeHtml(options.secondary.name || "Nature")} at end of month ${days[i].month}, day ${days[i].day}: ${fmt(value)} carrots</title></circle>`,
      );
    });
  }
  return wrapSvg(frame, options.label || "Stacked daily totals", parts.join(""));
}

function monthlyStartingBars(months, teams, plots) {
  const height = 340;
  const margin = { top: 24, right: 20, bottom: 62, left: 62 };
  const width = Math.max(
    900,
    margin.left + margin.right + months.length * plots.length * 34,
  );
  const plotWidth = width - margin.left - margin.right;
  const plotHeight = height - margin.top - margin.bottom;
  const monthWidth = plotWidth / months.length;
  const barWidth = Math.min(30, monthWidth / (plots.length * 1.8));
  const fieldGap = (monthWidth - plots.length * barWidth) / (plots.length + 1);
  const totals = months.flatMap((month) =>
    month.counts.map((values) => values.reduce((sum, value) => sum + value, 0)),
  );
  const max = niceMax(Math.max(0, ...totals));
  const y = (value) => margin.top + plotHeight * (1 - value / max);
  const baseline = margin.top + plotHeight;
  const parts = [];

  for (let tick = 0; tick <= 4; tick++) {
    const value = (tick / 4) * max;
    const py = y(value);
    parts.push(
      `<line x1="${margin.left}" y1="${py}" x2="${width - margin.right}" y2="${py}" class="grid"/>`,
      svgText(margin.left - 10, py + 4, fmt(value), 'class="tick" text-anchor="end"'),
    );
  }
  parts.push(
    `<line x1="${margin.left}" y1="${baseline}" x2="${width - margin.right}" y2="${baseline}" class="axis"/>`,
  );

  months.forEach((month, monthIndex) => {
    const monthStart = margin.left + monthIndex * monthWidth;
    if (monthIndex > 0) {
      parts.push(
        `<line x1="${monthStart}" y1="${margin.top}" x2="${monthStart}" y2="${baseline}" stroke="#9aa3ae" stroke-dasharray="4 4"/>`,
      );
    }

    plots.forEach((plot, plotIndex) => {
      const x = monthStart + fieldGap * (plotIndex + 1) + barWidth * plotIndex;
      let accumulated = 0;
      teams.forEach((team) => {
        const value = month.counts[plotIndex][team.index];
        if (value <= 0) return;
        const top = y(accumulated + value);
        const bottom = y(accumulated);
        parts.push(
          `<rect x="${x}" y="${top}" width="${barWidth}" height="${Math.max(0.7, bottom - top)}" fill="${escapeHtml(team.color)}"><title>${escapeHtml(`${team.name}; ${plot.name}; month ${month.month}: ${fmt(value)} starting residents`)}</title></rect>`,
        );
        accumulated += value;
      });
      parts.push(
        svgText(
          x + barWidth / 2,
          baseline + 15,
          plot.name,
          'class="tick" text-anchor="middle"',
        ),
      );
    });

    parts.push(
      svgText(
        monthStart + monthWidth / 2,
        height - 14,
        `Month ${month.month}`,
        'class="tick" text-anchor="middle"',
      ),
    );
  });

  const frame = { body: "", height, width };
  return wrapSvg(
    frame,
    "Starting resident count by team and field for each month",
    parts.join(""),
  );
}

function tradeMatrix(flows, plots) {
  const cellSize = 68;
  const step = 76;
  const margin = { top: 66, right: 24, bottom: 36, left: 112 };
  const width = margin.left + plots.length * step + margin.right;
  const height = margin.top + plots.length * step + margin.bottom;
  const maxAmount = Math.max(
    0,
    ...flows.flatMap((row) => row.map((flow) => flow.carrots)),
  );
  const maxTransfers = flows.reduce(
    (sum, row) => sum + row.reduce((total, flow) => total + flow.transfers, 0),
    0,
  );
  const totalCarrots = flows.reduce(
    (sum, row) => sum + row.reduce((total, flow) => total + flow.carrots, 0),
    0,
  );
  const parts = [
    svgText(
      margin.left + (plots.length * step) / 2,
      24,
      "To destination field",
      'class="tick" text-anchor="middle"',
    ),
    svgText(margin.left - 10, margin.top - 20, "From", 'class="tick" text-anchor="end"'),
  ];

  plots.forEach((plot, plotIndex) => {
    const center = margin.left + plotIndex * step + cellSize / 2;
    parts.push(
      svgText(center, margin.top - 10, plot.name, 'class="tick" text-anchor="middle"'),
      svgText(
        margin.left - 12,
        margin.top + plotIndex * step + cellSize / 2 + 4,
        plot.name,
        'class="row-label" text-anchor="end"',
      ),
    );

    plots.forEach((destination, destinationIndex) => {
      const flow = flows[plotIndex][destinationIndex];
      const x = margin.left + destinationIndex * step;
      const y = margin.top + plotIndex * step;
      const intensity =
        flow.carrots > 0 && maxAmount > 0 ? 0.12 + 0.78 * (flow.carrots / maxAmount) : 0;
      const fill = flow.carrots > 0 ? "#3977a8" : "#f0f3f6";
      const textColor = intensity > 0.55 ? "white" : "#334455";
      parts.push(
        `<rect x="${x}" y="${y}" width="${cellSize}" height="${cellSize}" rx="5" fill="${fill}" fill-opacity="${flow.carrots > 0 ? intensity : 1}"><title>${escapeHtml(`${plot.name} to ${destination.name}: ${fmt(flow.carrots)} carrots across ${flow.transfers} inter-plot gifts`)}</title></rect>`,
        svgText(
          x + cellSize / 2,
          y + cellSize / 2 + 4,
          flow.carrots > 0 ? fmt(flow.carrots) : "—",
          `class="tick" style="fill:${textColor}" text-anchor="middle"`,
        ),
      );
    });
  });

  if (!maxTransfers) {
    parts.push(
      svgText(
        margin.left + (plots.length * step) / 2,
        margin.top + (plots.length * step) / 2,
        "No cross-plot gifts recorded",
        'class="row-label" text-anchor="middle"',
      ),
    );
  }

  const frame = { body: "", height, width };
  return {
    svg: wrapSvg(
      frame,
      "Carrot gifts between source and destination fields",
      parts.join(""),
    ),
    totalCarrots,
    totalTransfers: maxTransfers,
  };
}

function lineChart(days, series, options = {}) {
  const frame = chartFrame({ days, height: options.height || 300 });
  const max =
    options.max ??
    niceMax(
      Math.max(0, ...series.flatMap((item) => item.values.filter(Number.isFinite))),
    );
  const parts = [yAxisLabels(frame, max, false, options.digits || 0)];

  if (options.markers) {
    days.forEach((day, i) => {
      const markers = options.markers.get(day.absoluteDay) || [];
      markers.forEach((marker, slot) => {
        if (marker.plotIndex !== undefined) return;
        const cy = frame.margin.top + 8 + (slot % 3) * 9;
        const monthEnd =
          marker.type === "month" && marker.label.startsWith("End of month");
        if (marker.type === "month") {
          parts.push(
            `<rect x="${frame.x(i) - frame.step / 2}" y="${frame.margin.top}" width="${frame.step}" height="${frame.plotHeight}" fill="${markerColors.month}" fill-opacity="0.08"/>`,
          );
        }
        parts.push(
          `<line x1="${frame.x(i)}" y1="${frame.margin.top}" x2="${frame.x(i)}" y2="${frame.margin.top + frame.plotHeight}" stroke="${markerColors[marker.type]}" stroke-opacity="0.14" stroke-dasharray="${marker.type === "month" ? "4 4" : "2 4"}"/>`,
        );
        if (!monthEnd) {
          parts.push(
            `<circle cx="${frame.x(i)}" cy="${cy}" r="4" fill="${markerColors[marker.type]}"><title>${escapeHtml(`Month ${day.month}, day ${day.day}: ${marker.label}`)}</title></circle>`,
          );
        }
      });
    });
  }

  for (const item of series) {
    let segment = [];
    const flush = () => {
      if (segment.length > 1) {
        parts.push(
          `<polyline points="${segment.map(([x, y]) => `${x},${y}`).join(" ")}" fill="none" stroke="${escapeHtml(item.color)}" stroke-width="${item.width || 2.2}" ${item.dashed ? 'stroke-dasharray="7 5"' : ""}/>`,
        );
      }
      segment = [];
    };
    item.values.forEach((value, i) => {
      if (!Number.isFinite(value)) {
        flush();
        return;
      }
      const px = frame.x(i);
      const py = frame.y(Math.max(0, value), max);
      segment.push([px, py]);
      const pointMarkers = (options.markers?.get(days[i].absoluteDay) || [])
        .filter((marker) => marker.plotIndex === item.plotIndex)
        .filter((marker) => marker.type !== "month");
      const eventMarkers = pointMarkers.some((marker) => marker.type === "failure")
        ? pointMarkers.filter((marker) => marker.type === "failure")
        : pointMarkers;
      if (eventMarkers.length) {
        parts.push(
          `<circle cx="${px}" cy="${py}" r="2.8" fill="${escapeHtml(item.color)}"><title>${escapeHtml(`${item.name} - month ${days[i].month}, day ${days[i].day}: ${fmt(value, 2)} ${options.unit || ""}`)}</title></circle>`,
        );
        eventMarkers.forEach((marker, markerIndex) => {
          const offset = (markerIndex - (eventMarkers.length - 1) / 2) * 5;
          const x = px + offset;
          const color = markerColors[marker.type] || item.color;
          const title = escapeHtml(
            `${item.name} - ${marker.label}; month ${days[i].month}, day ${days[i].day}: ${fmt(value, 2)} ${options.unit || ""}`,
          );
          const symbol = {
            government: "🏛️",
            blight: "⛈️",
            failure: "❌",
          }[marker.type];
          if (symbol) {
            parts.push(
              `<text x="${x}" y="${py}" font-family="Segoe UI Emoji, Noto Color Emoji, sans-serif" font-size="16" text-anchor="middle" dominant-baseline="central">${symbol}<title>${title}</title></text>`,
            );
          } else if (marker.type === "death") {
            parts.push(
              `<g transform="translate(${x} ${py})" fill="white" stroke="${color}" stroke-width="1.2"><path d="M 0 -12 C -6 -12 -9 -8 -8 -3 L -5 1 L -5 5 L 5 5 L 5 1 L 8 -3 C 9 -8 6 -12 0 -12 Z"><title>${title}</title></path><circle cx="-3" cy="-5" r="1.4" fill="${color}"/><circle cx="3" cy="-5" r="1.4" fill="${color}"/><path d="M 0 -2 L -1 0 L 1 0 Z" fill="${color}"/><path d="M -3 3 V 5 M 0 3 V 5 M 3 3 V 5" stroke="${color}"/></g>`,
            );
          }
        });
      } else {
        parts.push(
          `<circle cx="${px}" cy="${py}" r="2.4" fill="${escapeHtml(item.color)}"><title>${escapeHtml(`${item.name} - month ${days[i].month}, day ${days[i].day}: ${fmt(value, 2)} ${options.unit || ""}`)}</title></circle>`,
        );
      }
    });
    flush();
  }
  return wrapSvg(frame, options.label || "Daily line chart", parts.join(""));
}

function roleHeatmap(days, teams, plots, rolesByDay) {
  const left = 132;
  const cellWidth = 18;
  const rowHeight = 42;
  const top = 38;
  const bottom = 42;
  const width = left + days.length * cellWidth + 18;
  const height = top + plots.length * rowHeight + bottom;
  const parts = [];

  days.forEach((day, i) => {
    const x = left + i * cellWidth + cellWidth / 2;
    if (i % 5 === 0 || day.day === 1) {
      parts.push(
        svgText(
          x,
          height - 14,
          `${day.month}/${day.day}`,
          'class="tick" text-anchor="middle"',
        ),
      );
    }
    if (i > 0 && days[i - 1].month !== day.month) {
      parts.push(
        `<line x1="${left + i * cellWidth}" y1="${top - 8}" x2="${left + i * cellWidth}" y2="${height - bottom}" stroke="#9aa3ae" stroke-dasharray="4 4"/>`,
      );
    }
  });

  plots.forEach((plot, plotIndex) => {
    const y = top + plotIndex * rowHeight;
    parts.push(
      svgText(
        left - 12,
        y + rowHeight / 2 + 4,
        plot.name,
        'class="row-label" text-anchor="end"',
      ),
      `<line x1="${left}" y1="${y + rowHeight}" x2="${left + days.length * cellWidth}" y2="${y + rowHeight}" class="grid"/>`,
    );

    days.forEach((day, dayIndex) => {
      const assignments = rolesByDay.get(day.absoluteDay) || [];
      ["trade", "justice"].forEach((role, roleIndex) => {
        const ownerIndex = assignments.findIndex((teamAssignments) =>
          teamAssignments[role].includes(plotIndex),
        );
        const owner = ownerIndex >= 0 ? teams[ownerIndex] : null;
        const barWidth = (cellWidth - 6) / 2;
        const barHeight = rowHeight - 16;
        const x = left + dayIndex * cellWidth + 2 + roleIndex * (barWidth + 2);
        const label = role === "trade" ? "Trade" : "Justice";
        parts.push(
          `<rect class="office-bar" x="${x}" y="${y + 8}" width="${barWidth}" height="${barHeight}" fill="${owner ? escapeHtml(owner.color) : "#edf0f3"}"><title>${escapeHtml(`${plot.name} - ${label}; month ${day.month}, day ${day.day}; ${owner ? owner.name : "no team"} holds office`)}</title></rect>`,
        );
      });
    });
  });

  const frame = { body: "", height, width };
  return wrapSvg(
    frame,
    "Daily Trade and Justice office holders by plot and team",
    parts.join(""),
  );
}

function htmlPage({ runId, days, teams, plots, charts, replayName }) {
  const dateRange = days.length
    ? `Month ${days[0].month}, day ${days[0].day} through month ${days.at(-1).month}, day ${days.at(-1).day}`
    : "No daily data";
  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Amoeboids simulation charts ${escapeHtml(runId)}</title>
<style>
  :root { color-scheme: light; font-family: Inter, "Segoe UI", sans-serif; color: #23313e; background: #f3f5f7; }
  body { margin: 0; padding: 28px clamp(14px, 3vw, 42px) 48px; }
  h1 { margin: 0 0 6px; font-size: clamp(24px, 4vw, 36px); }
  h2 { margin: 0; font-size: 19px; }
  p { color: #526170; line-height: 1.5; }
  .intro { max-width: 1000px; margin-bottom: 22px; }
  .card { margin: 18px 0; padding: 20px; border: 1px solid #dfe4e9; border-radius: 12px; background: white; box-shadow: 0 3px 12px #2030400a; }
  .card p { margin: 7px 0 12px; font-size: 14px; }
  .chart-scroll { overflow-x: auto; padding: 4px 0 8px; }
  .chart-svg { display: block; max-width: none; }
  .axis { stroke: #667481; stroke-width: 1; }
  .grid { stroke: #e6eaee; stroke-width: 1; }
  .tick { fill: #637181; font-size: 10px; }
  .row-label { fill: #334455; font-size: 11px; }
  .legend { display: flex; flex-wrap: wrap; gap: 7px 14px; margin: 10px 0 4px; }
  .legend span { display: inline-flex; align-items: center; gap: 6px; font-size: 12px; color: #405060; }
  .legend i { width: 11px; height: 11px; border-radius: 3px; background: var(--swatch); display: inline-block; }
  .legend i.dash { width: 18px; height: 0; border-top: 3px dashed var(--swatch); background: transparent; border-radius: 0; }
  .legend-icon { font-size: 15px; font-weight: 400; line-height: 1; }
  .trade-months { display: flex; flex-wrap: wrap; gap: 20px; }
  .trade-month { flex: 0 0 auto; }
  .trade-month h3 { margin: 0 0 8px; font-size: 15px; }
  .note { border-left: 4px solid #b5c3d1; padding-left: 12px; }
  .meta { font-size: 13px; }
  @media print { body { background: white; padding: 0; } .card { box-shadow: none; break-inside: avoid; } .chart-scroll { overflow: visible; } }
</style>
</head>
<body>
<header class="intro">
  <h1>Simulation charts</h1>
  <p>Run <strong>${escapeHtml(runId)}</strong> &mdash; ${escapeHtml(dateRange)}; ${teams.length} teams, ${plots.length} plots, ${days.length} daily snapshots.</p>
  <p class="note">Nature in the food chart is unconsumed food at day end: field stock, living residents' carried food and plot reserves. It is shown as a line on a separate scale because it is a stock, not food eaten that day. Mind is thought spent per day. Per-field Gini is calculated from active residents' month-to-date satisfaction. The replay is needed because the CSV exports do not include resident-level plot membership or sanction events.</p>
</header>
${charts
  .map(
    (chart) => `<section class="card">
  <h2>${escapeHtml(chart.title)}</h2>
  <p>${escapeHtml(chart.note)}</p>
  ${legend(chart.legend)}
  <div class="chart-scroll">${chart.svg}</div>
</section>`,
  )
  .join("\n")}
<p class="meta">Data source: daily team and plot CSV exports plus ${escapeHtml(replayName)}. Hover chart marks for values and event details.</p>
</body>
</html>`;
}

async function findReplay(dir, runId, specified) {
  if (specified) return resolve(specified);
  const prefix = `amoeboids-${runId}`;
  const matches = (await readdir(dir)).filter(
    (name) => name.startsWith(prefix) && name.endsWith(".json"),
  );
  if (matches.length !== 1) {
    throw new Error(
      matches.length
        ? `Found multiple replay JSON files for ${runId}; pass --replay to choose one`
        : `No replay JSON found for ${runId}; pass its path with --replay`,
    );
  }
  return join(dir, matches[0]);
}

async function main() {
  const options = parseArgs(process.argv.slice(2));
  if (options.help) {
    console.log(usage());
    return;
  }
  if (options.run && !/^[A-Za-z0-9_-]+$/.test(options.run)) {
    throw new Error("--run may contain only letters, numbers, hyphens, and underscores");
  }

  const dir = options.dir ? resolve(options.dir) : null;
  const conventionalPath = (key, suffix) =>
    options[key]
      ? resolve(options[key])
      : dir && options.run
        ? join(dir, `amoeboids-${options.run}-${suffix}.csv`)
        : null;
  const teamsPath = conventionalPath("teams", "teams-by-day");
  const plotsPath = conventionalPath("plots", "plots-by-day");
  const agentsPath = conventionalPath("amoeboids", "amoeboids-by-month");
  const missingPaths = [
    ["--teams", teamsPath],
    ["--plots", plotsPath],
    ["--amoeboids", agentsPath],
  ]
    .filter(([, path]) => !path)
    .map(([option]) => option);
  if (missingPaths.length) {
    throw new Error(
      `Provide --dir and --run, or explicit paths for ${missingPaths.join(", ")}`,
    );
  }
  const inferredRunId = inferRunId(teamsPath);
  const runId = options.run || inferredRunId || "custom";
  const outputDir = dir || dirname(teamsPath);
  const [teamsCsv, plotsCsv, agentsCsv] = await Promise.all([
    readFile(teamsPath, "utf8").then((text) => parseCsv(text, teamsPath)),
    readFile(plotsPath, "utf8").then((text) => parseCsv(text, plotsPath)),
    readFile(agentsPath, "utf8").then((text) => parseCsv(text, agentsPath)),
  ]);
  requireColumns(teamsCsv, ["month", "day", "absolute_day", "team"], "Teams CSV");
  requireColumns(
    plotsCsv,
    [
      "month",
      "day",
      "absolute_day",
      "plot",
      "residents",
      "field",
      "capacity",
      "government",
    ],
    "Plots CSV",
  );
  requireColumns(agentsCsv, ["month", "complete"], "Amoeboids CSV");

  const cutoffDay = Math.max(
    ...teamsCsv.records.map((row) => number(row, "absolute_day")),
  );
  const daysByAbsolute = new Map();
  for (const row of teamsCsv.records) {
    const absoluteDay = number(row, "absolute_day");
    if (absoluteDay > cutoffDay) continue;
    daysByAbsolute.set(absoluteDay, {
      absoluteDay,
      month: number(row, "month"),
      day: number(row, "day"),
    });
  }
  const days = [...daysByAbsolute.values()].sort((a, b) => a.absoluteDay - b.absoluteDay);
  if (!days.length) throw new Error("The teams CSV contains no daily rows");

  const replayPath = await findReplay(outputDir, runId, options.replay);
  const replay = JSON.parse(await readFile(replayPath, "utf8"));
  if (!Array.isArray(replay.frames) || !replay.frames.length) {
    throw new Error("Replay JSON has no frames");
  }
  const expectedReplayId = options.run || inferredRunId;
  if (replay.id && expectedReplayId && !String(replay.id).startsWith(expectedReplayId)) {
    throw new Error(`Replay ${replay.id} does not match run prefix ${expectedReplayId}`);
  }

  const baseFrame = replay.frames[0];
  const teams = (baseFrame.teams || []).map((team, index) => ({
    index,
    name: team.name || `Team ${index + 1}`,
    color: /^#[0-9a-f]{6}$/i.test(team.color || "")
      ? team.color
      : `hsl(${(index * 53 + 25) % 360} 48% 45%)`,
  }));
  const hasOrganizationMind = teamsCsv.headers.includes("politics_mind_mean");
  const hasTeamResidentCounts = teamsCsv.headers.includes("active_residents");
  const teamIndex = new Map(teams.map((team) => [team.name, team.index]));
  for (const row of teamsCsv.records) {
    if (!teamIndex.has(row.team)) {
      throw new Error(`Team "${row.team}" in CSV is missing from replay JSON`);
    }
  }
  const agentTeam = new Map(
    (baseFrame.agents || []).map((agent) => [agent.id, agent.team]),
  );

  const plotNames = [
    ...new Set(
      plotsCsv.records
        .filter((row) => number(row, "absolute_day") <= cutoffDay)
        .map((row) => row.plot),
    ),
  ];
  const plots = plotNames.map((name, index) => ({
    name,
    index,
    color: plotPalette[index % plotPalette.length],
  }));
  const plotByName = new Map(plots.map((plot) => [plot.name, plot.index]));
  const monthStartFrames = new Map();
  for (const frame of replay.frames) {
    if (
      frame.phase === "environment" &&
      frame.day === 1 &&
      frame.absoluteDay <= cutoffDay &&
      !monthStartFrames.has(frame.month)
    ) {
      monthStartFrames.set(frame.month, frame);
    }
  }
  if (!monthStartFrames.size) {
    throw new Error("Replay has no month-start environment frames");
  }
  const monthlyStartingCounts = [...monthStartFrames.values()]
    .sort((a, b) => a.month - b.month)
    .map((frame) => {
      const counts = plots.map(() => teams.map(() => 0));
      const agentsById = new Map((frame.agents || []).map((agent) => [agent.id, agent]));
      for (const framePlot of frame.plots || []) {
        const plotIndex = plotByName.get(framePlot.name);
        if (plotIndex === undefined) continue;
        for (const id of framePlot.residents || []) {
          const agent = agentsById.get(id);
          if (!agent?.alive) continue;
          if (!Number.isInteger(agent.team) || !teams[agent.team]) {
            throw new Error(
              `Month ${frame.month}, ${framePlot.name}: resident ${id} has an unknown team`,
            );
          }
          counts[plotIndex][agent.team]++;
        }
      }
      return { month: frame.month, counts };
    });
  const availableDays = new Set(days.map((day) => day.absoluteDay));
  const dailyByAbsolute = new Map(
    days.map((day) => [
      day.absoluteDay,
      {
        ...day,
        eaten: teams.map(() => 0),
        thought: teams.map(() => 0),
        politicsMind: teams.map(() => null),
        teamResidents: teams.map(() => null),
        field: plots.map(() => null),
        residents: plots.map(() => null),
        government: plots.map(() => false),
        nature: 0,
        sanctions: plots.map(() => 0),
        gini: plots.map(() => null),
        annotations: [],
      },
    ]),
  );
  for (const row of plotsCsv.records) {
    const day = number(row, "absolute_day");
    if (day > cutoffDay || !availableDays.has(day)) continue;
    const index = plotByName.get(row.plot);
    if (index === undefined) continue;
    dailyByAbsolute.get(day).field[index] = number(row, "field");
    dailyByAbsolute.get(day).residents[index] = number(row, "residents");
    dailyByAbsolute.get(day).government[index] = number(row, "government") === 1;
    dailyByAbsolute.get(day).nature += number(row, "field");
  }
  if (hasOrganizationMind || hasTeamResidentCounts) {
    for (const row of teamsCsv.records) {
      const dayNumber = number(row, "absolute_day");
      if (dayNumber > cutoffDay || !availableDays.has(dayNumber)) continue;
      const index = teamIndex.get(row.team);
      if (index === undefined) continue;
      const day = dailyByAbsolute.get(dayNumber);
      if (hasOrganizationMind) {
        day.politicsMind[index] = number(row, "politics_mind_mean");
      }
      if (hasTeamResidentCounts) {
        day.teamResidents[index] = number(row, "active_residents");
      }
    }
  }

  const closeFrames = new Map();
  for (const frame of replay.frames) {
    if (frame.absoluteDay > cutoffDay) continue;
    if (frame.phase === "close") closeFrames.set(frame.absoluteDay, frame);
  }
  for (const day of days) {
    const frame = closeFrames.get(day.absoluteDay);
    if (!frame) {
      throw new Error(
        `Replay has no end-of-day frame for absolute day ${day.absoluteDay}`,
      );
    }
    const record = dailyByAbsolute.get(day.absoluteDay);
    const agentsById = new Map((frame.agents || []).map((agent) => [agent.id, agent]));
    record.nature += (frame.agents || [])
      .filter((agent) => agent.alive)
      .reduce((sum, agent) => sum + Number(agent.food || 0), 0);
    for (let p = 0; p < (frame.plots || []).length; p++) {
      const plot = frame.plots[p];
      record.nature += Number(plot.reserve || 0);
      const index = plotByName.get(plot.name);
      if (index === undefined) continue;
      const scores = [];
      for (const id of plot.residents || []) {
        const agent = agentsById.get(id);
        if (agent?.alive) scores.push(agent.score);
      }
      record.gini[index] = gini(scores);
    }
  }

  const events = new Map();
  const interplotGifts = new Map();
  for (const frame of replay.frames) {
    if (frame.absoluteDay > cutoffDay) continue;
    const agentsById = new Map((frame.agents || []).map((agent) => [agent.id, agent]));
    for (const event of frame.events || []) {
      const key = event.id ?? `${event.absoluteDay}-${event.kind}-${event.plot}`;
      events.set(key, event);
      if (event.kind === "gift") {
        const recipient = agentsById.get(event.target);
        interplotGifts.set(key, {
          event,
          source: frame.plots?.find((plot) => plot.id === event.plot)?.name,
          destination: frame.plots?.find((plot) => plot.id === recipient?.plot)?.name,
        });
      }
    }
  }
  const tradeFlowsByMonth = new Map(
    [...new Set(days.map((day) => day.month))]
      .sort((a, b) => a - b)
      .map((month) => [
        month,
        plots.map(() => plots.map(() => ({ carrots: 0, transfers: 0 }))),
      ]),
  );
  for (const { event, source, destination } of interplotGifts.values()) {
    const monthlyFlows = tradeFlowsByMonth.get(event.month);
    const sourceIndex = plotByName.get(source);
    const destinationIndex = plotByName.get(destination);
    const amount = Number(event.amount || 0);
    if (
      !monthlyFlows ||
      sourceIndex === undefined ||
      destinationIndex === undefined ||
      sourceIndex === destinationIndex ||
      !Number.isFinite(amount) ||
      amount <= 0
    ) {
      continue;
    }
    monthlyFlows[sourceIndex][destinationIndex].carrots += amount;
    monthlyFlows[sourceIndex][destinationIndex].transfers++;
  }
  for (const event of events.values()) {
    const day = dailyByAbsolute.get(event.absoluteDay);
    if (!day) continue;
    const team = agentTeam.get(event.actor);
    if (event.kind === "eat" && team !== undefined) {
      day.eaten[team] += Number(event.amount || 0);
    } else if (event.kind === "think" && team !== undefined) {
      day.thought[team] += Number(event.amount || 0);
    } else if (event.kind === "sanction_applied") {
      const index = plots[event.plot]?.index;
      if (index !== undefined) day.sanctions[index]++;
    } else if (event.kind === "blight" || event.kind === "plot_failed") {
      const index = plots[event.plot]?.index;
      if (index !== undefined) {
        day.annotations.push({
          type: event.kind === "blight" ? "blight" : "failure",
          plotIndex: index,
          label: `${event.kind === "blight" ? "Blight" : "Plot failure"} - ${plots[index].name}`,
        });
      }
    }
  }

  const prevGovernment = new Map();
  for (const day of days) {
    const record = dailyByAbsolute.get(day.absoluteDay);
    plots.forEach((plot, index) => {
      const previous = prevGovernment.get(index);
      const current = record.government[index];
      if (previous !== undefined && previous !== current) {
        record.annotations.push({
          type: "government",
          plotIndex: index,
          label: `${plot.name} government ${current ? "formed" : "dissolved"}`,
        });
      }
      prevGovernment.set(index, current);
    });
  }

  const completeMonths = new Set(
    agentsCsv.records
      .filter((row) => number(row, "complete") === 1)
      .map((row) => number(row, "month")),
  );
  const lastDayByMonth = new Map();
  for (const day of days) {
    lastDayByMonth.set(day.month, Math.max(lastDayByMonth.get(day.month) || 0, day.day));
  }
  for (const day of days) {
    if (completeMonths.has(day.month) && lastDayByMonth.get(day.month) === day.day) {
      dailyByAbsolute.get(day.absoluteDay).annotations.push({
        type: "month",
        label: `End of month ${day.month}`,
      });
    }
  }

  const data = days.map((day) => dailyByAbsolute.get(day.absoluteDay));
  const roleAssignments = new Map();
  for (const day of days) {
    const frame = closeFrames.get(day.absoluteDay);
    const assignments = teams.map(() => ({ trade: [], justice: [] }));
    for (const plot of frame.plots || []) {
      const index = plotByName.get(plot.name);
      if (index === undefined) continue;
      for (const role of ["trade", "justice"]) {
        const holder = plot.roles?.[role];
        const owner = agentTeam.get(holder);
        if (owner !== undefined) assignments[owner][role].push(index);
      }
    }
    roleAssignments.set(day.absoluteDay, assignments);
  }

  const monthChanges = new Map();
  data.forEach((day, index) => {
    if (index > 0 && data[index - 1].month !== day.month) {
      monthChanges.set(day.absoluteDay, [
        { type: "month", label: `Start of month ${day.month}` },
      ]);
    }
  });
  const fieldMarkers = new Map(
    data.map((day) => [
      day.absoluteDay,
      [...day.annotations, ...(monthChanges.get(day.absoluteDay) || [])],
    ]),
  );
  const fieldSeries = plots.map((plot) => {
    let hiddenUntilNextMonth = false;
    let previousMonth = null;
    const values = data.map((day) => {
      if (previousMonth !== null && previousMonth !== day.month) {
        hiddenUntilNextMonth = false;
      }

      const value = hiddenUntilNextMonth ? null : day.field[plot.index];
      if (
        day.annotations.some(
          (annotation) =>
            annotation.type === "failure" && annotation.plotIndex === plot.index,
        )
      ) {
        hiddenUntilNextMonth = true;
      }

      previousMonth = day.month;
      return value;
    });
    return {
      name: plot.name,
      color: plot.color,
      plotIndex: plot.index,
      values,
    };
  });
  const residentMarkers = new Map(
    data.map((day) => [day.absoluteDay, [...(monthChanges.get(day.absoluteDay) || [])]]),
  );
  const residentSeries = plots.map((plot) => {
    let hiddenUntilNextMonth = false;
    let previousMonth = null;
    let previousCount = null;
    const values = data.map((day) => {
      if (previousMonth !== null && previousMonth !== day.month) {
        hiddenUntilNextMonth = false;
      }

      const count = day.residents[plot.index];
      let value = hiddenUntilNextMonth ? null : count;
      if (
        !hiddenUntilNextMonth &&
        Number.isFinite(count) &&
        count === 0 &&
        previousCount > 0
      ) {
        residentMarkers.get(day.absoluteDay).push({
          type: "death",
          plotIndex: plot.index,
          label: `${plot.name} reached zero residents`,
        });
        hiddenUntilNextMonth = true;
        value = 0;
      }

      previousMonth = day.month;
      previousCount = Number.isFinite(count) ? count : null;
      return value;
    });
    return {
      name: plot.name,
      color: plot.color,
      plotIndex: plot.index,
      values,
    };
  });
  const teamSeries = (key) =>
    teams.map((team) => ({
      name: team.name,
      color: team.color,
      values: data.map((day) => day[key][team.index]),
    }));
  const plotSeries = (key) =>
    plots.map((plot) => ({
      name: plot.name,
      color: plot.color,
      plotIndex: plot.index,
      values: data.map((day) => day[key][plot.index]),
    }));
  const averageField = data.map((day) => {
    const values = day.field.filter(Number.isFinite);
    return values.length
      ? values.reduce((sum, value) => sum + value, 0) / values.length
      : null;
  });
  const tradeMatrixCharts = [...tradeFlowsByMonth.entries()].map(([month, flows]) => ({
    month,
    ...tradeMatrix(flows, plots),
  }));
  const totalTradeCarrots = tradeMatrixCharts.reduce(
    (sum, chart) => sum + chart.totalCarrots,
    0,
  );
  const totalTradeTransfers = tradeMatrixCharts.reduce(
    (sum, chart) => sum + chart.totalTransfers,
    0,
  );
  const organizationMindChart = hasOrganizationMind
    ? {
        title: "Mind consumed for organization purposes",
        note: "Team-colored lines show the month-to-date mean political mind used per team member from politics_mind_mean. Values reset each month; vertical markers show month changes.",
        legend: teams,
        svg: lineChart(
          data,
          teams.map((team) => ({
            name: team.name,
            color: team.color,
            values: data.map((day) => day.politicsMind[team.index]),
          })),
          {
            label: "Month-to-date mind consumed for organization purposes by team",
            markers: monthChanges,
            digits: 2,
            unit: "mind per team member",
          },
        ),
      }
    : null;
  const teamResidentChart = hasTeamResidentCounts
    ? {
        title: "Living residents by team",
        note: "Daily active-resident counts from active_residents, colored by team. Vertical markers show month changes.",
        legend: teams,
        svg: lineChart(data, teamSeries("teamResidents"), {
          label: "Daily living resident count by team",
          markers: monthChanges,
          unit: "residents",
        }),
      }
    : null;

  const charts = [
    {
      title: "Food eaten each day",
      note: "Stacked bars are actual eating events by team. The Nature line is field stock plus food carried by living residents and plot reserves, on the right-hand scale.",
      legend: [
        ...teams.map((team) => ({ name: team.name, color: team.color })),
        { name: "Nature - unconsumed stock (right axis)", color: "#5c5142" },
      ],
      svg: stackedBars(data, teamSeries("eaten"), {
        label: "Daily food eaten by team with unconsumed stock for Nature",
        secondary: {
          color: "#5c5142",
          name: "Nature - unconsumed stock",
          values: data.map((day) => day.nature),
        },
        markers: monthChanges,
        unit: "carrots eaten",
      }),
    },
    {
      title: "Mind power spent thinking each day",
      note: "Stacked by team from the mind amounts recorded in each day's Think actions.",
      legend: teams.map((team) => ({ name: team.name, color: team.color })),
      svg: stackedBars(data, teamSeries("thought"), {
        label: "Daily mind spent thinking by team",
        markers: monthChanges,
        unit: "mind",
      }),
    },
    ...(organizationMindChart ? [organizationMindChart] : []),
    {
      title: "Living residents by plot",
      note: "Residents present on each plot at the end of the day. A skull marks when a plot reaches zero residents; its line stops for the rest of that month and resumes next month. Shaded vertical bars mark month changes.",
      legend: [
        ...plots,
        { name: "Month change", color: markerColors.month, dashed: true },
      ],
      svg: lineChart(data, residentSeries, {
        label: "Daily resident count by plot",
        markers: residentMarkers,
        unit: "residents",
      }),
    },
    ...(teamResidentChart ? [teamResidentChart] : []),
    {
      title: "Starting residents by team and field",
      note: "Each month shows the resident count on each field after residents are assigned at the start of day 1. Bars are stacked by team color.",
      legend: teams,
      svg: monthlyStartingBars(monthlyStartingCounts, teams, plots),
    },
    {
      title: "Field food stock by plot",
      note: "One line per field; the black dashed line is the average stock across fields. 🏛️ marks government changes and ⛈️ marks blights. ❌ marks plot failure; that field's line stops for the rest of the month and resumes next month. Vertical markers show month boundaries.",
      legend: [
        ...plots,
        { name: "Average across fields", color: "#202a33", dashed: true },
        { name: "Government change", icon: "🏛️" },
        { name: "Blight", icon: "⛈️" },
        { name: "Plot failure", icon: "❌" },
        { name: "Month boundary", color: markerColors.month, dashed: true },
      ],
      svg: lineChart(
        data,
        [
          ...fieldSeries,
          {
            name: "Average across fields",
            color: "#202a33",
            values: averageField,
            dashed: true,
            width: 3,
          },
        ],
        {
          label: "Field stock by plot with event markers",
          markers: fieldMarkers,
          unit: "carrots",
        },
      ),
    },
    {
      title: "Inter-plot trades by month",
      note: `Each matrix shows one month: rows are source fields, columns are destinations, and cells show carrots transferred. Darker cells indicate more; hover for gift counts. Only cross-plot Trade gifts are included; local donations and duplicate received events are excluded. Total: ${fmt(totalTradeCarrots)} carrots across ${totalTradeTransfers} gifts.`,
      legend: [],
      svg: `<div class="trade-months">${tradeMatrixCharts
        .map(
          ({ month, svg, totalCarrots, totalTransfers }) =>
            `<div class="trade-month"><h3>Month ${month} — ${fmt(totalCarrots)} carrots across ${totalTransfers} gifts</h3>${svg}</div>`,
        )
        .join("")}</div>`,
    },
    {
      title: "Who holds office",
      note: "Each field has a pair of vertical bars per day: Trade on the left and Justice on the right. Bar color identifies the team holding that office.",
      legend: teams,
      svg: roleHeatmap(data, teams, plots, roleAssignments),
    },
    {
      title: "Resident satisfaction inequality by plot",
      note: "Daily Gini coefficient among living residents on each plot, using their month-to-date satisfaction scores. The y-axis scales to the observed range for more detail; 0 means equal and 1 means maximally unequal.",
      legend: plots,
      svg: lineChart(data, plotSeries("gini"), {
        label: "Daily Gini index by plot",
        markers: monthChanges,
        digits: 2,
        unit: "Gini",
      }),
    },
    {
      title: "Sanctions applied by plot",
      note: "Daily count of sanction_applied events, stacked by the plot where Justice applied the sanction.",
      legend: plots,
      svg: stackedBars(data, plotSeries("sanctions"), {
        label: "Daily sanctions applied by plot",
        markers: monthChanges,
        unit: "sanctions",
      }),
    },
  ];

  const output = resolve(
    options.out || join(outputDir, `amoeboids-${runId}-charts.html`),
  );
  const html = htmlPage({
    runId,
    days: data,
    teams,
    plots,
    charts,
    replayName: basename(replayPath),
  });
  await writeFile(output, html, "utf8");
  console.log(`Wrote simulation charts to ${output}`);
  console.log(
    `Charted ${data.length} days, ${teams.length} teams, and ${plots.length} plots.`,
  );
}

main().catch((error) => {
  console.error(error.message);
  process.exitCode = 1;
});
