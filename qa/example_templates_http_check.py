"""Exercise the downloadable templates through each tool's actual API."""
import csv
from datetime import datetime, timedelta
import io
import json
from pathlib import Path

VERSION = (Path(__file__).resolve().parents[1] / "cmd/tse-timeplot/VERSION").read_text().strip()
import re
import subprocess
import sys
from urllib.error import HTTPError
from urllib.request import build_opener, ProxyHandler, Request
from uuid import uuid4

binary, output = map(Path, sys.argv[1:3])
output.mkdir(parents=True, exist_ok=True)
opener = build_opener(ProxyHandler({}))
app = subprocess.Popen([str(binary), "-no-browser"], stdout=subprocess.PIPE, text=True)


def call(route, data=None, mime="application/json", status=200, download_name=None):
    body = json.dumps(data or {}).encode() if mime == "application/json" else data
    try:
        with opener.open(Request(url + route, body, {"Content-Type": mime}), timeout=35) as response:
            code, payload = response.status, response.read()
            if download_name:
                assert response.headers.get_content_type() == "text/csv"
                assert response.headers["Content-Disposition"] == f'attachment; filename="{download_name}"'
    except HTTPError as error:
        code, payload = error.code, error.read()
    assert code == status, (route, code, payload[:1200])
    return payload


def upload(route, items):
    boundary = "template-" + uuid4().hex
    parts = []

    def field(name, value):
        parts.append(f'--{boundary}\r\nContent-Disposition: form-data; name="{name}"\r\n\r\n{value}\r\n'.encode())

    field("dateOrder", "YMD")
    field("importMode", "replace")
    for i, (name, data) in enumerate(items, 1):
        field(f"dateOrder{i}", "AUTO")
        field(f"intake{i}", "auto")
        parts.append(f'--{boundary}\r\nContent-Disposition: form-data; name="files"; filename="{name}"\r\n\r\n'.encode())
        parts.extend([data, b"\r\n"])
    parts.append(f"--{boundary}--\r\n".encode())
    info = json.loads(call(route, b"".join(parts), "multipart/form-data; boundary=" + boundary))
    assert len(info["Runs"]) == len(items)
    for run in info["Runs"]:
        duration = datetime.fromisoformat(run["End"]) - datetime.fromisoformat(run["Start"])
        assert 0 < duration.total_seconds() <= 48 * 3600
        assert run["DateOrder"] == "YMD"
        assert (run["FeedInputMode"], run["DrinkInputMode"]) == ("interval", "interval")
    return info


def template(kind, name):
    data = call("example-template", {"Kind": kind}, download_name=name)
    rows = list(csv.reader(io.StringIO(data.decode("utf-8-sig"))))
    animals = next(i for i, row in enumerate(rows) if row[:3] == ["Box", "Animal No.", "Weight [g]"])
    header = next(i for i, row in enumerate(rows) if row[:4] == ["Date", "Time", "Animal No.", "Box"])
    number = re.compile(r"-?\d+\.\d{2}").fullmatch
    assert all(number(row[2]) for row in rows[animals + 1:header] if row)
    assert all(number(value) for row in rows[header + 2:] for value in row[4:-1] if value)
    blank_name = name.removesuffix(".csv") + "_Blank.csv"
    blank = call("example-template", {"Kind": kind, "Blank": True}, download_name=blank_name)
    blank_rows = list(csv.reader(io.StringIO(blank.decode("utf-8-sig"))))
    assert blank_rows == [
        ["Export_Date_Order", "YMD"],
        ["Export_Intake_Modes", "feed", "interval", "drink", "interval"],
        rows[animals],
        [],
        rows[header],
        rows[header + 1],
    ], (kind, blank_rows)
    return name, data


def pair(kind, names):
    return [template(f"{kind}-{i}", name) for i, name in enumerate(names, 1)]


def measurements(data):
    rows = list(csv.reader(io.StringIO(data.decode("utf-8-sig"))))
    i = next(index for index, row in enumerate(rows) if row[:4] == ["Date", "Time", "Animal No.", "Box"])
    return [dict(zip(rows[i], row)) for row in rows[i+2:]]


