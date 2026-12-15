'use strict';
const fs=require('fs'),vm=require('vm'),assert=require('assert');
const {makeDOM}=require('./strict_dom.js');
const html=fs.readFileSync(process.argv[2]||'cmd/tse-timeplot/ui.html','utf8'),document=makeDOM(html);
const context={document,window:{addEventListener(){}},setTimeout:()=>0,clearTimeout(){},console,Number,Array,Set};
vm.createContext(context);vm.runInContext(html.match(/<script>([\s\S]*?)<\/script>/)[1],context,{filename:'cmd/tse-timeplot/ui.html'});
const el=id=>{const v=document.getElementById(id);assert(v,'Missing '+id);return v};
const runs=[{ID:'R01',File:'long.csv',Start:'2026-11-01 08:00:00',End:'2026-11-03 08:00:00',Interval:60,Count:98},{ID:'R02',File:'short.csv',Start:'2026-11-10 08:00:00',End:'2026-11-11 08:00:00',Interval:60,Count:50}];
const fixture={SourceHash:'export-ui-fixture',Runs:runs,Subjects:runs.flatMap(r=>[1,2].map((a,i)=>({ID:r.ID+':'+a,Run:r.ID,File:r.File,Animal:String(a),Cage:String(a),Group:i,Mass:25+i,Count:r.Count/2}))),Metrics:[{Key:'rer',Label:'RER',Unit:''},{Key:'feed',Label:'Food',Unit:'g'}],Warnings:[],Config:{Metric:'rer',Title:'RER',End:49,BinMinutes:60,IntakeMode:'per-run',Align:'clock',Light:8,Dark:18}};
function metadata(){return {SourceHash:fixture.SourceHash,Ready:true,NeedsSelection:false,BeforeSVG:'<svg/>',AfterSVG:'<svg id="original-date-preview"/>',AnalysisSVG:'<svg/>',InputRows:148,OutputRows:100,CroppedRows:48,OutputAnimals:4,Changes:runs.map(r=>({Run:r.ID})),Window:{Overlap:{Start:'2026-11-01 08:00:00',End:'2026-11-02 08:00:00',Hours:24},Selected:{Hours:24},RunSelections:[{Run:'R01',File:'long.csv',Original:runs[0],Available:{...runs[0],Hours:48},Start:'2026-11-02 08:00:00',End:'2026-11-03 08:00:00',AlignedStart:'2026-11-01 08:00:00',AlignedEnd:'2026-11-02 08:00:00',Required:true,Confirmed:true,Valid:true,ExtraHours:24,Candidates:[],DayCandidateCount:2}]}}}
const fields=['ExportDateOrder','ExportFeedMode','ExportDrinkMode'];
function formats(prefix){return fields.map(f=>el(prefix+f).value)}
(async()=>{
 for(const p of ['rt','cr']){assert.deepStrictEqual(formats(p),['DMY','interval','interval']);assert(fields.every(f=>el(p+f).disabled))}
 context.loaded(structuredClone(fixture));assert.strictEqual(document.getElementById('nonexistent'),null);
 for(const p of ['rt','cr']){assert.deepStrictEqual(formats(p),['DMY','interval','interval']);assert(fields.every(f=>!el(p+f).disabled))}
 console.log('PASS: both tools default to DMY and interval intake with strict DOM lifecycle');
 context.fetch=async()=>({ok:true,json:async()=>metadata()});await context.refreshCropWindow();context.recordWindowChoice('crop','R01',false);await context.previewCrop();await context.refreshCombineWindow();context.recordWindowChoice('run','R01',false);await context.refreshCombineWindow();
 const cropBefore=context.processingRequestKey(context.cropRequest()),runBefore=context.processingRequestKey(context.runRequest());
 assert(!el('cropApply').disabled&&!el('runApply').disabled);
 el('crExportDateOrder').value='MDY';el('crExportFeedMode').value='cumulative';el('crExportDrinkMode').value='interval';el('crExportFeedMode').onchange();
 el('rtExportDateOrder').value='YMD';el('rtExportFeedMode').value='interval';el('rtExportDrinkMode').value='cumulative';el('rtExportDrinkMode').onchange();
 const crop=context.cropRequest(),run=context.runRequest();
 assert.deepStrictEqual([crop.ExportDateOrder,crop.ExportFeedMode,crop.ExportDrinkMode],['MDY','cumulative','interval']);
 assert.deepStrictEqual([run.ExportDateOrder,run.ExportFeedMode,run.ExportDrinkMode],['YMD','interval','cumulative']);
 assert.strictEqual(crop.IntakeMode,'per-run');assert.strictEqual(cropBefore,context.processingRequestKey(crop));assert.strictEqual(runBefore,context.processingRequestKey(run));
 assert.strictEqual(crop.RunWindows[0].Confirmed,true);assert.strictEqual(run.RunWindows[0].Confirmed,true);
 assert(!el('cropApply').disabled&&!el('cropCSV').disabled&&!el('runApply').disabled&&!el('runCsv').disabled);assert(el('cropAfter').innerHTML.includes('original-date-preview'));
 assert(el('crExportFormatNote').textContent.includes('Export.*.Interval'));
 console.log('PASS: date and intake choices are independent and keep reviewed windows and previews usable');
 const downloads=[];context.downloadPayload=async(route,payload,name)=>downloads.push({route,payload,name});
 el('cropExportRun').value='R01';await context.exportCrop('crop-csv');await context.exportRuns('run-csv','combined.csv');
 assert.strictEqual(downloads[0].payload.ExportDateOrder,'MDY');assert.strictEqual(downloads[0].payload.ExportFeedMode,'cumulative');assert.strictEqual(downloads[1].payload.ExportDateOrder,'YMD');assert.strictEqual(downloads[1].payload.ExportDrinkMode,'cumulative');
 context.setBusy(true);for(const p of ['rt','cr'])assert(fields.every(f=>el(p+f).disabled));context.setBusy(false);
 context.chooseCropFiles([{name:'pending.csv'}]);for(const p of ['rt','cr'])assert(fields.every(f=>el(p+f).disabled));
 context.cancelCropFiles();for(const p of ['rt','cr'])assert(fields.every(f=>!el(p+f).disabled));
 console.log('PASS: CSV downloads carry selected formats and pending/busy states disable format edits');
 context.loaded(structuredClone(fixture));for(const p of ['rt','cr'])assert.deepStrictEqual(formats(p),['DMY','interval','interval']);
 const applied={...structuredClone(fixture),Plan:{Mode:'crop',ExportDateOrder:'YMD',ExportFeedMode:'cumulative',ExportDrinkMode:'cumulative',SourceIntakeMode:'per-run'}};
 context.loaded(applied);assert.deepStrictEqual(formats('cr'),['YMD','cumulative','cumulative']);assert.deepStrictEqual(formats('rt'),['DMY','interval','interval']);
 context.loaded({...structuredClone(fixture),Plan:{Mode:'combine',ExportDateOrder:'MDY',ExportFeedMode:'cumulative',ExportDrinkMode:'interval'}});
 assert.deepStrictEqual(formats('rt'),['MDY','cumulative','interval']);assert.deepStrictEqual(formats('cr'),['DMY','interval','interval']);
 console.log('PASS: a fresh import resets defaults and applied plans restore only their own tool formats');
 console.log('DONE: processing export format UI checks completed');
})().catch(e=>{console.error(e);process.exitCode=1});
