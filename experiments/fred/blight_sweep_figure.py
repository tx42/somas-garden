"""Render the matched-plot blight sweep as a standalone SVG."""

import csv
import statistics
from xml.sax.saxutils import escape

LEVELS = [0, 4, 8, 12, 20, 32]
LABELS = ["Envoys", "Barons", "Sunchasers", "FRED vs Locusts"]
COLORS = ["#11735d", "#9a526c"]


def metrics(rows, pair, days):
    def total(field):
        return sum(int(r[field]) for r in rows)
    initial = "initial_other" if pair < 3 else "initial_residents"
    alive = "other_alive_days" if pair < 3 else "alive_agent_days"
    shortage = [int(r["first_scarcity_day"]) for r in rows]
    return (100*total(alive)/(days*total(initial)),
            statistics.mean(d if d >= 0 else days+1 for d in shortage),
            100*total("ration_adequate_days")/total("occupied_days"))


def save_sweep(rows, out, seed, seeds, days, months, levels):
    keys = {(int(r["blight_pct"]), int(r["seed"]), int(r["month"]), int(r["plot"])) for r in rows}
    if len(keys) != len(rows) or len(rows) != len(levels)*seeds*months*8:
        raise ValueError("Incomplete or duplicate plot-month data in blight sweep")
    out.mkdir(parents=True, exist_ok=True)
    with (out/"blight-sweep.csv").open("w", newline="") as stream:
        writer = csv.DictWriter(stream, rows[0].keys())
        writer.writeheader()
        writer.writerows(rows)
    parts = ['<svg xmlns="http://www.w3.org/2000/svg" width="1400" height="880" viewBox="0 0 1400 880">',
             '<rect width="1400" height="880" fill="#fbfaf7"/>',
             '<g font-family="Arial, sans-serif" fill="#203934">']
    def text(x,y,s,size=14,anchor="start",bold=False):
        parts.append(f'<text x="{x}" y="{y}" font-size="{size}" text-anchor="{anchor}" font-weight="{700 if bold else 400}">{escape(str(s))}</text>')
    def line(x,y,x2,y2,color,width=1,dash=""):
        parts.append(f'<line x1="{x}" y1="{y}" x2="{x2}" y2="{y2}" stroke="{color}" stroke-width="{width}" stroke-dasharray="{dash or "none"}"/>')
    text(48,54,"How blight changes plot survival and food supply",36,bold=True)
    text(50,86,f"Matched plots  ·  {seeds} seeds starting at {seed}  ·  {months} months per seed  ·  {days} days per month",18)
    for i,label in enumerate(["FRED present", "Control"]):
        x=1000+i*190
        line(x,81,x+36,81,COLORS[i],3,"6 4" if i else "")
        text(x+43,86,label,16)
    for pair,label in enumerate(LABELS):
        left=73+pair*338
        text(left,139,label,24,bold=True)
        text(left,165,["3 FRED + 5 Envoys / 8 Envoys","3 FRED + 8 Barons / 11 Barons",
                       "3 FRED + 10 Sunchasers / 13 Sunchasers","8 FRED / 8 Locusts"][pair],15)
        for k,title in enumerate(["Neighbour survival (%)" if pair<3 else "Resident survival (%)",
                                  "Day of first shortage","Ration-adequate days (%)"]):
            top=216+k*177
            text(left,top-12,title,16,bold=True)
            ceiling=days+1 if k==1 else 100
            def X(v):return left+(v-min(levels))*268.8/(max(levels)-min(levels))
            def Y(v):return top+115-115*v/ceiling
            for tick in ([0, (days+1)//2, days+1] if k==1 else [0,50,100]):
                line(left,Y(tick),X(max(levels)),Y(tick),"#d7ded9")
                text(left-7,Y(tick)+4,tick,12,"end")
            for i,col in enumerate(COLORS):
                points=[]
                for level in levels:
                    subset=[r for r in rows if int(r["pair"])==pair and int(r["blight_pct"])==level and (r["group"]=="control")==bool(i)]
                    points.append((X(level),Y(metrics(subset,pair,days)[k])))
                for a,b in zip(points,points[1:]):
                    line(*a,*b,col,2.8,"6 4" if i else "")
                for x,y in points:
                    parts.append(f'<circle cx="{x}" cy="{y}" r="{3 if i else 4.5}" fill="{col if i else "#fbfaf7"}" stroke="{col}"/>')
            if k==2:
                for level in levels:text(X(level),top+136,level,13,"middle")
    text(700,737,"Daily blight chance on eligible plots (%)",18,"middle",True)
    text(50,781,"Survival is the share of possible resident-days alive. The first three columns track the named neighbours; the fourth tracks all residents.",16)
    text(50,809,f"Shortage begins when closing stock cannot feed the original population for one day. Day {days+1} means no shortage within the month.",16)
    text(50,837,"Ration adequacy counts occupied days with enough stock for current residents. All plots share a world and may exchange relief.",16)
    parts.append("</g></svg>")
    (out/"blight-sweep.svg").write_text("\n".join(parts))
