"""Compiled-app export-format matrix, reimport, apply and Box legend checks.
Usage: python3 qa/processing_export_http_check.py BINARY OUTPUT_DIR
Synthetic measurements; no biological conclusions are inferred.
"""
import base64
import csv
import io
import itertools
import json
import re
import xml.etree.ElementTree as ET
import subprocess
import sys
import urllib.error
import urllib.request
import uuid
import zipfile
from datetime import datetime, timedelta
from pathlib import Path

VERSION = (Path(__file__).resolve().parents[1] / "cmd/tse-timeplot/VERSION").read_text().strip()

binary, output = map(Path, sys.argv[1:3]);output.mkdir(parents=True, exist_ok=True)
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
app = subprocess.Popen([str(binary), "-no-browser"], stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)

def source(start, hours):
    rows = [["Box", "Animal No.", "Weight [g]"], [1, 1, 25], [2, 2, 26], [],
            ["Date", "Time", "Animal No.", "Box", "VO2(3)", "VCO2(3)", "RER", "H(3)", "Feed", "Drink", "Weight", "Group"]]
    for animal in [1, 2]:
        for h in range(hours+1):
            at = start+timedelta(hours=h)
            rows.append([at.strftime("%Y-%m-%d"), at.strftime("%H:%M:%S"), animal, animal, 100+h, 80, .75+animal*.02+h*.001, .4, h*.1, h*.2, 24+animal, animal-1])
    stream=io.StringIO();csv.writer(stream).writerows(rows);return stream.getvalue().encode()

inputs=[("long.csv", source(datetime(2026,11,1,8),48), "YMD", "cumulative"),
        ("short.csv", source(datetime(2026,11,10,8),24), "YMD", "cumulative")]

def table(data):
    rows=list(csv.reader(io.StringIO(data.decode("utf-8-sig"))))
    i=next(i for i,r in enumerate(rows) if r[:2]==["Date","Time"])
    return [dict(zip(rows[i],r)) for r in rows[i+2:]]

def check_box_geometry(graph, request):
    root=ET.fromstring(graph["SVG"]);ns={"s":"http://www.w3.org/2000/svg"}
    paths=[[float(n) for n in re.findall(r"-?\d+(?:\.\d+)?",p.attrib["d"])] for p in root.findall("s:path",ns) if p.attrib.get("stroke")=="#334155"]
    bottom=request["Config"]["Height"]-105;top=124 if graph.get("Window") else 108
    yt=[v for v in paths if len(v)==4 and v[0]==92 and v[1]==v[3] and abs(v[2]-92)==5]
    xt=[v for v in paths if len(v)==4 and v[1]==bottom and v[0]==v[2] and abs(v[3]-bottom)==5]
    assert yt and len(xt)==2*len(graph["Phases"])
    assert all((v[2]>v[0])==(request["YTickDirection"]=="in") for v in yt)
    assert all((v[3]<v[1])==(request["XTickDirection"]=="in") for v in xt)
    comparisons=[v for v in paths if v[1]==top-9 or len(v)==8 and v[1]==top-4 and v[3]==top-9]
    assert len(comparisons)==len(graph["Phases"])
    if request["ComparisonLineStyle"]=="line":assert all(len(v)==4 and v[1]==v[3] for v in comparisons)
    else:assert all(len(v)==8 and v[0]==v[2] and v[4]==v[6] and v[3]==v[5] for v in comparisons)
    legend=[t for t in root.findall("s:text",ns) if t.text in request["Config"]["GroupNames"] and float(t.attrib["y"])<80]
    assert len(legend)==2 and legend[0].attrib["x"]==legend[1].attrib["x"]
    assert float(legend[0].attrib["x"])>float(root.attrib["width"])*.5
    assert float(legend[0].attrib["y"])<float(legend[1].attrib["y"])
    assert [t.text for t in legend]==request["Config"]["GroupNames"]
    metadata=json.loads(root.find("s:metadata",ns).text)
    for field in ["XTickDirection","YTickDirection","ComparisonLineStyle"]:assert metadata[field]==request[field]

