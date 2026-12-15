'use strict';
const fs=require('fs'),vm=require('vm'),assert=require('assert');const {makeDOM}=require('./strict_dom.js');
const html=fs.readFileSync(process.argv[2]||'cmd/tse-timeplot/ui.html','utf8'),document=makeDOM(html);
const context={document,window:{addEventListener(){}},setTimeout:()=>0,clearTimeout(){},console,Number,Array,Set,FormData:class{constructor(){this.fields=[]}append(k,v){this.fields.push([k,v])}}};
vm.createContext(context);vm.runInContext(html.match(/<script>([\s\S]*?)<\/script>/)[1],context);
const el=id=>{const e=document.getElementById(id);assert(e,'Missing '+id);return e};
const runs=[{ID:'R01',File:'first.csv',Start:'2026-11-01 08:00:00',End:'2026-11-01 10:00:00',Interval:15,Count:18},{ID:'R02',File:'second.csv',Start:'2026-11-02 08:00:00',End:'2026-11-02 10:00:00',Interval:15,Count:18}];
const data={SourceHash:'v15-source',Runs:runs,Subjects:runs.flatMap(r=>[1,2].map((n,i)=>({ID:r.ID+':'+(100+n),Animal:String(100+n),Cage:String(n),Run:r.ID,File:r.File,Group:i,Mass:25+i,Count:9}))),Metrics:[{Key:'rer',Label:'RER',Unit:''},{Key:'feed',Label:'Food',Unit:'g'}],Warnings:[],Config:{Metric:'rer',Title:'RER',Align:'clock',IntakeMode:'interval',End:26,BinMinutes:15,Light:7,Dark:19}};
const response=(v,ok=true)=>({ok,json:async()=>v});
function cropMeta(d){return {SourceHash:d.SourceHash,Ready:true,InputRows:18,OutputRows:10,CroppedRows:8,OutputAnimals:2,BeforeSVG:'<svg/>',AfterSVG:'<svg id="custom-preview"/>',AnalysisSVG:'<svg/>',Changes:d.Runs.map(r=>({Run:r.ID})),Window:{RunSelections:d.Runs.map(r=>({Run:r.ID,File:r.File,Original:{Start:r.Start,End:r.End,Hours:2},Available:{Start:r.Start,End:r.End,Hours:2},Start:r.Start,End:r.End,Valid:true,Confirmed:true,Required:true}))}}}
function continuousMeta(ready){return {SourceHash:data.SourceHash,Ready:ready,AutomaticChecksPassed:true,Rule:'mark_short_gap',GapMinutes:30,GapSeconds:1800,InterruptRows:2,DiscardedSecondRows:0,OutputRows:38,OutputAnimals:2,Errors:ready?[]:['请确认同一只动物'],Warnings:[],BeforeSVG:'<svg/>',AfterSVG:'<svg id="continuous-result"/>',Animals:[{Box:'1',FirstSubject:'R01:101',SecondSubject:'R02:101',FirstAnimal:'101',SecondAnimal:'101',Matched:true}]}}
(async()=>{
 context.loaded(structuredClone(data));assert.strictEqual(el('cropImportMode').value,'append');
 context.chooseCropFiles([{name:'batch1.csv'}]);el('cropDate0').value='MDY';context.chooseCropFiles([{name:'batch2.csv'}]);
 assert.strictEqual(vm.runInContext('cropFilesPending.length',context),2);assert.strictEqual(el('cropDate0').value,'MDY');
 let fields;context.fetch=async(url,opts)=>{fields=opts.body.fields;return response({Error:'bad batch'},false)};const old=vm.runInContext('dataset',context);await context.readCropFiles();
 assert.strictEqual(vm.runInContext('dataset',context),old);assert.strictEqual(vm.runInContext('cropFilesPending.length',context),2);assert(fields.some(([k,v])=>k==='importMode'&&v==='append'));assert(fields.some(([k,v])=>k==='sourceHash'&&v===data.SourceHash));
 context.cancelCropFiles();
 console.log('PASS: repeated file selections accumulate, retain per-file formats and send guarded append requests; failed reads preserve current data');
 const single={...structuredClone(data),SourceHash:'single',Runs:[data.Runs[0]],Subjects:data.Subjects.filter(s=>s.Run==='R01')};
 context.loaded(single);assert.strictEqual(el('cropRangeModes').style.display,'none');assert.strictEqual(el('crAlignmentBox').style.display,'none');assert.strictEqual(context.cropRequest().CombineRange,'custom');
 let calls=0;context.fetch=async()=>{calls++;return response(cropMeta(single))};await context.previewCrop();assert(!el('cropApply').disabled);assert.strictEqual(document.getElementById('cropWinConfirm_R01'),null);context.setBusy(true);assert(el('cropWinBasis_R01').disabled&&el('cropWinHours_R01').disabled);context.setBusy(false);
 el('cropWinBasis_R01').value='start_duration';el('cropWinBasis_R01').onchange();el('cropWinStart_R01').value='2026-11-01T08:30:00';el('cropWinHours_R01').value='.5';el('cropWinHours_R01').oninput();
 assert.strictEqual(el('cropWinEnd_R01').value,'2026-11-01T09:00:00');assert(el('cropWinEnd_R01').readOnly);assert(el('cropApply').disabled);const oldCalls=calls;
 el('cropWinBasis_R01').value='end_duration';el('cropWinBasis_R01').onchange();el('cropWinEnd_R01').value='2026-11-01T10:00:00';el('cropWinHours_R01').value='.5';el('cropWinHours_R01').oninput();
 assert.strictEqual(el('cropWinStart_R01').value,'2026-11-01T09:30:00');assert(el('cropWinStart_R01').readOnly);assert.strictEqual(calls,oldCalls,'typing must not rebuild focused inputs');
 const choice=context.cropRequest().RunWindows[0];assert.strictEqual(choice.Basis,'end_duration');assert.strictEqual(choice.DurationHours,.5);assert(choice.Confirmed);
 console.log('PASS: a single Run exposes only custom cropping; any selected pair calculates the third value and invalidates the old preview without a confirmation checkbox');
 const pair=structuredClone(data);
 pair.Runs[1].Start='2026-11-01 10:30:00';pair.Runs[1].End='2026-11-01 12:30:00';pair.Config.BinMinutes=3;
 context.loaded(pair);context.switchFeature('continuous');assert.strictEqual(document.body.dataset.workspace,'processing');assert.strictEqual(el('continuousPanel').style.display,'');
 assert.strictEqual(el('ctGapDuration').textContent,'30 分 0 秒');
 assert.strictEqual(el('ctGapCount').textContent,'10 次');
 el('bin').value=4;el('bin').oninput();assert.strictEqual(el('ctGapCount').textContent,'7.5 次');
 el('bin').value='';el('bin').oninput();assert.strictEqual(el('ctGapCount').textContent,'—');
 pair.Runs[1].Start='2026-11-01 10:30:27';el('bin').value=3;el('bin').oninput();
 assert.strictEqual(el('ctGapDuration').textContent,'30 分 27 秒');
 assert.strictEqual(el('ctGapCount').textContent,'10.15 次');
 el('ctCSVFieldsLink').onclick();assert(el('ctCSVFields').open);
 for(const field of ['Continuous.Interrupt','Source.DateTime','Export.Feed.Interval']){
  assert(html.slice(html.indexOf('id="ctCSVFields"'),html.indexOf('class="continuous-gap-layout"')).includes(field));
 }
 context.fetch=async()=>response(continuousMeta(false));await context.previewContinuous();assert(el('ctApply').disabled);assert(el('ctStatus').textContent.includes('确认'));
 el('ctSame').checked=true;el('ctSame').onchange();context.fetch=async()=>response(continuousMeta(true));await context.previewContinuous();assert(!el('ctApply').disabled&&!el('ctCSV').disabled);
 el('ctExportDateOrder').value='YMD';el('ctExportDateOrder').onchange();assert(!el('ctCSV').disabled);let download;
 context.downloadPayload=async(route,payload,name)=>download={route,payload,name};await context.exportContinuous('continuous-csv','continuous.csv');assert.strictEqual(download.payload.ExportDateOrder,'YMD');assert.strictEqual(download.payload.GapBinMinutes,3);assert(download.payload.SameAnimalsConfirmed);
 el('bin').value=5;el('bin').oninput();assert(el('ctCSV').disabled);el('bin').value=3;el('bin').oninput();assert(!el('ctCSV').disabled);
 context.setBusy(true);assert(el('ctFirst').disabled&&el('ctApply').disabled);context.setBusy(false);
 console.log('PASS: the Continuous page requires reviewed animal identity, keeps format-only changes exportable and carries exact selected source Runs');
 let finish;context.fetch=()=>new Promise(resolve=>finish=resolve);const pending=context.previewContinuous();el('ctSecond').value='R01';el('ctSecond').onchange();finish(response(continuousMeta(true)));await pending;assert.strictEqual(vm.runInContext('continuousLast',context),null);assert(el('ctApply').disabled);
 for(let i=1;i<=2;i++)el('ctFile'+i).handlers.change({target:{files:[{name:'new'+i+'.csv'}],value:'x'}});
 assert(!el('ctRead').disabled);assert(el('cropApply').disabled);assert.strictEqual(el('ctGapCount').textContent,'—');
 context.fetch=async(url,opts)=>{assert(url.endsWith('import-pair'));assert(opts.body.fields.filter(([k])=>k==='files').length===2);return response({Error:'invalid source'},false)};await context.readContinuousFiles();assert.strictEqual(vm.runInContext('continuousFiles.filter(Boolean).length',context),2);assert.strictEqual(vm.runInContext('dataset.SourceHash',context),data.SourceHash);
 console.log('PASS: stale Continuous responses cannot enable apply; a failed pair import preserves selected files and the previous source');
 console.log('DONE: batched Crop, two-value windows and automatic Continuous UI checks completed');
})().catch(e=>{console.error(e);process.exitCode=1});
