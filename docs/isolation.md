# Local benchmark isolation study

The benchmark CLI supports offline validation and reporting. The internal [paired trial runner](benchmark-trials.md)
requires a separately approved local Docker profile.
Keep evaluation and evidence reads independent of Docker. Never route a
benchmark through the ordinary trusted command runner.

## Common policy and experiment

Require a fresh writable scratch directory, no access to controller or
answer data, no external route, no inherited secrets, one process, half
a CPU, 64 MiB memory, a deadline and a 1 KiB output budget. Compare a
fresh directory with an empty child environment against a disposable
Linux container. Both run identical fixed Python probes.

Run `python3 scripts/isolation-probe.py IMAGE_ID` with a trusted, locally
installed Linux image containing python3. Use a hex ID from
`docker image ls`. The [probe](../scripts/isolation-probe.py) pulls
nothing, mounts nothing and sends no network traffic. It uses a UDP
route lookup to a documentation address, an exclusive file creation,
a synthetic environment marker, one trivial child and a fixed output.
Only run it against a local daemon. Its timeout bounds the client wait.
It does not guarantee cleanup on daemon failure.

On macOS 14.1 arm64, Apple M3 Pro, with Docker Desktop already running
and a cached linux/amd64 image (`66f86effa3b8`), three runs gave the
following results.

| Probe | Host process | Docker |
| --- | --- | --- |
| Scratch creation | Allowed | Allowed in fresh 1 MiB tmpfs |
| Write outside scratch | Allowed in disposable parent | EROFS in /tmp |
| External route | Available | ENETUNREACH |
| Host marker | Absent | Absent |
| Create child | Allowed | EAGAIN |
| Memory | No cgroup control | 64 MiB enforced in all three pairs below |
| CPU and tasks | Unbounded by harness | cpu.max 50000/100000 and pids.max 1 |
| Output | 4096 bytes arrived, rejected | 4096 bytes arrived, rejected |
| Startup through probe and teardown, ms | 40, 32, 32 | 343, 305, 224 |

These elapsed times include interpreter startup and probe work. They
exclude installation, image download and VM boot. A repeat measured
40, 32, 32 ms on the host and 1842, 245, 259 ms in Docker. CPU throttling
was not tested. Neither backend capped the stream
at source. The fixed probe buffers its own output. No hostile workloads,
timeout kills, descendant cleanup, controller read attempts or other
hosts were tested. Absence of the marker says nothing about image defaults.

## Docker memory enforcement

After timing, the script runs three pairs in fresh containers with the
same 64 MiB memory and combined memory-plus-swap limits. Each process
checks cgroup v2 `memory.max` before attempting a fixed allocation and
writing to every 4 KiB page. The host never runs the pressure test.

| Allocation | Completed | Docker exit code | Docker OOMKilled |
| --- | --- | --- | --- |
| 16 MiB control | 3 of 3 | 0 | false |
| 96 MiB pressure | 0 of 3 | 137 | true |

All six reached the allocation marker. The probe requires both Docker's
out-of-memory flag and exit 137 for the pressure case. A generic kill,
missing cgroup file or setup failure cannot count as enforcement. It
removes each container after inspection. These samples verify enforcement
on this setup without locating the exact threshold for application data,
since the interpreter also consumes memory.

## Recommendation

The Docker profile demonstrated three denials absent
from the host control. Drop capabilities, prevent privilege escalation,
use a non-root identity, disable networking, expose no host mounts or
daemon socket and verify resource settings on every launch. The one-task
profile excludes threaded runtimes. Shared kernel risk, daemon privileges,
untrusted images, VM configuration and resource exhaustion remain.
The internal runner adds bounded streaming, verified inputs, deadlines
and cleanup tests. Reject unknown or incomplete profiles.

| Approach | Target hosts and languages | Installation and maintenance |
| --- | --- | --- |
| Host process | Linux and macOS, arm64 or amd64, any installed native runtime | Maintain host and runtimes. The probe needs [Python 3 under the PSF license](https://docs.python.org/3/license.html). No isolation boundary. |
| Linux container | Linux Engine or macOS Desktop, arm64 or amd64 with matching Linux images, any runtime within the process budget | Install and patch [Docker Engine](https://docs.docker.com/engine/install/) or [Desktop](https://docs.docker.com/desktop/setup/install/mac-install/), pin and rebuild images. Check Desktop subscription terms and each image license separately. |

These are deployment targets. Only the measured host has probe evidence.
