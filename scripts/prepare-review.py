"""Strip reports and verdicts from three public synthetic comparisons."""
import hashlib
import json
from pathlib import Path
import sys


def prepare(source, destination):
    destination.mkdir(mode=0o700)
    for name in ("A", "B", "C"):
        path = source / (name + ".json")
        raw = path.read_bytes()
        manifest = json.loads(path.with_suffix(".manifest").read_bytes())
        if manifest != dict(Version=1, Count=24, SHA256=hashlib.sha256(raw).hexdigest()):
            raise ValueError("unexpected envelope")
        packet = json.loads(raw)
        packet.pop("Report")
        for row in packet["Facts"]:
            for attempt in row["Attempts"]:
                attempt.pop("Verdict")
        data = json.dumps(packet, separators=(",", ":")).encode()
        with (destination / path.name).open("xb") as f:
            f.write(data)
        print(name, hashlib.sha256(data).hexdigest())


if __name__ == "__main__":
    if len(sys.argv) != 3:
        sys.exit("usage: prepare-review.py PUBLIC_DIRECTORY NEW_BLIND_DIRECTORY")
    try:
        prepare(Path(sys.argv[1]), Path(sys.argv[2]))
    except (OSError, KeyError, TypeError, ValueError):
        sys.exit("unable to prepare review packet")
