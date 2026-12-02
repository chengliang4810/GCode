"""Measure how long the phone takes to be usable again after one service restarts.

Usage: python recover-timing.py <systemd-unit> [seconds-limit]

t0 is the moment before `systemctl restart` is issued; t1 is the first time the
relay's healthz reports streams>=2 (one stream for the host, one for the phone),
which is when the phone has subscribed again. frames are the relay's own
cumulative counter, so a relay restart resets it to zero: the difference is
meaningless there and is reported as before -> 0.

The relay URL, the device and the ssh key are the ones from this round; change
them for another host. Nothing here writes to the host except the restart.
"""

import json
import subprocess
import sys
import time
import urllib.request

URL = "https://gcode.yixi.top:27656/healthz"
SERVICE = sys.argv[1] if len(sys.argv) > 1 else "gcode-relay"
LIMIT = float(sys.argv[2]) if len(sys.argv) > 2 else 180.0

# The unit name goes straight into `systemctl restart`, so it is checked against
# the letters a unit name may contain: a mistyped option would otherwise be
# handed to systemd and the loop would sit out its whole limit.
if SERVICE.startswith("-") or not (SERVICE.replace("-", "").replace("_", "")
                                    .replace(".", "").isalnum()):
    raise SystemExit("not a unit name: %r" % SERVICE)

SSH = [
    "ssh", "-i", "~/.ssh/gcode_host",
    "-o", "ConnectTimeout=10", "-o", "StrictHostKeyChecking=no",
    "root@gcode.yixi.top",
]


def health():
    """Read the relay's counters, or the error type when it is not answering."""
    try:
        req = urllib.request.Request(URL, headers={"User-Agent": "gcode-checks"})
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
        with opener.open(req, timeout=2.0) as r:
            return json.loads(r.read().decode())
    except Exception as e:  # noqa: BLE001 - any failure means "not answering yet"
        return {"error": type(e).__name__}


def main():
    before = health()
    t0 = time.monotonic()
    print("t0 %s frames-before %r" % (time.strftime("%H:%M:%S"), before))

    r = subprocess.run(SSH + ["systemctl restart " + SERVICE + " && date -u +%H:%M:%S"],
                       capture_output=True, text=True)
    print("restart %s rc=%d %s %s" % (SERVICE, r.returncode, r.stdout.strip(),
                                      r.stderr.strip()[:200]))
    restarted = time.monotonic() - t0

    up = rejoined = None
    samples = []
    while time.monotonic() - t0 < LIMIT:
        h = health()
        dt = time.monotonic() - t0
        samples.append((round(dt, 2), h))
        if up is None and "status" in h:
            up = dt
        if up is not None and h.get("streams", 0) >= 2:
            rejoined = dt
            break
        time.sleep(0.5)

    print("restart command returned after %.2fs" % restarted)
    print("service answering after %s" % ("%.2fs" % up if up else "never"))
    print("phone rejoined (streams>=2) after %s"
          % ("%.2fs" % rejoined if rejoined else "never"))
    print("frames before %r, at rejoin %r"
          % (before.get("frames"), samples[-1][1].get("frames") if samples else None))
    print("samples (t, healthz):")
    for dt, h in samples:
        print("  %6.2f %r" % (dt, h))


if __name__ == "__main__":
    main()
