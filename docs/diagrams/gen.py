#!/usr/bin/env python3
"""Build the two README diagrams as .excalidraw files (light + dark).

Usage: python3 gen.py OUTDIR
Writes functional (how a license reaches an employee) and architecture (what
the portal is made of), each as NAME.excalidraw and NAME-dark.excalidraw.
Layout as code: fixed coordinates, fixed seeds, so a second run gives the
same files. Generic labels only: no organization, project or domain name.
"""

import json
import random
import sys

LIGHT = {"bg": "#ffffff", "ink": "#1e1e1e", "muted": "#6b737c", "stop": "#c92a2a"}
DARK = {"bg": "#0d1117", "ink": "#d0d7de", "muted": "#8b949e", "stop": "#ff8787"}
# light fill -> dark fill (same hue, low luminance)
FILLS = {
    "blue": ("#a5d8ff", "#1b3a57"),
    "green": ("#b2f2bb", "#1d4428"),
    "teal": ("#c3fae8", "#143f37"),
    "red": ("#ffc9c9", "#562525"),
    "violet": ("#d0bfff", "#35275c"),
    "yellow": ("#ffec99", "#4a3f12"),
    "gray": ("#e9ecef", "#262c33"),
    "none": ("transparent", "transparent"),
}
EXCALIFONT = 5
CHAR_W = 0.5  # average glyph width / font size, enough to size free text


class Scene:
    def __init__(self, dark):
        self.dark = dark
        self.pal = DARK if dark else LIGHT
        self.els = []
        self.n = 0
        self.rnd = random.Random(42)

    def _base(self, kind, x, y, w, h, **kw):
        self.n += 1
        el = {
            "id": f"{kind[:2]}{self.n}",
            "type": kind,
            "x": x,
            "y": y,
            "width": w,
            "height": h,
            "angle": 0,
            "strokeColor": self.pal["ink"],
            "backgroundColor": "transparent",
            "fillStyle": "solid",
            "strokeWidth": 2,
            "strokeStyle": "solid",
            "roughness": 1,
            "opacity": 100,
            "groupIds": [],
            "frameId": None,
            "roundness": None,
            "seed": self.rnd.randint(1, 2**31 - 1),
            "version": 1,
            "versionNonce": self.rnd.randint(1, 2**31 - 1),
            "isDeleted": False,
            "boundElements": [],
            "updated": 1,
            "link": None,
            "locked": False,
        }
        el.update(kw)
        self.els.append(el)
        return el

    def text(self, x, y, s, size=20, align="left", w=None, color=None, container=None, valign="top"):
        lines = s.split("\n")
        h = len(lines) * size * 1.25
        if w is None:
            w = max(len(line) for line in lines) * size * CHAR_W
        return self._base(
            "text",
            x,
            y,
            w,
            h,
            text=s,
            originalText=s,
            fontSize=size,
            fontFamily=EXCALIFONT,
            textAlign=align,
            verticalAlign=valign,
            containerId=container,
            lineHeight=1.25,
            autoResize=True,
            strokeColor=self.pal.get(color, color) or self.pal["ink"],
        )

    def note(self, x, y, s, size=18, color="muted"):
        return self.text(x, y, s, size=size, color=color)

    def box(self, x, y, w, h, label="", fill="gray", size=20, dashed=False, ellipse=False, stroke=None, width=2):
        el = self._base(
            "ellipse" if ellipse else "rectangle",
            x,
            y,
            w,
            h,
            backgroundColor=FILLS[fill][1 if self.dark else 0],
            strokeStyle="dashed" if dashed else "solid",
            strokeWidth=width,
            strokeColor=self.pal.get(stroke, stroke) or self.pal["ink"],
            roundness=None if ellipse else {"type": 3},
        )
        if label:
            th = (label.count("\n") + 1) * size * 1.25
            t = self.text(
                x + 6, y + (h - th) / 2, label, size=size, align="center", w=w - 12, container=el["id"], valign="middle"
            )
            el["boundElements"].append({"type": "text", "id": t["id"]})
        return el

    def frame(self, x, y, w, h, title, size=22, stroke="muted", width=2):
        el = self.box(x, y, w, h, fill="none", dashed=True, stroke=stroke, width=width)
        self.text(x + 14, y + 10, title, size=size, color=stroke)
        return el

    def arrow(self, pts, both=False, dashed=False, start=None, end=None, color=None):
        x0, y0 = pts[0]
        rel = [[px - x0, py - y0] for px, py in pts]
        xs = [p[0] for p in rel]
        ys = [p[1] for p in rel]
        el = self._base(
            "arrow",
            x0,
            y0,
            max(xs) - min(xs),
            max(ys) - min(ys),
            points=rel,
            lastCommittedPoint=None,
            startArrowhead="arrow" if both else None,
            endArrowhead="arrow",
            elbowed=False,
            strokeStyle="dashed" if dashed else "solid",
            strokeColor=self.pal.get(color, color) or self.pal["ink"],
            roundness={"type": 2} if len(pts) == 2 else None,
            startBinding=None,
            endBinding=None,
        )
        for key, tgt in (("startBinding", start), ("endBinding", end)):
            if tgt is not None:
                el[key] = {"elementId": tgt["id"], "focus": 0, "gap": 4}
                tgt["boundElements"].append({"type": "arrow", "id": el["id"]})
        return el

    def doc(self):
        return {
            "type": "excalidraw",
            "version": 2,
            "source": "https://excalidraw.com",
            "elements": self.els,
            "appState": {"viewBackgroundColor": self.pal["bg"], "gridSize": None},
            "files": {},
        }


