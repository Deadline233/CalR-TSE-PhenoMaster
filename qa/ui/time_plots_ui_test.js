'use strict';
const fs=require('fs'),vm=require('vm'),assert=require('assert');
const html=fs.readFileSync(process.argv[2]||'cmd/tse-timeplot/ui.html','utf8');
const elements={};
function el(id){return elements[id]||(elements[id]={value:'',checked:false,disabled:false,style:{},innerHTML:'',textContent:'',handlers:{},classList:{add(){},remove(){},toggle(){}},addEventListener(k,f){this.handlers[k]=f}})}
for(const m of html.matchAll(/<input\b[^>]*id="([^"]+)"[^>]*>/g)){const e=el(m[1]);e.value=(m[0].match(/\bvalue="([^"]*)"/)||[])[1]||'';e.checked=/\bchecked\b/.test(m[0]);e.disabled=/\bdisabled\b/.test(m[0])}
for(const m of html.matchAll(/<select\b[^>]*id="([^"]+)"[^>]*>([\s\S]*?)<\/select>/g))el(m[1]).value=(m[2].match(/<option\b[^>]*value="([^"]*)"/)||[])[1]||'';
const context={document:{getElementById:el,querySelectorAll:()=>[],body:{dataset:{}}},window:{addEventListener(){}},setTimeout:()=>0,clearTimeout(){},Number,Array,Set,console};
vm.createContext(context);vm.runInContext(html.match(/<script>([\s\S]*?)<\/script>/)[1],context);
const keys=['vo2','vco2','rer','ee','feed','drink'];
const d={Subjects:[{ID:'R01:1',Group:0,Mass:25,Run:'R01',Animal:'1',Cage:'1',File:'data.csv',Count:48},{ID:'R01:2',Group:1,Mass:26,Run:'R01',Animal:'2',Cage:'2',File:'data.csv',Count:48}],Runs:[{ID:'R01',File:'data.csv',Start:'2026-11-01 08:00:00',End:'2026-11-02 08:00:00',Interval:30,Count:96}],Metrics:keys.map(Key=>({Key,Label:Key,Unit:''})),Warnings:[],Config:{Metric:'rer',Title:'RER',End:24,BinMinutes:30,IntakeMode:'interval',Align:'clock'}};
context.loaded(d);for(let i=0;i<2;i++){el('group'+i).value=String(i);el('mass'+i).value=String(25+i)}
const info={Mode:'filtered',SnapshotID:'test-source',Verified:true,Start:0,End:24,InputRows:96,KeptRows:95,RemovedRows:1,MaskedCells:0};
function report(c){return {Config:c,TimeRequest:c,DataSource:info,SVG:'<svg/>',Stats:[],Warnings:[],Reference:'2026-11-01 08:00:00',Summary:{AnimalsA:1,AnimalsB:1,Runs:1,RawRowsInWindow:96},TimePlots:c.PlotMetrics.map(Metric=>({Metric,Label:Metric,SVG:'<svg/>',Stats:[],Config:{...c,Metric}})),SampleDiagnostics:c.SampleAnalysis?c.PlotMetrics.flatMap(Metric=>d.Subjects.map(s=>({ID:s.ID,Metric,Label:Metric,Group:String(s.Group),ValidPoints:47,ImputedPoints:0,MissingPoints:1,GapEpisodes:1,MissingMinutes:30,FluctuationCount:Metric==='rer'?1:null,FluctuationMinutes:Metric==='rer'?5:null,DayHighCount:Metric==='rer'?2:null,DayHighMinutes:Metric==='rer'?10:null,Notes:[]}))):[]}}
function response(a){return {ok:true,json:async()=>a}}
(async()=>{
 for(const feature of ['box','qc','runs'])assert(html.includes('body[data-feature="'+feature+'"] aside'));
 assert(html.indexOf('id="boxStyleCard"')<html.indexOf('id="boxCharts"'));assert(html.indexOf('id="qcStyleCard"')<html.indexOf('id="qcCharts"'));assert(html.indexOf('id="sampleAnalysisCard"')<html.indexOf('id="animalCurvesCard"'));
 for(const id of ['fontFamily','boxFontFamily','qcFontFamily','rtFontFamily'])assert.strictEqual(el(id).value,'Arial');
 assert.strictEqual(context.config().PlotMetrics.length,6);assert(el('sampleAnalysis').disabled);assert.strictEqual(context.config().SampleAnalysis,false);
 console.log('PASS: downstream sidebars hidden, plot controls above figures, six metric choices, Arial defaults');
 el('individual').checked=true;el('individual').onchange();assert(!el('sampleAnalysis').disabled);el('sampleAnalysis').checked=true;el('sampleAnalysis').onchange();
 context.fetch=async(url,opts)=>{assert(url.endsWith('render'));return response(report(JSON.parse(opts.body)))};
 await context.render();assert.strictEqual(vm.runInContext('last.SampleDiagnostics.length',context),12);assert(!el('sampleCSV').disabled);assert(el('additionalTimePlots').innerHTML.includes('timePDF_feed'));assert(el('sampleAnalysisRows').innerHTML.includes('R01:1'));
 let download;context.downloadPayload=async(route,payload,name)=>{download={route,payload,name}};await context.downloadSampleCSV();assert.strictEqual(download.route,'sample-analysis-csv');assert.strictEqual(download.payload.FilterSnapshotID,'test-source');assert.strictEqual(download.payload.Config.SampleAnalysis,true);
 vm.runInContext("last.Config={...last.Config,Title:'Rendered RER'};last.TimeRequest={...last.TimeRequest,Title:'Common title'}",context);
 assert.strictEqual(context.timeExportRequest('pdf').Title,'Rendered RER');assert.strictEqual(context.timeExportRequest('bundle').Title,'Common title');
 console.log('PASS: individual overlay enables sample analysis, multi-metric table and verified CSV export; main exports retain the visible title');
 el('tm_rer').checked=false;el('tm_rer').onchange();assert(el('sampleCSV').disabled);assert(context.filterStateCurrent());assert(!context.config().PlotMetrics.includes('rer'));
 await context.render();assert.strictEqual(vm.runInContext('last.SampleDiagnostics.length',context),10);assert.strictEqual(context.document.body.dataset.rerAnalysis,'no');await context.downloadSampleCSV();assert(!download.payload.Config.PlotMetrics.includes('rer'));
 console.log('PASS: metric edits clear stale tables, preserve filtering, and hide RER measures when RER is absent');
 el('plotMode').value='group';el('individual').checked=false;el('plotMode').onchange();assert(el('sampleAnalysis').disabled);assert(!el('sampleAnalysis').checked);assert(el('sampleCSV').disabled);
 el('plotMode').value='individual';el('plotMode').onchange();assert(!el('sampleAnalysis').disabled);el('sampleAnalysis').checked=true;
 el('boxFontFamily').value='Courier New';el('boxWidth').value='1100';el('boxPlotTitle').value='Study box';el('qcFontFamily').value='Times New Roman';el('qcPlotTitle').value='Study QC';
 const b=context.boxRequest(),q=context.qcRequest();assert.strictEqual(b.Config.FontFamily,'Courier New');assert.strictEqual(b.Config.Width,1100);assert.strictEqual(b.Config.PlotTitle,'Study box');assert.strictEqual(b.Config.SampleAnalysis,false);assert.strictEqual(q.Config.FontFamily,'Times New Roman');assert.strictEqual(q.Config.Width,1000);assert.strictEqual(q.Config.SampleAnalysis,false);assert.strictEqual(context.config().FontFamily,'Arial');assert(context.filterStateCurrent());
 console.log('PASS: group-only mode disables diagnostics; Box and QC styles are independent and preserve the Time plots source');
 el('sampleAnalysis').checked=false;let finish;context.fetch=()=>new Promise(resolve=>finish=resolve);const old=context.render(),oldConfig=context.config();el('fontFamily').value='Times New Roman';el('fontFamily').onchange();finish(response(report(oldConfig)));await old;assert.strictEqual(vm.runInContext('last',context),null);assert(el('sampleCSV').disabled);
 console.log('PASS: a late response from older plot settings cannot restore stale figures or sample CSV');
 console.log('DONE: all UI checks completed');
})().catch(e=>{console.error(e);process.exitCode=1});