try:
    assert VERSION in app.stdout.readline()
    url = app.stdout.readline().strip() + "api/"
    keys = ["vo2", "vco2", "rer", "ee", "feed", "drink"]
    direct = json.loads(call("load-time-template"))
    time_template = template("time", "TimePlots_48h_Template.csv")
    loaded = upload("import", [time_template])
    for key in ("Config", "Runs", "Subjects", "SourceHash"):
        assert loaded[key] == direct[key], key
    call("demo", status=404)
    assert len(loaded["Subjects"]) >= 8 and {animal["Group"] for animal in loaded["Subjects"]} == {0, 1}
    config = {**loaded["Config"], "End": 48, "Metric": "rer", "PlotMetrics": keys}
    rendered = json.loads(call("render", config))
    assert {plot["Metric"] for plot in rendered["TimePlots"] if plot["SVG"] and not plot["Error"]} == set(keys)

    loaded = upload("import-pair", pair("combine", ("CombineRuns_Run1.csv", "CombineRuns_Run2.csv")))
    request = {"SourceHash": loaded["SourceHash"], "Mode": "combine", "Alignment": "clock",
               "CombineRange": "overlap", "IntakeMode": "per-run"}
    preview = json.loads(call("run-preview", request))
    assert preview["OutputAnimals"] == len(loaded["Subjects"])
    combined = measurements(call("run-csv", request))
    assert len({row["Box"] for row in combined}) == preview["OutputAnimals"]

    crop_template = template("crop", "CropRuns_48h_Template.csv")
    loaded = upload("crop-import", [crop_template])
    request = {"SourceHash": loaded["SourceHash"], "CombineRange": "custom", "IntakeMode": "per-run",
               "RunWindows": [{"Run": loaded["Runs"][0]["ID"], "Basis": "start_duration",
                               "Start": "2030-01-01T09:00:00", "DurationHours": 24}]}
    cropped = measurements(call("crop-csv", request))
    assert cropped and all("2030-01-01 09:00:00" <= row["Source.DateTime"] <= "2030-01-02 09:00:00" for row in cropped)

    items = pair("continuous", ("ContinuousRuns_Part1.csv", "ContinuousRuns_Part2.csv"))
    part1, part2 = [measurements(data) for _, data in items]
    left, right = [{(row["Animal No."], row["Box"]) for row in part} for part in (part1, part2)]
    assert left == right
    def at(row):
        return datetime.fromisoformat(row["Date"] + " " + row["Time"])
    gaps = {}
    for _, box in left:
        start = max(at(row) for row in part1 if row["Box"] == box)
        end = min(at(row) for row in part2 if row["Box"] == box)
        gaps[box] = len([minute for minute in range(10, 61, 10) if start + timedelta(minutes=minute) < end])

    loaded = upload("import-pair", items)
    request = {"SourceHash": loaded["SourceHash"], "FirstRun": loaded["Runs"][0]["ID"],
               "SecondRun": loaded["Runs"][1]["ID"], "GapBinMinutes": 10,
               "SameAnimalsConfirmed": True, "IntakeMode": "per-run"}
    preview = json.loads(call("continuous-preview", request))
    assert preview["Ready"] and preview["GapSeconds"] == 1800 and preview["OutputAnimals"] == len(left)
    continued = measurements(call("continuous-csv", request))
    assert sum(row["Continuous.Interrupt"] == "TRUE" for row in continued) == preview["InterruptRows"] == sum(gaps.values()) > 0
    assert json.loads(call("continuous-apply", request))["Runs"][0]["Count"] == len(continued)

    call("example-template", {"Kind": "../private_input.csv"}, status=400)
    blank = call("example-template", {"Kind": "time", "Blank": True})
    rows = list(csv.reader(io.StringIO(blank.decode("utf-8-sig"))))
    rows[3:3] = [["1", "USR001", "23.00", "0", "0"], ["2", "USR002", "25.00", "1", "1"]]
    for animal, group in [("USR001", 0), ("USR002", 1)]:
        for minute in (0, 10, 20):
            rows.append(["2030-01-01", f"08:{minute:02d}:00", animal, str(group + 1),
                         "112.00", "91.00", "0.81", "0.46", "5.00", "0.03", "0.02", "24.00", "23.00", str(group)])
    completed = io.StringIO(newline="")
    csv.writer(completed).writerows(rows)
    filled = upload("import", [("Completed_Blank_Template.csv", completed.getvalue().encode("utf-8-sig"))])
    assert {animal["Animal"] for animal in filled["Subjects"]} == {"USR001", "USR002"}
    plotted = json.loads(call("render", {**filled["Config"], "Metric": "rer", "PlotMetrics": keys}))
    assert len(plotted["TimePlots"]) == 6 and all(plot["SVG"] and not plot["Error"] for plot in plotted["TimePlots"])
    summary = {"six_blank_header_only_csvs": True, "filled_blank_template_imports_and_renders": True,
               "six_separate_two_decimal_csvs": True, "same_time_template_loaded_and_exported": True,
               "time_plot_metrics": keys, "combined_rows": len(combined), "cropped_rows": len(cropped),
               "continuous_rows": len(continued), "continuous_gap_seconds": preview["GapSeconds"]}
    (output / "http_checks.json").write_text(json.dumps(summary, indent=2))
    print(json.dumps(summary))
finally:
    app.terminate()
    app.wait(timeout=5)