def functional(dark):
    """The path of one license: request, checks, grant, removal, next person."""
    s = Scene(dark)
    s.text(40, 20, "GCA License Portal: how a license reaches an employee", size=30)
    s.note(40, 66, "solid: in the portal    dashed: outside it")
    left, mid, right, w, h = 40, 400, 760, 250, 100
    y1, y2, y3, y4, y5 = 116, 286, 476, 646, 816

    who = s.box(left, y1, w, h, "Employee\nneeds a license", fill="blue", ellipse=True, dashed=True)
    iap = s.box(mid, y1, w, h, "Google sign-in\nIdentity-Aware Proxy", fill="gray", dashed=True)
    form = s.box(right, y1, w, h, "Request form\ntraining, duration,\nusage details", fill="blue")

    admin = s.box(left, y2, w, h, "Administrator\napproves or rejects", fill="violet", ellipse=True, dashed=True)
    esc = s.box(mid, y2, w, h, "Escalation\nwith a written reason", fill="violet")
    check = s.box(right, y2, w, h, "Directory check\nis the role code in\nthe allowlist?", fill="yellow")

    queue = s.box(mid, y3, w, h, "Waiting list\nserved when seats\nare freed", fill="red")
    seat = s.box(right, y3, w, h, "Seat check\nis a seat free\nin the pool?", fill="yellow")

    buf = s.box(mid, y4, w, h, "Buffer\nseat kept, retried\nin the background", fill="red")
    grant = s.box(right, y4, w, h, "Grant\nGemini IAM roles,\nthen the license", fill="green")

    purge = s.box(mid, y5, w, h, "Purge\nexpired or unused\nlicenses removed", fill="red")
    active = s.box(right, y5, w, h, "License active\nconfirmation e-mail", fill="green", width=4)

    s.arrow([(left + w, y1 + 50), (mid, y1 + 50)], start=who, end=iap)
    s.arrow([(mid + w, y1 + 50), (right, y1 + 50)], start=iap, end=form)
    s.arrow([(885, y1 + h), (885, y2)], start=form, end=check)

    s.arrow([(right, y2 + 50), (mid + w, y2 + 50)], start=check, end=esc)
    s.text(mid + w + 6, y2 - 4, "not\neligible", size=18, w=98, align="center")
    s.arrow([(mid, y2 + 50), (left + w, y2 + 50)], start=esc, end=admin)
    s.arrow([(885, y2 + h), (885, y3)], start=check, end=seat)
    s.text(900, y2 + h + 32, "eligible", size=18)
    s.arrow([(165, y2 + h), (165, y2 + h + 45), (820, y2 + h + 45), (820, y3)], start=admin, end=seat)
    s.text(182, y2 + h + 14, "approved", size=18)

    s.arrow([(right, y3 + 32), (mid + w, y3 + 32)], start=seat, end=queue)
    s.text(mid + w + 6, y3 - 2, "none free", size=18, w=98, align="center")
    s.arrow([(mid + w, y3 + 70), (right, y3 + 70)], start=queue, end=seat)
    s.text(mid + w + 6, y3 + 76, "next one", size=18, w=98, align="center")
    s.arrow([(885, y3 + h), (885, y4)], start=seat, end=grant)
    s.text(900, y3 + h + 22, "reserved", size=18)

    s.arrow([(right, y4 + 32), (mid + w, y4 + 32)], start=grant, end=buf)
    s.text(mid + w + 6, y4 - 4, "timeout", size=18, w=98, align="center")
    s.arrow([(mid + w, y4 + 70), (right, y4 + 70)], start=buf, end=grant)
    s.text(mid + w + 6, y4 + 76, "retry", size=18, w=98, align="center")
    s.arrow([(885, y4 + h), (885, y5)], start=grant, end=active)

    s.arrow([(right, y5 + 50), (mid + w, y5 + 50)], start=active, end=purge)
    s.arrow([(mid, y5 + 50), (310, y5 + 50), (310, y3 + 50), (mid, y3 + 50)], start=purge, end=queue)
    s.text(150, y4 + 24, "the freed seat\ngoes to the\nnext person", size=20, w=146, align="center")
    return s.doc()


