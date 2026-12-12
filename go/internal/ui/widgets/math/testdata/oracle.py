"""Run the installed KaTeX CLI and measure its HTML in headless Chromium."""
import concurrent.futures
import json
import os
from pathlib import Path
import subprocess
import sys

from playwright.sync_api import sync_playwright

root = Path(__file__).resolve().parents[6]
out = Path(sys.argv[1])
corpus = json.loads(Path(__file__).with_name("corpus.json").read_text())


def render(item):
    cmd = [root / "node_modules/.bin/katex", "-F", "html"]
    if item["display"]:
        cmd.append("-d")
    html = subprocess.check_output(cmd, input=item["tex"], text=True).strip()
    return '<section><i></i>' + html + '</section>'


with concurrent.futures.ThreadPoolExecutor(3) as pool:
    content = "".join(pool.map(render, corpus))
css = (root / "node_modules/katex/dist/katex.css").as_uri()
page_path = out / "oracle.html"
page_path.write_text(f"""<!doctype html><meta charset="utf-8"><link rel=stylesheet href="{css}">
<style>body{{margin:0;font:15px/0 serif;-webkit-font-smoothing:antialiased}}
section{{padding-left:8px;height:112px;white-space:nowrap}}
i{{display:inline-block;height:56px}}
.katex-display,.katex-display>.katex,.katex-display>.katex>.katex-html{{display:inline;margin:0}}
section .katex-display>.katex, .katex{{display:inline-block}}</style>{content}""")
with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path=os.getenv("CHROME"), headless=True, args=["--force-device-scale-factor=2"])
    page = browser.new_page(viewport={"width": 400, "height": 1120}, device_scale_factor=2)
    page.goto(page_path.as_uri())
    page.locator(".katex").last.wait_for()
    page.screenshot()
    for start in range(0, len(corpus), 40):
        page.screenshot(path=out / f"{start // 40}.png", full_page=True,
                        clip=dict(x=0, y=112*start, width=400, height=112*min(40, len(corpus)-start)))
    for i, node in enumerate(page.locator(".katex").all()):
        b = node.bounding_box()
        corpus[i].update(width=b["width"]*2, height=(112*i+56-b["y"])*2,
                         depth=(b["y"]+b["height"]-112*i-56)*2)
    print(browser.version)
    browser.close()
(out / "oracle.json").write_text(json.dumps(corpus))
