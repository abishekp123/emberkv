// Optional development check: node --test scripts/frontend-test.cjs
// Studio itself and Go builds do not require Node or npm packages.
const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const codec=require('../cmd/emberkv-studio/web/codec.js');

test('all byte values survive base64 and hex round trips',()=>{
 const values=[new Uint8Array(),Uint8Array.from({length:256},(_,i)=>i),new Uint8Array(1048576).fill(255)];
 for(const value of values)for(const encoding of ['hex','base64'])assert.deepEqual(codec.decode(codec.encode(value,encoding),encoding),value);
});
test('UTF-8 preserves BOM, NUL, astral codepoints and rejects malformed bytes',()=>{
 for(const text of ['', '\ufeffhello','a\0b','你好 🦊','{"n":9007199254740993}'])assert.equal(codec.encode(codec.decode(text,'text'),'text'),text);
 assert.throws(()=>codec.encode(new Uint8Array([255]),'text'));
 assert.throws(()=>codec.decode('\ud800','text'));
 assert.throws(()=>codec.decode('\udc00','text'));
});
test('invalid encodings and invalid JSON fail clearly',()=>{
 for(const input of ['a','gg','aa bb'])assert.throws(()=>codec.decode(input,'hex'));
 for(const input of ['/x==','AA','AA==\n','-_=='])assert.throws(()=>codec.decode(input,'base64'));
 assert.throws(()=>codec.decode('{','json'));
 assert.throws(()=>codec.encode(new TextEncoder().encode('plain'),'json'));
 assert.equal(codec.preferred(new Uint8Array([255,0])),'hex');
 assert.equal(codec.preferred(new TextEncoder().encode('{"ok":true}')),'json');
});
test('application syntax and JSON formatter preserve exact numeric tokens',()=>{
 const source=fs.readFileSync(require.resolve('../cmd/emberkv-studio/web/app.js'),'utf8');new vm.Script(source);
 const start=source.indexOf('function formatJSONText('),end=source.indexOf('\nfunction setField',start);
 assert(start>0&&end>start);const context={};vm.createContext(context);vm.runInContext(source.slice(start,end),context);
 for(const original of ['{"n":9007199254740993,"exp":1e100,"d":1.2300}', '{"s":"quote\\\" and slash\\\\","a":[{},[],true,null]}']){
  const formatted=context.formatJSONText(original);assert.deepEqual(JSON.parse(formatted),JSON.parse(original));
  if(original.includes('9007199254740993')){assert(formatted.includes('9007199254740993'));assert(formatted.includes('1.2300'));}
 }
});