def architecture(dark):
    """The repository, the Google Cloud project it deploys to, and what the portal calls."""
    s = Scene(dark)
    s.text(40, 20, "GCA License Portal: what it is made of", size=30)
    s.note(40, 66, "solid: in this repository    dashed: outside it")
    c1, c2, c3, w, h = 60, 400, 740, 250, 100

    s.box(40, 108, 970, 330, fill="none", stroke="muted")
    s.text(56, 118, "This repository", size=22, color="muted")
    a1, a2 = 160, 320
    app = s.box(c1, a1, w, h, "cmd/gcalm/, internal/\none Go binary: pages,\nrules, jobs, clients", fill="blue")
    dock = s.box(c2, a1, w, h, "Dockerfile\none image for the\nservice and the jobs", fill="blue")
    conf = s.box(c3, a1, w, h, "config/\nroles, policy,\nsettings (YAML)", fill="yellow")
    gha = s.box(c1, a2, w, h, ".github/workflows/\nchecks, image to\nGitHub's registry", fill="green")
    gl = s.box(c2, a2, w, h, ".gitlab-ci.yml\nchecks, image,\nkeyless rollout", fill="green")
    tf = s.box(c3, a2, w, h, "deploy/terraform/\nthe whole deployment", fill="violet")
    s.arrow([(c1 + w, a1 + 50), (c2, a1 + 50)], start=app, end=dock)
    s.arrow([(c3, a1 + 50), (c2 + w, a1 + 50)], start=conf, end=dock)
    s.arrow([(525, a1 + h), (525, a2)], start=dock, end=gl)
    s.arrow([(440, a1 + h), (440, a1 + h + 30), (185, a1 + h + 30), (185, a2)], start=dock, end=gha)
    s.text(540, a1 + h + 18, "built by", size=18)

    gcp = s.frame(40, 510, 970, 420, "Google Cloud project")
    b1, b2 = 570, 730
    reg = s.box(c2, b1, w, 84, "Artifact Registry\nthe deployed image", fill="gray", dashed=True)
    web = s.box(c1, b2, w, 130, "Cloud Run service\ngcalm-web, behind\nIdentity-Aware Proxy", fill="teal", dashed=True)
    sql = s.box(c2, b2, w, 76, "Cloud SQL\nPostgreSQL", fill="teal", dashed=True)
    sec = s.box(c2, b2 + 102, w, 76, "Secret Manager\nkeys and passwords", fill="teal", dashed=True)
    jobs = s.box(c3, b2, w, 130, "Cloud Run jobs\ngcalm-*, started by\nCloud Scheduler", fill="teal", dashed=True)
    s.arrow([(525, a2 + h), (525, b1)], start=gl, end=reg)
    s.text(540, 462, "pushes", size=18)
    s.arrow([(865, a2 + h), (865, 510)], start=tf, end=gcp)
    s.text(880, 462, "creates", size=18)
    s.arrow([(c2, b1 + 42), (185, b1 + 42), (185, b2)], start=reg, end=web)
    s.arrow([(c2 + w, b1 + 42), (865, b1 + 42), (865, b2)], start=reg, end=jobs)
    s.text(200, b1 + 54, "scripts/rollout.sh", size=18)
    s.arrow([(c1 + w, b2 + 38), (c2, b2 + 38)], both=True, start=web, end=sql)
    s.arrow([(c3, b2 + 38), (c2 + w, b2 + 38)], both=True, start=jobs, end=sql)
    s.arrow([(c2, b2 + 120), (c1 + w, b2 + 110)], start=sec, end=web)
    s.arrow([(c2 + w, b2 + 120), (c3, b2 + 110)], start=sec, end=jobs)

    d, dw, dh = 1030, 440, 130
    goog = s.box(40, d, dw, dh, "Google APIs\nConsumer Procurement: license pool\nCloud Identity: group with IAM roles",
                 fill="gray", dashed=True)
    yours = s.box(570, d, dw, dh, "Your systems\nenterprise directory, SMTP relay,\nGitLab or Jira (optional)",
                  fill="gray", dashed=True)
    s.arrow([(150, b2 + 130), (150, d)], start=web, end=goog)
    s.arrow([(900, b2 + 130), (900, d)], start=jobs, end=yours)
    s.arrow([(250, b2 + 130), (640, d)], start=web, end=yours)
    s.arrow([(800, b2 + 130), (410, d)], start=jobs, end=goog)
    return s.doc()


def main():
    out = sys.argv[1]
    for name, fn in (("functional", functional), ("architecture", architecture)):
        for dark, suffix in ((False, ""), (True, "-dark")):
            with open(f"{out}/{name}{suffix}.excalidraw", "w") as f:
                json.dump(fn(dark), f, indent=1)
                f.write("\n")


if __name__ == "__main__":
    main()
