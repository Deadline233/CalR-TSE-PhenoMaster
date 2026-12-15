"""Audit release inputs and build the public Windows x64 GitHub Release asset."""
import argparse
import hashlib
import os
from pathlib import Path
import re
import struct
import subprocess
import tempfile
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo

ROOT = Path(__file__).resolve().parent.parent
APP = Path("cmd/tse-timeplot")
TEMPLATE_DIR = APP / "assets/templates"
SYNTHETIC_SHA256 = {
    "CombineRuns_Run1.csv": "c1544d5b96218cf59ceeb72342dfc1643a57c10993d31be2d3167fdfa268ab87",
    "CombineRuns_Run2.csv": "f55ba48c1153e18fc7023508af8663ac8a0726b1a253129d89c2959ff3556d0f",
    "ContinuousRuns_Part1.csv": "1fb1b63e29acf2d31bd4233531c68a579515848ad9116c38b70c954284d12ad7",
    "ContinuousRuns_Part2.csv": "deb1d5ea72ba0502830aa50e0aa7c7e11fcf0864fbefe87621ba22d7002794e9",
    "CropRuns_48h_Template.csv": "953da6f6023f16055c0ddd5a342a8394d7a9c6790944cc47d58b39e5dfb99e73",
    "TimePlots_48h_Template.csv": "953da6f6023f16055c0ddd5a342a8394d7a9c6790944cc47d58b39e5dfb99e73",
}
PORTABLE_FILES = (
    str(APP / "VERSION"), "README.md", "docs/QUICKSTART_中文.txt", "LICENSE", "GO_LICENSE", "THIRD_PARTY_NOTICES.txt",
    "CITATION.cff", "CHANGELOG.md", "RELEASE_NOTES.md", str(APP / "assets/OFL.txt"),
)
DATA_SUFFIXES = {
    ".csv", ".tsv", ".xlsx", ".xls", ".calr", ".zip", ".gz", ".7z", ".rar", ".tar",
    ".exe", ".pdf", ".log", ".parquet", ".sqlite",
}
LOCAL_OUTPUTS = {"dist", "ci-output", "qa-results", "__pycache__"}


def digest(data):
    return hashlib.sha256(data).hexdigest()


def source_paths():
    if (ROOT / ".git").exists():
        items = subprocess.check_output(["git", "ls-files", "-z"], cwd=ROOT)
        return [Path(os.fsdecode(name)) for name in items.split(b"\0") if name]
    return [
        path.relative_to(ROOT) for path in ROOT.rglob("*") if path.is_file()
        and not LOCAL_OUTPUTS.intersection(path.relative_to(ROOT).parts)
    ]


def audit_source(tag=""):
    version = (ROOT / APP / "VERSION").read_text(encoding="utf-8").strip()
    if not re.fullmatch(r"(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)", version):
        raise ValueError(f"Invalid release version: {version}")
    if tag and tag != f"v{version}":
        raise ValueError(f"Tag {tag} does not match VERSION {version}")
    for name, marker in {
        str(APP / "ui.html"): f"TSE TimePlot {version} ·",
        "README.md": f"Version {version}",
        "docs/QUICKSTART_中文.txt": f"TSE TimePlot {version} ·",
        "CITATION.cff": f"version: '{version}'",
        "CHANGELOG.md": f"## {version} —",
        "RELEASE_NOTES.md": f"# TSE TimePlot v{version}",
    }.items():
        content = (ROOT / name).read_text(encoding="utf-8")
        if marker not in content:
            raise ValueError(f"{name} does not match VERSION {version}")
    approved = {TEMPLATE_DIR / name for name in SYNTHETIC_SHA256}
    actual = {path.relative_to(ROOT) for path in (ROOT / TEMPLATE_DIR).glob("*.csv")}
    if approved != actual:
        raise ValueError("Bundled CSV template list differs from the approved synthetic set")
    for path in source_paths():
        if path in approved:
            continue
        if path.suffix.lower() in DATA_SUFFIXES or ("regression" in path.parts and "testdata" in path.parts):
            raise ValueError(f"Data or generated artifact is outside the public allowlist: {path}")
        if path.name in {"interface-text.json", "TSE_TimePlot_interface_text.json", ".env"}:
            raise ValueError(f"Local configuration file cannot be released: {path}")
    for name, expected in SYNTHETIC_SHA256.items():
        if digest((ROOT / TEMPLATE_DIR / name).read_bytes()) != expected:
            raise ValueError(f"Unapproved contents in embedded template: {name}")
    print(f"PASS: v{version} metadata and six synthetic templates")
    return version


def package_windows(binary, output, version):
    file = binary.read_bytes()
    pe = struct.unpack_from("<I", file, 0x3C)[0]
    if (file[:2], file[pe:pe + 4], struct.unpack_from("<H", file, pe + 4)[0],
            struct.unpack_from("<H", file, pe + 24 + 68)[0]) != (b"MZ", b"PE\0\0", 0x8664, 2):
        raise ValueError("Expected a Windows x64 GUI executable")
    for path in [APP / "VERSION", APP / "ui.html", APP / "i18n.js", APP / "locales.json", *(TEMPLATE_DIR / name for name in SYNTHETIC_SHA256)]:
        if (ROOT / path).read_bytes() not in file:
            raise ValueError(f"Executable was not built from this release's {path}")
    output.mkdir(parents=True, exist_ok=True)
    dirname = f"TSE_TimePlot_Windows_x64_v{version}"
    archive = output / f"{dirname}.zip"
    entries = {"TSE_TimePlot.exe": file, **{Path(name).name: (ROOT / name).read_bytes() for name in PORTABLE_FILES}}
    with ZipFile(archive, "w") as handle:
        for name, contents in sorted(entries.items()):
            entry = ZipInfo(f"{dirname}/{name}")
            entry.external_attr = 0o100644 << 16
            handle.writestr(entry, contents, compress_type=ZIP_DEFLATED)
    with ZipFile(archive) as handle:
        if handle.testzip() is not None:
            raise ValueError("Corrupted Windows release archive")
    (output / "SHA256SUMS.txt").write_text(
        f"{digest(archive.read_bytes())}  {archive.name}\n", encoding="utf-8"
    )
    print(archive)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--tag", default="", help="expected GitHub release tag")
    parser.add_argument("--check", action="store_true", help="audit public source inputs only")
    parser.add_argument("--go", default="go", help="Go compiler")
    parser.add_argument("--output", type=Path, default=ROOT / "dist/release")
    args = parser.parse_args()
    version = audit_source(args.tag)
    if args.check:
        return
    env = {**os.environ, "GOOS": "windows", "GOARCH": "amd64", "CGO_ENABLED": "0"}
    with tempfile.TemporaryDirectory(prefix="tse-timeplot-release-") as folder:
        binary = Path(folder) / "TSE_TimePlot.exe"
        subprocess.check_call([args.go, "build", "-mod=vendor", "-buildvcs=false", "-trimpath",
                               "-ldflags", "-s -w -H=windowsgui", "-o", str(binary), "./cmd/tse-timeplot"], cwd=ROOT, env=env)
        package_windows(binary, args.output.resolve(), version)


if __name__ == "__main__":
    main()
