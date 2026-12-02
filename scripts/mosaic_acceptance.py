#!/usr/bin/env python3
"""Black-box acceptance driver for the Bayer strip-mosaic workbench.

Uses only the Python standard library. It generates a small deterministic
strip scenario, drives the same multipart/form-data contract the browser UI
uses (field names: file, ruler, id, label, x0, x1, yHint, yTol), and checks:

  * strip registration + automatic placement recovery (truth rows)
  * async build + polling, 16-bit RGBA PNG delivery
  * provenance lookup across an overlap with equal codes
  * replacement creating an exclusive-coverage gap -> blocked delivery
  * the previous successful revision stays downloadable while the new round
    is blocked

The richer narrative (off-by-one seam, two-candidate ambiguity, resolving
supplement, pixel-exact equality with undivided development, 4096 memory
budget) is covered by the Go tests in internal/workbench.

Usage: python3 scripts/mosaic_acceptance.py [base-url]
"""

import json
import struct
import sys
import urllib.request
import uuid

BASE = sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:8167"
FAILURES = []


def check(name, condition, detail=""):
    print(f"{'PASS' if condition else 'FAIL'}  {name}" + (f"  -- {detail}" if detail and not condition else ""))
    if not condition:
        FAILURES.append(name)


def issues_of(view):
    rep = view.get("report") or {}
    return rep.get("issues") or []


def http(method, path, body=None, headers=None, raw=False):
    url = BASE + path
    data = body
    req = urllib.request.Request(url, data=data, method=method, headers=headers or {})
    try:
        with urllib.request.urlopen(req, timeout=60) as resp:
            payload = resp.read()
            status = resp.status
            ctype = resp.headers.get("Content-Type", "")
    except urllib.error.HTTPError as e:
        payload = e.read()
        status = e.code
        ctype = e.headers.get("Content-Type", "") if e.headers else ""
    if raw or "image/png" in ctype:
        return status, payload
    try:
        return status, json.loads(payload.decode("utf-8"))
    except Exception:
        return status, payload


def pgm16(w, h, values, maxval=4095):
    """values: iterable of ints length w*h -> big-endian P5 PGM bytes."""
    head = f"P5\n{w} {h}\n{maxval}\n".encode("ascii")
    pix = bytearray()
    for v in values:
        pix += struct.pack(">H", max(0, min(maxval, int(round(v)))))
    return head + bytes(pix)


def multipart(fields, files):
    """fields: dict[str,str]; files: dict[str,(filename,bytes,content-type)]."""
    boundary = "----mosaic" + uuid.uuid4().hex
    chunks = []
    for key, value in fields.items():
        chunks.append(f"--{boundary}\r\n".encode())
        chunks.append(f'Content-Disposition: form-data; name="{key}"\r\n\r\n'.encode())
        chunks.append(str(value).encode("utf-8"))
        chunks.append(b"\r\n")
    for key, (filename, data, ctype) in files.items():
        chunks.append(f"--{boundary}\r\n".encode())
        chunks.append(
            f'Content-Disposition: form-data; name="{key}"; filename="{filename}"\r\n'.encode()
        )
        chunks.append(f"Content-Type: {ctype}\r\n\r\n".encode())
        chunks.append(data)
        chunks.append(b"\r\n")
    chunks.append(f"--{boundary}--\r\n".encode())
    return b"".join(chunks), {"Content-Type": f"multipart/form-data; boundary={boundary}"}


def build_scene():
    W, H, M = 256, 192, 4095
    full = [0] * (W * H)
    for y in range(H):
        for x in range(W):
            c = (2 * (y % 2) + (x % 2))  # RGGB index parity (pattern string index)
            v = 0.45 + 0.25 * (1 - y / H) + 0.08 * ((x * 7 + y * 13) % 17) / 17
            if c == 1:
                v += 0.04
            if (x + 3 * y) % 29 == 0:
                v = 0.12
            full[y * W + x] = int(v * M)
    ruler = [3800] * (16 * H)
    for yy in range(0, H, 8):
        for x in range(10):
            ruler[yy * 16 + x] = 200
    return W, H, M, full, ruler


def crop(full, W, x0, x1, y0, h):
    out = []
    for r in range(h):
        out.extend(full[(y0 + r) * W + x0:(y0 + r) * W + x1])
    return out


def ruler_crop(ruler, rw, y0, h):
    out = []
    for r in range(h):
        out.extend(ruler[(y0 + r) * rw:(y0 + r + 1) * rw])
    return out


