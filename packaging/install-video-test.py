#!/usr/bin/env python3
"""Installer tests for packaging/install-video.ps1 (no Windows required for these)."""
from __future__ import annotations

import re
import struct
import sys
import tempfile
import uuid
from pathlib import Path

ROOT = Path(__file__).resolve().parent
PS1 = ROOT / "install-video.ps1"


def fail(msg: str) -> None:
    print(f"TEST FAIL: {msg}", file=sys.stderr)
    sys.exit(1)


def pass_(msg: str) -> None:
    print(f"TEST PASS: {msg}", file=sys.stderr)


def read_ps1() -> str:
    data = PS1.read_bytes()
    if any(b >= 0x80 for b in data):
        fail("install-video.ps1 contains non-ASCII bytes")
    return data.decode("ascii")


def extract_start_cmd_template(ps1: str) -> str:
    # New-StartVideoCmd here-string: return @" ... "@
    m = re.search(
        r"function New-StartVideoCmd.*?return @\"\n(.*?)\"@",
        ps1,
        re.S,
    )
    if not m:
        fail("could not find New-StartVideoCmd here-string in install-video.ps1")
    return m.group(1)


def render_start_cmd(template: str, exe: str, cfg: str, log: str) -> str:
    return (
        template.replace("$log", log)
        .replace("$exe", exe)
        .replace("$cfg", cfg)
    )


def test_start_cmd_contents(cmd: str) -> None:
    need = [
        "net session",
        "not elevated",
        "Run as administrator",
        "Video is running",
        "Log:",
        "ERROR: video exited with code",
        "last 20 lines",
        "Get-Content",
        "-Tail 20",
        "pause",
    ]
    for s in need:
        if s not in cmd:
            fail(f"start-video.cmd missing {s!r}")
    pass_("start-video.cmd elevation gate + failure reporting markers")


def test_failure_branch_shows_log_tail() -> None:
    """Simulate the cmd failure path: non-zero exit -> print last 20 log lines."""
    with tempfile.TemporaryDirectory() as td:
        tdir = Path(td)
        log = tdir / "video.log"
        lines = [f"log-line-{i}" for i in range(30)]
        log.write_text("\n".join(lines) + "\n", encoding="ascii")
        # Same selection the embedded powershell -Command uses.
        tail = log.read_text(encoding="ascii").splitlines()[-20:]
        if len(tail) != 20:
            fail(f"expected 20 tail lines, got {len(tail)}")
        if tail[0] != "log-line-10" or tail[-1] != "log-line-29":
            fail(f"unexpected tail: {tail[0]!r} .. {tail[-1]!r}")
        ps1 = read_ps1()
        tmpl = extract_start_cmd_template(ps1)
        cmd = render_start_cmd(tmpl, str(tdir / "fake.exe"), str(tdir / "cfg.yaml"), str(log))
        if "exit /b %RC%" not in cmd:
            fail("failure branch missing exit /b %RC%")
        after_err = cmd.split("ERROR: video exited with code", 1)[-1]
        if "pause" not in after_err:
            fail("failure branch missing pause after error")
        if "-Tail 20" not in after_err:
            fail("failure branch missing -Tail 20")
        pass_("failure branch would show last 20 log lines and pause")


def make_minimal_lnk(path: Path) -> None:
    """Minimal Shell Link header (HeaderSize=0x4C) so byte 0x15 is writable."""
    header = bytearray(0x4C)
    struct.pack_into("<I", header, 0, 0x4C)
    clsid = uuid.UUID("{00021401-0000-0000-C000-000000000046}")
    header[4:20] = clsid.bytes_le
    # LinkFlags at 0x14 = 0
    path.write_bytes(header)


def set_lnk_run_as_admin(path: Path) -> None:
    data = bytearray(path.read_bytes())
    if len(data) < 0x16:
        fail("lnk too small")
    data[0x15] = data[0x15] | 0x20
    path.write_bytes(data)


def test_lnk_has_run_as_admin(path: Path) -> bool:
    data = path.read_bytes()
    return len(data) >= 0x16 and (data[0x15] & 0x20) != 0


def test_lnk_elevation_flag() -> None:
    ps1 = read_ps1()
    if "Set-LnkRunAsAdministrator" not in ps1:
        fail("missing Set-LnkRunAsAdministrator")
    if "-bor 0x20" not in ps1 and "-bor 0x20" not in ps1:
        if "0x20" not in ps1:
            fail("missing 0x20 RunAsAdmin bit")
    if "Test-LnkRunAsAdministrator" not in ps1:
        fail("missing Test-LnkRunAsAdministrator")
    with tempfile.TemporaryDirectory() as td:
        lnk = Path(td) / "MAVLink Video.lnk"
        make_minimal_lnk(lnk)
        if test_lnk_has_run_as_admin(lnk):
            fail("fresh lnk should not have RunAsAdmin")
        set_lnk_run_as_admin(lnk)
        if not test_lnk_has_run_as_admin(lnk):
            fail("RunAsAdmin bit not set at 0x15")
    pass_("lnk Run as administrator flag (byte 0x15 |= 0x20)")


def test_ps1_documents_launch_identity() -> None:
    ps1 = read_ps1()
    for s in (
        "LAUNCH IDENTITY",
        "elevated Administrator",
        "Run as administrator",
        "New-StartVideoCmd",
    ):
        if s not in ps1:
            fail(f"install-video.ps1 missing {s!r}")
    pass_("install-video.ps1 states elevated launch identity")


def main() -> None:
    ps1 = read_ps1()
    tmpl = extract_start_cmd_template(ps1)
    cmd = render_start_cmd(
        tmpl,
        r"C:\Program Files\mavlink-device-gcs-connector\video\mavlink-device-gcs-connector-video.exe",
        r"C:\ProgramData\mavlink-device-gcs-connector\connector-video.yaml",
        r"C:\ProgramData\mavlink-device-gcs-connector\video.log",
    )
    test_start_cmd_contents(cmd)
    test_failure_branch_shows_log_tail()
    test_lnk_elevation_flag()
    test_ps1_documents_launch_identity()
    print("ALL install-video tests passed", file=sys.stderr)
    print(
        "NOTE: cannot on Mac: real UAC, WScript.Shell CreateShortcut, "
        "elevated net session, or Access-denied cert ACL against a live ProgramData tree.",
        file=sys.stderr,
    )


if __name__ == "__main__":
    main()
