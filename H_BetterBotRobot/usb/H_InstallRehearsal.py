"""Rehearses a stick install in a container (H_InstallRehearsal.sh): the robot's own copy steps, our boot hook, the
real program, on a new robot and on one like ours, as an S20 and as an S10 at the same time.

The zip is made by H_BuildRobotZip and checked as for a robot; then, only for the container, its program entry holds
the same program built for this PC (this PC runs no ARM64 containers). Copying, unpacking and linking don't depend on
the processor. Needs Docker. Usage: python H_InstallRehearsal.py <built web folder> [work folder]
"""

import subprocess
import sys
import tempfile
import zipfile
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import H_BuildRobotZip as builder  # noqa: E402
import H_RobotZip_test as tests  # noqa: E402
import H_VerifyRobotZip as verify  # noqa: E402

VERSION = "1.7.0-rehearsal"
SERVER = HERE.parent / "server"


def win(p):
    return str(Path(p).resolve())


def main(web, work):
    work.mkdir(parents=True, exist_ok=True)
    program = work / "hbetterbot-amd64"
    subprocess.run(["docker", "run", "--rm", "--name", "home_rehearsal_build", "-v", "hbetterbot-gomod:/go/pkg/mod",
                    "-v", "hbetterbot-gocache:/root/.cache/go-build", "-v", f"{win(SERVER)}:/src:ro", "-v", f"{win(work)}:/out",
                    "-w", "/src", "-e", "CGO_ENABLED=0", "golang:1.26.12", "go", "build", "-trimpath", "-buildvcs=false",
                    "-ldflags", f"-X main.version={VERSION}", "-o", "/out/hbetterbot-amd64", "."], check=True)

    fake = work / "fake-arm64"
    fake.write_bytes(tests.fake_elf())
    robot_zip = builder.build(fake, web, work / "robot.zip", VERSION, "2026-12-31T00:00:00Z")
    stand_in = work / "in"
    stand_in.mkdir(exist_ok=True)
    with zipfile.ZipFile(robot_zip) as src, zipfile.ZipFile(stand_in / "develop-tools-hbetterbot.zip", "w") as dst:
        for info in src.infolist():
            data = program.read_bytes() if info.filename == verify.INSTALL + "hbetterbot" else src.read(info)
            dst.writestr(info, data)
    (stand_in / "rehearsal.sh").write_bytes((HERE / "H_InstallRehearsal.sh").read_bytes().replace(b"\r\n", b"\n"))

    def rehearse(model):
        return subprocess.run(["docker", "run", "--rm", "--name", "home_rehearsal_" + model, "-v", f"{win(stand_in)}:/in:ro",
                               "busybox:latest", "sh", "/in/rehearsal.sh", VERSION, model], capture_output=True, text=True, timeout=600)

    models = ("W-S20", "W-S10")
    with ThreadPoolExecutor() as pool:
        runs = list(pool.map(rehearse, models))
    for model, run in zip(models, runs):
        print(f"===== {model}\n{run.stdout}{run.stderr}")
    return max(run.returncode for run in runs)


if __name__ == "__main__":
    if len(sys.argv) < 2:
        sys.exit(__doc__)
    sys.exit(main(Path(sys.argv[1]), Path(sys.argv[2]) if len(sys.argv) > 2 else Path(tempfile.mkdtemp())))
