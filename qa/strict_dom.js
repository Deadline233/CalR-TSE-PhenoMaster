'use strict';
// Small DOM adapter for state tests. Unknown/detached IDs return null, and
// replacing innerHTML removes old descendant IDs. It does not create controls
// on lookup, unlike the older UI mocks. This is not a browser/layout engine.
function makeDOM(html) {
 const ids=new Map();
 const decode=s=>s.replace(/&(?:amp|lt|gt|quot|#39);/g,x=>({'&amp;':'&','&lt;':'<','&gt;':'>','&quot;':'"','&#39;':"'"}[x]));
 function parseAttrs(raw){const a={};for(const m of raw.matchAll(/([^\s=<>/]+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+)))?/g))a[m[1]]=decode(m[2]??m[3]??m[4]??'');return a}
 function remove(node){for(const child of node.children)remove(child);if(node.id&&ids.get(node.id)===node)ids.delete(node.id)}
 class Element {
  constructor(tag,attrs={}){this.tagName=tag.toUpperCase();this.attrs=attrs;this.id=attrs.id||'';this.children=[];this.style={};this.dataset={};this.value=attrs.value||'';this.checked=Object.hasOwn(attrs,'checked');this.disabled=Object.hasOwn(attrs,'disabled');this.className=attrs.class||'';this.textContent='';this.handlers={};this._innerHTML='';this.classList={add(){},remove(){},toggle(){}};if(this.id){if(ids.has(this.id))throw Error('Duplicate DOM id: '+this.id);ids.set(this.id,this)}}
  set innerHTML(value){for(const child of this.children)remove(child);this.children=[];this._innerHTML=String(value);parse(this._innerHTML,this)}
  get innerHTML(){return this._innerHTML}
  addEventListener(type,handler){this.handlers[type]=handler}
  appendChild(child){this.children.push(child)}
  click(){if(this.onclick)return this.onclick({target:this})}
  remove(){remove(this)}
 }
 function parse(markup,root){const stack=[root];const voids=new Set(['input','br','hr','img','meta','link','area','base','wbr']);const clean=markup.replace(/<script\b[^>]*>[\s\S]*?<\/script>/gi,'').replace(/<style\b[^>]*>[\s\S]*?<\/style>/gi,'').replace(/<!--[\s\S]*?-->/g,'');for(const m of clean.matchAll(/<\/?([a-z][\w:-]*)\b([^>]*)>/gi)){const tag=m[1].toLowerCase();if(m[0][1]==='/'){for(let i=stack.length-1;i>0;i--)if(stack[i].tagName===tag.toUpperCase()){stack.length=i;break}continue}const node=new Element(tag,parseAttrs(m[2]));stack[stack.length-1].children.push(node);if(tag==='option'){const select=[...stack].reverse().find(n=>n.tagName==='SELECT');if(select&&(!select.children.some(c=>c!==node&&c.tagName==='OPTION')||Object.hasOwn(node.attrs,'selected')))select.value=node.value}if(!voids.has(tag)&&!m[0].endsWith('/>'))stack.push(node)}}
 const root=new Element('document');parse(html,root);
 const body=[...ids.values()].find(x=>x.tagName==='BODY')||new Element('body');
 return {getElementById:id=>ids.get(id)||null,querySelectorAll:selector=>[...ids.values()].filter(n=>selector[0]==='.'&&n.className.split(/\s+/).includes(selector.slice(1))),body,createElement:tag=>new Element(tag)};
}
module.exports={makeDOM};
