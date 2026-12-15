"""Batched Crop, any-two windows and validated Continuous via real routes.
Usage: python3 qa/processing_v15_http_check.py BINARY OUTPUT_DIR
All input measurements are synthetic software-validation data.
"""
import csv
import io
import json
import subprocess
import sys
import urllib.error
import urllib.request
import uuid
import xml.etree.ElementTree as ET
import zipfile
from datetime import datetime,timedelta
from pathlib import Path

VERSION = (Path(__file__).resolve().parents[1] / "cmd/tse-timeplot/VERSION").read_text().strip()

binary,output=map(Path,sys.argv[1:3]);output.mkdir(parents=True,exist_ok=True)
app=subprocess.Popen([str(binary),"-no-browser"],stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
def raw(start,hours,base=10,animal_offset=0,cumulative=False,step=15,boxes=(1,2),animals=(101,102)):
    rows=[["Box","Animal No.","Weight [g]"],*[ [box,animal+animal_offset,25+i] for i,(box,animal) in enumerate(zip(boxes,animals)) ],[],["Date","Time","Animal No.","Box","VO2(3)","VCO2(3)","RER","H(3)","Feed","Drink","Weight","Group"]]
    for n,(box,animal) in enumerate(zip(boxes,animals),1):
        for i in range(int(hours*60/step)+1):
            at=start+timedelta(minutes=step*i)
            rows.append([at.strftime("%Y-%m-%d"),at.strftime("%H:%M:%S"),animal+animal_offset,box,base+i,80,.75+n*.01+base*.001,.4,i*.1 if cumulative else .1+base*.01,.2,24+n,n-1])
    s=io.StringIO();csv.writer(s).writerows(rows);return s.getvalue().encode()
def measurements(data):
    rows=list(csv.reader(io.StringIO(data.decode("utf-8-sig"))))
    i=next(i for i,r in enumerate(rows) if r[:2]==["Date","Time"])
    return [dict(zip(rows[i],r)) for r in rows[i+2:]]
try:
    assert VERSION in app.stdout.readline();url=app.stdout.readline().strip()
    def call(route,payload=None,body=None,mime="application/json",status=200):
        req=urllib.request.Request(url+"api/"+route,data=json.dumps(payload or {}).encode() if body is None else body,headers={"Content-Type":mime},method="POST")
        try:
            with opener.open(req,timeout=30) as r:code,data=r.status,r.read()
        except urllib.error.HTTPError as e:code,data=e.code,e.read()
        assert code==status,(route,code,data[:600]);return data
    def upload(items,mode=None,hash=None,status=200):
        boundary="processing15-"+uuid.uuid4().hex;parts=[]
        fields=[]
        if mode is not None:fields.append(("importMode",mode))
        if hash is not None:fields.append(("sourceHash",hash))
        for key,value in fields:parts.append(("--"+boundary+'\r\nContent-Disposition: form-data; name="'+key+'"\r\n\r\n'+value+'\r\n').encode())
        for i,(name,data,intake) in enumerate(items,1):
            for key,value in [("dateOrder"+str(i),"YMD"),("intake"+str(i),intake)]:parts.append(("--"+boundary+'\r\nContent-Disposition: form-data; name="'+key+'"\r\n\r\n'+value+'\r\n').encode())
            parts.extend([("--"+boundary+'\r\nContent-Disposition: form-data; name="files"; filename="'+name+'"\r\n\r\n').encode(),data,b"\r\n"])
        parts.append(("--"+boundary+"--\r\n").encode());return json.loads(call("crop-import",body=b"".join(parts),mime="multipart/form-data; boundary="+boundary,status=status))
    start=datetime(2026,11,1,8);first=raw(start,2,10);second=raw(start+timedelta(hours=2,minutes=30),2,20);third=raw(start+timedelta(days=1),2,30)
    one=upload([("first.csv",first,"interval")])
    single=json.loads(call("crop-window",dict(SourceHash=one["SourceHash"])))
    assert single["Ready"] and single["Window"]["Mode"]=="custom"
    basis_checks=[]
    for basis,fields in [("start_end",dict(Start="2026-11-01T09:00:00",End="2026-11-01T10:00:00")),("start_duration",dict(Start="2026-11-01T09:00:00",DurationHours=1)),("end_duration",dict(End="2026-11-01T10:00:00",DurationHours=1))]:
        c=dict(SourceHash=one["SourceHash"],CombineRange="custom",RunWindows=[dict(Run="R01",Basis=basis,**fields)])
        data=call("crop-csv",c);rows=measurements(data);assert len(rows)==10 and all("09:00:00"<=r["Time"]<="10:00:00" for r in rows)
        basis_checks.append(basis)
    many=upload([("second.csv",second,"interval"),("third.csv",third,"interval")],hash=one["SourceHash"])
    assert len(many["Runs"])==3 and len(many["Subjects"])==6 and [r["Count"] for r in many["Runs"]]==[18,18,18]
    source_hash=many["SourceHash"]
    upload([("duplicate.csv",first,"interval")],hash=source_hash,status=400)
    upload([("fresh.csv",raw(start+timedelta(days=2),2,40),"interval"),("bad.csv",b"invalid,file\n","interval")],hash=source_hash,status=400)
    assert json.loads(call("crop-window",dict(SourceHash=source_hash)))["SourceHash"]==source_hash
    upload([("fresh.csv",raw(start+timedelta(days=3),2,50),"interval")],hash="stale",status=400)
    # The two selected Runs are deliberately chosen from three appended files.
    c=dict(SourceHash=source_hash,FirstRun="R01",SecondRun="R02",SameAnimalsConfirmed=False,IntakeMode="per-run",FontFamily="Arial",Light=7,Dark=19)
    review=json.loads(call("continuous-preview",c));assert review["AutomaticChecksPassed"] and not review["Ready"]
    for route in ["continuous-apply","continuous-csv","continuous-bundle"]:call(route,c,status=400)
    def gap_annotation(svg):
        root=ET.fromstring(svg)
        node=root.find(".//{http://www.w3.org/2000/svg}g[@class='continuous-gap']")
        assert node is not None
        return list(node.itertext())
    c["SameAnimalsConfirmed"]=True;p=json.loads(call("continuous-preview",c))
    assert p["Ready"] and (p["InterruptRows"],p["OutputAnimals"],p["OutputRows"])==(2,2,38)
    assert p["GapSeconds"]==1800 and p["GapMinutes"]==30
    assert "两段间隔：30 分 0 秒" in gap_annotation(p["BeforeSVG"])
    assert 'class="continuous-gap"' not in p["AfterSVG"]
    data=call("continuous-csv",c);table=measurements(data)
    assert {r["Box"] for r in table}=={"1","2"} and len({r["Animal No."] for r in table if r["Continuous.Interrupt"]=="FALSE"})==2
    marks=[r for r in table if r["Continuous.Interrupt"]=="TRUE"];assert len(marks)==2
    assert all(r["Time"]=="10:15:00" and all(not v for k,v in r.items() if k not in {"Date","Time","Box","Continuous.Interrupt"}) for r in marks)
    assert not any(old in data for old in (b"Continuous.Interpolated",b"Continuous.Left",b"Continuous.Right",b"Continuous_Interpolated_Rows"))
    packed=call("continuous-bundle",c)
    with zipfile.ZipFile(io.BytesIO(packed)) as z:
        assert z.read("continuous.csv")==data
        assert any(z.read(n)==first for n in z.namelist() if n.startswith("input/"))
        assert json.loads(z.read("continuous_plan.json"))["Preview"]["Rule"]=="mark_short_gap"
        assert z.read("original_ranges.svg").decode()==p["BeforeSVG"]
        assert "原始间隔：30 分 0 秒（1800秒）" in z.read("continuous_report.txt").decode("utf-8-sig")
    applied=json.loads(call("continuous-apply",c));assert len(applied["Runs"])==1 and len(applied["Subjects"])==2 and applied["Config"]["IntakeMode"]=="interval"
    config=applied["Config"];config["PlotMetrics"]=["rer","feed"]
    plotted=json.loads(call("time-edits-complete",config));assert len(plotted["TimePlots"])==2
    cleaned=call("clean-csv",dict(FilterSnapshotID=plotted["DataSource"]["SnapshotID"]));assert b"Continuous.Interrupt" in cleaned
    # Invalid physical identities and chronology never alter current data.
    for bad in [{**c,"FirstRun":"R02","SecondRun":"R01"},{**c,"SourceHash":"stale"}]:
        if bad["SourceHash"]=="stale":call("continuous-apply",bad,status=400)
        else:
            check=json.loads(call("continuous-preview",bad));assert not check["Ready"];call("continuous-apply",bad,status=400)
    mismatch=upload([("first.csv",first,"interval"),("wrong_mice.csv",raw(start+timedelta(hours=3),2,20,animal_offset=5),"interval")],mode="replace")
    bad={**c,"SourceHash":mismatch["SourceHash"]};check=json.loads(call("continuous-preview",bad));assert not check["Ready"] and not check["AutomaticChecksPassed"];call("continuous-csv",bad,status=400)
    # Long gaps use the FIRST occurrence of the ending clock time in file 2.
    first_cumulative=raw(start,2,10,cumulative=True);late=raw(start+timedelta(hours=55),48,20,cumulative=True)
    imported=upload([("early.csv",first_cumulative,"cumulative"),("late.csv",late,"cumulative")],mode="replace")
    long={**c,"SourceHash":imported["SourceHash"],"ExportDateOrder":"YMD","ExportFeedMode":"cumulative"}
    long_p=json.loads(call("continuous-preview",long));assert long_p["Ready"] and long_p["SecondCutoff"]=="2026-11-04 10:00:00" and long_p["ShiftHours"]==-72 and long_p["DiscardedSecondRows"]==154
    assert long_p["GapSeconds"]==53*3600 and "两段间隔：2 天 5 小时 0 分 0 秒" in gap_annotation(long_p["BeforeSVG"])
    long_csv=call("continuous-csv",long);rows=measurements(long_csv);first_later=next(r for r in rows if r["Source.Run"]=="R02")
    assert first_later["Date"]=="2026-11-01" and first_later["Time"]=="10:15:00" and first_later["Source.DateTime"]=="2026-11-04 10:15:00"
    assert abs(float(first_later["Export.Feed.Interval"])-.1)<1e-10
    too_short=upload([("early.csv",first,"interval"),("short.csv",raw(start+timedelta(hours=4),24,20),"interval")],mode="replace")
    short_request={**c,"SourceHash":too_short["SourceHash"]};assert not json.loads(call("continuous-preview",short_request))["Ready"];call("continuous-apply",short_request,status=400)
    # Seconds must be preserved in the exact path across both axis types.
    for seconds, label in [(1827,"30 分 27 秒"),(0,"0 分 0 秒"),(-15,None)]:
        next_start=start+timedelta(hours=2,seconds=seconds)
        pair=upload([("one.csv",raw(start,2,step=3),"interval"),("two.csv",raw(next_start,2,20,step=3),"interval")],mode="replace")
        req={**c,"SourceHash":pair["SourceHash"]}
        assert pair["Config"]["BinMinutes"]==3
        for axis in ("continuous","durations"):
            observed=json.loads(call("continuous-preview",{**req,"PreviewAxis":axis}))
            assert observed["GapSeconds"]==seconds and observed["Ready"]==(seconds>=0)
            if label is None:
                assert 'class="continuous-gap"' not in observed["BeforeSVG"]
            else:
                annotated=gap_annotation(observed["BeforeSVG"])
                assert "两段间隔："+label in annotated
                assert "2026-11-01 10:00:00 → "+next_start.strftime("%Y-%m-%d %H:%M:%S") in annotated
                if seconds:
                    (output/("continuous_gap_"+axis+".svg")).write_text(observed["BeforeSVG"],encoding="utf-8")
    # A 5-minute bin generates one blank row at 08:30 for each BOX.
    # The measured cadence is 1 minute, so this distinguishes the selected bin.
    pair=upload([("old.csv",raw(start,25/60,step=1,boxes=(10,2),animals=(101,999)),"interval"),
                 ("new.csv",raw(start+timedelta(minutes=35),.5,20,step=1,boxes=(10,2),animals=(101,999)),"interval")],mode="replace")
    request={**c,"SourceHash":pair["SourceHash"],"GapBinMinutes":5,"ExportFeedMode":"cumulative"}
    preview=json.loads(call("continuous-preview",request));assert preview["InterruptRows"]==2
    gap_data=call("continuous-csv",request);gap_table=measurements(gap_data)
    assert [(int(r["Box"]),r["Date"],r["Time"]) for r in gap_table]==sorted((int(r["Box"]),r["Date"],r["Time"]) for r in gap_table)
    assert [(r["Box"],r["Time"]) for r in gap_table if r["Continuous.Interrupt"]=="TRUE"]==[("2","08:30:00"),("10","08:30:00")]
    assert all(not v for r in gap_table if r["Continuous.Interrupt"]=="TRUE" for k,v in r.items() if k not in {"Date","Time","Box","Continuous.Interrupt"})
    assert all(r["Export.Feed.Interval"] for r in gap_table if r["Continuous.Interrupt"]=="FALSE")
    header_rows=list(csv.reader(io.StringIO(gap_data.decode("utf-8-sig"))))
    animal_header=next(i for i,r in enumerate(header_rows) if r[:2]==["Box","Animal No."])
    assert [r[0] for r in header_rows[animal_header+1:animal_header+3]]==["2","10"]
    assert len(gap_table)==pair["Runs"][0]["Count"]+pair["Runs"][1]["Count"]+2
    with zipfile.ZipFile(io.BytesIO(call("continuous-bundle",request))) as z:assert z.read("continuous.csv")==gap_data
    (output/"continuous_sorted_interrupts.csv").write_bytes(gap_data)
    for name,value in [("continuous_short.csv",data),("continuous_short.zip",packed),("continuous_long.csv",long_csv),("continuous_Time_result.csv",cleaned)]: (output/name).write_bytes(value)
    for name,value in [("short_preview.json",p),("long_preview.json",long_p),("source_batches.json",many)]: (output/name).write_text(json.dumps(value,indent=2,ensure_ascii=False))
    (output/"continuous_original.svg").write_text(p["BeforeSVG"]);(output/"continuous_short.svg").write_text(p["AfterSVG"]);(output/"continuous_long.svg").write_text(long_p["AfterSVG"])
    result=dict(version=VERSION,continuous_second_precision_and_axis_modes=True,continuous_numeric_box_order=True,continuous_current_bin_blank_rows=True,batch_append_counts=[1,3],duplicate_invalid_and_stale_batches_atomic=True,explicit_replace=True,single_Run_custom_only=True,crop_any_two_pairs=basis_checks,source_rows_preserved=True,short_gap_interrupt_rows=2,blank_values_and_flags=True,same_animals_required=True,wrong_identity_and_order_blocked=True,Continuous_two_animals_one_Run=True,Time_plots_after_continuity=True,CSV_ZIP_identical=True,long_gap_first_clock_cutoff=True,long_gap_shift_hours=-72,long_gap_discarded_prefix_rows=154,second_24h_rejected=True,cumulative_input_before_cut_and_exact_export=True)
    (output/"http_checks.json").write_text(json.dumps(result,indent=2));print(json.dumps(result))
finally:
    if app.poll() is None:app.terminate();app.wait(timeout=5)
