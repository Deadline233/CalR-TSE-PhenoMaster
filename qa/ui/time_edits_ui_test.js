'use strict';
const fs=require('fs'),vm=require('vm'),assert=require('assert');
const {makeDOM}=require('./strict_dom.js');
const html=fs.readFileSync(process.argv[2]||'cmd/tse-timeplot/ui.html','utf8'),document=makeDOM(html);
const context={document,window:{addEventListener(){}},setTimeout:()=>0,clearTimeout(){},console,Number,Array,Set,FormData:class{constructor(){this.fields=[]}append(k,v){this.fields.push([k,v])}}};
vm.createContext(context);vm.runInContext(html.match(/<script>([\s\S]*?)<\/script>/)[1],context);
const el=id=>{const e=document.getElementById(id);assert(e,'Missing '+id);return e};
const data={SourceHash:'edit-source',Runs:[{ID:'R01',File:'source.csv',Start:'2026-11-01 08:00:00',End:'2026-11-02 08:00:00',Interval:5,Count:6}],Subjects:[0,1,-1].map((group,i)=>({ID:'R01:'+(i+1),Run:'R01',File:'source.csv',Animal:String(i+1),Cage:String(i+1),Group:group,Mass:25,Count:2})),Metrics:[{Key:'rer',Label:'RER',Unit:''}],Warnings:[],Config:{Metric:'rer',Title:'RER',End:24,BinMinutes:5,IntakeMode:'interval',Align:'clock',Light:7,Dark:19,GroupNames:['组A','组B']}};
const response=a=>({ok:true,json:async()=>a,blob:async()=>({csv:true})});
function report(c,only=false){return {CSVOnly:only,Config:c,DataSource:{Mode:'filtered',SnapshotID:'completed',Verified:true,InputRows:4,KeptRows:4,RemovedRows:0,MaskedCells:0},TemporaryCSV:{ID:'result',SnapshotID:'completed',GroupNames:c.GroupNames,ExportAnimals:3,ExportRows:6,NonAnimals:only?3:1,NonRows:only?6:2},SVG:only?'':'<svg/>',Stats:[],Warnings:[],Reference:'2026-11-01 08:00:00',Summary:{AnimalsA:1,AnimalsB:1,Runs:1,RawRowsInWindow:4}}}
const downloads=[];
context.window.showSaveFilePicker=async options=>({name:options.suggestedName,
 createWritable:async()=>({write:async()=>{},close:async()=>downloads.push(options.suggestedName)})});
