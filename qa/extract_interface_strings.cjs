'use strict';
// Maintainer-only extraction. Running the packaged application does not need Node.
const fs = require('node:fs');
const acorn = require('internal/deps/acorn/acorn/dist/acorn');
const mark = '\uE000';
const html = fs.readFileSync('ui.html', 'utf8');
const scripts = [html.match(/<script>([\s\S]*?)<\/script>/)[1], fs.readFileSync('interface_text.js', 'utf8')];
const values = new Set();

function join(front, back) {
 const result = new Set();
 for (const a of front) for (const b of back) {
  result.add(a + b);
  if (result.size >= 100) return [...result];
 }
 return [...result];
}

function textVariants(node) {
 if (!node) return [mark];
 switch (node.type) {
  case 'Literal': return [typeof node.value === 'string' ? node.value : mark];
  case 'BinaryExpression': return node.operator === '+' ? join(textVariants(node.left), textVariants(node.right)) : [mark];
  case 'ConditionalExpression': return [...textVariants(node.consequent), ...textVariants(node.alternate)];
  case 'LogicalExpression': return [...textVariants(node.left), ...textVariants(node.right)];
  case 'TemplateLiteral': return [node.quasis.map(q => q.value.cooked).join(mark)];
  case 'CallExpression':
   if (node.callee.name === 'esc' || node.callee.name === 'lookup') return textVariants(node.arguments[0]);
   return [mark];
  default: return [mark];
 }
}

function collect(node) {
 if (!node?.type) return;
 if (node.type === 'AssignmentExpression' && /^(textContent|innerHTML|title|placeholder)$/.test(node.left.property?.name || '')) {
  for (const value of textVariants(node.right)) values.add(value);
 }
 if (node.type === 'CallExpression' || node.type === 'NewExpression') {
  const name = node.callee.name;
  const pos = new Map([['Error', 0], ['message', 0], ['status', 0], ['draftChanged', 0], ['lookup', 0], ['esc', 0], ['addText', 2]]).get(name);
  if (pos !== undefined) for (const value of textVariants(node.arguments[pos])) values.add(value);
 }
 if (node.type === 'ReturnStatement' && node.argument?.type === 'BinaryExpression') {
  for (const value of textVariants(node.argument)) values.add(value);
 }
 if (node.type === 'Literal' && typeof node.value === 'string' && (/<[a-z][^>]*>/i.test(node.value) || /\p{Script=Han}/u.test(node.value))) values.add(node.value);
 if (node.type === 'BinaryExpression' && node.operator === '+') {
  for (const value of textVariants(node)) if (/<[a-z][^>]*>/i.test(value)) values.add(value);
 }
 for (const child of Object.values(node)) {
  if (Array.isArray(child)) child.forEach(collect);
  else if (child?.type) collect(child);
 }
}
for (const source of scripts) collect(acorn.parse(source, {ecmaVersion: 'latest'}));
process.stdout.write(JSON.stringify([...values]));
