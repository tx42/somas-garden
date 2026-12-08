#!/usr/bin/env python3
"""Run a coursework Go agent against built-in policies with the game's worker."""

import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess


ROOT = Path(__file__).resolve().parents[2]
MAX_SOURCE_BYTES = 1024 * 1024


def load_sources(entry, helpers):
    total = 0

    def read_source(path):
        nonlocal total
        if path.suffix != ".go" or path.is_symlink() or not path.is_file():
            raise ValueError(f"expected a regular Go source file: {path}")
        with path.open("rb") as source:
            data = source.read(MAX_SOURCE_BYTES - total + 1)
        total += len(data)
        if total > MAX_SOURCE_BYTES:
            raise ValueError("agent sources exceed 1 MiB combined")
        return data.decode("utf-8")

    payload = {"name": "Experiment", "source": read_source(entry)}
    if helpers:
        payload["files"] = [
            [path.name, read_source(path)]
            for path in sorted(helpers, key=lambda path: path.name)
        ]
    return payload


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    source = parser.add_mutually_exclusive_group(required=True)
    source.add_argument("--strategy-dir", type=Path,
                        help="team directory with agent.go and its Go helpers")
    source.add_argument("--agent-file", type=Path, action="append",
                        help="entry source implementing Decide; repeat for helpers")
    parser.add_argument("args", nargs=argparse.REMAINDER,
                        help="experiment flags after --")
    options = parser.parse_args()
    if options.strategy_dir is not None:
        directory = options.strategy_dir
        if directory.is_symlink() or not directory.is_dir():
            parser.error(f"expected a team directory: {directory}")
        entry = directory / "agent.go"
        helpers = [path for path in directory.glob("*.go") if path != entry]
    else:
        entry, *helpers = options.agent_file
    try:
        payload = load_sources(entry, helpers)
    except (OSError, ValueError) as error:
        parser.error(str(error))

    configured = os.environ.get("GO_BINARY")
    local = ROOT / ".tools" / "go" / "bin" / ("go.exe" if os.name == "nt" else "go")
    go = shutil.which(configured) if configured else (str(local) if local.is_file() else shutil.which("go"))
    if not go:
        parser.error("install Go or set GO_BINARY to its executable")
    go = str(Path(go).resolve())
    args = options.args[1:] if options.args[:1] == ["--"] else options.args
    return subprocess.run(
        [go, "run", "./cmd/agenttest", *args],
        cwd=ROOT,
        env={**os.environ, "GO_BINARY": go},
        input=json.dumps(payload).encode("utf-8"),
    ).returncode


if __name__ == "__main__":
    raise SystemExit(main())