(async()=>{
 assert.strictEqual(el('dateOrder').value,'');assert(el('files').disabled);
 assert(html.indexOf('id="dateOrder"')<html.indexOf('id="drop"'));
 let calls=0;context.fetch=async()=>{calls++;return response(data)};
 await context.upload([{name:'source.csv'}]);assert.strictEqual(calls,0);assert(el('status').textContent.includes('先确定'));
 el('drop').handlers.drop.call(el('drop'),{preventDefault(){},dataTransfer:{files:[{name:'source.csv'}]}});assert.strictEqual(calls,0);
 el('dateOrder').value='DMY';el('dateOrder').onchange();assert(!el('files').disabled);
 context.fetch=async(url,opts)=>{calls++;assert(opts.body.fields.some(([k,v])=>k==='dateOrder'&&v==='DMY'));return response(structuredClone(data))};
 await context.upload([{name:'source.csv'}]);assert.strictEqual(calls,1);assert.strictEqual(el('group2').value,'-1');assert(el('exportTimeEdits').disabled);
 console.log('PASS: explicit date order precedes upload, picker/drop are blocked until chosen, and reimported Non remains excluded');
 context.fetch=async(url,opts)=>{assert(url.endsWith('time-edits-complete'));const c=JSON.parse(opts.body);assert.strictEqual(c.Assignments[2].Group,-1);return response(report(c))};
 await context.finishTimeEdits();assert(!el('exportTimeEdits').disabled);assert(el('timeEditsInfo').textContent.includes('Non 1只'));
 context.fetch=async(url,opts)=>{assert(url.endsWith('clean-csv'));assert.strictEqual(JSON.parse(opts.body).FilterSnapshotID,'completed');return response({})};
 await context.exportTimeEdits();assert.deepStrictEqual(downloads,['Time_plots_modified.csv']);
 el('rolling').value=12;context.updateTimeEditControls();assert(el('exportTimeEdits').disabled);
 el('nameA').value='改名';el('nameA').onchange();assert(el('exportTimeEdits').disabled);
 console.log('PASS: completion confirms current data and drawing settings; data, name or rolling edits require fresh confirmation');
 context.fetch=async(url,opts)=>response(report(JSON.parse(opts.body)));await context.finishTimeEdits();
 let finish;context.fetch=()=>new Promise(resolve=>{finish=resolve});const pending=context.exportTimeEdits();for(let i=0;i<12&&!finish;i++)await Promise.resolve();assert(finish);el('group0').value='-1';el('group0').onchange();finish(response({}));await pending;assert.strictEqual(downloads.length,1);assert(el('exportTimeEdits').disabled);assert(el('status').textContent.includes('已更改'));
 context.fetch=async()=>({ok:false,json:async()=>({Error:'analysis failed'})});await context.finishTimeEdits();assert(el('exportTimeEdits').disabled);
 console.log('PASS: changed data cannot be downloaded from a delayed response, and failed analysis never confirms an export');
 for(let i=0;i<3;i++){el('group'+i).value='-1';el('group'+i).onchange()}
 context.fetch=async(url,opts)=>response(report(JSON.parse(opts.body),true));await context.finishTimeEdits();assert(!el('exportTimeEdits').disabled);assert(el('plot').innerHTML.includes('全部样本为Non'));assert(el('boxSaveTimeCSV').disabled);assert(el('timeEditsInfo').textContent.includes('Non 3只'));
 context.fetch=async()=>response({});await context.exportTimeEdits();assert.strictEqual(downloads.length,2);
 context.loaded(structuredClone(data));context.setBusy(false);assert(el('exportTimeEdits').disabled);
 console.log('PASS: an all-Non dataset can confirm/export retained readings without fake A/B plots or downstream analysis readiness');
 assert(html.indexOf('id="finishTimeEdits"')<html.indexOf('id="timePlotHeading"'));
 assert(html.indexOf('id="timeCSVFields"')>html.indexOf('id="statsBody"'));
 assert(html.indexOf('id="timeCSVFields"')<html.indexOf('id="boxPanel"'));
 for(const field of ['Group.Code','Non','Source.DateTime','Filter.GapBefore','Export_Non_Mode','VO2(3)','Feed / Drink'])assert(el('timeCSVFields').children.length&&html.includes(field));
 console.log('PASS: confirmation/export buttons appear above the plots and the bottom dictionary explains all CSV fields and Non processing');
 for(const ext of ['csv','svg','pdf','zip','txt','json']){
  const events=[];
  context.window.showSaveFilePicker=async opts=>{
   events.push('picker');assert.strictEqual(opts.suggestedName,'example.'+ext);
   assert.deepStrictEqual(plain(Object.values(opts.types[0].accept)),[['.'+ext]]);
   return {name:'用户改名.'+ext,createWritable:async()=>({
    write:async blob=>{assert(blob.csv);events.push('write')},close:async()=>events.push('close')})};
  };
  context.fetch=async()=>{events.push('fetch');return response({})};
  const saved=await context.downloadPayload('export-route',{},'example.'+ext);
  assert.strictEqual(saved.Name,'用户改名.'+ext);assert.deepStrictEqual(events,['picker','fetch','write','close']);
 }
 context.window.showSaveFilePicker=async()=>{throw Object.assign(Error('cancelled'),{name:'AbortError'})};
 context.fetch=async()=>{assert.fail('cancelled picker triggered network or write')};
 assert.strictEqual(await context.downloadPayload('pdf',{},'chart.pdf'),null);
 for(const noPicker of [true,false]){
  if(noPicker)delete context.window.showSaveFilePicker;
  else context.window.showSaveFilePicker=async()=>{throw Object.assign(Error('unavailable'),{name:'SecurityError'})};
  const routes=[];
  context.fetch=async(url,opts)=>{
   routes.push(url);
   if(url.endsWith('export-save')){assert.strictEqual(decodeURIComponent(opts.headers['X-TSE-Export-Name']),'报告.pdf');assert(opts.body.csv);return response({Saved:true,Name:'已改名.pdf'})}
   return response({});
  };
  assert.strictEqual((await context.downloadPayload('pdf',{},'报告.pdf')).Name,'已改名.pdf');
  assert.deepStrictEqual(routes,['api/pdf','api/export-save']);
 }
 console.log('PASS: all export types share Save As, cancellation skips writes, and the system fallback passes only a suggested filename');
 console.log('DONE: date prerequisite and edited-result checks completed');
})().catch(e=>{console.error(e);process.exitCode=1});
function plain(value){return JSON.parse(JSON.stringify(value))}