def check_mean_marker(graph, svg, marker):
    root = ET.fromstring(svg)
    ns = {"s": "http://www.w3.org/2000/svg"}
    assert json.loads(root.find("s:metadata", ns).text)["MeanMarker"] == marker
    glyphs = [
        (node.tag.rsplit("}", 1)[-1], node.attrib)
        for node in root.iter()
        if node.tag.rsplit("}", 1)[-1] in ("path", "rect")
        and "#172B4D" in (node.get("stroke"), node.get("fill"))
    ]
    boxes = sum(group["N"] > 0 for phase in graph["Phases"] for group in phase["Groups"])
    assert boxes and len(glyphs) == boxes * {"diamond": 1, "cross": 2, "square": 1, "none": 0}[marker]
    for shape, attributes in glyphs:
        if marker == "square":
            assert shape == "rect" and attributes["width"] == attributes["height"] == "8.000"
        else:
            assert shape == "path"
            points = [float(v) for v in re.findall(r"-?\d+\.\d+", attributes["d"])]
            if marker == "diamond":
                assert len(points) == 8 and attributes["d"].endswith(" Z")
                x, y = points[0], points[3]
                assert all(abs(a-b) < 1e-6 for a,b in zip(points, [x,y-5,x+5,y,x,y+5,x-5,y]))
            else:
                assert len(points) == 4 and attributes["fill"] == "none"
                assert (points[0] == points[2] and abs(points[3]-points[1]-8) < 1e-6
                        or points[1] == points[3] and abs(points[2]-points[0]-8) < 1e-6)
    foot = [node.text for node in root.findall("s:text", ns) if (node.text or "").startswith("Dots: animal means")]
    assert len(foot) == 1
    if marker == "none":
        assert "group mean" not in foot[0]
    else:
        assert marker.title() + ": group mean" in foot[0]
    return glyphs

def box_paths(graph, color=None):
    root = ET.fromstring(graph["SVG"])
    paths = root.iter("{http://www.w3.org/2000/svg}path")
    return [
        (path, [float(v) for v in re.findall(r"-?\d+(?:\.\d+)?", path.attrib["d"])])
        for path in paths if color is None or path.get("stroke") == color
    ]

def check_split_figures(call, request):
    config = {**request["Config"], "Colors": ["#96ACD3", "#DACEB8"], "LineWidth": 3.6}
    request = {**request, "Config": config, "Metrics": ["rer", "vo2"],
               "Period": "All", "PAdjust": "BH", "ShowPoints": False}
    unsplit = json.loads(call("boxplots", request))["Graphs"]
    wider_gap = json.loads(call("boxplots", {**request, "PeriodGap": 90}))["Graphs"]
    assert len(unsplit) == len(wider_gap) == 2
    bottom = config["Height"] - 105
    def period_centers(graph):
        ticks = sorted(v[0] for _, v in box_paths(graph, "#334155")
                       if len(v) == 4 and v[1] == bottom and v[0] == v[2] and v[3] == bottom + 5)
        assert len(ticks) == 6
        return [(ticks[i] + ticks[i + 1]) / 2 for i in (0, 2, 4)]

    for graph, spaced in zip(unsplit, wider_gap):
        centers = period_centers(graph)
        wider_centers = period_centers(spaced)
        assert graph["Phases"] == spaced["Phases"]
        assert all(wider_centers[i + 1] - wider_centers[i] > centers[i + 1] - centers[i] for i in (0, 1))
        for color in config["Colors"]:
            assert sum(p.get("fill") == color and p.get("d").endswith(" Z")
                       for p, _ in box_paths(graph)) == 3

    split_request = {**request, "SplitPeriods": True, "ComparisonPosition": "near",
                     "MeanColors": ["#CA1234", ""]}
    report = json.loads(call("boxplots", split_request))
    split = report["Graphs"]
    assert len(split) == 6 and len({g["Key"] for g in split}) == 6
    for graph in split:
        original = next(g for g in unsplit if g["Metric"] == graph["Metric"])
        phase = next(p for p in original["Phases"] if p["Period"] == graph["DisplayPeriod"])
        assert graph["Key"] == original["Key"] + "_" + phase["Period"].lower()
        assert graph["Phases"] == [phase]
        assert (graph["MinY"], graph["MaxY"]) == (original["MinY"], original["MaxY"])
        paths = box_paths(graph)
        strokes = [p for p, _ in paths if p.get("stroke") not in (None, "none")]
        assert len(strokes) > 10 and all(float(p.get("stroke-width")) == 3.6 for p in strokes)
        for color in ("#CA1234", "#DACEB8"):
            assert sum(p.get("fill") == color and p.get("d").endswith(" Z") for p, _ in paths) == 1
        highest = max(s["Value"] for s in phase["Subjects"])
        anchor = bottom - (highest - graph["MinY"]) / (graph["MaxY"] - graph["MinY"]) * (bottom - 108)
        bars = [v for _, v in box_paths(graph, "#334155")
                if len(v) == 4 and v[0] > 92 and v[2] > v[0] and v[1] == v[3]]
        assert len(bars) == 1 and abs(bars[0][1] - (anchor - 12.6)) < .002

    for route in ("box-data-csv", "box-statistics-csv", "box-readings-csv"):
        assert call(route, split_request) == call(route, request)
    phases = json.loads(call("boxplots", {**split_request, "Daily": True, "Period": "Phases"}))
    assert len(phases["Graphs"]) == 4
    assert all(g["Window"]["Day"] == 1 and g["DisplayPeriod"] in ("Light", "Dark") for g in phases["Graphs"])
    for fmt, metric in (("both", "rer"), ("svg", "")):
        endpoint = "box-figures?format=" + fmt + "&metric=" + metric
        rows = [json.loads(line) for line in call(endpoint + "&figureHash=" + report["FigureHash"], split_request).splitlines()]
        expected = [g for g in split if not metric or g["Metric"] == metric]
        assert rows[-1]["Count"] == len(rows) - 1 == len(expected) * (2 if fmt == "both" else 1)
        files = {row["Name"]: base64.b64decode(row["Data"]) for row in rows[:-1]}
        for graph in expected:
            name = graph["Key"] + "_boxplot"
            assert files[name + ".svg"] == graph["SVG"].encode()
            if fmt == "both":
                pdf = files[name + ".pdf"]
                assert pdf.startswith(b"%PDF-") and b"/Subtype /Image" not in pdf
    call("box-figures?format=svg&figureHash=stale", split_request, status=400)
    call("box-figures?format=gif", split_request, status=400)
    call("boxplots", {**split_request, "ComparisonPosition": "invalid"}, status=400)
    call("boxplots", {**split_request, "MeanColors": ["invalid", ""]}, status=400)

