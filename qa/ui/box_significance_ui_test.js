'use strict';
const fs=require('fs'),vm=require('vm'),assert=require('assert');const {makeDOM}=require('./strict_dom.js');
const html=fs.readFileSync(process.argv[2]||'cmd/tse-timeplot/ui.html','utf8'),document=makeDOM(html),context={document,window:{addEventListener(){}},setTimeout:()=>0,clearTimeout(){},console,Number,Array,Set};
vm.createContext(context);vm.runInContext(html.match(/<script>([\s\S]*?)<\/script>/)[1],context);
const el=id=>document.getElementById(id),d={Runs:[{ID:'R01',File:'source.csv',Start:'2026-11-01 08:00:00',End:'2026-11-02 08:00:00',Count:4,Interval:60}],Subjects:[0,1].map((Group,i)=>({ID:'R01:'+(i+1),Run:'R01',Group,Mass:25,Count:2})),Metrics:[{Key:'rer',Label:'RER',Unit:''}],Warnings:[],Config:{Metric:'rer',Title:'RER',Align:'clock',IntakeMode:'interval',End:24,BinMinutes:60,Light:8,Dark:18}};
context.loaded(d);context.sharedDataChoice=()=>({UseRawData:true});
assert.strictEqual(el('boxSignificance').value,'stars');assert.strictEqual(context.boxRequest().SignificanceMode,'stars');
el('boxCharts').innerHTML='<svg/>';el('boxSignificance').value='pvalue';el('boxSignificance').onchange();assert.strictEqual(el('boxCharts').innerHTML,'');assert.strictEqual(context.boxRequest().SignificanceMode,'pvalue');
el('boxP').checked=false;assert.strictEqual(context.boxRequest().ShowStats,false);
context.setBusy(true);assert(el('boxSignificance').disabled);context.setBusy(false);assert(!el('boxSignificance').disabled);
context.loaded(d);assert.strictEqual(el('boxSignificance').value,'stars');assert.strictEqual(document.getElementById('missing'),null);
console.log('PASS: Box annotation mode defaults, request values, stale-result clearing and busy/import state work with strict DOM');
(async()=>{
 const fields=[['boxXTickDirection','XTickDirection','out','in'],['boxYTickDirection','YTickDirection','out','in'],['boxComparisonLine','ComparisonLineStyle','line','bracket'],['boxMeanMarker','MeanMarker','diamond','square'],['boxComparisonPosition','ComparisonPosition','top','near']];
 for(const [id,key,initial,changed]of fields){
  assert.strictEqual(el(id).value,initial);assert.strictEqual(context.boxRequest()[key],initial);
  el('boxCharts').innerHTML='<svg/>';el(id).value=changed;el(id).onchange();assert.strictEqual(el('boxCharts').innerHTML,'');assert.strictEqual(context.boxRequest()[key],changed);
 }
 el('boxYTickDirection').value='out';assert.strictEqual(context.boxRequest().XTickDirection,'in');assert.strictEqual(context.boxRequest().YTickDirection,'out');
 const selected=context.boxRequest();context.__report={Request:selected};vm.runInContext('lastBox=__report',context);let saved;
 context.downloadPayload=async(route,payload)=>saved=payload;await context.downloadBoxes('box-pdf','rer','style.pdf');
 assert.strictEqual(saved.XTickDirection,'in');assert.strictEqual(saved.YTickDirection,'out');assert.strictEqual(saved.ComparisonLineStyle,'bracket');
 assert.strictEqual(saved.MeanMarker,'square');
 assert.strictEqual(saved.ComparisonPosition,'near');
 assert(html.match(/<details[^>]*id="boxStyleCard"[\s\S]*?<\/details>/)[0].includes('id="boxMeanMarker"'));
 assert.deepStrictEqual(el('boxMeanMarker').children.map(option=>option.value),['diamond','cross','square','none']);
 for(const marker of ['cross','square','diamond','none']){
  el('boxMeanMarker').value=marker;el('boxMeanMarker').onchange();
  assert.strictEqual(context.boxRequest().MeanMarker,marker);
 }
 context.setBusy(true);for(const [id]of fields)assert(el(id).disabled);context.setBusy(false);for(const [id]of fields)assert(!el(id).disabled);
 context.loaded(d);for(const [id,key,initial]of fields)assert.strictEqual(context.boxRequest()[key],initial);
 assert(el('boxMeanFollowA').checked);
 assert.strictEqual(el('boxMeanColorAHex').value,el('boxColorA').value.toUpperCase());
 el('boxMeanColorAHex').value='#CA1234';el('boxMeanColorAHex').onchange();
 assert(!el('boxMeanFollowA').checked);assert.strictEqual(context.boxRequest().MeanColors[0].toUpperCase(),'#CA1234');
 context.commitChartColor('boxColorA','#054196');
 assert.strictEqual(context.boxRequest().MeanColors[0].toUpperCase(),'#CA1234');
 el('boxMeanFollowA').checked=true;el('boxMeanFollowA').onchange();
 assert.strictEqual(context.boxRequest().MeanColors[0],'');
 assert.strictEqual(el('boxMeanColorAHex').value,'#054196');
 el('boxPeriod').value='Phases';el('boxPeriod').onchange();
 assert(!el('boxSplitPeriods').disabled);
 el('boxSplitPeriods').checked=true;el('boxSplitPeriods').onchange();
 assert(context.boxRequest().SplitPeriods);
 const report={Request:context.boxRequest(),FigureHash:'preview-hash',Graphs:[
  {Key:'rer_light',Metric:'rer',Label:'RER',SVG:'<svg/>',DisplayPeriod:'Light',Phases:[]},
  {Key:'rer_dark',Metric:'rer',Label:'RER',SVG:'<svg/>',DisplayPeriod:'Dark',Phases:[]}
 ]};
 context.__report=report;vm.runInContext('lastBox=__report',context);context.paintBoxCharts();
 assert(el('bmetric_rer'));assert(el('bsvg_rer_light'));assert(el('bsvg_rer_dark'));
 let route, payload;
 context.request=async (path,value)=>{route=path;payload=value;return {json:async()=>({Cancelled:true})}};
 await el('bmetric_rer').onclick();
 assert(route.startsWith('box-figures-save?format=both&metric=rer&figureHash=preview-hash'));
 assert.strictEqual(payload,report.Request);
 await el('boxExportAll').onclick();assert(route.includes('&metric=&figureHash=preview-hash'));
 el('boxPeriod').value='Overall';el('boxPeriod').onchange();
 assert(el('boxSplitPeriods').disabled);assert(!context.boxRequest().SplitPeriods);
 assert.strictEqual(el('bmetric_rer'),null);
 console.log('PASS: Box tick, comparison line and mean-marker choices invalidate stale plots, survive export and reset to their defaults');
 console.log('DONE: Box annotation and plot style UI checks completed');
})().catch(e=>{console.error(e);process.exitCode=1});
