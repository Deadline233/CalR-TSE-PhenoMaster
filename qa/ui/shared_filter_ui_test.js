'use strict';
const fs=require('fs'),vm=require('vm'),assert=require('assert');
const html=fs.readFileSync(process.argv[2]||'cmd/tse-timeplot/ui.html','utf8');
const elements={};
function el(id){return elements[id]||(elements[id]={value:'',checked:false,disabled:false,style:{},innerHTML:'',textContent:'',handlers:{},classList:{add(){},remove(){},toggle(){}},addEventListener(k,f){this.handlers[k]=f}})}
// Use the actual form defaults, including the two deliberately unchecked opt-ins.
for(const m of html.matchAll(/<input\b[^>]*id="([^"]+)"[^>]*>/g)){const e=el(m[1]);e.value=(m[0].match(/\bvalue="([^"]*)"/)||[])[1]||'';e.checked=/\bchecked\b/.test(m[0]);e.disabled=/\bdisabled\b/.test(m[0])}
for(const m of html.matchAll(/<select\b[^>]*id="([^"]+)"[^>]*>([\s\S]*?)<\/select>/g))el(m[1]).value=(m[2].match(/<option\b[^>]*value="([^"]*)"/)||[])[1]||'';
const context={document:{getElementById:el,querySelectorAll:()=>[],body:{dataset:{}}},window:{addEventListener(){}},setTimeout:()=>0,clearTimeout(){},Number,Array,Set,console};
vm.createContext(context);vm.runInContext(html.match(/<script>([\s\S]*?)<\/script>/)[1],context);
const dataset={Subjects:[{ID:'R01:1',Animal:'1',Cage:'1',Run:'R01',File:'example.csv',Group:0,Mass:25,Count:48},{ID:'R01:2',Animal:'2',Cage:'2',Run:'R01',File:'example.csv',Group:1,Mass:26,Count:48}],Runs:[{ID:'R01',File:'example.csv',Start:'2026-11-01 08:00:00',End:'2026-11-02 08:00:00',Interval:30,Count:96}],Metrics:[{Key:'rer',Label:'RER',Unit:''},{Key:'ee',Label:'EE',Unit:'kcal/h'},{Key:'feed',Label:'Food intake',Unit:'g/interval'},{Key:'mass',Label:'Body mass',Unit:'g'}],Warnings:[],Config:{Metric:'rer',Title:'RER',End:24,BinMinutes:30,IntakeMode:'interval',Align:'clock'}};
function load(){context.loaded(dataset);el('group0').value='0';el('group1').value='1';el('mass0').value='25';el('mass1').value='26';el('qcDensity').value='3.5'}
function source(id='filter1'){return {Mode:'filtered',SnapshotID:id,Verified:true,InputRows:96,KeptRows:95,RemovedRows:1,MaskedCells:4,FilterRERRange:true,RemoveOutliers:true}}
function response(value){return {ok:true,json:async()=>value}}
function timeReport(payload,id='filter1'){return {DataSource:source(id),Config:payload,SVG:'<svg/>',Reference:'2026-11-01 08:00:00',Stats:[],Warnings:[],Summary:{AnimalsA:1,AnimalsB:1,Runs:1,RawRowsInWindow:96,ExcludedMetricEntries:12,RERRangeExcludedRows:1}}}
function boxReport(payload,info){return {DataSource:info,Request:payload,Graphs:[],Warnings:[]}}
function qcReport(payload,info){return {DataSource:info,Request:{...payload,DetailID:'R01:1'},Graphs:[],Subjects:[],Fit:{N:0},Summary:{Animals:2,Plotted:0,NotPlotted:2},Reference:'2026-11-01 08:00:00',Warnings:[]}}
(async()=>{
 load();assert.strictEqual(el('boxUseRaw').checked,false);assert.strictEqual(el('qcUseRaw').checked,false);assert.strictEqual(el('cleanCSV').disabled,true);
 let calls=[];context.fetch=async(url,opts)=>{calls.push(url);throw Error('unexpected request')};
 await context.renderBoxes();await context.renderQC();assert.strictEqual(calls.length,0);assert(el('status').textContent.includes('Time plots'));
 console.log('PASS: Box/QC default to filtered data and block before Time plots');
 el('boxUseRaw').checked=true;el('boxUseRaw').onchange();let sent;
 context.fetch=async(url,opts)=>{sent=JSON.parse(opts.body);return response(boxReport(sent,{Mode:'raw',Verified:true}))};
 await context.renderBoxes();assert.strictEqual(sent.UseRawData,true);assert.strictEqual(sent.FilterSnapshotID,'');assert(el('boxSourceInfo').textContent.includes('实际计算来源'));
 el('boxUseRaw').checked=false;el('boxUseRaw').onchange();assert.throws(()=>context.sharedDataChoice('box'),/Time plots/);
 console.log('PASS: raw data requires a manual opt-in and displays the actual verified source');
 el('rerRange').checked=true;el('outliers').checked=true;
 context.fetch=async(url,opts)=>{const payload=JSON.parse(opts.body);assert(url.endsWith('render'));return response(timeReport(payload))};
 await context.render();assert.strictEqual(el('cleanCSV').disabled,false);assert.strictEqual(context.sharedDataChoice('box').FilterSnapshotID,'filter1');
 assert(el('timeFilterInfo').textContent.includes('删除 1 行'));
 context.fetch=async(url,opts)=>{sent=JSON.parse(opts.body);return response(boxReport(sent,source()))};
 await context.renderBoxes();assert.strictEqual(sent.UseRawData,false);assert.strictEqual(sent.FilterSnapshotID,'filter1');assert(el('boxSourceInfo').textContent.includes('实际计算来源'));
 context.fetch=async(url,opts)=>{sent=JSON.parse(opts.body);return response(qcReport(sent,source()))};
 await context.renderQC();assert.strictEqual(sent.UseRawData,false);assert.strictEqual(sent.FilterSnapshotID,'filter1');assert(el('qcSourceInfo').textContent.includes('实际计算来源'));
 let download;context.downloadPayload=async(route,payload,name)=>{download={route,payload,name}};
 await context.downloadCleanCSV();assert.strictEqual(download.route,'clean-csv');assert.strictEqual(download.payload.FilterSnapshotID,'filter1');
 el('rolling').value=12;el('metric').value='feed';assert.strictEqual(context.sharedDataChoice('box').FilterSnapshotID,'filter1');
 console.log('PASS: one Time plots snapshot supplies Box, QC and cleaned CSV; metric/rolling do not change it');
 el('start').value=1;el('start').onchange();assert.strictEqual(el('cleanCSV').disabled,true);assert.throws(()=>context.sharedDataChoice('box'),/Time plots/);assert.strictEqual(vm.runInContext('lastBox',context),null);assert.strictEqual(vm.runInContext('lastQC',context),null);
 context.fetch=async(url,opts)=>response(timeReport(JSON.parse(opts.body),'filter2'));await context.render();
 context.fetch=async(url,opts)=>response(boxReport(JSON.parse(opts.body),{Mode:'raw',Verified:true}));await context.renderBoxes();assert.strictEqual(vm.runInContext('lastBox',context),null);assert(el('status').textContent.includes('核验失败'));
 console.log('PASS: data-setting changes invalidate shared results; mismatched backend source is rejected');
 el('end').value=12;el('end').onchange();el('qcUseRaw').checked=true;el('qcUseRaw').onchange();
 context.fetch=async(url,opts)=>{sent=JSON.parse(opts.body);return response(qcReport(sent,{Mode:'raw',Verified:true}))};await context.renderQC();assert.strictEqual(sent.UseRawData,true);
 load();assert.strictEqual(el('qcUseRaw').checked,false);assert.strictEqual(el('boxUseRaw').checked,false);assert.strictEqual(el('cleanCSV').disabled,true);
 let finish;context.fetch=()=>new Promise(resolve=>finish=resolve);const old=context.render();const oldConfig=context.config();el('end').value=10;el('end').onchange();finish(response(timeReport(oldConfig,'late')));await old;assert.strictEqual(context.filterStateCurrent(),false);assert.strictEqual(el('cleanCSV').disabled,true);
 console.log('PASS: import resets raw opt-ins and source state; late Time plots responses cannot become current');
 console.log('DONE: all UI checks completed');
})().catch(e=>{console.error(e);process.exitCode=1});
