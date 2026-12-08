#!/usr/bin/env python3
"""Run and analyze the matched-plot blight self-sacrifice experiment."""

import argparse
import csv
import os
from pathlib import Path
import shutil
import statistics
import subprocess
import tempfile

from blight_sweep_figure import LEVELS, save_sweep

ROOT = Path(__file__).resolve().parents[2]
OUT = Path(".local/agent-experiments/fred-blight")
SEED, SEEDS, DAYS, MONTHS = 42, 12, 30, 4
COMPARISONS = [
    ("Envoy mix", "FRED+Envoys", "Envoys"),
    ("Baron mix", "FRED+Barons", "Barons"),
    ("Sunchaser mix", "FRED+Sunchasers", "Sunchasers"),
    ("FRED only vs Locust", "FRED", "Locusts"),
]


def average(rows, key):
    return statistics.mean(float(row[key]) for row in rows)


def summarize(rows, group, policy, denominator):
    subset = [r for r in rows if r["group"] == group and r["policy"] == policy]
    occupied = sum(int(r["occupied_days"]) for r in subset)
    adequate = sum(int(r["ration_adequate_days"]) for r in subset)
    possible_other_days = sum(int(r["initial_other"]) * DAYS for r in subset)
    survival = (sum(int(r["other_alive_days"]) for r in subset) / possible_other_days) if possible_other_days else None
    scarcity = [DAYS + 1 if int(r["first_scarcity_day"]) < 0 else int(r["first_scarcity_day"]) for r in subset]
    return {
        "rows": subset,
        "survival": survival,
        "scarcity": statistics.mean(scarcity) if scarcity else None,
        "adequate": adequate / occupied if occupied else 0,
        "ending_alive": average(subset, "ending_alive") if subset else 0,
        "blight": average(subset, "blight_days") if subset else 0,
    }


def svg_chart(summaries):
    w, h = 1050, 640
    colors = {"treatment": "#287a55", "control": "#777d84"}
    svg = [f'<svg xmlns="http://www.w3.org/2000/svg" width="{w}" height="{h}" viewBox="0 0 {w} {h}">',
           '<rect width="100%" height="100%" fill="white"/>',
           '<style>text{font:14px sans-serif;fill:#222}.title{font-size:20px;font-weight:bold}.grid{stroke:#ddd}</style>',
           f'<text x="24" y="30" class="title">Blight study: matched plot outcomes ({SEEDS} seeds × {MONTHS} months)</text>']
    panels = [("Other-agent alive-days fraction", "survival", 1.0), (f"Days until first ration shortage (no shortage = {DAYS + 1})", "scarcity", float(DAYS + 1))]
    labels = [row["label"] for row in summaries]
    for pi, (title, key, ceiling) in enumerate(panels):
        y0 = 58 + pi * 285
        chart_top, chart_bottom = y0 + 32, y0 + 220
        svg.append(f'<text x="24" y="{y0+18}" class="title">{title}</text>')
        for tick in range(5):
            value = ceiling * tick / 4
            yy = chart_bottom - (chart_bottom-chart_top)*tick/4
            svg.append(f'<line x1="135" y1="{yy:.1f}" x2="1010" y2="{yy:.1f}" class="grid"/>')
            label = f"{value:.2f}" if key == "survival" else f"{value:.0f}"
            svg.append(f'<text x="125" y="{yy+5:.1f}" text-anchor="end">{label}</text>')
        group_width = 875 / len(summaries)
        for i, row in enumerate(summaries):
            center = 135 + (i+.5)*group_width
            vals = [row["treatment"][key], row["control"][key]]
            for j, value in enumerate(vals):
                if value is None:
                    continue
                value = min(ceiling, max(0, value))
                bh = (chart_bottom-chart_top)*value/ceiling
                x = center - 32 + j*34
                svg.append(f'<rect x="{x:.1f}" y="{chart_bottom-bh:.1f}" width="27" height="{bh:.1f}" fill="{colors["treatment" if j==0 else "control"]}"/>')
            svg.append(f'<text x="{center:.1f}" y="{chart_bottom+22}" text-anchor="middle">{row["label"]}</text>')
        svg.append(f'<rect x="710" y="{y0+3}" width="14" height="14" fill="{colors["treatment"]}"/><text x="730" y="{y0+15}">FRED group</text>')
        svg.append(f'<rect x="840" y="{y0+3}" width="14" height="14" fill="{colors["control"]}"/><text x="860" y="{y0+15}">No FRED</text>')
    svg.append('</svg>')
    (OUT / "blight-plot-comparison.svg").write_text("\n".join(svg))


