"""Compiled-app multi-metric/diagnostic/export checks, synthetic data.
Usage: python3 qa/time_plots_http_check.py BINARY OUTPUT_DIR
"""
import csv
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
rows = [["Box", "Animal No.", "Weight [g]"]] + [[s, s, 24+s] for s in range(1, 5)]
rows += [[], ["Date", "Time", "Animal No.", "Box", "VO2(3)", "VCO2(3)", "RER", "H(3)", "Feed", "Drink", "Weight", "Group"]]
for subject in range(1, 5):
    for n in range(289):
        at = datetime(2026, 11, 1, 8) + timedelta(minutes=5*n)
        rer = .8
        if subject == 1:
            rer = {0: .7, 1: 1.2, 2: .7, 12: "", 13: "", 14: 1.1}.get(n, .8)
        vo = 100+subject+n*.01
        rows.append([at.strftime("%Y-%m-%d"), at.strftime("%H:%M:%S"), subject, subject, vo, vo*.8, rer, .4+subject*.01, .1+subject*.001, .2, 24+subject-n*.0001, int(subject > 2)])
stream = io.StringIO();csv.writer(stream).writerows(rows);source = stream.getvalue().encode()
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
app = subprocess.Popen([str(binary), "-no-browser"], stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)

def table(data):
    return list(csv.DictReader(io.StringIO(data.decode("utf-8-sig"))))

