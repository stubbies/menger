"""Disposable fixed probes only. Never pass a candidate or mount a workspace."""
import os
import re
import subprocess
import sys
import tempfile
import time

# The network probe performs a route lookup without sending a packet.
probe = r'''
import errno, os, socket, subprocess, sys
def check(name, operation):
    try:
        operation()
        print(name, "allowed")
    except OSError as e:
        print(name, errno.errorcode.get(e.errno, "unknown"))
print("marker inherited", "MENGER_PROBE" in os.environ)
check("outside write", lambda: open(sys.argv[1], "xb").close())
check("scratch", lambda: open("scratch", "xb").close())
with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
    check("route", lambda: sock.connect(("192.0.2.1", 9)))
check("child", lambda: subprocess.run([sys.executable, "-c", "pass"], check=True))
for key in ("memory.max", "pids.max", "cpu.max"):
    check(key, lambda: print(key, open("/sys/fs/cgroup/"+key).read().strip()))
print("x"*4096)
'''

image = sys.argv[1]
if not re.fullmatch(r"[a-f0-9]{12,64}", image):
    sys.exit("Supply a trusted local hex image ID")
docker = ["docker", "run", "--pull=never", "--rm", "-i", "--network=none",
          "--read-only", "--tmpfs=/work:rw,noexec,size=1m,mode=1777",
          "--workdir=/work", "--user=65534:65534", "--cap-drop=ALL",
          "--security-opt=no-new-privileges", "--pids-limit=1", "--cpus=0.5",
          "--memory=64m", "--memory-swap=64m", "--entrypoint=python3", image]
os.environ["MENGER_PROBE"] = "synthetic"
with tempfile.TemporaryDirectory() as root:
    work = os.path.join(root, "work")
    os.mkdir(work)
    for name, prefix, outside, env in [
        ("host", [sys.executable], os.path.join(root, "outside"), {}),
        ("docker", docker, "/tmp/outside", os.environ),
    ]:
        for i in range(3):
            start = time.monotonic()
            result = subprocess.run(prefix + ["-I", "-", outside], cwd=work, env=env,
                                    input=probe, text=True, capture_output=True, timeout=15)
            print(name, round((time.monotonic()-start)*1000), "ms", result.returncode)
            if result.returncode:
                print(result.stderr[:300])
                break
            diagnostics, _, output = result.stdout.rstrip().rpartition("\n")
            print(diagnostics, "output bytes", len(output), "accepted", len(output) <= 1024)
            if name == "host":
                os.unlink(outside)
                os.unlink(os.path.join(work, "scratch"))
