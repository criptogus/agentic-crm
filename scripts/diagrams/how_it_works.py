#!/usr/bin/env python3
"""Render the README "How it works" diagram as two SVG files.

GitHub serves README images through <img>, so the diagram is plain SVG text and
shapes, with no web fonts, scripts or foreignObject. One file is drawn for the
light theme and one for the dark theme; the README picks the right one with
<picture> and prefers-color-scheme.

Usage: python3 scripts/diagrams/how_it_works.py   (writes docs/assets/)
"""

from pathlib import Path
from xml.sax.saxutils import escape

ROOT = Path(__file__).resolve().parents[2]
OUT = ROOT / "docs" / "assets"

FONT = "-apple-system,BlinkMacSystemFont,'Segoe UI','Noto Sans',Helvetica,Arial,sans-serif"

PALETTES = {
    "light": {
        "text": "#1F2328",
        "muted": "#59636E",
        "arrow": "#57606A",
        "card": "#FFFFFF",
        "owner": ("#FFF8E6", "#C2700A"),
        "agent": ("#EEF4FF", "#1F5FD6"),
        "crm": ("#EAFBF4", "#0B7A68"),
        "badge_text": "#FFFFFF",
        "loop_bg": "#FFFFFF",
    },
    "dark": {
        "text": "#E6EDF3",
        "muted": "#9AA4AF",
        "arrow": "#8B949E",
        "card": "#161B22",
        "owner": ("#2A2213", "#F2A93B"),
        "agent": ("#111D31", "#6FA8FF"),
        "crm": ("#0E2622", "#3DD6BB"),
        "badge_text": "#0D1117",
        "loop_bg": "#0D1117",
    },
}

WIDTH, HEIGHT = 1000, 452
LANE_X, LANE_W, LANE_H = 8, 984, 112
LANES = {
    "owner": (16, "You, the owner", "approve in the owner console"),
    "agent": (136, "Your agents", "GrokBot, Claude or any MCP client: they bring the model and the connectors"),
    "crm": (256, "Agentic CRM", "state, evidence and rules on your machine, with no model inside"),
}
CARD_W, CARD_H, GAP, START_X = 124, 62, 16, 18

# (lane, title, line 1, line 2, dashed)
STEPS = [
    ("crm", "Wake", "Worker sees due", "work; no tokens", False),
    ("agent", "Read", "Focused context,", "16 KiB by default", False),
    ("agent", "Plan", "The action, with", "a retry key", False),
    ("owner", "Approve", "The exact text,", "if policy asks", True),
    ("crm", "Clear", "Policy checks,", "one dispatch", False),
    ("agent", "Send", "Through its own", "connector", False),
    ("crm", "Record", "Outcome and", "receipt saved", False),
]


def card_box(i):
    lane, *_ = STEPS[i]
    x = START_X + i * (CARD_W + GAP)
    y = LANES[lane][0] + 40
    return x, y


def cy(i):
    return card_box(i)[1] + CARD_H / 2


def text(x, y, s, size, fill, weight="400", anchor="start"):
    return (
        f'<text x="{x}" y="{y}" font-family="{FONT}" font-size="{size}" '
        f'font-weight="{weight}" fill="{fill}" text-anchor="{anchor}">{escape(s)}</text>'
    )


def plate(x, y, w, fill, h=20):
    """A background-coloured plate so a line passing behind a label stays out of its way."""
    return f'<rect x="{x}" y="{y}" width="{w}" height="{h}" fill="{fill}"/>'