try:
    assert VERSION in app.stdout.readline();url=app.stdout.readline().strip()
    def call(route,payload=None,body=None,mime="application/json",status=200):
        req=urllib.request.Request(url+"api/"+route,data=json.dumps(payload or {}).encode() if body is None else body,headers={"Content-Type":mime},method="POST")
        try:
            with opener.open(req,timeout=30) as r:code,data=r.status,r.read()
        except urllib.error.HTTPError as e:code,data=e.code,e.read()
        assert code==status,(route,code,data[:500]);return data
    def upload(items):
        boundary="export-check-"+uuid.uuid4().hex;parts=[("--"+boundary+'\r\nContent-Disposition: form-data; name="importMode"\r\n\r\nreplace\r\n').encode()]
        for i,(name,data,order,intake) in enumerate(items,1):
            for key,value in [("dateOrder"+str(i),order),("intake"+str(i),intake)]:
                parts.append(("--"+boundary+'\r\nContent-Disposition: form-data; name="'+key+'"\r\n\r\n'+value+'\r\n').encode())
            parts.extend([("--"+boundary+'\r\nContent-Disposition: form-data; name="files"; filename="'+name+'"\r\n\r\n').encode(),data,b"\r\n"])
        parts.append(("--"+boundary+"--\r\n").encode())
        return json.loads(call("crop-import",body=b"".join(parts),mime="multipart/form-data; boundary="+boundary))
    def qc_totals(imported):
        cfg=imported["Config"]
        filtered=json.loads(call("render",cfg))
        report=json.loads(call("qc",dict(Config=cfg,FilterSnapshotID=filtered["DataSource"]["SnapshotID"],DietKcalPerG=3,EndpointN=1,EndpointMode="records",MinCoveragePercent=0)))
        return {s["ID"]:{k:s.get(k) for k in ["ValidIntervals","CoveredHours","CoveragePercent","MatchedFoodG","EnergyIntake","EnergyExpenditure","EnergyBalance"]} for s in report["Subjects"]}
    reimports=[];cases=[];golden_qc={};style_cases=[];marker_cases=[]
    for mode in ["combine","crop"]:
        imported=upload(inputs)
        c=dict(Mode=mode,SourceHash=imported["SourceHash"],Alignment="clock",CombineRange="overlap",IntakeMode="per-run",Light=8,Dark=18,FontFamily="Arial",RunWindows=[dict(Run="R01",Start="2026-11-02T08:00:00",End="2026-11-03T08:00:00",Confirmed=True)])
        prefix="run" if mode=="combine" else "crop"
        export_run={"ExportRun":"R01"} if mode=="crop" else {}
        gold_bytes=call(prefix+"-csv",{**c,**export_run});gold=table(gold_bytes)
        assert b"Export_Date_Order,DMY" in gold_bytes and b"Export_Intake_Modes,feed,interval,drink,interval" in gold_bytes
        baseline=json.loads(call(prefix+"-preview",c))
        for order,feed,drink in itertools.product(["DMY","MDY","YMD"],["interval","cumulative"],["interval","cumulative"]):
            selected={**c,"ExportDateOrder":order,"ExportFeedMode":feed,"ExportDrinkMode":drink,**export_run}
            data=call(prefix+"-csv",selected);rows=table(data)
            assert len(rows)==len(gold)
            sums={}
            for expected,row in zip(gold,rows):
                actual=datetime.strptime(row["Date"],{"DMY":"%d/%m/%Y","MDY":"%m/%d/%Y","YMD":"%Y-%m-%d"}[order])
                assert actual==datetime.strptime(expected["Date"],"%d/%m/%Y")
                assert all(row[k]==expected[k] for k in ["Time","Box","VO2(3)","Source.DateTime","Source.Subject","Source.Run"])
                key=(row["Animal No."],row["Source.Run"]);sums.setdefault(key,{"Feed":0.,"Drink":0.})
                for channel,typ in [("Feed",feed),("Drink",drink)]:
                    raw=expected[channel]
                    if typ=="interval":assert row[channel]==raw
                    elif raw=="":assert row[channel]==row["Export."+channel+".Interval"]==""
                    else:
                        sums[key][channel]+=float(raw)
                        assert abs(float(row[channel])-sums[key][channel])<1e-10
                        assert abs(float(row["Export."+channel+".Interval"])-float(raw))<1e-10
            preview=json.loads(call(prefix+"-preview",selected))
            assert preview["Changes"]==baseline["Changes"] and preview["AfterSVG"]==baseline["AfterSVG"]
            packed=call(prefix+"-bundle",selected)
            with zipfile.ZipFile(io.BytesIO(packed)) as z:
                assert z.read("combined.csv" if mode=="combine" else "cropped_R01.csv")==data
                plan=json.loads(z.read("combined_plan.json" if mode=="combine" else "crop_plan.json"))["Plan"]
                assert [plan["ExportDateOrder"],plan["ExportFeedMode"],plan["ExportDrinkMode"]]==[order,feed,drink]
                for name,raw,_,_ in inputs:
                    assert next(z.read(n) for n in z.namelist() if n.startswith("input/") and n.endswith(name))==raw
            report=call(prefix+"-report",selected).decode("utf-8-sig")
            assert "导出日期格式："+order in report
            if "cumulative" in [feed,drink]:assert "伴随" in report or "Export.Feed.Interval" in report
            case="_".join([mode,order,feed,drink]);cases.append(case);reimports.append((case,data,gold,order,feed,drink))
            if order=="YMD" and feed=="cumulative" and drink=="interval":
                (output/(mode+"_YMD_cumulative_feed.csv")).write_bytes(data)
                (output/(mode+"_processing_report.txt")).write_text(report)
        # Output representation must not change the internally applied intake.
        default_applied=json.loads(call(prefix+"-apply",c))
        default_qc=qc_totals(default_applied)
        applied=json.loads(call(prefix+"-apply",{**c,"ExportDateOrder":"MDY","ExportFeedMode":"cumulative","ExportDrinkMode":"cumulative"}))
        assert qc_totals(applied)==default_qc
        cfg=applied["Config"];cfg["GroupNames"]=["Control group","Treatment group"]
        filtered=json.loads(call("render",cfg));snapshot=filtered["DataSource"]["SnapshotID"]
        box=dict(Config=cfg,Metrics=["rer"],Period="Overall",FilterSnapshotID=snapshot,ShowPoints=True,ShowStats=True,FirstDay=1,LastDay=1,IncludePartial=True)
        for daily in [False,True]:
            b={**box,"Daily":daily};default_report=json.loads(call("boxplots",b));graphs=default_report["Graphs"]
            assert graphs
            for field,expected in [("XTickDirection","out"),("YTickDirection","out"),("ComparisonLineStyle","line"),("MeanMarker","diamond")]:assert default_report["Request"][field]==expected
            for graph in graphs:check_box_geometry(graph,default_report["Request"])
            if mode=="combine":
                original_csv={route:call(route,b) for route in ["box-data-csv","box-statistics-csv"]}
                for marker in ("diamond", "cross", "square", "none"):
                    styled = {**b, "MeanColors": ["#172B4D", "#172B4D"]}
                    if marker != "diamond":
                        styled["MeanMarker"] = marker
                    marked = json.loads(call("boxplots", styled))
                    assert marked["Request"]["MeanMarker"] == marker
                    g = marked["Graphs"][0]
                    assert g["Phases"] == graphs[0]["Phases"]
                    glyphs = check_mean_marker(g, g["SVG"], marker)
                    req = {**styled, "GraphKey":g["Key"]}
                    svg = call("box-svg", req)
                    pdf = call("box-pdf", req)
                    assert check_mean_marker(g, svg.decode(), marker) == glyphs
                    assert pdf.startswith(b"%PDF-") and b"/Subtype /Image" not in pdf
                    with zipfile.ZipFile(io.BytesIO(call("box-bundle", styled))) as z:
                        assert json.loads(z.read("settings.json"))["Request"]["MeanMarker"] == marker
                        assert z.read("boxplots/"+g["Key"]+".svg").decode() == g["SVG"]
                        assert z.read("boxplots/"+g["Key"]+".pdf").startswith(b"%PDF-")
                    for route, data in original_csv.items():
                        assert call(route, styled) == data
                    kind = "daily" if daily else "summary"
                    (output/f"box_{kind}_mean_{marker}.pdf").write_bytes(pdf)
                    (output/f"box_{kind}_mean_{marker}.svg").write_bytes(svg)
                    marker_cases.append([daily, marker])
                for x,y,line in itertools.product(["out","in"],["out","in"],["line","bracket"]):
                    styled={**b,"XTickDirection":x,"YTickDirection":y,"ComparisonLineStyle":line}
                    styled_report=json.loads(call("boxplots",styled));assert styled_report["DataSource"]["SnapshotID"]==snapshot
                    for before,after in zip(graphs,styled_report["Graphs"]):
                        assert before["Phases"]==after["Phases"];check_box_geometry(after,styled_report["Request"])
                    for route,data in original_csv.items():assert call(route,styled)==data
                    style_cases.append([daily,x,y,line])
                    if (x,y,line)==("in","out","bracket"):
                        kind="daily" if daily else "summary";g=styled_report["Graphs"][0]
                        (output/("box_"+kind+"_mixed_ticks_bracket.svg")).write_text(g["SVG"])
                        packed_style=call("box-bundle",styled)
                        with zipfile.ZipFile(io.BytesIO(packed_style)) as z:
                            settings=json.loads(z.read("settings.json"))["Request"]
                            assert [settings[k] for k in ["XTickDirection","YTickDirection","ComparisonLineStyle"]]==[x,y,line]
                            pdf=z.read("boxplots/"+g["Key"]+".pdf");assert pdf.startswith(b"%PDF-") and b"/Subtype /Image" not in pdf
                            (output/("box_"+kind+"_mixed_ticks_bracket.pdf")).write_bytes(pdf)
                            (output/("box_"+kind+"_style_settings.json")).write_bytes(z.read("settings.json"))
                for field in ["XTickDirection","YTickDirection","ComparisonLineStyle","MeanMarker"]:call("boxplots",{**b,field:"invalid"},status=400)
            for graph in graphs:
                svg=graph["SVG"]
                assert "A = " not in svg and "B = " not in svg
                assert all(">"+g+"</text>" in svg for g in cfg["GroupNames"])
            pdf=call("box-pdf",{**b,"GraphKey":graphs[0]["Key"]});assert pdf.startswith(b"%PDF-")
            if mode=="combine":
                (output/("box_"+("daily" if daily else "summary")+".pdf")).write_bytes(pdf)
                (output/("box_"+("daily" if daily else "summary")+".svg")).write_text(graphs[0]["SVG"])
            precise=json.loads(call("boxplots",{**b,"SignificanceMode":"pvalue"}))["Graphs"]
            for star_graph,number_graph in zip(graphs,precise):
                assert star_graph["Phases"]==number_graph["Phases"]
                assert " n=" not in number_graph["SVG"]
                for group in cfg["GroupNames"]:assert number_graph["SVG"].count(">"+group+"</text>")==len(number_graph["Phases"])+1
                for phase in number_graph["Phases"]:
                    p=phase["Stats"].get("P")
                    expected="P = NA" if p is None else "P = "+format(p,".4f")
                    assert ">"+expected+"</text>" in number_graph["SVG"]
                    star="NA" if p is None else "***" if p<.001 else "**" if p<.01 else "*" if p<.05 else "ns"
                    assert ">"+star+"</text>" in star_graph["SVG"]
            precise_pdf=call("box-pdf",{**b,"SignificanceMode":"pvalue","GraphKey":precise[0]["Key"]});assert precise_pdf.startswith(b"%PDF-")
            if mode=="combine":
                (output/("box_"+("daily" if daily else "summary")+"_pvalue.pdf")).write_bytes(precise_pdf)
                (output/("box_"+("daily" if daily else "summary")+"_pvalue.svg")).write_text(precise[0]["SVG"])
        if mode == "combine":
            check_split_figures(call, box)
    # Each generated file declares its dates and independent channel modes.
    for case,data,gold,order,feed,drink in reimports:
        imported=upload([(case+".csv",data,"AUTO","auto")]);run=imported["Runs"][0]
        assert [run["DateOrder"],run["FeedInputMode"],run["DrinkInputMode"]]==[order,feed,drink]
        mode=case.split("_",1)[0];totals=qc_totals(imported)
        if mode not in golden_qc:golden_qc[mode]=totals
        else:
            assert totals.keys()==golden_qc[mode].keys()
            for animal,fields in totals.items():
                for field,value in fields.items():
                    want=golden_qc[mode][animal][field]
                    assert (value is None)==(want is None)
                    if value is not None:assert abs(value-want)<1e-9,(case,animal,field,value,want)
        back=table(call("run-csv",dict(Alignment="absolute",IntakeMode="per-run")))
        expected={(r["Source.Subject"],r["Source.DateTime"]):r for r in gold}
        assert len(back)==len(gold)
        for row in back:
            match=expected[(row["Source.Subject"],row["Source.DateTime"])]
            for k in ["Feed","Drink"]:
                assert (row[k]=="")== (match[k]=="")
                if row[k]!="":assert abs(float(row[k])-float(match[k]))<1e-10,(case,k,row,match)
    for field in ["ExportDateOrder","ExportFeedMode","ExportDrinkMode"]:
        call("run-csv",{field:"invalid"},status=400)
    result=dict(version=VERSION,export_matrix_cases=len(cases),exact_reimports=len(reimports),defaults_DMY_interval=True,independent_feed_drink=True,preview_unchanged=True,source_files_unchanged=True,CSV_ZIP_identical=True,plan_and_report_match=True,applied_analysis_unchanged=True,reimport_QC_totals_unchanged=True,Box_summary_daily_names_only=True,Box_stars_and_four_decimal_P=True,Box_annotations_preserve_statistics=True,Box_axis_group_names_without_counts=True,Box_style_matrix_cases=len(style_cases),Box_outward_plain_defaults=True,Box_independent_XY_ticks=True,Box_line_and_bracket=True,Box_vertical_upper_right_legend=True,Box_style_metadata_and_bundle=True,Box_style_CSVs_unchanged=True,PDFs_exported=True,invalid_settings_rejected=True)
    result["Box_mean_marker_cases"] = marker_cases
    result["Box_split_style_and_batch_checks"] = True
    (output/"http_checks.json").write_text(json.dumps(result,indent=2));print(json.dumps(result))
finally:
    if app.poll() is None:app.terminate();app.wait(timeout=5)
