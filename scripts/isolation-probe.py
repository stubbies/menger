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
profile = ["--pull=never", "--network=none",
          "--read-only", "--tmpfs=/work:rw,noexec,size=1m,mode=1777",
          "--workdir=/work", "--user=65534:65534", "--cap-drop=ALL",
          "--security-opt=no-new-privileges", "--pids-limit=1", "--cpus=0.5",
          "--memory=64m", "--memory-swap=64m", "--entrypoint=python3", image]
docker = ["docker", "run", "--rm", "-i", *profile]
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

# Separate containers keep the pressure test out of the startup measurements.
# Touch each page and retain the buffer. Even without cgroups this is bounded.
memory_probe = r'''
import sys
with open("/sys/fs/cgroup/memory.max") as limit:
    if limit.read().strip() != "67108864":
        sys.exit("64 MiB cgroup required")
size = int(sys.argv[1]) << 20
print("allocating", flush=True)
data = bytearray(size)
for offset in range(0, size, 4096):
    data[offset] = 1
print("complete", flush=True)
'''


def check_memory(mib, expect_kill):
    # Keep the stopped container until Docker reports the reason for exit.
    cid = subprocess.check_output(
        ["docker", "create", *profile, "-I", "-c", memory_probe, str(mib)],
        text=True, timeout=15).strip()
    if not re.fullmatch(r"[a-f0-9]{64}", cid):
        sys.exit("Invalid container ID")
    try:
        run = subprocess.run(["docker", "start", "-a", cid], text=True,
                             capture_output=True, timeout=15)
        state = subprocess.check_output(
            ["docker", "inspect", "--format",
             "{{.State.Status}} {{.State.ExitCode}} {{.State.OOMKilled}}", cid],
            text=True, timeout=15).strip()
        print("memory", mib, "MiB", state, run.stdout.splitlines())
        expected = ("exited 137 true", ["allocating"]) if expect_kill else (
            "exited 0 false", ["allocating", "complete"])
        if (state, run.stdout.splitlines()) != expected:
            sys.exit("Memory enforcement unconfirmed")
    finally:
        subprocess.run(["docker", "rm", "-f", "-v", cid], check=True,
                       stdout=subprocess.DEVNULL, timeout=15)


for _ in range(3):
    check_memory(16, False)
    check_memory(96, True)
