#!/usr/bin/env python3
"""Static checks for installer/install.ps1.

The installer only runs on Windows, and Windows PowerShell 5.1 reports a
misspelled variable, function or parameter name at run time, in the branch
that uses it. These checks catch that class of mistake on any machine:

  * pure ASCII, balanced brackets, no PowerShell 7-only syntax
  * every command is a function defined in the file or an allow-listed cmdlet
  * every call to a local function uses parameter names that exist and
    passes all mandatory ones
  * every variable that is read is assigned or declared somewhere
  * every local function is used

It is not a PowerShell parser: it understands the subset of syntax the
installer is written in and fails loudly on anything else.
"""
from __future__ import annotations

import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
PS1 = ROOT / "installer" / "install.ps1"

# Cmdlets the installer may use. All exist in Windows PowerShell 5.1.
CMDLETS = {
    "Set-StrictMode", "Write-Host", "New-Object", "Join-Path", "Split-Path",
    "Test-Path", "Resolve-Path", "Get-Location", "New-Item", "Remove-Item",
    "Copy-Item", "Move-Item", "Get-Content", "Get-ChildItem", "Get-FileHash",
    "Expand-Archive", "Get-Service", "New-Service", "Start-Service",
    "Stop-Service", "Restart-Service", "Get-Process", "Stop-Process",
    "Start-Sleep", "Read-Host", "Get-Acl", "Set-Acl", "Where-Object",
    "ForEach-Object", "Select-Object", "Out-Null", "Start-Process",
}

AUTOMATIC = {
    "_", "null", "true", "false", "psscriptroot", "pscommandpath", "pshome", "matches",
    "erroractionpreference",
}

OPERATORS = {
    "eq", "ne", "gt", "lt", "ge", "le", "ceq", "cne", "like", "notlike",
    "match", "notmatch", "and", "or", "not", "replace", "split", "join",
    "f", "is", "isnot", "contains", "notcontains", "in", "notin", "band", "bor",
}

COMMON_PARAMS = {"erroraction"}

failures: list[str] = []


def fail(msg: str) -> None:
    failures.append(msg)


def mask(src: str, keep_double_quoted: bool) -> str:
    """Blank out comments and string contents, keeping length and newlines.

    With keep_double_quoted the text of "..." strings is kept, because
    PowerShell expands variables inside them.
    """
    out = []
    i, n = 0, len(src)
    while i < n:
        ch = src[i]
        if ch == "#":
            j = src.find("\n", i)
            j = n if j == -1 else j
            out.append(" " * (j - i))
            i = j
        elif ch == "'":
            j = i + 1
            while j < n:
                if src[j] == "'":
                    if j + 1 < n and src[j + 1] == "'":
                        j += 2
                        continue
                    break
                j += 1
            body = src[i + 1:j]
            out.append("'" + re.sub(r"[^\n]", " ", body) + "'")
            i = j + 1
        elif ch == '"':
            j = i + 1
            while j < n:
                if src[j] == "`":
                    j += 2
                    continue
                if src[j] == '"':
                    if j + 1 < n and src[j + 1] == '"':
                        j += 2
                        continue
                    break
                j += 1
            body = src[i + 1:j]
            if not keep_double_quoted:
                body = re.sub(r"[^\n]", " ", body)
            out.append('"' + body + '"')
            i = j + 1
        elif ch == "`" and i + 1 < n:
            out.append("  " if src[i + 1] != "\n" else " \n")
            i += 2
        else:
            out.append(ch)
            i += 1
    return "".join(out)


def line_of(src: str, pos: int) -> int:
    return src.count("\n", 0, pos) + 1


def matching(code: str, start: int) -> int:
    pairs = {"(": ")", "{": "}", "[": "]"}
    close = pairs[code[start]]
    depth = 0
    for i in range(start, len(code)):
        if code[i] == code[start]:
            depth += 1
        elif code[i] == close:
            depth -= 1
            if depth == 0:
                return i
    raise ValueError(f"unbalanced {code[start]} at line {line_of(code, start)}")


def split_top_level(text: str) -> list[str]:
    parts, depth, last = [], 0, 0
    for i, ch in enumerate(text):
        if ch in "([{":
            depth += 1
        elif ch in ")]}":
            depth -= 1
        elif ch == "," and depth == 0:
            parts.append(text[last:i])
            last = i + 1
    parts.append(text[last:])
    return parts


