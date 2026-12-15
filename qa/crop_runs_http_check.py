"""Crop/Combine day-selection, CSV, apply and atomic-import checks.
Usage: python3 qa/crop_runs_http_check.py BINARY OUTPUT_DIR
All measurements are synthetic software-validation data.
"""
import csv
import hashlib
import io
import json
import subprocess
import sys
import urllib.error
import urllib.request
import uuid
import zipfile
from datetime import datetime, timedelta
from pathlib import Path

VERSION = (Path(__file__).resolve().parents[1] / "cmd/tse-timeplot/VERSION").read_text().strip()

binary, output = map(Path, sys.argv[1:3])
output.mkdir(parents=True, exist_ok=True)


def source(start, hours, order, base):
    rows = [["Box", "Animal No.", "Weight [g]"]] + [[i, i, 24+i] for i in [1, 2]]
    rows += [[], ["Date", "Time", "Animal No.", "Box", "VO2(3)", "VCO2(3)", "RER", "H(3)", "Feed", "Drink", "Weight", "Group"]]
    for animal in [1, 2]:
        for hour in range(hours+1):
            at = start+timedelta(hours=hour)
            rows.append([at.strftime("%Y-%m-%d" if order == "YMD" else "%d/%m/%Y"), at.strftime("%H:%M:%S"), animal, animal, base+hour, 80, .8, .4, hour*.1, hour*.2, 24+animal-hour*.001, animal-1])
    stream = io.StringIO();csv.writer(stream).writerows(rows)
    return stream.getvalue().encode()


inputs = [("long.csv", source(datetime(2026, 11, 1, 8), 48, "YMD", 100), "YMD", "cumulative"),
          ("short.csv", source(datetime(2026, 11, 10, 8), 24, "DMY", 200), "DMY", "cumulative")]