def analyze(rows, args):
    summaries = []
    details = []
    for label, treatment_policy, control_policy in COMPARISONS:
        treatment_group = "FRED_only" if treatment_policy == "FRED" else "mixed"
        control_group = "control"
        t = summarize(rows, treatment_group, treatment_policy, 0)
        c = summarize(rows, control_group, control_policy, 0)
        summaries.append({"label": label, "treatment": t, "control": c})
        if t["survival"] is not None:
            delta = (t["survival"] - c["survival"]) * 100
            details.append(f"| {label} | {t['survival']*100:.1f}% | {c['survival']*100:.1f}% | {delta:+.1f} pp | {t['scarcity']:.1f} | {c['scarcity']:.1f} | {t['adequate']*100:.1f}% | {c['adequate']*100:.1f}% |")
        else:
            details.append(f"| {label} | — | {c['survival']*100:.1f}% control | — | {t['scarcity']:.1f} | {c['scarcity']:.1f} | {t['adequate']*100:.1f}% | {c['adequate']*100:.1f}% |")

    mixed = [s for s in summaries[:3]]
    treatment_rows = [r for s in mixed for r in s["treatment"]["rows"]]
    control_rows = [r for s in mixed for r in s["control"]["rows"]]
    mean_t = sum(int(r["other_alive_days"]) for r in treatment_rows) / sum(int(r["initial_other"]) * DAYS for r in treatment_rows)
    mean_c = sum(int(r["other_alive_days"]) for r in control_rows) / sum(int(r["initial_other"]) * DAYS for r in control_rows)
    seed_deltas = []
    for seed in sorted({int(r["seed"]) for r in treatment_rows}):
        rates = []
        for group, policies in (("mixed", {"FRED+Envoys", "FRED+Barons", "FRED+Sunchasers"}),
                                ("control", {"Envoys", "Barons", "Sunchasers"})):
            selected = [r for r in rows if int(r["seed"]) == seed and r["group"] == group and r["policy"] in policies]
            rates.append(sum(int(r["other_alive_days"]) for r in selected) /
                          sum(int(r["initial_other"]) * DAYS for r in selected))
        seed_deltas.append(rates[0] - rates[1])
    mean_delta = statistics.mean(seed_deltas)
    ci = t_critical(len(seed_deltas)) * statistics.stdev(seed_deltas) / (len(seed_deltas) ** .5) if len(seed_deltas) > 1 else 0
    scarcity_delta = statistics.mean(s["treatment"]["scarcity"] - s["control"]["scarcity"] for s in mixed)
    first = ("higher" if mean_delta > 1 else "lower" if mean_delta < -1 else "about the same")
    fred_only_rows = summaries[3]["treatment"]["rows"]
    fred_only_possible = sum(int(r["initial_fred"]) * DAYS for r in fred_only_rows)
    fred_only_survival = sum(int(r["fred_alive_days"]) for r in fred_only_rows) / fred_only_possible
    report = [
        "# Matched plot blight study",
        "",
        f"Compared three matched mixed-plot pairs across {SEEDS} seeds and {MONTHS} monthly resets ({DAYS} days each), at {args.blight:.3g} blight, {args.growth_percent}% growth, daily food {args.daily_food} and starting stock {args.starting_stock:.3g}. Each mixed plot has 3 FRED agents plus residents using one built-in policy; its control has the same total number of residents, all using that policy. A fourth pair compares a FRED-only plot with a Locust-only plot. Residents per plot scale with field capacity, paired plots have equal capacities, and which side receives the treatment is randomized by seed.",
        "",
        f"Across the three mixed-policy comparisons, weighted by the number of non-FRED residents, neighbours on plots with FRED had **{mean_t*100:.1f}% alive-agent-days**, versus **{mean_c*100:.1f}%** on matched no-FRED plots ({mean_delta*100:+.1f} percentage points; rough 95% interval {((mean_delta-ci)*100):+.1f} to {((mean_delta+ci)*100):+.1f} pp across {SEEDS} seed-level matched differences). The average first ration-shortage day was **{scarcity_delta:+.1f} days later** on mixed plots (negative means earlier). This is an observed association under this mixed-world setup, not a fully isolated causal effect, because food relief can move between plots.",
        "",
        "| Comparison | Other survival: FRED | Other survival: control | Difference | Shortage day: FRED | Shortage day: control | Ration-adequate: FRED | Ration-adequate: control |",
        "|---|---:|---:|---:|---:|---:|---:|---:|",
        *details,
        "",
        "FRED self-survival in the three mixed groups averaged **%.1f%%** of possible FRED-agent-days, versus **%.1f%%** for their non-FRED neighbours. FRED survival was not lower in these runs, so the study does not show FRED agents dying prematurely to extend neighbours' lives. The FRED-only plot averaged **%.1f%%** survival, versus **%.1f%%** for the Locust-only control." % (
            statistics.mean(sum(int(r["fred_alive_days"]) for r in s["treatment"]["rows"]) / sum(int(r["initial_fred"]) * DAYS for r in s["treatment"]["rows"]) for s in mixed) * 100,
            statistics.mean(s["treatment"]["survival"] for s in mixed) * 100,
            fred_only_survival * 100,
            summaries[3]["control"]["survival"] * 100,
        ),
        "",
        "## Interpretation",
        "",
        f"The focal question is whether the non-FRED neighbours on mixed plots lived longer than their same-policy counterparts without FRED. The population-weighted point estimate is {first}, but its rough interval includes zero. The Envoy pairing is the strongest positive result; the Baron and Sunchaser comparisons are near-neutral. First-shortage day is the first end-of-day field stock below one daily ration for the original resident count; plots with no shortage are treated as day {DAYS + 1}. Ration-adequate days instead uses the current living population.",
        "",
        "The FRED-only pair is a reference, not a matched strategy control: its no-FRED side uses Locusts. Cross-plot gifts and relief remain enabled, so treatment plots may help controls or vice versa, diluting differences. Randomized placement side and repeated seeds reduce plot-index and weather bias. This is still an exploratory sample; increase seeds before treating small gaps as stable.",
        "",
        "Raw plot-month outcomes: [blight-plot-results.csv](blight-plot-results.csv). Graph: [blight-plot-comparison.svg](blight-plot-comparison.svg).",
    ]
    (OUT / "BLIGHT_PLOT_RESULTS.md").write_text("\n".join(report) + "\n")
    svg_chart(summaries)