def parse_params(code: str, body_start: int, body_end: int) -> dict[str, bool]:
    """Returns {lower-case name: mandatory} for the param block of a function."""
    m = re.compile(r"\bparam\s*\(").search(code, body_start, body_end)
    if not m or code[body_start + 1:m.start()].strip():
        return {}
    open_paren = m.end() - 1
    close_paren = matching(code, open_paren)
    params: dict[str, bool] = {}
    for decl in split_top_level(code[open_paren + 1:close_paren]):
        if not decl.strip():
            continue
        names = re.findall(r"\$([A-Za-z_][A-Za-z0-9_]*)", decl)
        # The declared name is the last $name before any default value.
        head = decl.split("=")[0] if "Mandatory" not in decl else decl
        names = re.findall(r"\]\s*\$([A-Za-z_][A-Za-z0-9_]*)|^\s*\$([A-Za-z_][A-Za-z0-9_]*)", head, re.M)
        flat = [a or b for a, b in names]
        if not flat:
            fail(f"cannot read parameter declaration: {decl.strip()!r}")
            continue
        name = flat[-1]
        params[name.lower()] = bool(re.search(r"Mandatory\s*=\s*\$true", decl))
    return params


def main() -> int:
    raw = PS1.read_bytes()
    if any(b >= 0x80 for b in raw):
        fail("install.ps1 contains non-ASCII bytes")
    if b"\t" in raw:
        fail("install.ps1 contains a tab character")
    src = raw.decode("ascii", errors="replace")
    if "@\"" in src or "@'" in src:
        fail("here-strings are not supported by this lint; build text from line arrays")
    if "`\n" in src:
        fail("backtick line continuation is not supported by this lint; keep a command on one line")

    code = mask(src, keep_double_quoted=False)      # structure only
    expand = mask(src, keep_double_quoted=True)     # plus "..." contents

    # ---- balance
    for o, c in ("()", "{}", "[]"):
        if code.count(o) != code.count(c):
            fail(f"unbalanced {o}{c}: {code.count(o)} vs {code.count(c)}")
    if failures:
        return report()

    # ---- PowerShell 7-only syntax
    for pattern, what in (
        (r"\?\?", "null-coalescing ??"),
        (r"\?\.", "null-conditional ?."),
        (r"&&", "pipeline chain &&"),
        (r"\|\|", "pipeline chain ||"),
        (r"\s\?\s[^\n]*\s:\s", "ternary ?:"),
        (r"-Parallel\b", "ForEach-Object -Parallel"),
    ):
        for m in re.finditer(pattern, code):
            fail(f"line {line_of(code, m.start())}: PowerShell 7-only syntax ({what})")

    # ---- functions
    functions: dict[str, dict] = {}
    for m in re.finditer(r"^function\s+([A-Za-z]+-[A-Za-z]+|[A-Za-z]+)\s*\{", code, re.M):
        name = m.group(1)
        open_brace = m.end() - 1
        close_brace = matching(code, open_brace)
        if name.lower() in functions:
            fail(f"function {name} defined twice")
        functions[name.lower()] = {
            "name": name,
            "start": open_brace,
            "end": close_brace,
            "params": parse_params(code, open_brace, close_brace),
        }
    if len(functions) < 20:
        fail(f"only {len(functions)} functions found; the function pattern no longer matches the file")

    # ---- commands: Verb-Noun tokens must be local functions or allowed cmdlets
    used: dict[str, list[int]] = {}
    cmdlets_lower = {c.lower() for c in CMDLETS}
    for m in re.finditer(r"(?<![\w$:.\-\]])([A-Z][A-Za-z]+-[A-Z][A-Za-z]+)\b", code):
        name = m.group(1)
        before = code[max(0, m.start() - 9):m.start()]
        if re.search(r"function\s+$", before):
            continue
        low = name.lower()
        if low in functions:
            used.setdefault(low, []).append(m.start())
        elif low not in cmdlets_lower:
            fail(f"line {line_of(code, m.start())}: unknown command {name} (not a local function, not allow-listed)")
    for m in re.finditer(r"(?<![\w$:.\-\]])(Die|Main)\b(?!\s*\{)", code):
        before = code[max(0, m.start() - 9):m.start()]
        if not re.search(r"function\s+$", before):
            used.setdefault(m.group(1).lower(), []).append(m.start())

    for low, info in functions.items():
        if low not in used:
            fail(f"function {info['name']} is never called")

    # ---- call sites: parameter names and mandatory parameters
    for low, positions in used.items():
        info = functions[low]
        params = info["params"]
        for pos in positions:
            end = pos + len(info["name"])
            depth = 0
            given: set[str] = set()
            positional = False
            i = end
            while i < len(code):
                ch = code[i]
                if ch in "([{":
                    depth += 1
                elif ch in ")]}":
                    if depth == 0:
                        break
                    depth -= 1
                elif depth == 0 and ch in "\n;|":
                    break
                elif depth == 0 and ch == "-" and code[i - 1].isspace():
                    m = re.match(r"-([A-Za-z]+)\b", code[i:])
                    if m:
                        word = m.group(1).lower()
                        if word not in OPERATORS:
                            given.add(word)
                        i += len(m.group(0))
                        continue
                elif depth == 0 and not ch.isspace() and code[i - 1].isspace():
                    # A bare value directly after the command name is positional.
                    if not given and ch != "-":
                        positional = True
                i += 1
            where = f"line {line_of(code, pos)}: {info['name']}"
            for word in sorted(given):
                if word not in params and word not in COMMON_PARAMS:
                    fail(f"{where}: no parameter -{word}")
            if positional and low not in ("die",):
                fail(f"{where}: positional argument; use named parameters")
            if low == "die":
                continue
            for pname, mandatory in params.items():
                if mandatory and pname not in given:
                    fail(f"{where}: mandatory parameter -{pname} not passed")

    # ---- variables: everything read must be assigned or declared
    assigned: set[str] = set(AUTOMATIC)
    for m in re.finditer(r"\$(?:script:)?([A-Za-z_][A-Za-z0-9_]*)\s*(?:=(?!=)|\+=)", code):
        assigned.add(m.group(1).lower())
    for m in re.finditer(r"\bforeach\s*\(\s*\$([A-Za-z_][A-Za-z0-9_]*)\s+in\b", code):
        assigned.add(m.group(1).lower())
    for m in re.finditer(r"\bfor\s*\(\s*\$([A-Za-z_][A-Za-z0-9_]*)\s*=", code):
        assigned.add(m.group(1).lower())
    for m in re.finditer(r"\bparam\s*\(", code):
        close = matching(code, m.end() - 1)
        for v in re.findall(r"\$([A-Za-z_][A-Za-z0-9_]*)", code[m.end():close]):
            assigned.add(v.lower())
    for m in re.finditer(r"\$(?:(script|env):)?(\{)?([A-Za-z_][A-Za-z0-9_]*)", expand):
        scope, _, name = m.groups()
        if scope == "env":
            continue
        if name.lower() not in assigned:
            fail(f"line {line_of(expand, m.start())}: variable ${name} is read but never assigned")

    # ---- script-level facts other files depend on
    for needle, why in (
        ("'mavlink-device-gcs-connector'", "MAVLink service name (internal/connector/await_windows.go)"),
        ("'mavlink-device-gcs-connector-video'", "video service name (internal/video/service_windows.go)"),
        ("'^FAIL (token|whep reachability)'", "video --check prefixes (internal/video/check_prefixes_test.go)"),
        ("'inspect', '--config'", "inspect subcommand (cmd/gcs-connector/main.go)"),
        ("--log", "log file flag (cmd/gcs-connector/main.go)"),
        ("has no $VideoYamlName", "video needs the package's connector-video.yaml"),
    ):
        if needle not in src:
            fail(f"installer no longer contains {needle}: {why}")

    for gone in ("TRANSITIONAL", "New-DerivedVideoYaml", "$WhepPort", "$TokenPort"):
        if gone in src:
            fail(f"installer still contains {gone}: video config comes from the package, not from guesses")

    menu = re.findall(r"Write-Host '  (\d)\) ", src)
    if menu != [str(i) for i in range(1, 10)]:
        fail(f"menu entries are {menu}, expected 1..9")
    for digit in range(1, 10):
        if f"'{digit}' {{" not in src:
            fail(f"menu choice {digit} has no switch branch")

    return report()


def report() -> int:
    if failures:
        for f in failures:
            print(f"LINT FAIL: {f}", file=sys.stderr)
        print(f"{len(failures)} problem(s) in {PS1.relative_to(ROOT)}", file=sys.stderr)
        return 1
    print(f"installer lint passed: {PS1.relative_to(ROOT)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
