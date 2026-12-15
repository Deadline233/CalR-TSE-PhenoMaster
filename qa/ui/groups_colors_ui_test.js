'use strict';
const fs=require('fs'),vm=require('vm'),assert=require('assert');
const {makeDOM}=require('./strict_dom.js');
const html=fs.readFileSync(process.argv[2]||'cmd/tse-timeplot/ui.html','utf8'),document=makeDOM(html);
const context={document,window:{addEventListener(){}},setTimeout:()=>0,clearTimeout(){},console,Number,Array,Set};
vm.createContext(context);vm.runInContext(html.match(/<script>([\s\S]*?)<\/script>/)[1],context);
const el=id=>{const e=document.getElementById(id);assert(e,'Missing DOM ID '+id);return e};
const fixture={SourceHash:'groups-source',Runs:[{ID:'R01',File:'groups.csv',Start:'2026-11-01 08:00:00',End:'2026-11-02 08:00:00',Interval:5,Count:44}],Subjects:Array.from({length:22},(_,i)=>({ID:'R01:'+(i+1),Run:'R01',File:'groups.csv',Animal:String(i+1),Cage:String(i+1),Group:i<12?0:1,Mass:25+i*.1,Count:2})),Metrics:[{Key:'rer',Label:'RER',Unit:''}],Warnings:[],Config:{Metric:'rer',Title:'RER',End:24,BinMinutes:5,IntakeMode:'interval',Align:'clock',Light:7,Dark:19,GroupNames:['对照组','处理组']}};
function stage(){const c=context.config(),info={Mode:'filtered',SnapshotID:'csv-stage',Verified:true,InputRows:44,KeptRows:44,RemovedRows:0,MaskedCells:0};context.acceptTimeFilter({DataSource:info,TemporaryCSV:{ID:'csv-initial',SnapshotID:info.SnapshotID,Name:'Time_plots_cleaned.csv',GroupNames:c.GroupNames,Bytes:500}},c)}
function selected(){return Array.from(context.config().AnimalCurves)}
const response=data=>({ok:true,json:async()=>data,blob:async()=>({csv:'named grouped CSV'})});
(async()=>{
 context.loaded(structuredClone(fixture));context.setBusy(false);
 assert.strictEqual(el('nameA').value,'对照组');
 assert.strictEqual(el('boxColorA').value,'#96acd3');assert.strictEqual(el('boxColorB').value,'#daceb8');
 context.prepareFeaturePlotStyle('box');assert.strictEqual(el('boxColorA').value,'#96acd3');
 assert(selected().every(x=>!['#2563eb','#e38b2c'].includes(x.Color.toLowerCase())));
 assert.strictEqual(new Set(selected().map(x=>x.Color)).size,8);
 el('curveSelectB').onclick();assert.deepStrictEqual(selected().map(x=>x.ID),fixture.Subjects.slice(12,20).map(x=>x.ID));assert.strictEqual(el('curveLimitToast').style.display,'');assert.strictEqual(el('curveSelectB').title,'样本量超出绘制范围，系统自动选择前8个样本');
 el('curveSelectA').onclick();assert.deepStrictEqual(selected().map(x=>x.ID),fixture.Subjects.slice(0,8).map(x=>x.ID));
 el('curveClear').onclick();assert.strictEqual(selected().length,0);assert.strictEqual(el('curveLimitToast').style.display,'none');
 el('curveSelectA').onclick();context.setBusy(true);assert(el('curveSelectA').disabled&&el('curveSelectB').disabled);context.setBusy(false);
 console.log('PASS: group buttons replace selection with the first eight and show the exact overflow tooltip; individual defaults avoid means');
 for(const id of ['colorA','colorB','boxColorA','boxColorB','qcColorA','qcColorB',...fixture.Subjects.map((s,i)=>'curveColor'+i)]){el(id+'Hex');el(id+'Edit')}
 context.openColorEditor('boxColorA');assert.deepStrictEqual(['R','G','B'].map(k=>Number(el('colorEditor'+k).value)),[150,172,211]);assert.strictEqual(el('colorEditorHex').value,'#96ACD3');
 el('colorEditorR').value='17';el('colorEditorG').value='34';el('colorEditorB').value='51';el('colorEditorR').oninput();assert.strictEqual(el('colorEditorHex').value,'#112233');el('colorEditorApply').onclick();assert.strictEqual(el('boxColorA').value,'#112233');assert.strictEqual(el('boxColorAHex').value,'#112233');assert.strictEqual(el('colorA').value,'#2563eb');
 el('boxColorBHex').value='#aAbBcC';el('boxColorBHex').onchange();assert.strictEqual(el('boxColorB').value,'#aabbcc');assert.strictEqual(el('boxColorBHex').value,'#AABBCC');
 el('boxColorBHex').value='oops';el('boxColorBHex').onchange();assert.strictEqual(el('boxColorB').value,'#aabbcc');
 context.openColorEditor('boxColorB');el('colorEditorR').value=256;el('colorEditorR').oninput();el('colorEditorApply').onclick();assert.strictEqual(el('boxColorB').value,'#aabbcc');el('colorEditorCancel').onclick();
 context.commitChartColor('curveColor0','#12AB34');context.selectGroupCurves(1);context.selectGroupCurves(0);assert.strictEqual(selected()[0].Color,'#12ab34');context.commitChartColor('colorA','#00875A');assert(selected().filter(x=>x.ID!==fixture.Subjects[0].ID).every(x=>x.Color.toLowerCase()!=='#00875a'));
 console.log('PASS: every chart color has HEX plus RGB editing; both formats synchronize, invalid edits/cancel preserve values, and custom individual colors persist');
 assert(el('boxSaveTimeCSV').disabled&&el('qcSaveTimeCSV').disabled);stage();assert(!el('boxSaveTimeCSV').disabled);assert(el('boxTimeCSVInfo').textContent.includes('临时保存'));
 for(const feature of ['box','qc']){const begin=html.indexOf('id="'+feature+'Panel"');assert(html.indexOf('id="'+feature+'SaveTimeCSV"',begin)<html.indexOf('id="'+feature+'SourceInfo"',begin))}
 el('nameA').value='新对照组';el('nameA').onchange();let posted;
 context.fetch=async(url,opts)=>{posted=JSON.parse(opts.body);assert(url.endsWith('time-csv-stage'));return response({ID:'renamed',SnapshotID:'csv-stage',Name:'Time_plots_cleaned.csv',GroupNames:posted.GroupNames})};await context.refreshTimeCSVStage();assert.deepStrictEqual(posted.GroupNames,['新对照组','处理组']);assert(el('qcTimeCSVInfo').textContent.includes('新对照组'));
 console.log('PASS: downstream opening notices use the verified Time source, preserve names, and refresh only CSV labels');
 const order=[];let wrote=false,closed=false;
 context.window.showSaveFilePicker=async options=>{order.push('picker');assert.strictEqual(options.suggestedName,'Time_plots_cleaned.csv');return {name:'自选文件名.csv',createWritable:async()=>({write:async b=>{wrote=!!b.csv},close:async()=>{closed=true}})}};
 context.fetch=async(url,opts)=>{order.push('fetch');assert(url.endsWith('clean-csv'));assert.deepStrictEqual(JSON.parse(opts.body).GroupNames,['新对照组','处理组']);return response({})};await context.saveTimeCSV();assert.deepStrictEqual(order,['picker','fetch']);assert(wrote&&closed);assert(el('boxTimeCSVInfo').textContent.includes('自选文件名.csv'));assert.strictEqual(vm.runInContext('busy',context),false);
 console.log('PASS: Save As invokes the location/name picker before network work and reports success only after writing and closing');
 el('nameB').value='未保存的新名称';el('nameB').onchange();context.window.showSaveFilePicker=async()=>{const e=Error('cancel');e.name='AbortError';throw e};await context.saveTimeCSV();assert(el('status').textContent.includes('取消'));assert(!el('qcTimeCSVInfo').textContent.includes('此版本已另存'));
 context.window.showSaveFilePicker=async()=>({name:'failed.csv',createWritable:async()=>({write:async()=>{},close:async()=>{throw Error('disk full')},abort:async()=>{}})});context.fetch=async()=>response({});await context.saveTimeCSV();assert(el('status').textContent.includes('未完成'));assert(!el('boxTimeCSVInfo').textContent.includes('此版本已另存'));
 console.log('PASS: cancelling or failing a save never marks the current CSV as saved');
 delete context.window.showSaveFilePicker;context.fetch=async(url,opts)=>{assert(url.endsWith('time-csv-save'));return response({Cancelled:true})};await context.saveTimeCSV();assert(el('status').textContent.includes('取消'));
 context.fetch=async()=>response({Saved:true,Name:'系统所选位置.csv'});await context.saveTimeCSV();assert(el('qcTimeCSVInfo').textContent.includes('系统所选位置.csv'));
 let finish,opened=false;context.window.showSaveFilePicker=async()=>({name:'stale.csv',createWritable:async()=>{opened=true;return {write:async()=>{},close:async()=>{}}}});context.fetch=()=>new Promise(resolve=>{finish=resolve});const pending=context.saveTimeCSV();for(let i=0;i<20&&!finish;i++)await Promise.resolve();el('nameA').value='再次改名';assert(finish);finish(response({}));await pending;assert(!opened);assert(el('status').textContent.includes('已更改'));assert(!el('boxTimeCSVInfo').textContent.includes('此版本已另存'));
 context.loaded(structuredClone(fixture));context.setBusy(false);assert(el('boxSaveTimeCSV').disabled&&el('qcSaveTimeCSV').disabled);
 console.log('PASS: system Save As fallback handles cancellation, stale responses cannot write, and import resets all temporary-save state');
 console.log('DONE: groups, temporary CSV, and color UI checks completed');
})().catch(e=>{console.error(e);process.exitCode=1});
