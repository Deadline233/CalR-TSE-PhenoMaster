"""Shared Go, UI and local HTTP checks for the source and private release."""
import argparse
import json
import os
import subprocess
import sys
import tempfile
from pathlib import Path

SOURCE = Path(__file__).resolve().parent.parent
UI_CHECKS = {
    "interface_text_ui_test.js": 6,
    "ui_state_test.js": 11,
    "time_plots_ui_test.js": 5,
    "shared_filter_ui_test.js": 5,
    "page_lifetime_ui_test.js": 1,
    "processing_ui_test.js": 6,
    "import_dom_test.js": 4,
    "groups_colors_ui_test.js": 6,
    "time_edits_ui_test.js": 6,
    "processing_export_ui_test.js": 4,
    "time_plot_state_ui_test.js": 4,
    "box_significance_ui_test.js": 2,
    "processing_v15_ui_test.js": 4,
}
PUBLIC_HTTP = {
    "example_templates_http_check.py": "template_http",
    "crop_runs_http_check.py": "crop_http",
    "time_plots_http_check.py": "time_http",
    "shared_filter_http_check.py": "shared_http",
    "combine_box_http_check.py": "combine_http",
    "processing_export_http_check.py": "processing_export",
    "processing_v15_http_check.py": "processing_v15",
}


def options(description):
    parser = argparse.ArgumentParser(description=description)
    parser.add_argument("--go", default=os.environ.get("GO_BINARY", "go"))
    parser.add_argument("--output", required=True, type=Path)
    return parser.parse_args()


def run_checks(args, *, go_flags=(), private_http=None, required_tests=()):
    output = args.output.resolve()
    output.mkdir(parents=True, exist_ok=True)
    report_path = output / "release_checks.json"
    report_path.unlink(missing_ok=True)

    def run(command, log, timeout=120, env=None):
        proc = subprocess.run(command, cwd=SOURCE, stdout=subprocess.PIPE,
                              stderr=subprocess.STDOUT, text=True, encoding="utf-8",
                              timeout=timeout, env=env)
        (output / log).write_text(proc.stdout, encoding="utf-8")
        if proc.returncode:
            print(proc.stdout[-6000:])
            raise SystemExit(proc.returncode)
        print("PASS:", " ".join(map(str, command[:3])), flush=True)
        return proc.stdout

    with tempfile.TemporaryDirectory(prefix="TSE_TimePlot_tests_") as temp:
        env = {**os.environ, "TMPDIR": temp, "TMP": temp, "TEMP": temp}
        log = run([args.go, "test", "-mod=vendor", "-count=1", "-json",
                   *go_flags, "./..."], "go_tests.jsonl", env=env)
    events = [json.loads(line) for line in log.splitlines() if line.startswith("{")]
    passed = {event["Test"] for event in events if event["Action"] == "pass" and "Test" in event}
    missing = set(required_tests) - passed
    if missing:
        raise SystemExit("Required tests did not pass: " + ", ".join(sorted(missing)))
    run([args.go, "vet", "-mod=vendor", *go_flags, "./..."], "go_vet.txt")

    ui = []
    for script, count in UI_CHECKS.items():
        log = run(["node", script], script + ".log", 30)
        if sum(line.startswith("PASS:") for line in log.splitlines()) != count or "DONE:" not in log:
            raise SystemExit(script + " did not finish all groups")
        ui.append({"script": script, "groups": count})

    binary = output / ("TSE_TimePlot_test_native.exe" if os.name == "nt" else "TSE_TimePlot_test_native")
    run([args.go, "build", "-mod=vendor", "-buildvcs=false", "-trimpath", "-o", str(binary), "."], "native_build.txt")
    http_checks = {**(private_http or {}), **PUBLIC_HTTP}
    for script, subdir in http_checks.items():
        run([sys.executable, "-X", "utf8", "qa/" + script, str(binary), str(output / subdir)], script + ".log")

    result = {
        "required_user_file_tests_executed": bool(required_tests),
        "go_main_passed": sum("/" not in name for name in passed),
        "go_subtests_passed": sum("/" in name for name in passed),
        "go_skipped": [event["Test"] for event in events if event["Action"] == "skip" and "Test" in event],
        "ui_scripts": ui,
        "http_scripts_passed": len(http_checks),
        "all_passed": True,
    }
    report_path.write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")
    print("DONE:", json.dumps(result), flush=True)