def main():
    W, H, M, full, ruler = build_scene()
    rw = 16
    ruler_pgm = pgm16(rw, H, ruler, M)

    status, sess = http("POST", "/api/mosaic/sessions",
                        json.dumps({"width": W, "height": H,
                                    "settings": {"pattern": "RGGB", "method": "bilinear",
                                                 "black": 0, "white": 1, "red": 1, "blue": 1, "ev": 0}}).encode(),
                        {"Content-Type": "application/json"})
    check("create session", status == 201, f"status={status} body={sess}")
    sid = sess["id"]

    # Ruler reference via multipart.
    body, headers = multipart({}, {"ruler": ("ruler-reference.pgm", ruler_pgm, "image/x-portable-graymap")})
    status, view = http("POST", f"/api/mosaic/sessions/{sid}/ruler", body, headers)
    check("upload ruler reference (multipart)", status == 200 and view.get("rulerRef", {}).get("height") == H,
          f"status={status}")

    strips = [
        ("s1", "顶部条带", 0, W, 0, 80, 0, 2),
        ("s2", "接缝条带", 0, W, 72, 80, 72, 2),
        ("s3", "底部条带", 0, W, 144, 48, 144, 2),
    ]
    for sid_, label, x0, x1, y0, h, hint, tol in strips:
        pix = crop(full, W, x0, x1, y0, h)
        seg = ruler_crop(ruler, rw, y0, h)
        body, headers = multipart(
            {"id": sid_, "label": label, "x0": str(x0), "x1": str(x1),
             "yHint": str(hint), "yTol": str(tol)},
            {"file": (f"{sid_}.pgm", pgm16(x1 - x0, h, pix, M), "image/x-portable-graymap"),
             "ruler": (f"{sid_}-ruler.pgm", pgm16(rw, h, seg, M), "image/x-portable-graymap")},
        )
        status, view = http("POST", f"/api/mosaic/sessions/{sid}/strips", body, headers)
        check(f"register {sid_} via multipart", status == 200, f"status={status} body={str(view)[:200]}")

    status, view = http("GET", f"/api/mosaic/sessions/{sid}")
    rep = view.get("report") or {}
    check("analysis ready", rep.get("status") == "ready", f"status={rep.get('status')} issues={[i['code'] for i in issues_of(view)]}")
    truth = {"s1": 0, "s2": 72, "s3": 144}
    for p in rep.get("placements", []):
        check(f"placement {p['stripId']} y={truth.get(p['stripId'])}",
              p["y0"] == truth.get(p["stripId"]) and p["state"] == "unique",
              f"got y={p['y0']} state={p['state']}")

    # Settings update.
    status, view = http("PUT", f"/api/mosaic/sessions/{sid}/settings",
                        json.dumps({"pattern": "RGGB", "method": "nearest", "black": 0.01,
                                    "white": 1, "red": 1.1, "blue": 1.2, "ev": 0.2}).encode(),
                        {"Content-Type": "application/json"})
    check("update settings", status == 200 and view["settings"]["method"] == "nearest", f"status={status}")
    # Restore neutral bilinear for the reference download check.
    http("PUT", f"/api/mosaic/sessions/{sid}/settings",
         json.dumps({"pattern": "RGGB", "method": "bilinear", "black": 0, "white": 1,
                     "red": 1, "blue": 1, "ev": 0}).encode(),
         {"Content-Type": "application/json"})

    # Async build + poll.
    status, job = http("POST", f"/api/mosaic/sessions/{sid}/build",
                       json.dumps({"async": True}).encode(), {"Content-Type": "application/json"})
    check("async build accepted", status == 202 and job.get("job", {}).get("status") == "running", f"status={status}")
    for _ in range(60):
        status, view = http("GET", f"/api/mosaic/sessions/{sid}")
        if not view.get("building"):
            break
        import time
        time.sleep(0.25)
    check("async build finished", view.get("currentRev") == 1 and not view.get("building"),
          f"rev={view.get('currentRev')} job={view.get('job')}")

    if not view.get("deliveries"):
        print("\nACCEPTANCE DRIVER ABORTED: no delivery produced")
        return 1
    lin_url = view["deliveries"][-1]["urls"]["linear"]
    status, png = http("GET", lin_url, raw=True)
    check("linear PNG download 200", status == 200 and png[:8] == b"\x89PNG\r\n\x1a\n", f"status={status}")
    if png[:8] == b"\x89PNG\r\n\x1a\n":
        wb, hb, bd, ct = struct.unpack(">IIBB", png[16:26])
        check("linear PNG is 16-bit RGBA full size", (wb, hb, bd, ct) == (W, H, 16, 6),
              f"{wb}x{hb} depth={bd} colortype={ct}")
    first_png = png

    # Provenance in the S1/S2 overlap at (100, 76).
    status, point = http("GET", f"/api/mosaic/sessions/{sid}/point?x=100&y=76")
    check("point provenance lists two agreeing strips",
          status == 200 and point.get("stripCount") == 2 and point.get("agree") is True,
          str(point)[:200])

    # Replace S1 with a half-width crop: x[128,256) leaves x[0,128] rows 0..71
    # previously covered only by S1 -> replacement gap.
    half_pix = crop(full, W, 128, W, 0, 80)
    body, headers = multipart(
        {"id": "s1", "label": "顶部条带（半幅替换）", "x0": "128", "x1": str(W),
         "yHint": "0", "yTol": "2"},
        {"file": ("s1-half.pgm", pgm16(W - 128, 80, half_pix, M), "image/x-portable-graymap"),
         "ruler": ("s1-ruler.pgm", pgm16(rw, 80, ruler_crop(ruler, rw, 0, 80), M),
                   "image/x-portable-graymap")},
    )
    status, view = http("POST", f"/api/mosaic/sessions/{sid}/strips", body, headers)
    codes = [i["code"] for i in issues_of(view)]
    check("replacement reports replacement-gap", status == 200 and "replacement-gap" in codes,
          f"status={status} codes={codes}")
    check("replacement analysis now missing", (view.get("report") or {}).get("status") == "missing",
          (view.get("report") or {}).get("status"))

    status, blocked = http("POST", f"/api/mosaic/sessions/{sid}/build",
                           json.dumps({"async": False}).encode(), {"Content-Type": "application/json"})
    check("build refused after gap (422)", status == 422, f"status={status}")

    # The previous revision must still be downloadable byte-identically.
    status, old_png = http("GET", lin_url, raw=True)
    check("previous delivery still downloadable unchanged",
          status == 200 and old_png == first_png, f"status={status} equal={old_png == first_png}")

    print()
    if FAILURES:
        print(f"{len(FAILURES)} CHECK(S) FAILED: {FAILURES}")
        return 1
    print("ALL ACCEPTANCE CHECKS PASSED")
    return 0


if __name__ == "__main__":
    sys.exit(main())
