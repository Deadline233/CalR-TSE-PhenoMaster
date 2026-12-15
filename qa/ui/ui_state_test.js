'use strict';
const fs=require('fs'),vm=require('vm'),assert=require('assert');
const html=fs.readFileSync(process.argv[2]||'cmd/tse-timeplot/ui.html','utf8');
assert(html.includes('<select id="dateOrder" required><option value="" selected>'),'an explicit date order must be chosen before importing');
const elements={};function el(id){return elements[id]||(elements[id]={value:'',checked:false,disabled:false,style:{},innerHTML:'',textContent:'',handlers:{},classList:{add(){},remove(){},toggle(){}},addEventListener(k,f){this.handlers[k]=f}})}
const context={document:{getElementById:el,querySelectorAll:()=>[],body:{dataset:{}}},window:{addEventListener(){}},setTimeout:()=>0,clearTimeout(){},Number,Array,Set,console};
vm.createContext(context);vm.runInContext(html.match(/<script>([\s\S]*?)<\/script>/)[1],context);
// Isolate existing feature mechanics from the prerequisite, tested separately.
context.sharedDataChoice=()=>({UseRawData:true,FilterSnapshotID:''});context.verifyDataSource=()=>{};
const d={Subjects:[{ID:'R01:701',Animal:'701',Cage:'1',Run:'R01',File:'example.csv',Group:0,Mass:21,Count:30}],Runs:[{ID:'R01',File:'example.csv',Start:'2026-10-16 09:00:00',End:'2026-10-16 10:00:00',Interval:2,Encoding:'UTF-8',DateOrder:'MDY'}],Metrics:[{Key:'rer',Label:'RER',Unit:''},{Key:'feed',Label:'Food intake',Unit:'g/interval'}],Warnings:[],Config:{Metric:'rer',Title:'RER',End:1,BinMinutes:2,IntakeMode:'cumulative',RemoveOutliers:false}};
context.loaded(d);assert.strictEqual(el('intake').value,'cumulative');assert(el('rtSources').innerHTML.includes('MDY'));assert.strictEqual(el('outliers').checked,false);
vm.runInContext('upload=function(files){capture=files}',context);
const file={name:'example.csv'};const target={files:[file],value:'C:/fakepath/example.csv'};
el('files').handlers.change({target});assert.strictEqual(target.value,'');assert.strictEqual(context.capture[0],file);
d.Config.IntakeMode='interval';context.loaded(d);assert.strictEqual(el('intake').value,'interval');
console.log('PASS: explicit date choice, intake mode sync/reset, displayed date order, same-file re-selection');
assert(html.includes('id="rerRange"'));
assert.strictEqual(el('rerRange').checked,false);
(async function(){
 const exports=[el('svg'),el('pdf'),el('bundle')];
 context.document.querySelectorAll=(selector)=>selector==='.export'?exports:[];
 let seen=null;
 context.fetch=async function(url,opts){seen=JSON.parse(opts.body);return {ok:true,json:async()=>({SVG:'<svg></svg>',Summary:{AnimalsA:1,AnimalsB:0,Runs:1,RawRowsInWindow:30,RERRangeExcludedRows:2,ExcludedMetricEntries:14},Reference:'2026-10-16 09:00:00',Config:{Start:0,End:1},Stats:[],Warnings:[]})}};
 el('rerRange').checked=true;
 await el('rerRange').onchange();
 assert.strictEqual(seen.FilterRERRange,true);
 assert(el('chips').innerHTML.includes('2条记录'));
 assert.strictEqual(el('svg').disabled,false);
 d.Config.FilterRERRange=true;context.loaded(d);assert.strictEqual(el('rerRange').checked,true);
 context.fetch=async()=>({ok:false,json:async()=>({Error:'筛除后没有有效读数'})});
 vm.runInContext('last={};',context);el('plot').innerHTML='old plot';el('statsBody').innerHTML='old statistics';
 await el('rerRange').onchange();
 assert.strictEqual(vm.runInContext('last',context),null);
 assert(!el('plot').innerHTML.includes('old plot'));
 assert(!el('statsBody').innerHTML.includes('old statistics'));
 assert.strictEqual(el('svg').disabled,true);
 d.Config.FilterRERRange=false;context.loaded(d);assert.strictEqual(el('rerRange').checked,false);
 console.log('PASS: RER range toggle submits and recomputes, resets on import, and clears stale results after failure');
 context.switchFeature('runs');assert.strictEqual(context.document.body.dataset.feature,'runs');assert.strictEqual(el('timePanel').style.display,'none');assert.strictEqual(el('runPanel').style.display,'');
 el('rtUse0').checked=true;el('rtOrder0').value='1';el('rtStart0').value='0';el('rtEnd0').value='1';el('rtOffset0').value='0';el('rtLight').value='8';el('rtDark').value='18';el('rtIntake').value='cumulative';
 const plan=context.runRequest();assert.strictEqual(plan.Mode,'combine');assert.strictEqual(plan.Light,8);assert.strictEqual(plan.Dark,18);assert.strictEqual(plan.Runs[0].Use,true);
 let requests=[];context.fetch=async(url,opts)=>{requests.push(url);return {ok:false,json:async()=>({Error:'overlap test failure'})}};
 await context.applyRuns(false);assert.strictEqual(requests.length,1);assert(el('status').textContent.includes('overlap test failure'));
 el('boxPeriod').value='All';el('boxPoints').checked=true;el('boxP').checked=true;let boxBody=null;
 context.fetch=async(url,opts)=>{boxBody=JSON.parse(opts.body);return {ok:true,json:async()=>({Graphs:[{Metric:'rer',Label:'RER',SVG:'<svg></svg>',Phases:[]}],Warnings:[]})}};
 await context.renderBoxes();assert(boxBody.Metrics.includes('rer'));assert(boxBody.Metrics.includes('feed'));assert(!boxBody.Metrics.includes('vo2'));assert.strictEqual(boxBody.Period,'All');assert.strictEqual(boxBody.ShowPoints,true);assert(el('boxCharts').innerHTML.includes('bsvg_rer'));
 assert(!html.includes('id="align"'));assert(!html.includes('id="offset0"'));assert.strictEqual(el('phaseTicks').checked,true);
 console.log('PASS: separate feature panels, run plan payload, failed apply preserves error, box selection and photoperiod checkbox');
 assert.strictEqual(el('rtRangeOverlap').checked,true);
 assert.strictEqual(context.runRequest().CombineRange,'overlap');
 el('rtRangeCustom').checked=true;el('rtRangeOverlap').checked=false;
 el('rtCustomStart').value='2026-10-16T09:15:00';el('rtCustomEnd').value='2026-10-16T09:45:00';context.runRangeChanged();
 assert.strictEqual(el('rtCustomFields').style.display,'');
 const custom=context.runRequest();assert.strictEqual(custom.CombineRange,'custom');assert.strictEqual(custom.CustomStart,'2026-10-16T09:15:00');
 const span={Start:'2026-10-16 09:00:00',End:'2026-10-16 10:00:00',Hours:1,Duration:'1h'};
 const preview={Window:{Mode:'custom',Overlap:span,Extent:span,Selected:{Start:'2026-10-16 09:15:00',End:'2026-10-16 09:45:00',Hours:.5,Duration:'0h30min'}},Changes:[{Run:'R01',File:'example.csv',BeforeStart:span.Start,BeforeEnd:span.End,AlignedStart:span.Start,AlignedEnd:span.End}]};
 context.fetch=async(url,opts)=>{assert(url.endsWith('run-window'));assert.strictEqual(JSON.parse(opts.body).CombineRange,'custom');return {ok:true,json:async()=>preview}};
 await context.refreshCombineWindow();assert(el('rtOverlapInfo').textContent.includes('1h'));assert(el('rtSelectedInfo').textContent.includes('0h30min'));assert(el('rtAlignedRanges').innerHTML.includes('example.csv'));
 // A slow response from a former range must not overwrite the newer result.
 let resolveOld;
 context.fetch=()=>new Promise(resolve=>{resolveOld=resolve});
 const old=context.refreshCombineWindow();context.runSourceChanged();
 context.fetch=async()=>({ok:true,json:async()=>({...preview,Window:{...preview.Window,Overlap:{...span,Duration:'2h'}}})});
 await context.refreshCombineWindow();resolveOld({ok:true,json:async()=>preview});await old;
 assert(el('rtOverlapInfo').textContent.includes('2h'));
 vm.runInContext('runDownloads=[]; downloadPayload=async function(route,payload,name){runDownloads.push({route,payload,name})}',context);
 await el('runCsv').onclick();await el('runTxt').onclick();
 const downloads=vm.runInContext('runDownloads',context);assert.strictEqual(downloads[0].route,'run-csv');assert.strictEqual(downloads[0].name,'combined.csv');assert.strictEqual(downloads[1].route,'run-report');assert.strictEqual(downloads[1].name,'processing_report.txt');assert.strictEqual(downloads[1].payload.CombineRange,'custom');
 console.log('PASS: Combine overlap/custom controls, date-time payload, live ranges, stale-response guard and separate CSV/TXT downloads');
 // The dedicated Run import works without any previously loaded dataset.
 vm.runInContext('dataset=null;',context);context.clearRunPairSelections(false);context.switchFeature('runs');
 const oneFile={name:'first.csv',size:100},twoFile={name:'second.CalR',size:200};
 const firstTarget={files:[oneFile],value:'first.csv'};el('runFile1').handlers.change({target:firstTarget});
 assert.strictEqual(firstTarget.value,'');assert.strictEqual(el('runReadPair').disabled,true);assert(el('runPairName1').textContent.includes('first.csv'));
 const secondTarget={files:[twoFile],value:'second.CalR'};el('runFile2').handlers.change({target:secondTarget});
 assert.strictEqual(vm.runInContext('runPairFiles[0]',context),oneFile);assert.strictEqual(vm.runInContext('runPairFiles[1]',context),twoFile);assert.strictEqual(el('runReadPair').disabled,false);
 context.FormData=class{constructor(){this.fields=[]}append(k,v){this.fields.push([k,v])}};
 const pairData={...d,Subjects:[{...d.Subjects[0],ID:'R01:1',Animal:'1',Run:'R01',File:'first.csv'},{...d.Subjects[0],ID:'R02:1',Animal:'1',Run:'R02',File:'second.CalR'}],Runs:[{...d.Runs[0],ID:'R01',File:'first.csv',Format:'TSE / compatible CSV',Count:30,InputIntakeMode:'cumulative'},{...d.Runs[0],ID:'R02',File:'second.CalR',Format:'CalR Data',Count:40,InputIntakeMode:'interval'}],Config:{...d.Config,IntakeMode:'per-run'}};
 el('runDate1').value='MDY';el('runDate2').value='AUTO';el('runIntake1').value='cumulative';el('runIntake2').value='interval';
 let pairRequest=null;
 context.fetch=async(url,opts)=>{assert(url.endsWith('import-pair'));pairRequest=opts.body.fields;return {ok:true,json:async()=>pairData}};
 await el('runReadPair').onclick();
 const sentFiles=pairRequest.filter(x=>x[0]==='files').map(x=>x[1]);assert.strictEqual(sentFiles.length,2);assert.strictEqual(sentFiles[0],oneFile);assert.strictEqual(sentFiles[1],twoFile);assert(pairRequest.some(x=>x[0]==='dateOrder1'&&x[1]==='MDY'));assert(pairRequest.some(x=>x[0]==='intake2'&&x[1]==='interval'));
 assert.strictEqual(vm.runInContext('dataset.Runs.length',context),2);assert.strictEqual(vm.runInContext('runPairDirty',context),false);assert.strictEqual(el('runPreview').disabled,false);assert(el('runPairInfo1').textContent.includes('30行'));assert(el('runPairInfo2').textContent.includes('CalR Data'));assert.strictEqual(el('intake').value,'per-run');
 const retained=vm.runInContext('dataset',context);el('runFile2').handlers.change({target:{files:[{name:'wrong_session.csv'}],value:'wrong_session.csv'}});
 let failedReads=0;context.fetch=async()=>{failedReads++;return {ok:false,json:async()=>({Error:'CalR Session缺少逐时数据'})}};
 await context.readRunPairFiles();assert.strictEqual(vm.runInContext('dataset',context),retained);assert.strictEqual(vm.runInContext('runPairFiles[0]',context),oneFile);assert.strictEqual(el('runPreview').disabled,true);assert(el('runPairStatus').textContent.includes('Session'));
 await context.previewRuns();assert.strictEqual(failedReads,1,'stale loaded data must not be merged while new pair remains unread');
 el('runCancelPair').onclick();assert.strictEqual(vm.runInContext('runPairDirty',context),false);assert.strictEqual(el('runPreview').disabled,false);
 console.log('PASS: two sequential file selections retain both files, per-file settings and atomic read, pending/failed read blocks stale merges');
 // Daily windows are anchored to test start and can be viewed one day at a time.
 el('boxMode').value='daily';el('boxMode').onchange();assert.strictEqual(el('boxPeriod').value,'Phases');assert.strictEqual(el('boxDailyFields').style.display,'');assert.strictEqual(el('boxAdjust').value,'none');
 const dayWindows=Array.from({length:7},(_,i)=>({Day:i+1,Start:i*24,End:(i+1)*24,StartTime:'2026-11-'+String(i+1).padStart(2,'0')+' 15:00:00',EndTime:'2026-11-'+String(i+2).padStart(2,'0')+' 15:00:00',DurationHours:24,Complete:true,HasRecords:true}));
 context.fetch=async(url,opts)=>{assert(url.endsWith('box-days'));const req=JSON.parse(opts.body);assert.strictEqual(req.Daily,true);assert.strictEqual(req.DayOrigin,0);return {ok:true,json:async()=>({Reference:'2026-11-01 15:00:00',Windows:dayWindows})}};
 await context.refreshBoxDays();assert.strictEqual(Number(el('boxFirstDay').value),1);assert.strictEqual(Number(el('boxLastDay').value),7);assert(el('boxDaysTable').innerHTML.includes('2026-11-02 15:00:00'));
 const st={Period:'Light',N:[4,4],Mean:[.8,.9],Difference:.1,Low:.05,High:.15,P:.01,Method:'ANOVA',Note:'test'};
 let dailyPayload;
 context.fetch=async(url,opts)=>{assert(url.endsWith('boxplots'));dailyPayload=JSON.parse(opts.body);return {ok:true,json:async()=>({Request:dailyPayload,Reference:'2026-11-01 15:00:00',Windows:dayWindows,Graphs:dayWindows.map(w=>({Key:'rer_day'+String(w.Day).padStart(2,'0'),Metric:'rer',Label:'RER',Window:w,SVG:'<svg><text>Day '+w.Day+'</text></svg>',Phases:[{Period:'Light',Stats:st,AdjustedP:.02},{Period:'Dark',Stats:{...st,Period:'Dark'},AdjustedP:.03}]})),Warnings:[]})}};
 await context.renderBoxes();assert.strictEqual(dailyPayload.Daily,true);assert.strictEqual(dailyPayload.FirstDay,1);assert.strictEqual(dailyPayload.LastDay,7);assert.strictEqual(dailyPayload.PAdjust,'none');
 assert(el('boxCharts').innerHTML.includes('bsvg_rer_day01'));assert(!el('boxCharts').innerHTML.includes('bsvg_rer_day02'));
 el('boxDisplayDay').value='2';el('boxDisplayDay').onchange();assert(el('boxCharts').innerHTML.includes('bsvg_rer_day02'));assert(!el('boxCharts').innerHTML.includes('bsvg_rer_day01'));assert(el('boxStats').innerHTML.includes('第2天'));
 vm.runInContext('boxDownloads=[];downloadPayload=async function(route,payload,name){boxDownloads.push({route,payload,name})}',context);
 await el('bsvg_rer_day02').onclick();const exported=vm.runInContext('boxDownloads[0]',context);assert.strictEqual(exported.payload.GraphKey,'rer_day02');assert.strictEqual(exported.payload.FirstDay,1);assert.strictEqual(exported.payload.LastDay,7);assert.strictEqual(exported.payload.PAdjust,'none');
 el('boxDisplayDay').value='all';el('boxDisplayDay').onchange();assert.strictEqual((el('boxCharts').innerHTML.match(/id="bsvg_rer_day/g)||[]).length,7);
 el('boxFirstDay').value='2';el('boxFirstDay').onchange();assert.strictEqual(vm.runInContext('lastBox',context),null);assert.strictEqual(el('boxCharts').innerHTML,'');
 console.log('PASS: daily 15:00 windows, day range and light/dark requests, one-day viewing and exports retain the selected no-correction setting');




 // Individual curves are chosen below the plot, independently of statistical assignments.
 const ten={...d,Subjects:Array.from({length:10},(_,i)=>({...d.Subjects[0],ID:'R01:'+String(i+1),Group:i<5?0:1})),Config:{...d.Config,End:48}};
 ten.Subjects.forEach((s,i)=>{el('group'+i).value=String(s.Group)});context.loaded(ten);
 assert.strictEqual(el('plotMode').value,'group');assert.strictEqual(vm.runInContext('Object.values(animalCurveChoices).filter(x=>x.Selected).length',context),8);assert.strictEqual(el('curveCheck8').disabled,true);
 el('plotMode').value='individual';el('plotMode').onchange();assert.strictEqual(el('sem').disabled,true);assert.strictEqual(el('individual').disabled,true);assert.strictEqual(el('svg').disabled,true);
 el('curveCheck8').checked=true;el('curveCheck8').onchange();assert.strictEqual(el('curveCheck8').checked,false);assert(el('status').textContent.includes('最多8'));
 el('curveCheck3').checked=false;el('curveCheck3').onchange();assert.strictEqual(el('curveCheck8').disabled,false);
 el('curveCheck8').checked=true;el('curveCheck8').onchange();el('curveColor8').value='#aabbcc';el('curveColor8').onchange();
 el('rolling').value='6';el('bin').value='10';el('rolling').oninput();
 const selected=context.config();assert.strictEqual(selected.PlotMode,'individual');assert.strictEqual(selected.ShowIndividual,false);assert.strictEqual(selected.AnimalCurves.length,8);assert(!selected.AnimalCurves.some(x=>x.ID==='R01:4'));assert(selected.AnimalCurves.some(x=>x.ID==='R01:9'&&x.Color==='#aabbcc'));assert.strictEqual(selected.Rolling,6);
 context.setBusy(true);assert.strictEqual(el('curveColor8').disabled,true);assert.strictEqual(el('curveClear').disabled,true);context.setBusy(false);assert.strictEqual(el('curveColor8').disabled,false);
 let individualRequest=null;context.fetch=async(url,opts)=>{individualRequest=JSON.parse(opts.body);return {ok:true,json:async()=>({SVG:'<svg><text>R01:9</text></svg>',Config:individualRequest,Reference:'2026-11-01 15:00:00',Summary:{AnimalsA:5,AnimalsB:5,Runs:1,RawRowsInWindow:100,ExcludedMetricEntries:0,PlottedAnimals:8},Stats:[],Warnings:[]})}};
 await context.render();assert.strictEqual(individualRequest.AnimalCurves.length,8);assert(el('plot').innerHTML.includes('R01:9'));assert(el('plotFoot').textContent.includes('所有A/B'));assert(el('chips').innerHTML.includes('已绘制 8只动物'));
 el('curveColor8').value='#112233';el('curveColor8').onchange();assert.strictEqual(vm.runInContext('last',context),null);assert.strictEqual(el('svg').disabled,true);
 el('curveClear').onclick();assert.strictEqual(context.config().AnimalCurves.length,0);let prevented=0;context.fetch=async()=>{prevented++;throw Error('must not send empty curve selection')};await context.render();assert.strictEqual(prevented,0);assert(el('status').textContent.includes('1–8'));
 const boxIgnoresSelection=context.boxRequest();assert.strictEqual(boxIgnoresSelection.Config.PlotMode,'group');assert.strictEqual(boxIgnoresSelection.Config.AnimalCurves.length,0);
 console.log('PASS: individual mode, below-plot selection/color, cap of 8, rolling payload, busy controls, stale export clearing and independent Box plots');


 // Quality Control has explicit diet input, independent endpoint averaging and snapshots.
 context.switchFeature('qc');assert.strictEqual(context.document.body.dataset.feature,'qc');assert.strictEqual(el('qcPanel').style.display,'');assert.strictEqual(el('timePanel').style.display,'none');assert.strictEqual(el('qcEndpointN').value,5);assert.strictEqual(el('qcDensity').value,'');
 let qcCalls=0;context.fetch=async()=>{qcCalls++;throw Error('missing diet must be rejected before request')};await context.renderQC();assert.strictEqual(qcCalls,0);assert(el('status').textContent.includes('kcal/g'));
 el('qcDensity').value='3.5';el('qcDensity').onchange();el('qcDetail').value='R01:1';el('rolling').value='12';el('plotMode').value='individual';
 const qr=context.qcRequest();assert.strictEqual(qr.DietKcalPerG,3.5);assert.strictEqual(qr.EndpointN,5);assert.strictEqual(qr.EndpointMode,'records');assert.strictEqual(qr.Config.Rolling,1);assert.strictEqual(qr.Config.PlotMode,'group');assert.strictEqual(qr.Config.AnimalCurves.length,0);assert.strictEqual(qr.MinCoveragePercent,95);
 let qcSent;
 context.fetch=async(url,opts)=>{qcSent=JSON.parse(opts.body);return {ok:true,json:async()=>({Request:qcSent,Reference:'2026-11-01 15:00:00',Summary:{Animals:10,Plotted:8,DirectionMismatch:1},Fit:{N:8,Slope:5,Intercept:0,R2:.9},Subjects:[{ID:'R01:1',Group:0,StartTime:'start',EndTime:'end',MassStart:21,MassEnd:22,DeltaMass:1,MassRecords:300,MassUpdates:5,LastMassHeldHours:2,KcalPerG:3.5,MatchedFoodG:4,EnergyIntake:14,EnergyExpenditure:9,EnergyBalance:5,CoveragePercent:99,Diagnosis:'方向同向或能量差接近零',Notes:[]}],Graphs:[{Key:'energy_vs_mass',Label:'QC',SVG:'<?xml version="1.0"?><svg></svg>'}],Warnings:[]})}};
 await context.renderQC();assert(el('qcCharts').innerHTML.includes('qsvg_energy_vs_mass'));assert(!el('qcCharts').innerHTML.includes('<?xml'));assert(el('qcResultRows').innerHTML.includes('R01:1'));assert(el('qcFitInfo').textContent.includes('散点 8只'));
 vm.runInContext('qcDownloads=[];downloadPayload=async function(route,payload,name){qcDownloads.push({route,payload,name})}',context);
 await el('qsvg_energy_vs_mass').onclick();assert.strictEqual(vm.runInContext('qcDownloads[0].payload.GraphKey',context),'energy_vs_mass');assert.strictEqual(vm.runInContext('qcDownloads[0].payload.DietKcalPerG',context),3.5);
 el('qcDensity').value='4';el('qcDensity').onchange();assert.strictEqual(vm.runInContext('lastQC',context),null);assert.strictEqual(el('qcCharts').innerHTML,'');
 // Parameter CSV import is atomic. Manual zero is a valid value.
 context.FormData=class{constructor(){this.fields=[]}append(k,v){this.fields.push([k,v])}};
 context.fetch=async(url,opts)=>({ok:true,json:async()=>({Kind:'mass',Mass:[{ID:'R01:1',DeltaMass:0}],Metadata:{Kind:'mass',Name:'manual.csv',SHA256:'testhash'}})});
 await context.importQC('mass',{name:'manual.csv'});assert.strictEqual(el('qcManual').checked,true);assert.strictEqual(vm.runInContext('qcManualOverrides["R01:1"]',context),0);assert.strictEqual(context.qcRequest().ManualMassChanges[0].DeltaMass,0);
 context.fetch=async()=>({ok:false,json:async()=>({Error:'duplicate animal ID'})});await context.importQC('mass',{name:'bad.csv'});assert.strictEqual(vm.runInContext('qcManualOverrides["R01:1"]',context),0);assert(el('status').textContent.includes('duplicate'));
 context.setBusy(true);assert.strictEqual(el('qcDensity').disabled,true);assert.strictEqual(el('qcMass0').disabled,true);context.setBusy(false);
 context.loaded(ten);assert.strictEqual(el('qcDensity').value,'');assert.strictEqual(el('qcManual').checked,false);assert.strictEqual(vm.runInContext('qcImports.length',context),0);

 el('qcDensity').value='3.5';let finishOldQC;context.fetch=()=>new Promise(resolve=>finishOldQC=resolve);const staleQC=context.renderQC();el('qcDensity').value='4';el('qcDensity').onchange();finishOldQC({ok:true,json:async()=>({})});await staleQC;assert.strictEqual(vm.runInContext('lastQC',context),null);assert.strictEqual(el('qcCharts').innerHTML,'');
 console.log('PASS: Quality Control controls, required diet, default 5 endpoints, independent plot settings, SVG and snapshot exports, atomic parameter CSV and reset');


 // Display-only interpolation is configurable and never leaks into Box/QC requests.
 context.loaded(ten);vm.runInContext("activeFeature='time'",context);
 assert.strictEqual(el('gapMode').value,'linear');assert.strictEqual(el('gapBins').value,3);
 assert.strictEqual(context.config().MaxGapBins,3);assert.strictEqual(context.config().MissingMode,'linear');
 el('bin').value='2';el('gapBins').value='3';context.rollNote();assert(el('gapNote').textContent.includes('6.0 min'));
 vm.runInContext('last={Config:{}}',context);el('plot').innerHTML='old result';
 el('gapMode').value='preserve';el('gapMode').onchange();assert.strictEqual(vm.runInContext('last',context),null);assert.strictEqual(el('gapBins').disabled,true);assert.strictEqual(context.config().MissingMode,'preserve');
 el('gapMode').value='linear';el('gapBins').value='2';el('gapMode').onchange();assert.strictEqual(el('gapBins').disabled,false);
 assert.strictEqual(context.config().MaxGapBins,2);context.setBusy(true);assert.strictEqual(el('gapMode').disabled,true);assert.strictEqual(el('gapBins').disabled,true);context.setBusy(false);
 el('gapBins').value='1.5';assert.throws(()=>context.validateAnimalCurveRequest(context.config()),/0–120/);el('gapBins').value='3';
 assert.strictEqual(context.boxRequest().Config.MissingMode,'preserve');assert.strictEqual(context.qcRequest().Config.MaxGapBins,0);
 context.restoreStyle({...context.config(),MissingMode:'preserve',MaxGapBins:0});assert.strictEqual(el('gapMode').value,'preserve');assert.strictEqual(Number(el('gapBins').value),0);
 assert.strictEqual(el('rtAxis').value,'auto');el('rtAxis').value='durations';assert.strictEqual(context.runRequest().PreviewAxis,'durations');
 console.log('PASS: short-gap defaults and unit note, preserve option, busy state, invalid settings, stale export clearing, Box/QC isolation and adaptive range payload');


 // Summary and daily modes share standalone CSV exports and preserve global families.
 context.loaded(ten);assert.strictEqual(context.boxRequest().TestMethod,'calr');assert.strictEqual(context.boxRequest().PAdjust,'none');assert.strictEqual(context.boxRequest().FamilyScope,'per_metric');
 const fullRequest={...context.boxRequest(),Metrics:['rer','vo2'],Daily:true,FirstDay:1,LastDay:7,Period:'Phases',TestMethod:'calr',PAdjust:'BY',FamilyScope:'all_selected'};
 const onePhase={Period:'Light',Stats:st,AdjustedP:.12,Diagnostics:{Scope:'independent animal means',Normality:[{P:.2},{P:.3}],Variance:{P:.1},SelectionReason:'CalR ANOVA',Effect:'arithmetic mean B minus A'},Correction:{Method:'BY',Family:'all_selected_metrics',Planned:28,Valid:28}};
 const reportForCSV={Request:fullRequest,Graphs:[{Key:'rer_day02',Metric:'rer',Label:'RER',Window:dayWindows[1],SVG:'<svg/>',Phases:[onePhase]}],Windows:dayWindows};
 vm.runInContext('lastBox=null',context);context.fetch=async()=>({ok:true,json:async()=>reportForCSV});el('boxDisplayDay').value='2';await context.renderBoxes();el('boxDisplayDay').value='2';context.paintBoxCharts();
 assert(el('boxStats').innerHTML.includes('Brown–Forsythe'));assert(el('boxStats').innerHTML.includes('m=28'));assert(el('boxCharts').innerHTML.includes('bcsv_rer_day02'));
 vm.runInContext('csvDownloads=[];downloadPayload=async function(route,payload,name){csvDownloads.push({route,payload,name})}',context);
 await el('bcsv_rer_day02').onclick();await el('boxCSV').onclick();await el('boxStatsCSV').onclick();await el('boxReadingsCSV').onclick();await el('boxDataBundle').onclick();
 const csvDownloads=vm.runInContext('csvDownloads',context);assert.deepStrictEqual(Array.from(csvDownloads,x=>x.route),['box-data-csv','box-data-csv','box-statistics-csv','box-readings-csv','box-data-bundle']);
 assert.strictEqual(csvDownloads[0].payload.Metrics.length,2);assert.strictEqual(csvDownloads[0].payload.GraphKey,'rer_day02');assert.strictEqual(csvDownloads[0].payload.FamilyScope,'all_selected');assert.strictEqual(csvDownloads[0].payload.PAdjust,'BY');assert.strictEqual(csvDownloads[0].payload.TestMethod,'calr');assert.strictEqual(csvDownloads[1].payload.GraphKey,'');
 const boxExports=[el('boxCSV'),el('boxStatsCSV'),el('boxReadingsCSV'),el('boxDataBundle')];const oldSelector=context.document.querySelectorAll;context.document.querySelectorAll=q=>q==='.box-export'?boxExports:oldSelector(q);
 el('boxFamily').value='all_selected';el('boxFamily').onchange();assert.strictEqual(vm.runInContext('lastBox',context),null);assert(boxExports.every(x=>x.disabled));
 context.setBusy(true);assert(el('boxTest').disabled&&el('boxFamily').disabled);context.setBusy(false);
 let finishStaleBox;context.fetch=()=>new Promise(resolve=>finishStaleBox=resolve);const waiting=context.renderBoxes();el('boxAdjust').value='BH';el('boxAdjust').onchange();finishStaleBox({ok:true,json:async()=>reportForCSV});await waiting;assert.strictEqual(vm.runInContext('lastBox',context),null);assert.strictEqual(el('boxCharts').innerHTML,'');
 el('boxAdjust').value='BH';el('boxMode').value='summary';context.boxModeChanged();el('boxMode').value='daily';context.boxModeChanged();assert.strictEqual(el('boxAdjust').value,'BH','explicit optional correction must survive a mode change');
 console.log('PASS: CalR defaults, no automatic BH on daily switch, summary/daily CSV routes, diagnostics, single-graph global-family snapshot, standalone data downloads and stale statistical-result guards');

 // New BOX mapping is supplied by the full preview, not recomputed in the UI.
 const boxMappingPreview={Mode:'combine',InputRows:6,OutputRows:6,InputAnimals:2,OutputAnimals:2,CroppedRows:0,OverlapRows:0,BeforeSVG:'<svg/>',AfterSVG:'<svg/>',Warnings:[],BoxRenumbering:[{RunOrder:1,Run:'R02',File:'earliest.csv',Subject:'R02:701',OriginalBox:'8',CombinedBox:'8',Retained:true},{RunOrder:2,Run:'R01',File:'<later>.csv',Subject:'R01:701',OriginalBox:'1',CombinedBox:'9',Retained:true}]};
 context.fetch=async()=>({ok:true,json:async()=>boxMappingPreview});await context.previewRuns();
 assert.strictEqual(el('runBoxMapCard').style.display,'');assert(el('runBoxMapRows').innerHTML.includes('<td>9</td>'));assert(el('runBoxMapRows').innerHTML.includes('&lt;later&gt;.csv'));assert(!el('runBoxMapRows').innerHTML.includes('<later>'));
 context.runSourceChanged();assert.strictEqual(el('runBoxMapCard').style.display,'none');assert.strictEqual(el('runBoxMapRows').innerHTML,'');
 context.fetch=async()=>({ok:false,json:async()=>({Error:'invalid run window'})});await context.previewRuns();assert.strictEqual(el('runBoxMapCard').style.display,'none');
 let finishBoxPreview;context.fetch=()=>new Promise(resolve=>finishBoxPreview=resolve);const oldBoxPreview=context.previewRuns();context.runSourceChanged();finishBoxPreview({ok:true,json:async()=>boxMappingPreview});await oldBoxPreview;assert.strictEqual(el('runBoxMapCard').style.display,'none');assert.strictEqual(el('runBoxMapRows').innerHTML,'');
 console.log('PASS: chronological BOX mapping preview, original/new numbers, escaped source names, invalidation and failure clearing');

 console.log('DONE: all UI checks completed');
})().catch(e=>{console.error(e);process.exitCode=1});
