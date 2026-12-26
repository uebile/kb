// Only parse the supplied bytes. No program, module loading, tsconfig or plugins.
const ts = require('./typescript.js')
const lines = require('node:readline').createInterface({input:process.stdin})
function ranges(kind, bytes) {
  const text = new TextDecoder('utf-8',{fatal:true,ignoreBOM:true}).decode(bytes)
  const file = ts.createSourceFile('input.' + kind, text, ts.ScriptTarget.Latest, true)
  if (file.parseDiagnostics.length) return null
  const edits = []
  function walk(n) {
    if (ts.isImportTypeNode(n)) {
      edits.push([n.getStart(file), n.end])
      return
    }
    if (ts.isJsxAttribute(n) && n.initializer && ts.isStringLiteral(n.initializer)) {
      for (let i = n.initializer.getStart(file); i < n.initializer.end; i++)
        if (text[i] === '&') edits.push([i,i+1])
    }
    ts.forEachChild(n,walk)
  }
  walk(file)
  let pos=0, offset=0
  return edits.map(pair=>pair.map(i=>{
    offset+=Buffer.byteLength(text.slice(pos,i))
    pos=i
    return offset
  }))
}
lines.on('line', line=>{
  const [kind, data]=line.split(' ')
  console.log(JSON.stringify(ranges(kind,Buffer.from(data,'base64'))))
})