def render(name, p):
    out = [
        f'<svg xmlns="http://www.w3.org/2000/svg" width="{WIDTH}" height="{HEIGHT}" '
        f'viewBox="0 0 {WIDTH} {HEIGHT}" role="img" aria-labelledby="t d">',
        "<title id=\"t\">How Agentic CRM works</title>",
        '<desc id="d">Seven steps across three lanes. 1 Wake: the CRM worker sees due work '
        "without using a model. 2 Read: the agent asks for focused context. 3 Plan: the agent "
        "plans the action with a retry key. 4 Approve: in approval mode the owner approves the "
        "exact text; in autonomous mode this step is skipped. 5 Clear: the CRM checks policy and "
        "allows one dispatch. 6 Send: the agent sends through its own connector. 7 Record: the "
        "outcome and receipt are saved. When no work is left, the agent stops until the next wake.</desc>",
        "<defs>",
        f'<marker id="a" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" '
        f'orient="auto-start-reverse"><path d="M0,0 L10,5 L0,10 z" fill="{p["arrow"]}"/></marker>',
        "</defs>",
    ]

    # Lanes.
    for key, (top, _label, _sub) in LANES.items():
        fill, accent = p[key]
        out.append(
            f'<rect x="{LANE_X}" y="{top}" width="{LANE_W}" height="{LANE_H}" rx="12" '
            f'fill="{fill}" stroke="{accent}" stroke-opacity="0.35"/>'
        )

    # Connections between consecutive steps (elbow lines in the gaps).
    def link(i, dashed=False):
        x1 = card_box(i)[0] + CARD_W
        x2 = card_box(i + 1)[0]
        xm = x1 + GAP / 2
        y1, y2 = cy(i), cy(i + 1)
        d = f"M{x1},{y1} H{xm} V{y2} H{x2 - 1}" if y1 != y2 else f"M{x1},{y1} H{x2 - 1}"
        dash = ' stroke-dasharray="5 4"' if dashed else ""
        out.append(
            f'<path d="{d}" fill="none" stroke="{p["arrow"]}" stroke-width="1.6"{dash} '
            f'marker-end="url(#a)"/>'
        )

    for i in range(len(STEPS) - 1):
        link(i, dashed=i in (2, 3))

    # Autonomous mode: Plan goes straight to Clear without the owner.
    px = card_box(2)[0] + CARD_W / 2
    py = card_box(2)[1] + CARD_H
    clear_x = card_box(4)[0]
    yy = cy(4) + 16
    out.append(
        f'<path d="M{px},{py} V{yy} H{clear_x - 1}" fill="none" stroke="{p["arrow"]}" '
        f'stroke-width="1.6" stroke-dasharray="2 4" stroke-linecap="round" marker-end="url(#a)"/>'
    )
    out.append(text(card_box(3)[0] + CARD_W / 2, yy - 8, "autonomous mode", 12, p["muted"], "600", "middle"))

    # Lane labels, drawn over the lines.
    for key, (top, label, sub) in LANES.items():
        fill, accent = p[key]
        label_w = 8.4 * len(label) + 14
        sub_w = 6.4 * len(sub)
        out.append(plate(LANE_X + 10, top + 9, label_w + sub_w + 8, fill))
        out.append(text(LANE_X + 14, top + 24, label, 14, accent, "700"))
        out.append(text(LANE_X + 14 + label_w, top + 24, sub, 12, p["muted"]))

    # Cards.
    for i, (lane, title, l1, l2, dashed) in enumerate(STEPS):
        x, y = card_box(i)
        accent = p[lane][1]
        dash = ' stroke-dasharray="6 4"' if dashed else ""
        out.append(
            f'<rect x="{x}" y="{y}" width="{CARD_W}" height="{CARD_H}" rx="10" '
            f'fill="{p["card"]}" stroke="{accent}" stroke-width="1.6"{dash}/>'
        )
        out.append(f'<circle cx="{x + 18}" cy="{y + 18}" r="10" fill="{accent}"/>')
        out.append(text(x + 18, y + 22.5, str(i + 1), 12, p["badge_text"], "700", "middle"))
        out.append(text(x + 34, y + 23, title, 15, p["text"], "700"))
        out.append(text(x + 12, y + 42, l1, 12, p["muted"]))
        out.append(text(x + 12, y + 56, l2, 12, p["muted"]))

    # Loop back from Record to Wake.
    bottom = LANES["crm"][0] + LANE_H
    ly = bottom + 30
    rx = card_box(6)[0] + CARD_W / 2
    wx = card_box(0)[0] + CARD_W / 2
    out.append(
        f'<path d="M{rx},{card_box(6)[1] + CARD_H} V{ly} H{wx} V{card_box(0)[1] + CARD_H + 1}" '
        f'fill="none" stroke="{p["arrow"]}" stroke-width="1.6" marker-end="url(#a)"/>'
    )
    msg = "Nothing left to do? The agent stops until the worker wakes it again."
    mw = 6.6 * len(msg) + 24
    out.append(
        f'<rect x="{WIDTH / 2 - mw / 2}" y="{ly - 13}" width="{mw}" height="26" rx="13" '
        f'fill="{p["loop_bg"]}" stroke="{p["arrow"]}" stroke-opacity="0.5"/>'
    )
    out.append(text(WIDTH / 2, ly + 4.5, msg, 13, p["text"], "600", "middle"))

    # Legend.
    lg = HEIGHT - 14
    out.append(
        f'<line x1="22" y1="{lg - 4}" x2="52" y2="{lg - 4}" stroke="{p["arrow"]}" '
        f'stroke-width="1.6" stroke-dasharray="5 4"/>'
    )
    out.append(text(60, lg, "approval mode only", 12, p["muted"]))
    out.append(
        f'<line x1="200" y1="{lg - 4}" x2="230" y2="{lg - 4}" stroke="{p["arrow"]}" '
        f'stroke-width="1.6" stroke-dasharray="2 4" stroke-linecap="round"/>'
    )
    out.append(text(238, lg, "autonomous mode: the CRM clears the action under your rules", 12, p["muted"]))

    out.append("</svg>")
    path = OUT / f"how-it-works-{name}.svg"
    path.write_text("\n".join(out) + "\n", encoding="utf-8")
    return path


def main():
    OUT.mkdir(parents=True, exist_ok=True)
    for name, palette in PALETTES.items():
        print(render(name, palette).relative_to(ROOT))


if __name__ == "__main__":
    main()