try:
    assert VERSION in app.stdout.readline()
    url = app.stdout.readline().strip()
    def call(route, payload=None, body=None, mime="application/json", status=200):
        req = urllib.request.Request(url+"api/"+route, data=json.dumps(payload or {}).encode() if body is None else body, headers={"Content-Type": mime}, method="POST")
        try:
            with opener.open(req, timeout=30) as r: code, data = r.status, r.read()
        except urllib.error.HTTPError as e: code, data = e.code, e.read()
        assert code == status, (route, code, data[:500])
        return data
    boundary = "time-metrics-"+uuid.uuid4().hex
    form = ("--"+boundary+'\r\nContent-Disposition: form-data; name="dateOrder"\r\n\r\nYMD\r\n--'+boundary+'\r\nContent-Disposition: form-data; name="files"; filename="diagnostics_fixture.csv"\r\nContent-Type: text/csv\r\n\r\n').encode()+source+("\r\n--"+boundary+"--\r\n").encode()
    imported = json.loads(call("import", body=form, mime="multipart/form-data; boundary="+boundary))
    c = imported["Config"]
    c.update(End=24, Light=8, Dark=18, BinMinutes=5, IntakeMode="interval", MissingMode="preserve", PlotMode="individual", SampleAnalysis=True,
             PlotMetrics=["vo2", "vco2", "rer", "ee", "feed", "drink"],
             AnimalCurves=[dict(ID="R01:1", Color="#2563EB"), dict(ID="R01:2", Color="#E38B2C")])
    report = json.loads(call("render", c))
    snapshot = report["DataSource"]["SnapshotID"]
    assert len(report["TimePlots"]) == 6 and len(report["SampleDiagnostics"]) == 12
    r = next(x for x in report["SampleDiagnostics"] if x["ID"] == "R01:1" and x["Metric"] == "rer")
    assert (r["MissingPoints"], r["GapEpisodes"], r["FluctuationCount"], r["DayHighCount"]) == (2, 1, 1, 2)
    assert abs(r["MissingMinutes"]-10) < 1e-9 and abs(r["FluctuationMinutes"]-10) < 1e-9
    assert abs(r["DayHighMinutes"]-(4+5/3)) < 1e-9
    csv_data = call("sample-analysis-csv", dict(Config=c, FilterSnapshotID=snapshot))
    records = table(csv_data)
    assert len(records) == 12 and all(x["filter_snapshot_id"] == snapshot and x["source_verified"] == "true" for x in records)
    packed = call("bundle", c)
    with zipfile.ZipFile(io.BytesIO(packed)) as z:
        assert z.read("sample_analysis.csv") == csv_data
        assert len(json.loads(z.read("timeplots_index.json"))) == 6
        events = table(z.read("sample_analysis_events.csv"))
        assert len([x for x in events if x["subject"] == "R01:1" and x["event"] == "RER_change_gt_0.48_within_15min"]) == 1
        for key in c["PlotMetrics"]:
            for suffix in ["svg", "pdf"]:
                payload = z.read("timeplots/"+key+"/timeplot."+suffix)
                if suffix == "pdf": assert payload.startswith(b"%PDF") and b"/Subtype /Image" not in payload
                else: assert b'font-family="Arial,' in payload
    # No-RER diagnostics must omit, rather than invent, the two RER measures.
    no_rer = {**c, "Metric": "vo2", "PlotMetrics": ["vo2"]}
    plain = json.loads(call("render", no_rer))
    assert plain["DataSource"]["SnapshotID"] == snapshot
    no_rer_csv = call("sample-analysis-csv", dict(Config=no_rer, FilterSnapshotID=snapshot))
    assert all("RER" not in k for k in table(no_rer_csv)[0])
    # Plot settings are deliberately different from Time plots, with identical
    # measurement settings and therefore an identical verified filter snapshot.
    styled = {**c, "PlotMode": "group", "SampleAnalysis": False, "AnimalCurves": [], "PlotMetrics": [], "FontFamily": "Courier New", "PlotTitle": "Box study", "PlotXLabel": "Study phase", "Width": 1100}
    box = dict(Config=styled, FilterSnapshotID=snapshot, Metrics=["rer"], Period="Overall", ShowStats=True, ShowPoints=True)
    box_report = json.loads(call("boxplots", box))
    assert box_report["DataSource"]["SnapshotID"] == snapshot
    assert "Courier New," in box_report["Graphs"][0]["SVG"] and "Study phase" in box_report["Graphs"][0]["SVG"]
    qc = dict(Config={**styled, "FontFamily": "Times New Roman", "PlotTitle": "质量控制示例", "PlotXLabel": ""}, FilterSnapshotID=snapshot, DietKcalPerG=3.5, EndpointN=1, EndpointMode="records", MinCoveragePercent=0, ShowLabels=True, ShowReferences=True, ShowFit=True)
    quality = json.loads(call("qc", qc))
    assert quality["DataSource"]["SnapshotID"] == snapshot and all("Times New Roman," in g["SVG"] for g in quality["Graphs"])
    for route, payload, name in [("box-pdf", box, "box_rer.pdf"), ("qc-pdf", {**qc, "GraphKey": "energy_vs_mass"}, "qc_scatter.pdf"), ("pdf", {**c, "Metric": "feed", "PlotMetrics": ["feed"], "FontFamily": "Times New Roman", "Title": "Food intake"}, "time_feed.pdf")]:
        data = call(route, payload);assert data.startswith(b"%PDF") and b"/Subtype /Image" not in data
        (output/name).write_bytes(data)
    for daily in (False, True):
        all_box = {**box, "Metrics": c["PlotMetrics"], "Period": "All", "Daily": daily,
                   "FirstDay": 1, "LastDay": 1, "IncludePartial": True}
        box_bundle = call("box-bundle", all_box)
        with zipfile.ZipFile(io.BytesIO(box_bundle)) as z:
            for key in c["PlotMetrics"]:
                base = "boxplots/" + key + ("_day01" if daily else "")
                assert z.read(base + ".svg").startswith(b"<svg")
                assert z.read(base + ".pdf").startswith(b"%PDF-")
                if key != "rer":
                    for phase in ("overall", "light", "dark"):
                        reg = "regression/" + key + ("_day01" if daily else "") + "_" + phase + "_mass_regression"
                        assert b"Total body mass (g)" in z.read(reg + ".svg")
                        assert z.read(reg + ".pdf").startswith(b"%PDF")
            assert "model_selection.svg" in z.namelist()
        name = "box_all_daily.zip" if daily else "box_all_summary.zip"
        (output / name).write_bytes(box_bundle)
    qc_detail = {**qc, "DetailID": quality["Subjects"][0]["ID"]}
    qc_bundle = call("qc-bundle", qc_detail)
    with zipfile.ZipFile(io.BytesIO(qc_bundle)) as z:
        for name in ("energy_vs_mass", "mass_trace", "cumulative_energy"):
            assert z.read("plots/" + name + ".svg").lstrip().startswith(b"<?xml")
            assert z.read("plots/" + name + ".pdf").startswith(b"%PDF-")
    (output / "qc_all_plots.zip").write_bytes(qc_bundle)
    # CSV recomputation cannot bypass the individual-curve prerequisite or
    # silently use a different Time plots data source.
    call("sample-analysis-csv", dict(Config=c, FilterSnapshotID="forged"), status=400)
    call("sample-analysis-csv", dict(Config={**c, "Start": 1}, FilterSnapshotID=snapshot), status=400)
    call("render", {**c, "PlotMode": "group", "ShowIndividual": False}, status=400)
    # Interpolation and rolling affect the diagnostic curve, not its filter ID.
    smoothed = json.loads(call("render", {**c, "MissingMode": "linear", "MaxGapBins": 3, "Rolling": 3}))
    assert smoothed["DataSource"]["SnapshotID"] == snapshot
    r_after = next(x for x in smoothed["SampleDiagnostics"] if x["ID"] == "R01:1" and x["Metric"] == "rer")
    assert r_after["MissingPoints"] == 0 and r_after["ImputedPoints"] > 0
    for name, data in [("source_fixture.csv", source), ("sample_analysis.csv", csv_data), ("without_RER.csv", no_rer_csv), ("timeplots_analysis.zip", packed)]:
        (output/name).write_bytes(data)
    (output/"timeplots_report.json").write_text(json.dumps(report, ensure_ascii=False))
    (output/"box_report.json").write_text(json.dumps(box_report, ensure_ascii=False))
    (output/"qc_report.json").write_text(json.dumps(quality, ensure_ascii=False))
    result = dict(version=VERSION, synthetic_animals=4, raw_rows=1156, selected_curves=2, time_metrics=6, diagnostic_rows=12,
                  RER_subject1=r, non_RER_columns_omitted=True, merged_events_verified=True, daylight_duration_verified=True,
                  shared_snapshot_preserved_for_styles=True, interpolation_changes_diagnostics_only=True,
                  vector_exports_for_all_metrics=True, bundle_and_CSV_identical=True, forged_and_stale_sources_rejected=True,
                  sample_analysis_requires_individual_curves=True, fonts=dict(time=report["FontInfo"], box=box_report["FontInfo"], qc=quality["FontInfo"]))
    (output/"http_checks.json").write_text(json.dumps(result, indent=2, ensure_ascii=False))
    print(json.dumps({k: v for k, v in result.items() if k != "fonts"}, ensure_ascii=False))
finally:
    if app.poll() is None:
        app.terminate();app.wait(timeout=5)
