'use strict';
const fs=require('fs'),vm=require('vm'),assert=require('assert');
const {makeDOM}=require('./strict_dom.js');
const html=fs.readFileSync(process.argv[2]||'cmd/tse-timeplot/ui.html','utf8'),document=makeDOM(html);
const context={document,window:{addEventListener(){}},setTimeout:()=>0,clearTimeout(){},console,Number,Array,Set};
vm.createContext(context);vm.runInContext(html.match(/<script>([\s\S]*?)<\/script>/)[1],context);
const el=id=>{const e=document.getElementById(id);assert(e,'Missing '+id);return e};
const fixture={TimePlotRestored:true,SourceHash:'saved-settings',Runs:[{ID:'R01',File:'saved.csv',Start:'2026-11-01 08:00:00',End:'2026-11-02 08:00:00',Count:3,Interval:5}],Subjects:[0,1,-1].map((Group,i)=>({ID:'R01:'+(i+1),Animal:String(i+1),Cage:String(i+1),Run:'R01',File:'saved.csv',Group,Mass:25+i,Count:1})),Metrics:[{Key:'rer',Label:'RER',Unit:''},{Key:'feed',Label:'Food intake',Unit:'g/interval'}],Warnings:[]};
fixture.Config={PlotYMin:null,PlotYMax:null,PlotTitle:'',PlotXLabel:'',PlotYLabel:'',FontFamily:'Courier New',Metric:'rer',PlotMetrics:['rer','feed'],SampleAnalysis:true,Title:'中文, "保存标题"',XLabel:'Elapsed h',YLabel:'Measured value',YMin:.1,YMax:2.2,GroupNames:['对照组','处理组'],Colors:['#17aabb','#bbaa17'],Align:'clock',Offsets:{R01:1.25},IntakeMode:'cumulative',BinMinutes:17.5,Rolling:3,RollMode:'trailing',Start:5.25,End:23.12512345,Light:6.5,Dark:19.25,RemoveOutliers:true,FilterRERRange:true,MissingMode:'preserve',MaxGapBins:2,PhaseTicks:false,ShowSEM:false,ShowIndividual:true,ShowDark:false,ShowGrid:true,Width:1100,Height:610,FontSize:19,LineWidth:3.1,PlotMode:'group',AnimalCurves:[{ID:'R01:1',Color:'#118833'},{ID:'R01:2',Color:'#17aabb'}],Assignments:fixture.Subjects.map(s=>({ID:s.ID,Group:s.Group,Mass:s.Mass}))};
const data=process.argv[3]?JSON.parse(fs.readFileSync(process.argv[3],'utf8')):fixture;
function plain(v){return JSON.parse(JSON.stringify(v))}
(async()=>{
 context.loaded(structuredClone(data));context.setBusy(false);
 const got=plain(context.config());
 for(const [key,value]of Object.entries(data.Config)){assert.deepStrictEqual(got[key],value,'Restoration lost '+key)}
 assert(el('status').textContent.includes('已恢复'));assert.strictEqual(document.getElementById('unknown'),null);
 assert.strictEqual(el('end').value,String(data.Config.End));
 console.log('PASS: the imported Config is restored completely, including fractional times, all styles and offsets');
 for(const curve of data.Config.AnimalCurves||[]){const i=data.Subjects.findIndex(s=>s.ID===curve.ID);assert(i>=0);assert(el('curveCheck'+i).checked);assert.strictEqual(el('curveColor'+i).value,curve.Color);assert.strictEqual(vm.runInContext('animalCurveChoices',context)[curve.ID].CustomColor,true)}
 assert.strictEqual(el('sampleAnalysis').checked,data.Config.SampleAnalysis);
 assert.strictEqual(el('exportTimeEdits').disabled,true);
 console.log('PASS: exact selected animal IDs, user colors, metric selection and sample-analysis mode survive import');
 context.runTimePlots=async()=>({DataSource:{Verified:true,SnapshotID:'confirmed'},TemporaryCSV:{ExportAnimals:3,ExportRows:3,NonAnimals:1,NonRows:1}});
 for(const id of ['title','fontFamily','rolling','bin','lineWidth','ymax']){
  await context.finishTimeEdits();assert(!el('exportTimeEdits').disabled);
  el(id).value=id==='title'?'changed':id==='fontFamily'?(el(id).value==='Arial'?'Courier New':'Arial'):String(Number(el(id).value)+1);
  el(id).oninput({target:el(id)});assert(el('exportTimeEdits').disabled,id+' did not invalidate saved drawing');
 }
 console.log('PASS: typing any saved drawing change immediately requires a fresh completion before CSV export');
 for(const key of ['TimePlot.Start / End / BinMinutes','TimePlot.Light / Dark','TimePlot.Width / Height / FontFamily','TimePlot.Metric / PlotMetrics','TimePlot.InputTime / Run / Row / Order'])assert(html.includes(key),'Dictionary missing '+key);
 context.loaded({...structuredClone(fixture),TimePlotRestored:false});context.setBusy(false);assert.strictEqual(el('start').value,0);assert.strictEqual(el('rolling').value,1);assert(!el('status').textContent.includes('已恢复'));
 console.log('PASS: the field dictionary covers new metadata and ordinary older CSVs retain their import workflow');
 console.log('DONE: Time plots settings restoration UI checks completed');
})().catch(e=>{console.error(e);process.exitCode=1});
