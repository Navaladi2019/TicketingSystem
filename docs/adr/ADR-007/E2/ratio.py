"""Ratios behind ADR-007-E2. Run from the repository root: python -I docs/adr/ADR-007/E2/ratio.py"""
import json

T = json.load(open("tokens/defaults.json", encoding="utf-8"))


def lum(h):
    h = h.lstrip("#")
    h = "".join(c * 2 for c in h) if len(h) == 3 else h
    ch = [int(h[i : i + 2], 16) / 255 for i in (0, 2, 4)]
    r, g, b = [c / 12.92 if c <= 0.03928 else ((c + 0.055) / 1.055) ** 2.4 for c in ch]
    return 0.2126 * r + 0.7152 * g + 0.0722 * b


def ratio(a, b):
    hi, lo = sorted((lum(a), lum(b)), reverse=True)
    return round((hi + 0.05) / (lo + 0.05), 2)


AA = [("on-accent", "accent"), ("accent-text", "surface"), ("accent-text", "bg"), ("accent-text", "accent-subtle"),
      ("text", "surface"), ("text", "bg"), ("text", "accent-subtle"), ("text-2", "surface"), ("text-2", "bg"), ("danger", "surface")]
UI = [("focus", "surface"), ("focus", "bg"), ("border-strong", "surface"), ("border-strong", "bg")]
NEW = ("on-accent", "accent-hover")


def failures(mode, tenant, pairs):
    v = {**T[mode], **{"color-" + k: c for k, c in tenant.items()}}
    out = []
    for (f, b), need in pairs:
        r = ratio(v["color-" + f], v["color-" + b])
        if r < need:
            out.append(f"{f}/{b} {r} (needs {need})")
    return out


old = [(p, 4.5) for p in AA] + [(p, 3) for p in UI]
new = [old[0], (NEW, 4.5), *old[1:]]
print("1. The defaults on the new pair")
for m in ("light", "dark"):
    print(f"   {m}: {ratio(T[m]['color-on-accent'], T[m]['color-accent-hover'])}; all {len(new)} pairs: {failures(m, {}, new) or 'pass'}")
print("2. Themes, light mode: failures on the 14-pair list -> on the 15-pair list")
for name, t in {
    "yellow accent, black text, default hover": {"accent": "#ffd400", "on-accent": "#000000"},
    "the same with a yellow hover": {"accent": "#ffd400", "on-accent": "#000000", "accent-hover": "#e6bf00"},
    "yellow accent only (white text)": {"accent": "#ffd400"},
    "teal accent only (the e2e theme)": {"accent": "#0f766e"},
    "blue accent, white text (the S50 tests)": {"accent": "#0b5cad", "on-accent": "#ffffff"},
}.items():
    print(f"   {name}: {failures('light', t, old) or 'pass'} -> {failures('light', t, new) or 'pass'}")
print("3. Every on-accent grey that passes on some accent but fails on the default hover")
greys = ["#" + f"{i:02x}" * 3 for i in range(256)]
for m in ("light", "dark"):
    bad = [g for g in greys if ratio(g, T[m]["color-accent-hover"]) < 4.5]
    print(f"   {m}: {bad[0]} to {bad[-1]}, worst {min(ratio(g, T[m]['color-accent-hover']) for g in bad)}")
print("4. Not covered: `text` on `surface-sunken` (hover of outline buttons), worst grey text, surface and bg that pass the list")
for m in ("light", "dark"):
    best = None
    for s in greys:
        if failures(m, {"surface": s, "bg": s, "text": "#000000" if m == "light" else "#ffffff",
                        "accent-text": "#000000" if m == "light" else "#ffffff", "focus": "#000000" if m == "light" else "#ffffff"}, new):
            continue
        for g in greys:
            base = {"surface": s, "bg": s, "text": g, "accent-text": "#000000" if m == "light" else "#ffffff", "focus": "#000000" if m == "light" else "#ffffff"}
            if not failures(m, base, new):
                r = ratio(g, T[m]["color-surface-sunken"])
                if best is None or r < best[0]:
                    best = (r, g, s)
    print(f"   {m}: {best[0]} (text {best[1]} on surface/bg {best[2]})")
print("5. Not covered: `text` on the see-through dark background of an outline button (border-strong at 30% at rest, 50% on hover)")


def over(top, alpha, under):
    c = [round(int(top[i : i + 2], 16) * alpha + int(under[i : i + 2], 16) * (1 - alpha)) for i in (1, 3, 5)]
    return "#" + "".join(f"{x:02x}" for x in c)


D = T["dark"]
weakest = next(g for g in greys if not failures("dark", {"text": g}, new))
for name, text in (("default text", D["color-text"]), ("weakest grey text that passes the list", weakest)):
    print(f"   {name} {text}: rest {ratio(text, over(D['color-border-strong'], 0.3, D['color-bg']))}, hover {ratio(text, over(D['color-border-strong'], 0.5, D['color-bg']))}")
print("6. Greys that reach 4.5 as a hover colour with both our button text and the tenant's")
for ours, theirs in (("#ffffff", "#000000"), ("#ffffff", "#111111"), (D["color-on-accent"], "#ffffff")):
    print(f"   ours {ours}, tenant's {theirs}: {[g for g in greys if ratio(ours, g) >= 4.5 and ratio(theirs, g) >= 4.5] or 'none'}")
print("7. Not covered: part 4 again, with `accent-subtle` set to the surface colour too")
for m in ("light", "dark"):
    far = "#000000" if m == "light" else "#ffffff"
    found = []
    for s in greys:
        base = {"surface": s, "bg": s, "accent-subtle": s, "accent-text": far, "focus": far}
        if failures(m, {**base, "text": far}, new):
            continue
        found += [(ratio(g, T[m]["color-surface-sunken"]), g, s) for g in greys if not failures(m, {**base, "text": g}, new)]
    print("   {}: {} (text {} on {})".format(m, *min(found)))