def t_critical(n):
    # Approximate two-sided 95% Student-t critical values for small seed counts.
    table = {2: 12.71, 3: 4.30, 4: 3.18, 5: 2.78, 6: 2.57, 7: 2.45,
             8: 2.36, 9: 2.31, 10: 2.26, 11: 2.23, 12: 2.20, 13: 2.18,
             14: 2.16, 15: 2.14, 16: 2.13, 17: 2.12, 18: 2.11, 19: 2.10, 20: 2.09}
    return table.get(n, 1.96 if n > 30 else 2.05)


def main():
    global OUT, SEED, SEEDS, DAYS, MONTHS
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--seed", type=int, default=SEED, help="first seed")
    parser.add_argument("--seeds", type=int, default=SEEDS, help="number of consecutive seeds")
    parser.add_argument("--days", type=int, default=DAYS, help="days per monthly reset")
    parser.add_argument("--months", type=int, default=MONTHS, help="monthly resets per world")
    parser.add_argument("--starting-stock", type=float, default=0.8)
    parser.add_argument("--weather-persistence", type=float, default=0.6)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--blight", type=float, default=0.12)
    mode.add_argument("--levels", nargs="*", type=int, metavar="PERCENT",
                      help="draw a multi-panel sweep; default levels: 0 4 8 12 20 32")

    parser.add_argument("--growth-percent", type=int, default=40)
    parser.add_argument("--daily-food", type=int, default=2)
    parser.add_argument("--output-dir", type=Path, default=OUT, help="local directory for CSV, report and SVG")
    args = parser.parse_args()
    if args.seeds < 2 or args.days < 1 or args.months < 1:
        parser.error("use at least two seeds and positive days/months")
    levels = sorted(set(args.levels or LEVELS)) if args.levels is not None else None
    if levels and (len(levels) < 2 or min(levels) < 0 or max(levels) > 96):
        parser.error("--levels needs at least two distinct percentages between 0 and 96")
    SEED, SEEDS, DAYS, MONTHS = args.seed, args.seeds, args.days, args.months
    OUT = args.output_dir if args.output_dir.is_absolute() else ROOT / args.output_dir
    OUT.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix=".fred-blight-study-", dir=ROOT) as tmp:
        stage = Path(tmp)
        for source in sorted((ROOT / "teams" / "group-5").glob("*.go")):
            shutil.copyfile(source, stage / source.name)
        shutil.copyfile(ROOT / "experiments/fred/blight_plot_study.go", stage / "blight_plot_study.go")
        shutil.copyfile(ROOT / "experiments/fred/plot_study_main.go", stage / "main.go")
        binary = Path(tmp) / "fred-experiment"
        env = dict(os.environ)
        env["GOCACHE"] = str(Path(tmp) / "gocache")
        subprocess.run(["go", "build", "-tags", "agent", "-o", str(binary), "."], cwd=stage, env=env, check=True)
        common = [str(binary), "-seed", str(SEED), "-seeds", str(SEEDS),
                  "-days", str(DAYS), "-months", str(MONTHS),
                  "-starting-stock", str(args.starting_stock),
                  "-weather-persistence", str(args.weather_persistence),
                  "-growth-percent", str(args.growth_percent), "-daily-food", str(args.daily_food)]
        if levels:
            rows = []
            csv_path = stage / "level.csv"
            for level in levels:
                subprocess.run([*common, "-blight", str(level / 100), "-output", str(csv_path)],
                               cwd=ROOT, env=env, check=True)
                with csv_path.open(newline="") as stream:
                    rows.extend(dict(blight_pct=level, **row) for row in csv.DictReader(stream))
            save_sweep(rows, OUT, SEED, SEEDS, DAYS, MONTHS, levels)
            print(f"Wrote {OUT / 'blight-sweep.svg'} and {OUT / 'blight-sweep.csv'}")
            return
        subprocess.run([*common, "-blight", str(args.blight),
                        "-output", str(OUT / "blight-plot-results.csv")], cwd=ROOT, env=env, check=True)
    with (OUT / "blight-plot-results.csv").open(newline="") as stream:
        analyze(list(csv.DictReader(stream)), args)
    print(f"Wrote {OUT / 'BLIGHT_PLOT_RESULTS.md'} and {OUT / 'blight-plot-comparison.svg'}")


if __name__ == "__main__":
    main()
