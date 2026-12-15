"""Exercise the compiled app's shared Time plots -> Box/QC data contract.
Usage: python3 qa/shared_filter_http_check.py BINARY OUTPUT_DIR
Synthetic measurements only. Python needs no scientific packages.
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
rows = [["Box", "Animal No.", "Weight [g]"]]+[[s,s,25+(s-1)*.1] for s in range(1,5)]
rows += [[], ["Date","Time","Animal No.","Box","VO2(3)","VCO2(3)","RER","H(3)","XT+YT","Feed","Drink","Weight","Group"]]
for subject in range(1,5):
    counter = 0
    for point in range(49):
        at = datetime(2026,11,1,8)+timedelta(minutes=30*point)
        vo, rer, mass, increment = 100+subject, .8, 25+(subject-1)*.1-point*.001, .1
        if subject == 1:
            if point == 10: rer = 1.5
            if point == 12: vo = 900
            if point == 14: increment = 2
            if point == 16: mass = 50
        counter += increment
        gas = [""] * 4 if subject == 4 and point == 5 else [vo, 80, rer, .4]
        rows.append([at.strftime("%Y-%m-%d"),at.strftime("%H:%M:%S"),subject,subject,*gas,subject*2,f"{counter:.12g}",point*.25,mass,(subject-1)//2])
stream=io.StringIO();csv.writer(stream).writerows(rows);source=stream.getvalue().encode()
app=subprocess.Popen([str(binary),"-no-browser"],stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))

try:
    assert VERSION in app.stdout.readline()
    url=app.stdout.readline().strip()
    def call(route,payload=None,body=None,mime="application/json",status=200):
        request=urllib.request.Request(url+"api/"+route,data=json.dumps(payload or {}).encode() if body is None else body,headers={"Content-Type":mime},method="POST")
        try:
            with opener.open(request,timeout=30) as r: code,data=r.status,r.read()
        except urllib.error.HTTPError as e: code,data=e.code,e.read()
        assert code==status,(route,code,data[:500])
        return data
    def upload(content=source, name="shared_filter_fixture.csv", order="YMD"):
        boundary="shared-filter-"+uuid.uuid4().hex
        form=("--"+boundary+'\r\nContent-Disposition: form-data; name="dateOrder"\r\n\r\n'+order+'\r\n--'+boundary+'\r\nContent-Disposition: form-data; name="files"; filename="'+name+'"\r\nContent-Type: text/csv\r\n\r\n').encode()+content+("\r\n--"+boundary+"--\r\n").encode()
        return json.loads(call("import",body=form,mime="multipart/form-data; boundary="+boundary))
    imported=upload();c=imported["Config"]
    c.update(End=24,Light=8,Dark=18,IntakeMode="cumulative",FilterRERRange=True,RemoveOutliers=True,BinMinutes=30)
    box=dict(Config=c,Metrics=["rer","feed","ee"],Period="Overall",ShowPoints=True,ShowStats=True)
    qc=dict(Config=c,DietKcalPerG=3.5,EndpointN=1,EndpointMode="records",MinCoveragePercent=0,ShowLabels=True,ShowReferences=True,ShowFit=True)
    for route,payload in [("boxplots",box),("box-data-csv",box),("qc",qc),("qc-csv",qc)]: assert b"Time plots" in call(route,payload,status=400)
    raw=json.loads(call("boxplots",{**box,"UseRawData":True}))
    assert raw["DataSource"]["Mode"]=="raw" and raw["Request"]["Config"]["RemoveOutliers"] is False
    time_plot=json.loads(call("render",c));info=time_plot["DataSource"];snapshot=info["SnapshotID"]
    assert (info["InputRows"],info["KeptRows"],info["RemovedRows"],info["MaskedCells"],info["BoundaryRows"])==(192,188,4,0,4)
    assert time_plot["Summary"]["RERRangeExcludedRows"] == 1 and time_plot["Summary"]["ThreeSDExcludedRows"] == 3
    box.update(FilterSnapshotID=snapshot);qc.update(FilterSnapshotID=snapshot)
    filtered=json.loads(call("boxplots",box));quality=json.loads(call("qc",qc))
    assert filtered["DataSource"]==quality["DataSource"]==info
    for graph in filtered["Graphs"]:
        animal=next(s for s in graph["Phases"][0]["Subjects"] if s["ID"]=="R01:1")
        assert animal["N"]=={"rer":44,"feed":43,"ee":44}[graph["Metric"]]
    cleaned=call("clean-csv",{"FilterSnapshotID":snapshot})
    assert snapshot.encode() in cleaned
    csv_rows=list(csv.reader(io.StringIO(cleaned.decode("utf-8-sig"))))
    main=next(i for i,r in enumerate(csv_rows) if r[:4]==["Date","Time","Animal No.","Box"])
    assert len(csv_rows[main+2:])==188
    retained = {(r["Animal No."], r["Time"]): r for r in (dict(zip(csv_rows[main], row)) for row in csv_rows[main+2:])}
    assert all(("R01:1", time) not in retained for time in ("13:00:00", "14:00:00", "15:00:00", "16:00:00"))
    missing = retained[("R01:4", "10:30:00")]
    assert all(not missing[m] for m in ("VO2(3)","VCO2(3)","RER","H(3)"))
    assert all(missing[m] for m in ("XT+YT","Feed","Drink"))
    data={}
    for route,name,payload in [("box-data-csv","box_subject_means.csv",box),("qc-csv","qc_subject_summary.csv",qc),("box-pdf","box_rer.pdf",{**box,"GraphKey":"rer"}),("qc-pdf","qc_scatter.pdf",{**qc,"GraphKey":"energy_vs_mass"})]:
        data[name]=call(route,payload)
        if name.endswith(".csv"):
            table=list(csv.DictReader(io.StringIO(data[name].decode("utf-8-sig"))))
            assert all(r["data_source"]=="filtered" and r["filter_snapshot_id"]==snapshot and r["source_verified"]=="true" for r in table)
        else: assert data[name].startswith(b"%PDF") and b"/Subtype /Image" not in data[name]
    packed=call("qc-bundle",qc)
    with zipfile.ZipFile(io.BytesIO(packed)) as z:
        assert json.loads(z.read("data_source.json"))==info
        intervals=list(csv.DictReader(io.StringIO(z.read("qc_intervals.csv").decode("utf-8-sig"))))
        for r in intervals:
            if r["subject"]=="R01:1" and ({float(r["start_h"]),float(r["end_h"])} & {5,6,7,8}): assert r["included"]=="false"
    bundle=call("bundle",c)
    with zipfile.ZipFile(io.BytesIO(bundle)) as z:
        assert z.read("cleaned_data.csv")==cleaned
        events = list(csv.DictReader(io.StringIO(z.read("excluded_timepoints.csv").decode("utf-8-sig"))))
        assert [(e["filter_rule"], e["trigger_metrics"]) for e in events] == [
            ("rer_range","rer"),("three_sd","vo2"),("three_sd","feed"),("three_sd","mass")]
    # Plotting-only changes preserve both filter identity and exported values.
    style={**c,"Rolling":12,"Metric":"feed"}
    rerender=json.loads(call("render",style));assert rerender["DataSource"]["SnapshotID"]==snapshot
    styled=call("clean-csv",{"FilterSnapshotID":snapshot})
    styled_rows=list(csv.reader(io.StringIO(styled.decode("utf-8-sig"))))
    styled_main=next(i for i,r in enumerate(styled_rows) if r[:2]==["Date","Time"])
    assert styled_rows[styled_main:]==csv_rows[main:] and b"TimePlot.Rolling,12" in styled
    call("boxplots",{**box,"Config":{**c,"Start":1}},status=400)
    call("qc",{**qc,"FilterSnapshotID":"forged"},status=400)
    # Manual raw mode remains explicit and auditable.
    raw_qc=json.loads(call("qc",{**qc,"UseRawData":True}))
    assert raw_qc["DataSource"]["Mode"]=="raw" and not raw_qc["Request"]["Config"]["FilterRERRange"]
    again=upload(cleaned,"TSE_TimePlot_cleaned.csv","DMY")
    call("boxplots",box,status=400);call("clean-csv",{"FilterSnapshotID":snapshot},status=400)
    assert len(again["Runs"])==1 and len(again["Subjects"])==4 and again["TimePlotRestored"] and again["Config"]["IntakeMode"]=="cumulative"
    clean_c=again["Config"];clean_c.update(End=24,Light=8,Dark=18)
    clean_info=json.loads(call("render",clean_c))["DataSource"]
    clean_box=json.loads(call("boxplots",{**box,"Config":clean_c,"FilterSnapshotID":clean_info["SnapshotID"]}))
    animal=next(s for g in clean_box["Graphs"] if g["Metric"]=="feed" for s in g["Phases"][0]["Subjects"] if s["ID"]=="R01:1")
    assert animal["N"]==43 and abs(animal["Value"]-.1)<1e-10
    clean_qc=call("qc-bundle",{**qc,"Config":clean_c,"FilterSnapshotID":clean_info["SnapshotID"]})
    with zipfile.ZipFile(io.BytesIO(clean_qc)) as z:
        intervals=list(csv.DictReader(io.StringIO(z.read("qc_intervals.csv").decode("utf-8-sig"))))
        gap=next(r for r in intervals if r["subject"]=="R01:1" and float(r["start_h"])==4.5 and float(r["end_h"])==5.5)
        assert gap["included"]=="false" and "已删除时点" in gap["reason"]
    data.update({"TSE_TimePlot_cleaned.csv":cleaned,"qc_analysis.zip":packed,"source_fixture.csv":source})
    for name,value in data.items(): (output/name).write_bytes(value)
    result=dict(version=VERSION,snapshot=info,blocked_without_Time_plots=True,manual_raw_override_verified=True,Box_QC_share_identical_source=True,CSV_rows=188,all_flagged_timepoints_removed=True,source_gas_missing_retained=True,exclusions_record_trigger_metrics=True,CSV_and_bundle_identical=True,rolling_preserves_measurements_and_updates_settings=True,stale_and_forged_sources_rejected=True,QC_does_not_bridge_deleted_EE_rows=True,reimport_preserves_interval_intake_and_deleted_gaps=True,vector_PDF_exports=True,import_invalidates_snapshot=True)
    (output/"http_checks.json").write_text(json.dumps(result,indent=2))
    print(json.dumps(result))
finally:
    if app.poll() is None: app.terminate();app.wait(timeout=5)
