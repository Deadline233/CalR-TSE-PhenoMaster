"""Verify compiled-app Combine BOX numbering via import, preview and exports.

Usage: python3 qa/combine_box_http_check.py BINARY OUTPUT_DIR
All input records are synthetic software-validation data.
"""
import csv
import io
import json
import subprocess
import sys
import urllib.request
import uuid
import zipfile
from pathlib import Path

VERSION = (Path(__file__).resolve().parents[1] / "cmd/tse-timeplot/VERSION").read_text().strip()

binary, output = map(Path, sys.argv[1:3])
output.mkdir(parents=True, exist_ok=True)
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
app = subprocess.Popen([str(binary), "-no-browser"], stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)


def source(date):
    rows = [["Box", "Animal No.", "Weight [g]"]]
    rows += [[n, 130+n, 24+n/10] for n in range(8, 0, -1)]
    rows += [[], ["Date", "Time", "Animal No.", "BOX", "RER", "Weight", "Feed", "Drink", "Group"]]
    rows += [[date, f"{h:02d}:00:00", 130+n, n, .7+n/100, 24+n/10, .02*n, .03*n, n%2] for n in range(8, 0, -1) for h in range(8, 13)]
    stream = io.StringIO()
    csv.writer(stream).writerows(rows)
    return stream.getvalue().encode()


try:
    assert VERSION in app.stdout.readline()
    url = app.stdout.readline().strip()
    def post(route, payload=None, body=None, mime="application/json"):
        request = urllib.request.Request(url+"api/"+route,
            data=json.dumps(payload or {}).encode() if body is None else body,
            headers={"Content-Type": mime}, method="POST")
        with opener.open(request, timeout=30) as response: return response.read()

    def upload(files):
        boundary = "tse-box-"+uuid.uuid4().hex
        parts = [("--"+boundary+'\r\nContent-Disposition: form-data; name="dateOrder"\r\n\r\nYMD\r\n').encode()]
        for name, data in files:
            parts += [("--"+boundary+'\r\nContent-Disposition: form-data; name="files"; filename="'+name+'"\r\nContent-Type: text/csv\r\n\r\n').encode(), data, b"\r\n"]
        parts += [("--"+boundary+"--\r\n").encode()]
        return json.loads(post("import", body=b"".join(parts), mime="multipart/form-data; boundary="+boundary))

    # Newer file is deliberately selected first. R02 must retain BOX 1..8.
    inputs = [("newer.csv", source("2026-11-02")), ("earliest.csv", source("2026-10-16"))]
    initial = upload(inputs)
    original = {s["ID"]: s for s in initial["Subjects"]}
    preview = json.loads(post("run-preview"))
    assert preview["OutputAnimals"] == 16 and len(preview["BoxRenumbering"]) == 16
    assert preview["BoxRenumbering"][0]["Run"] == "R02"
    expected = {s["ID"]: str(int(s["Cage"])+(8 if s["Run"] == "R01" else 0)) for s in initial["Subjects"]}
    for m in preview["BoxRenumbering"]: assert m["CombinedBox"] == expected[m["Subject"]]
    direct = post("run-csv")
    rows = list(csv.reader(io.StringIO(direct.decode("utf-8-sig"))))
    metadata = next(i for i, r in enumerate(rows) if r[:3] == ["Box", "Animal No.", "Weight [g]"])
    main = next(i for i, r in enumerate(rows) if r[:4] == ["Date", "Time", "Animal No.", "Box"])
    header = {r[1]: r[0] for r in rows[metadata+1:main] if len(r) >= 4 and r[0]}
    assert header == expected and list(map(int, header.values())) == list(range(1, 17))
    body = list(csv.DictReader(io.StringIO("\n".join(",".join(r) for r in [rows[main]]+rows[main+2:]))))
    for r in body:
        animal, box = r["Animal No."], r["Box"]
        assert header[animal] == box
        assert float(r["Weight"]) == original[animal]["Mass"]
        assert int(r["Group"]) == original[animal]["Group"]
    assert len(body) == 80 and [int(r["Box"]) for r in body] == sorted(int(r["Box"]) for r in body)
    txt = post("run-report")
    assert "BOX 1 -> 9" in txt.decode("utf-8-sig")
    bundle = post("run-bundle")
    with zipfile.ZipFile(io.BytesIO(bundle)) as z:
        assert z.read("combined.csv") == direct
        plan = json.loads(z.read("combined_plan.json"))
        assert plan["Report"]["BoxRenumbering"] == preview["BoxRenumbering"]
        assert sorted(z.read(n) for n in z.namelist() if n.startswith("input/")) == sorted(data for _, data in inputs)
    for _ in range(2):
        applied = json.loads(post("run-apply"))
        assert {s["ID"]: s["Cage"] for s in applied["Subjects"]} == expected
        assert post("run-csv") == direct
    reset = json.loads(post("run-reset"))
    assert {s["ID"]: s["Cage"] for s in reset["Subjects"]} == {s["ID"]: s["Cage"] for s in initial["Subjects"]}
    # Reimport has one data-file Run; original prefixed animal IDs remain unique.
    # DMY is unambiguous in the exported Oct 16 data.
    boundary = "tse-box-reimport-"+uuid.uuid4().hex
    form = ("--"+boundary+'\r\nContent-Disposition: form-data; name="dateOrder"\r\n\r\nDMY\r\n--'+boundary+'\r\nContent-Disposition: form-data; name="files"; filename="combined.csv"\r\nContent-Type: text/csv\r\n\r\n').encode()+direct+("\r\n--"+boundary+"--\r\n").encode()
    reimported = json.loads(post("import", body=form, mime="multipart/form-data; boundary="+boundary))
    assert len(reimported["Runs"]) == 1 and len(reimported["Subjects"]) == 16
    assert {s["Animal"]: s["Cage"] for s in reimported["Subjects"]} == expected
    for s in reimported["Subjects"]:
        assert s["Mass"] == original[s["Animal"]]["Mass"] and s["Group"] == original[s["Animal"]]["Group"]
    result = dict(version=VERSION, source_runs=2, animals=16, records=80,
        reversed_import_uses_original_chronology=True, boxes=list(range(1, 17)),
        header_body_consistent=True, animal_groups_and_masses_preserved=True,
        apply_export_repeatable=True, reset_restores_source_boxes=True,
        reimport_single_run_with_16_animals=True, original_inputs_unchanged=True)
    for name, data in [("combined.csv", direct), ("processing_report.txt", txt), ("prepared_runs.zip", bundle)]: (output/name).write_bytes(data)
    split = post("run-bundle", dict(Mode="split", SplitRun=reimported["Runs"][0]["ID"],
                                    Segments=[dict(Name="Early", Start=0, End=2), dict(Name="Late", Start=2, End=4)]))
    with zipfile.ZipFile(io.BytesIO(split)) as z:
        for part in ("01", "02"):
            for stage in ("before", "after"):
                assert z.read(f"split_{part}_ranges_{stage}.svg").startswith(b"<svg")
    (output/"split_runs.zip").write_bytes(split)
    (output/"preview.json").write_text(json.dumps(preview, indent=2, ensure_ascii=False))
    (output/"http_checks.json").write_text(json.dumps(result, indent=2))
    print(json.dumps(result))
finally:
    if app.poll() is None:
        app.terminate()
        app.wait(timeout=5)
