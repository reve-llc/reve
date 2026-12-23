"""Advisory Impeccable trial. Run from the repository root with Chrome installed."""

from collections import Counter
from pathlib import Path
import json
import re
import shutil
import subprocess
import sys
import tempfile
import time

engine = Path(sys.argv[1]).resolve()
root = Path.cwd()
prototype = root / "prototype/reve-android"
start = time.monotonic()


def detect(target, cwd=root):
    run = subprocess.run(
        [engine, "detect", "--json", "--viewport", "390x844", target],
        cwd=cwd, stdout=subprocess.PIPE, timeout=40,
    )
    findings = json.loads(run.stdout)
    if run.returncode not in (0, 2) or not isinstance(findings, list) or (run.returncode and not findings):
        raise RuntimeError(f"Detector incomplete for {target}")
    if target == prototype and findings:
        print("- Static findings in the shared prototype")
        for item in findings:
            path = Path(item["file"]).name
            print(f"  - {path} line {item['line']} — {item['antipattern']}")
    return Counter(item["antipattern"] for item in findings)


def report(label, findings):
    counts = ", ".join(f"{name} ({n})" for name, n in sorted(findings.items()))
    print(f"- {label} — {counts or 'no findings'}")


def controls(temp):
    html = temp / "control.html"
    html.write_text('<!doctype html><html lang="en"><title>Reve</title><h1>Property jobs</h1></html>')
    baseline = detect(html)
    report("Plain heading", baseline)
    gradient = "background:linear-gradient(90deg,red,blue);background-clip:text;color:transparent"
    html.write_text(html.read_text().replace("<h1>", f'<h1 style="{gradient}">'))
    regression = detect(html)
    report("Intentional gradient heading", regression)
    if baseline or not regression["gradient-text"]:
        raise RuntimeError("Unexpected detector controls")
    kotlin = temp / "Probe.kt"
    kotlin.write_text('''@Composable fun Probe() {
        Text("Property jobs", style = TextStyle(brush = Brush.linearGradient(listOf(Color.Red, Color.Blue))))
    }''')
    if not detect(kotlin)["gradient-text"]:
        print("- Missed the intentional gradient in Compose. Native coverage unverified.")
    native = root / "android/app/src/main/java"
    count = len(list(native.rglob("*.kt")))
    if count:
        print(f"- Compose — {count} Kotlin files present. Native rendering unsupported. Manual review required.")
        results = detect(native)
        if results:
            report("Native source matches", results)
    else:
        print("- Compose — zero Kotlin files found. No native coverage.")


def render(temp, design, theme, master):
    # Check the actual variant and CSS values, independently of detector findings.
    page = temp / "phone/index.html"
    url = f"{page.as_uri()}?design={design}&theme={theme}"
    dom = subprocess.run(
        ["google-chrome", "--headless", "--disable-gpu", f"--user-data-dir={temp}/chrome",
         "--window-size=390,844", "--dump-dom", url],
        stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, timeout=25, check=True,
    ).stdout
    prefix = "dark-" if theme == "dark" else ""
    colors = dict(re.findall(r'^  ([a-z-]+): "(#[0-9a-fA-F]+)"', (master / "DESIGN.md").read_text(), re.M))
    if f'data-design="{design}"' not in dom or f'data-theme="{theme}"' not in dom or 'data-rendered="yes"' not in dom:
        raise RuntimeError(f"Prototype did not render {design} {theme}")
    results = detect(url, master)
    for token in ("surface", "ink", "mast", "active"):
        if f'data-{token}="{colors[prefix + token]}"' not in dom:
            results[f"{token} differs from DESIGN.md"] += 1
    report(f"{design} {theme} at 390 × 844", results)


print("## Impeccable design trial")
with tempfile.TemporaryDirectory() as directory:
    temp = Path(directory)
    controls(temp)
    if (prototype / "index.html").is_file():
        report("Shared prototype source", detect(prototype))
        shutil.copytree(prototype, temp / "phone")
        with (temp / "phone/index.html").open("a") as page:
            page.write('''<script>
            addEventListener("load", () => {
              const root = document.documentElement;
              if (document.querySelector("#screen")?.innerText.trim()) root.dataset.rendered = "yes";
              for (const token of ["surface", "ink", "mast", "active"])
                root.dataset[token] = getComputedStyle(root).getPropertyValue("--" + token).trim();
            });
            </script>''')
        for design, master in [("handover", root), ("orchard", root / "docs/orchard")]:
            for theme in ("light", "dark"):
                render(temp, design, theme, master)
    else:
        print("- Zero prototype entry pages found. Browser checks skipped.")
print(f"\nElapsed {time.monotonic() - start:.1f} seconds. Advisory only.")