app = subprocess.Popen([str(binary), "-no-browser"], stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def measurements(payload):
    rows = list(csv.reader(io.StringIO(payload.decode("utf-8-sig"))))
    main = next(i for i, r in enumerate(rows) if r[:4] == ["Date", "Time", "Animal No.", "Box"])
    return [dict(zip(rows[main], r)) for r in rows[main+2:]]


try:
    assert VERSION in app.stdout.readline()
    url = app.stdout.readline().strip()
    def call(route, payload=None, body=None, mime="application/json", status=200):
        req = urllib.request.Request(url+"api/"+route, data=json.dumps(payload or {}).encode() if body is None else body, headers={"Content-Type": mime}, method="POST")
        try:
            with opener.open(req, timeout=30) as r: code, data = r.status, r.read()
        except urllib.error.HTTPError as e: code, data = e.code, e.read()
        assert code == status, (route, code, data[:600])
        return data
    def upload(items, status=200):
        boundary = "crop-files-"+uuid.uuid4().hex
        pieces = [("--"+boundary+'\r\nContent-Disposition: form-data; name="importMode"\r\n\r\nreplace\r\n').encode()]
        for i, (name, data, order, intake) in enumerate(items, 1):
            for key, value in [("dateOrder"+str(i), order), ("intake"+str(i), intake)]:
                pieces.append(("--"+boundary+'\r\nContent-Disposition: form-data; name="'+key+'"\r\n\r\n'+value+'\r\n').encode())
            pieces += [("--"+boundary+'\r\nContent-Disposition: form-data; name="files"; filename="'+name+'"\r\nContent-Type: text/csv\r\n\r\n').encode(), data, b"\r\n"]
        pieces.append(("--"+boundary+"--\r\n").encode())
        result = call("crop-import", body=b"".join(pieces), mime="multipart/form-data; boundary="+boundary, status=status)
        return json.loads(result)

    imported = upload(inputs)
    assert [r["DateOrder"] for r in imported["Runs"]] == ["YMD", "DMY"]
    assert all(r["InputIntakeMode"] == "cumulative" for r in imported["Runs"])
    fingerprint = imported["SourceHash"]
    c = dict(SourceHash=fingerprint, Alignment="clock", CombineRange="overlap", IntakeMode="per-run", Light=8, Dark=18, FontFamily="Arial")
    metadata = json.loads(call("crop-window", c))
    assert not metadata["Ready"] and metadata["NeedsSelection"]
    assert metadata["Window"]["Overlap"]["Hours"] == 24
    long = metadata["Window"]["RunSelections"][0]
    assert long["Required"] and not long["Confirmed"] and long["DayCandidateCount"] == 2
    overview = metadata["Overview"]
    assert overview["TotalRunHours"] == overview["UnionRunHours"] == 72 and overview["Calendar"]["Hours"] == 240
    assert overview["Gaps"][0]["GapHours"] == 168 and [r["Hours"] for r in overview["Runs"]] == [48, 24]
    for route in ["crop-preview", "crop-apply", "crop-csv", "crop-report", "crop-bundle"]:
        call(route, c, status=400)
    choice = dict(Run="R01", Start="2026-11-02T08:00:00", End="2026-11-03T08:00:00", Confirmed=True)
    c.update(RunWindows=[choice])
    preview = json.loads(call("crop-preview", c))
    assert preview["Ready"] and not preview["NeedsSelection"]
    assert (preview["InputRows"], preview["OutputRows"], preview["CroppedRows"], preview["OutputAnimals"]) == (148, 100, 48, 4)
    assert "2026-11-02" in preview["AfterSVG"] and "2026-11-10" in preview["AfterSVG"]
    assert "2026-11-01" in preview["AnalysisSVG"]
    one = call("crop-csv", {**c, "ExportRun": "R01"})
    table = measurements(one)
    assert len(table) == 50 and all(r["Box"] == r["Animal No."].split(":")[-1] for r in table)
    assert table[0]["Date"] == "02/11/2026" and float(table[0]["VO2(3)"]) == 124
    assert abs(float(table[0]["Feed"])-.1) < 1e-10
    report_txt = call("crop-report", c)
    packed = call("crop-bundle", c)
    with zipfile.ZipFile(io.BytesIO(packed)) as z:
        assert z.read("cropped_R01.csv") == one
        assert len(measurements(z.read("cropped_R02.csv"))) == 50
        for name, raw, _, _ in inputs:
            stored = next(z.read(f) for f in z.namelist() if f.startswith("input/") and f.endswith(name))
            assert stored == raw
        assert all(name in z.namelist() for name in ["processing_report.txt", "crop_plan.json", "run_spans.csv", "run_gaps.csv", "original_ranges.svg", "cropped_ranges.svg", "analysis_ranges.svg"])
    # Apply must invalidate an already successful Time plots filtering stage.
    initial = imported["Config"];initial.update(End=24, Light=8, Dark=18)
    old_stage = json.loads(call("render", initial))["DataSource"]["SnapshotID"]
    applied = json.loads(call("crop-apply", c))
    assert len(applied["Runs"]) == 2 and applied["Config"]["End"] == 24 and applied["Config"]["IntakeMode"] == "interval"
    assert [s["Cage"] for s in applied["Subjects"]] == ["1", "2", "1", "2"]
    call("boxplots", dict(Config=applied["Config"], Metrics=["rer"], Period="Overall", FilterSnapshotID=old_stage), status=400)
    filtered = json.loads(call("render", applied["Config"]))
    assert filtered["DataSource"]["SnapshotID"] != old_stage
    qc = json.loads(call("qc", dict(Config=applied["Config"], FilterSnapshotID=filtered["DataSource"]["SnapshotID"], DietKcalPerG=3.5, EndpointN=1, EndpointMode="records", MinCoveragePercent=0)))
    for animal in qc["Subjects"]:
        assert abs(animal["EnergyIntake"]-8.4) < 1e-9 and abs(animal["EnergyExpenditure"]-9.6) < 1e-9 and abs(animal["EnergyBalance"]+1.2) < 1e-9
    restored = json.loads(call("crop-reset", dict(SourceHash=fingerprint)))
    assert [r["Count"] for r in restored["Runs"]] == [98, 50]
    # Combine follows the exact same explicit source-day rule, preserving BOX.
    combine = {**c, "Mode": "combine"}
    call("run-preview", {**combine, "RunWindows": []}, status=400)
    combined_preview = json.loads(call("run-preview", combine))
    assert combined_preview["Ready"] and len(combined_preview["BoxRenumbering"]) == 4
    combined = call("run-csv", combine)
    combined_rows = measurements(combined)
    assert len(combined_rows) == 100 and sorted({int(r["Box"]) for r in combined_rows}) == [1, 2, 3, 4]
    r = next(r for r in combined_rows if r["Animal No."] == "R01:1")
    assert float(r["VO2(3)"]) == 124 and r["Source.DateTime"].startswith("2026-11-02")
    assert combined_preview["Changes"][0]["AlignedStart"] == "2026-10-31 08:00:00"
    # Independent Crop windows may have different lengths.
    custom = {**c, "CombineRange": "custom", "RunWindows": [dict(Run="R01", Start="2026-11-02T10:00:00", End="2026-11-02T18:00:00", Confirmed=True), dict(Run="R02", Start="2026-11-10T11:00:00", End="2026-11-10T17:00:00", Confirmed=True)]}
    independent = json.loads(call("crop-preview", custom))
    assert independent["OutputRows"] == 32
    call("crop-preview", {**c, "SourceHash": "forged"}, status=400)
    # A bad second file cannot replace the current data source.
    upload([inputs[0], ("bad.csv", b"not,a,time,data,file\n", "AUTO", "auto")], status=400)
    assert json.loads(call("crop-window", c))["SourceHash"] == fingerprint
    # Reimporting one cropped file yields one Run with original calendar dates
    # and interval intake; no second differencing of its already-clean values.
    reimported = upload([("cropped_R01.csv", one, "DMY", "interval")])
    assert len(reimported["Runs"]) == 1 and len(reimported["Subjects"]) == 2 and reimported["Runs"][0]["Start"] == "2026-11-02 08:00:00"
    single_meta = json.loads(call("crop-window", dict(SourceHash=reimported["SourceHash"])))
    assert single_meta["Ready"] and single_meta["Window"]["Overlap"]["Hours"] == 24
    call("crop-preview", c, status=400)
    result = dict(version=VERSION, per_file_import_settings=True, source_runs=2, source_rows=148, source_hours=[48, 24], total_run_hours=72, calendar_span_hours=240, run_gap_hours=168,
                  explicit_24h_day_choice_required=True, selected_later_day_uses_correct_measurements=True, cropped_rows=100, CSV_original_dates_preserved=True, Crop_BOX_preserved=True, Combine_BOX_header_body_preserved=True,
                  counter_differencing_before_crop=True, energy_intake_kcal=8.4, energy_expenditure_kcal=9.6, apply_resets_filter=True, source_files_unchanged=True, bundle_and_CSV_identical=True,
                  independent_custom_windows=True, failed_multi_import_is_atomic=True, stale_sources_rejected=True, one_file_import_and_reimport=True)
    for name, data in [("cropped_R01.csv", one), ("cropped_runs.zip", packed), ("combined.csv", combined), ("processing_report.txt", report_txt)]:
        (output/name).write_bytes(data)
    for name, value in [("metadata.json", metadata), ("crop_preview.json", preview), ("combine_preview.json", combined_preview), ("custom_preview.json", independent), ("qc_after_crop.json", qc), ("http_checks.json", result)]:
        (output/name).write_text(json.dumps(value, indent=2, ensure_ascii=False))
    for name, data, _, _ in inputs:
        (output/("input_"+name)).write_bytes(data)
    print(json.dumps(result))
finally:
    if app.poll() is None:
        app.terminate();app.wait(timeout=5)
